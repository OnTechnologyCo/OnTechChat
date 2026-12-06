package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	maxAISchedulesPerUser    = 20
	minScheduleIntervalMins  = 5
	maxScheduleIntervalMins  = 43200 // 30 days
	aiScheduleTickInterval   = 15 * time.Second
)

type AISchedule struct {
	ID              string `json:"id"`
	OwnerID         string `json:"owner_id"`
	RoomID          string `json:"room_id"`
	Title           string `json:"title"`
	Prompt          string `json:"prompt"`
	ScheduleType    string `json:"schedule_type"` // interval, daily, weekdays, weekly, monthly, once
	IntervalMinutes int    `json:"interval_minutes,omitempty"`
	TimeOfDay       string `json:"time_of_day,omitempty"` // "HH:MM" (KST)
	Weekdays        []int  `json:"weekdays,omitempty"`    // 0=Sun..6=Sat
	DayOfMonth      int    `json:"day_of_month,omitempty"`
	Enabled         bool   `json:"enabled"`
	NextRunAt       int64  `json:"next_run_at"`
	LastRunAt       int64  `json:"last_run_at,omitempty"`
	LastJobID       string `json:"last_job_id,omitempty"`
	LastStatus      string `json:"last_status,omitempty"`
	RunCount        int    `json:"run_count,omitempty"`
	CreatedAt       int64  `json:"created_at"`
	UpdatedAt       int64  `json:"updated_at"`
}

func validScheduleType(t string) bool {
	switch t {
	case "interval", "daily", "weekdays", "weekly", "monthly", "once":
		return true
	default:
		return false
	}
}

func parseTimeOfDayHHMM(raw string) (hour, min int, normalized string, err error) {
	s := strings.TrimSpace(raw)
	parts := strings.Split(s, ":")
	if len(parts) != 2 {
		return 0, 0, "", bad("실행 시각은 HH:MM(24시간제, 예: 09:00) 형식으로 지정하세요.")
	}
	h, e1 := strconv.Atoi(parts[0])
	m, e2 := strconv.Atoi(parts[1])
	if e1 != nil || e2 != nil || h < 0 || h > 23 || m < 0 || m > 59 {
		return 0, 0, "", bad("실행 시각은 00:00~23:59 범위여야 합니다.")
	}
	return h, m, fmt.Sprintf("%02d:%02d", h, m), nil
}

func parseOnceRunTime(raw string, nowTime time.Time) (time.Time, error) {
	s := strings.TrimSpace(raw)
	loc := kstLocation()
	for _, layout := range []string{
		time.RFC3339,
		"2006-01-02 15:04:05",
		"2006-01-02 15:04",
		"2006-01-02T15:04:05",
		"2006-01-02T15:04",
	} {
		var parsed time.Time
		var err error
		if layout == time.RFC3339 {
			parsed, err = time.Parse(layout, s)
		} else {
			parsed, err = time.ParseInLocation(layout, s, loc)
		}
		if err == nil {
			if !parsed.After(nowTime) {
				return time.Time{}, bad("1회 예약 시각은 현재 시각 이후여야 합니다.")
			}
			return parsed.In(loc), nil
		}
	}
	// Also accept HH:MM as next occurrence of that time today/tomorrow.
	if h, m, _, err := parseTimeOfDayHHMM(s); err == nil {
		cur := nowTime.In(loc)
		cand := time.Date(cur.Year(), cur.Month(), cur.Day(), h, m, 0, 0, loc)
		if !cand.After(cur) {
			cand = cand.AddDate(0, 0, 1)
		}
		return cand, nil
	}
	return time.Time{}, bad("1회 예약 시각은 YYYY-MM-DD HH:MM 또는 HH:MM(KST) 형식으로 지정하세요.")
}

func normalizeScheduleWeekdays(days []int) ([]int, error) {
	if len(days) == 0 {
		return []int{int(time.Monday)}, nil
	}
	seen := map[int]bool{}
	out := make([]int, 0, len(days))
	for _, d := range days {
		if d < 0 || d > 6 {
			return nil, bad("요일 값은 0(일)~6(토) 사이여야 합니다.")
		}
		if !seen[d] {
			seen[d] = true
			out = append(out, d)
		}
	}
	sort.Ints(out)
	return out, nil
}

func daysInMonth(year int, month time.Month, loc *time.Location) int {
	return time.Date(year, month+1, 0, 0, 0, 0, 0, loc).Day()
}

func computeNextScheduleRun(s AISchedule, after time.Time) (int64, error) {
	loc := kstLocation()
	cur := after.In(loc)
	switch s.ScheduleType {
	case "interval":
		mins := s.IntervalMinutes
		if mins < minScheduleIntervalMins || mins > maxScheduleIntervalMins {
			return 0, bad(fmt.Sprintf("반복 간격은 %d분~%d분 사이여야 합니다.", minScheduleIntervalMins, maxScheduleIntervalMins))
		}
		return cur.Add(time.Duration(mins) * time.Minute).Unix(), nil
	case "daily":
		h, m, _, err := parseTimeOfDayHHMM(s.TimeOfDay)
		if err != nil {
			return 0, err
		}
		cand := time.Date(cur.Year(), cur.Month(), cur.Day(), h, m, 0, 0, loc)
		if !cand.After(cur) {
			cand = cand.AddDate(0, 0, 1)
		}
		return cand.Unix(), nil
	case "weekdays":
		h, m, _, err := parseTimeOfDayHHMM(s.TimeOfDay)
		if err != nil {
			return 0, err
		}
		cand := time.Date(cur.Year(), cur.Month(), cur.Day(), h, m, 0, 0, loc)
		if !cand.After(cur) {
			cand = cand.AddDate(0, 0, 1)
		}
		for cand.Weekday() == time.Saturday || cand.Weekday() == time.Sunday {
			cand = cand.AddDate(0, 0, 1)
		}
		return cand.Unix(), nil
	case "weekly":
		h, m, _, err := parseTimeOfDayHHMM(s.TimeOfDay)
		if err != nil {
			return 0, err
		}
		days, err := normalizeScheduleWeekdays(s.Weekdays)
		if err != nil {
			return 0, err
		}
		allowed := map[int]bool{}
		for _, d := range days {
			allowed[d] = true
		}
		cand := time.Date(cur.Year(), cur.Month(), cur.Day(), h, m, 0, 0, loc)
		if !cand.After(cur) {
			cand = cand.AddDate(0, 0, 1)
		}
		for i := 0; i < 8; i++ {
			if allowed[int(cand.Weekday())] {
				return cand.Unix(), nil
			}
			cand = cand.AddDate(0, 0, 1)
		}
		return 0, bad("다음 주간 실행 시각을 계산하지 못했습니다.")
	case "monthly":
		h, m, _, err := parseTimeOfDayHHMM(s.TimeOfDay)
		if err != nil {
			return 0, err
		}
		dom := s.DayOfMonth
		if dom < 1 || dom > 31 {
			return 0, bad("매월 실행 날짜는 1~31일 사이여야 합니다.")
		}
		year, month := cur.Year(), cur.Month()
		for offset := 0; offset < 2; offset++ {
			tMonth := time.Date(year, month+time.Month(offset), 1, 0, 0, 0, 0, loc)
			day := dom
			lastDay := daysInMonth(tMonth.Year(), tMonth.Month(), loc)
			if day > lastDay {
				day = lastDay
			}
			cand := time.Date(tMonth.Year(), tMonth.Month(), day, h, m, 0, 0, loc)
			if cand.After(cur) {
				return cand.Unix(), nil
			}
		}
		return 0, bad("다음 월간 실행 시각을 계산하지 못했습니다.")
	case "once":
		if s.NextRunAt > cur.Unix() {
			return s.NextRunAt, nil
		}
		return 0, nil
	default:
		return 0, bad("지원하지 않는 예약 유형입니다.")
	}
}

func formatKoreanWeekday(d int) string {
	names := []string{"일", "월", "화", "수", "목", "금", "토"}
	if d < 0 || d >= len(names) {
		return ""
	}
	return names[d]
}

func formatAIScheduleSummary(s AISchedule) string {
	switch s.ScheduleType {
	case "interval":
		if s.IntervalMinutes >= 60 && s.IntervalMinutes%60 == 0 {
			return fmt.Sprintf("%d시간마다", s.IntervalMinutes/60)
		}
		return fmt.Sprintf("%d분마다", s.IntervalMinutes)
	case "daily":
		return fmt.Sprintf("매일 %s", s.TimeOfDay)
	case "weekdays":
		return fmt.Sprintf("평일 %s", s.TimeOfDay)
	case "weekly":
		labels := make([]string, 0, len(s.Weekdays))
		for _, d := range s.Weekdays {
			if name := formatKoreanWeekday(d); name != "" {
				labels = append(labels, name)
			}
		}
		return fmt.Sprintf("매주 %s요일 %s", strings.Join(labels, "·"), s.TimeOfDay)
	case "monthly":
		return fmt.Sprintf("매달 %d일 %s", s.DayOfMonth, s.TimeOfDay)
	case "once":
		if s.NextRunAt > 0 {
			return "1회 " + time.Unix(s.NextRunAt, 0).In(kstLocation()).Format("2006-01-02 15:04")
		}
		return "1회 예약"
	default:
		return s.ScheduleType
	}
}

func publicAISchedule(s AISchedule) map[string]any {
	loc := kstLocation()
	nextText := ""
	if s.Enabled && s.NextRunAt > 0 {
		nextText = time.Unix(s.NextRunAt, 0).In(loc).Format("2006-01-02 15:04 KST")
	}
	lastText := ""
	if s.LastRunAt > 0 {
		lastText = time.Unix(s.LastRunAt, 0).In(loc).Format("2006-01-02 15:04 KST")
	}
	return map[string]any{
		"id":               s.ID,
		"title":            s.Title,
		"prompt":           s.Prompt,
		"schedule_type":    s.ScheduleType,
		"schedule_summary": formatAIScheduleSummary(s),
		"interval_minutes": s.IntervalMinutes,
		"time_of_day":      s.TimeOfDay,
		"weekdays":         s.Weekdays,
		"day_of_month":     s.DayOfMonth,
		"enabled":          s.Enabled,
		"next_run_at":      s.NextRunAt,
		"next_run_text":    nextText,
		"last_run_at":      s.LastRunAt,
		"last_run_text":    lastText,
		"last_status":      s.LastStatus,
		"run_count":        s.RunCount,
	}
}

func findOwnerAISchedule(st *State, ownerID, rawTarget string) (AISchedule, error) {
	q := strings.TrimSpace(rawTarget)
	if q == "" {
		return AISchedule{}, bad("대상 예약 작업의 ID 또는 제목을 지정하세요.")
	}
	if s, ok := st.AISchedules[q]; ok && s.OwnerID == ownerID {
		return s, nil
	}
	low := strings.ToLower(q)
	exactMatches := []AISchedule{}
	partialMatches := []AISchedule{}
	for _, s := range st.AISchedules {
		if s.OwnerID != ownerID {
			continue
		}
		tl := strings.ToLower(strings.TrimSpace(s.Title))
		if tl == low {
			exactMatches = append(exactMatches, s)
		} else if strings.Contains(tl, low) {
			partialMatches = append(partialMatches, s)
		}
	}
	if len(exactMatches) == 1 {
		return exactMatches[0], nil
	}
	if len(exactMatches) == 0 && len(partialMatches) == 1 {
		return partialMatches[0], nil
	}
	if len(exactMatches) > 1 || len(partialMatches) > 1 {
		return AISchedule{}, bad("일치하는 예약 작업이 여러 개입니다. schedule.list로 정확한 ID를 확인하세요.")
	}
	return AISchedule{}, notfound()
}

func (m *agentJobManager) toolScheduleCreate(q AgentJob, call AgentToolCall) AgentToolResult {
	res := AgentToolResult{ID: call.ID, Name: call.Name}
	title := strings.TrimSpace(call.Target)
	prompt := strings.TrimSpace(call.Content)
	stype := strings.ToLower(strings.TrimSpace(call.ScheduleType))
	if !utf8.ValidString(title) || title == "" || len([]rune(title)) > 80 {
		res.Summary = "예약 작업 제목(target)은 1~80자여야 합니다."
		return res
	}
	if !utf8.ValidString(prompt) || prompt == "" || len(prompt) > 4000 {
		res.Summary = "예약 실행 지시(content)는 1~4000바이트여야 합니다."
		return res
	}
	if !validScheduleType(stype) {
		res.Summary = "schedule_type은 interval, daily, weekdays, weekly, monthly, once 중 하나여야 합니다."
		return res
	}
	nowTime := time.Unix(now(), 0)
	sched := AISchedule{
		ID:           "sch-" + randomID()[:12],
		OwnerID:      q.OwnerID,
		RoomID:       q.RoomID,
		Title:        title,
		Prompt:       prompt,
		ScheduleType: stype,
		Enabled:      true,
		CreatedAt:    nowTime.Unix(),
		UpdatedAt:    nowTime.Unix(),
	}
	var err error
	switch stype {
	case "interval":
		sched.IntervalMinutes = call.IntervalMinutes
		sched.NextRunAt, err = computeNextScheduleRun(sched, nowTime)
	case "daily", "weekdays":
		_, _, norm, e := parseTimeOfDayHHMM(call.ScheduleTime)
		if e != nil {
			err = e
			break
		}
		sched.TimeOfDay = norm
		sched.NextRunAt, err = computeNextScheduleRun(sched, nowTime)
	case "weekly":
		_, _, norm, e := parseTimeOfDayHHMM(call.ScheduleTime)
		if e != nil {
			err = e
			break
		}
		days, e := normalizeScheduleWeekdays(call.Weekdays)
		if e != nil {
			err = e
			break
		}
		sched.TimeOfDay = norm
		sched.Weekdays = days
		sched.NextRunAt, err = computeNextScheduleRun(sched, nowTime)
	case "monthly":
		_, _, norm, e := parseTimeOfDayHHMM(call.ScheduleTime)
		if e != nil {
			err = e
			break
		}
		sched.TimeOfDay = norm
		sched.DayOfMonth = call.DayOfMonth
		sched.NextRunAt, err = computeNextScheduleRun(sched, nowTime)
	case "once":
		runAt, e := parseOnceRunTime(call.ScheduleTime, nowTime)
		if e != nil {
			err = e
			break
		}
		sched.TimeOfDay = runAt.Format("2006-01-02 15:04")
		sched.NextRunAt = runAt.Unix()
	}
	if err != nil {
		res.Summary = publicAgentError(err)
		return res
	}
	err = m.app.store.update(func(st *State) error {
		u, ok := st.Users[q.OwnerID]
		if !ok || u.Disabled {
			return forbidden()
		}
		if st.AISchedules == nil {
			st.AISchedules = map[string]AISchedule{}
		}
		count := 0
		for _, existing := range st.AISchedules {
			if existing.OwnerID == q.OwnerID {
				count++
			}
		}
		if count >= maxAISchedulesPerUser {
			return bad(fmt.Sprintf("사용자당 예약 작업은 최대 %d개까지 등록할 수 있습니다.", maxAISchedulesPerUser))
		}
		st.AISchedules[sched.ID] = sched
		appendAudit(st, AuditEvent{ActorID: q.OwnerID, Action: "ai.schedule.create", ResourceType: "ai_schedule", ResourceID: sched.ID, Result: "allowed"})
		return nil
	})
	if err != nil {
		res.Summary = publicAgentError(err)
		return res
	}
	m.app.hub.publish([]string{q.OwnerID}, "")
	raw, _ := json.Marshal(publicAISchedule(sched))
	res.OK = true
	res.Summary = fmt.Sprintf("예약 작업 「%s」(%s) 등록 완료", sched.Title, formatAIScheduleSummary(sched))
	res.Output = string(raw)
	return res
}

func (m *agentJobManager) toolScheduleList(q AgentJob) AgentToolResult {
	res := AgentToolResult{Name: "schedule.list"}
	items := []map[string]any{}
	_ = m.app.store.view(func(st *State) error {
		list := []AISchedule{}
		for _, s := range st.AISchedules {
			if s.OwnerID == q.OwnerID {
				list = append(list, s)
			}
		}
		sort.Slice(list, func(i, j int) bool { return list[i].CreatedAt < list[j].CreatedAt })
		for _, s := range list {
			items = append(items, publicAISchedule(s))
		}
		return nil
	})
	raw, _ := json.Marshal(items)
	res.OK = true
	res.Summary = fmt.Sprintf("예약 작업 %d개 조회 완료", len(items))
	res.Output = string(raw)
	return res
}

func (m *agentJobManager) toolScheduleUpdate(q AgentJob, call AgentToolCall) AgentToolResult {
	res := AgentToolResult{ID: call.ID, Name: call.Name}
	var updated AISchedule
	err := m.app.store.update(func(st *State) error {
		sched, err := findOwnerAISchedule(st, q.OwnerID, call.Target)
		if err != nil {
			return err
		}
		nowTime := time.Unix(now(), 0)
		action := strings.ToLower(strings.TrimSpace(call.Action))
		switch action {
		case "enable":
			sched.Enabled = true
		case "disable":
			sched.Enabled = false
		case "", "none", "update":
		default:
			return bad("schedule.update action은 enable, disable, update 중 하나여야 합니다.")
		}
		if strings.TrimSpace(call.Content) != "" {
			if len(call.Content) > 4000 || !utf8.ValidString(call.Content) {
				return bad("예약 실행 지시는 4000바이트 이하의 유효한 텍스트여야 합니다.")
			}
			sched.Prompt = strings.TrimSpace(call.Content)
		}
		if stype := strings.ToLower(strings.TrimSpace(call.ScheduleType)); stype != "" && stype != "none" {
			if !validScheduleType(stype) {
				return bad("지원하지 않는 schedule_type입니다.")
			}
			sched.ScheduleType = stype
		}
		if call.IntervalMinutes > 0 {
			sched.IntervalMinutes = call.IntervalMinutes
		}
		if strings.TrimSpace(call.ScheduleTime) != "" {
			if sched.ScheduleType == "once" {
				runAt, e := parseOnceRunTime(call.ScheduleTime, nowTime)
				if e != nil {
					return e
				}
				sched.TimeOfDay = runAt.Format("2006-01-02 15:04")
				sched.NextRunAt = runAt.Unix()
			} else {
				_, _, norm, e := parseTimeOfDayHHMM(call.ScheduleTime)
				if e != nil {
					return e
				}
				sched.TimeOfDay = norm
			}
		}
		if len(call.Weekdays) > 0 {
			days, e := normalizeScheduleWeekdays(call.Weekdays)
			if e != nil {
				return e
			}
			sched.Weekdays = days
		}
		if call.DayOfMonth > 0 {
			sched.DayOfMonth = call.DayOfMonth
		}
		if sched.Enabled && sched.ScheduleType != "once" {
			nextRun, e := computeNextScheduleRun(sched, nowTime)
			if e != nil {
				return e
			}
			sched.NextRunAt = nextRun
		}
		sched.UpdatedAt = nowTime.Unix()
		st.AISchedules[sched.ID] = sched
		updated = sched
		appendAudit(st, AuditEvent{ActorID: q.OwnerID, Action: "ai.schedule.update", ResourceType: "ai_schedule", ResourceID: sched.ID, Result: "allowed"})
		return nil
	})
	if err != nil {
		res.Summary = publicAgentError(err)
		return res
	}
	m.app.hub.publish([]string{q.OwnerID}, "")
	raw, _ := json.Marshal(publicAISchedule(updated))
	res.OK = true
	stateText := "활성"
	if !updated.Enabled {
		stateText = "일시 중지"
	}
	res.Summary = fmt.Sprintf("예약 작업 「%s」 수정 완료 (%s · %s)", updated.Title, stateText, formatAIScheduleSummary(updated))
	res.Output = string(raw)
	return res
}

func (m *agentJobManager) toolScheduleDelete(q AgentJob, call AgentToolCall) AgentToolResult {
	res := AgentToolResult{ID: call.ID, Name: call.Name}
	var deletedTitle string
	err := m.app.store.update(func(st *State) error {
		sched, err := findOwnerAISchedule(st, q.OwnerID, call.Target)
		if err != nil {
			return err
		}
		deletedTitle = sched.Title
		delete(st.AISchedules, sched.ID)
		appendAudit(st, AuditEvent{ActorID: q.OwnerID, Action: "ai.schedule.delete", ResourceType: "ai_schedule", ResourceID: sched.ID, Result: "allowed"})
		return nil
	})
	if err != nil {
		res.Summary = publicAgentError(err)
		return res
	}
	m.app.hub.publish([]string{q.OwnerID}, "")
	res.OK = true
	res.Summary = fmt.Sprintf("예약 작업 「%s」을(를) 삭제했습니다.", deletedTitle)
	res.Output = fmt.Sprintf(`{"deleted":true,"title":%q}`, deletedTitle)
	return res
}

// REST APIs so users can also view, pause/resume, or delete their own schedules in UI.
func (a *App) listAISchedules(w http.ResponseWriter, r *http.Request, u User) {
	items := []map[string]any{}
	_ = a.store.view(func(st *State) error {
		list := []AISchedule{}
		for _, s := range st.AISchedules {
			if s.OwnerID == u.ID {
				list = append(list, s)
			}
		}
		sort.Slice(list, func(i, j int) bool { return list[i].CreatedAt < list[j].CreatedAt })
		for _, s := range list {
			items = append(items, publicAISchedule(s))
		}
		return nil
	})
	respond(w, 200, map[string]any{"schedules": items})
}

func (a *App) updateAIScheduleHTTP(w http.ResponseWriter, r *http.Request, u User) {
	id := strings.TrimSpace(r.PathValue("id"))
	var in struct {
		Enabled *bool `json:"enabled"`
	}
	if err := decode(w, r, &in); err != nil {
		fail(w, err)
		return
	}
	var updated AISchedule
	err := a.store.update(func(st *State) error {
		s, ok := st.AISchedules[id]
		if !ok || s.OwnerID != u.ID {
			return notfound()
		}
		nowTime := time.Unix(now(), 0)
		if in.Enabled != nil {
			s.Enabled = *in.Enabled
			if s.Enabled && s.ScheduleType != "once" {
				nextRun, e := computeNextScheduleRun(s, nowTime)
				if e != nil {
					return e
				}
				s.NextRunAt = nextRun
			}
		}
		s.UpdatedAt = nowTime.Unix()
		st.AISchedules[id] = s
		updated = s
		return nil
	})
	if err != nil {
		fail(w, err)
		return
	}
	a.hub.publish([]string{u.ID}, "")
	respond(w, 200, publicAISchedule(updated))
}

func (a *App) deleteAIScheduleHTTP(w http.ResponseWriter, r *http.Request, u User) {
	id := strings.TrimSpace(r.PathValue("id"))
	err := a.store.update(func(st *State) error {
		s, ok := st.AISchedules[id]
		if !ok || s.OwnerID != u.ID {
			return notfound()
		}
		delete(st.AISchedules, id)
		return nil
	})
	if err != nil {
		fail(w, err)
		return
	}
	a.hub.publish([]string{u.ID}, "")
	respond(w, 200, map[string]bool{"ok": true})
}

func (a *App) aiScheduleLoop() {
	ticker := time.NewTicker(aiScheduleTickInterval)
	defer ticker.Stop()
	for {
		select {
		case <-a.ctx.Done():
			return
		case <-ticker.C:
			a.fireDueAISchedules(now())
		}
	}
}

func (a *App) fireDueAISchedules(nowUnix int64) int {
	if !a.cfg.AI.Enabled || a.agentJobs == nil {
		return 0
	}
	type dueEntry struct {
		sched AISchedule
		owner User
		room  Room
	}
	due := []dueEntry{}
	_ = a.store.view(func(st *State) error {
		for _, s := range st.AISchedules {
			if !s.Enabled || s.NextRunAt <= 0 || s.NextRunAt > nowUnix {
				continue
			}
			owner, ok := st.Users[s.OwnerID]
			if !ok || owner.Disabled || !canUseAgentConfig(a, owner) {
				continue
			}
			// Skip overlapping execution if previous scheduled job is still active.
			if s.LastJobID != "" {
				if prev, pok := st.AgentJobs[s.LastJobID]; pok && (prev.Status == agentQueued || prev.Status == agentPlanning || prev.Status == agentRunning) {
					continue
				}
			}
			// Find user's AI room (prefer original room, fall back to default AI room).
			room, rok := st.Rooms[s.RoomID]
			if !rok || room.Kind != "ai" || room.OwnerID != owner.ID || len(room.Members) != 1 {
				defID := st.AIDefaultRooms[aiDefaultRoomKey(owner.ID, defaultAIProfileID)]
				room, rok = st.Rooms[defID]
				if !rok || room.Kind != "ai" || room.OwnerID != owner.ID || len(room.Members) != 1 {
					continue
				}
			}
			// If room is currently busy with an active user request, wait for next tick rather than skipping.
			if _, busy := activeAIRequest(st, room.ID); busy {
				continue
			}
			if _, busy := activeAgentJobForRoom(st, room.ID); busy {
				continue
			}
			due = append(due, dueEntry{sched: s, owner: owner, room: room})
		}
		return nil
	})
	sort.Slice(due, func(i, j int) bool { return due[i].sched.NextRunAt < due[j].sched.NextRunAt })

	fired := 0
	firedRooms := map[string]bool{}
	for _, entry := range due {
		if firedRooms[entry.room.ID] {
			continue
		}
		if entry.room.HiddenFor[entry.owner.ID] {
			_ = a.reopenRoomInList(entry.room.ID, entry.owner.ID)
		}
		triggerText := fmt.Sprintf("⏰ [예약 작업 · %s (%s)]\n%s", entry.sched.Title, formatAIScheduleSummary(entry.sched), entry.sched.Prompt)
		clientID := fmt.Sprintf("sch-%s-%d", entry.sched.ID, entry.sched.NextRunAt)
		if len(clientID) > 96 {
			clientID = clientID[:96]
		}
		_, job, created, err := a.enqueueAutomaticAgentJob(entry.room, entry.owner, triggerText, clientID)
		if err != nil {
			// If temporarily busy (409/429/503), keep NextRunAt due to retry on next tick.
			var ce codedAPIError
			if errorsAsCodedStatus(err, &ce) && (ce.status == 409 || ce.status == 429 || ce.status == 503) {
				continue
			}
			var ae apiError
			if errorsAsAPIStatus(err, &ae) && (ae.status == 409 || ae.status == 429 || ae.status == 503) {
				continue
			}
			// Permanent configuration/provider failure: advance NextRunAt so we don't spin every 15s.
			_ = a.store.update(func(st *State) error {
				s, ok := st.AISchedules[entry.sched.ID]
				if !ok {
					return errUnchanged
				}
				s.LastStatus = "error: " + publicAgentError(err)
				s.UpdatedAt = nowUnix
				if s.ScheduleType == "once" {
					s.Enabled = false
					s.NextRunAt = 0
				} else if nextRun, nErr := computeNextScheduleRun(s, time.Unix(nowUnix, 0)); nErr == nil {
					s.NextRunAt = nextRun
				}
				st.AISchedules[s.ID] = s
				return nil
			})
			continue
		}
		_ = a.store.update(func(st *State) error {
			s, ok := st.AISchedules[entry.sched.ID]
			if !ok {
				return errUnchanged
			}
			s.RoomID = entry.room.ID
			s.LastRunAt = nowUnix
			s.LastJobID = job.ID
			s.LastStatus = "triggered"
			s.RunCount++
			s.UpdatedAt = nowUnix
			if s.ScheduleType == "once" {
				s.Enabled = false
				s.NextRunAt = 0
			} else if nextRun, nErr := computeNextScheduleRun(s, time.Unix(nowUnix, 0)); nErr == nil {
				s.NextRunAt = nextRun
			}
			st.AISchedules[s.ID] = s
			appendAudit(st, AuditEvent{ActorID: entry.owner.ID, Action: "ai.schedule.fire", ResourceType: "ai_schedule", ResourceID: s.ID, JobID: job.ID, Result: "allowed"})
			return nil
		})
		a.changed(entry.room.ID)
		if created {
			a.agentJobs.wake()
		}
		firedRooms[entry.room.ID] = true
		fired++
	}
	return fired
}

func errorsAsCodedStatus(err error, dst *codedAPIError) bool {
	return errors.As(err, dst)
}

func errorsAsAPIStatus(err error, dst *apiError) bool {
	return errors.As(err, dst)
}
