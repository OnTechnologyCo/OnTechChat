package server

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

const (
	mcpProtocolVersion = "2024-11-05"
	mcpMaxResponseSize = 4 << 20
)

type mcpJSONRPCRequest struct {
	JSONRPC string `json:"jsonrpc"`
	ID      int64  `json:"id,omitempty"`
	Method  string `json:"method"`
	Params  any    `json:"params,omitempty"`
}

type mcpJSONRPCResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   *struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	} `json:"error,omitempty"`
}

type mcpClientSession interface {
	call(ctx context.Context, method string, params any) (json.RawMessage, error)
	notify(ctx context.Context, method string, params any) error
	close()
}

func decryptMCPMap(s *Store, prefix string, enc map[string]string) (map[string]string, error) {
	out := map[string]string{}
	for k, v := range enc {
		if v == "" {
			continue
		}
		plain, err := openSetting(s, prefix+"/"+k, v)
		if err != nil {
			return nil, fmt.Errorf("MCP 비밀 설정 복호화 실패(%s): %w", k, err)
		}
		out[k] = string(plain)
	}
	return out, nil
}

// --- stdio MCP transport ---

type mcpStdioSession struct {
	cmd    *exec.Cmd
	stdin  io.WriteCloser
	stdout *bufio.Reader
	stderr *bytes.Buffer
	nextID int64
}

func openMCPStdioSession(ctx context.Context, s *Store, cfg MCPServerConfig) (*mcpStdioSession, error) {
	exe, ok := resolveMCPExecutable(cfg.Command)
	if !ok {
		return nil, fmt.Errorf("MCP 실행 파일을 찾지 못했습니다: %s", cfg.Command)
	}
	cmdArgs := append([]string{}, cfg.Args...)
	var cmd *exec.Cmd
	if strings.EqualFold(filepath.Ext(exe), ".cmd") || strings.EqualFold(filepath.Ext(exe), ".bat") {
		comspec := os.Getenv("ComSpec")
		if comspec == "" {
			comspec = `C:\Windows\System32\cmd.exe`
		}
		cmd = exec.CommandContext(ctx, comspec, append([]string{"/d", "/s", "/c", exe}, cmdArgs...)...)
	} else {
		cmd = exec.CommandContext(ctx, exe, cmdArgs...)
	}
	if cfg.InstalledDir != "" {
		cmd.Dir = cfg.InstalledDir
	}
	configureHiddenCommand(cmd)
	env := append([]string{}, os.Environ()...)
	exeDir := filepath.Dir(exe)
	env = append(env, "PATH="+exeDir+string(os.PathListSeparator)+os.Getenv("PATH"))
	for k, v := range cfg.Env {
		env = append(env, k+"="+v)
	}
	if len(cfg.SecretEnvEnc) > 0 {
		secrets, err := decryptMCPMap(s, "mcp-env/"+cfg.ID, cfg.SecretEnvEnc)
		if err != nil {
			return nil, err
		}
		for k, v := range secrets {
			env = append(env, k+"="+v)
		}
	}
	cmd.Env = env
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	stdoutPipe, err := cmd.StdoutPipe()
	if err != nil {
		_ = stdin.Close()
		return nil, err
	}
	stderrBuf := &bytes.Buffer{}
	cmd.Stderr = &limitedBuffer{buf: stderrBuf, max: 16 << 10}
	if err := cmd.Start(); err != nil {
		_ = stdin.Close()
		return nil, fmt.Errorf("MCP 프로세스 시작 실패: %w", err)
	}
	return &mcpStdioSession{
		cmd:    cmd,
		stdin:  stdin,
		stdout: bufio.NewReaderSize(stdoutPipe, 64<<10),
		stderr: stderrBuf,
	}, nil
}

type limitedBuffer struct {
	buf *bytes.Buffer
	max int
}

func (l *limitedBuffer) Write(p []byte) (int, error) {
	if l.buf.Len() < l.max {
		rem := l.max - l.buf.Len()
		if len(p) < rem {
			rem = len(p)
		}
		_, _ = l.buf.Write(p[:rem])
	}
	return len(p), nil
}

func (m *mcpStdioSession) writeJSON(v any) error {
	raw, err := json.Marshal(v)
	if err != nil {
		return err
	}
	_, err = m.stdin.Write(append(raw, '\n'))
	return err
}

func (m *mcpStdioSession) notify(_ context.Context, method string, params any) error {
	return m.writeJSON(mcpJSONRPCRequest{JSONRPC: "2.0", Method: method, Params: params})
}

func (m *mcpStdioSession) call(ctx context.Context, method string, params any) (json.RawMessage, error) {
	m.nextID++
	id := m.nextID
	if err := m.writeJSON(mcpJSONRPCRequest{JSONRPC: "2.0", ID: id, Method: method, Params: params}); err != nil {
		return nil, err
	}
	type readResult struct {
		resp mcpJSONRPCResponse
		err  error
	}
	ch := make(chan readResult, 1)
	go func() {
		for {
			line, err := m.stdout.ReadBytes('\n')
			if err != nil {
				if len(bytes.TrimSpace(line)) == 0 {
					diag := compactSnippet(m.stderr.String(), 200)
					if diag != "" {
						ch <- readResult{err: fmt.Errorf("MCP 응답 종료: %s", diag)}
					} else {
						ch <- readResult{err: fmt.Errorf("MCP 응답 종료: %w", err)}
					}
					return
				}
			}
			trimmed := bytes.TrimSpace(line)
			if len(trimmed) == 0 || trimmed[0] != '{' {
				if err != nil {
					ch <- readResult{err: err}
					return
				}
				continue
			}
			var resp mcpJSONRPCResponse
			if uErr := json.Unmarshal(trimmed, &resp); uErr != nil {
				if err != nil {
					ch <- readResult{err: err}
					return
				}
				continue
			}
			// Skip server notifications that have no id.
			if len(bytes.TrimSpace(resp.ID)) == 0 || string(bytes.TrimSpace(resp.ID)) == "null" {
				if err != nil {
					ch <- readResult{err: err}
					return
				}
				continue
			}
			var gotID int64
			if json.Unmarshal(resp.ID, &gotID) == nil && gotID == id {
				ch <- readResult{resp: resp}
				return
			}
			if err != nil {
				ch <- readResult{err: err}
				return
			}
		}
	}()
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case res := <-ch:
		if res.err != nil {
			return nil, res.err
		}
		if res.resp.Error != nil {
			return nil, fmt.Errorf("MCP 오류(%d): %s", res.resp.Error.Code, res.resp.Error.Message)
		}
		return res.resp.Result, nil
	}
}

func (m *mcpStdioSession) close() {
	if m.stdin != nil {
		_ = m.stdin.Close()
	}
	if m.cmd != nil && m.cmd.Process != nil {
		done := make(chan struct{})
		go func() {
			_ = m.cmd.Wait()
			close(done)
		}()
		select {
		case <-done:
		case <-time.After(1500 * time.Millisecond):
			_ = m.cmd.Process.Kill()
			<-done
		}
	}
}

// --- Streamable HTTP MCP transport ---

type mcpHTTPSession struct {
	client       *http.Client
	store        *Store
	cfg          MCPServerConfig
	endpoint     string
	headers      map[string]string
	sessionID    string
	nextID       int64
	refreshedTry bool
}

func openMCPHTTPSession(ctx context.Context, s *Store, cfg MCPServerConfig) (*mcpHTTPSession, error) {
	if err := validateMCPURL(cfg.URL); err != nil {
		return nil, err
	}
	hdrs := map[string]string{}
	hasAuthHeader := false
	for k, v := range cfg.Headers {
		hdrs[k] = v
		if strings.EqualFold(k, "Authorization") && strings.TrimSpace(v) != "" {
			hasAuthHeader = true
		}
	}
	if len(cfg.SecretHeaderEnc) > 0 {
		secrets, err := decryptMCPMap(s, "mcp-hdr/"+cfg.ID, cfg.SecretHeaderEnc)
		if err != nil {
			return nil, err
		}
		for k, v := range secrets {
			hdrs[k] = v
			if strings.EqualFold(k, "Authorization") && strings.TrimSpace(v) != "" {
				hasAuthHeader = true
			}
		}
	}
	if !hasAuthHeader && s != nil && (cfg.OAuthAccessEnc != "" || cfg.OAuthRefreshEnc != "") {
		if bearer, err := resolveMCPOAuthBearer(ctx, s, cfg); err == nil && bearer != "" {
			hdrs["Authorization"] = "Bearer " + bearer
		}
	}
	timeout := time.Duration(cfg.TimeoutSeconds) * time.Second
	if timeout < 5*time.Second {
		timeout = 45 * time.Second
	}
	return &mcpHTTPSession{
		client: &http.Client{
			Timeout: timeout,
			CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
				return errors.New("redirect blocked")
			},
		},
		store:    s,
		cfg:      cfg,
		endpoint: cfg.URL,
		headers:  hdrs,
	}, nil
}

func parseMCPHTTPResponse(body []byte, contentType string, wantID int64) (mcpJSONRPCResponse, error) {
	trimmed := bytes.TrimSpace(body)
	if len(trimmed) == 0 {
		return mcpJSONRPCResponse{}, errors.New("빈 MCP HTTP 응답")
	}
	if strings.Contains(strings.ToLower(contentType), "text/event-stream") || bytes.HasPrefix(trimmed, []byte("event:")) || bytes.HasPrefix(trimmed, []byte("data:")) {
		var last mcpJSONRPCResponse
		found := false
		for _, rawLine := range bytes.Split(trimmed, []byte("\n")) {
			line := bytes.TrimSpace(rawLine)
			if !bytes.HasPrefix(line, []byte("data:")) {
				continue
			}
			payload := bytes.TrimSpace(bytes.TrimPrefix(line, []byte("data:")))
			if len(payload) == 0 || payload[0] != '{' {
				continue
			}
			var r mcpJSONRPCResponse
			if json.Unmarshal(payload, &r) == nil {
				last = r
				found = true
				var gotID int64
				if json.Unmarshal(r.ID, &gotID) == nil && gotID == wantID {
					return r, nil
				}
			}
		}
		if found {
			return last, nil
		}
		return mcpJSONRPCResponse{}, errors.New("SSE 스트림에서 유효한 MCP JSON-RPC 응답을 찾지 못했습니다")
	}
	var resp mcpJSONRPCResponse
	if err := json.Unmarshal(trimmed, &resp); err != nil {
		return mcpJSONRPCResponse{}, fmt.Errorf("MCP JSON 응답 파싱 실패: %w", err)
	}
	return resp, nil
}

func (m *mcpHTTPSession) send(ctx context.Context, reqObj mcpJSONRPCRequest, expectResponse bool) (json.RawMessage, error) {
	payload, err := json.Marshal(reqObj)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, m.endpoint, bytes.NewReader(payload))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	for k, v := range m.headers {
		req.Header.Set(k, v)
	}
	if m.sessionID != "" {
		req.Header.Set("Mcp-Session-Id", m.sessionID)
	}
	resp, err := m.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if sid := strings.TrimSpace(resp.Header.Get("Mcp-Session-Id")); sid != "" {
		m.sessionID = sid
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, mcpMaxResponseSize))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode == http.StatusUnauthorized {
		if m.store != nil && m.cfg.OAuthRefreshEnc != "" && !m.refreshedTry {
			m.refreshedTry = true
			if newTok, rErr := refreshMCPOAuthToken(ctx, m.store, m.cfg); rErr == nil && newTok != "" {
				m.headers["Authorization"] = "Bearer " + newTok
				return m.send(ctx, reqObj, expectResponse)
			}
		}
		return nil, mcpAuthRequiredError{detail: compactSnippet(string(body), 180)}
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		msg := compactSnippet(string(body), 180)
		if msg != "" {
			return nil, fmt.Errorf("MCP HTTP %d: %s", resp.StatusCode, msg)
		}
		return nil, fmt.Errorf("MCP HTTP %d", resp.StatusCode)
	}
	if !expectResponse {
		return nil, nil
	}
	rpcResp, err := parseMCPHTTPResponse(body, resp.Header.Get("Content-Type"), reqObj.ID)
	if err != nil {
		return nil, err
	}
	if rpcResp.Error != nil {
		return nil, fmt.Errorf("MCP 오류(%d): %s", rpcResp.Error.Code, rpcResp.Error.Message)
	}
	return rpcResp.Result, nil
}

func (m *mcpHTTPSession) notify(ctx context.Context, method string, params any) error {
	_, err := m.send(ctx, mcpJSONRPCRequest{JSONRPC: "2.0", Method: method, Params: params}, false)
	return err
}

func (m *mcpHTTPSession) call(ctx context.Context, method string, params any) (json.RawMessage, error) {
	m.nextID++
	return m.send(ctx, mcpJSONRPCRequest{JSONRPC: "2.0", ID: m.nextID, Method: method, Params: params}, true)
}

func (m *mcpHTTPSession) close() {}

func openMCPSession(ctx context.Context, s *Store, cfg MCPServerConfig) (mcpClientSession, error) {
	var sess mcpClientSession
	var err error
	switch cfg.Transport {
	case "stdio":
		sess, err = openMCPStdioSession(ctx, s, cfg)
	case "http":
		sess, err = openMCPHTTPSession(ctx, s, cfg)
	default:
		return nil, errors.New("지원하지 않는 MCP 전송 방식입니다")
	}
	if err != nil {
		return nil, err
	}
	_, err = sess.call(ctx, "initialize", map[string]any{
		"protocolVersion": mcpProtocolVersion,
		"capabilities":    map[string]any{},
		"clientInfo": map[string]string{
			"name":    "OnTechChat",
			"version": version,
		},
	})
	if err != nil {
		sess.close()
		return nil, fmt.Errorf("MCP 초기화 실패: %w", err)
	}
	_ = sess.notify(ctx, "notifications/initialized", map[string]any{})
	return sess, nil
}

func mcpListTools(ctx context.Context, s *Store, cfg MCPServerConfig) ([]MCPToolInfo, error) {
	timeout := time.Duration(cfg.TimeoutSeconds) * time.Second
	if timeout < 5*time.Second {
		timeout = 45 * time.Second
	}
	callCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	sess, err := openMCPSession(callCtx, s, cfg)
	if err != nil {
		return nil, err
	}
	defer sess.close()
	raw, err := sess.call(callCtx, "tools/list", map[string]any{})
	if err != nil {
		return nil, err
	}
	var out struct {
		Tools []struct {
			Name        string          `json:"name"`
			Description string          `json:"description"`
			InputSchema json.RawMessage `json:"inputSchema"`
		} `json:"tools"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, fmt.Errorf("MCP 도구 목록 파싱 실패: %w", err)
	}
	tools := make([]MCPToolInfo, 0, len(out.Tools))
	for _, t := range out.Tools {
		name := strings.TrimSpace(t.Name)
		if name == "" {
			continue
		}
		tools = append(tools, MCPToolInfo{
			Name:        name,
			Description: compactSnippet(t.Description, 220),
			InputSchema: t.InputSchema,
		})
		if len(tools) >= 100 {
			break
		}
	}
	return tools, nil
}

func mcpCallTool(ctx context.Context, s *Store, cfg MCPServerConfig, toolName string, arguments map[string]any) (string, bool, error) {
	timeout := time.Duration(cfg.TimeoutSeconds) * time.Second
	if timeout < 5*time.Second {
		timeout = 45 * time.Second
	}
	callCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	sess, err := openMCPSession(callCtx, s, cfg)
	if err != nil {
		return "", false, err
	}
	defer sess.close()
	if arguments == nil {
		arguments = map[string]any{}
	}
	raw, err := sess.call(callCtx, "tools/call", map[string]any{
		"name":      toolName,
		"arguments": arguments,
	})
	if err != nil {
		return "", false, err
	}
	var out struct {
		IsError bool `json:"isError"`
		Content []struct {
			Type     string `json:"type"`
			Text     string `json:"text"`
			MimeType string `json:"mimeType"`
			Resource *struct {
				URI      string `json:"uri"`
				MimeType string `json:"mimeType"`
				Text     string `json:"text"`
			} `json:"resource"`
		} `json:"content"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return limitAgentOutput(string(raw), 16000), false, nil
	}
	var parts []string
	for _, block := range out.Content {
		switch strings.ToLower(strings.TrimSpace(block.Type)) {
		case "text":
			if strings.TrimSpace(block.Text) != "" {
				parts = append(parts, block.Text)
			}
		case "resource":
			if block.Resource != nil && strings.TrimSpace(block.Resource.Text) != "" {
				parts = append(parts, block.Resource.Text)
			} else if block.Resource != nil {
				parts = append(parts, fmt.Sprintf("[MCP 리소스 수신: %s (%s)]", block.Resource.URI, block.Resource.MimeType))
			}
		case "image", "audio":
			// Per security policy, never claim to interpret raw binary image/audio unless visually inspected.
			parts = append(parts, fmt.Sprintf("[MCP 바이너리 결과 수신: %s (%s)]", block.Type, block.MimeType))
		default:
			if strings.TrimSpace(block.Text) != "" {
				parts = append(parts, block.Text)
			} else if block.Type != "" {
				parts = append(parts, fmt.Sprintf("[MCP 결과 블록: %s]", block.Type))
			}
		}
	}
	joined := strings.TrimSpace(strings.Join(parts, "\n"))
	if joined == "" {
		joined = string(raw)
	}
	return limitAgentOutput(joined, 16000), out.IsError, nil
}
