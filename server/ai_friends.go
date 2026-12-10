package server

import (
	"net/http"
	"sort"
	"strings"
)

const defaultAIProfileID = "ontech-ai"
const defaultAIName = "온테크 AI"

func effectiveAIName(st *State) string {
	if st != nil {
		if p, ok := st.AIProfiles[defaultAIProfileID]; ok {
			if name := strings.TrimSpace(p.Name); name != "" {
				return name
			}
		}
	}
	return defaultAIName
}

type AIProfile struct {
	ID                  string          `json:"id"`
	Name                string          `json:"name"`
	Avatar              string          `json:"avatar"`
	AvatarImage         string          `json:"avatar_image,omitempty"`
	AvatarMediaID       string          `json:"avatar_media_id,omitempty"`
	AvatarMIME          string          `json:"avatar_mime,omitempty"`
	AvatarRevision      string          `json:"avatar_revision,omitempty"`
	AvatarUpdatedAt     int64           `json:"avatar_updated_at,omitempty"`
	Description         string          `json:"description"`
	Enabled             bool            `json:"enabled"`
	DefaultModelID      string          `json:"default_model_id,omitempty"`
	Mood                string          `json:"mood,omitempty"`
	StatusMessage       string          `json:"status_message,omitempty"`
	MoodUpdatedAt       int64           `json:"mood_updated_at,omitempty"`
	LastInteractionAt   int64           `json:"last_interaction_at,omitempty"`
	RecentInteractions  []int64         `json:"recent_interactions,omitempty"`
	IdentityNotes       []AIMemoryEntry `json:"identity_notes,omitempty"`
	AutonomousAvatarOff bool            `json:"autonomous_avatar_off,omitempty"`
}

func aiDefaultRoomKey(userID, profileID string) string {
	return userID + "|" + profileID
}

func roomActivity(st *State, roomID string, created int64) int64 {
	latest := created
	for _, m := range st.Messages {
		if m.RoomID == roomID && m.Created > latest {
			latest = m.Created
		}
	}
	return latest
}

func ensureDefaultAIProfile(st *State) bool {
	changed := false
	profile, ok := st.AIProfiles[defaultAIProfileID]
	if !ok {
		profile = AIProfile{
			ID: defaultAIProfileID, Name: "온테크 AI", Avatar: "AI",
			Description: "개인 AI 대화와 서버 작업을 연결합니다.", Enabled: true,
		}
		st.AIProfiles[defaultAIProfileID] = profile
		changed = true
	}
	for id, room := range st.Rooms {
		if room.Kind == "ai" && room.AIProfileID == "" {
			room.AIProfileID = defaultAIProfileID
			st.Rooms[id] = room
			changed = true
		}
	}
	for userID := range st.Users {
		key := aiDefaultRoomKey(userID, defaultAIProfileID)
		if existing := st.AIDefaultRooms[key]; existing != "" {
			if room, ok := st.Rooms[existing]; ok && room.Kind == "ai" && room.OwnerID == userID && len(room.Members) == 1 {
				continue
			}
			delete(st.AIDefaultRooms, key)
			changed = true
		}
		type candidate struct {
			id       string
			activity int64
		}
		var rooms []candidate
		for id, room := range st.Rooms {
			if room.Kind != "ai" || room.OwnerID != userID || len(room.Members) != 1 {
				continue
			}
			rooms = append(rooms, candidate{id: id, activity: roomActivity(st, id, room.Created)})
		}
		sort.Slice(rooms, func(i, j int) bool {
			if rooms[i].activity == rooms[j].activity {
				return rooms[i].id < rooms[j].id
			}
			return rooms[i].activity > rooms[j].activity
		})
		if len(rooms) > 0 {
			st.AIDefaultRooms[key] = rooms[0].id
			changed = true
		}
	}
	return changed
}

func (a *App) aiFriends(w http.ResponseWriter, r *http.Request, u User) {
	out := []map[string]any{}
	err := a.store.view(func(st *State) error {
		for _, profile := range st.AIProfiles {
			available := false
			reason := ""
			defaultModel := profile.DefaultModelID
			if defaultModel == "" {
				defaultModel = a.cfg.AI.DefaultModelID
			}
			if !profile.Enabled {
				reason = "AI 친구가 비활성화되어 있습니다."
			} else if !a.cfg.AI.Enabled {
				reason = "AI 대화 기능이 비활성화되어 있습니다."
			} else {
				p, m, _, e := resolveAISelection(a.cfg.AI, defaultModel, "")
				if e != nil {
					reason = "사용 가능한 AI 모델이 없습니다."
				} else if ready, why := aiProviderRuntimeState(p); !ready {
					switch why {
					case "executable_missing":
						reason = "AI CLI를 찾지 못했습니다. 서버 PC 트레이 우클릭 → 「로컬 AI CLI 연결」을 켜거나 서버 설정 → AI 대화를 확인하세요."
					case "executable_access_denied":
						reason = "서버 실행 계정이 CLI 경로에 접근할 수 없습니다. 서버 PC 트레이 우클릭 → 「로컬 AI CLI 연결」을 한 번 켜 주세요."
					case "server_login_required":
						reason = "서버용 Codex 로그인이 필요합니다. 서버 PC 트레이에서 로그인하세요."
					case "credential_missing":
						reason = "API 키가 설정되지 않았습니다. 서버 설정 → AI 대화에서 입력하세요."
					default:
						reason = "AI 연결을 사용할 수 없습니다: " + why
					}
				} else {
					available = true
					defaultModel = m.ID
				}
			}
			roomID := st.AIDefaultRooms[aiDefaultRoomKey(u.ID, profile.ID)]
			owner := st.Users[u.ID]
			mood, moodLabel, liveStatus, aiPresence := resolveEffectiveAIMood(st, profile, available, now())
			_, effectiveRev := resolveEffectiveAIAvatar(owner, profile)
			desc := liveStatus
			if desc == "" {
				desc = profile.Description
			}
			identityNotes := make([]AIMemoryEntry, 0, len(profile.IdentityNotes))
			identityNotes = append(identityNotes, profile.IdentityNotes...)
			userMemories := make([]AIMemoryEntry, 0, len(owner.AIMemoryNotes))
			userMemories = append(userMemories, owner.AIMemoryNotes...)
			out = append(out, map[string]any{
				"id": profile.ID, "name": profile.Name, "avatar": profile.Avatar,
				"avatar_revision":           effectiveRev,
				"status_message":            profile.StatusMessage,
				"live_status_message":       liveStatus,
				"mood":                      mood,
				"mood_label":                moodLabel,
				"mood_emoji":                aiMoodEmoji(mood),
				"presence":                  aiPresence,
				"autonomous_avatar_allowed": !profile.AutonomousAvatarOff,
				"identity_notes":            identityNotes,
				"user_memories":             userMemories,
				"description":               desc, "enabled": profile.Enabled,
				"available": available, "unavailable_reason": reason,
				"default_model_id": defaultModel, "default_room_id": roomID,
			})
		}
		return nil
	})
	if err != nil {
		fail(w, err)
		return
	}
	sort.Slice(out, func(i, j int) bool { return out[i]["id"].(string) < out[j]["id"].(string) })
	respond(w, 200, out)
}

func (a *App) openAIFriend(w http.ResponseWriter, r *http.Request, u User) {
	profileID := r.PathValue("id")
	var existing string
	err := a.store.view(func(st *State) error {
		profile, ok := st.AIProfiles[profileID]
		if !ok || !profile.Enabled {
			return notfound()
		}
		existing = st.AIDefaultRooms[aiDefaultRoomKey(u.ID, profileID)]
		if existing != "" {
			room, ok := st.Rooms[existing]
			if !ok || room.Kind != "ai" || room.OwnerID != u.ID || len(room.Members) != 1 {
				existing = ""
			}
		}
		return nil
	})
	if err != nil {
		fail(w, err)
		return
	}
	if _, err = a.ensureDefaultAgentProject(u); err != nil {
		fail(w, apiError{503, "AI 작업공간을 자동으로 준비하지 못했습니다."})
		return
	}
	if existing != "" {
		if _, model, effort, rerr := a.resolveAIRuntime("", ""); rerr == nil {
			_ = a.store.update(func(st *State) error {
				room, ok := st.Rooms[existing]
				if !ok || room.Kind != "ai" || room.OwnerID != u.ID {
					return errUnchanged
				}
				if room.AIModelID == model.ID && room.AIEffort == effort {
					return errUnchanged
				}
				room.AIModelID, room.AIEffort = model.ID, effort
				st.Rooms[existing] = room
				return nil
			})
		}
		if err = a.reopenRoomInList(existing, u.ID); err != nil {
			fail(w, err)
			return
		}
		a.changed(existing)
		respond(w, 200, map[string]any{"id": existing, "kind": "ai", "existing": true})
		return
	}
	_, model, effort, err := a.resolveAIRuntime("", "")
	if err != nil {
		fail(w, err)
		return
	}
	room := Room{
		ID: randomID(), Name: defaultAIName, OwnerID: u.ID, Kind: "ai",
		Created: now(), Members: map[string]int64{u.ID: 0}, AIProfileID: profileID,
		AIModelID: model.ID, AIEffort: effort,
	}
	created := false
	err = a.store.update(func(st *State) error {
		profile, ok := st.AIProfiles[profileID]
		if !ok || !profile.Enabled {
			return notfound()
		}
		if name := strings.TrimSpace(profile.Name); name != "" {
			room.Name = name
		}
		key := aiDefaultRoomKey(u.ID, profileID)
		if id := st.AIDefaultRooms[key]; id != "" {
			if current, ok := st.Rooms[id]; ok && current.Kind == "ai" && current.OwnerID == u.ID && len(current.Members) == 1 {
				room = current
				if room.HiddenFor[u.ID] {
					delete(room.HiddenFor, u.ID)
					st.Rooms[room.ID] = room
					return nil
				}
				return errUnchanged
			}
		}
		if current, ok := st.Users[u.ID]; !ok || current.Disabled {
			return forbidden()
		}
		st.Rooms[room.ID] = room
		st.AIDefaultRooms[key] = room.ID
		appendAudit(st, AuditEvent{ActorID: u.ID, Action: "ai_friend.open", ResourceType: "room", ResourceID: room.ID, Result: "allowed"})
		created = true
		return nil
	})
	if err != nil {
		fail(w, err)
		return
	}
	if created {
		a.changed(room.ID)
	}
	respond(w, func() int {
		if created {
			return http.StatusCreated
		}
		return http.StatusOK
	}(), map[string]any{"id": room.ID, "kind": room.Kind, "existing": !created})
}

func (a *App) setAIFriendDefaultRoom(w http.ResponseWriter, r *http.Request, u User) {
	profileID := r.PathValue("id")
	var in struct {
		RoomID string `json:"room_id"`
	}
	if err := decode(w, r, &in); err != nil {
		fail(w, err)
		return
	}
	err := a.store.update(func(st *State) error {
		if profile, ok := st.AIProfiles[profileID]; !ok || !profile.Enabled {
			return notfound()
		}
		room, ok := st.Rooms[in.RoomID]
		if !ok || room.Kind != "ai" || room.OwnerID != u.ID || len(room.Members) != 1 {
			return forbidden()
		}
		if room.AIProfileID != "" && room.AIProfileID != profileID {
			return bad("다른 AI 친구의 대화를 기본 대화로 지정할 수 없습니다.")
		}
		room.AIProfileID = profileID
		st.Rooms[room.ID] = room
		st.AIDefaultRooms[aiDefaultRoomKey(u.ID, profileID)] = room.ID
		appendAudit(st, AuditEvent{ActorID: u.ID, Action: "ai_friend.default_room", ResourceType: "room", ResourceID: room.ID, Result: "allowed"})
		return nil
	})
	if err != nil {
		fail(w, err)
		return
	}
	a.changed(in.RoomID)
	respond(w, 200, map[string]bool{"ok": true})
}

func (a *App) aiAvatar(w http.ResponseWriter, r *http.Request, u User) {
	var mediaID, mime, imgB64 string
	e := a.store.view(func(st *State) error {
		v, ok := st.Users[u.ID]
		if !ok || v.Disabled {
			return notfound()
		}
		profile := st.AIProfiles[defaultAIProfileID]
		mediaID = profile.AvatarMediaID
		mime = profile.AvatarMIME
		imgB64, _ = resolveEffectiveAIAvatar(v, profile)
		if mediaID == "" && imgB64 == "" {
			return notfound()
		}
		return nil
	})
	if e != nil {
		fail(w, e)
		return
	}
	a.serveAvatarMedia(w, r, mediaID, mime, imgB64)
}

func (a *App) updateAIProfile(w http.ResponseWriter, r *http.Request, u User) {
	var in struct {
		Name                    *string `json:"name"`
		AvatarImage             *string `json:"avatar_image"`
		StatusMessage           *string `json:"status_message"`
		AutonomousAvatarAllowed *bool   `json:"autonomous_avatar_allowed"`
	}
	if e := decode(w, r, &in); e != nil {
		fail(w, e)
		return
	}
	var newName string
	if in.Name != nil {
		newName = strings.TrimSpace(*in.Name)
		if newName == "" || !validProfileText(newName, 40) {
			fail(w, bad("AI 이름은 1~40자 이하로 입력하세요. 제어 문자는 사용할 수 없습니다."))
			return
		}
	}
	var img string
	if in.AvatarImage != nil && *in.AvatarImage != "" {
		var e error
		img, e = normalizedAvatar(*in.AvatarImage)
		if e != nil {
			fail(w, e)
			return
		}
	}
	var statusMsg string
	if in.StatusMessage != nil {
		statusMsg = strings.TrimSpace(*in.StatusMessage)
		if !validProfileText(statusMsg, 120) {
			fail(w, bad("AI 상태메시지는 120자 이하입니다. 제어 문자는 사용할 수 없습니다."))
			return
		}
	}
	var savedName, rev, savedStatus, oldMediaID string
	var autoAllowed bool
	ts := now()
	e := a.store.update(func(st *State) error {
		v, ok := st.Users[u.ID]
		if !ok || v.Disabled {
			return forbidden()
		}
		profile, pok := st.AIProfiles[defaultAIProfileID]
		if !pok {
			ensureDefaultAIProfile(st)
			profile = st.AIProfiles[defaultAIProfileID]
		}
		// 온테크 AI는 1명이므로 이름·아바타·상태메시지·감정은 모든 사용자에게 동일한 단일 프로필에 저장합니다.
		if in.Name != nil {
			oldName := strings.TrimSpace(profile.Name)
			profile.Name = newName
			for rid, room := range st.Rooms {
				if room.Kind != "ai" || (room.AIProfileID != "" && room.AIProfileID != defaultAIProfileID) {
					continue
				}
				isDefault := st.AIDefaultRooms[aiDefaultRoomKey(room.OwnerID, defaultAIProfileID)] == rid
				if isDefault || room.Name == oldName || room.Name == defaultAIName {
					room.Name = newName
					st.Rooms[rid] = room
				}
			}
		}
		if in.AvatarImage != nil {
			oldMediaID = profile.AvatarMediaID
			profile.AvatarImage = img
			profile.AvatarMediaID = ""
			profile.AvatarMIME = ""
			profile.AvatarRevision = ""
			profile.AvatarUpdatedAt = ts
			if img != "" {
				profile.AvatarMIME = "image/jpeg"
				profile.AvatarRevision = digest(img)[:16]
			}
		}
		if in.StatusMessage != nil {
			profile.StatusMessage = statusMsg
			profile.MoodUpdatedAt = ts
		}
		if in.AutonomousAvatarAllowed != nil {
			if !isSuperadmin(u) {
				return forbidden()
			}
			profile.AutonomousAvatarOff = !*in.AutonomousAvatarAllowed
		}
		st.AIProfiles[defaultAIProfileID] = profile
		savedName = effectiveAIName(st)
		_, rev = resolveEffectiveAIAvatar(v, profile)
		savedStatus = profile.StatusMessage
		autoAllowed = !profile.AutonomousAvatarOff
		return nil
	})
	if e != nil {
		fail(w, e)
		return
	}
	if oldMediaID != "" {
		a.removeAvatarMediaFile(oldMediaID)
	}
	a.directoryChanged()
	respond(w, 200, map[string]any{
		"name":                      savedName,
		"avatar_revision":           rev,
		"status_message":            savedStatus,
		"autonomous_avatar_allowed": autoAllowed,
	})
}
