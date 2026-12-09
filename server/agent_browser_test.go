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
	step    int
	maxLoop int
}

func (p *mockMultiStepPlanner) Next(_ context.Context, _ AIProviderConfig, _ AIModelConfig, _ string, in AgentPlannerInput) (AgentPlannerTurn, error) {
	p.step++
	if in.RemainingTools == 0 {
		return AgentPlannerTurn{Final: "도구 한도에 도달해 지금까지 조회한 결과를 정리했습니다."}, nil
	}
	if p.step <= p.maxLoop {
		return AgentPlannerTurn{
			ToolCalls: []AgentToolCall{
				{ID: "c-" + strconv.Itoa(p.step) + "-1", Name: "chat.list_friends"},
				{ID: "c-" + strconv.Itoa(p.step) + "-2", Name: "chat.list_rooms"},
			},
		}, nil
	}
	return AgentPlannerTurn{Final: "총 16회 도구 실행을 정상 완료했습니다."}, nil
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

	// Case 1: 8 turns * 2 tools = 16 tools (previously failed at >6 turns / >12 tools) -> now completes!
	app.agentPlanner = &mockMultiStepPlanner{maxLoop: 8}
	_, job1, _, err := app.enqueueAutomaticAgentJob(room, admin, "멀티스텝 작업 해줘", "cli-multistep-1")
	if err != nil {
		t.Fatal(err)
	}
	if !app.agentJobs.start(job1) {
		t.Fatal("failed to start job1")
	}
	app.agentJobs.wait()
	var after1 AgentJob
	_ = app.store.view(func(st *State) error { after1 = st.AgentJobs[job1.ID]; return nil })
	if after1.Status != agentCompleted || after1.ToolCount != 16 {
		t.Fatalf("expected 16-tool multi-step job completed, got status=%s tools=%d err=%s", after1.Status, after1.ToolCount, after1.Error)
	}

	// Case 2: Planner keeps asking past 40 tools -> gracefully wraps up as completed instead of AGENT_TOOL_LIMIT error!
	app.agentPlanner = &mockMultiStepPlanner{maxLoop: 100}
	_, job2, _, err := app.enqueueAutomaticAgentJob(room, admin, "무한 반복 시도", "cli-multistep-2")
	if err != nil {
		t.Fatal(err)
	}
	if !app.agentJobs.start(job2) {
		t.Fatal("failed to start job2")
	}
	app.agentJobs.wait()
	var after2 AgentJob
	_ = app.store.view(func(st *State) error { after2 = st.AgentJobs[job2.ID]; return nil })
	if after2.Status != agentCompleted || after2.ToolCount != maxAgentToolCalls {
		t.Fatalf("expected graceful wrap-up at %d tools, got status=%s tools=%d err=%s", maxAgentToolCalls, after2.Status, after2.ToolCount, after2.Error)
	}
}
