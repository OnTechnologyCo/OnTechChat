package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

func TestMCPHTTPServerLifecycleSecretsAndAgentRBAC(t *testing.T) {
	a, s, admin, bob, _ := testApp(t)
	at := loginTest(t, s, admin.Username)
	bt := loginTest(t, s, bob.Username)

	const secretHeaderVal = "Bearer mcp-top-secret-999"
	mockMCP := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != secretHeaderVal {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		var req struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
			Params json.RawMessage `json:"params"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, "bad json", http.StatusBadRequest)
			return
		}
		w.Header().Set("Mcp-Session-Id", "sess-test-1")
		switch req.Method {
		case "initialize":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"jsonrpc":"2.0","id":1,"result":{"protocolVersion":"2024-11-05","capabilities":{"tools":{}},"serverInfo":{"name":"mock-mcp","version":"1.0"}}}`))
		case "notifications/initialized":
			w.WriteHeader(http.StatusAccepted)
		case "tools/list":
			// Test SSE-wrapped Streamable HTTP response parsing too.
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = w.Write([]byte("event: message\ndata: {\"jsonrpc\":\"2.0\",\"id\":2,\"result\":{\"tools\":[{\"name\":\"echo_note\",\"description\":\"에코 도구\",\"inputSchema\":{\"type\":\"object\",\"properties\":{\"text\":{\"type\":\"string\"}}}}]}}\n\n"))
		case "tools/call":
			var p struct {
				Name      string         `json:"name"`
				Arguments map[string]any `json:"arguments"`
			}
			_ = json.Unmarshal(req.Params, &p)
			w.Header().Set("Content-Type", "application/json")
			resp := map[string]any{
				"jsonrpc": "2.0",
				"id":      2,
				"result": map[string]any{
					"content": []map[string]any{
						{"type": "text", "text": "ECHO:" + p.Name + ":" + p.Arguments["text"].(string)},
						{"type": "image", "mimeType": "image/png", "data": "iVBORw0KGgo="},
					},
				},
			}
			_ = json.NewEncoder(w).Encode(resp)
		default:
			http.Error(w, "unknown method", http.StatusBadRequest)
		}
	}))
	defer mockMCP.Close()

	// 1. Non-superadmin cannot manage MCP servers
	code, _, _ := request(t, s, bt, "GET", "/api/mcp/servers", nil)
	if code != 403 {
		t.Fatalf("expected 403 for non-superadmin, got %d", code)
	}

	// 2. Superadmin creates HTTP MCP with encrypted secret header & immediate live test
	code, body, _ := request(t, s, at, "POST", "/api/mcp/servers", map[string]any{
		"id":              "mock-http",
		"name":            "Mock HTTP MCP",
		"description":     "테스트 HTTP MCP",
		"transport":       "http",
		"url":             mockMCP.URL,
		"access_scope":    "admin_only",
		"secret_headers":  map[string]string{"Authorization": secretHeaderVal},
		"timeout_seconds": 15,
		"test_now":        true,
	})
	expectStatus(t, code, 201, body)
	if strings.Contains(string(body), secretHeaderVal) {
		t.Fatal("MCP secret header value leaked in create response")
	}
	res := decodeMap(t, body)
	srvObj := res["server"].(map[string]any)
	if srvObj["last_test_ok"] != true {
		t.Fatalf("expected last_test_ok=true, got %+v", srvObj)
	}
	if int(srvObj["tool_count"].(float64)) != 1 {
		t.Fatalf("expected 1 discovered tool, got %v", srvObj["tool_count"])
	}

	// 3. RBAC: admin_only blocks regular user bob, allows admin
	_ = a.store.view(func(st *State) error {
		if len(agentMCPCatalog(st, bob)) != 0 {
			t.Fatal("admin_only MCP must not appear in regular user's agent catalog")
		}
		if len(agentMCPCatalog(st, admin)) != 1 {
			t.Fatal("admin_only MCP must appear in admin's agent catalog")
		}
		return nil
	})
	bobRes := a.agentJobs.toolMCPCall(context.Background(), AgentJob{OwnerID: bob.ID}, AgentToolCall{
		ID: "c1", Name: "mcp.call", Target: "mock-http", Action: "echo_note", Content: `{"text":"hi"}`,
	})
	if bobRes.OK {
		t.Fatal("bob should be denied calling admin_only MCP")
	}
	adminRes := a.agentJobs.toolMCPCall(context.Background(), AgentJob{OwnerID: admin.ID}, AgentToolCall{
		ID: "c2", Name: "mcp.call", Target: "mock-http", Action: "echo_note", Content: `{"text":"hello"}`,
	})
	if !adminRes.OK || !strings.Contains(adminRes.Output, "ECHO:echo_note:hello") || !strings.Contains(adminRes.Output, "[MCP 바이너리 결과 수신: image (image/png)]") {
		t.Fatalf("unexpected admin MCP call result: %+v", adminRes)
	}

	// 4. Switch scope to all_users -> bob can now list and call tools
	code, body, _ = request(t, s, at, "PATCH", "/api/mcp/servers/mock-http", map[string]any{
		"access_scope": "all_users",
		"description":  "전체 허용 MCP",
	})
	expectStatus(t, code, 200, body)
	bobList := a.agentJobs.toolMCPListTools(context.Background(), AgentJob{OwnerID: bob.ID}, AgentToolCall{
		ID: "c3", Name: "mcp.list_tools", Target: "mock-http",
	})
	if !bobList.OK || !strings.Contains(bobList.Output, "echo_note") {
		t.Fatalf("expected bob mcp.list_tools to succeed, got %+v", bobList)
	}

	// 5. Delete cleans up installed package dir if present
	pkgDir := a.mcpPackageDir("mock-http")
	_ = os.MkdirAll(pkgDir, 0700)
	_ = a.store.update(func(st *State) error {
		c := st.MCPServers["mock-http"]
		c.InstalledDir = pkgDir
		st.MCPServers["mock-http"] = c
		return nil
	})
	code, body, _ = request(t, s, at, "DELETE", "/api/mcp/servers/mock-http", nil)
	expectStatus(t, code, 200, body)
	if _, err := os.Stat(pkgDir); !os.IsNotExist(err) {
		t.Fatal("expected installed MCP package directory to be removed on delete")
	}
}

func TestMCPValidationAndLogMasking(t *testing.T) {
	for _, good := range []string{"@modelcontextprotocol/server-memory", "@upstash/context7-mcp@1.2.3", "mcp-server-time"} {
		if err := validateMCPPackageName(good); err != nil {
			t.Fatalf("valid package %q rejected: %v", good, err)
		}
	}
	for _, evil := range []string{"", "../evil", "@scope/pkg; calc", "--global", "pkg && whoami", "pkg name"} {
		if err := validateMCPPackageName(evil); err == nil {
			t.Fatalf("unsafe package %q accepted", evil)
		}
	}
	note := formatAgentToolStartNote(AgentToolCall{
		Name:    "mcp.call",
		Target:  "github",
		Action:  "create_issue",
		Content: `{"token":"ghp_DO_NOT_LEAK"}`,
	})
	if strings.Contains(note, "DO_NOT_LEAK") {
		t.Fatalf("MCP call content leaked in progress log: %q", note)
	}
}
