package server

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func TestCLIBridgeRegistrationAuthAndExecution(t *testing.T) {
	t.Cleanup(func() {
		activeCLIBridge.mu.Lock()
		activeCLIBridge.port = 0
		activeCLIBridge.secret = ""
		activeCLIBridge.username = ""
		activeCLIBridge.providers = nil
		activeCLIBridge.mu.Unlock()
	})
	a, s, _, _, _ := testApp(t)
	secret := strings.Repeat("a1", 32)
	cfgPath := cliBridgeConfigPath(a.cfg.DataDir)
	if err := os.MkdirAll(filepath.Dir(cfgPath), 0700); err != nil {
		t.Fatal(err)
	}
	rawCfg, _ := json.Marshal(cliBridgeFileConfig{Enabled: true, Secret: secret, UserSID: "S-1-5-21-1-2-3-1001", Username: "desktop-user"})
	if err := os.WriteFile(cfgPath, rawCfg, 0600); err != nil {
		t.Fatal(err)
	}

	var gotProvider, gotSchema, gotStdin string
	var gotArgs []string
	mockTray := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-OnTech-Bridge-Secret") != secret {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		var in struct {
			ProviderType string   `json:"provider_type"`
			Args         []string `json:"args"`
			Stdin        string   `json:"stdin"`
			Schema       string   `json:"schema"`
		}
		_ = json.NewDecoder(r.Body).Decode(&in)
		gotProvider, gotArgs, gotStdin, gotSchema = in.ProviderType, in.Args, in.Stdin, in.Schema
		reply := `{"event":"result","result":{"status":"SUCCESS","response":"브리지 응답 성공"}}` + "\n"
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"stdout_b64": base64.StdEncoding.EncodeToString([]byte(reply)),
			"stderr_b64": "",
			"exit_code":  0,
		})
	}))
	defer mockTray.Close()
	u, _ := url.Parse(mockTray.URL)
	port, _ := strconv.Atoi(u.Port())

	// Wrong secret rejected
	badReq, _ := http.NewRequest("POST", s.URL+"/api/internal/cli-bridge/register", bytes.NewReader([]byte(`{"port":1234,"providers":{"antigravity_cli":"C:\\fake\\agy.exe"}}`)))
	badReq.Header.Set("Content-Type", "application/json")
	badReq.Header.Set("X-OnTech-Bridge-Secret", "wrong-secret")
	badResp, err := s.Client().Do(badReq)
	if err != nil {
		t.Fatal(err)
	}
	badResp.Body.Close()
	if badResp.StatusCode != 403 {
		t.Fatalf("expected 403 for bad secret, got %d", badResp.StatusCode)
	}

	// Valid registration accepted
	regBody, _ := json.Marshal(map[string]any{
		"port":      port,
		"username":  "desktop-user",
		"providers": map[string]string{"antigravity_cli": `C:\Users\demo\AppData\Local\agy\bin\agy.exe`},
	})
	regReq, _ := http.NewRequest("POST", s.URL+"/api/internal/cli-bridge/register", bytes.NewReader(regBody))
	regReq.Header.Set("Content-Type", "application/json")
	regReq.Header.Set("X-OnTech-Request", "1")
	regReq.Header.Set("X-OnTech-Bridge-Secret", secret)
	regResp, err := s.Client().Do(regReq)
	if err != nil {
		t.Fatal(err)
	}
	regResp.Body.Close()
	if regResp.StatusCode != 200 {
		t.Fatalf("expected 200 for valid bridge register, got %d", regResp.StatusCode)
	}

	p := AIProviderConfig{ID: "antigravity-cli", Type: "antigravity_cli", Enabled: true, Executable: "agy"}
	if ok, reason := aiProviderRuntimeState(p); !ok {
		t.Fatalf("bridged provider not ready: %s", reason)
	}
	found, ok := resolveAIConfigurationExecutable(p)
	if !ok || !strings.HasPrefix(found, cliBridgePrefix) {
		t.Fatalf("expected bridged executable, got %q (%v)", found, ok)
	}
	if !strings.Contains(formatCLIBridgeExecutable(found), "트레이 브리지(desktop-user)") {
		t.Fatalf("unexpected display format: %q", formatCLIBridgeExecutable(found))
	}

	text, _, _, err := runAntigravity(context.Background(), execAICommandRunner{}, p, "default", "low", "안녕", `{"type":"object"}`)
	if err != nil {
		t.Fatalf("runAntigravity via bridge failed: %v", err)
	}
	if text != "브리지 응답 성공" {
		t.Fatalf("unexpected text: %q", text)
	}
	if gotProvider != "antigravity_cli" || gotSchema != `{"type":"object"}` || !strings.Contains(gotStdin, "안녕") {
		t.Fatalf("unexpected bridge request: provider=%q schema=%q stdin=%q args=%v", gotProvider, gotSchema, gotStdin, gotArgs)
	}
}

func TestCLIResponseResilience(t *testing.T) {
	// 1. Antigravity streamed text_delta fallback when result.response is empty
	streamOnly := strings.Join([]string{
		`{"event":"step_update","step_update":{"step_type":"agent_response","text_delta":"안녕"}}`,
		`{"event":"step_update","step_update":{"step_type":"agent_response","text_delta":"하세요!"}}`,
		`{"event":"result","result":{"status":"SUCCESS","response":""}}`,
	}, "\n")
	text, _, _, err := parseAntigravityResponse([]byte(streamOnly))
	if err != nil || text != "안녕하세요!" {
		t.Fatalf("expected streamed fallback text, got %q err=%v", text, err)
	}
	// 2. Markdown-fenced planner JSON
	turn, err := decodeAgentTurn([]byte("```json\n{\"final\":\"정리 완료\",\"tool_calls\":[]}\n```"))
	if err != nil || turn.Final != "정리 완료" || len(turn.ToolCalls) != 0 {
		t.Fatalf("fenced JSON failed: %+v err=%v", turn, err)
	}
	// 3. Plain text conversational response
	plainTurn, err := decodeAgentTurn([]byte("오늘은 맑고 쾌청합니다."))
	if err != nil || plainTurn.Final != "오늘은 맑고 쾌청합니다." {
		t.Fatalf("plain text fallback failed: %+v err=%v", plainTurn, err)
	}
	// 4. Unknown privileged JSON field still rejected
	if _, err := decodeAgentTurn([]byte(`{"final":"","tool_calls":[{"id":"1","name":"workspace.list","owner_id":"bad"}]}`)); err == nil {
		t.Fatal("unknown JSON field was accepted")
	}
}

func TestAntigravityBridgeAndDirectImageCollection(t *testing.T) {
	t.Cleanup(func() {
		activeCLIBridge.mu.Lock()
		activeCLIBridge.port = 0
		activeCLIBridge.secret = ""
		activeCLIBridge.username = ""
		activeCLIBridge.providers = nil
		activeCLIBridge.mu.Unlock()
	})
	pngBytes := mediaPNG(t)
	a, s, _, _, _ := testApp(t)
	secret := strings.Repeat("b2", 32)
	cfgPath := cliBridgeConfigPath(a.cfg.DataDir)
	if err := os.MkdirAll(filepath.Dir(cfgPath), 0700); err != nil {
		t.Fatal(err)
	}
	rawCfg, _ := json.Marshal(cliBridgeFileConfig{Enabled: true, Secret: secret, UserSID: "S-1-5-21-1-2-3-1002", Username: "desktop-user"})
	if err := os.WriteFile(cfgPath, rawCfg, 0600); err != nil {
		t.Fatal(err)
	}

	var gotInputFiles int
	mockTray := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-OnTech-Bridge-Secret") != secret {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		var bridgeReq struct {
			InputFiles []struct {
				Name    string `json:"name"`
				DataB64 string `json:"data_b64"`
			} `json:"input_files"`
		}
		_ = json.NewDecoder(r.Body).Decode(&bridgeReq)
		gotInputFiles = len(bridgeReq.InputFiles)
		reply := `{"event":"result","result":{"status":"SUCCESS","response":"이미지를 생성했습니다."}}` + "\n"
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"stdout_b64": base64.StdEncoding.EncodeToString([]byte(reply)),
			"stderr_b64": "",
			"exit_code":  0,
			"images": []map[string]string{
				{"mime": "image/png", "data_b64": base64.StdEncoding.EncodeToString(pngBytes)},
				{"mime": "image/png", "data_b64": base64.StdEncoding.EncodeToString(pngBytes)}, // duplicate ignored
				{"mime": "image/png", "data_b64": base64.StdEncoding.EncodeToString([]byte("not-an-image"))},
			},
		})
	}))
	defer mockTray.Close()
	u, _ := url.Parse(mockTray.URL)
	port, _ := strconv.Atoi(u.Port())

	regBody, _ := json.Marshal(map[string]any{
		"port":      port,
		"username":  "desktop-user",
		"providers": map[string]string{"antigravity_cli": `C:\Users\demo\AppData\Local\agy\bin\agy.exe`},
	})
	regReq, _ := http.NewRequest("POST", s.URL+"/api/internal/cli-bridge/register", bytes.NewReader(regBody))
	regReq.Header.Set("Content-Type", "application/json")
	regReq.Header.Set("X-OnTech-Request", "1")
	regReq.Header.Set("X-OnTech-Bridge-Secret", secret)
	regResp, err := s.Client().Do(regReq)
	if err != nil {
		t.Fatal(err)
	}
	regResp.Body.Close()

	// 1. Bridge image collection + input_files forwarding (uploaded input image is excluded from generated output)
	var userImgBuf bytes.Buffer
	userImg := image.NewRGBA(image.Rect(0, 0, 5, 5))
	userImg.Set(0, 0, color.RGBA{B: 255, A: 255})
	_ = png.Encode(&userImgBuf, userImg)
	media := &aiMedia{
		Inputs: []aiInputFile{{
			File:      Attachment{Name: "upload.png", MIME: "image/png"},
			Data:      userImgBuf.Bytes(),
			StageName: "input-1.png",
		}},
	}
	p := AIProviderConfig{ID: "antigravity-cli", Type: "antigravity_cli", Enabled: true, Executable: "agy"}
	text, _, _, err := runAntigravity(withAIMedia(context.Background(), media), execAICommandRunner{}, p, "default", "low", "고양이 이미지 만들어줘", "")
	if err != nil || text != "이미지를 생성했습니다." {
		t.Fatalf("bridge image run failed: text=%q err=%v", text, err)
	}
	if gotInputFiles != 1 {
		t.Fatalf("expected 1 input_file forwarded to bridge, got %d", gotInputFiles)
	}
	if len(media.Generated) != 1 || media.Generated[0].MIME != "image/png" {
		t.Fatalf("expected 1 validated generated image, got %d", len(media.Generated))
	}
	// Ensure echoing the uploaded user image as generated is ignored
	_ = appendValidatedGeneratedImage(media, userImgBuf.Bytes())
	if len(media.Generated) != 1 {
		t.Fatalf("uploaded input image must not be appended to Generated, got %d", len(media.Generated))
	}

	// 2. Direct brain directory collection skips .system_generated and sibling conversations
	profile := t.TempDir()
	convID := "8e845e70-c781-47b4-9d6a-31f2afe13fb5"
	subID := "431b8604-e649-4935-8ad7-cfa1e943c467"
	otherID := "99999999-9999-4999-8999-999999999999"
	brainDir := filepath.Join(profile, ".gemini", "antigravity-cli", "brain", convID)
	sysDir := filepath.Join(brainDir, ".system_generated")
	otherDir := filepath.Join(profile, ".gemini", "antigravity-cli", "brain", otherID)
	_ = os.MkdirAll(sysDir, 0700)
	_ = os.MkdirAll(otherDir, 0700)
	_ = os.WriteFile(filepath.Join(brainDir, "gen.png"), pngBytes, 0600)
	_ = os.WriteFile(filepath.Join(sysDir, "ignored.png"), pngBytes, 0600)
	_ = os.WriteFile(filepath.Join(otherDir, "sibling.png"), pngBytes, 0600)
	outJSON := strings.Join([]string{
		`{"event":"init","conversation_id":"` + convID + `"}`,
		`{"event":"step_update","step_update":{"subagent_info":{"subagents":[{"conversation_id":"` + subID + `"}]}}}`,
	}, "\n")
	directMedia := &aiMedia{}
	if err := collectAntigravityImages([]byte(outJSON), profile, "", directMedia); err != nil {
		t.Fatal(err)
	}
	if len(directMedia.Generated) != 1 {
		t.Fatalf("expected 1 direct brain image, got %d", len(directMedia.Generated))
	}

	// 3. AI-generated image in chat room does NOT block subsequent plain-text turn on Antigravity CLI
	room := "ai-img-room"
	var bobID string
	var nextMsgID int64
	_ = a.store.update(func(st *State) error {
		for _, u := range st.Users {
			bobID = u.ID
			break
		}
		st.Rooms[room] = Room{ID: room, OwnerID: bobID, Kind: "ai", Members: map[string]int64{bobID: 0}}
		fileID := randomID()
		sum := sha256.Sum256(pngBytes)
		_ = os.MkdirAll(filepath.Join(a.cfg.DataDir, "files"), 0700)
		_ = os.WriteFile(filepath.Join(a.cfg.DataDir, "files", fileID), pngBytes, 0600)
		st.Files[fileID] = Attachment{ID: fileID, RoomID: room, UserID: bobID, Name: "AI-image-test.png", MIME: "image/png", Size: int64(len(pngBytes)), SHA256: hex.EncodeToString(sum[:])}
		_, _ = addMessage(st, Message{RoomID: room, UserID: "", Username: "AI", Kind: "file", FileID: fileID, Text: "AI-image-test.png", AgentJobID: "job-1"}, a.cfg.MaxMessages, false)
		m2, _ := addMessage(st, Message{RoomID: room, UserID: bobID, Username: "bob", Kind: "text", Text: "고마워!"}, a.cfg.MaxMessages, false)
		nextMsgID = m2.ID
		return nil
	})
	prepared, err := a.prepareAIMedia(bobID, room, nextMsgID)
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(prepared.Dir)
	if err := requireCLIImageSupport(withAIMedia(context.Background(), prepared), AIProviderConfig{Type: "antigravity_cli"}); err != nil {
		t.Fatalf("AI-generated image must not block next Antigravity text turn: %v", err)
	}
}

func TestCLIBridgeWarmupProvidersFollowsAISessionHistory(t *testing.T) {
	a, _, _, _, _ := testApp(t)
	a.cfg.AI.Enabled = true
	for i := range a.cfg.AI.Providers {
		if a.cfg.AI.Providers[i].Type == "antigravity_cli" {
			a.cfg.AI.Providers[i].Enabled = true
		}
	}
	if got := a.cliBridgeWarmupProviders(); len(got) != 0 {
		t.Fatalf("expected no warmup providers before any AI session exists, got %+v", got)
	}
	_ = a.store.update(func(st *State) error {
		st.AgentJobs["job-warmup-1"] = AgentJob{ID: "job-warmup-1", Status: agentCompleted}
		return nil
	})
	got := a.cliBridgeWarmupProviders()
	if len(got) != 1 || got[0] != "antigravity_cli" {
		t.Fatalf("expected [antigravity_cli] when AI session history exists, got %+v", got)
	}
}
