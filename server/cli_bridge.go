package server

import (
	"bytes"
	"context"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const cliBridgePrefix = "bridge://"
const cliBridgeFreshWindow = 90 * time.Second

type cliBridgeFileConfig struct {
	Enabled  bool   `json:"enabled"`
	Secret   string `json:"secret"`
	UserSID  string `json:"user_sid"`
	Username string `json:"username,omitempty"`
}

type cliBridgeState struct {
	mu        sync.RWMutex
	port      int
	secret    string
	username  string
	providers map[string]string
	updatedAt time.Time
}

var activeCLIBridge = &cliBridgeState{}

func cliBridgeConfigPath(dataDir string) string {
	dir := strings.TrimSpace(dataDir)
	if dir == "" {
		return ""
	}
	return filepath.Join(filepath.Dir(filepath.Clean(dir)), "cli-bridge", "config.json")
}

func loadCLIBridgeFileConfig(dataDir string) (cliBridgeFileConfig, bool) {
	path := cliBridgeConfigPath(dataDir)
	if path == "" {
		return cliBridgeFileConfig{}, false
	}
	raw, err := os.ReadFile(path)
	if err != nil || len(raw) > 16<<10 {
		return cliBridgeFileConfig{}, false
	}
	var cfg cliBridgeFileConfig
	if json.Unmarshal(raw, &cfg) != nil || !cfg.Enabled || len(cfg.Secret) < 32 {
		return cliBridgeFileConfig{}, false
	}
	return cfg, true
}

func isLoopbackRemoteAddr(remoteAddr string) bool {
	host, _, err := net.SplitHostPort(strings.TrimSpace(remoteAddr))
	if err != nil {
		host = strings.TrimSpace(remoteAddr)
	}
	ip := net.ParseIP(strings.Trim(host, "[]"))
	return ip != nil && ip.IsLoopback()
}

func activeCLIBridgeExecutable(providerType string) (string, bool) {
	if providerType != "antigravity_cli" && providerType != "claude_cli" {
		return "", false
	}
	activeCLIBridge.mu.RLock()
	defer activeCLIBridge.mu.RUnlock()
	if activeCLIBridge.port <= 0 || activeCLIBridge.secret == "" || time.Since(activeCLIBridge.updatedAt) > cliBridgeFreshWindow {
		return "", false
	}
	exe := strings.TrimSpace(activeCLIBridge.providers[providerType])
	if exe == "" {
		return "", false
	}
	return cliBridgePrefix + providerType + "|" + exe, true
}

func cliBridgeDiagnosticReason(providerType string) string {
	activeCLIBridge.mu.RLock()
	port := activeCLIBridge.port
	secret := activeCLIBridge.secret
	updatedAt := activeCLIBridge.updatedAt
	exe := strings.TrimSpace(activeCLIBridge.providers[providerType])
	activeCLIBridge.mu.RUnlock()
	if port <= 0 || secret == "" || updatedAt.IsZero() {
		return "원인: 트레이 브리지 미연결(트레이 미실행 또는 로그인 전)"
	}
	if age := time.Since(updatedAt); age > cliBridgeFreshWindow {
		return fmt.Sprintf("원인: 트레이 브리지 연결 만료(마지막 신호 %d초 전)", int(age.Seconds()))
	}
	if exe == "" {
		return "원인: 트레이 브리지 연결됨, 사용자 세션에서 CLI 실행 파일 미발견"
	}
	return "원인: 브리지 연결 정상"
}

func formatCLIBridgeExecutable(raw string) string {
	if !strings.HasPrefix(raw, cliBridgePrefix) {
		return raw
	}
	rest := strings.TrimPrefix(raw, cliBridgePrefix)
	_, path, ok := strings.Cut(rest, "|")
	if !ok {
		return raw
	}
	activeCLIBridge.mu.RLock()
	user := activeCLIBridge.username
	activeCLIBridge.mu.RUnlock()
	if user != "" {
		return "트레이 브리지(" + user + ") · " + path
	}
	return "트레이 브리지 · " + path
}

func parseCLIBridgeExecutable(raw string) (providerType string, displayPath string, ok bool) {
	if !strings.HasPrefix(raw, cliBridgePrefix) {
		return "", "", false
	}
	rest := strings.TrimPrefix(raw, cliBridgePrefix)
	pt, dp, found := strings.Cut(rest, "|")
	if !found || (pt != "antigravity_cli" && pt != "claude_cli") {
		return "", "", false
	}
	return pt, dp, true
}

func hasExistingAISession(st *State) bool {
	if st == nil {
		return false
	}
	if len(st.AIRequests) > 0 || len(st.AgentJobs) > 0 {
		return true
	}
	aiRooms := map[string]bool{}
	for id, r := range st.Rooms {
		if r.Kind == "ai" {
			aiRooms[id] = true
		}
	}
	if len(aiRooms) == 0 {
		return false
	}
	for _, m := range st.Messages {
		if aiRooms[m.RoomID] {
			return true
		}
	}
	return false
}

func (a *App) cliBridgeWarmupProviders() []string {
	if !a.cfg.AI.Enabled {
		return nil
	}
	hasSession := false
	_ = a.store.view(func(st *State) error {
		hasSession = hasExistingAISession(st)
		return nil
	})
	if !hasSession {
		return nil
	}
	seen := map[string]bool{}
	out := []string{}
	for _, p := range a.cfg.AI.Providers {
		if !p.Enabled {
			continue
		}
		if (p.Type == "antigravity_cli" || p.Type == "claude_cli") && !seen[p.Type] {
			seen[p.Type] = true
			out = append(out, p.Type)
		}
	}
	return out
}

// startStartupCLIWarmup pre-warms server-local Codex CLI in the background when
// existing AI session history is present so the first response after boot is fast.
func (a *App) startStartupCLIWarmup() {
	if !a.cfg.AI.Enabled {
		return
	}
	hasSession := false
	_ = a.store.view(func(st *State) error {
		hasSession = hasExistingAISession(st)
		return nil
	})
	if !hasSession {
		return
	}
	for _, p := range a.cfg.AI.Providers {
		if !p.Enabled || p.Type != "codex_cli" {
			continue
		}
		exe, ok := resolveAIConfigurationExecutable(p)
		if !ok || strings.HasPrefix(exe, cliBridgePrefix) {
			continue
		}
		a.wg.Add(1)
		go func(execPath string) {
			defer a.wg.Done()
			ctx, cancel := context.WithTimeout(a.ctx, 20*time.Second)
			defer cancel()
			_, _, _ = (execAICommandRunner{}).Run(ctx, execPath, []string{"--version"}, "", "")
		}(exe)
		break
	}
}

func (a *App) registerCLIBridge(w http.ResponseWriter, r *http.Request) {
	if !isLoopbackRemoteAddr(r.RemoteAddr) {
		fail(w, forbidden())
		return
	}
	cfg, ok := loadCLIBridgeFileConfig(a.cfg.DataDir)
	if !ok {
		fail(w, apiError{403, "CLI 브리지 설정이 활성화되어 있지 않습니다."})
		return
	}
	provided := strings.TrimSpace(r.Header.Get("X-OnTech-Bridge-Secret"))
	if len(provided) != len(cfg.Secret) || subtle.ConstantTimeCompare([]byte(provided), []byte(cfg.Secret)) != 1 {
		fail(w, forbidden())
		return
	}
	var in struct {
		Port      int               `json:"port"`
		Username  string            `json:"username"`
		Providers map[string]string `json:"providers"`
	}
	if err := decode(w, r, &in); err != nil {
		fail(w, err)
		return
	}
	if in.Port < 1 || in.Port > 65535 {
		fail(w, bad("invalid bridge port"))
		return
	}
	cleanProviders := map[string]string{}
	for _, allowed := range []string{"antigravity_cli", "claude_cli"} {
		if path := strings.TrimSpace(in.Providers[allowed]); path != "" && len(path) <= 1024 {
			cleanProviders[allowed] = path
		}
	}
	activeCLIBridge.mu.Lock()
	activeCLIBridge.port = in.Port
	activeCLIBridge.secret = cfg.Secret
	activeCLIBridge.username = strings.TrimSpace(in.Username)
	if activeCLIBridge.username == "" {
		activeCLIBridge.username = cfg.Username
	}
	activeCLIBridge.providers = cleanProviders
	activeCLIBridge.updatedAt = time.Now()
	activeCLIBridge.mu.Unlock()
	respond(w, 200, map[string]any{
		"ok":               true,
		"warmup_providers": a.cliBridgeWarmupProviders(),
	})
}

func runViaCLIBridge(ctx context.Context, providerType string, args []string, stdin string) ([]byte, []byte, error) {
	activeCLIBridge.mu.RLock()
	port := activeCLIBridge.port
	secret := activeCLIBridge.secret
	fresh := port > 0 && secret != "" && time.Since(activeCLIBridge.updatedAt) <= cliBridgeFreshWindow
	activeCLIBridge.mu.RUnlock()
	if !fresh {
		return nil, nil, errors.New("트레이 로컬 AI CLI 브리지가 연결되어 있지 않습니다. 서버 PC 트레이가 실행 중인지 확인하세요.")
	}
	// If args contains --json-schema <tempFile>, read the schema file here so the
	// desktop user's tray process does not need read access to LocalService's Temp dir.
	schemaContent := ""
	cleanArgs := make([]string, 0, len(args))
	for i := 0; i < len(args); i++ {
		if args[i] == "--json-schema" && i+1 < len(args) {
			candidate := args[i+1]
			if raw, err := os.ReadFile(candidate); err == nil {
				schemaContent = string(raw)
				i++
				continue
			}
		}
		cleanArgs = append(cleanArgs, args[i])
	}
	type bridgeInputFile struct {
		Name    string `json:"name"`
		DataB64 string `json:"data_b64"`
	}
	var inputFiles []bridgeInputFile
	if providerType == "antigravity_cli" {
		if media := mediaFrom(ctx); media != nil {
			var totalBytes int64
			for _, in := range media.Inputs {
				if len(inputFiles) >= 4 || in.StageName == "" || len(in.Data) == 0 || !safeStageAttachmentName(in.StageName) {
					continue
				}
				if totalBytes+int64(len(in.Data)) > 20<<20 {
					break
				}
				totalBytes += int64(len(in.Data))
				inputFiles = append(inputFiles, bridgeInputFile{
					Name:    in.StageName,
					DataB64: base64.StdEncoding.EncodeToString(in.Data),
				})
			}
		}
	}
	payload, err := json.Marshal(struct {
		ProviderType string            `json:"provider_type"`
		Args         []string          `json:"args"`
		Stdin        string            `json:"stdin"`
		Schema       string            `json:"schema,omitempty"`
		InputFiles   []bridgeInputFile `json:"input_files,omitempty"`
	}{
		ProviderType: providerType,
		Args:         cleanArgs,
		Stdin:        stdin,
		Schema:       schemaContent,
		InputFiles:   inputFiles,
	})
	if err != nil {
		return nil, nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, fmt.Sprintf("http://127.0.0.1:%d/run", port), bytes.NewReader(payload))
	if err != nil {
		return nil, nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-OnTech-Bridge-Secret", secret)
	client := &http.Client{
		CheckRedirect: func(_ *http.Request, _ []*http.Request) error { return errors.New("redirect blocked") },
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 48<<20))
	if err != nil {
		return nil, nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, body, fmt.Errorf("CLI bridge HTTP %d", resp.StatusCode)
	}
	var out struct {
		StdoutB64 string `json:"stdout_b64"`
		StderrB64 string `json:"stderr_b64"`
		ExitCode  int    `json:"exit_code"`
		Error     string `json:"error"`
		Images    []struct {
			MIME    string `json:"mime"`
			DataB64 string `json:"data_b64"`
		} `json:"images"`
	}
	if err := json.Unmarshal(body, &out); err != nil {
		return nil, body, err
	}
	stdout, _ := base64.StdEncoding.DecodeString(out.StdoutB64)
	stderr, _ := base64.StdEncoding.DecodeString(out.StderrB64)
	if out.Error != "" {
		return stdout, stderr, errors.New(out.Error)
	}
	if out.ExitCode != 0 {
		return stdout, stderr, fmt.Errorf("CLI exited with code %d", out.ExitCode)
	}
	if media := mediaFrom(ctx); media != nil && len(out.Images) > 0 {
		for _, img := range out.Images {
			raw, decErr := base64.StdEncoding.DecodeString(img.DataB64)
			if decErr != nil || len(raw) == 0 {
				continue
			}
			_ = appendValidatedGeneratedImage(media, raw)
		}
	}
	return stdout, stderr, nil
}

type bridgeBrowserRequest struct {
	Action  string `json:"action"`
	URL     string `json:"url,omitempty"`
	TabID   string `json:"tab_id,omitempty"`
	Target  string `json:"target,omitempty"`
	Content string `json:"content,omitempty"`
	Submit  bool   `json:"submit,omitempty"`
}

type bridgeBrowserTab struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	URL   string `json:"url"`
}

type bridgeBrowserResponse struct {
	OK                 bool               `json:"ok"`
	Running            bool               `json:"running"`
	BrowserName        string             `json:"browser_name,omitempty"`
	ProfileDir         string             `json:"profile_dir,omitempty"`
	Tabs               []bridgeBrowserTab `json:"tabs,omitempty"`
	TabID              string             `json:"tab_id,omitempty"`
	URL                string             `json:"url,omitempty"`
	Title              string             `json:"title,omitempty"`
	Text               string             `json:"text,omitempty"`
	Elements           []string           `json:"elements,omitempty"`
	ScreenshotB64      string             `json:"screenshot_b64,omitempty"`
	ScreenshotAttached bool               `json:"-"`
	Message            string             `json:"message,omitempty"`
	Error              string             `json:"error,omitempty"`
}

func callCLIBridgeBrowser(ctx context.Context, br bridgeBrowserRequest) (bridgeBrowserResponse, error) {
	var out bridgeBrowserResponse
	activeCLIBridge.mu.RLock()
	port := activeCLIBridge.port
	secret := activeCLIBridge.secret
	fresh := port > 0 && secret != "" && time.Since(activeCLIBridge.updatedAt) <= cliBridgeFreshWindow
	activeCLIBridge.mu.RUnlock()
	if !fresh {
		return out, errors.New("트레이 로컬 AI CLI 브리지가 연결되어 있지 않습니다. 서버 PC 트레이 우클릭 → 「로컬 AI CLI 연결」을 켜고 트레이가 실행 중인지 확인하세요.")
	}
	payload, err := json.Marshal(br)
	if err != nil {
		return out, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, fmt.Sprintf("http://127.0.0.1:%d/browser", port), bytes.NewReader(payload))
	if err != nil {
		return out, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-OnTech-Bridge-Secret", secret)
	client := &http.Client{
		Timeout: 90 * time.Second,
		CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
			return errors.New("redirect blocked")
		},
	}
	resp, err := client.Do(req)
	if err != nil {
		return out, fmt.Errorf("AI 전용 브라우저 브리지 호출 실패: %w", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 24<<20))
	if err != nil {
		return out, err
	}
	if resp.StatusCode != http.StatusOK {
		return out, fmt.Errorf("AI 전용 브라우저 브리지 HTTP %d", resp.StatusCode)
	}
	if err := json.Unmarshal(body, &out); err != nil {
		return out, err
	}
	if out.ScreenshotB64 != "" {
		if raw, decErr := base64.StdEncoding.DecodeString(out.ScreenshotB64); decErr == nil && len(raw) > 0 {
			if media := mediaFrom(ctx); media != nil {
				if appendValidatedGeneratedImage(media, raw) == nil {
					out.ScreenshotAttached = true
				}
			}
		}
		out.ScreenshotB64 = ""
	}
	return out, nil
}
