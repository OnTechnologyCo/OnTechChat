//go:build windows

package tray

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

func resolveTrayCLIExecutable(providerType string) string {
	var cmdName string
	var candidates []string
	profile := os.Getenv("USERPROFILE")
	local := os.Getenv("LOCALAPPDATA")
	roaming := os.Getenv("APPDATA")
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
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 4<<20)).Decode(&in); err != nil {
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
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"stdout_b64": base64.StdEncoding.EncodeToString(stdout.buf.Bytes()),
		"stderr_b64": base64.StdEncoding.EncodeToString(stderr.buf.Bytes()),
		"exit_code":  exitCode,
		"error":      errMsg,
	})
}

func startTrayCLIBridgeLoop(ctx context.Context, origin string) {
	bridge := &trayCLIBridge{}
	go func() {
		defer bridge.stop()
		client := &http.Client{Timeout: 5 * time.Second}
		username := ""
		if u, err := user.Current(); err == nil {
			username = u.Username
		}
		tick := func() {
			cfg, ok := readTrayCLIBridgeConfig()
			if !ok {
				bridge.stop()
				return
			}
			port, err := bridge.ensureRunning(cfg.Secret)
			if err != nil {
				return
			}
			body, err := json.Marshal(map[string]any{
				"port":      port,
				"username":  username,
				"providers": discoverTrayCLIProviders(),
			})
			if err != nil {
				return
			}
			target := strings.TrimRight(origin, "/") + "/api/internal/cli-bridge/register"
			req, err := http.NewRequestWithContext(ctx, http.MethodPost, target, bytes.NewReader(body))
			if err != nil {
				return
			}
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("X-OnTech-Request", "1")
			req.Header.Set("X-OnTech-Bridge-Secret", cfg.Secret)
			resp, err := client.Do(req)
			if err == nil {
				_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
				resp.Body.Close()
			}
		}
		tick()
		ticker := time.NewTicker(5 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				tick()
			}
		}
	}()
}
