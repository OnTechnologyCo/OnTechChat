package server

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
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
