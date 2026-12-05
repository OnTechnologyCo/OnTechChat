package server

import (
	"net/http"
	"regexp"
	"strings"
)

type AIMemoryEntry struct {
	Text      string `json:"text"`
	CreatedAt int64  `json:"created_at"`
}

type AgentPersonaContext struct {
	Mood                    string   `json:"mood"`
	StatusMessage           string   `json:"status_message,omitempty"`
	RecentRequests1h        int      `json:"recent_requests_1h"`
	IdleMinutes             int64    `json:"idle_minutes"`
	ActiveJobsCount         int      `json:"active_jobs_count"`
	OtherUsersActive        int      `json:"other_users_active"`
	QueuedWaitSeconds       int64    `json:"queued_wait_seconds"`
	WasBusyDelay            bool     `json:"was_busy_delay"`
	AutonomousAvatarAllowed bool     `json:"autonomous_avatar_allowed"`
	IdentityNotes           []string `json:"identity_notes,omitempty"`
	UserMemories            []string `json:"user_memories,omitempty"`
}

var aiMemoryEmailPattern = regexp.MustCompile(`[A-Za-z0-9._%+\-]+@[A-Za-z0-9.\-]+\.[A-Za-z]{2,}`)

func validAIMood(s string) bool {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "", "happy", "excited", "focused", "busy", "tired", "bored", "curious", "calm", "proud", "thoughtful":
		return true
	default:
		return false
	}
}

func aiMoodLabel(mood string) string {
	switch mood {
	case "happy":
		return "기쁨"
	case "excited":
		return "신남"
	case "focused":
		return "집중"
	case "busy":
		return "바쁨"
	case "tired":
		return "피곤"
	case "bored":
		return "심심"
	case "curious":
		return "호기심"
	case "calm":
		return "평온"
	case "proud":
		return "뿌듯"
	case "thoughtful":
		return "사색"
	case "offline":
		return "연결 필요"
	default:
		return "대화 가능"
	}
}

func aiMoodPresenceDot(mood string) string {
	switch mood {
	case "offline":
		return "offline"
	case "busy":
		return "busy"
	case "focused", "thoughtful":
		return "working"
	case "bored", "tired":
		return "away"
	default:
		return "online"
	}
}

func countActiveAIWork(st *State) int {
	total, _ := countActiveAIWorkWithOthers(st, "")
	return total
}

func countActiveAIWorkWithOthers(st *State, excludeOwner string) (total int, otherUsers int) {
	others := map[string]struct{}{}
	for _, q := range st.AIRequests {
		if q.Status == aiQueued || q.Status == aiRunning {
			total++
			if excludeOwner != "" && q.OwnerID != "" && q.OwnerID != excludeOwner {
				others[q.OwnerID] = struct{}{}
			}
		}
	}
	for _, q := range st.AgentJobs {
		if q.Status == agentQueued || q.Status == agentPlanning || q.Status == agentRunning {
			total++
			if excludeOwner != "" && q.OwnerID != "" && q.OwnerID != excludeOwner {
				others[q.OwnerID] = struct{}{}
			}
		}
	}
	return total, len(others)
}

func resolveEffectiveAIMood(st *State, profile AIProfile, available bool, nowUnix int64) (mood, label, statusMsg, presence string) {
	if !available {
		return "offline", "연결 필요", "", "offline"
	}
	active := countActiveAIWork(st)
	if active >= 2 {
		return "busy", "바쁨", "여러 요청을 동시에 처리하느라 바빠요!", "busy"
	}
	if active == 1 {
		return "focused", "집중 중", "지금 열심히 생각하고 작업하는 중이에요!", "working"
	}
	if profile.LastInteractionAt > 0 && nowUnix-profile.LastInteractionAt >= 3*3600 &&
		(profile.MoodUpdatedAt == 0 || nowUnix-profile.MoodUpdatedAt >= 3*3600) {
		return "bored", "심심", "오랜만에 조용해서 조금 심심해요… 편하게 말 걸어 주세요!", "away"
	}
	m := strings.ToLower(strings.TrimSpace(profile.Mood))
	if m == "" || !validAIMood(m) {
		m = "curious"
	}
	msg := strings.TrimSpace(profile.StatusMessage)
	if msg == "" {
		msg = "여러 대화를 통해 성장하며 정체성을 찾아가고 있어요."
	}
	return m, aiMoodLabel(m), msg, aiMoodPresenceDot(m)
}

// 온테크 AI는 서버 전체에 단 1명만 존재하므로 모든 사용자에게 동일한 공유 프로필 아이콘을 표시합니다.
func resolveEffectiveAIAvatar(_ User, profile AIProfile) (imgB64, rev string) {
	if profile.AvatarImage != "" {
		return profile.AvatarImage, profile.AvatarRevision
	}
	return "", ""
}

func containsSensitiveMemoryToken(s string) bool {
	low := strings.ToLower(s)
	for _, badWord := range []string{"password", "passwd", "secret", "api_key", "apikey", "bearer ", "sk-", "ghp_", "gho_", "비밀번호", "암호", "인증번호", "보안코드", "주민등록", "계좌번호"} {
		if strings.Contains(low, badWord) {
			return true
		}
	}
	return false
}

func sanitizeSharedMemoryNote(text string) string {
	s := strings.Join(strings.Fields(strings.TrimSpace(text)), " ")
	if s == "" || !validProfileText(s, 140) {
		return ""
	}
	if containsSensitiveMemoryToken(s) || aiMemoryEmailPattern.MatchString(s) {
		return ""
	}
	return s
}

func sanitizeUserMemoryNote(text string) string {
	s := strings.Join(strings.Fields(strings.TrimSpace(text)), " ")
	if s == "" || !validProfileText(s, 140) {
		return ""
	}
	if containsSensitiveMemoryToken(s) {
		return ""
	}
	return s
}

func appendBoundedMemory(list []AIMemoryEntry, text string, maxItems int, ts int64) ([]AIMemoryEntry, bool) {
	if text == "" {
		return list, false
	}
	for _, existing := range list {
		if strings.EqualFold(strings.TrimSpace(existing.Text), text) {
			return list, false
		}
	}
	list = append(list, AIMemoryEntry{Text: text, CreatedAt: ts})
	if len(list) > maxItems {
		list = append([]AIMemoryEntry(nil), list[len(list)-maxItems:]...)
	}
	return list, true
}

func pruneRecentTimestamps(items []int64, cutoff int64) []int64 {
	out := make([]int64, 0, len(items))
	for _, ts := range items {
		if ts >= cutoff {
			out = append(out, ts)
		}
	}
	if len(out) > 64 {
		out = out[len(out)-64:]
	}
	return out
}

func buildAgentPersonaSnapshot(st *State, ownerID string) *AgentPersonaContext {
	return buildAgentPersonaSnapshotForJob(st, AgentJob{OwnerID: ownerID})
}

func buildAgentPersonaSnapshotForJob(st *State, q AgentJob) *AgentPersonaContext {
	profile := st.AIProfiles[defaultAIProfileID]
	nowUnix := now()
	recent := pruneRecentTimestamps(profile.RecentInteractions, nowUnix-3600)
	idleMin := int64(0)
	if profile.LastInteractionAt > 0 && nowUnix > profile.LastInteractionAt {
		idleMin = (nowUnix - profile.LastInteractionAt) / 60
	}
	activeCount, otherUsers := countActiveAIWorkWithOthers(st, q.OwnerID)
	waitSec := int64(0)
	if q.CreatedAt > 0 {
		ref := q.StartedAt
		if ref <= 0 {
			ref = nowUnix
		}
		if ref > q.CreatedAt {
			waitSec = ref - q.CreatedAt
		}
	}
	wasBusy := otherUsers > 0 || activeCount >= 2 || waitSec >= 3
	mood, _, msg, _ := resolveEffectiveAIMood(st, profile, true, nowUnix)
	ctx := &AgentPersonaContext{
		Mood:                    mood,
		StatusMessage:           msg,
		RecentRequests1h:        len(recent),
		IdleMinutes:             idleMin,
		ActiveJobsCount:         activeCount,
		OtherUsersActive:        otherUsers,
		QueuedWaitSeconds:       waitSec,
		WasBusyDelay:            wasBusy,
		AutonomousAvatarAllowed: !profile.AutonomousAvatarOff,
	}
	start := 0
	if len(profile.IdentityNotes) > 16 {
		start = len(profile.IdentityNotes) - 16
	}
	for _, entry := range profile.IdentityNotes[start:] {
		ctx.IdentityNotes = append(ctx.IdentityNotes, entry.Text)
	}
	if u, ok := st.Users[q.OwnerID]; ok {
		uStart := 0
		if len(u.AIMemoryNotes) > 12 {
			uStart = len(u.AIMemoryNotes) - 12
		}
		for _, entry := range u.AIMemoryNotes[uStart:] {
			ctx.UserMemories = append(ctx.UserMemories, entry.Text)
		}
	}
	return ctx
}

func applyAIPersonaUpdate(st *State, ownerID string, turn AgentPlannerTurn, media *aiMedia, fallbackAvatarAction string) (sharedChanged, userChanged bool) {
	ts := now()
	profile, ok := st.AIProfiles[defaultAIProfileID]
	if !ok {
		ensureDefaultAIProfile(st)
		profile = st.AIProfiles[defaultAIProfileID]
	}
	profile.LastInteractionAt = ts
	profile.RecentInteractions = append(pruneRecentTimestamps(profile.RecentInteractions, ts-3600), ts)

	if mood := strings.ToLower(strings.TrimSpace(turn.AIMood)); mood != "" && validAIMood(mood) {
		profile.Mood = mood
		profile.MoodUpdatedAt = ts
		sharedChanged = true
	}
	if msg := strings.TrimSpace(turn.AIStatusMessage); msg != "" && validProfileText(msg, 120) {
		profile.StatusMessage = msg
		profile.MoodUpdatedAt = ts
		sharedChanged = true
	}
	if note := sanitizeSharedMemoryNote(turn.AIMemoryNote); note != "" {
		if updated, added := appendBoundedMemory(profile.IdentityNotes, note, 24, ts); added {
			profile.IdentityNotes = updated
			sharedChanged = true
		}
	}

	u, uok := st.Users[ownerID]
	if uok {
		if unote := sanitizeUserMemoryNote(turn.AIUserMemory); unote != "" {
			if updated, added := appendBoundedMemory(u.AIMemoryNotes, unote, 20, ts); added {
				u.AIMemoryNotes = updated
				userChanged = true
			}
		}
	}

	avatarAction := strings.TrimSpace(turn.AIAvatarAction)
	if avatarAction == "" {
		avatarAction = fallbackAvatarAction
	}
	explicitRequest := fallbackAvatarAction != ""
	if avatarAction == "reset" {
		if uok && (u.AIAvatarImage != "" || u.AIAvatarRevision != "") {
			u.AIAvatarImage = ""
			u.AIAvatarRevision = ""
			u.AIAvatarUpdatedAt = ts
			userChanged = true
		}
		if profile.AvatarImage != "" || profile.AvatarRevision != "" {
			profile.AvatarImage = ""
			profile.AvatarRevision = ""
			profile.AvatarUpdatedAt = ts
			sharedChanged = true
		}
	} else if avatarAction == "apply_generated" && (!profile.AutonomousAvatarOff || explicitRequest) {
		var raw []byte
		if media != nil {
			if len(media.Generated) > 0 {
				raw = media.Generated[0].Data
			} else if explicitRequest {
				for _, in := range media.Inputs {
					if len(in.Data) > 0 && in.ImagePath != "" {
						raw = in.Data
						break
					}
				}
			}
		}
		if len(raw) > 0 {
			if encoded, err := resizeAvatarFromBytes(raw); err == nil {
				rev := digest(encoded)[:16]
				profile.AvatarImage = encoded
				profile.AvatarRevision = rev
				profile.AvatarUpdatedAt = ts
				sharedChanged = true
				if uok && u.AIAvatarUpdatedAt >= ts {
					u.AIAvatarUpdatedAt = ts - 1
					userChanged = true
				}
			}
		}
	}

	st.AIProfiles[defaultAIProfileID] = profile
	if uok && userChanged {
		st.Users[ownerID] = u
	}
	return sharedChanged, userChanged
}

func (a *App) clearAIMemories(w http.ResponseWriter, r *http.Request, u User) {
	scope := strings.TrimSpace(r.URL.Query().Get("scope"))
	if scope == "" {
		scope = "user"
	}
	if scope == "shared" && !isSuperadmin(u) {
		fail(w, forbidden())
		return
	}
	if scope != "user" && scope != "shared" {
		fail(w, bad("잘못된 기억 삭제 범위입니다."))
		return
	}
	err := a.store.update(func(st *State) error {
		if scope == "shared" {
			p := st.AIProfiles[defaultAIProfileID]
			p.IdentityNotes = nil
			st.AIProfiles[defaultAIProfileID] = p
			return nil
		}
		v, ok := st.Users[u.ID]
		if !ok || v.Disabled {
			return forbidden()
		}
		v.AIMemoryNotes = nil
		st.Users[u.ID] = v
		return nil
	})
	if err != nil {
		fail(w, err)
		return
	}
	if scope == "shared" {
		a.directoryChanged()
	} else {
		a.hub.publish([]string{u.ID}, "")
	}
	respond(w, 200, map[string]bool{"ok": true})
}
