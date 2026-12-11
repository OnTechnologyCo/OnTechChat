package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"sort"
	"strings"
)

type AgentMCPToolSummary struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
}

type AgentMCPServerInfo struct {
	ID          string                `json:"id"`
	Name        string                `json:"name"`
	Description string                `json:"description,omitempty"`
	Transport   string                `json:"transport"`
	Tools       []AgentMCPToolSummary `json:"tools,omitempty"`
}

func agentMCPCatalog(st *State, u User) []AgentMCPServerInfo {
	if st == nil || len(st.MCPServers) == 0 {
		return nil
	}
	out := make([]AgentMCPServerInfo, 0, len(st.MCPServers))
	for _, srv := range st.MCPServers {
		if !canUserUseMCPServer(u, srv) {
			continue
		}
		tools := make([]AgentMCPToolSummary, 0, len(srv.CachedTools))
		for _, t := range srv.CachedTools {
			tools = append(tools, AgentMCPToolSummary{
				Name:        t.Name,
				Description: compactSnippet(t.Description, 120),
			})
			if len(tools) >= 24 {
				break
			}
		}
		out = append(out, AgentMCPServerInfo{
			ID:          srv.ID,
			Name:        srv.Name,
			Description: compactSnippet(srv.Description, 120),
			Transport:   srv.Transport,
			Tools:       tools,
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

func (a *App) listMCPPresets(w http.ResponseWriter, r *http.Request, u User) {
	if !isSuperadmin(u) {
		fail(w, forbidden())
		return
	}
	respond(w, 200, map[string]any{
		"presets":  builtinMCPPresets(),
		"runtimes": detectMCPRuntimes(),
	})
}

func (a *App) listMCPServers(w http.ResponseWriter, r *http.Request, u User) {
	if !isSuperadmin(u) {
		fail(w, forbidden())
		return
	}
	rows := []map[string]any{}
	_ = a.store.view(func(st *State) error {
		ids := make([]string, 0, len(st.MCPServers))
		for id := range st.MCPServers {
			ids = append(ids, id)
		}
		sort.Strings(ids)
		for _, id := range ids {
			rows = append(rows, publicMCPServer(st.MCPServers[id]))
		}
		return nil
	})
	respond(w, 200, map[string]any{
		"servers":  rows,
		"runtimes": detectMCPRuntimes(),
	})
}

type mcpServerUpsertInput struct {
	ID                string            `json:"id"`
	Name              string            `json:"name"`
	Description       string            `json:"description"`
	Enabled           *bool             `json:"enabled"`
	Transport         string            `json:"transport"`
	PackageName       string            `json:"package_name"`
	Command           string            `json:"command"`
	Args              []string          `json:"args"`
	URL               string            `json:"url"`
	Env               map[string]string `json:"env"`
	SecretEnv         map[string]string `json:"secret_env"`
	ClearSecretEnv    []string          `json:"clear_secret_env"`
	Headers           map[string]string `json:"headers"`
	SecretHeaders     map[string]string `json:"secret_headers"`
	ClearSecretHeader []string          `json:"clear_secret_headers"`
	AccessScope       string            `json:"access_scope"`
	TimeoutSeconds    int               `json:"timeout_seconds"`
	InstallNow        bool              `json:"install_now"`
	TestNow           bool              `json:"test_now"`
}

func applyMCPSecrets(store *Store, cfg *MCPServerConfig, in mcpServerUpsertInput) error {
	if cfg.SecretEnvEnc == nil {
		cfg.SecretEnvEnc = map[string]string{}
	}
	for _, k := range in.ClearSecretEnv {
		delete(cfg.SecretEnvEnc, strings.TrimSpace(k))
	}
	for k, v := range in.SecretEnv {
		k = strings.TrimSpace(k)
		if !mcpEnvKeyPattern.MatchString(k) || strings.ContainsAny(v, "\r\n\x00") || len(v) > 4096 {
			return bad("비밀 환경변수 이름 또는 값이 올바르지 않습니다: " + k)
		}
		if v == "" {
			continue
		}
		sealed, err := sealSetting(store, "mcp-env/"+cfg.ID+"/"+k, []byte(v))
		if err != nil {
			return err
		}
		cfg.SecretEnvEnc[k] = sealed
	}
	if cfg.SecretHeaderEnc == nil {
		cfg.SecretHeaderEnc = map[string]string{}
	}
	for _, k := range in.ClearSecretHeader {
		delete(cfg.SecretHeaderEnc, strings.TrimSpace(k))
	}
	for k, v := range in.SecretHeaders {
		k = strings.TrimSpace(k)
		if !mcpHdrKeyPattern.MatchString(k) || strings.ContainsAny(v, "\r\n\x00") || len(v) > 4096 {
			return bad("비밀 HTTP 헤더 이름 또는 값이 올바르지 않습니다: " + k)
		}
		if v == "" {
			continue
		}
		sealed, err := sealSetting(store, "mcp-hdr/"+cfg.ID+"/"+k, []byte(v))
		if err != nil {
			return err
		}
		cfg.SecretHeaderEnc[k] = sealed
	}
	return nil
}

func sanitizeMCPIDFromInput(rawID, name string) string {
	s := strings.ToLower(strings.TrimSpace(rawID))
	if s == "" {
		s = strings.ToLower(strings.TrimSpace(name))
	}
	var b strings.Builder
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			b.WriteRune(r)
		} else if r == ' ' || r == '/' || r == '.' {
			b.WriteByte('-')
		}
	}
	out := strings.Trim(b.String(), "-_")
	if len(out) > 40 {
		out = out[:40]
	}
	if len(out) < 2 || !mcpIDPattern.MatchString(out) {
		return "mcp-" + randomID()[:8]
	}
	return out
}

func (a *App) createMCPServer(w http.ResponseWriter, r *http.Request, u User) {
	if !isSuperadmin(u) {
		fail(w, forbidden())
		return
	}
	var in mcpServerUpsertInput
	if err := decode(w, r, &in); err != nil {
		fail(w, err)
		return
	}
	id := sanitizeMCPIDFromInput(in.ID, in.Name)
	enabled := true
	if in.Enabled != nil {
		enabled = *in.Enabled
	}
	ts := now()
	cfg := MCPServerConfig{
		ID:             id,
		Name:           in.Name,
		Description:    in.Description,
		Enabled:        enabled,
		Transport:      in.Transport,
		PackageName:    in.PackageName,
		Command:        in.Command,
		Args:           in.Args,
		URL:            in.URL,
		Env:            in.Env,
		Headers:        in.Headers,
		AccessScope:    in.AccessScope,
		TimeoutSeconds: in.TimeoutSeconds,
		CreatedAt:      ts,
		UpdatedAt:      ts,
	}
	if err := validateMCPServerConfig(&cfg); err != nil {
		fail(w, err)
		return
	}
	if err := applyMCPSecrets(a.store, &cfg, in); err != nil {
		fail(w, err)
		return
	}
	exists := false
	_ = a.store.view(func(st *State) error {
		_, exists = st.MCPServers[cfg.ID]
		return nil
	})
	if exists {
		fail(w, apiError{409, "이미 같은 ID의 MCP 서버가 등록되어 있습니다: " + cfg.ID})
		return
	}

	if cfg.Transport == "stdio" && cfg.PackageName != "" && (in.InstallNow || cfg.Command == "") {
		installDir, entryScript, err := a.installMCPNpmPackage(r.Context(), cfg.ID, cfg.PackageName)
		if err != nil {
			fail(w, err)
			return
		}
		cfg.InstalledDir = installDir
		cfg.InstalledAt = now()
		cfg.Command = "node"
		extraArgs := make([]string, 0, len(cfg.Args))
		for _, arg := range cfg.Args {
			if strings.TrimSpace(arg) != "" && arg != entryScript {
				extraArgs = append(extraArgs, arg)
			}
		}
		cfg.Args = append([]string{entryScript}, extraArgs...)
	}

	if in.TestNow || cfg.InstalledAt > 0 {
		tools, testErr := mcpListTools(r.Context(), a.store, cfg)
		cfg.LastTestedAt = now()
		if testErr != nil {
			cfg.LastTestOK = false
			var authReq mcpAuthRequiredError
			if errors.As(testErr, &authReq) {
				cfg.OAuthRequired = true
			}
			cfg.LastTestMessage = compactSnippet(testErr.Error(), 240)
		} else {
			cfg.LastTestOK = true
			cfg.OAuthRequired = false
			cfg.CachedTools = tools
			cfg.LastTestMessage = fmt.Sprintf("연결 성공 · 도구 %d개 확인", len(tools))
		}
	}

	err := a.store.update(func(st *State) error {
		if _, dup := st.MCPServers[cfg.ID]; dup {
			return apiError{409, "이미 같은 ID의 MCP 서버가 등록되어 있습니다."}
		}
		st.MCPServers[cfg.ID] = cfg
		appendAudit(st, AuditEvent{
			ActorID: u.ID, Action: "mcp.create",
			ResourceType: "mcp", ResourceID: cfg.ID, Result: "allowed",
		})
		return nil
	})
	if err != nil {
		fail(w, err)
		return
	}
	respond(w, 201, map[string]any{"ok": true, "server": publicMCPServer(cfg)})
}

func (a *App) updateMCPServer(w http.ResponseWriter, r *http.Request, u User) {
	if !isSuperadmin(u) {
		fail(w, forbidden())
		return
	}
	id := strings.TrimSpace(r.PathValue("id"))
	var in mcpServerUpsertInput
	if err := decode(w, r, &in); err != nil {
		fail(w, err)
		return
	}
	var updated MCPServerConfig
	err := a.store.update(func(st *State) error {
		cur, ok := st.MCPServers[id]
		if !ok {
			return notfound()
		}
		if strings.TrimSpace(in.Name) != "" {
			cur.Name = in.Name
		}
		cur.Description = in.Description
		if in.Enabled != nil {
			cur.Enabled = *in.Enabled
		}
		if strings.TrimSpace(in.Transport) != "" {
			cur.Transport = in.Transport
		}
		if in.PackageName != "" {
			cur.PackageName = in.PackageName
		}
		if in.Command != "" {
			cur.Command = in.Command
		}
		if in.Args != nil {
			cur.Args = in.Args
		}
		if in.URL != "" {
			cur.URL = in.URL
		}
		if in.Env != nil {
			cur.Env = in.Env
		}
		if in.Headers != nil {
			cur.Headers = in.Headers
		}
		if strings.TrimSpace(in.AccessScope) != "" {
			cur.AccessScope = in.AccessScope
		}
		if in.TimeoutSeconds > 0 {
			cur.TimeoutSeconds = in.TimeoutSeconds
		}
		if err := validateMCPServerConfig(&cur); err != nil {
			return err
		}
		if err := applyMCPSecrets(a.store, &cur, in); err != nil {
			return err
		}
		cur.UpdatedAt = now()
		st.MCPServers[id] = cur
		updated = cur
		appendAudit(st, AuditEvent{
			ActorID: u.ID, Action: "mcp.update",
			ResourceType: "mcp", ResourceID: id, Result: "allowed",
		})
		return nil
	})
	if err != nil {
		fail(w, err)
		return
	}
	respond(w, 200, map[string]any{"ok": true, "server": publicMCPServer(updated)})
}

func (a *App) deleteMCPServer(w http.ResponseWriter, r *http.Request, u User) {
	if !isSuperadmin(u) {
		fail(w, forbidden())
		return
	}
	id := strings.TrimSpace(r.PathValue("id"))
	installedDir := ""
	err := a.store.update(func(st *State) error {
		cur, ok := st.MCPServers[id]
		if !ok {
			return notfound()
		}
		installedDir = cur.InstalledDir
		delete(st.MCPServers, id)
		appendAudit(st, AuditEvent{
			ActorID: u.ID, Action: "mcp.delete",
			ResourceType: "mcp", ResourceID: id, Result: "allowed",
		})
		return nil
	})
	if err != nil {
		fail(w, err)
		return
	}
	if installedDir != "" {
		expected := a.mcpPackageDir(id)
		if strings.EqualFold(strings.TrimSpace(installedDir), expected) {
			_ = os.RemoveAll(expected)
		}
	}
	respond(w, 200, map[string]any{"ok": true})
}

func (a *App) installMCPServerEndpoint(w http.ResponseWriter, r *http.Request, u User) {
	if !isSuperadmin(u) {
		fail(w, forbidden())
		return
	}
	id := strings.TrimSpace(r.PathValue("id"))
	var cur MCPServerConfig
	var found bool
	_ = a.store.view(func(st *State) error {
		cur, found = st.MCPServers[id]
		return nil
	})
	if !found {
		fail(w, notfound())
		return
	}
	if cur.Transport != "stdio" || strings.TrimSpace(cur.PackageName) == "" {
		fail(w, bad("npm 패키지 이름이 설정된 stdio MCP 서버만 패키지 설치를 지원합니다."))
		return
	}
	installDir, entryScript, err := a.installMCPNpmPackage(r.Context(), cur.ID, cur.PackageName)
	if err != nil {
		fail(w, err)
		return
	}
	extraArgs := []string{}
	for idx, arg := range cur.Args {
		if idx == 0 && strings.Contains(strings.ToLower(arg), "node_modules") {
			continue
		}
		if strings.TrimSpace(arg) != "" && arg != entryScript {
			extraArgs = append(extraArgs, arg)
		}
	}
	cur.InstalledDir = installDir
	cur.InstalledAt = now()
	cur.Command = "node"
	cur.Args = append([]string{entryScript}, extraArgs...)

	tools, testErr := mcpListTools(r.Context(), a.store, cur)
	cur.LastTestedAt = now()
	if testErr != nil {
		cur.LastTestOK = false
		cur.LastTestMessage = compactSnippet(testErr.Error(), 240)
	} else {
		cur.LastTestOK = true
		cur.CachedTools = tools
		cur.LastTestMessage = fmt.Sprintf("설치 및 연결 성공 · 도구 %d개 확인", len(tools))
	}
	cur.UpdatedAt = now()
	err = a.store.update(func(st *State) error {
		if _, ok := st.MCPServers[id]; !ok {
			return notfound()
		}
		st.MCPServers[id] = cur
		appendAudit(st, AuditEvent{
			ActorID: u.ID, Action: "mcp.install",
			ResourceType: "mcp", ResourceID: id, Result: "allowed",
		})
		return nil
	})
	if err != nil {
		fail(w, err)
		return
	}
	respond(w, 200, map[string]any{"ok": true, "server": publicMCPServer(cur)})
}

func (a *App) testMCPServerEndpoint(w http.ResponseWriter, r *http.Request, u User) {
	if !isSuperadmin(u) {
		fail(w, forbidden())
		return
	}
	id := strings.TrimSpace(r.PathValue("id"))
	var cur MCPServerConfig
	var found bool
	_ = a.store.view(func(st *State) error {
		cur, found = st.MCPServers[id]
		return nil
	})
	if !found {
		fail(w, notfound())
		return
	}
	tools, testErr := mcpListTools(r.Context(), a.store, cur)
	testedAt := now()
	msg := ""
	okFlag := testErr == nil
	if testErr != nil {
		msg = compactSnippet(testErr.Error(), 240)
	} else {
		msg = fmt.Sprintf("연결 성공 · 도구 %d개 확인", len(tools))
	}
	var authReq mcpAuthRequiredError
	needsOAuth := testErr != nil && errors.As(testErr, &authReq)
	var updated MCPServerConfig
	_ = a.store.update(func(st *State) error {
		srv, ok := st.MCPServers[id]
		if !ok {
			return errUnchanged
		}
		srv.LastTestedAt = testedAt
		srv.LastTestOK = okFlag
		srv.LastTestMessage = msg
		if needsOAuth {
			srv.OAuthRequired = true
		} else if okFlag {
			srv.OAuthRequired = false
			srv.CachedTools = tools
		}
		srv.UpdatedAt = testedAt
		st.MCPServers[id] = srv
		updated = srv
		return nil
	})
	respond(w, 200, map[string]any{
		"ok":      okFlag,
		"message": msg,
		"tools":   tools,
		"server":  publicMCPServer(updated),
	})
}

// --- Agent Tool Execution for MCP ---

func (m *agentJobManager) resolveAuthorizedMCPServer(q AgentJob, target string) (MCPServerConfig, error) {
	target = strings.TrimSpace(target)
	var found MCPServerConfig
	var err error
	_ = m.app.store.view(func(st *State) error {
		u, uok := st.Users[q.OwnerID]
		if !uok || u.Disabled {
			err = forbidden()
			return nil
		}
		if srv, ok := st.MCPServers[target]; ok {
			if !canUserUseMCPServer(u, srv) {
				err = forbidden()
				return nil
			}
			found = srv
			return nil
		}
		for _, srv := range st.MCPServers {
			if strings.EqualFold(srv.ID, target) || strings.EqualFold(srv.Name, target) {
				if !canUserUseMCPServer(u, srv) {
					err = forbidden()
					return nil
				}
				found = srv
				return nil
			}
		}
		err = bad("연동된 MCP 서버를 찾지 못했습니다: " + target)
		return nil
	})
	return found, err
}

func (m *agentJobManager) toolMCPListTools(ctx context.Context, q AgentJob, call AgentToolCall) AgentToolResult {
	res := AgentToolResult{ID: call.ID, Name: call.Name}
	srv, err := m.resolveAuthorizedMCPServer(q, call.Target)
	if err != nil {
		res.Summary = publicAgentError(err)
		return res
	}
	tools, err := mcpListTools(ctx, m.app.store, srv)
	if err != nil {
		res.Summary = "MCP 도구 조회 실패: " + compactSnippet(err.Error(), 160)
		return res
	}
	_ = m.app.store.update(func(st *State) error {
		if saved, ok := st.MCPServers[srv.ID]; ok {
			saved.CachedTools = tools
			saved.LastTestedAt = now()
			saved.LastTestOK = true
			saved.LastTestMessage = fmt.Sprintf("연결 성공 · 도구 %d개 확인", len(tools))
			st.MCPServers[srv.ID] = saved
			return nil
		}
		return errUnchanged
	})
	raw, _ := json.Marshal(tools)
	res.OK = true
	res.Summary = fmt.Sprintf("%s 도구 %d개 조회 완료", srv.Name, len(tools))
	res.Output = limitAgentOutput(string(raw), 16000)
	return res
}

func (m *agentJobManager) toolMCPCall(ctx context.Context, q AgentJob, call AgentToolCall) AgentToolResult {
	res := AgentToolResult{ID: call.ID, Name: call.Name}
	srv, err := m.resolveAuthorizedMCPServer(q, call.Target)
	if err != nil {
		res.Summary = publicAgentError(err)
		return res
	}
	toolName := strings.TrimSpace(call.Action)
	if toolName == "" {
		res.Summary = "호출할 MCP 도구 이름(action)을 지정하세요."
		return res
	}
	args := map[string]any{}
	if rawArgs := strings.TrimSpace(call.Content); rawArgs != "" {
		if err := json.Unmarshal([]byte(rawArgs), &args); err != nil {
			res.Summary = "MCP 도구 인자(content)는 올바른 JSON 객체여야 합니다: " + err.Error()
			return res
		}
	}
	output, isToolErr, err := mcpCallTool(ctx, m.app.store, srv, toolName, args)
	if err != nil {
		res.Summary = fmt.Sprintf("%s/%s 호출 실패: %s", srv.Name, toolName, compactSnippet(err.Error(), 160))
		return res
	}
	res.Output = output
	if isToolErr {
		res.OK = false
		res.Summary = fmt.Sprintf("%s/%s 실행 오류 반환", srv.Name, toolName)
		return res
	}
	res.OK = true
	res.Summary = fmt.Sprintf("%s/%s 실행 완료", srv.Name, toolName)
	return res
}
