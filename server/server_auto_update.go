package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	serverAutoUpdateRepo       = "OnTechnologyCo/OnTechChat"
	serverAutoUpdateReleaseAPI = "https://api.github.com/repos/" + serverAutoUpdateRepo + "/releases/latest"
)

type ServerAutoUpdateStatus struct {
	Enabled         bool   `json:"enabled"`
	CurrentVersion  string `json:"current_version"`
	LatestVersion   string `json:"latest_version,omitempty"`
	UpdateAvailable bool   `json:"update_available"`
	ReleaseURL      string `json:"release_url,omitempty"`
	State           string `json:"state"`
	Message         string `json:"message,omitempty"`
	CheckedAt       int64  `json:"checked_at,omitempty"`
	UpdatedAt       int64  `json:"updated_at,omitempty"`
}

type serverUpdateMonitor struct {
	mu       sync.RWMutex
	latest   string
	url      string
	checked  int64
	checkErr string
}

func parseSemVerParts(raw string) ([3]int, bool) {
	s := strings.TrimSpace(raw)
	s = strings.TrimPrefix(strings.TrimPrefix(s, "v"), "V")
	if idx := strings.IndexAny(s, "-+"); idx >= 0 {
		s = s[:idx]
	}
	parts := strings.Split(s, ".")
	if len(parts) < 2 || len(parts) > 3 {
		return [3]int{}, false
	}
	var out [3]int
	for i := 0; i < len(parts); i++ {
		n, err := strconv.Atoi(parts[i])
		if err != nil || n < 0 {
			return [3]int{}, false
		}
		out[i] = n
	}
	return out, true
}

func compareSemVer(a, b string) int {
	pa, oka := parseSemVerParts(a)
	pb, okb := parseSemVerParts(b)
	if !oka || !okb {
		return 0
	}
	for i := 0; i < 3; i++ {
		if pa[i] > pb[i] {
			return 1
		}
		if pa[i] < pb[i] {
			return -1
		}
	}
	return 0
}

func serverAutoUpdateStatusPath(dataDir string) string {
	dir := strings.TrimSpace(dataDir)
	if dir == "" {
		return ""
	}
	return filepath.Join(filepath.Dir(filepath.Clean(dir)), "auto-update-status.json")
}

func readWorkerAutoUpdateStatus(dataDir string) (ServerAutoUpdateStatus, bool) {
	path := serverAutoUpdateStatusPath(dataDir)
	if path == "" {
		return ServerAutoUpdateStatus{}, false
	}
	raw, err := os.ReadFile(path)
	if err != nil || len(raw) > 16<<10 {
		return ServerAutoUpdateStatus{}, false
	}
	var st ServerAutoUpdateStatus
	if json.Unmarshal(raw, &st) != nil {
		return ServerAutoUpdateStatus{}, false
	}
	return st, true
}

func fetchLatestGitHubServerRelease(ctx context.Context, apiURL string) (latestVer, releaseURL string, err error) {
	if strings.TrimSpace(apiURL) == "" {
		apiURL = serverAutoUpdateReleaseAPI
	}
	u, err := url.Parse(apiURL)
	if err != nil || u.Scheme != "https" || u.Host == "" {
		return "", "", errors.New("invalid release API URL")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, apiURL, nil)
	if err != nil {
		return "", "", err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "OnTechChat-Server/"+version)
	client := &http.Client{Timeout: 12 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return "", "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", "", fmt.Errorf("GitHub API HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 512<<10))
	if err != nil {
		return "", "", err
	}
	var rel struct {
		TagName string `json:"tag_name"`
		HTMLURL string `json:"html_url"`
		Draft   bool   `json:"draft"`
		Assets  []struct {
			Name string `json:"name"`
		} `json:"assets"`
	}
	if err := json.Unmarshal(body, &rel); err != nil {
		return "", "", err
	}
	if rel.Draft {
		return "", "", errors.New("latest release is draft")
	}
	ver := strings.TrimPrefix(strings.TrimPrefix(strings.TrimSpace(rel.TagName), "v"), "V")
	if _, ok := parseSemVerParts(ver); !ok {
		return "", "", errors.New("invalid release version tag")
	}
	expectedExe := "OnTechChat-Server-Setup-v" + ver + "-x64.exe"
	hasExe, hasSums := false, false
	for _, a := range rel.Assets {
		if a.Name == expectedExe {
			hasExe = true
		}
		if a.Name == "SHA256SUMS.txt" {
			hasSums = true
		}
	}
	if !hasExe || !hasSums {
		return ver, rel.HTMLURL, errors.New("서버 설치 파일 또는 SHA256SUMS.txt가 아직 릴리스에 없습니다.")
	}
	return ver, rel.HTMLURL, nil
}

func (a *App) serverAutoUpdateStatusView() ServerAutoUpdateStatus {
	out := ServerAutoUpdateStatus{
		Enabled:        a.cfg.AutoUpdate.Enabled,
		CurrentVersion: version,
		State:          "idle",
		Message:        "GitHub 최신 서버 버전을 30분마다 자동으로 확인하고 업데이트합니다.",
	}
	if !out.Enabled {
		out.State = "disabled"
		out.Message = "PC 서버 자동 업데이트가 꺼져 있습니다."
	}
	if worker, ok := readWorkerAutoUpdateStatus(a.cfg.DataDir); ok {
		if worker.State != "" {
			out.State = worker.State
		}
		if worker.Message != "" {
			out.Message = worker.Message
		}
		if worker.LatestVersion != "" {
			out.LatestVersion = worker.LatestVersion
		}
		if worker.ReleaseURL != "" {
			out.ReleaseURL = worker.ReleaseURL
		}
		if worker.CheckedAt > 0 {
			out.CheckedAt = worker.CheckedAt
		}
		if worker.UpdatedAt > 0 {
			out.UpdatedAt = worker.UpdatedAt
		}
	}
	a.updateMon.mu.RLock()
	if a.updateMon.checked >= out.CheckedAt && a.updateMon.checked > 0 {
		out.CheckedAt = a.updateMon.checked
		if a.updateMon.latest != "" {
			out.LatestVersion = a.updateMon.latest
		}
		if a.updateMon.url != "" {
			out.ReleaseURL = a.updateMon.url
		}
		if a.updateMon.checkErr != "" {
			out.State = "error"
			out.Message = a.updateMon.checkErr
		}
	}
	a.updateMon.mu.RUnlock()

	if out.LatestVersion != "" {
		if compareSemVer(out.LatestVersion, version) > 0 {
			out.UpdateAvailable = true
			if out.State == "idle" || out.State == "up_to_date" {
				out.State = "update_available"
				out.Message = fmt.Sprintf("새 서버 버전 v%s가 있습니다. 자동 업데이트 작업이 곧 다운로드·설치합니다. (트레이 우클릭 → 「서버 업데이트 확인…」으로 즉시 설치 가능)", out.LatestVersion)
			}
		} else {
			out.UpdateAvailable = false
			if out.State != "disabled" && out.State != "error" && out.State != "updating" {
				out.State = "up_to_date"
				out.Message = fmt.Sprintf("현재 최신 서버 버전(v%s)입니다.", version)
			}
		}
	}
	return out
}

func (a *App) getServerAutoUpdate(w http.ResponseWriter, r *http.Request, u User) {
	if !isSuperadmin(u) {
		fail(w, forbidden())
		return
	}
	respond(w, 200, a.serverAutoUpdateStatusView())
}

func (a *App) checkServerAutoUpdate(w http.ResponseWriter, r *http.Request, u User) {
	if err := a.requireSettingsAdmin(r, u); err != nil {
		fail(w, err)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	latest, relURL, err := fetchLatestGitHubServerRelease(ctx, serverAutoUpdateReleaseAPI)
	a.updateMon.mu.Lock()
	a.updateMon.checked = now()
	if err != nil {
		a.updateMon.checkErr = "GitHub 릴리스 확인 실패: " + err.Error()
	} else {
		a.updateMon.latest = latest
		a.updateMon.url = relURL
		a.updateMon.checkErr = ""
	}
	a.updateMon.mu.Unlock()
	respond(w, 200, a.serverAutoUpdateStatusView())
}
