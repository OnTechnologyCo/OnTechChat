package server

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"
)

type mcpAuthRequiredError struct {
	detail string
}

func (e mcpAuthRequiredError) Error() string {
	return "OAuth 인증이 필요합니다. 「서버 설정 → 커넥터 · MCP」에서 「OAuth 로그인 연결」 버튼을 눌러 계정을 연동해 주세요."
}

type mcpOAuthMetadata struct {
	Issuer               string
	ResourceURL          string
	AuthEndpoint         string
	TokenEndpoint        string
	RegistrationEndpoint string
	Scope                string
}

type mcpOAuthPending struct {
	State            string
	ServerID         string
	UserID           string
	RedirectURI      string
	CodeVerifier     string
	Issuer           string
	AuthEndpoint     string
	TokenEndpoint    string
	ClientID         string
	ClientSecret     string
	ResourceURL      string
	Scope            string
	LoopbackFallback bool
	Cleanup          func()
	ExpiresAt        time.Time
}

var (
	mcpOAuthMu      sync.Mutex
	mcpOAuthPendingMap = map[string]mcpOAuthPending{}
	wwwAuthParamRe  = regexp.MustCompile(`([a-zA-Z0-9_-]+)="([^"]*)"`)
)

func mcpOAuthHTTPClient(timeout time.Duration) *http.Client {
	return &http.Client{
		Timeout: timeout,
		CheckRedirect: func(_ *http.Request, via []*http.Request) error {
			if len(via) >= 5 {
				return errors.New("too many redirects")
			}
			return nil
		},
	}
}

func parseWWWAuthenticateParams(header string) map[string]string {
	out := map[string]string{}
	for _, m := range wwwAuthParamRe.FindAllStringSubmatch(header, -1) {
		if len(m) == 3 {
			out[strings.ToLower(m[1])] = m[2]
		}
	}
	return out
}

func fetchJSONMap(ctx context.Context, client *http.Client, targetURL string) (map[string]any, error) {
	u, err := url.Parse(strings.TrimSpace(targetURL))
	if err != nil || u == nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nil, errors.New("invalid metadata URL")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 512<<10))
	if err != nil {
		return nil, err
	}
	var out map[string]any
	if err := json.Unmarshal(body, &out); err != nil {
		return nil, err
	}
	return out, nil
}

func stringField(m map[string]any, key string) string {
	v, _ := m[key].(string)
	return strings.TrimSpace(v)
}

func stringSliceField(m map[string]any, key string) []string {
	raw, ok := m[key].([]any)
	if !ok {
		return nil
	}
	out := make([]string, 0, len(raw))
	for _, item := range raw {
		if s, ok := item.(string); ok && strings.TrimSpace(s) != "" {
			out = append(out, strings.TrimSpace(s))
		}
	}
	return out
}

func discoverMCPOAuth(ctx context.Context, mcpURL string) (mcpOAuthMetadata, error) {
	parsed, err := url.Parse(strings.TrimSpace(mcpURL))
	if err != nil || parsed == nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return mcpOAuthMetadata{}, bad("올바른 HTTP MCP 주소를 입력하세요.")
	}
	client := mcpOAuthHTTPClient(15 * time.Second)
	origin := parsed.Scheme + "://" + parsed.Host

	// Step 1: Probe MCP endpoint to extract RFC 9728 resource_metadata / scope from WWW-Authenticate.
	var resourceMetaURLs []string
	var advertisedScope string
	probeBody := []byte(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2024-11-05","capabilities":{},"clientInfo":{"name":"OnTechChat","version":"1.0"}}}`)
	if probeReq, err := http.NewRequestWithContext(ctx, http.MethodPost, mcpURL, bytes.NewReader(probeBody)); err == nil {
		probeReq.Header.Set("Content-Type", "application/json")
		probeReq.Header.Set("Accept", "application/json, text/event-stream")
		if probeResp, pErr := client.Do(probeReq); pErr == nil {
			_, _ = io.Copy(io.Discard, io.LimitReader(probeResp.Body, 8192))
			probeResp.Body.Close()
			if wwwAuth := probeResp.Header.Get("WWW-Authenticate"); wwwAuth != "" {
				params := parseWWWAuthenticateParams(wwwAuth)
				if rm := params["resource_metadata"]; rm != "" {
					resourceMetaURLs = append(resourceMetaURLs, rm)
				}
				if sc := params["scope"]; sc != "" {
					advertisedScope = sc
				}
			}
		}
	}
	// Standard RFC 9728 well-known locations.
	cleanPath := strings.TrimRight(parsed.Path, "/")
	if cleanPath != "" {
		resourceMetaURLs = append(resourceMetaURLs, origin+"/.well-known/oauth-protected-resource"+cleanPath)
	}
	resourceMetaURLs = append(resourceMetaURLs, origin+"/.well-known/oauth-protected-resource")

	var issuer string
	resourceURL := mcpURL
	for _, rmURL := range resourceMetaURLs {
		doc, err := fetchJSONMap(ctx, client, rmURL)
		if err != nil {
			continue
		}
		if r := stringField(doc, "resource"); r != "" {
			resourceURL = r
		}
		if servers := stringSliceField(doc, "authorization_servers"); len(servers) > 0 {
			issuer = servers[0]
		}
		if advertisedScope == "" {
			if scopes := stringSliceField(doc, "scopes_supported"); len(scopes) > 0 {
				advertisedScope = strings.Join(scopes, " ")
			}
		}
		if issuer != "" {
			break
		}
	}

	// Step 2: Fetch Authorization Server Metadata (RFC 8414 / OIDC Discovery).
	authMetaURLs := []string{}
	addIssuerCandidates := func(iss string) {
		u, e := url.Parse(strings.TrimRight(strings.TrimSpace(iss), "/"))
		if e != nil || u == nil || u.Host == "" {
			return
		}
		issOrigin := u.Scheme + "://" + u.Host
		issPath := strings.TrimRight(u.Path, "/")
		if issPath != "" {
			authMetaURLs = append(authMetaURLs,
				issOrigin+"/.well-known/oauth-authorization-server"+issPath,
				issOrigin+"/.well-known/openid-configuration"+issPath,
				u.String()+"/.well-known/openid-configuration",
				u.String()+"/.well-known/oauth-authorization-server",
			)
		} else {
			authMetaURLs = append(authMetaURLs,
				issOrigin+"/.well-known/oauth-authorization-server",
				issOrigin+"/.well-known/openid-configuration",
			)
		}
	}
	if issuer != "" {
		addIssuerCandidates(issuer)
	}
	addIssuerCandidates(origin)

	for _, metaURL := range authMetaURLs {
		doc, err := fetchJSONMap(ctx, client, metaURL)
		if err != nil {
			continue
		}
		authEP := stringField(doc, "authorization_endpoint")
		tokenEP := stringField(doc, "token_endpoint")
		if authEP == "" || tokenEP == "" {
			continue
		}
		meta := mcpOAuthMetadata{
			Issuer:               stringField(doc, "issuer"),
			ResourceURL:          resourceURL,
			AuthEndpoint:         authEP,
			TokenEndpoint:        tokenEP,
			RegistrationEndpoint: stringField(doc, "registration_endpoint"),
			Scope:                advertisedScope,
		}
		if meta.Issuer == "" {
			meta.Issuer = issuer
		}
		return meta, nil
	}
	return mcpOAuthMetadata{}, apiError{502, "이 HTTP MCP 서버에서 OAuth 인증 메타데이터(.well-known/oauth-protected-resource 또는 oauth-authorization-server)를 찾지 못했습니다. Bearer 토큰 방식이라면 「비밀 키 설정」에서 Authorization 헤더를 입력하세요."}
}

func registerMCPOAuthClient(ctx context.Context, regEndpoint, redirectURI string) (clientID, clientSecret string, err error) {
	body, err := json.Marshal(map[string]any{
		"client_name":                "OnTechChat MCP Connector",
		"redirect_uris":              []string{redirectURI},
		"grant_types":                []string{"authorization_code", "refresh_token"},
		"response_types":             []string{"code"},
		"token_endpoint_auth_method": "none",
	})
	if err != nil {
		return "", "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, regEndpoint, bytes.NewReader(body))
	if err != nil {
		return "", "", err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	resp, err := mcpOAuthHTTPClient(15 * time.Second).Do(req)
	if err != nil {
		return "", "", fmt.Errorf("OAuth 동적 클라이언트 등록 실패: %w", err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 256<<10))
	if err != nil {
		return "", "", err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", "", fmt.Errorf("OAuth 클라이언트 등록 HTTP %d: %s", resp.StatusCode, compactSnippet(string(raw), 180))
	}
	var out struct {
		ClientID     string `json:"client_id"`
		ClientSecret string `json:"client_secret"`
	}
	if err := json.Unmarshal(raw, &out); err != nil || strings.TrimSpace(out.ClientID) == "" {
		return "", "", errors.New("OAuth 서버가 유효한 client_id를 반환하지 않았습니다")
	}
	return strings.TrimSpace(out.ClientID), strings.TrimSpace(out.ClientSecret), nil
}

func generatePKCEVerifierAndChallenge() (verifier, challenge string, err error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", "", err
	}
	verifier = base64.RawURLEncoding.EncodeToString(buf)
	sum := sha256.Sum256([]byte(verifier))
	challenge = base64.RawURLEncoding.EncodeToString(sum[:])
	return verifier, challenge, nil
}

func randomOAuthState() (string, error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf), nil
}

func isLoopbackHost(hostport string) bool {
	h := strings.TrimSpace(hostport)
	if h == "" {
		return false
	}
	if parsedHost, _, err := net.SplitHostPort(h); err == nil {
		h = parsedHost
	}
	h = strings.Trim(h, "[]")
	if strings.EqualFold(h, "localhost") {
		return true
	}
	ip := net.ParseIP(h)
	return ip != nil && ip.IsLoopback()
}

func isIPHost(hostport string) bool {
	h := strings.TrimSpace(hostport)
	if h == "" {
		return false
	}
	if parsedHost, _, err := net.SplitHostPort(h); err == nil {
		h = parsedHost
	}
	h = strings.Trim(h, "[]")
	return net.ParseIP(h) != nil
}

func isLoopbackURL(raw string) bool {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u == nil {
		return false
	}
	return isLoopbackHost(u.Host)
}

func (a *App) mcpOAuthRedirectURI(r *http.Request) (uri string, isLoopback bool, isHTTPS bool) {
	reqHTTPS := r.TLS != nil || a.secureCookie(r) || strings.EqualFold(strings.TrimSpace(r.Header.Get("X-Forwarded-Proto")), "https")
	reqHost := strings.TrimSpace(r.Host)

	// 1. Prefer request HTTPS with a proper domain name (not raw IP).
	if reqHTTPS && reqHost != "" && !isIPHost(reqHost) {
		return "https://" + reqHost + "/api/mcp/oauth/callback", false, true
	}
	// 2. Prefer configured AutoHTTPS domain if enabled.
	if a.cfg.AutoHTTPS.Enabled && strings.TrimSpace(a.cfg.AutoHTTPS.Domain) != "" {
		dom := strings.TrimSpace(a.cfg.AutoHTTPS.Domain)
		return "https://" + dom + "/api/mcp/oauth/callback", false, true
	}
	// 3. Prefer configured PublicURL when it is HTTPS with a domain name.
	if pub := strings.TrimRight(strings.TrimSpace(a.cfg.PublicURL), "/"); pub != "" {
		if u, err := url.Parse(pub); err == nil && strings.EqualFold(u.Scheme, "https") && u.Host != "" && !isIPHost(u.Host) {
			return pub + "/api/mcp/oauth/callback", false, true
		}
	}
	// 4. Request HTTPS even on IP address.
	if reqHTTPS && reqHost != "" {
		return "https://" + reqHost + "/api/mcp/oauth/callback", false, true
	}
	// 5. Request over loopback HTTP (e.g. local PC browser or unit tests).
	if reqHost != "" && isLoopbackHost(reqHost) {
		return "http://" + reqHost + "/api/mcp/oauth/callback", true, false
	}
	// 6. Configured PublicURL even if IP-based HTTPS.
	if pub := strings.TrimRight(strings.TrimSpace(a.cfg.PublicURL), "/"); pub != "" {
		if u, err := url.Parse(pub); err == nil && strings.EqualFold(u.Scheme, "https") && u.Host != "" {
			return pub + "/api/mcp/oauth/callback", false, true
		}
	}
	// 7. Plain HTTP on non-loopback (will trigger loopback fallback during DCR).
	return "http://" + reqHost + "/api/mcp/oauth/callback", false, false
}

func isOAuthCallbackRejectedErr(err error) bool {
	if err == nil {
		return false
	}
	low := strings.ToLower(err.Error())
	return strings.Contains(low, "http 400") ||
		strings.Contains(low, "invalid_client_metadata") ||
		strings.Contains(low, "invalid_redirect_uri") ||
		strings.Contains(low, "callback") ||
		strings.Contains(low, "redirect_uri")
}

func (a *App) startMCPOAuthLoopbackListener() (int, func(), error) {
	ln4, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return 0, nil, err
	}
	port := ln4.Addr().(*net.TCPAddr).Port
	ln6, _ := net.Listen("tcp6", fmt.Sprintf("[::1]:%d", port))

	mux := http.NewServeMux()
	mux.HandleFunc("/callback", a.callbackMCPOAuth)
	mux.HandleFunc("/oauth/callback", a.callbackMCPOAuth)
	mux.HandleFunc("/api/mcp/oauth/callback", a.callbackMCPOAuth)
	srv := &http.Server{
		Handler:           mux,
		ReadHeaderTimeout: 10 * time.Second,
	}
	go func() { _ = srv.Serve(ln4) }()
	if ln6 != nil {
		go func() { _ = srv.Serve(ln6) }()
	}
	var once sync.Once
	cleanup := func() {
		once.Do(func() {
			_ = srv.Close()
			_ = ln4.Close()
			if ln6 != nil {
				_ = ln6.Close()
			}
		})
	}
	time.AfterFunc(11*time.Minute, cleanup)
	return port, cleanup, nil
}

type mcpTokenResponse struct {
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
	TokenType    string `json:"token_type"`
	ExpiresIn    int64  `json:"expires_in"`
	Scope        string `json:"scope"`
	Error        string `json:"error"`
	ErrorDesc    string `json:"error_description"`
}

func exchangeMCPOAuthToken(ctx context.Context, tokenEndpoint string, form url.Values) (mcpTokenResponse, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, tokenEndpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return mcpTokenResponse{}, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	resp, err := mcpOAuthHTTPClient(20 * time.Second).Do(req)
	if err != nil {
		return mcpTokenResponse{}, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 256<<10))
	if err != nil {
		return mcpTokenResponse{}, err
	}
	var out mcpTokenResponse
	_ = json.Unmarshal(raw, &out)
	if resp.StatusCode < 200 || resp.StatusCode >= 300 || strings.TrimSpace(out.AccessToken) == "" {
		msg := out.ErrorDesc
		if msg == "" {
			msg = out.Error
		}
		if msg == "" {
			msg = compactSnippet(string(raw), 180)
		}
		return out, fmt.Errorf("OAuth 토큰 교환 실패(HTTP %d): %s", resp.StatusCode, msg)
	}
	return out, nil
}

func saveMCPOAuthTokens(store *Store, serverID string, tok mcpTokenResponse, meta *mcpOAuthMetadata, clientID, clientSecret, redirectURI string) (MCPServerConfig, error) {
	accessEnc, err := sealSetting(store, "mcp-oauth/"+serverID+"/access", []byte(tok.AccessToken))
	if err != nil {
		return MCPServerConfig{}, err
	}
	refreshEnc := ""
	if strings.TrimSpace(tok.RefreshToken) != "" {
		refreshEnc, err = sealSetting(store, "mcp-oauth/"+serverID+"/refresh", []byte(tok.RefreshToken))
		if err != nil {
			return MCPServerConfig{}, err
		}
	}
	secretEnc := ""
	if strings.TrimSpace(clientSecret) != "" {
		secretEnc, err = sealSetting(store, "mcp-oauth/"+serverID+"/client_secret", []byte(clientSecret))
		if err != nil {
			return MCPServerConfig{}, err
		}
	}
	var expAt int64
	if tok.ExpiresIn > 0 {
		expAt = now() + tok.ExpiresIn
	}
	var updated MCPServerConfig
	err = store.update(func(st *State) error {
		cur, ok := st.MCPServers[serverID]
		if !ok {
			return notfound()
		}
		if meta != nil {
			if meta.Issuer != "" {
				cur.OAuthIssuer = meta.Issuer
			}
			if meta.AuthEndpoint != "" {
				cur.OAuthAuthEndpoint = meta.AuthEndpoint
			}
			if meta.TokenEndpoint != "" {
				cur.OAuthTokenEndpoint = meta.TokenEndpoint
			}
			if meta.Scope != "" {
				cur.OAuthScope = meta.Scope
			}
		}
		if clientID != "" {
			cur.OAuthClientID = clientID
		}
		if secretEnc != "" {
			cur.OAuthClientSecretEnc = secretEnc
		}
		if redirectURI != "" {
			cur.OAuthRedirectURI = redirectURI
		}
		cur.OAuthAccessEnc = accessEnc
		if refreshEnc != "" {
			cur.OAuthRefreshEnc = refreshEnc
		}
		cur.OAuthExpiresAt = expAt
		cur.OAuthRequired = false
		cur.UpdatedAt = now()
		st.MCPServers[serverID] = cur
		updated = cur
		return nil
	})
	return updated, err
}

func refreshMCPOAuthToken(ctx context.Context, store *Store, cfg MCPServerConfig) (string, error) {
	if store == nil || cfg.OAuthRefreshEnc == "" || cfg.OAuthTokenEndpoint == "" {
		return "", mcpAuthRequiredError{detail: "no refresh token"}
	}
	refreshBytes, err := openSetting(store, "mcp-oauth/"+cfg.ID+"/refresh", cfg.OAuthRefreshEnc)
	if err != nil {
		return "", mcpAuthRequiredError{detail: err.Error()}
	}
	form := url.Values{
		"grant_type":    {"refresh_token"},
		"refresh_token": {string(refreshBytes)},
	}
	if cfg.OAuthClientID != "" {
		form.Set("client_id", cfg.OAuthClientID)
	}
	var clientSecret string
	if cfg.OAuthClientSecretEnc != "" {
		if sec, e := openSetting(store, "mcp-oauth/"+cfg.ID+"/client_secret", cfg.OAuthClientSecretEnc); e == nil {
			clientSecret = string(sec)
			form.Set("client_secret", clientSecret)
		}
	}
	if cfg.URL != "" {
		form.Set("resource", cfg.URL)
	}
	tok, err := exchangeMCPOAuthToken(ctx, cfg.OAuthTokenEndpoint, form)
	if err != nil {
		return "", mcpAuthRequiredError{detail: err.Error()}
	}
	if _, err := saveMCPOAuthTokens(store, cfg.ID, tok, nil, cfg.OAuthClientID, clientSecret, cfg.OAuthRedirectURI); err != nil {
		return "", err
	}
	return tok.AccessToken, nil
}

func resolveMCPOAuthBearer(ctx context.Context, store *Store, cfg MCPServerConfig) (string, error) {
	if store == nil || (cfg.OAuthAccessEnc == "" && cfg.OAuthRefreshEnc == "") {
		return "", nil
	}
	needsRefresh := cfg.OAuthAccessEnc == "" || (cfg.OAuthExpiresAt > 0 && now() >= cfg.OAuthExpiresAt-60)
	if needsRefresh && cfg.OAuthRefreshEnc != "" {
		if refreshed, err := refreshMCPOAuthToken(ctx, store, cfg); err == nil && refreshed != "" {
			return refreshed, nil
		}
	}
	if cfg.OAuthAccessEnc != "" {
		plain, err := openSetting(store, "mcp-oauth/"+cfg.ID+"/access", cfg.OAuthAccessEnc)
		if err != nil {
			return "", err
		}
		return string(plain), nil
	}
	return "", nil
}

func (a *App) startMCPOAuth(w http.ResponseWriter, r *http.Request, u User) {
	if !isSuperadmin(u) {
		fail(w, forbidden())
		return
	}
	id := strings.TrimSpace(r.PathValue("id"))
	var in struct {
		ClientID     string `json:"client_id"`
		ClientSecret string `json:"client_secret"`
		Scope        string `json:"scope"`
		RedirectURI  string `json:"redirect_uri"`
	}
	_ = decode(w, r, &in)

	var cfg MCPServerConfig
	var found bool
	_ = a.store.view(func(st *State) error {
		cfg, found = st.MCPServers[id]
		return nil
	})
	if !found {
		fail(w, notfound())
		return
	}
	if cfg.Transport != "http" || cfg.URL == "" {
		fail(w, bad("OAuth 로그인은 HTTP MCP 커넥터에서만 사용할 수 있습니다."))
		return
	}
	meta, err := discoverMCPOAuth(r.Context(), cfg.URL)
	if err != nil {
		fail(w, err)
		return
	}
	if strings.TrimSpace(in.Scope) != "" {
		meta.Scope = strings.TrimSpace(in.Scope)
	} else if meta.Scope == "" && cfg.OAuthScope != "" {
		meta.Scope = cfg.OAuthScope
	}

	primaryURI, primaryIsLoopback, primaryIsHTTPS := a.mcpOAuthRedirectURI(r)
	redirectURI := primaryURI
	customRedirect := strings.TrimSpace(in.RedirectURI)
	if customRedirect != "" {
		if u, uErr := url.Parse(customRedirect); uErr != nil || u == nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			fail(w, bad("올바른 Redirect URI 형식이 아닙니다."))
			return
		}
		redirectURI = customRedirect
	}

	clientID := strings.TrimSpace(in.ClientID)
	clientSecret := strings.TrimSpace(in.ClientSecret)
	if clientID == "" && cfg.OAuthClientID != "" {
		// Reuse saved client_id only if it is compatible with the current callback URI
		// (never reuse a dynamically registered ephemeral loopback client_id on a different port).
		savedIsLoopback := isLoopbackURL(cfg.OAuthRedirectURI)
		canReuse := meta.RegistrationEndpoint == "" || (!savedIsLoopback && (cfg.OAuthRedirectURI == "" || cfg.OAuthRedirectURI == redirectURI))
		if canReuse {
			clientID = cfg.OAuthClientID
			if cfg.OAuthClientSecretEnc != "" {
				if sec, e := openSetting(a.store, "mcp-oauth/"+cfg.ID+"/client_secret", cfg.OAuthClientSecretEnc); e == nil {
					clientSecret = string(sec)
				}
			}
		}
	}

	var loopbackCleanup func()
	loopbackFallback := false

	if clientID == "" {
		if meta.RegistrationEndpoint == "" {
			fail(w, bad("이 OAuth 서버는 동적 클라이언트 등록을 지원하지 않습니다. Client ID를 직접 입력해 연결하세요."))
			return
		}
		var lastRegErr error
		var triedURIs []string

		if customRedirect != "" {
			triedURIs = append(triedURIs, customRedirect)
			clientID, clientSecret, lastRegErr = registerMCPOAuthClient(r.Context(), meta.RegistrationEndpoint, customRedirect)
			redirectURI = customRedirect
		} else {
			// Step A: Try primary server callback when it is HTTPS or already loopback.
			if primaryIsHTTPS || primaryIsLoopback {
				triedURIs = append(triedURIs, primaryURI)
				clientID, clientSecret, lastRegErr = registerMCPOAuthClient(r.Context(), meta.RegistrationEndpoint, primaryURI)
				if lastRegErr == nil {
					redirectURI = primaryURI
				}
			}
			// Step B: If primary was plain non-loopback HTTP OR rejected as an unsupported callback,
			// fall back automatically to an RFC 8252 ephemeral loopback callback listener.
			if clientID == "" && (!primaryIsHTTPS && !primaryIsLoopback || isOAuthCallbackRejectedErr(lastRegErr)) {
				port, cleanup, lErr := a.startMCPOAuthLoopbackListener()
				if lErr == nil {
					candidates := []string{
						fmt.Sprintf("http://127.0.0.1:%d/callback", port),
						fmt.Sprintf("http://localhost:%d/callback", port),
						fmt.Sprintf("http://localhost:%d/oauth/callback", port),
						fmt.Sprintf("http://127.0.0.1:%d/oauth/callback", port),
					}
					for _, cand := range candidates {
						triedURIs = append(triedURIs, cand)
						cid, csec, rErr := registerMCPOAuthClient(r.Context(), meta.RegistrationEndpoint, cand)
						if rErr == nil {
							clientID = cid
							clientSecret = csec
							redirectURI = cand
							loopbackFallback = true
							loopbackCleanup = cleanup
							lastRegErr = nil
							break
						}
						lastRegErr = rErr
						if !isOAuthCallbackRejectedErr(rErr) {
							break
						}
					}
					if clientID == "" {
						cleanup()
					}
				}
			}
		}

		if clientID == "" {
			msg := "OAuth 클라이언트 등록에 실패했습니다."
			if lastRegErr != nil {
				msg = lastRegErr.Error()
			}
			if len(triedURIs) > 0 {
				msg += " (시도한 콜백: " + strings.Join(triedURIs, ", ") + " — 이 MCP 서비스가 허용된 특정 앱/콜백만 지원한다면 Client ID를 직접 입력하거나 「비밀 키 설정」에서 Bearer 토큰을 사용해 주세요.)"
			}
			fail(w, apiError{502, msg})
			return
		}
	}

	verifier, challenge, err := generatePKCEVerifierAndChallenge()
	if err != nil {
		if loopbackCleanup != nil {
			loopbackCleanup()
		}
		fail(w, err)
		return
	}
	stateTok, err := randomOAuthState()
	if err != nil {
		if loopbackCleanup != nil {
			loopbackCleanup()
		}
		fail(w, err)
		return
	}

	authURL, err := url.Parse(meta.AuthEndpoint)
	if err != nil {
		if loopbackCleanup != nil {
			loopbackCleanup()
		}
		fail(w, apiError{502, "OAuth 인증 URL 형식이 올바르지 않습니다."})
		return
	}
	q := authURL.Query()
	q.Set("response_type", "code")
	q.Set("client_id", clientID)
	q.Set("redirect_uri", redirectURI)
	q.Set("state", stateTok)
	q.Set("code_challenge", challenge)
	q.Set("code_challenge_method", "S256")
	if meta.ResourceURL != "" {
		q.Set("resource", meta.ResourceURL)
	}
	if meta.Scope != "" {
		q.Set("scope", meta.Scope)
	}
	authURL.RawQuery = q.Encode()

	mcpOAuthMu.Lock()
	nowTime := time.Now()
	for k, v := range mcpOAuthPendingMap {
		if nowTime.After(v.ExpiresAt) {
			if v.Cleanup != nil {
				v.Cleanup()
			}
			delete(mcpOAuthPendingMap, k)
		}
	}
	if len(mcpOAuthPendingMap) >= 32 {
		for k, v := range mcpOAuthPendingMap {
			if v.Cleanup != nil {
				v.Cleanup()
			}
			delete(mcpOAuthPendingMap, k)
			break
		}
	}
	mcpOAuthPendingMap[stateTok] = mcpOAuthPending{
		State:            stateTok,
		ServerID:         cfg.ID,
		UserID:           u.ID,
		RedirectURI:      redirectURI,
		CodeVerifier:     verifier,
		Issuer:           meta.Issuer,
		AuthEndpoint:     meta.AuthEndpoint,
		TokenEndpoint:    meta.TokenEndpoint,
		ClientID:         clientID,
		ClientSecret:     clientSecret,
		ResourceURL:      meta.ResourceURL,
		Scope:            meta.Scope,
		LoopbackFallback: loopbackFallback,
		Cleanup:          loopbackCleanup,
		ExpiresAt:        nowTime.Add(10 * time.Minute),
	}
	mcpOAuthMu.Unlock()

	respond(w, 200, map[string]any{
		"ok":                true,
		"authorize_url":     authURL.String(),
		"redirect_uri":      redirectURI,
		"loopback_fallback": loopbackFallback,
	})
}

func renderMCPOAuthResultHTML(w http.ResponseWriter, ok bool, title, detail string) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	status := 200
	color := "#047857"
	bg := "#ecfdf5"
	badge := "연결 완료"
	if !ok {
		status = 400
		color = "#b91c1c"
		bg = "#fef2f2"
		badge = "연결 실패"
	}
	w.WriteHeader(status)
	_, _ = fmt.Fprintf(w, `<!doctype html><html lang="ko"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><title>%s</title></head><body style="font-family:-apple-system,BlinkMacSystemFont,'Segoe UI',sans-serif;background:#f8fafc;color:#0f172a;display:flex;align-items:center;justify-content:center;min-height:100vh;margin:0;padding:20px;box-sizing:border-box"><div style="max-width:440px;width:100%%;background:#fff;border:1px solid #e2e8f0;border-radius:18px;padding:28px;box-shadow:0 10px 30px rgba(15,23,42,.08);text-align:center"><span style="display:inline-block;padding:4px 12px;border-radius:999px;background:%s;color:%s;font-size:12px;font-weight:700">%s</span><h1 style="font-size:20px;margin:14px 0 8px">%s</h1><p style="font-size:13.5px;line-height:1.65;color:#475569;margin:0 0 18px;word-break:break-word">%s</p><p style="font-size:12px;color:#64748b;margin:0">이 창을 닫고 온테크 채팅 서버 설정 화면으로 돌아가세요.</p></div></body></html>`,
		html.EscapeString(title), bg, color, badge, html.EscapeString(title), html.EscapeString(detail))
}

func (a *App) completeMCPOAuthState(ctx context.Context, stateTok, code, expectedServerID string) (updated MCPServerConfig, testOK bool, testMsg, errTitle string, err error) {
	mcpOAuthMu.Lock()
	pending, exists := mcpOAuthPendingMap[stateTok]
	if exists {
		if expectedServerID != "" && pending.ServerID != expectedServerID {
			mcpOAuthMu.Unlock()
			return MCPServerConfig{}, false, "", "OAuth 상태 불일치", bad("현재 커넥터의 OAuth 인증 세션과 일치하지 않습니다.")
		}
		delete(mcpOAuthPendingMap, stateTok)
	}
	mcpOAuthMu.Unlock()
	if !exists || time.Now().After(pending.ExpiresAt) {
		if pending.Cleanup != nil {
			pending.Cleanup()
		}
		return MCPServerConfig{}, false, "", "OAuth 인증 세션이 만료되었습니다", bad("OAuth 인증 세션이 만료되었습니다. 서버 설정 → 커넥터 · MCP에서 「OAuth 로그인 연결」을 다시 눌러 주세요.")
	}
	if pending.Cleanup != nil {
		// Allow any in-flight HTTP response on the ephemeral loopback server to finish cleanly before closing.
		time.AfterFunc(2*time.Second, pending.Cleanup)
	}

	form := url.Values{
		"grant_type":    {"authorization_code"},
		"code":          {code},
		"redirect_uri":  {pending.RedirectURI},
		"client_id":     {pending.ClientID},
		"code_verifier": {pending.CodeVerifier},
	}
	if pending.ClientSecret != "" {
		form.Set("client_secret", pending.ClientSecret)
	}
	if pending.ResourceURL != "" {
		form.Set("resource", pending.ResourceURL)
	}
	tok, err := exchangeMCPOAuthToken(ctx, pending.TokenEndpoint, form)
	if err != nil {
		return MCPServerConfig{}, false, "", "OAuth 토큰 발급 실패", apiError{502, err.Error()}
	}
	meta := &mcpOAuthMetadata{
		Issuer:        pending.Issuer,
		AuthEndpoint:  pending.AuthEndpoint,
		TokenEndpoint: pending.TokenEndpoint,
		Scope:         pending.Scope,
	}
	updated, err = saveMCPOAuthTokens(a.store, pending.ServerID, tok, meta, pending.ClientID, pending.ClientSecret, pending.RedirectURI)
	if err != nil {
		return MCPServerConfig{}, false, "", "OAuth 토큰 저장 실패", err
	}

	// Immediately verify connection & cache tools.
	tools, testErr := mcpListTools(ctx, a.store, updated)
	testedAt := now()
	testOK = testErr == nil
	if testErr != nil {
		testMsg = compactSnippet(testErr.Error(), 240)
	} else {
		testMsg = fmt.Sprintf("OAuth 연결 성공 · 도구 %d개 확인", len(tools))
	}
	_ = a.store.update(func(st *State) error {
		srv, ok := st.MCPServers[pending.ServerID]
		if !ok {
			return errUnchanged
		}
		srv.LastTestedAt = testedAt
		srv.LastTestOK = testOK
		srv.LastTestMessage = testMsg
		if testOK {
			srv.CachedTools = tools
		}
		srv.UpdatedAt = testedAt
		st.MCPServers[pending.ServerID] = srv
		updated = srv
		appendAudit(st, AuditEvent{
			ActorID: pending.UserID, Action: "mcp.oauth.connect",
			ResourceType: "mcp", ResourceID: pending.ServerID, Result: "allowed",
		})
		return nil
	})
	return updated, testOK, testMsg, "", nil
}

func (a *App) callbackMCPOAuth(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	stateTok := strings.TrimSpace(q.Get("state"))
	if errCode := strings.TrimSpace(q.Get("error")); errCode != "" {
		desc := strings.TrimSpace(q.Get("error_description"))
		if desc == "" {
			desc = errCode
		}
		renderMCPOAuthResultHTML(w, false, "MCP OAuth 인증 취소 또는 실패", desc)
		return
	}
	code := strings.TrimSpace(q.Get("code"))
	if stateTok == "" || code == "" {
		renderMCPOAuthResultHTML(w, false, "잘못된 OAuth 콜백 요청", "인증 코드 또는 상태 값이 누락되었습니다.")
		return
	}
	updated, testOK, testMsg, errTitle, err := a.completeMCPOAuthState(r.Context(), stateTok, code, "")
	if err != nil {
		if errTitle == "" {
			errTitle = "OAuth 연결 실패"
		}
		renderMCPOAuthResultHTML(w, false, errTitle, err.Error())
		return
	}
	if !testOK {
		renderMCPOAuthResultHTML(w, true, "OAuth 토큰은 저장되었지만 도구 조회에 실패했습니다", testMsg)
		return
	}
	renderMCPOAuthResultHTML(w, true, updated.Name+" OAuth 연결 완료", testMsg)
}

func (a *App) completeMCPOAuthManual(w http.ResponseWriter, r *http.Request, u User) {
	if !isSuperadmin(u) {
		fail(w, forbidden())
		return
	}
	id := strings.TrimSpace(r.PathValue("id"))
	var in struct {
		CallbackURL string `json:"callback_url"`
		Code        string `json:"code"`
		State       string `json:"state"`
	}
	if err := decode(w, r, &in); err != nil {
		fail(w, err)
		return
	}
	code := strings.TrimSpace(in.Code)
	stateTok := strings.TrimSpace(in.State)
	if raw := strings.TrimSpace(in.CallbackURL); raw != "" {
		var q url.Values
		if parsed, err := url.Parse(raw); err == nil && parsed != nil && parsed.RawQuery != "" {
			q = parsed.Query()
		} else if vals, err := url.ParseQuery(strings.TrimPrefix(raw, "?")); err == nil {
			q = vals
		}
		if q != nil {
			if errCode := strings.TrimSpace(q.Get("error")); errCode != "" {
				desc := strings.TrimSpace(q.Get("error_description"))
				if desc == "" {
					desc = errCode
				}
				fail(w, bad("OAuth 인증 오류: "+desc))
				return
			}
			if code == "" {
				code = strings.TrimSpace(q.Get("code"))
			}
			if stateTok == "" {
				stateTok = strings.TrimSpace(q.Get("state"))
			}
		}
	}
	if stateTok == "" || code == "" {
		fail(w, bad("리다이렉트된 콜백 URL에서 code와 state를 찾지 못했습니다. 브라우저 주소창의 전체 URL을 그대로 복사해 붙여넣어 주세요."))
		return
	}
	updated, testOK, testMsg, _, err := a.completeMCPOAuthState(r.Context(), stateTok, code, id)
	if err != nil {
		fail(w, err)
		return
	}
	respond(w, 200, map[string]any{
		"ok":      true,
		"test_ok": testOK,
		"message": testMsg,
		"server":  publicMCPServer(updated),
	})
}

func (a *App) disconnectMCPOAuth(w http.ResponseWriter, r *http.Request, u User) {
	if !isSuperadmin(u) {
		fail(w, forbidden())
		return
	}
	id := strings.TrimSpace(r.PathValue("id"))
	var updated MCPServerConfig
	err := a.store.update(func(st *State) error {
		cur, ok := st.MCPServers[id]
		if !ok {
			return notfound()
		}
		cur.OAuthAccessEnc = ""
		cur.OAuthRefreshEnc = ""
		cur.OAuthExpiresAt = 0
		if isLoopbackURL(cur.OAuthRedirectURI) {
			cur.OAuthClientID = ""
			cur.OAuthClientSecretEnc = ""
		}
		cur.OAuthRedirectURI = ""
		cur.OAuthRequired = true
		cur.LastTestOK = false
		cur.LastTestMessage = "OAuth 연결을 해제했습니다."
		cur.UpdatedAt = now()
		st.MCPServers[id] = cur
		updated = cur
		appendAudit(st, AuditEvent{
			ActorID: u.ID, Action: "mcp.oauth.disconnect",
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
