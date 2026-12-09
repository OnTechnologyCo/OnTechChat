//go:build windows

package tray

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"crypto/tls"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"
)

type cliBridgeFileConfig struct {
	Enabled  bool   `json:"enabled"`
	Secret   string `json:"secret"`
	UserSID  string `json:"user_sid"`
	Username string `json:"username,omitempty"`
}

type boundedBridgeBuf struct {
	buf      bytes.Buffer
	limit    int
	overflow bool
}

func (b *boundedBridgeBuf) Write(p []byte) (int, error) {
	n := len(p)
	left := b.limit - b.buf.Len()
	if left > 0 {
		if left > len(p) {
			left = len(p)
		}
		_, _ = b.buf.Write(p[:left])
	}
	if len(p) > left {
		b.overflow = true
	}
	return n, nil
}

func bridgeProgramDataDir() string {
	if pd := strings.TrimSpace(os.Getenv("ProgramData")); pd != "" {
		return pd
	}
	var b [260]uint16
	r, _, _ := shell32.NewProc("SHGetFolderPathW").Call(0, 0x23, 0, 0, uintptr(unsafe.Pointer(&b[0])))
	if int32(r) >= 0 {
		if s := syscall.UTF16ToString(b[:]); s != "" {
			return s
		}
	}
	return `C:\ProgramData`
}

func readTrayCLIBridgeConfig() (cliBridgeFileConfig, bool) {
	path := filepath.Join(bridgeProgramDataDir(), "OnTechChatServer", "cli-bridge", "config.json")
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

func trayRegularFile(path string) bool {
	if strings.TrimSpace(path) == "" {
		return false
	}
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular()
}

func trayShellFolder(csidl uintptr) string {
	var b [260]uint16
	r, _, _ := shell32.NewProc("SHGetFolderPathW").Call(0, csidl, 0, 0, uintptr(unsafe.Pointer(&b[0])))
	if int32(r) >= 0 {
		if s := strings.TrimSpace(syscall.UTF16ToString(b[:])); s != "" {
			return s
		}
	}
	return ""
}

func trayUserProfileDir() string {
	if p := strings.TrimSpace(os.Getenv("USERPROFILE")); p != "" {
		return p
	}
	if p := trayShellFolder(0x28); p != "" {
		return p
	}
	if p, err := os.UserHomeDir(); err == nil && strings.TrimSpace(p) != "" {
		return strings.TrimSpace(p)
	}
	return ""
}

func resolveTrayCLIExecutable(providerType string) string {
	var cmdName string
	var candidates []string
	profile := trayUserProfileDir()
	local := strings.TrimSpace(os.Getenv("LOCALAPPDATA"))
	if local == "" {
		local = trayShellFolder(0x1c)
	}
	if local == "" && profile != "" {
		local = filepath.Join(profile, "AppData", "Local")
	}
	roaming := strings.TrimSpace(os.Getenv("APPDATA"))
	if roaming == "" {
		roaming = trayShellFolder(0x1a)
	}
	if roaming == "" && profile != "" {
		roaming = filepath.Join(profile, "AppData", "Roaming")
	}
	switch providerType {
	case "antigravity_cli":
		cmdName = "agy"
		if local != "" {
			candidates = append(candidates,
				filepath.Join(local, "agy", "bin", "agy.exe"),
				filepath.Join(local, "agy", "agy.exe"),
				filepath.Join(local, "Programs", "Antigravity", "bin", "agy.exe"),
				filepath.Join(local, "Programs", "Antigravity", "agy.exe"),
				filepath.Join(local, "Microsoft", "WinGet", "Links", "agy.exe"),
				filepath.Join(local, "Microsoft", "WinGet", "Links", "agy.cmd"),
				filepath.Join(local, "Microsoft", "WindowsApps", "agy.exe"),
				filepath.Join(local, "pnpm", "agy.exe"),
				filepath.Join(local, "pnpm", "agy.cmd"),
			)
		}
		if roaming != "" {
			candidates = append(candidates,
				filepath.Join(roaming, "npm", "agy.exe"),
				filepath.Join(roaming, "npm", "agy.cmd"),
			)
		}
		if profile != "" {
			candidates = append(candidates,
				filepath.Join(profile, "scoop", "shims", "agy.exe"),
				filepath.Join(profile, "scoop", "shims", "agy.cmd"),
				filepath.Join(profile, ".local", "bin", "agy.exe"),
				filepath.Join(profile, ".agy", "bin", "agy.exe"),
			)
		}
	case "claude_cli":
		cmdName = "claude"
		if roaming != "" {
			candidates = append(candidates,
				filepath.Join(roaming, "npm", "claude.exe"),
				filepath.Join(roaming, "npm", "claude.cmd"),
			)
		}
		if local != "" {
			candidates = append(candidates,
				filepath.Join(local, "pnpm", "claude.exe"),
				filepath.Join(local, "pnpm", "claude.cmd"),
			)
		}
		if profile != "" {
			candidates = append(candidates,
				filepath.Join(profile, "scoop", "shims", "claude.exe"),
				filepath.Join(profile, "scoop", "shims", "claude.cmd"),
				filepath.Join(profile, ".local", "bin", "claude.exe"),
			)
		}
	default:
		return ""
	}
	if found, err := exec.LookPath(cmdName); err == nil && trayRegularFile(found) {
		return found
	}
	for _, c := range candidates {
		if trayRegularFile(c) {
			return c
		}
	}
	return ""
}

func discoverTrayCLIProviders() map[string]string {
	out := map[string]string{}
	for _, pt := range []string{"antigravity_cli", "claude_cli"} {
		if exe := resolveTrayCLIExecutable(pt); exe != "" {
			out[pt] = exe
		}
	}
	return out
}

type trayCLIBridge struct {
	mu     sync.Mutex
	server *http.Server
	port   int
	secret string
}

func (b *trayCLIBridge) ensureRunning(secret string) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.server != nil && b.secret == secret {
		return b.port, nil
	}
	if b.server != nil {
		_ = b.server.Close()
		b.server = nil
		b.port = 0
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, err
	}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /run", b.handleRun)
	mux.HandleFunc("POST /browser", b.handleBrowser)
	srv := &http.Server{Handler: mux, ReadHeaderTimeout: 10 * time.Second}
	b.server = srv
	b.port = ln.Addr().(*net.TCPAddr).Port
	b.secret = secret
	go func() { _ = srv.Serve(ln) }()
	return b.port, nil
}

func (b *trayCLIBridge) stop() {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.server != nil {
		_ = b.server.Close()
		b.server = nil
		b.port = 0
		b.secret = ""
	}
}

func (b *trayCLIBridge) handleRun(w http.ResponseWriter, r *http.Request) {
	host, _, err := net.SplitHostPort(strings.TrimSpace(r.RemoteAddr))
	if err != nil {
		host = strings.TrimSpace(r.RemoteAddr)
	}
	if ip := net.ParseIP(strings.Trim(host, "[]")); ip == nil || !ip.IsLoopback() {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	b.mu.Lock()
	secret := b.secret
	b.mu.Unlock()
	provided := strings.TrimSpace(r.Header.Get("X-OnTech-Bridge-Secret"))
	if secret == "" || len(provided) != len(secret) || subtle.ConstantTimeCompare([]byte(provided), []byte(secret)) != 1 {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	var in struct {
		ProviderType string   `json:"provider_type"`
		Args         []string `json:"args"`
		Stdin        string   `json:"stdin"`
		Schema       string   `json:"schema"`
		InputFiles   []struct {
			Name    string `json:"name"`
			DataB64 string `json:"data_b64"`
		} `json:"input_files"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 36<<20)).Decode(&in); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	if in.ProviderType != "antigravity_cli" && in.ProviderType != "claude_cli" {
		http.Error(w, "unsupported provider", http.StatusBadRequest)
		return
	}
	exe := resolveTrayCLIExecutable(in.ProviderType)
	if exe == "" {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"exit_code": 1, "error": "CLI executable not found in user session"})
		return
	}
	workDir, err := os.MkdirTemp("", "ontech-ai-*")
	if err != nil {
		http.Error(w, "temp dir failed", http.StatusInternalServerError)
		return
	}
	defer os.RemoveAll(workDir)
	inputHashes := map[[32]byte]struct{}{}
	if len(in.InputFiles) > 0 {
		attachDir := filepath.Join(workDir, "attachments")
		if err := os.MkdirAll(attachDir, 0700); err != nil {
			http.Error(w, "attach dir failed", http.StatusInternalServerError)
			return
		}
		var totalDecoded int64
		for i, f := range in.InputFiles {
			if i >= 4 {
				break
			}
			name := strings.TrimSpace(f.Name)
			if name == "" || len(name) > 64 || strings.ContainsAny(name, `/\`) || strings.Contains(name, "..") {
				continue
			}
			raw, decErr := base64.StdEncoding.DecodeString(f.DataB64)
			if decErr != nil || len(raw) == 0 || totalDecoded+int64(len(raw)) > 20<<20 {
				continue
			}
			totalDecoded += int64(len(raw))
			inputHashes[sha256.Sum256(raw)] = struct{}{}
			_ = os.WriteFile(filepath.Join(attachDir, name), raw, 0600)
		}
	}
	args := append([]string(nil), in.Args...)
	if strings.TrimSpace(in.Schema) != "" {
		schemaFile := filepath.Join(workDir, "schema.json")
		if err := os.WriteFile(schemaFile, []byte(in.Schema), 0600); err != nil {
			http.Error(w, "schema write failed", http.StatusInternalServerError)
			return
		}
		args = append(args, "--json-schema", schemaFile)
	}
	cmd := exec.CommandContext(r.Context(), exe, args...)
	cmd.Dir = workDir
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	cmd.WaitDelay = 3 * time.Second
	cmd.Cancel = func() error {
		if cmd.Process == nil {
			return os.ErrProcessDone
		}
		killCtx, stop := context.WithTimeout(context.Background(), 3*time.Second)
		defer stop()
		killer := exec.CommandContext(killCtx, filepath.Join(os.Getenv("SystemRoot"), "System32", "taskkill.exe"), "/PID", fmt.Sprint(cmd.Process.Pid), "/T", "/F")
		killer.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
		if killer.Run() == nil {
			return nil
		}
		return cmd.Process.Kill()
	}
	cmd.Stdin = strings.NewReader(in.Stdin)
	stdout := &boundedBridgeBuf{limit: 4 << 20}
	stderr := &boundedBridgeBuf{limit: 256 << 10}
	cmd.Stdout, cmd.Stderr = stdout, stderr
	runErr := cmd.Run()
	exitCode := 0
	errMsg := ""
	if stdout.overflow || stderr.overflow {
		errMsg = "AI CLI output exceeded limit"
		exitCode = 1
	} else if runErr != nil {
		var exitErr *exec.ExitError
		if errors.As(runErr, &exitErr) {
			exitCode = exitErr.ExitCode()
		} else {
			exitCode = 1
			errMsg = runErr.Error()
		}
	}
	var images []trayGeneratedImage
	if exitCode == 0 && errMsg == "" && in.ProviderType == "antigravity_cli" {
		images = collectTrayAntigravityImages(stdout.buf.Bytes(), workDir, inputHashes)
	}
	w.Header().Set("Content-Type", "application/json")
	respBody := map[string]any{
		"stdout_b64": base64.StdEncoding.EncodeToString(stdout.buf.Bytes()),
		"stderr_b64": base64.StdEncoding.EncodeToString(stderr.buf.Bytes()),
		"exit_code":  exitCode,
		"error":      errMsg,
	}
	if len(images) > 0 {
		respBody["images"] = images
	}
	_ = json.NewEncoder(w).Encode(respBody)
}

func (b *trayCLIBridge) handleBrowser(w http.ResponseWriter, r *http.Request) {
	host, _, err := net.SplitHostPort(strings.TrimSpace(r.RemoteAddr))
	if err != nil {
		host = strings.TrimSpace(r.RemoteAddr)
	}
	if ip := net.ParseIP(strings.Trim(host, "[]")); ip == nil || !ip.IsLoopback() {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	b.mu.Lock()
	secret := b.secret
	b.mu.Unlock()
	provided := strings.TrimSpace(r.Header.Get("X-OnTech-Bridge-Secret"))
	if secret == "" || len(provided) != len(secret) || subtle.ConstantTimeCompare([]byte(provided), []byte(secret)) != 1 {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	var req aiBrowserRequest
	if err := json.NewDecoder(io.LimitReader(r.Body, 256<<10)).Decode(&req); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	out := executeAIBrowserAction(r.Context(), req)
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(out)
}

type trayGeneratedImage struct {
	MIME    string `json:"mime"`
	DataB64 string `json:"data_b64"`
}

func isSafeTrayConvID(id string) bool {
	if len(id) < 16 || len(id) > 80 {
		return false
	}
	for i := 0; i < len(id); i++ {
		c := id[i]
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || c == '-' || c == '_') {
			return false
		}
	}
	return true
}

func extractTrayAntigravityConvIDs(out []byte) []string {
	seen := map[string]struct{}{}
	ids := []string{}
	add := func(raw string) {
		id := strings.TrimSpace(raw)
		if !isSafeTrayConvID(id) {
			return
		}
		if _, ok := seen[id]; ok {
			return
		}
		seen[id] = struct{}{}
		ids = append(ids, id)
	}
	for _, line := range bytes.Split(out, []byte("\n")) {
		line = bytes.TrimSpace(line)
		if len(line) == 0 {
			continue
		}
		var env struct {
			ConversationID string `json:"conversation_id"`
			Result         *struct {
				ConversationID string `json:"conversation_id"`
			} `json:"result"`
			StepUpdate *struct {
				ConversationID string `json:"conversation_id"`
				SubagentInfo   *struct {
					Subagents []struct {
						ConversationID string `json:"conversation_id"`
					} `json:"subagents"`
				} `json:"subagent_info"`
			} `json:"step_update"`
		}
		if json.Unmarshal(line, &env) != nil {
			continue
		}
		add(env.ConversationID)
		if env.Result != nil {
			add(env.Result.ConversationID)
		}
		if env.StepUpdate != nil {
			add(env.StepUpdate.ConversationID)
			if env.StepUpdate.SubagentInfo != nil {
				for _, sub := range env.StepUpdate.SubagentInfo.Subagents {
					add(sub.ConversationID)
				}
			}
		}
	}
	return ids
}

func parseTrayWebPDimensions(data []byte) (int, int, bool) {
	if len(data) < 30 || string(data[0:4]) != "RIFF" || string(data[8:12]) != "WEBP" {
		return 0, 0, false
	}
	switch string(data[12:16]) {
	case "VP8X":
		w := 1 + (int(data[24]) | int(data[25])<<8 | int(data[26])<<16)
		h := 1 + (int(data[27]) | int(data[28])<<8 | int(data[29])<<16)
		return w, h, w > 0 && h > 0
	case "VP8 ":
		if data[23] != 0x9d || data[24] != 0x01 || data[25] != 0x2a {
			return 0, 0, false
		}
		w := int(data[26]) | (int(data[27])&0x3f)<<8
		h := int(data[28]) | (int(data[29])&0x3f)<<8
		return w, h, w > 0 && h > 0
	case "VP8L":
		if data[20] != 0x2f {
			return 0, 0, false
		}
		bits := uint32(data[21]) | uint32(data[22])<<8 | uint32(data[23])<<16 | uint32(data[24])<<24
		w := int(bits&0x3fff) + 1
		h := int((bits>>14)&0x3fff) + 1
		return w, h, w > 0 && h > 0
	}
	return 0, 0, false
}

func decodeTrayImageMIME(data []byte) (string, bool) {
	if len(data) == 0 || len(data) > 15<<20 {
		return "", false
	}
	if cfg, format, err := image.DecodeConfig(bytes.NewReader(data)); err == nil {
		if (format == "png" || format == "jpeg" || format == "gif") && cfg.Width >= 1 && cfg.Height >= 1 && int64(cfg.Width)*int64(cfg.Height) <= 40000000 {
			return "image/" + format, true
		}
	}
	if w, h, ok := parseTrayWebPDimensions(data); ok && w >= 1 && h >= 1 && int64(w)*int64(h) <= 40000000 {
		return "image/webp", true
	}
	return "", false
}

func collectTrayImagesInDir(dir string, seen map[[32]byte]struct{}, out *[]trayGeneratedImage) {
	if strings.TrimSpace(dir) == "" || len(*out) >= 4 {
		return
	}
	info, err := os.Lstat(dir)
	if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return
	}
	_ = filepath.WalkDir(dir, func(path string, d os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return nil
		}
		if d.Type()&os.ModeSymlink != 0 {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if d.IsDir() {
			if path != dir && (strings.EqualFold(d.Name(), ".system_generated") || strings.EqualFold(d.Name(), "attachments")) {
				return filepath.SkipDir
			}
			return nil
		}
		if len(*out) >= 4 {
			return filepath.SkipAll
		}
		ext := strings.ToLower(filepath.Ext(d.Name()))
		if ext != ".png" && ext != ".jpg" && ext != ".jpeg" && ext != ".gif" && ext != ".webp" {
			return nil
		}
		fi, err := os.Lstat(path)
		if err != nil || !fi.Mode().IsRegular() || fi.Size() <= 0 || fi.Size() > 15<<20 {
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return nil
		}
		mime, ok := decodeTrayImageMIME(data)
		if !ok {
			return nil
		}
		sum := sha256.Sum256(data)
		if _, dup := seen[sum]; dup {
			return nil
		}
		seen[sum] = struct{}{}
		*out = append(*out, trayGeneratedImage{
			MIME:    mime,
			DataB64: base64.StdEncoding.EncodeToString(data),
		})
		return nil
	})
}

func collectTrayAntigravityImages(out []byte, workDir string, excludeHashes map[[32]byte]struct{}) []trayGeneratedImage {
	seen := map[[32]byte]struct{}{}
	for h := range excludeHashes {
		seen[h] = struct{}{}
	}
	var images []trayGeneratedImage
	profile := trayUserProfileDir()
	if profile != "" {
		brainRoot := filepath.Join(profile, ".gemini", "antigravity-cli", "brain")
		for _, convID := range extractTrayAntigravityConvIDs(out) {
			collectTrayImagesInDir(filepath.Join(brainRoot, convID), seen, &images)
		}
	}
	collectTrayImagesInDir(workDir, seen, &images)
	return images
}

func newLoopbackBridgeClient() *http.Client {
	return &http.Client{
		Timeout: 5 * time.Second,
		Transport: &http.Transport{
			// Loopback-only registration to the local OnTechChat server, whose TLS cert
			// is issued for the external domain/IP rather than 127.0.0.1.
			// Authenticated with the 256-bit X-OnTech-Bridge-Secret shared secret.
			TLSClientConfig: &tls.Config{InsecureSkipVerify: true},
		},
		CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
			return errors.New("redirect blocked")
		},
	}
}

func registerTrayBridgeOnce(ctx context.Context, client *http.Client, origin string, port int, username, secret string, providers map[string]string) ([]string, error) {
	base, err := validateLocalURL(origin)
	if err != nil {
		return nil, err
	}
	body, err := json.Marshal(map[string]any{
		"port":      port,
		"username":  username,
		"providers": providers,
	})
	if err != nil {
		return nil, err
	}
	target := strings.TrimRight(base, "/") + "/api/internal/cli-bridge/register"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, target, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-OnTech-Request", "1")
	req.Header.Set("X-OnTech-Bridge-Secret", secret)
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 16384))
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("bridge register HTTP %d", resp.StatusCode)
	}
	var out struct {
		OK              bool     `json:"ok"`
		WarmupProviders []string `json:"warmup_providers"`
	}
	_ = json.Unmarshal(raw, &out)
	return out.WarmupProviders, nil
}

func hasNonEmptyDir(path string) bool {
	entries, err := os.ReadDir(path)
	return err == nil && len(entries) > 0
}

func hasLocalCLISessionHistory(providerType string) bool {
	profile := trayUserProfileDir()
	if profile == "" {
		return false
	}
	switch providerType {
	case "antigravity_cli":
		root := filepath.Join(profile, ".gemini", "antigravity-cli")
		return hasNonEmptyDir(filepath.Join(root, "brain")) ||
			hasNonEmptyDir(filepath.Join(root, "conversations")) ||
			trayRegularFile(filepath.Join(root, "settings.json"))
	case "claude_cli":
		root := filepath.Join(profile, ".claude")
		return hasNonEmptyDir(filepath.Join(root, "projects")) ||
			trayRegularFile(filepath.Join(root, "history.jsonl")) ||
			trayRegularFile(filepath.Join(root, ".credentials.json"))
	default:
		return false
	}
}

// warmupTrayCLI runs a lightweight non-billing command once on tray startup
// when local or server CLI session history exists so the CLI runtime/daemon
// and OS cache are warm before the user's first AI message.
func warmupTrayCLI(ctx context.Context, providerType, exe string) error {
	if strings.TrimSpace(exe) == "" || !trayRegularFile(exe) {
		return nil
	}
	timeout := 25 * time.Second
	args := []string{"--version"}
	switch providerType {
	case "antigravity_cli":
		args = []string{"models"}
	case "claude_cli":
		args = []string{"--version"}
		timeout = 15 * time.Second
	default:
		return nil
	}
	runCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	cmd := exec.CommandContext(runCtx, exe, args...)
	if strings.EqualFold(filepath.Ext(exe), ".cmd") || strings.EqualFold(filepath.Ext(exe), ".bat") {
		comspec := os.Getenv("ComSpec")
		if comspec == "" {
			comspec = `C:\Windows\System32\cmd.exe`
		}
		cmdArgs := append([]string{"/d", "/s", "/c", exe}, args...)
		cmd = exec.CommandContext(runCtx, comspec, cmdArgs...)
	}
	cmd.Dir = os.TempDir()
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
	var discard bytes.Buffer
	cmd.Stdout = &discard
	cmd.Stderr = &discard
	return cmd.Run()
}

type trayBridgeLiveStatus struct {
	Configured bool
	Connected  bool
	LastOK     time.Time
	LastError  string
}

var (
	trayBridgeStatusMu sync.RWMutex
	trayBridgeStatus   trayBridgeLiveStatus
)

func currentTrayBridgeStatus() trayBridgeLiveStatus {
	trayBridgeStatusMu.RLock()
	st := trayBridgeStatus
	trayBridgeStatusMu.RUnlock()
	if st.Connected && !st.LastOK.IsZero() && time.Since(st.LastOK) > 25*time.Second {
		st.Connected = false
	}
	return st
}

func setTrayBridgeStatus(configured, connected bool, errMsg string) {
	trayBridgeStatusMu.Lock()
	defer trayBridgeStatusMu.Unlock()
	trayBridgeStatus.Configured = configured
	if connected {
		trayBridgeStatus.Connected = true
		trayBridgeStatus.LastOK = time.Now()
		trayBridgeStatus.LastError = ""
		return
	}
	trayBridgeStatus.LastError = errMsg
	if !configured || trayBridgeStatus.LastOK.IsZero() || time.Since(trayBridgeStatus.LastOK) > 20*time.Second {
		trayBridgeStatus.Connected = false
	}
}

func startTrayCLIBridgeLoop(ctx context.Context, origin string) {
	bridge := &trayCLIBridge{}
	go func() {
		defer bridge.stop()
		client := newLoopbackBridgeClient()
		currentOrigin := origin
		username := ""
		if u, err := user.Current(); err == nil {
			username = u.Username
		}
		warmed := map[string]bool{}
		maybeWarmup := func(providers map[string]string, serverRequested []string) {
			requested := map[string]bool{}
			for _, pt := range serverRequested {
				requested[pt] = true
			}
			for pt, exe := range providers {
				if warmed[pt] || exe == "" {
					continue
				}
				if requested[pt] || hasLocalCLISessionHistory(pt) {
					warmed[pt] = true
					go func(providerType, execPath string) {
						_ = warmupTrayCLI(ctx, providerType, execPath)
					}(pt, exe)
				}
			}
		}
		tick := func() bool {
			cfg, ok := readTrayCLIBridgeConfig()
			if !ok {
				bridge.stop()
				setTrayBridgeStatus(false, false, "")
				return false
			}
			port, err := bridge.ensureRunning(cfg.Secret)
			if err != nil {
				setTrayBridgeStatus(true, false, err.Error())
				return false
			}
			providers := discoverTrayCLIProviders()
			maybeWarmup(providers, nil)
			warmupRequested, err := registerTrayBridgeOnce(ctx, client, currentOrigin, port, username, cfg.Secret, providers)
			if err != nil {
				if exePath, exeErr := os.Executable(); exeErr == nil {
					if epRaw, rErr := os.ReadFile(filepath.Join(filepath.Dir(exePath), endpointFilename)); rErr == nil {
						if refreshed, dErr := decodeEndpoint(epRaw); dErr == nil && refreshed != "" && refreshed != currentOrigin {
							currentOrigin = refreshed
							if warmup2, err2 := registerTrayBridgeOnce(ctx, client, currentOrigin, port, username, cfg.Secret, providers); err2 == nil {
								maybeWarmup(providers, warmup2)
								setTrayBridgeStatus(true, true, "")
								return true
							} else {
								err = err2
							}
						}
					}
				}
				setTrayBridgeStatus(true, false, err.Error())
				return false
			}
			maybeWarmup(providers, warmupRequested)
			setTrayBridgeStatus(true, true, "")
			return true
		}
		connected := tick()
		for {
			delay := 5 * time.Second
			if !connected {
				delay = 2 * time.Second
			}
			timer := time.NewTimer(delay)
			select {
			case <-ctx.Done():
				timer.Stop()
				return
			case <-timer.C:
				connected = tick()
			}
		}
	}()
}
