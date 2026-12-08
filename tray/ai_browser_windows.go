//go:build windows

package tray

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha1"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const (
	aiBrowserDebugPort = 19222
	aiBrowserDebugAddr = "127.0.0.1:19222"
)

var aiBrowserLaunchMu sync.Mutex

type aiBrowserRequest struct {
	Action  string `json:"action"` // status, open, read, click, type, scroll, screenshot, close_tab
	URL     string `json:"url,omitempty"`
	TabID   string `json:"tab_id,omitempty"`
	Target  string `json:"target,omitempty"`  // @index, CSS selector, visible text, or scroll direction
	Content string `json:"content,omitempty"` // text to type
	Submit  bool   `json:"submit,omitempty"`  // press Enter after typing
}

type aiBrowserTab struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	URL   string `json:"url"`
}

type aiBrowserResponse struct {
	OK            bool           `json:"ok"`
	Running       bool           `json:"running"`
	BrowserName   string         `json:"browser_name,omitempty"`
	ProfileDir    string         `json:"profile_dir,omitempty"`
	Tabs          []aiBrowserTab `json:"tabs,omitempty"`
	TabID         string         `json:"tab_id,omitempty"`
	URL           string         `json:"url,omitempty"`
	Title         string         `json:"title,omitempty"`
	Text          string         `json:"text,omitempty"`
	Elements      []string       `json:"elements,omitempty"`
	ScreenshotB64 string         `json:"screenshot_b64,omitempty"`
	Message       string         `json:"message,omitempty"`
	Error         string         `json:"error,omitempty"`
}

func aiBrowserProfileDir() (string, error) {
	base := strings.TrimSpace(os.Getenv("LOCALAPPDATA"))
	if base == "" {
		home, err := os.UserHomeDir()
		if err != nil || strings.TrimSpace(home) == "" {
			return "", errors.New("로컬 사용자 폴더를 확인할 수 없습니다.")
		}
		base = filepath.Join(home, "AppData", "Local")
	}
	dir := filepath.Join(base, "OnTechChat", "ai-browser-profile")
	if err := os.MkdirAll(dir, 0700); err != nil {
		return "", err
	}
	return dir, nil
}

func findAIBrowserExecutable() (path string, name string) {
	pf := strings.TrimSpace(os.Getenv("ProgramFiles"))
	pf86 := strings.TrimSpace(os.Getenv("ProgramFiles(x86)"))
	local := strings.TrimSpace(os.Getenv("LOCALAPPDATA"))
	type cand struct {
		path string
		name string
	}
	var list []cand
	add := func(base, rel, label string) {
		if base != "" {
			list = append(list, cand{filepath.Join(base, rel), label})
		}
	}
	// Prefer Chrome, fall back to built-in Edge (present on all Windows 10/11 PCs).
	add(pf, `Google\Chrome\Application\chrome.exe`, "Google Chrome")
	add(pf86, `Google\Chrome\Application\chrome.exe`, "Google Chrome")
	add(local, `Google\Chrome\Application\chrome.exe`, "Google Chrome")
	add(pf86, `Microsoft\Edge\Application\msedge.exe`, "Microsoft Edge")
	add(pf, `Microsoft\Edge\Application\msedge.exe`, "Microsoft Edge")
	add(local, `Microsoft\Edge\Application\msedge.exe`, "Microsoft Edge")
	for _, c := range list {
		if trayRegularFile(c.path) {
			return c.path, c.name
		}
	}
	return "", ""
}

func validateAIBrowserURL(raw string) (string, error) {
	s := strings.TrimSpace(raw)
	u, err := url.Parse(s)
	if err != nil || u == nil || (u.Scheme != "http" && u.Scheme != "https") || strings.TrimSpace(u.Host) == "" {
		return "", errors.New("http:// 또는 https:// 형식의 올바른 웹 주소만 열 수 있습니다.")
	}
	return u.String(), nil
}

func cdpHTTPClient(timeout time.Duration) *http.Client {
	return &http.Client{
		Timeout: timeout,
		CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
			return errors.New("redirect blocked")
		},
	}
}

type cdpRawTarget struct {
	ID                   string `json:"id"`
	Type                 string `json:"type"`
	Title                string `json:"title"`
	URL                  string `json:"url"`
	WebSocketDebuggerURL string `json:"webSocketDebuggerUrl"`
}

func cdpPing(ctx context.Context) bool {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+aiBrowserDebugAddr+"/json/version", nil)
	if err != nil {
		return false
	}
	resp, err := cdpHTTPClient(2 * time.Second).Do(req)
	if err != nil {
		return false
	}
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 8192))
	resp.Body.Close()
	return resp.StatusCode == http.StatusOK
}

func cdpListPageTargets(ctx context.Context) ([]cdpRawTarget, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+aiBrowserDebugAddr+"/json/list", nil)
	if err != nil {
		return nil, err
	}
	resp, err := cdpHTTPClient(3 * time.Second).Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("CDP list HTTP %d", resp.StatusCode)
	}
	var all []cdpRawTarget
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&all); err != nil {
		return nil, err
	}
	pages := make([]cdpRawTarget, 0, len(all))
	for _, t := range all {
		if t.Type == "page" && strings.TrimSpace(t.WebSocketDebuggerURL) != "" {
			pages = append(pages, t)
		}
	}
	return pages, nil
}

func cdpCreateTab(ctx context.Context, targetURL string) (cdpRawTarget, error) {
	endpoint := "http://" + aiBrowserDebugAddr + "/json/new"
	if strings.TrimSpace(targetURL) != "" {
		endpoint += "?" + url.QueryEscape(targetURL)
	}
	// Chrome 111+ requires PUT for /json/new; fall back to GET if needed.
	for _, method := range []string{http.MethodPut, http.MethodGet} {
		req, err := http.NewRequestWithContext(ctx, method, endpoint, nil)
		if err != nil {
			return cdpRawTarget{}, err
		}
		resp, err := cdpHTTPClient(5 * time.Second).Do(req)
		if err != nil {
			return cdpRawTarget{}, err
		}
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 256<<10))
		resp.Body.Close()
		if resp.StatusCode == http.StatusOK {
			var t cdpRawTarget
			if json.Unmarshal(body, &t) == nil && t.ID != "" {
				return t, nil
			}
		}
	}
	return cdpRawTarget{}, errors.New("AI 전용 브라우저에 새 탭을 열지 못했습니다.")
}

func cdpCloseTab(ctx context.Context, tabID string) error {
	if !isSafeTrayConvID(tabID) && len(tabID) < 8 {
		return errors.New("올바른 탭 ID가 아닙니다.")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+aiBrowserDebugAddr+"/json/close/"+url.PathEscape(tabID), nil)
	if err != nil {
		return err
	}
	resp, err := cdpHTTPClient(3 * time.Second).Do(req)
	if err != nil {
		return err
	}
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
	resp.Body.Close()
	return nil
}

func ensureAIBrowserRunning(ctx context.Context, startURL string) (browserName, profileDir string, err error) {
	aiBrowserLaunchMu.Lock()
	defer aiBrowserLaunchMu.Unlock()

	exe, name := findAIBrowserExecutable()
	if exe == "" {
		return "", "", errors.New("서버 PC에서 Chrome 또는 Microsoft Edge 브라우저를 찾지 못했습니다.")
	}
	profileDir, err = aiBrowserProfileDir()
	if err != nil {
		return name, "", err
	}
	if cdpPing(ctx) {
		return name, profileDir, nil
	}
	args := []string{
		"--user-data-dir=" + profileDir,
		"--remote-debugging-address=127.0.0.1",
		fmt.Sprintf("--remote-debugging-port=%d", aiBrowserDebugPort),
		"--no-first-run",
		"--no-default-browser-check",
		"--new-window",
	}
	if strings.TrimSpace(startURL) != "" {
		args = append(args, startURL)
	}
	cmd := exec.Command(exe, args...)
	if err := cmd.Start(); err != nil {
		return name, profileDir, fmt.Errorf("AI 전용 브라우저를 시작하지 못했습니다: %w", err)
	}
	_ = cmd.Process.Release()

	deadline := time.Now().Add(14 * time.Second)
	for time.Now().Before(deadline) {
		select {
		case <-ctx.Done():
			return name, profileDir, ctx.Err()
		case <-time.After(250 * time.Millisecond):
		}
		if cdpPing(ctx) {
			return name, profileDir, nil
		}
	}
	return name, profileDir, errors.New("AI 전용 브라우저 디버그 포트(127.0.0.1:19222) 응답 시간이 초과되었습니다. 기존 AI 브라우저 창이 열려 있다면 닫고 다시 시도하세요.")
}

func launchInteractiveAIBrowser() error {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	welcome := "data:text/html;charset=utf-8," + url.PathEscape(`<!doctype html><html lang="ko"><head><meta charset="utf-8"><title>OnTech AI 전용 브라우저</title><style>body{font-family:"Malgun Gothic",sans-serif;max-width:640px;margin:60px auto;padding:24px;line-height:1.7;color:#0f172a;background:#f8fafc}.card{background:#fff;border:1px solid #cbd5e1;border-radius:18px;padding:28px;box-shadow:0 8px 24px rgba(15,23,42,.08)}h1{margin:0 0 12px;color:#1d4ed8;font-size:22px}ul{padding-left:20px;color:#334155}code{background:#eef2ff;padding:2px 6px;border-radius:6px;color:#3730a3}</style></head><body><div class="card"><h1>OnTech AI 전용 브라우저</h1><p>이 브라우저는 온테크 AI 전용 프로필로 실행되고 있습니다.</p><ul><li>AI가 작업할 사이트에 이 창에서 미리 로그인·인증을 완료해 두세요.</li><li>로그인 세션은 전용 프로필에 안전하게 유지되므로 창을 닫아도 이후 온테크 AI가 자동으로 이어서 작업할 수 있습니다.</li><li>개인 Chrome/Edge 프로필과는 완전히 분리되어 있습니다.</li></ul></div></body></html>`)
	already := cdpPing(ctx)
	_, _, err := ensureAIBrowserRunning(ctx, welcome)
	if err != nil {
		return err
	}
	if already {
		// Open a fresh tab and bring it to the front so the user sees the AI browser immediately.
		if tab, tErr := cdpCreateTab(ctx, welcome); tErr == nil && tab.WebSocketDebuggerURL != "" {
			if ws, wErr := dialCDP(ctx, tab.WebSocketDebuggerURL); wErr == nil {
				_, _ = ws.Call(ctx, "Page.bringToFront", nil)
				ws.Close()
			}
		}
	}
	return nil
}

// Pure-Go RFC 6455 loopback WebSocket client for Chrome DevTools Protocol.
type cdpConn struct {
	conn net.Conn
	br   *bufio.Reader
	mu   sync.Mutex
	seq  int
}

func dialCDP(ctx context.Context, rawWSURL string) (*cdpConn, error) {
	u, err := url.Parse(strings.TrimSpace(rawWSURL))
	if err != nil || u == nil || u.Scheme != "ws" {
		return nil, errors.New("올바르지 않은 CDP WebSocket 주소입니다.")
	}
	host := u.Hostname()
	if ip := net.ParseIP(host); ip == nil || !ip.IsLoopback() {
		return nil, errors.New("로컬 루프백 CDP 연결만 허용됩니다.")
	}
	addr := u.Host
	if !strings.Contains(addr, ":") {
		addr += ":80"
	}
	var dialer net.Dialer
	conn, err := dialer.DialContext(ctx, "tcp", addr)
	if err != nil {
		return nil, err
	}
	if dl, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(dl)
	} else {
		_ = conn.SetDeadline(time.Now().Add(20 * time.Second))
	}
	var keyBytes [16]byte
	if _, err := rand.Read(keyBytes[:]); err != nil {
		conn.Close()
		return nil, err
	}
	wsKey := base64.StdEncoding.EncodeToString(keyBytes[:])
	path := u.RequestURI()
	req := fmt.Sprintf("GET %s HTTP/1.1\r\nHost: %s\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Key: %s\r\nSec-WebSocket-Version: 13\r\n\r\n", path, u.Host, wsKey)
	if _, err := conn.Write([]byte(req)); err != nil {
		conn.Close()
		return nil, err
	}
	br := bufio.NewReaderSize(conn, 64<<10)
	statusLine, err := br.ReadString('\n')
	if err != nil || !strings.Contains(statusLine, " 101 ") {
		conn.Close()
		return nil, fmt.Errorf("CDP WebSocket 핸드셰이크 실패: %s", strings.TrimSpace(statusLine))
	}
	acceptGot := ""
	for {
		line, err := br.ReadString('\n')
		if err != nil {
			conn.Close()
			return nil, err
		}
		line = strings.TrimSpace(line)
		if line == "" {
			break
		}
		if k, v, ok := strings.Cut(line, ":"); ok && strings.EqualFold(strings.TrimSpace(k), "Sec-WebSocket-Accept") {
			acceptGot = strings.TrimSpace(v)
		}
	}
	sum := sha1.Sum([]byte(wsKey + "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"))
	expected := base64.StdEncoding.EncodeToString(sum[:])
	if acceptGot != expected {
		conn.Close()
		return nil, errors.New("CDP WebSocket Accept 검증 실패")
	}
	return &cdpConn{conn: conn, br: br}, nil
}

func (c *cdpConn) Close() error {
	return c.conn.Close()
}

func (c *cdpConn) writeFrame(opcode byte, payload []byte) error {
	var header []byte
	header = append(header, 0x80|opcode)
	n := len(payload)
	switch {
	case n <= 125:
		header = append(header, 0x80|byte(n))
	case n <= 65535:
		header = append(header, 0x80|126, byte(n>>8), byte(n))
	default:
		var b [8]byte
		binary.BigEndian.PutUint64(b[:], uint64(n))
		header = append(header, 0x80|127)
		header = append(header, b[:]...)
	}
	var mask [4]byte
	if _, err := rand.Read(mask[:]); err != nil {
		return err
	}
	header = append(header, mask[:]...)
	masked := make([]byte, n)
	for i := 0; i < n; i++ {
		masked[i] = payload[i] ^ mask[i%4]
	}
	if _, err := c.conn.Write(header); err != nil {
		return err
	}
	if n > 0 {
		if _, err := c.conn.Write(masked); err != nil {
			return err
		}
	}
	return nil
}

func (c *cdpConn) readMessage() ([]byte, error) {
	var msg bytes.Buffer
	for {
		var hdr [2]byte
		if _, err := io.ReadFull(c.br, hdr[:]); err != nil {
			return nil, err
		}
		fin := hdr[0]&0x80 != 0
		opcode := hdr[0] & 0x0f
		masked := hdr[1]&0x80 != 0
		plen := uint64(hdr[1] & 0x7f)
		switch plen {
		case 126:
			var ext [2]byte
			if _, err := io.ReadFull(c.br, ext[:]); err != nil {
				return nil, err
			}
			plen = uint64(binary.BigEndian.Uint16(ext[:]))
		case 127:
			var ext [8]byte
			if _, err := io.ReadFull(c.br, ext[:]); err != nil {
				return nil, err
			}
			plen = binary.BigEndian.Uint64(ext[:])
		}
		if plen > 24<<20 {
			return nil, errors.New("CDP 응답 크기 초과")
		}
		var mask [4]byte
		if masked {
			if _, err := io.ReadFull(c.br, mask[:]); err != nil {
				return nil, err
			}
		}
		payload := make([]byte, plen)
		if plen > 0 {
			if _, err := io.ReadFull(c.br, payload); err != nil {
				return nil, err
			}
		}
		if masked {
			for i := range payload {
				payload[i] ^= mask[i%4]
			}
		}
		switch opcode {
		case 0x8: // close
			return nil, io.EOF
		case 0x9: // ping
			_ = c.writeFrame(0xA, payload)
			continue
		case 0xA: // pong
			continue
		case 0x0, 0x1, 0x2:
			msg.Write(payload)
			if fin {
				return msg.Bytes(), nil
			}
		}
	}
}

func (c *cdpConn) Call(ctx context.Context, method string, params any) (json.RawMessage, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if dl, ok := ctx.Deadline(); ok {
		_ = c.conn.SetDeadline(dl)
	} else {
		_ = c.conn.SetDeadline(time.Now().Add(20 * time.Second))
	}
	c.seq++
	id := c.seq
	reqObj := map[string]any{"id": id, "method": method}
	if params != nil {
		reqObj["params"] = params
	}
	raw, err := json.Marshal(reqObj)
	if err != nil {
		return nil, err
	}
	if err := c.writeFrame(0x1, raw); err != nil {
		return nil, err
	}
	for {
		msg, err := c.readMessage()
		if err != nil {
			return nil, err
		}
		var env struct {
			ID     int             `json:"id"`
			Result json.RawMessage `json:"result"`
			Error  *struct {
				Code    int    `json:"code"`
				Message string `json:"message"`
			} `json:"error"`
		}
		if json.Unmarshal(msg, &env) != nil || env.ID != id {
			continue
		}
		if env.Error != nil {
			return nil, fmt.Errorf("CDP %s: %s", method, env.Error.Message)
		}
		return env.Result, nil
	}
}

func (c *cdpConn) evalJSON(ctx context.Context, expr string, dst any) error {
	raw, err := c.Call(ctx, "Runtime.evaluate", map[string]any{
		"expression":    expr,
		"returnByValue": true,
		"awaitPromise":  true,
	})
	if err != nil {
		return err
	}
	var out struct {
		Result struct {
			Value json.RawMessage `json:"value"`
		} `json:"result"`
		ExceptionDetails *struct {
			Text string `json:"text"`
		} `json:"exceptionDetails"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return err
	}
	if out.ExceptionDetails != nil {
		return errors.New("페이지 스크립트 실행 오류: " + out.ExceptionDetails.Text)
	}
	if dst != nil && len(out.Result.Value) > 0 {
		return json.Unmarshal(out.Result.Value, dst)
	}
	return nil
}

const cdpSnapshotJS = `(() => {
  const clean = s => String(s || '').replace(/\s+/g, ' ').trim();
  const visible = el => {
    if (!el) return false;
    const st = getComputedStyle(el);
    if (st.display === 'none' || st.visibility === 'hidden' || parseFloat(st.opacity) === 0) return false;
    const r = el.getBoundingClientRect();
    return r.width > 1 && r.height > 1;
  };
  const nodes = document.querySelectorAll('a[href],button,input,textarea,select,[role="button"],[role="link"],[contenteditable="true"]');
  const elements = [];
  let idx = 0;
  for (const el of nodes) {
    if (elements.length >= 60) break;
    if (!visible(el)) continue;
    idx++;
    el.setAttribute('data-ontech-el', String(idx));
    const tag = el.tagName.toLowerCase();
    const type = el.getAttribute('type') || '';
    const ph = clean(el.getAttribute('placeholder'));
    const aria = clean(el.getAttribute('aria-label'));
    const label = clean(el.innerText || el.value || aria || ph || el.getAttribute('title') || el.getAttribute('name'));
    const shortLabel = label.length > 60 ? label.slice(0, 60) + '…' : label;
    let desc = '[@' + idx + '] <' + tag + (type ? ' type=' + type : '') + '>';
    if (shortLabel) desc += ' ' + shortLabel;
    if (ph && !shortLabel.includes(ph)) desc += ' (placeholder: ' + ph.slice(0, 30) + ')';
    elements.push(desc);
  }
  const rawText = (document.body && document.body.innerText) ? document.body.innerText : '';
  const text = rawText.replace(/\n{3,}/g, '\n\n').trim().slice(0, 10000);
  return {
    url: location.href,
    title: document.title || '',
    readyState: document.readyState || '',
    text,
    elements
  };
})()`

type cdpPageSnapshot struct {
	URL        string   `json:"url"`
	Title      string   `json:"title"`
	ReadyState string   `json:"readyState"`
	Text       string   `json:"text"`
	Elements   []string `json:"elements"`
}

func waitCDPReadyAndSnapshot(ctx context.Context, ws *cdpConn, maxWait time.Duration) (cdpPageSnapshot, error) {
	deadline := time.Now().Add(maxWait)
	var snap cdpPageSnapshot
	for {
		var state string
		if err := ws.evalJSON(ctx, `document.readyState`, &state); err == nil && (state == "complete" || state == "interactive") {
			break
		}
		if time.Now().After(deadline) {
			break
		}
		select {
		case <-ctx.Done():
			return snap, ctx.Err()
		case <-time.After(250 * time.Millisecond):
		}
	}
	select {
	case <-ctx.Done():
		return snap, ctx.Err()
	case <-time.After(350 * time.Millisecond):
	}
	err := ws.evalJSON(ctx, cdpSnapshotJS, &snap)
	return snap, err
}

func pickCDPTarget(targets []cdpRawTarget, tabID string) (cdpRawTarget, bool) {
	if tabID != "" {
		for _, t := range targets {
			if t.ID == tabID {
				return t, true
			}
		}
	}
	for _, t := range targets {
		if strings.HasPrefix(t.URL, "http://") || strings.HasPrefix(t.URL, "https://") {
			return t, true
		}
	}
	if len(targets) > 0 {
		return targets[0], true
	}
	return cdpRawTarget{}, false
}

func executeAIBrowserAction(ctx context.Context, req aiBrowserRequest) aiBrowserResponse {
	exe, browserName := findAIBrowserExecutable()
	profileDir, _ := aiBrowserProfileDir()
	resp := aiBrowserResponse{
		BrowserName: browserName,
		ProfileDir:  profileDir,
	}
	if exe == "" {
		resp.Error = "서버 PC에서 Chrome 또는 Microsoft Edge 브라우저를 찾지 못했습니다."
		return resp
	}
	action := strings.ToLower(strings.TrimSpace(req.Action))
	if action == "" || action == "status" {
		resp.OK = true
		resp.Running = cdpPing(ctx)
		if resp.Running {
			if pages, err := cdpListPageTargets(ctx); err == nil {
				for _, p := range pages {
					resp.Tabs = append(resp.Tabs, aiBrowserTab{ID: p.ID, Title: p.Title, URL: p.URL})
				}
			}
			resp.Message = fmt.Sprintf("AI 전용 브라우저(%s)가 실행 중입니다. 열려 있는 탭 %d개.", browserName, len(resp.Tabs))
		} else {
			resp.Message = fmt.Sprintf("AI 전용 브라우저(%s)가 준비되어 있습니다(현재 꺼짐 · 요청 시 자동 실행).", browserName)
		}
		return resp
	}
	if action == "close_tab" {
		if !cdpPing(ctx) {
			resp.Error = "AI 전용 브라우저가 실행 중이 아닙니다."
			return resp
		}
		if err := cdpCloseTab(ctx, strings.TrimSpace(req.TabID)); err != nil {
			resp.Error = err.Error()
			return resp
		}
		resp.OK = true
		resp.Running = true
		resp.Message = "탭을 닫았습니다."
		return resp
	}

	// Ensure browser is running for open/read/click/type/scroll/screenshot.
	initialURL := ""
	if action == "open" {
		valid, err := validateAIBrowserURL(req.URL)
		if err != nil {
			resp.Error = err.Error()
			return resp
		}
		req.URL = valid
		initialURL = valid
	}
	_, _, err := ensureAIBrowserRunning(ctx, initialURL)
	if err != nil {
		resp.Error = err.Error()
		return resp
	}
	resp.Running = true

	pages, err := cdpListPageTargets(ctx)
	if err != nil {
		resp.Error = "AI 전용 브라우저 탭 목록을 읽지 못했습니다: " + err.Error()
		return resp
	}
	var target cdpRawTarget
	var found bool
	if action == "open" {
		if strings.EqualFold(strings.TrimSpace(req.TabID), "new") || len(pages) == 0 {
			target, err = cdpCreateTab(ctx, req.URL)
			if err != nil {
				resp.Error = err.Error()
				return resp
			}
			found = true
		} else {
			target, found = pickCDPTarget(pages, strings.TrimSpace(req.TabID))
		}
	} else {
		target, found = pickCDPTarget(pages, strings.TrimSpace(req.TabID))
	}
	if !found {
		resp.Error = "열려 있는 웹 페이지 탭이 없습니다. 먼저 browser.open으로 주소를 열어 주세요."
		return resp
	}

	ws, err := dialCDP(ctx, target.WebSocketDebuggerURL)
	if err != nil {
		resp.Error = "AI 전용 브라우저 탭 연결 실패: " + err.Error()
		return resp
	}
	defer ws.Close()
	resp.TabID = target.ID

	switch action {
	case "open":
		_, _ = ws.Call(ctx, "Page.bringToFront", nil)
		if target.URL != req.URL {
			if _, err := ws.Call(ctx, "Page.navigate", map[string]any{"url": req.URL}); err != nil {
				resp.Error = "페이지 이동 실패: " + err.Error()
				return resp
			}
		}
		snap, err := waitCDPReadyAndSnapshot(ctx, ws, 12*time.Second)
		if err != nil {
			resp.Error = "페이지 내용을 읽지 못했습니다: " + err.Error()
			return resp
		}
		resp.OK = true
		resp.URL, resp.Title, resp.Text, resp.Elements = snap.URL, snap.Title, snap.Text, snap.Elements
		resp.Message = "페이지를 열었습니다."
		return resp

	case "read":
		snap, err := waitCDPReadyAndSnapshot(ctx, ws, 4*time.Second)
		if err != nil {
			resp.Error = "페이지 내용을 읽지 못했습니다: " + err.Error()
			return resp
		}
		resp.OK = true
		resp.URL, resp.Title, resp.Text, resp.Elements = snap.URL, snap.Title, snap.Text, snap.Elements
		resp.Message = "현재 페이지를 읽었습니다."
		return resp

	case "click":
		tJSON, _ := json.Marshal(strings.TrimSpace(req.Target))
		clickJS := fmt.Sprintf(`(() => {
  const q = %s;
  let el = null;
  const idxMatch = /^@(\d+)$/.exec(q);
  if (idxMatch) el = document.querySelector('[data-ontech-el="' + idxMatch[1] + '"]');
  if (!el) { try { el = document.querySelector(q); } catch {} }
  if (!el) {
    const low = q.toLowerCase();
    const list = document.querySelectorAll('a,button,input[type=submit],input[type=button],[role=button],[role=link]');
    for (const c of list) {
      const t = (c.innerText || c.value || c.getAttribute('aria-label') || '').trim().toLowerCase();
      if (t === low || (low.length >= 2 && t.includes(low))) { el = c; break; }
    }
  }
  if (!el) return { ok: false, error: '요소를 찾지 못했습니다: ' + q };
  el.scrollIntoView({ block: 'center', inline: 'center' });
  if (typeof el.focus === 'function') el.focus();
  el.click();
  return { ok: true, tag: el.tagName.toLowerCase(), text: (el.innerText || el.value || '').trim().slice(0, 60) };
})()`, string(tJSON))
		var clickRes struct {
			OK    bool   `json:"ok"`
			Error string `json:"error"`
		}
		if err := ws.evalJSON(ctx, clickJS, &clickRes); err != nil {
			resp.Error = err.Error()
			return resp
		}
		if !clickRes.OK {
			resp.Error = clickRes.Error
			return resp
		}
		select {
		case <-ctx.Done():
			resp.Error = ctx.Err().Error()
			return resp
		case <-time.After(1200 * time.Millisecond):
		}
		snap, err := waitCDPReadyAndSnapshot(ctx, ws, 6*time.Second)
		if err != nil {
			resp.Error = "클릭 후 페이지 확인 실패: " + err.Error()
			return resp
		}
		resp.OK = true
		resp.URL, resp.Title, resp.Text, resp.Elements = snap.URL, snap.Title, snap.Text, snap.Elements
		resp.Message = "요소를 클릭했습니다."
		return resp

	case "type":
		tJSON, _ := json.Marshal(strings.TrimSpace(req.Target))
		vJSON, _ := json.Marshal(req.Content)
		typeJS := fmt.Sprintf(`(() => {
  const q = %s, val = %s, submit = %v;
  let el = null;
  const idxMatch = /^@(\d+)$/.exec(q);
  if (idxMatch) el = document.querySelector('[data-ontech-el="' + idxMatch[1] + '"]');
  if (!el) { try { el = document.querySelector(q); } catch {} }
  if (!el) {
    const low = q.toLowerCase();
    for (const c of document.querySelectorAll('input,textarea,[contenteditable="true"]')) {
      const m = ((c.getAttribute('placeholder')||'')+' '+(c.getAttribute('aria-label')||'')+' '+(c.getAttribute('name')||'')).toLowerCase();
      if (m.includes(low)) { el = c; break; }
    }
  }
  if (!el) return { ok: false, error: '입력 필드를 찾지 못했습니다: ' + q };
  el.scrollIntoView({ block: 'center', inline: 'center' });
  el.focus();
  if (el.isContentEditable) {
    el.innerText = val;
  } else {
    const proto = el.tagName === 'TEXTAREA' ? HTMLTextAreaElement.prototype : HTMLInputElement.prototype;
    const setter = Object.getOwnPropertyDescriptor(proto, 'value')?.set;
    if (setter) setter.call(el, val);
    else el.value = val;
  }
  el.dispatchEvent(new Event('input', { bubbles: true }));
  el.dispatchEvent(new Event('change', { bubbles: true }));
  if (submit) {
    el.dispatchEvent(new KeyboardEvent('keydown', { key: 'Enter', code: 'Enter', keyCode: 13, bubbles: true }));
    el.dispatchEvent(new KeyboardEvent('keyup', { key: 'Enter', code: 'Enter', keyCode: 13, bubbles: true }));
    if (el.form && typeof el.form.requestSubmit === 'function') {
      try { el.form.requestSubmit(); } catch {}
    }
  }
  return { ok: true };
})()`, string(tJSON), string(vJSON), req.Submit)
		var typeRes struct {
			OK    bool   `json:"ok"`
			Error string `json:"error"`
		}
		if err := ws.evalJSON(ctx, typeJS, &typeRes); err != nil {
			resp.Error = err.Error()
			return resp
		}
		if !typeRes.OK {
			resp.Error = typeRes.Error
			return resp
		}
		if req.Submit {
			select {
			case <-ctx.Done():
			case <-time.After(1200 * time.Millisecond):
			}
		}
		snap, err := waitCDPReadyAndSnapshot(ctx, ws, 5*time.Second)
		if err != nil {
			resp.Error = "입력 후 페이지 확인 실패: " + err.Error()
			return resp
		}
		resp.OK = true
		resp.URL, resp.Title, resp.Text, resp.Elements = snap.URL, snap.Title, snap.Text, snap.Elements
		resp.Message = "텍스트를 입력했습니다."
		return resp

	case "scroll":
		dir := strings.ToLower(strings.TrimSpace(req.Target))
		scrollJS := `window.scrollBy(0, Math.round(window.innerHeight * 0.75))`
		switch dir {
		case "up":
			scrollJS = `window.scrollBy(0, -Math.round(window.innerHeight * 0.75))`
		case "top":
			scrollJS = `window.scrollTo(0, 0)`
		case "bottom":
			scrollJS = `window.scrollTo(0, document.body.scrollHeight)`
		}
		_ = ws.evalJSON(ctx, scrollJS, nil)
		snap, err := waitCDPReadyAndSnapshot(ctx, ws, 3*time.Second)
		if err != nil {
			resp.Error = err.Error()
			return resp
		}
		resp.OK = true
		resp.URL, resp.Title, resp.Text, resp.Elements = snap.URL, snap.Title, snap.Text, snap.Elements
		resp.Message = "페이지를 스크롤했습니다."
		return resp

	case "screenshot":
		_, _ = ws.Call(ctx, "Page.bringToFront", nil)
		raw, err := ws.Call(ctx, "Page.captureScreenshot", map[string]any{"format": "png"})
		if err != nil {
			resp.Error = "스크린샷 촬영 실패: " + err.Error()
			return resp
		}
		var shot struct {
			Data string `json:"data"`
		}
		if err := json.Unmarshal(raw, &shot); err != nil || shot.Data == "" {
			resp.Error = "스크린샷 데이터를 읽지 못했습니다."
			return resp
		}
		var meta struct {
			URL   string `json:"url"`
			Title string `json:"title"`
		}
		_ = ws.evalJSON(ctx, `({url:location.href,title:document.title||''})`, &meta)
		resp.OK = true
		resp.URL, resp.Title = meta.URL, meta.Title
		resp.ScreenshotB64 = shot.Data
		resp.Message = "현재 화면 스크린샷을 촬영했습니다."
		return resp

	default:
		resp.Error = "지원하지 않는 브라우저 작업입니다: " + action
		return resp
	}
}
