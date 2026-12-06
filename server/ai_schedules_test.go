package server

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestAIScheduleComputeNextRun(t *testing.T) {
	loc := kstLocation()
	// Friday 2026-12-04 10:00 KST
	fri10 := time.Date(2026, 12, 4, 10, 0, 0, 0, loc)

	// 1. interval
	next, err := computeNextScheduleRun(AISchedule{ScheduleType: "interval", IntervalMinutes: 30}, fri10)
	if err != nil {
		t.Fatalf("interval failed: %v", err)
	}
	if got := time.Unix(next, 0).In(loc).Format("2006-01-02 15:04"); got != "2026-12-04 10:30" {
		t.Fatalf("interval got %s, want 2026-12-04 10:30", got)
	}
	if _, err := computeNextScheduleRun(AISchedule{ScheduleType: "interval", IntervalMinutes: 2}, fri10); err == nil {
		t.Fatal("expected error for interval < 5 minutes")
	}

	// 2. daily (earlier than current time rolls to tomorrow)
	next, err = computeNextScheduleRun(AISchedule{ScheduleType: "daily", TimeOfDay: "09:00"}, fri10)
	if err != nil {
		t.Fatalf("daily failed: %v", err)
	}
	if got := time.Unix(next, 0).In(loc).Format("2006-01-02 15:04"); got != "2026-12-05 09:00" {
		t.Fatalf("daily got %s, want 2026-12-05 09:00", got)
	}

	// 3. weekdays (Friday 10:00 asking for 09:00 -> Monday 2026-12-07 09:00)
	next, err = computeNextScheduleRun(AISchedule{ScheduleType: "weekdays", TimeOfDay: "09:00"}, fri10)
	if err != nil {
		t.Fatalf("weekdays failed: %v", err)
	}
	if got := time.Unix(next, 0).In(loc).Format("2006-01-02 15:04"); got != "2026-12-07 09:00" {
		t.Fatalf("weekdays got %s, want 2026-12-07 09:00", got)
	}

	// 4. weekly (Sunday=0, Wednesday=3 -> Sunday 2026-12-06 08:30)
	next, err = computeNextScheduleRun(AISchedule{ScheduleType: "weekly", TimeOfDay: "08:30", Weekdays: []int{0, 3}}, fri10)
	if err != nil {
		t.Fatalf("weekly failed: %v", err)
	}
	if got := time.Unix(next, 0).In(loc).Format("2006-01-02 15:04"); got != "2026-12-06 08:30" {
		t.Fatalf("weekly got %s, want 2026-12-06 08:30", got)
	}

	// 5. monthly clamping (Jan 31 12:00 KST -> Feb 28 09:00 KST in non-leap year 2026)
	jan31 := time.Date(2026, 1, 31, 12, 0, 0, 0, loc)
	next, err = computeNextScheduleRun(AISchedule{ScheduleType: "monthly", TimeOfDay: "09:00", DayOfMonth: 31}, jan31)
	if err != nil {
		t.Fatalf("monthly failed: %v", err)
	}
	if got := time.Unix(next, 0).In(loc).Format("2006-01-02 15:04"); got != "2026-02-28 09:00" {
		t.Fatalf("monthly clamp got %s, want 2026-02-28 09:00", got)
	}
}

func TestAIScheduleToolsIsolationAndHTTP(t *testing.T) {
	dir := t.TempDir()
	cfg := defaults()
	cfg.DataDir = dir
	cfg.AI.Enabled = true
	cfg.AI.Providers = []AIProviderConfig{
		{ID: "p1", Name: "Antigravity", Type: "antigravity_cli", Enabled: true, Executable: "agy"},
	}
	cfg.AI.Models = []AIModelConfig{
		{ID: "m1", Name: "Gemini", ProviderID: "p1", Model: "gemini-4-neon-medium", Enabled: true},
	}
	cfg.AI.DefaultModelID = "m1"

	app, err := newApp(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer app.Close()

	var aliceID, bobID string
	var aliceToken, bobToken string
	if err := app.store.update(func(st *State) error {
		alice := User{ID: "u-alice", Username: "alice", DisplayName: "앨리스", Role: roleUser}
		bob := User{ID: "u-bob", Username: "bob", DisplayName: "밥", Role: roleUser}
		st.Users[alice.ID] = alice
		st.Users[bob.ID] = bob
		aliceID, bobID = alice.ID, bob.ID
		aliceToken = strings.Repeat("a", 40)
		bobToken = strings.Repeat("b", 40)
		st.Sessions[digest(aliceToken)] = Session{UserID: alice.ID, Persistent: true, Expires: now() + 3600}
		st.Sessions[digest(bobToken)] = Session{UserID: bob.ID, Persistent: true, Expires: now() + 3600}
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	aliceJob := AgentJob{ID: "job-a", OwnerID: aliceID, RoomID: "room-a", ProjectID: "proj-a"}
	bobJob := AgentJob{ID: "job-b", OwnerID: bobID, RoomID: "room-b", ProjectID: "proj-b"}
	proj := AgentProject{ID: "proj-a", OwnerID: aliceID, StorageKey: "auto-alice"}

	// Create schedule for Alice via agent tool
	res := app.agentJobs.executeTool(context.Background(), aliceJob, proj, AgentToolCall{
		ID:           "s1",
		Name:         "schedule.create",
		Target:       "아침 날씨 브리핑",
		Content:      "오늘 서울 날씨와 주요 일정을 요약해줘",
		ScheduleType: "daily",
		ScheduleTime: "08:30",
	})
	if !res.OK || !strings.Contains(res.Output, `"schedule_summary":"매일 08:30"`) {
		t.Fatalf("schedule.create failed: %+v", res)
	}
	var created map[string]any
	if err := json.Unmarshal([]byte(res.Output), &created); err != nil {
		t.Fatal(err)
	}
	schedID, _ := created["id"].(string)
	if schedID == "" {
		t.Fatalf("missing schedule id in output: %s", res.Output)
	}

	// Bob must not see Alice's schedule
	bobList := app.agentJobs.executeTool(context.Background(), bobJob, proj, AgentToolCall{ID: "s2", Name: "schedule.list"})
	if !bobList.OK || bobList.Output != "[]" {
		t.Fatalf("bob should not see alice schedules: %+v", bobList)
	}
	// Bob must not be able to update or delete Alice's schedule
	bobDel := app.agentJobs.executeTool(context.Background(), bobJob, proj, AgentToolCall{ID: "s3", Name: "schedule.delete", Target: schedID})
	if bobDel.OK {
		t.Fatalf("bob unexpectedly deleted alice schedule: %+v", bobDel)
	}

	// Alice updates schedule via tool (pause + change time)
	upd := app.agentJobs.executeTool(context.Background(), aliceJob, proj, AgentToolCall{
		ID:           "s4",
		Name:         "schedule.update",
		Target:       "아침 날씨 브리핑",
		Action:       "disable",
		ScheduleTime: "09:15",
	})
	if !upd.OK || !strings.Contains(upd.Output, `"enabled":false`) || !strings.Contains(upd.Output, `"time_of_day":"09:15"`) {
		t.Fatalf("schedule.update failed: %+v", upd)
	}

	// Verify HTTP endpoints with isolation
	h := app.Handler()
	req := httptest.NewRequest("GET", "http://127.0.0.1:8787/api/ai/schedules", nil)
	req.Header.Set("Authorization", "Bearer "+aliceToken)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), schedID) {
		t.Fatalf("GET /api/ai/schedules failed: %d %s", rec.Code, rec.Body.String())
	}

	// Bob PATCH on Alice's schedule -> 404
	patchBody := bytes.NewBufferString(`{"enabled":true}`)
	req = httptest.NewRequest("PATCH", "http://127.0.0.1:8787/api/ai/schedules/"+schedID, patchBody)
	req.Header.Set("Authorization", "Bearer "+bobToken)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-OnTech-Request", "1")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for cross-user PATCH, got %d %s", rec.Code, rec.Body.String())
	}

	// Alice PATCH to re-enable -> 200
	req = httptest.NewRequest("PATCH", "http://127.0.0.1:8787/api/ai/schedules/"+schedID, bytes.NewBufferString(`{"enabled":true}`))
	req.Header.Set("Authorization", "Bearer "+aliceToken)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-OnTech-Request", "1")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"enabled":true`) {
		t.Fatalf("alice PATCH failed: %d %s", rec.Code, rec.Body.String())
	}

	// Alice DELETE -> 200
	req = httptest.NewRequest("DELETE", "http://127.0.0.1:8787/api/ai/schedules/"+schedID, nil)
	req.Header.Set("Authorization", "Bearer "+aliceToken)
	req.Header.Set("X-OnTech-Request", "1")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("alice DELETE failed: %d %s", rec.Code, rec.Body.String())
	}
}

func TestAIScheduleFireDueEnqueuesJobAndAdvances(t *testing.T) {
	dir := t.TempDir()
	cfg := defaults()
	cfg.DataDir = dir
	cfg.AI.Enabled = true
	cfg.AI.Providers = []AIProviderConfig{
		{ID: "p1", Name: "Antigravity", Type: "antigravity_cli", Enabled: true, Executable: "agy"},
	}
	cfg.AI.Models = []AIModelConfig{
		{ID: "m1", Name: "Gemini", ProviderID: "p1", Model: "gemini-4-neon-medium", Enabled: true},
	}
	cfg.AI.DefaultModelID = "m1"

	app, err := newApp(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer app.Close()

	baseNow := now()
	var alice User
	if err := app.store.update(func(st *State) error {
		alice = User{ID: "u-alice", Username: "alice", DisplayName: "앨리스", Role: roleUser}
		st.Users[alice.ID] = alice
		aiRoom := Room{
			ID:        "room-ai-alice",
			Kind:      "ai",
			Name:      "온테크 AI",
			OwnerID:   alice.ID,
			Members:   map[string]int64{alice.ID: baseNow - 3600},
			Created:   baseNow - 3600,
			AIModelID: "m1",
		}
		st.Rooms[aiRoom.ID] = aiRoom
		if st.AIDefaultRooms == nil {
			st.AIDefaultRooms = map[string]string{}
		}
		st.AIDefaultRooms[aiDefaultRoomKey(alice.ID, defaultAIProfileID)] = aiRoom.ID
		st.AISchedules["sch-recur"] = AISchedule{
			ID:              "sch-recur",
			OwnerID:         alice.ID,
			RoomID:          aiRoom.ID,
			Title:           "30분 체크",
			Prompt:          "서버 상태를 간단히 확인해줘",
			ScheduleType:    "interval",
			IntervalMinutes: 30,
			Enabled:         true,
			NextRunAt:       baseNow - 5,
			CreatedAt:       baseNow - 3600,
			UpdatedAt:       baseNow - 3600,
		}
		st.AISchedules["sch-once"] = AISchedule{
			ID:           "sch-once",
			OwnerID:      alice.ID,
			RoomID:       aiRoom.ID,
			Title:        "1회 알림",
			Prompt:       "회의 준비 사항을 알려줘",
			ScheduleType: "once",
			Enabled:      true,
			NextRunAt:    baseNow - 1,
			CreatedAt:    baseNow - 600,
			UpdatedAt:    baseNow - 600,
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	// First fire: sch-recur fires into Alice's AI room; sch-once should wait because same room now has an active job!
	fired := app.fireDueAISchedules(baseNow)
	if fired != 1 {
		t.Fatalf("expected 1 schedule fired first (room busy guard), got %d", fired)
	}

	var roomID string
	var recurAfter AISchedule
	var jobCount int
	var msgFound bool
	_ = app.store.view(func(st *State) error {
		recurAfter = st.AISchedules["sch-recur"]
		roomID = recurAfter.RoomID
		jobCount = len(st.AgentJobs)
		for _, m := range st.Messages {
			if m.RoomID == roomID && strings.Contains(m.Text, "⏰ [예약 작업 · 30분 체크") {
				msgFound = true
			}
		}
		return nil
	})
	if jobCount != 1 || !msgFound {
		t.Fatalf("expected 1 agent job and trigger message, got jobs=%d msgFound=%v", jobCount, msgFound)
	}
	if recurAfter.RunCount != 1 || recurAfter.NextRunAt <= baseNow {
		t.Fatalf("recurring schedule did not advance: %+v", recurAfter)
	}

	// Mark active job completed so sch-once can fire next tick
	if err := app.store.update(func(st *State) error {
		for id, j := range st.AgentJobs {
			j.Status = "completed"
			st.AgentJobs[id] = j
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	fired2 := app.fireDueAISchedules(baseNow + 20)
	if fired2 != 1 {
		t.Fatalf("expected sch-once to fire after room became free, got %d", fired2)
	}
	var onceAfter AISchedule
	_ = app.store.view(func(st *State) error {
		onceAfter = st.AISchedules["sch-once"]
		return nil
	})
	if onceAfter.Enabled || onceAfter.NextRunAt != 0 || onceAfter.RunCount != 1 {
		t.Fatalf("once schedule should auto-disable after firing: %+v", onceAfter)
	}
}

func TestAIScheduleDecodeTurnNormalizesNoneScheduleType(t *testing.T) {
	raw := []byte(`{"final":"","tool_calls":[{"id":"c1","name":"schedule.list","path":"","content":"","args":[],"output":"","program_id":"","action":"","target":"","hours":0,"limit":0,"schedule_type":"none","schedule_time":"","interval_minutes":0,"weekdays":[],"day_of_month":0}]}`)
	turn, err := decodeAgentTurn(raw)
	if err != nil {
		t.Fatalf("decodeAgentTurn failed: %v", err)
	}
	if len(turn.ToolCalls) != 1 || turn.ToolCalls[0].ScheduleType != "" {
		t.Fatalf("expected schedule_type normalized to empty, got %+v", turn.ToolCalls)
	}
	if err := validateAgentToolCall(turn.ToolCalls[0]); err != nil {
		t.Fatalf("validateAgentToolCall failed for schedule.list: %v", err)
	}
}

func TestAIMoodCatalogAndPlannerSchemaSync(t *testing.T) {
	if len(aiMoodCatalog) != 60 {
		t.Fatalf("expected 60 AI moods, got %d", len(aiMoodCatalog))
	}
	var schema map[string]any
	if err := json.Unmarshal([]byte(agentPlannerSchema), &schema); err != nil {
		t.Fatalf("invalid agentPlannerSchema: %v", err)
	}
	props := schema["properties"].(map[string]any)
	moodProp := props["ai_mood"].(map[string]any)
	rawEnum := moodProp["enum"].([]any)
	enumSet := map[string]bool{}
	for _, v := range rawEnum {
		s, _ := v.(string)
		if s == "" {
			t.Fatal("empty string found in ai_mood enum")
		}
		if enumSet[s] {
			t.Fatalf("duplicate mood in enum: %s", s)
		}
		enumSet[s] = true
	}
	if !enumSet["none"] {
		t.Fatal("ai_mood enum missing 'none'")
	}
	if len(enumSet) != len(aiMoodCatalog)+1 {
		t.Fatalf("schema enum count (%d) != catalog+none (%d)", len(enumSet), len(aiMoodCatalog)+1)
	}
	for key, spec := range aiMoodCatalog {
		if !enumSet[key] {
			t.Fatalf("mood %q in aiMoodCatalog missing from agentPlannerSchema", key)
		}
		if spec.Label == "" || spec.Emoji == "" {
			t.Fatalf("mood %q missing label or emoji: %+v", key, spec)
		}
		switch spec.Presence {
		case "online", "working", "busy", "away":
		default:
			t.Fatalf("mood %q has invalid presence: %q", key, spec.Presence)
		}
	}
	for _, sample := range []string{"thrilled", "empathetic", "mischievous", "melancholy", "triumphant", "cozy"} {
		turn, err := decodeAgentTurn([]byte(`{"final":"ok","tool_calls":[],"ai_mood":"` + sample + `"}`))
		if err != nil || turn.AIMood != sample {
			t.Fatalf("decodeAgentTurn failed for mood %q: turn=%+v err=%v", sample, turn, err)
		}
	}
}
