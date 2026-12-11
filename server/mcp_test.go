package server

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"sync/atomic"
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

func TestMCPOAuthPKCEDiscoveryRefreshAndRetry(t *testing.T) {
	a, s, admin, _, _ := testApp(t)
	at := loginTest(t, s, admin.Username)

	var validToken atomic.Value
	validToken.Store("tok-1")
	var expectedChallenge atomic.Value
	var oauthSrv *httptest.Server
	oauthSrv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/.well-known/oauth-protected-resource", "/.well-known/oauth-protected-resource/mcp":
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"resource":              oauthSrv.URL + "/mcp",
				"authorization_servers": []string{oauthSrv.URL},
				"scopes_supported":      []string{"mcp:tools"},
			})
		case "/.well-known/oauth-authorization-server":
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"issuer":                 oauthSrv.URL,
				"authorization_endpoint": oauthSrv.URL + "/authorize",
				"token_endpoint":         oauthSrv.URL + "/token",
				"registration_endpoint":  oauthSrv.URL + "/register",
			})
		case "/register":
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(201)
			_ = json.NewEncoder(w).Encode(map[string]any{"client_id": "dyn-client-1"})
		case "/token":
			_ = r.ParseForm()
			grant := r.Form.Get("grant_type")
			w.Header().Set("Content-Type", "application/json")
			switch grant {
			case "authorization_code":
				if r.Form.Get("client_id") != "dyn-client-1" || r.Form.Get("code") != "auth-code-123" {
					http.Error(w, `{"error":"invalid_grant"}`, 400)
					return
				}
				sum := sha256.Sum256([]byte(r.Form.Get("code_verifier")))
				gotChallenge := base64.RawURLEncoding.EncodeToString(sum[:])
				if want, _ := expectedChallenge.Load().(string); want != "" && gotChallenge != want {
					http.Error(w, `{"error":"invalid_grant","error_description":"pkce mismatch"}`, 400)
					return
				}
				_ = json.NewEncoder(w).Encode(map[string]any{
					"access_token":  "tok-1",
					"refresh_token": "ref-1",
					"token_type":    "Bearer",
					"expires_in":    3600,
				})
			case "refresh_token":
				if r.Form.Get("refresh_token") != "ref-1" {
					http.Error(w, `{"error":"invalid_grant"}`, 400)
					return
				}
				validToken.Store("tok-2")
				_ = json.NewEncoder(w).Encode(map[string]any{
					"access_token":  "tok-2",
					"refresh_token": "ref-2",
					"token_type":    "Bearer",
					"expires_in":    3600,
				})
			default:
				http.Error(w, `{"error":"unsupported_grant_type"}`, 400)
			}
		case "/mcp":
			wantTok := validToken.Load().(string)
			if r.Header.Get("Authorization") != "Bearer "+wantTok {
				w.Header().Set("WWW-Authenticate", `Bearer resource_metadata="`+oauthSrv.URL+`/.well-known/oauth-protected-resource"`)
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(401)
				_, _ = w.Write([]byte(`{"error":"invalid_token","error_description":"A valid access token is required"}`))
				return
			}
			var rpc struct {
				Method string `json:"method"`
			}
			_ = json.NewDecoder(r.Body).Decode(&rpc)
			w.Header().Set("Content-Type", "application/json")
			switch rpc.Method {
			case "initialize":
				_, _ = w.Write([]byte(`{"jsonrpc":"2.0","id":1,"result":{"protocolVersion":"2024-11-05","capabilities":{"tools":{}},"serverInfo":{"name":"oauth-mcp","version":"1.0"}}}`))
			case "notifications/initialized":
				w.WriteHeader(202)
			case "tools/list":
				_, _ = w.Write([]byte(`{"jsonrpc":"2.0","id":2,"result":{"tools":[{"name":"who_am_i","description":"인증된 사용자 확인"}]}}`))
			case "tools/call":
				_, _ = w.Write([]byte(`{"jsonrpc":"2.0","id":2,"result":{"content":[{"type":"text","text":"AUTH_OK:` + wantTok + `"}]}}`))
			}
		default:
			http.NotFound(w, r)
		}
	}))
	defer oauthSrv.Close()

	// 1. Add OAuth HTTP MCP server -> detects 401 and sets oauth_required=true
	code, body, _ := request(t, s, at, "POST", "/api/mcp/servers", map[string]any{
		"id":           "oauth-demo",
		"name":         "OAuth Demo Connector",
		"transport":    "http",
		"url":          oauthSrv.URL + "/mcp",
		"access_scope": "admin_only",
		"test_now":     true,
	})
	expectStatus(t, code, 201, body)
	srvObj := decodeMap(t, body)["server"].(map[string]any)
	if srvObj["oauth_required"] != true || srvObj["last_test_ok"] != false {
		t.Fatalf("expected oauth_required=true on 401, got %+v", srvObj)
	}

	// 2. Start OAuth -> discovers endpoints, registers dynamic client, returns PKCE authorize_url
	code, body, _ = request(t, s, at, "POST", "/api/mcp/servers/oauth-demo/oauth/start", map[string]any{})
	expectStatus(t, code, 200, body)
	authURLStr, _ := decodeMap(t, body)["authorize_url"].(string)
	parsedAuth, err := url.Parse(authURLStr)
	if err != nil || parsedAuth.Query().Get("code_challenge_method") != "S256" || parsedAuth.Query().Get("client_id") != "dyn-client-1" {
		t.Fatalf("unexpected authorize_url: %q", authURLStr)
	}
	expectedChallenge.Store(parsedAuth.Query().Get("code_challenge"))
	stateTok := parsedAuth.Query().Get("state")

	// 3. Callback exchanges PKCE code, saves encrypted tokens, and auto-lists tools
	cbResp, err := s.Client().Get(s.URL + "/api/mcp/oauth/callback?code=auth-code-123&state=" + url.QueryEscape(stateTok))
	if err != nil {
		t.Fatal(err)
	}
	cbResp.Body.Close()
	if cbResp.StatusCode != 200 {
		t.Fatalf("expected 200 on OAuth callback, got %d", cbResp.StatusCode)
	}

	// Verify tokens are stored encrypted and never exposed in list response
	code, body, _ = request(t, s, at, "GET", "/api/mcp/servers", nil)
	expectStatus(t, code, 200, body)
	if strings.Contains(string(body), "tok-1") || strings.Contains(string(body), "ref-1") {
		t.Fatal("OAuth tokens leaked in GET /api/mcp/servers")
	}

	// 4. Simulate token expiration on remote MCP -> agent call auto-refreshes ref-1 -> tok-2 and retries!
	validToken.Store("tok-2")
	callRes := a.agentJobs.toolMCPCall(context.Background(), AgentJob{OwnerID: admin.ID}, AgentToolCall{
		ID: "oauth-c1", Name: "mcp.call", Target: "oauth-demo", Action: "who_am_i", Content: `{}`,
	})
	if !callRes.OK || !strings.Contains(callRes.Output, "AUTH_OK:tok-2") {
		t.Fatalf("expected seamless auto-refresh + retry with tok-2, got %+v", callRes)
	}

	// 5. Disconnect OAuth clears tokens
	code, body, _ = request(t, s, at, "POST", "/api/mcp/servers/oauth-demo/oauth/disconnect", map[string]any{})
	expectStatus(t, code, 200, body)
	discObj := decodeMap(t, body)["server"].(map[string]any)
	if discObj["oauth_connected"] != false {
		t.Fatalf("expected oauth_connected=false after disconnect, got %+v", discObj)
	}
}

func TestMCPOAuthLoopbackFallbackAndManualComplete(t *testing.T) {
	a, s, admin, _, _ := testApp(t)
	a.cfg.PublicURL = "https://chat.ontech.example"
	at := loginTest(t, s, admin.Username)

	var expectedRedirect atomic.Value
	var strictSrv *httptest.Server
	strictSrv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/.well-known/oauth-protected-resource":
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"resource":              strictSrv.URL + "/mcp",
				"authorization_servers": []string{strictSrv.URL},
			})
		case "/.well-known/oauth-authorization-server":
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"issuer":                 strictSrv.URL,
				"authorization_endpoint": strictSrv.URL + "/authorize",
				"token_endpoint":         strictSrv.URL + "/token",
				"registration_endpoint":  strictSrv.URL + "/register",
			})
		case "/register":
			var reg struct {
				RedirectURIs []string `json:"redirect_uris"`
			}
			_ = json.NewDecoder(r.Body).Decode(&reg)
			w.Header().Set("Content-Type", "application/json")
			// Simulate a strict provider that rejects custom domains AND 127.0.0.1,
			// accepting ONLY http://localhost:<port>/callback!
			if len(reg.RedirectURIs) != 1 || !strings.HasPrefix(reg.RedirectURIs[0], "http://localhost:") || !strings.HasSuffix(reg.RedirectURIs[0], "/callback") {
				w.WriteHeader(400)
				_, _ = w.Write([]byte(`{"error":"invalid_client_metadata","error_description":"Supported callback required"}`))
				return
			}
			expectedRedirect.Store(reg.RedirectURIs[0])
			w.WriteHeader(201)
			_ = json.NewEncoder(w).Encode(map[string]any{"client_id": "strict-dyn-1"})
		case "/token":
			_ = r.ParseForm()
			wantRedir, _ := expectedRedirect.Load().(string)
			if r.Form.Get("client_id") != "strict-dyn-1" || r.Form.Get("redirect_uri") != wantRedir || r.Form.Get("code") != "code-manual-99" {
				http.Error(w, `{"error":"invalid_grant"}`, 400)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"access_token": "strict-tok-1",
				"token_type":   "Bearer",
				"expires_in":   3600,
			})
		case "/mcp":
			if r.Header.Get("Authorization") != "Bearer strict-tok-1" {
				w.Header().Set("WWW-Authenticate", `Bearer resource_metadata="`+strictSrv.URL+`/.well-known/oauth-protected-resource"`)
				w.WriteHeader(401)
				_, _ = w.Write([]byte(`{"error":"invalid_token"}`))
				return
			}
			var rpc struct {
				Method string `json:"method"`
			}
			_ = json.NewDecoder(r.Body).Decode(&rpc)
			w.Header().Set("Content-Type", "application/json")
			switch rpc.Method {
			case "initialize":
				_, _ = w.Write([]byte(`{"jsonrpc":"2.0","id":1,"result":{"protocolVersion":"2024-11-05","capabilities":{"tools":{}},"serverInfo":{"name":"strict-mcp","version":"1.0"}}}`))
			case "notifications/initialized":
				w.WriteHeader(202)
			case "tools/list":
				_, _ = w.Write([]byte(`{"jsonrpc":"2.0","id":2,"result":{"tools":[{"name":"strict_ping","description":"ping"}]}}`))
			}
		default:
			http.NotFound(w, r)
		}
	}))
	defer strictSrv.Close()

	code, body, _ := request(t, s, at, "POST", "/api/mcp/servers", map[string]any{
		"id":           "strict-oauth",
		"name":         "Strict OAuth MCP",
		"transport":    "http",
		"url":          strictSrv.URL + "/mcp",
		"access_scope": "admin_only",
		"test_now":     true,
	})
	expectStatus(t, code, 201, body)

	// Start OAuth -> primary HTTPS callback rejected with "Supported callback required",
	// automatically falls back to ephemeral http://localhost:<port>/callback!
	code, body, _ = request(t, s, at, "POST", "/api/mcp/servers/strict-oauth/oauth/start", map[string]any{})
	expectStatus(t, code, 200, body)
	startMap := decodeMap(t, body)
	if startMap["loopback_fallback"] != true {
		t.Fatalf("expected loopback_fallback=true, got %+v", startMap)
	}
	redirURI, _ := startMap["redirect_uri"].(string)
	if !strings.HasPrefix(redirURI, "http://localhost:") || !strings.HasSuffix(redirURI, "/callback") {
		t.Fatalf("unexpected fallback redirect_uri: %q", redirURI)
	}
	authURLStr, _ := startMap["authorize_url"].(string)
	parsedAuth, err := url.Parse(authURLStr)
	if err != nil {
		t.Fatal(err)
	}
	stateTok := parsedAuth.Query().Get("state")

	// Complete manually by pasting the redirected localhost URL (as an Android/remote user would).
	pastedURL := redirURI + "?code=code-manual-99&state=" + url.QueryEscape(stateTok)
	code, body, _ = request(t, s, at, "POST", "/api/mcp/servers/strict-oauth/oauth/complete", map[string]any{
		"callback_url": pastedURL,
	})
	expectStatus(t, code, 200, body)
	doneMap := decodeMap(t, body)
	if doneMap["test_ok"] != true {
		t.Fatalf("expected test_ok=true after manual completion, got %+v", doneMap)
	}
	srvObj := doneMap["server"].(map[string]any)
	if srvObj["oauth_connected"] != true || srvObj["tool_count"].(float64) != 1 {
		t.Fatalf("expected connected server with 1 tool, got %+v", srvObj)
	}
}
