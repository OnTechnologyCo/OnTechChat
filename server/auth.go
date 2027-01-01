package server

import (
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

func (a *App) login(w http.ResponseWriter, r *http.Request) {
	ip, _, _ := net.SplitHostPort(r.RemoteAddr)
	if !a.limiter.allow("login-ip:"+ip, 30, 5*time.Minute) {
		fail(w, apiError{429, "로그인 시도가 너무 많습니다. 5분 후 다시 시도해 주세요."})
		return
	}
	var in struct {
		Username string `json:"username"`
		Password string `json:"password"`
		Client   string `json:"client"`
	}
	if e := decode(w, r, &in); e != nil {
		fail(w, e)
		return
	}
	in.Username = strings.ToLower(strings.TrimSpace(in.Username))
	if !usernamePattern.MatchString(in.Username) || len(in.Password) > 128 {
		fail(w, apiError{401, "아이디 또는 비밀번호가 올바르지 않습니다."})
		return
	}
	if !a.limiter.allow("login-name:"+in.Username, 10, 5*time.Minute) {
		fail(w, apiError{429, "로그인 시도가 너무 많습니다. 5분 후 다시 시도해 주세요."})
		return
	}
	select {
	case a.passwordSlots <- struct{}{}:
		defer func() { <-a.passwordSlots }()
	default:
		fail(w, apiError{429, "로그인 처리 중입니다. 잠시 후 다시 시도해 주세요."})
		return
	}
	var u User
	found := false
	_ = a.store.view(func(st *State) error { u, found = findUsername(st, in.Username); return nil })
	hash := a.dummyHash
	if found {
		hash = u.Hash
	}
	if !passwordMatches(in.Password, hash) || !found || u.Disabled {
		fail(w, apiError{401, "아이디 또는 비밀번호가 올바르지 않습니다."})
		return
	}
	token := randomToken()
	expiry := int64(0) // 직접 로그아웃하거나 계정에서 세션을 해제할 때까지 유지합니다.
	e := a.store.update(func(st *State) error {
		current, ok := st.Users[u.ID]
		if !ok || current.Disabled || current.Hash != u.Hash {
			return apiError{401, "다시 로그인해 주세요."}
		}
		for h, s := range st.Sessions {
			if !s.active() {
				delete(st.Sessions, h)
			}
		}
		count := 0

		for _, s := range st.Sessions {
			if s.UserID == u.ID {
				count++

			}
		}
		if count >= 64 {
			return apiError{429, "등록된 로그인이 많습니다. 사용하지 않는 기기에서 로그아웃한 뒤 다시 시도하세요."}
		}
		st.Sessions[digest(token)] = Session{UserID: u.ID, Created: now(), Expires: expiry, Persistent: true}
		return nil
	})
	if e != nil {
		fail(w, e)
		return
	}
	a.setSessionCookie(w, r, token)
	out := map[string]any{"user": publicUser(u), "expires_at": expiry}
	if in.Client == "native" {
		out["token"] = token
	}
	respond(w, 200, out)
}
func (a *App) logout(w http.ResponseWriter, r *http.Request, u User) {
	var in struct {
		DeviceID string `json:"device_id"`
	}
	if e := decode(w, r, &in); e != nil {
		fail(w, e)
		return
	}
	rooms := []string{}
	e := a.store.update(func(st *State) error {
		if in.DeviceID != "" {
			if d, ok := st.Devices[in.DeviceID]; ok {
				if d.UserID != u.ID {
					return forbidden()
				}
				rooms = cancelAutoRequestsForDevice(st, in.DeviceID)
				delete(st.Devices, in.DeviceID)
			}
			for key, p := range st.Outbox {
				if p.DeviceID == in.DeviceID && p.UserID == u.ID {
					delete(st.Outbox, key)
				}
			}
		}
		delete(st.Sessions, digest(tokenFrom(r)))
		return nil
	})
	if e != nil {
		fail(w, e)
		return
	}
	http.SetCookie(w, &http.Cookie{Name: "ontech_session", Value: "", Path: "/", HttpOnly: true, Secure: a.secureCookie(r), SameSite: http.SameSiteStrictMode, MaxAge: -1})
	for _, room := range rooms {
		a.changed(room)
	}
	a.hub.publish([]string{u.ID}, "")
	respond(w, 200, map[string]bool{"ok": true})
}

func (a *App) changePassword(w http.ResponseWriter, r *http.Request, u User) {
	if !a.limiter.allow("pw:"+u.ID, 5, 5*time.Minute) {
		fail(w, apiError{429, "잠시 후 다시 시도해 주세요."})
		return
	}
	var in struct {
		Current  string `json:"current_password"`
		Password string `json:"new_password"`
	}
	if e := decode(w, r, &in); e != nil {
		fail(w, e)
		return
	}
	if !passwordMatches(in.Current, u.Hash) {
		fail(w, apiError{401, "현재 비밀번호가 올바르지 않습니다."})
		return
	}
	hash, e := passwordHash(in.Password)
	if e != nil {
		fail(w, bad(passwordPolicyMessage))
		return
	}
	e = a.store.update(func(st *State) error {
		current := st.Users[u.ID]
		if current.Hash != u.Hash {
			return bad("계정이 변경되었습니다. 다시 로그인해 주세요.")
		}
		current.Hash = hash
		st.Users[u.ID] = current
		for h, se := range st.Sessions {
			if se.UserID == u.ID {
				delete(st.Sessions, h)
			}
		}
		return nil
	})
	if e != nil {
		fail(w, e)
		return
	}
	a.hub.publish([]string{u.ID}, "")
	respond(w, 200, map[string]bool{"ok": true, "login_required": true})
}
func (a *App) users(w http.ResponseWriter, r *http.Request, u User) {
	out := []map[string]any{}
	e := a.store.view(func(st *State) error {
		for _, v := range sortedUsers(st) {
			switch {
			case isSuperadmin(u):
				out = append(out, publicUser(v))
			case u.Role == roleAdmin && canManageUser(st, u, v):
				out = append(out, publicUser(v))
			case !v.Disabled:
				out = append(out, publicProfile(v))
			}
		}
		return nil
	})
	if e != nil {
		fail(w, e)
		return
	}
	respond(w, 200, out)
}
func (a *App) createUser(w http.ResponseWriter, r *http.Request, u User) {
	if !isSuperadmin(u) {
		fail(w, forbidden())
		return
	}
	var in struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if e := decode(w, r, &in); e != nil {
		fail(w, e)
		return
	}
	in.Username = strings.ToLower(strings.TrimSpace(in.Username))
	if !usernamePattern.MatchString(in.Username) {
		fail(w, bad(usernamePolicyMessage))
		return
	}
	hash, e := passwordHash(in.Password)
	if e != nil {
		fail(w, bad(passwordPolicyMessage))
		return
	}
	v := User{ID: randomID(), Username: in.Username, Hash: hash, Role: roleUser, Created: now()}
	e = a.store.update(func(st *State) error {
		if len(st.Users) >= 100 {
			return bad("최대 사용자 수는 100명입니다.")
		}
		if _, ok := findUsername(st, v.Username); ok {
			return apiError{409, "이미 사용 중인 아이디입니다."}
		}
		addUser(st, v)
		return nil
	})
	if e != nil {
		fail(w, e)
		return
	}
	a.directoryChanged()
	respond(w, 201, publicUser(v))
}
func (a *App) editUser(w http.ResponseWriter, r *http.Request, u User) {
	id := r.PathValue("id")
	if id == u.ID {
		fail(w, bad("자신의 계정은 이 기능으로 변경할 수 없습니다."))
		return
	}
	var in struct {
		Disabled     *bool  `json:"disabled,omitempty"`
		Password     string `json:"password,omitempty"`
		AgentEnabled *bool  `json:"agent_enabled,omitempty"`
	}
	if e := decode(w, r, &in); e != nil {
		fail(w, e)
		return
	}
	hash := ""
	if in.Password != "" {
		var e error
		hash, e = passwordHash(in.Password)
		if e != nil {
			fail(w, bad(passwordPolicyMessage))
			return
		}
	}
	cancelAgent := false
	e := a.store.update(func(st *State) error {
		actor, ok := st.Users[u.ID]
		if !ok || actor.Disabled {
			return forbidden()
		}
		v, ok := st.Users[id]
		if !ok {
			return notfound()
		}
		if !canManageUser(st, actor, v) {
			return forbidden()
		}
		if in.Disabled != nil && *in.Disabled && v.Role == roleSuperadmin && countEnabledSuperadmins(st, v.ID) == 0 {
			return bad("마지막 최고관리자는 사용 중지할 수 없습니다.")
		}
		if in.Disabled != nil {
			v.Disabled = *in.Disabled
		}
		if in.AgentEnabled != nil {
			v.AgentEnabled = *in.AgentEnabled
			if !v.AgentEnabled {
				cancelAgent = true
			}
		}
		if hash != "" {
			v.Hash = hash
		}
		st.Users[id] = v
		for h, se := range st.Sessions {
			if se.UserID == id {
				delete(st.Sessions, h)
			}
		}
		if v.Disabled {
			cancelAgent = true
			for k, d := range st.Devices {
				if d.UserID == id {
					delete(st.Devices, k)
				}
			}
		}
		appendAudit(st, AuditEvent{ActorID: actor.ID, Action: "user.update", ResourceType: "user", ResourceID: id, Result: "allowed"})
		return nil
	})
	if e != nil {
		fail(w, e)
		return
	}
	if cancelAgent && a.agentJobs != nil {
		a.agentJobs.cancelUnauthorized()
	}
	a.directoryChanged()
	a.hub.publish([]string{id}, "")
	respond(w, 200, map[string]bool{"ok": true})
}

func (a *App) changeUserRole(w http.ResponseWriter, r *http.Request, u User) {
	if !isSuperadmin(u) {
		fail(w, forbidden())
		return
	}
	id := r.PathValue("id")
	if id == u.ID {
		fail(w, bad("자신의 역할은 이 화면에서 변경할 수 없습니다."))
		return
	}
	var in struct {
		Role            string `json:"role"`
		CurrentPassword string `json:"current_password"`
	}
	if e := decode(w, r, &in); e != nil {
		fail(w, e)
		return
	}
	if !validRole(in.Role) {
		fail(w, bad("지원하지 않는 역할입니다."))
		return
	}
	if !passwordMatches(in.CurrentPassword, u.Hash) {
		fail(w, apiError{401, "현재 최고관리자 비밀번호를 확인하세요."})
		return
	}
	err := a.store.update(func(st *State) error {
		actor, ok := st.Users[u.ID]
		if !ok || actor.Disabled || !isSuperadmin(actor) || actor.Hash != u.Hash {
			return forbidden()
		}
		target, ok := st.Users[id]
		if !ok {
			return notfound()
		}
		if target.Role == roleSuperadmin && in.Role != roleSuperadmin &&
			!target.Disabled && countEnabledSuperadmins(st, target.ID) == 0 {
			return bad("마지막 최고관리자는 강등할 수 없습니다.")
		}
		target.Role = in.Role
		st.Users[id] = target
		for h, se := range st.Sessions {
			if se.UserID == id {
				delete(st.Sessions, h)
			}
		}
		appendAudit(st, AuditEvent{ActorID: actor.ID, Action: "user.role", ResourceType: "user", ResourceID: id, Result: "allowed"})
		return nil
	})
	if err != nil {
		fail(w, err)
		return
	}
	if a.agentJobs != nil {
		a.agentJobs.cancelUnauthorized()
	}
	a.directoryChanged()
	a.hub.publish([]string{id}, "")
	respond(w, 200, map[string]bool{"ok": true, "login_required": true})
}

func (a *App) deleteUser(w http.ResponseWriter, r *http.Request, u User) {
	if !isSuperadmin(u) {
		fail(w, forbidden())
		return
	}
	id := strings.TrimSpace(r.PathValue("id"))
	if id == "" {
		fail(w, bad("삭제할 사용자를 지정하세요."))
		return
	}
	if id == u.ID {
		fail(w, bad("자신의 계정은 삭제할 수 없습니다."))
		return
	}
	var in struct {
		CurrentPassword string `json:"current_password"`
	}
	if e := decode(w, r, &in); e != nil {
		fail(w, e)
		return
	}
	if !passwordMatches(in.CurrentPassword, u.Hash) {
		fail(w, apiError{401, "현재 최고관리자 비밀번호를 확인하세요."})
		return
	}

	a.uploadMu.Lock()
	defer a.uploadMu.Unlock()

	var (
		deletedUsername string
		avatarMediaID   string
		fileIDs         []string
		aiIDs           []string
		agentIDs        []string
		affectedRooms   []string
	)
	err := a.store.update(func(st *State) error {
		actor, ok := st.Users[u.ID]
		if !ok || actor.Disabled || !isSuperadmin(actor) || actor.Hash != u.Hash {
			return forbidden()
		}
		target, ok := st.Users[id]
		if !ok {
			return notfound()
		}
		if target.Role == roleSuperadmin && !target.Disabled && countEnabledSuperadmins(st, target.ID) == 0 {
			return bad("마지막 최고관리자는 삭제할 수 없습니다.")
		}
		deletedUsername = target.Username
		avatarMediaID = target.AvatarMediaID

		// Remove user first so surviving-member checks below accurately exclude target.
		delete(st.Users, id)
		delete(st.AIDefaultRooms, id)
		delete(st.LocationHistory, id)

		// Revoke all sessions and devices for deleted user.
		for h, se := range st.Sessions {
			if se.UserID == id {
				delete(st.Sessions, h)
			}
		}
		for k, d := range st.Devices {
			if d.UserID == id {
				delete(st.Devices, k)
			}
		}
		for k, lr := range st.LocationRequests {
			if lr.RequesterID == id || lr.TargetID == id {
				delete(st.LocationRequests, k)
			}
		}
		for k, s := range st.AISchedules {
			if s.OwnerID == id {
				delete(st.AISchedules, k)
			}
		}

		// Classify rooms: remove personal rooms (auth/ai) and empty rooms; transfer group ownership.
		deletedRooms := map[string]bool{}
		for roomID, room := range st.Rooms {
			switch room.Kind {
			case "auth", "ai":
				if room.OwnerID == id {
					deletedRooms[roomID] = true
					delete(st.Rooms, roomID)
					continue
				}
			case "chat":
				if _, isMem := room.Members[id]; isMem || room.OwnerID == id {
					delete(room.Members, id)
					delete(room.HiddenFor, id)
					delete(room.ClearedThrough, id)
					delete(room.AutoHelp, id)
					if len(room.Members) == 0 {
						deletedRooms[roomID] = true
						delete(st.Rooms, roomID)
						continue
					}
					if room.OwnerID == id {
						enabled := []User{}
						fallback := []User{}
						for memberID := range room.Members {
							if mv, exists := st.Users[memberID]; exists {
								fallback = append(fallback, mv)
								if !mv.Disabled {
									enabled = append(enabled, mv)
								}
							}
						}
						pick := enabled
						if len(pick) == 0 {
							pick = fallback
						}
						if len(pick) > 0 {
							sort.Slice(pick, func(i, j int) bool { return pick[i].Username < pick[j].Username })
							room.OwnerID = pick[0].ID
						} else {
							deletedRooms[roomID] = true
							delete(st.Rooms, roomID)
							continue
						}
					}
					st.Rooms[roomID] = room
					affectedRooms = append(affectedRooms, roomID)
				}
			case "direct":
				if _, isMem := room.Members[id]; isMem {
					hasSurvivor := false
					for memberID := range room.Members {
						if memberID != id {
							if _, exists := st.Users[memberID]; exists {
								hasSurvivor = true
								break
							}
						}
					}
					if !hasSurvivor {
						deletedRooms[roomID] = true
						delete(st.Rooms, roomID)
						continue
					}
					delete(room.HiddenFor, id)
					delete(room.ClearedThrough, id)
					delete(room.AutoHelp, id)
					st.Rooms[roomID] = room
					affectedRooms = append(affectedRooms, roomID)
				}
			}
		}

		// Clean messages and files belonging to deleted rooms.
		if len(deletedRooms) > 0 {
			kept := make([]Message, 0, len(st.Messages))
			for _, m := range st.Messages {
				if !deletedRooms[m.RoomID] {
					kept = append(kept, m)
				}
			}
			st.Messages = kept
			for fid, file := range st.Files {
				if deletedRooms[file.RoomID] {
					fileIDs = append(fileIDs, fid)
					delete(st.Files, fid)
				}
			}
		}

		// Clean outbox, AI requests, agent jobs, artifacts, projects, grants, program instances.
		for k, o := range st.Outbox {
			if o.UserID == id || deletedRooms[o.RoomID] {
				delete(st.Outbox, k)
			}
		}
		for k, q := range st.AIRequests {
			if q.OwnerID == id || deletedRooms[q.RoomID] {
				aiIDs = append(aiIDs, k)
				delete(st.AIRequests, k)
			}
		}
		for k, s := range st.AISchedules {
			if deletedRooms[s.RoomID] {
				delete(st.AISchedules, k)
			}
		}
		deletedJobs := map[string]bool{}
		for k, q := range st.AgentJobs {
			if q.OwnerID == id || deletedRooms[q.RoomID] {
				agentIDs = append(agentIDs, k)
				deletedJobs[k] = true
				delete(st.AgentJobs, k)
			}
		}
		for k, art := range st.AgentArtifacts {
			if art.OwnerID == id || deletedJobs[art.JobID] {
				delete(st.AgentArtifacts, k)
			}
		}
		deletedProjects := map[string]bool{}
		for k, p := range st.AgentProjects {
			if p.OwnerID == id {
				deletedProjects[k] = true
				delete(st.AgentProjects, k)
			}
		}
		for k, g := range st.AccessGrants {
			if g.SubjectID == id || (g.ResourceType == "user" && g.ResourceID == id) || (g.ResourceType == "project" && deletedProjects[g.ResourceID]) {
				delete(st.AccessGrants, k)
			}
		}
		for k, pi := range st.ProgramInstances {
			if pi.OwnerID == id {
				delete(st.ProgramInstances, k)
			}
		}

		// Clean favorites and pinned deleted rooms on remaining users.
		for uid, other := range st.Users {
			changed := false
			if other.Favorites[id] {
				delete(other.Favorites, id)
				changed = true
			}
			for roomID := range deletedRooms {
				if other.PinnedRooms[roomID] {
					delete(other.PinnedRooms, roomID)
					changed = true
				}
			}
			if changed {
				st.Users[uid] = other
			}
		}

		appendAudit(st, AuditEvent{ActorID: actor.ID, Action: "user.delete", ResourceType: "user", ResourceID: id, Result: "allowed"})
		return nil
	})
	if err != nil {
		fail(w, err)
		return
	}

	for _, fid := range fileIDs {
		if fileIDPattern.MatchString(fid) {
			_ = os.Remove(filepath.Join(a.cfg.DataDir, "files", fid))
		}
	}
	if avatarMediaID != "" {
		a.removeAvatarMediaFile(avatarMediaID)
	}
	a.removeUserAgentSkillsDir(id)
	for _, qid := range aiIDs {
		if a.aiJobs != nil {
			a.aiJobs.cancel(qid)
		}
	}
	for _, jid := range agentIDs {
		if a.agentJobs != nil {
			a.agentJobs.cancel(jid)
		}
	}
	if a.agentJobs != nil {
		a.agentJobs.cancelUnauthorized()
	}
	a.store.discardOldBackup()
	a.directoryChanged()
	a.hub.publish([]string{id}, "")
	for _, roomID := range affectedRooms {
		a.changed(roomID)
	}
	respond(w, 200, map[string]any{"ok": true, "deleted_user_id": id, "deleted_username": deletedUsername})
}
