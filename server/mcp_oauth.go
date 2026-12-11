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
	State         string
	ServerID      string
	UserID        string
	RedirectURI   string
	CodeVerifier  string
	Issuer        string
	AuthEndpoint  string
	TokenEndpoint string
	ClientID      string
	ClientSecret  string
	ResourceURL   string
	Scope         string
	ExpiresAt     time.Time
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

func (a *App) mcpOAuthRedirectURI(r *http.Request) string {
	scheme := "http"
	if a.secureCookie(r) {
		scheme = "https"
	}
	host := strings.TrimSpace(r.Host)
	if host == "" && a.cfg.PublicURL != "" {
		return strings.TrimRight(a.cfg.PublicURL, "/") + "/api/mcp/oauth/callback"
	}
	return scheme + "://" + host + "/api/mcp/oauth/callback"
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

func saveMCPOAuthTokens(store *Store, serverID string, tok mcpTokenResponse, meta *mcpOAuthMetadata, clientID, clientSecret string) (MCPServerConfig, error) {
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
	if _, err := saveMCPOAuthTokens(store, cfg.ID, tok, nil, cfg.OAuthClientID, clientSecret); err != nil {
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

	redirectURI := a.mcpOAuthRedirectURI(r)
	clientID := strings.TrimSpace(in.ClientID)
	clientSecret := strings.TrimSpace(in.ClientSecret)
	if clientID == "" {
		clientID = cfg.OAuthClientID
		if cfg.OAuthClientSecretEnc != "" {
			if sec, e := openSetting(a.store, "mcp-oauth/"+cfg.ID+"/client_secret", cfg.OAuthClientSecretEnc); e == nil {
				clientSecret = string(sec)
			}
		}
	}
	if clientID == "" {
		if meta.RegistrationEndpoint == "" {
			fail(w, bad("이 OAuth 서버는 동적 클라이언트 등록을 지원하지 않습니다. Client ID를 직접 입력해 연결하세요."))
			return
		}
		clientID, clientSecret, err = registerMCPOAuthClient(r.Context(), meta.RegistrationEndpoint, redirectURI)
		if err != nil {
			fail(w, apiError{502, err.Error()})
			return
		}
	}

	verifier, challenge, err := generatePKCEVerifierAndChallenge()
	if err != nil {
		fail(w, err)
		return
	}
	stateTok, err := randomOAuthState()
	if err != nil {
		fail(w, err)
		return
	}

	authURL, err := url.Parse(meta.AuthEndpoint)
	if err != nil {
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
			delete(mcpOAuthPendingMap, k)
		}
	}
	if len(mcpOAuthPendingMap) >= 32 {
		for k := range mcpOAuthPendingMap {
			delete(mcpOAuthPendingMap, k)
			break
		}
	}
	mcpOAuthPendingMap[stateTok] = mcpOAuthPending{
		State:         stateTok,
		ServerID:      cfg.ID,
		UserID:        u.ID,
		RedirectURI:   redirectURI,
		CodeVerifier:  verifier,
		Issuer:        meta.Issuer,
		AuthEndpoint:  meta.AuthEndpoint,
		TokenEndpoint: meta.TokenEndpoint,
		ClientID:      clientID,
		ClientSecret:  clientSecret,
		ResourceURL:   meta.ResourceURL,
		Scope:         meta.Scope,
		ExpiresAt:     nowTime.Add(10 * time.Minute),
	}
	mcpOAuthMu.Unlock()

	respond(w, 200, map[string]any{
		"ok":            true,
		"authorize_url": authURL.String(),
		"redirect_uri":  redirectURI,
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
	mcpOAuthMu.Lock()
	pending, exists := mcpOAuthPendingMap[stateTok]
	if exists {
		delete(mcpOAuthPendingMap, stateTok)
	}
	mcpOAuthMu.Unlock()
	if !exists || time.Now().After(pending.ExpiresAt) {
		renderMCPOAuthResultHTML(w, false, "OAuth 인증 세션이 만료되었습니다", "서버 설정 → 커넥터 · MCP에서 「OAuth 로그인 연결」을 다시 눌러 주세요.")
		return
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
	tok, err := exchangeMCPOAuthToken(r.Context(), pending.TokenEndpoint, form)
	if err != nil {
		renderMCPOAuthResultHTML(w, false, "OAuth 토큰 발급 실패", err.Error())
		return
	}
	meta := &mcpOAuthMetadata{
		Issuer:        pending.Issuer,
		AuthEndpoint:  pending.AuthEndpoint,
		TokenEndpoint: pending.TokenEndpoint,
		Scope:         pending.Scope,
	}
	updated, err := saveMCPOAuthTokens(a.store, pending.ServerID, tok, meta, pending.ClientID, pending.ClientSecret)
	if err != nil {
		renderMCPOAuthResultHTML(w, false, "OAuth 토큰 저장 실패", err.Error())
		return
	}

	// Immediately verify connection & cache tools.
	tools, testErr := mcpListTools(r.Context(), a.store, updated)
	testedAt := now()
	testMsg := ""
	testOK := testErr == nil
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
		appendAudit(st, AuditEvent{
			ActorID: pending.UserID, Action: "mcp.oauth.connect",
			ResourceType: "mcp", ResourceID: pending.ServerID, Result: "allowed",
		})
		return nil
	})
	if !testOK {
		renderMCPOAuthResultHTML(w, true, "OAuth 토큰은 저장되었지만 도구 조회에 실패했습니다", testMsg)
		return
	}
	renderMCPOAuthResultHTML(w, true, updated.Name+" OAuth 연결 완료", testMsg)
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
