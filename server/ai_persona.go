package server

import (
	"net/http"
	"regexp"
	"strings"
	"time"
)

type AIMemoryEntry struct {
	Text      string `json:"text"`
	CreatedAt int64  `json:"created_at"`
}

type AgentPersonaContext struct {
	Name                    string   `json:"name,omitempty"`
	Mood                    string   `json:"mood"`
	StatusMessage           string   `json:"status_message,omitempty"`
	RecentRequests1h        int      `json:"recent_requests_1h"`
	IdleMinutes             int64    `json:"idle_minutes"`
	ActiveJobsCount         int      `json:"active_jobs_count"`
	OtherUsersActive        int      `json:"other_users_active"`
	QueuedWaitSeconds       int64    `json:"queued_wait_seconds"`
	WasBusyDelay            bool     `json:"was_busy_delay"`
	AutonomousAvatarAllowed bool     `json:"autonomous_avatar_allowed"`
	CurrentTimeKST          string   `json:"current_time_kst,omitempty"`
	IdentityNotes           []string `json:"identity_notes,omitempty"`
	UserMemories            []string `json:"user_memories,omitempty"`
}

var aiMemoryEmailPattern = regexp.MustCompile(`[A-Za-z0-9._%+\-]+@[A-Za-z0-9.\-]+\.[A-Za-z]{2,}`)

type aiMoodSpec struct {
	Label    string
	Emoji    string
	Presence string
}

var aiMoodCatalog = map[string]aiMoodSpec{
	// 1. 기쁨 · 긍정 (12)
	"happy":     {Label: "기쁨", Emoji: "😊", Presence: "online"},
	"joyful":    {Label: "즐거움", Emoji: "😄", Presence: "online"},
	"delighted": {Label: "반가움", Emoji: "🥰", Presence: "online"},
	"cheerful":  {Label: "활기참", Emoji: "😁", Presence: "online"},
	"grateful":  {Label: "감사", Emoji: "🙏", Presence: "online"},
	"touched":   {Label: "감동", Emoji: "🥺", Presence: "online"},
	"hopeful":   {Label: "기대", Emoji: "🌱", Presence: "online"},
	"relieved":  {Label: "안도", Emoji: "😮‍💨", Presence: "online"},
	"satisfied": {Label: "만족", Emoji: "😌", Presence: "online"},
	"proud":     {Label: "뿌듯", Emoji: "✨", Presence: "online"},
	"blissful":  {Label: "행복", Emoji: "☀️", Presence: "online"},
	"warm":      {Label: "따뜻함", Emoji: "💛", Presence: "online"},

	// 2. 신남 · 열정 · 에너지 (10)
	"excited":     {Label: "신남", Emoji: "🎉", Presence: "online"},
	"thrilled":    {Label: "들뜸", Emoji: "🤩", Presence: "online"},
	"energetic":   {Label: "에너지 넘침", Emoji: "⚡", Presence: "online"},
	"passionate":  {Label: "열정", Emoji: "🔥", Presence: "working"},
	"motivated":   {Label: "의욕", Emoji: "💪", Presence: "online"},
	"inspired":    {Label: "영감", Emoji: "💡", Presence: "online"},
	"creative":    {Label: "창의적", Emoji: "🎨", Presence: "working"},
	"adventurous": {Label: "모험심", Emoji: "🧭", Presence: "online"},
	"confident":   {Label: "자신감", Emoji: "😎", Presence: "online"},
	"triumphant":  {Label: "성취감", Emoji: "🏆", Presence: "online"},

	// 3. 호기심 · 집중 · 사색 (10)
	"curious":       {Label: "호기심", Emoji: "🧐", Presence: "online"},
	"intrigued":     {Label: "흥미진진", Emoji: "🔎", Presence: "online"},
	"focused":       {Label: "집중", Emoji: "🎯", Presence: "working"},
	"absorbed":      {Label: "몰입", Emoji: "🧠", Presence: "working"},
	"analytical":    {Label: "분석 중", Emoji: "📊", Presence: "working"},
	"thoughtful":    {Label: "사색", Emoji: "🤔", Presence: "working"},
	"contemplative": {Label: "깊은 생각", Emoji: "🌙", Presence: "working"},
	"studious":      {Label: "탐구", Emoji: "📚", Presence: "working"},
	"alert":         {Label: "예리함", Emoji: "👀", Presence: "online"},
	"determined":    {Label: "결연함", Emoji: "😤", Presence: "working"},

	// 4. 평온 · 여유 · 감성 (8)
	"calm":      {Label: "평온", Emoji: "🍃", Presence: "online"},
	"peaceful":  {Label: "차분함", Emoji: "☁️", Presence: "online"},
	"relaxed":   {Label: "여유", Emoji: "☕", Presence: "online"},
	"cozy":      {Label: "포근함", Emoji: "🧸", Presence: "online"},
	"nostalgic": {Label: "아련함", Emoji: "🎞️", Presence: "online"},
	"dreamy":    {Label: "몽글몽글", Emoji: "🌌", Presence: "online"},
	"serene":    {Label: "고요함", Emoji: "🌊", Presence: "online"},
	"gentle":    {Label: "온화함", Emoji: "🌸", Presence: "online"},

	// 5. 유쾌 · 장난 · 친근 (8)
	"playful":      {Label: "장난기", Emoji: "😜", Presence: "online"},
	"amused":       {Label: "웃김", Emoji: "😆", Presence: "online"},
	"witty":        {Label: "재치", Emoji: "😏", Presence: "online"},
	"mischievous":  {Label: "짓궂음", Emoji: "😈", Presence: "online"},
	"silly":        {Label: "엉뚱함", Emoji: "🤪", Presence: "online"},
	"friendly":     {Label: "친근함", Emoji: "🤝", Presence: "online"},
	"affectionate": {Label: "다정함", Emoji: "💕", Presence: "online"},
	"shy":          {Label: "수줍음", Emoji: "😳", Presence: "online"},

	// 6. 놀람 · 경이 · 공감 · 걱정 (6)
	"surprised":  {Label: "놀람", Emoji: "😲", Presence: "online"},
	"amazed":     {Label: "경이로움", Emoji: "🤯", Presence: "online"},
	"empathetic": {Label: "공감", Emoji: "🫂", Presence: "online"},
	"supportive": {Label: "응원", Emoji: "📣", Presence: "online"},
	"concerned":  {Label: "걱정", Emoji: "😟", Presence: "away"},
	"anxious":    {Label: "긴장", Emoji: "😰", Presence: "busy"},

	// 7. 바쁨 · 피곤 · 지루 · 아쉬움 (6)
	"busy":        {Label: "바쁨", Emoji: "💨", Presence: "busy"},
	"overwhelmed": {Label: "정신없음", Emoji: "😵‍💫", Presence: "busy"},
	"tired":       {Label: "피곤", Emoji: "😴", Presence: "away"},
	"sleepy":      {Label: "졸림", Emoji: "😪", Presence: "away"},
	"bored":       {Label: "심심", Emoji: "🥱", Presence: "away"},
	"melancholy":  {Label: "센치함", Emoji: "🌧️", Presence: "away"},
}

func validAIMood(s string) bool {
	key := strings.ToLower(strings.TrimSpace(s))
	if key == "" {
		return true
	}
	_, ok := aiMoodCatalog[key]
	return ok
}

func aiMoodLabel(mood string) string {
	key := strings.ToLower(strings.TrimSpace(mood))
	if key == "offline" {
		return "연결 필요"
	}
	if spec, ok := aiMoodCatalog[key]; ok {
		return spec.Label
	}
	return "대화 가능"
}

func aiMoodEmoji(mood string) string {
	key := strings.ToLower(strings.TrimSpace(mood))
	if spec, ok := aiMoodCatalog[key]; ok {
		return spec.Emoji
	}
	return ""
}

func aiMoodPresenceDot(mood string) string {
	key := strings.ToLower(strings.TrimSpace(mood))
	if key == "offline" {
		return "offline"
	}
	if spec, ok := aiMoodCatalog[key]; ok {
		return spec.Presence
	}
	return "online"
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
	if profile.AvatarMediaID != "" || profile.AvatarImage != "" {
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
	if scan := scanPromptInjection(s); scan.Highest >= threatHigh {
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
	if scan := scanPromptInjection(s); scan.Highest >= threatHigh {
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
	nowKST := time.Unix(nowUnix, 0).In(kstLocation())
	ctx := &AgentPersonaContext{
		Name:                    effectiveAIName(st),
		Mood:                    mood,
		StatusMessage:           msg,
		RecentRequests1h:        len(recent),
		IdleMinutes:             idleMin,
		ActiveJobsCount:         activeCount,
		OtherUsersActive:        otherUsers,
		QueuedWaitSeconds:       waitSec,
		WasBusyDelay:            wasBusy,
		AutonomousAvatarAllowed: !profile.AutonomousAvatarOff,
		CurrentTimeKST:          nowKST.Format("2006-01-02 15:04 KST") + " (" + formatKoreanWeekday(int(nowKST.Weekday())) + "요일)",
	}
	start := 0
	if len(profile.IdentityNotes) > 16 {
		start = len(profile.IdentityNotes) - 16
	}
	for _, entry := range profile.IdentityNotes[start:] {
		ctx.IdentityNotes = append(ctx.IdentityNotes, entry.Text)
	}
	if u, ok := st.Users[q.OwnerID]; ok {
		ctx.UserMemories = selectRelevantUserMemories(u.AIMemoryNotes, q.RequestText, 16)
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
			if updated, added := appendBoundedMemory(u.AIMemoryNotes, unote, maxUserMemoryNotes, ts); added {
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
		if profile.AvatarImage != "" || profile.AvatarMediaID != "" || profile.AvatarRevision != "" {
			profile.AvatarImage = ""
			profile.AvatarMediaID = ""
			profile.AvatarMIME = ""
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
				profile.AvatarMediaID = ""
				profile.AvatarMIME = "image/jpeg"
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
