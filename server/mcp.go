package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

type MCPToolInfo struct {
	Name        string          `json:"name"`
	Description string          `json:"description,omitempty"`
	InputSchema json.RawMessage `json:"input_schema,omitempty"`
}

type MCPServerConfig struct {
	ID              string            `json:"id"`
	Name            string            `json:"name"`
	Description     string            `json:"description,omitempty"`
	Enabled         bool              `json:"enabled"`
	Transport       string            `json:"transport"` // "stdio" | "http"
	PackageName     string            `json:"package_name,omitempty"`
	Command         string            `json:"command,omitempty"`
	Args            []string          `json:"args,omitempty"`
	URL             string            `json:"url,omitempty"`
	Env             map[string]string `json:"env,omitempty"`
	SecretEnvEnc    map[string]string `json:"secret_env_enc,omitempty"`
	Headers              map[string]string `json:"headers,omitempty"`
	SecretHeaderEnc      map[string]string `json:"secret_header_enc,omitempty"`
	OAuthIssuer          string            `json:"oauth_issuer,omitempty"`
	OAuthAuthEndpoint    string            `json:"oauth_auth_endpoint,omitempty"`
	OAuthTokenEndpoint   string            `json:"oauth_token_endpoint,omitempty"`
	OAuthClientID        string            `json:"oauth_client_id,omitempty"`
	OAuthClientSecretEnc string            `json:"oauth_client_secret_enc,omitempty"`
	OAuthRedirectURI     string            `json:"oauth_redirect_uri,omitempty"`
	OAuthScope           string            `json:"oauth_scope,omitempty"`
	OAuthAccessEnc       string            `json:"oauth_access_enc,omitempty"`
	OAuthRefreshEnc      string            `json:"oauth_refresh_enc,omitempty"`
	OAuthExpiresAt       int64             `json:"oauth_expires_at,omitempty"`
	OAuthRequired        bool              `json:"oauth_required,omitempty"`
	AccessScope          string            `json:"access_scope"` // "admin_only" | "all_users"
	TimeoutSeconds  int               `json:"timeout_seconds"`
	InstalledDir    string            `json:"installed_dir,omitempty"`
	InstalledAt     int64             `json:"installed_at,omitempty"`
	LastTestedAt    int64             `json:"last_tested_at,omitempty"`
	LastTestOK      bool              `json:"last_test_ok,omitempty"`
	LastTestMessage string            `json:"last_test_message,omitempty"`
	CachedTools     []MCPToolInfo     `json:"cached_tools,omitempty"`
	CreatedAt       int64             `json:"created_at"`
	UpdatedAt       int64             `json:"updated_at"`
}

type MCPPreset struct {
	ID               string   `json:"id"`
	Icon             string   `json:"icon,omitempty"`
	Category         string   `json:"category,omitempty"`
	Name             string   `json:"name"`
	Description      string   `json:"description"`
	Transport        string   `json:"transport"`
	PackageName      string   `json:"package_name,omitempty"`
	Command          string   `json:"command,omitempty"`
	Args             []string `json:"args,omitempty"`
	URL              string   `json:"url,omitempty"`
	AccessScope      string   `json:"access_scope"`
	NeedsArg         string   `json:"needs_arg,omitempty"`
	NeedsSecretKey   string   `json:"needs_secret_key,omitempty"`
	NeedsSecretLabel string   `json:"needs_secret_label,omitempty"`
}

var (
	mcpIDPattern     = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{1,47}$`)
	mcpEnvKeyPattern = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]{0,63}$`)
	mcpHdrKeyPattern = regexp.MustCompile(`^[A-Za-z0-9-]{1,64}$`)
	mcpNpmPkgPattern = regexp.MustCompile(`^(@[a-z0-9][a-z0-9._-]*/)?[a-z0-9][a-z0-9._-]*(@[a-zA-Z0-9._-]+)?$`)
)

func builtinMCPPresets() []MCPPreset {
	return []MCPPreset{
		{
			ID:               "github",
			Icon:             "🐙",
			Category:         "서비스 커넥터",
			Name:             "GitHub 커넥터",
			Description:      "GitHub 저장소·이슈·PR·코드 검색 및 생성을 온테크 AI가 직접 처리합니다.",
			Transport:        "stdio",
			PackageName:      "@modelcontextprotocol/server-github",
			AccessScope:      "admin_only",
			NeedsSecretKey:   "GITHUB_PERSONAL_ACCESS_TOKEN",
			NeedsSecretLabel: "GitHub Personal Access Token (ghp_... / github_pat_...)",
		},
		{
			ID:               "notion",
			Icon:             "📝",
			Category:         "서비스 커넥터",
			Name:             "Notion 커넥터",
			Description:      "Notion 페이지·데이터베이스 검색, 읽기, 생성 및 편집을 AI가 연동 처리합니다.",
			Transport:        "stdio",
			PackageName:      "@notionhq/notion-mcp-server",
			AccessScope:      "admin_only",
			NeedsSecretKey:   "NOTION_TOKEN",
			NeedsSecretLabel: "Notion Integration Token (ntn_... / secret_...)",
		},
		{
			ID:               "brave-search",
			Icon:             "🔎",
			Category:         "서비스 커넥터",
			Name:             "Brave 검색 커넥터",
			Description:      "Brave Search API로 빠르고 정확한 웹·로컬 검색 결과를 AI가 직접 조회합니다.",
			Transport:        "stdio",
			PackageName:      "@modelcontextprotocol/server-brave-search",
			AccessScope:      "all_users",
			NeedsSecretKey:   "BRAVE_API_KEY",
			NeedsSecretLabel: "Brave Search API Key",
		},
		{
			ID:          "memory",
			Icon:        "🧠",
			Category:    "공식 MCP",
			Name:        "지식 그래프 메모리",
			Description: "공식 MCP 지식 그래프 서버. 엔티티·관계·관찰을 구조화해 저장하고 검색합니다.",
			Transport:   "stdio",
			PackageName: "@modelcontextprotocol/server-memory",
			AccessScope: "admin_only",
		},
		{
			ID:          "sequential-thinking",
			Icon:        "💡",
			Category:    "공식 MCP",
			Name:        "단계적 심층 사고",
			Description: "복잡한 문제를 단계별로 분해해 추론하고 검증하는 공식 MCP 서버입니다.",
			Transport:   "stdio",
			PackageName: "@modelcontextprotocol/server-sequential-thinking",
			AccessScope: "all_users",
		},
		{
			ID:          "context7",
			Icon:        "📚",
			Category:    "개발 커넥터",
			Name:        "최신 라이브러리 문서 (Context7)",
			Description: "최신 프레임워크·라이브러리 공식 문서를 실시간 조회하는 인기 MCP 커넥터입니다.",
			Transport:   "stdio",
			PackageName: "@upstash/context7-mcp",
			AccessScope: "all_users",
		},
		{
			ID:          "filesystem",
			Icon:        "📁",
			Category:    "로컬 커넥터",
			Name:        "지정 폴더 파일 시스템",
			Description: "허용된 서버 PC 폴더의 파일을 읽고 관리하는 공식 MCP 서버입니다(관리자 전용 권장).",
			Transport:   "stdio",
			PackageName: "@modelcontextprotocol/server-filesystem",
			AccessScope: "admin_only",
			NeedsArg:    "허용할 폴더 절대 경로 (예: D:\\SharedDocs)",
		},
		{
			ID:          "http-remote",
			Icon:        "🌐",
			Category:    "외부 연동",
			Name:        "원격 HTTP 커넥터 (Streamable HTTP)",
			Description: "사내 API, n8n, Zapier, 원격 MCP 서버 등 HTTP JSON-RPC 커넥터를 URL과 인증 헤더로 연결합니다.",
			Transport:   "http",
			URL:         "https://example.com/mcp",
			AccessScope: "admin_only",
		},
	}
}

func validateMCPPackageName(pkg string) error {
	pkg = strings.TrimSpace(pkg)
	if pkg == "" || len(pkg) > 160 || strings.Contains(pkg, "..") || !mcpNpmPkgPattern.MatchString(pkg) {
		return bad("올바른 npm 패키지 이름을 입력하세요 (예: @modelcontextprotocol/server-memory).")
	}
	return nil
}

func stripNpmPackageVersion(pkg string) string {
	pkg = strings.TrimSpace(pkg)
	if strings.HasPrefix(pkg, "@") {
		if slash := strings.IndexByte(pkg, '/'); slash > 0 {
			rest := pkg[slash+1:]
			if at := strings.IndexByte(rest, '@'); at > 0 {
				return pkg[:slash+1+at]
			}
		}
		return pkg
	}
	if at := strings.IndexByte(pkg, '@'); at > 0 {
		return pkg[:at]
	}
	return pkg
}

func validateMCPURL(raw string) error {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u == nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil {
		return bad("HTTP MCP 주소는 http:// 또는 https:// 형식의 올바른 URL이어야 합니다.")
	}
	return nil
}

func validateMCPServerConfig(c *MCPServerConfig) error {
	c.ID = strings.ToLower(strings.TrimSpace(c.ID))
	c.Name = strings.TrimSpace(c.Name)
	c.Description = strings.TrimSpace(c.Description)
	c.Transport = strings.ToLower(strings.TrimSpace(c.Transport))
	c.PackageName = strings.TrimSpace(c.PackageName)
	c.Command = strings.TrimSpace(c.Command)
	c.URL = strings.TrimSpace(c.URL)
	c.AccessScope = strings.ToLower(strings.TrimSpace(c.AccessScope))
	if !mcpIDPattern.MatchString(c.ID) {
		return bad("MCP ID는 영문 소문자·숫자·-_ 2~48자로 입력하세요.")
	}
	if c.Name == "" || len([]rune(c.Name)) > 60 || !validProfileText(c.Name, 60) {
		return bad("MCP 이름은 1~60자로 입력하세요.")
	}
	if len([]rune(c.Description)) > 200 || !validProfileText(c.Description, 200) {
		return bad("MCP 설명은 200자 이하로 입력하세요.")
	}
	if c.AccessScope == "" {
		c.AccessScope = "admin_only"
	}
	if c.AccessScope != "admin_only" && c.AccessScope != "all_users" {
		return bad("접근 권한은 admin_only 또는 all_users만 허용됩니다.")
	}
	if c.TimeoutSeconds == 0 {
		c.TimeoutSeconds = 45
	}
	if c.TimeoutSeconds < 5 || c.TimeoutSeconds > 300 {
		return bad("MCP 타임아웃은 5~300초 범위여야 합니다.")
	}
	switch c.Transport {
	case "stdio":
		if c.PackageName != "" {
			if err := validateMCPPackageName(c.PackageName); err != nil {
				return err
			}
		} else if c.Command == "" {
			return bad("stdio MCP는 실행 명령(command) 또는 설치할 npm 패키지 이름이 필요합니다.")
		}
		if strings.ContainsAny(c.Command, "\r\n\x00") || len(c.Command) > 512 {
			return bad("실행 명령 경로가 올바르지 않습니다.")
		}
		if len(c.Args) > 32 {
			return bad("MCP 실행 인자는 최대 32개까지 지정할 수 있습니다.")
		}
		for _, a := range c.Args {
			if strings.ContainsAny(a, "\r\n\x00") || len(a) > 1024 {
				return bad("MCP 실행 인자에 허용되지 않는 문자가 포함되어 있습니다.")
			}
		}
	case "http":
		if err := validateMCPURL(c.URL); err != nil {
			return err
		}
	default:
		return bad("MCP 연결 방식은 stdio 또는 http만 지원합니다.")
	}
	for k, v := range c.Env {
		if !mcpEnvKeyPattern.MatchString(k) || strings.ContainsAny(v, "\r\n\x00") || len(v) > 4096 {
			return bad("환경변수 이름 또는 값이 올바르지 않습니다: " + k)
		}
	}
	for k, v := range c.Headers {
		if !mcpHdrKeyPattern.MatchString(k) || strings.ContainsAny(v, "\r\n\x00") || len(v) > 4096 {
			return bad("HTTP 헤더 이름 또는 값이 올바르지 않습니다: " + k)
		}
	}
	return nil
}

func resolveMCPExecutable(name string) (string, bool) {
	raw := strings.Trim(strings.TrimSpace(name), "\"")
	if raw == "" {
		return "", false
	}
	if filepath.IsAbs(raw) {
		if regularCLIFile(raw) {
			return raw, true
		}
		return "", false
	}
	if found, err := exec.LookPath(raw); err == nil && regularCLIFile(found) {
		return found, true
	}
	low := strings.ToLower(raw)
	candidates := []string{}
	pf := os.Getenv("ProgramFiles")
	pf86 := os.Getenv("ProgramFiles(x86)")
	local := os.Getenv("LOCALAPPDATA")
	roaming := os.Getenv("APPDATA")
	addIf := func(base string, parts ...string) {
		if strings.TrimSpace(base) == "" {
			return
		}
		all := append([]string{base}, parts...)
		candidates = append(candidates, filepath.Join(all...))
	}
	switch low {
	case "node", "node.exe":
		addIf(pf, "nodejs", "node.exe")
		addIf(pf86, "nodejs", "node.exe")
		addIf(local, "Programs", "nodejs", "node.exe")
	case "npm", "npm.cmd", "npm.exe":
		addIf(pf, "nodejs", "npm.cmd")
		addIf(pf86, "nodejs", "npm.cmd")
		addIf(local, "Programs", "nodejs", "npm.cmd")
		addIf(roaming, "npm", "npm.cmd")
	case "npx", "npx.cmd", "npx.exe":
		addIf(pf, "nodejs", "npx.cmd")
		addIf(pf86, "nodejs", "npx.cmd")
		addIf(local, "Programs", "nodejs", "npx.cmd")
		addIf(roaming, "npm", "npx.cmd")
	case "python", "python.exe", "python3":
		addIf(pf, "Python313", "python.exe")
		addIf(pf, "Python312", "python.exe")
		addIf(pf, "Python311", "python.exe")
		addIf(local, "Programs", "Python", "Python313", "python.exe")
		addIf(local, "Programs", "Python", "Python312", "python.exe")
		addIf(local, "Programs", "Python", "Python311", "python.exe")
	case "uvx", "uvx.exe":
		addIf(local, "Microsoft", "WinGet", "Links", "uvx.exe")
		addIf(os.Getenv("USERPROFILE"), ".local", "bin", "uvx.exe")
		addIf(os.Getenv("USERPROFILE"), ".cargo", "bin", "uvx.exe")
	}
	// Also scan Windows Registry ProfileList user profiles when running as LocalService.
	for _, profile := range windowsProfileDirs() {
		switch low {
		case "node", "node.exe":
			candidates = append(candidates, filepath.Join(profile, "AppData", "Local", "Programs", "nodejs", "node.exe"))
		case "npm", "npm.cmd":
			candidates = append(candidates, filepath.Join(profile, "AppData", "Roaming", "npm", "npm.cmd"))
		case "uvx", "uvx.exe":
			candidates = append(candidates, filepath.Join(profile, ".local", "bin", "uvx.exe"), filepath.Join(profile, ".cargo", "bin", "uvx.exe"))
		}
	}
	for _, c := range candidates {
		if regularCLIFile(c) {
			return c, true
		}
	}
	return "", false
}

func detectMCPRuntimes() map[string]any {
	check := func(cmd string) map[string]any {
		path, ok := resolveMCPExecutable(cmd)
		return map[string]any{"available": ok, "path": path}
	}
	return map[string]any{
		"node":   check("node"),
		"npm":    check("npm"),
		"python": check("python"),
		"uvx":    check("uvx"),
	}
}

func (a *App) mcpPackageDir(serverID string) string {
	return filepath.Join(a.cfg.DataDir, "mcp-packages", serverID)
}

func resolveInstalledNpmBinScript(installDir, packageName string) (string, error) {
	pkgKey := stripNpmPackageVersion(packageName)
	pkgDir := filepath.Join(installDir, "node_modules", filepath.FromSlash(pkgKey))
	raw, err := os.ReadFile(filepath.Join(pkgDir, "package.json"))
	if err != nil {
		return "", fmt.Errorf("설치된 MCP 패키지 정보를 읽지 못했습니다: %w", err)
	}
	var manifest struct {
		Main string          `json:"main"`
		Bin  json.RawMessage `json:"bin"`
	}
	if err := json.Unmarshal(raw, &manifest); err != nil {
		return "", err
	}
	pickRel := ""
	if len(manifest.Bin) > 0 {
		var single string
		if json.Unmarshal(manifest.Bin, &single) == nil && strings.TrimSpace(single) != "" {
			pickRel = strings.TrimSpace(single)
		} else {
			var m map[string]string
			if json.Unmarshal(manifest.Bin, &m) == nil && len(m) > 0 {
				keys := make([]string, 0, len(m))
				for k := range m {
					keys = append(keys, k)
				}
				sort.Strings(keys)
				pickRel = strings.TrimSpace(m[keys[0]])
			}
		}
	}
	if pickRel == "" {
		pickRel = strings.TrimSpace(manifest.Main)
	}
	if pickRel == "" {
		return "", errors.New("설치된 npm 패키지에 실행 진입점(bin/main)이 없습니다")
	}
	full := filepath.Clean(filepath.Join(pkgDir, filepath.FromSlash(pickRel)))
	cleanPkg := filepath.Clean(pkgDir) + string(filepath.Separator)
	if !strings.HasPrefix(strings.ToLower(full), strings.ToLower(cleanPkg)) {
		return "", errors.New("잘못된 MCP 패키지 진입점 경로입니다")
	}
	if !regularCLIFile(full) {
		return "", fmt.Errorf("MCP 진입점 파일을 찾지 못했습니다: %s", filepath.Base(full))
	}
	return full, nil
}

func (a *App) installMCPNpmPackage(ctx context.Context, serverID, packageName string) (installDir, entryScript string, err error) {
	if err := validateMCPPackageName(packageName); err != nil {
		return "", "", err
	}
	npmExe, ok := resolveMCPExecutable("npm")
	if !ok {
		return "", "", apiError{503, "서버 PC에서 npm(Node.js)을 찾지 못했습니다. Node.js를 설치한 뒤 다시 시도하세요."}
	}
	if _, ok := resolveMCPExecutable("node"); !ok {
		return "", "", apiError{503, "서버 PC에서 node.exe를 찾지 못했습니다. Node.js를 설치한 뒤 다시 시도하세요."}
	}
	installDir = a.mcpPackageDir(serverID)
	if err := os.MkdirAll(installDir, 0700); err != nil {
		return "", "", err
	}
	installCtx, cancel := context.WithTimeout(ctx, 180*time.Second)
	defer cancel()

	var cmd *exec.Cmd
	npmArgs := []string{"install", "--no-audit", "--no-fund", "--omit=dev", "--prefix", installDir, packageName}
	if strings.EqualFold(filepath.Ext(npmExe), ".cmd") || strings.EqualFold(filepath.Ext(npmExe), ".bat") {
		comspec := os.Getenv("ComSpec")
		if comspec == "" {
			comspec = `C:\Windows\System32\cmd.exe`
		}
		cmd = exec.CommandContext(installCtx, comspec, append([]string{"/d", "/s", "/c", npmExe}, npmArgs...)...)
	} else {
		cmd = exec.CommandContext(installCtx, npmExe, npmArgs...)
	}
	cmd.Dir = installDir
	configureHiddenCommand(cmd)
	// Ensure node dir is in PATH for npm scripts / lifecycle tools.
	nodeDir := filepath.Dir(npmExe)
	env := append([]string{}, os.Environ()...)
	env = append(env, "PATH="+nodeDir+string(os.PathListSeparator)+os.Getenv("PATH"))
	env = append(env, "npm_config_cache="+filepath.Join(a.cfg.DataDir, "mcp-npm-cache"))
	cmd.Env = env
	var outBuf bytes.Buffer
	cmd.Stdout = &outBuf
	cmd.Stderr = &outBuf
	if runErr := cmd.Run(); runErr != nil {
		msg := compactSnippet(outBuf.String(), 220)
		if msg == "" {
			msg = runErr.Error()
		}
		return "", "", apiError{502, "MCP 패키지 설치 실패: " + msg}
	}
	entryScript, err = resolveInstalledNpmBinScript(installDir, packageName)
	if err != nil {
		return "", "", apiError{502, err.Error()}
	}
	return installDir, entryScript, nil
}

func publicMCPServer(c MCPServerConfig) map[string]any {
	secretEnvKeys := make([]string, 0, len(c.SecretEnvEnc))
	for k := range c.SecretEnvEnc {
		secretEnvKeys = append(secretEnvKeys, k)
	}
	sort.Strings(secretEnvKeys)
	secretHdrKeys := make([]string, 0, len(c.SecretHeaderEnc))
	for k := range c.SecretHeaderEnc {
		secretHdrKeys = append(secretHdrKeys, k)
	}
	sort.Strings(secretHdrKeys)
	tools := c.CachedTools
	if tools == nil {
		tools = []MCPToolInfo{}
	}
	args := c.Args
	if args == nil {
		args = []string{}
	}
	return map[string]any{
		"id":                 c.ID,
		"name":               c.Name,
		"description":        c.Description,
		"enabled":            c.Enabled,
		"transport":          c.Transport,
		"package_name":       c.PackageName,
		"command":            c.Command,
		"args":               args,
		"url":                c.URL,
		"env":                c.Env,
		"secret_env_keys":    secretEnvKeys,
		"headers":            c.Headers,
		"secret_header_keys": secretHdrKeys,
		"oauth_connected":    c.OAuthAccessEnc != "",
		"oauth_has_refresh":  c.OAuthRefreshEnc != "",
		"oauth_expires_at":   c.OAuthExpiresAt,
		"oauth_required":     c.OAuthRequired,
		"oauth_client_id":    c.OAuthClientID,
		"access_scope":       c.AccessScope,
		"timeout_seconds":    c.TimeoutSeconds,
		"installed":          c.InstalledDir != "",
		"installed_at":       c.InstalledAt,
		"last_tested_at":     c.LastTestedAt,
		"last_test_ok":       c.LastTestOK,
		"last_test_message":  c.LastTestMessage,
		"tools":              tools,
		"tool_count":         len(tools),
		"created_at":         c.CreatedAt,
		"updated_at":         c.UpdatedAt,
	}
}

func canUserUseMCPServer(u User, c MCPServerConfig) bool {
	if !c.Enabled || u.Disabled {
		return false
	}
	if c.AccessScope == "all_users" {
		return true
	}
	return u.Role == roleAdmin || u.Role == roleSuperadmin
}
