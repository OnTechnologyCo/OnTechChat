package server

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestAgentBrowserToolsPermissionsAndBridge(t *testing.T) {
	t.Cleanup(func() {
		activeCLIBridge.mu.Lock()
		activeCLIBridge.port = 0
		activeCLIBridge.secret = ""
		activeCLIBridge.username = ""
		activeCLIBridge.providers = nil
		activeCLIBridge.updatedAt = time.Time{}
		activeCLIBridge.mu.Unlock()
	})

	dir := t.TempDir()
	st, err := openStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	cfg := defaults()
	cfg.DataDir = dir
	a := &App{store: st, cfg: cfg, hub: &Hub{}}
	mgr := &agentJobManager{app: a}

	if err := st.update(func(s *State) error {
		s.Users["u-admin"] = User{ID: "u-admin", Username: "admin", Role: roleSuperadmin}
		s.Users["u-user"] = User{ID: "u-user", Username: "alice", Role: roleUser}
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	// Build a valid test PNG for screenshot attachment verification
	var pngBuf bytes.Buffer
	img := image.NewRGBA(image.Rect(0, 0, 8, 8))
	img.Set(0, 0, color.RGBA{R: 37, G: 99, B: 235, A: 255})
	_ = png.Encode(&pngBuf, img)
	pngB64 := base64.StdEncoding.EncodeToString(pngBuf.Bytes())

	secret := strings.Repeat("b", 40)
	var lastReq bridgeBrowserRequest
	mockTray := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/browser" || r.Header.Get("X-OnTech-Bridge-Secret") != secret {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		_ = json.NewDecoder(r.Body).Decode(&lastReq)
		w.Header().Set("Content-Type", "application/json")
		resp := bridgeBrowserResponse{
			OK:          true,
			Running:     true,
			BrowserName: "Google Chrome",
			TabID:       "tab-1",
			URL:         "https://example.com/dashboard",
			Title:       "Dashboard",
			Text:        "오늘의 공지사항입니다.",
			Elements:    []string{"[@1] <button>새로고침"},
			Message:     "작업 완료",
		}
		if lastReq.Action == "screenshot" {
			resp.ScreenshotB64 = pngB64
		}
		_ = json.NewEncoder(w).Encode(resp)
	}))
	defer mockTray.Close()

	u, _ := url.Parse(mockTray.URL)
	port, _ := strconv.Atoi(u.Port())
	activeCLIBridge.mu.Lock()
	activeCLIBridge.port = port
	activeCLIBridge.secret = secret
	activeCLIBridge.username = "tester"
	activeCLIBridge.updatedAt = time.Now()
	activeCLIBridge.mu.Unlock()

	adminJob := AgentJob{ID: "job-1", OwnerID: "u-admin", ProjectID: "p1"}
	userJob := AgentJob{ID: "job-2", OwnerID: "u-user", ProjectID: "p2"}
	proj := AgentProject{ID: "p1", OwnerID: "u-admin", StorageKey: "auto-admin"}

	// 1. Non-admin must be strictly rejected
	res := mgr.executeTool(context.Background(), userJob, proj, AgentToolCall{ID: "b1", Name: "browser.open", Target: "https://example.com"})
	if res.OK || !strings.Contains(res.Summary, "관리자") {
		t.Fatalf("non-admin should be blocked from browser.open: %+v", res)
	}

	// 2. Admin unsafe URL scheme rejected
	res = mgr.executeTool(context.Background(), adminJob, proj, AgentToolCall{ID: "b2", Name: "browser.open", Target: "file:///C:/Windows/win.ini"})
	if res.OK {
		t.Fatalf("unsafe file:// URL must be rejected: %+v", res)
	}

	// 3. Admin browser.open succeeds and returns page text + @index elements
	res = mgr.executeTool(context.Background(), adminJob, proj, AgentToolCall{ID: "b3", Name: "browser.open", Target: "https://example.com/dashboard"})
	if !res.OK || !strings.Contains(res.Output, "오늘의 공지사항입니다.") || !strings.Contains(res.Output, "[@1]") {
		t.Fatalf("browser.open failed: %+v", res)
	}

	// 4. Admin browser.type with submit forwards Submit=true
	res = mgr.executeTool(context.Background(), adminJob, proj, AgentToolCall{ID: "b4", Name: "browser.type", Target: "@2", Content: "검색어", Action: "submit"})
	if !res.OK || !lastReq.Submit || lastReq.Content != "검색어" {
		t.Fatalf("browser.type failed: res=%+v lastReq=%+v", res, lastReq)
	}

	// 5. Admin browser.screenshot attaches validated PNG to media.Generated
	media := &aiMedia{}
	res = mgr.executeTool(withAIMedia(context.Background(), media), adminJob, proj, AgentToolCall{ID: "b5", Name: "browser.screenshot"})
	if !res.OK || len(media.Generated) != 1 || media.Generated[0].MIME != "image/png" {
		t.Fatalf("browser.screenshot failed to attach PNG: res=%+v gen=%d", res, len(media.Generated))
	}
}

type mockMultiStepPlanner struct {
	step        int
	maxLoop     int
	failForever bool
}

func (p *mockMultiStepPlanner) Next(_ context.Context, _ AIProviderConfig, _ AIModelConfig, _ string, in AgentPlannerInput) (AgentPlannerTurn, error) {
	p.step++
	if strings.Contains(in.Request, "동일한 도구 실패가 반복") {
		return AgentPlannerTurn{Final: "반복 실패를 감지해 지금까지의 상태를 정리했습니다."}, nil
	}
	if p.failForever {
		return AgentPlannerTurn{
			ToolCalls: []AgentToolCall{{ID: "fail-" + strconv.Itoa(p.step), Name: "browser.open", Target: "file:///C:/invalid"}},
		}, nil
	}
	if p.step <= p.maxLoop {
		return AgentPlannerTurn{
			ToolCalls: []AgentToolCall{
				{ID: "c-" + strconv.Itoa(p.step) + "-1", Name: "chat.list_friends"},
				{ID: "c-" + strconv.Itoa(p.step) + "-2", Name: "chat.list_rooms"},
			},
		}, nil
	}
	return AgentPlannerTurn{Final: "총 50회 무제한 도구 실행을 정상 완료했습니다."}, nil
}

func TestAgentMultiStepAndGracefulToolLimitWrapUp(t *testing.T) {
	dir := t.TempDir()
	cfg := defaults()
	cfg.DataDir = dir
	cfg.AI.Enabled = true
	cfg.AI.Providers = []AIProviderConfig{{ID: "p1", Name: "Antigravity", Type: "antigravity_cli", Enabled: true, Executable: "agy"}}
	cfg.AI.Models = []AIModelConfig{{ID: "m1", Name: "Gemini", ProviderID: "p1", Model: "gemini-4-neon-medium", Enabled: true}}
	cfg.AI.DefaultModelID = "m1"

	app, err := newApp(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer app.Close()

	var admin User
	var room Room
	if err := app.store.update(func(st *State) error {
		admin = User{ID: "u-admin", Username: "admin", Role: roleSuperadmin}
		st.Users[admin.ID] = admin
		room = Room{ID: "room-ai-1", Kind: "ai", Name: "온테크 AI", OwnerID: admin.ID, Members: map[string]int64{admin.ID: now()}, Created: now(), AIModelID: "m1"}
		st.Rooms[room.ID] = room
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	// Case 1: 25 turns * 2 tools = 50 tools (unlimited!) -> completes cleanly!
	app.agentPlanner = &mockMultiStepPlanner{maxLoop: 25}
	_, job1, _, err := app.enqueueAutomaticAgentJob(room, admin, "긴 멀티스텝 작업 해줘", "cli-multistep-1")
	if err != nil {
		t.Fatal(err)
	}
	if !app.agentJobs.start(job1) {
		t.Fatal("failed to start job1")
	}
	app.agentJobs.wait()
	var after1 AgentJob
	_ = app.store.view(func(st *State) error { after1 = st.AgentJobs[job1.ID]; return nil })
	if after1.Status != agentCompleted || after1.ToolCount != 50 {
		t.Fatalf("expected 50-tool unlimited job completed, got status=%s tools=%d err=%s", after1.Status, after1.ToolCount, after1.Error)
	}

	// Case 2: Identical tool failure 5 times -> stall guard triggers graceful wrap-up!
	app.agentPlanner = &mockMultiStepPlanner{failForever: true}
	_, job2, _, err := app.enqueueAutomaticAgentJob(room, admin, "반복 실패 테스트", "cli-multistep-2")
	if err != nil {
		t.Fatal(err)
	}
	if !app.agentJobs.start(job2) {
		t.Fatal("failed to start job2")
	}
	app.agentJobs.wait()
	var after2 AgentJob
	_ = app.store.view(func(st *State) error { after2 = st.AgentJobs[job2.ID]; return nil })
	if after2.Status != agentCompleted || after2.ToolCount != maxIdenticalFailedToolStreak {
		t.Fatalf("expected stall guard wrap-up at %d identical failures, got status=%s tools=%d err=%s", maxIdenticalFailedToolStreak, after2.Status, after2.ToolCount, after2.Error)
	}

	// Case 3: Automatic tool result compaction keeps recent outputs intact and shrinks total bytes
	var huge []AgentToolResult
	for i := 0; i < 20; i++ {
		huge = append(huge, AgentToolResult{
			ID:      "r-" + strconv.Itoa(i),
			Name:    "browser.read",
			OK:      true,
			Summary: "페이지 읽기 완료 #" + strconv.Itoa(i),
			Output:  strings.Repeat("본문데이터 ", 800),
		})
	}
	compacted, count := compactAgentToolResults(huge, 24<<10)
	if count == 0 || agentToolResultsBytes(compacted) > 50<<10 {
		t.Fatalf("expected auto compaction to reduce size, count=%d bytes=%d", count, agentToolResultsBytes(compacted))
	}
	if len(compacted) < 6 || compacted[len(compacted)-1].ID != "r-19" {
		t.Fatalf("recent tool results should be preserved: len=%d", len(compacted))
	}

	// Case 4: buildAgentConversation auto-compacts older messages into a system digest
	st := emptyState()
	st.Rooms[room.ID] = room
	for i := 1; i <= 40; i++ {
		st.Messages = append(st.Messages, Message{
			ID:     int64(i),
			RoomID: room.ID,
			UserID: admin.ID,
			Kind:   "text",
			Text:   "이전 대화 메시지 " + strconv.Itoa(i) + " " + strings.Repeat("내용", 80),
		})
	}
	conv := buildAgentConversation(&st, AgentJob{OwnerID: admin.ID, RoomID: room.ID, SourceMessage: 999}, 4096)
	if len(conv) < 2 || conv[0].Role != "system" || !strings.Contains(conv[0].Content, "이전 대화 자동 압축 요약") {
		t.Fatalf("expected older conversation messages to be auto-compacted into system digest, got %+v", conv)
	}
}
