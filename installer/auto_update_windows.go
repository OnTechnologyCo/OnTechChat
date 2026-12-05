//go:build windows

package main

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

const (
	autoUpdateTaskName   = "OnTechChatServerAutoUpdate"
	autoUpdateRepo       = "OnTechnologyCo/OnTechChat"
	autoUpdateReleaseAPI = "https://api.github.com/repos/" + autoUpdateRepo + "/releases/latest"
	autoUpdateMaxBytes   = 200 << 20
)

type installerAutoUpdateStatus struct {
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

func registerAutoUpdateTask(p paths) error {
	tr := syscall.EscapeArg(p.exe) + " --auto-update-check"
	return command(systemExe("schtasks.exe"),
		"/Create", "/F",
		"/TN", autoUpdateTaskName,
		"/SC", "MINUTE", "/MO", "30",
		"/RU", "SYSTEM",
		"/RL", "HIGHEST",
		"/TR", tr,
	)
}

func unregisterAutoUpdateTask() error {
	cmd := exec.Command(systemExe("schtasks.exe"), "/Delete", "/F", "/TN", autoUpdateTaskName)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	out, err := cmd.CombinedOutput()
	if err != nil {
		txt := strings.ToLower(string(out))
		// Ignore task-not-found during uninstall.
		if strings.Contains(txt, "cannot find") || strings.Contains(txt, "찾을 수 없") || strings.Contains(txt, "does not exist") {
			return nil
		}
		return fmt.Errorf("자동 업데이트 예약 작업 제거 실패: %w", err)
	}
	return nil
}

func parseInstallerSemVer(raw string) ([3]int, bool) {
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

func compareInstallerSemVer(a, b string) int {
	pa, oka := parseInstallerSemVer(a)
	pb, okb := parseInstallerSemVer(b)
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

func allowedGitHubDownloadURL(raw string) bool {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u == nil || u.Scheme != "https" || u.User != nil {
		return false
	}
	host := strings.ToLower(u.Hostname())
	return host == "github.com" ||
		host == "api.github.com" ||
		host == "objects.githubusercontent.com" ||
		host == "release-assets.githubusercontent.com" ||
		strings.HasSuffix(host, ".githubusercontent.com")
}

func parseSHA256SumsForFile(raw []byte, filename string) (string, bool) {
	for _, line := range strings.Split(string(raw), "\n") {
		fields := strings.Fields(strings.TrimSpace(line))
		if len(fields) < 2 {
			continue
		}
		hash := strings.ToLower(fields[0])
		name := strings.TrimPrefix(fields[len(fields)-1], "*")
		if strings.EqualFold(filepath.Base(name), filename) && len(hash) == 64 {
			if _, err := hex.DecodeString(hash); err == nil {
				return hash, true
			}
		}
	}
	return "", false
}

func readServerAutoUpdateEnabled(configPath string) bool {
	raw, err := os.ReadFile(configPath)
	if err != nil || len(raw) > 256<<10 {
		return true
	}
	var cfg struct {
		AutoUpdate *struct {
			Enabled bool `json:"enabled"`
		} `json:"auto_update"`
	}
	if json.Unmarshal(raw, &cfg) != nil || cfg.AutoUpdate == nil {
		return true // enabled by default
	}
	return cfg.AutoUpdate.Enabled
}

func writeAutoUpdateStatusFile(p paths, st installerAutoUpdateStatus) {
	path := filepath.Join(p.data, "auto-update-status.json")
	raw, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return
	}
	_ = os.WriteFile(path, raw, 0600)
	if sid, _, _, err := syscall.LookupSID("", `NT SERVICE\`+serviceName); err == nil {
		if sidText, sErr := sid.String(); sErr == nil {
			_ = protectData(path, sidText, false)
		}
	}
}

func autoUpdateMutex() (func(), error) {
	h, _, e := kernel.NewProc("CreateMutexW").Call(0, 1, ptr(wide("Global\\OnTechChatServer.AutoUpdate")))
	if h == 0 {
		return nil, e
	}
	if errors.Is(e, syscall.ERROR_ALREADY_EXISTS) {
		syscall.CloseHandle(syscall.Handle(h))
		return nil, errors.New("이미 자동 업데이트 확인이 진행 중입니다.")
	}
	return func() {
		kernel.NewProc("ReleaseMutex").Call(h)
		syscall.CloseHandle(syscall.Handle(h))
	}, nil
}

func autoUpdateHTTPClient(timeout time.Duration) *http.Client {
	return &http.Client{
		Timeout: timeout,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 6 {
				return errors.New("too many redirects")
			}
			if !allowedGitHubDownloadURL(req.URL.String()) {
				return errors.New("blocked non-GitHub redirect")
			}
			return nil
		},
	}
}

type githubLatestServerRelease struct {
	Version    string
	ReleaseURL string
	SetupName  string
	SetupURL   string
	SumsURL    string
}

func fetchGitHubLatestRelease(apiURL string) (githubLatestServerRelease, error) {
	if !allowedGitHubDownloadURL(apiURL) {
		return githubLatestServerRelease{}, errors.New("허용되지 않은 업데이트 주소입니다.")
	}
	req, err := http.NewRequest(http.MethodGet, apiURL, nil)
	if err != nil {
		return githubLatestServerRelease{}, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "OnTechChat-Server-Updater/"+installerVersion)
	resp, err := autoUpdateHTTPClient(20 * time.Second).Do(req)
	if err != nil {
		return githubLatestServerRelease{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return githubLatestServerRelease{}, fmt.Errorf("GitHub API HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 512<<10))
	if err != nil {
		return githubLatestServerRelease{}, err
	}
	var rel struct {
		TagName string `json:"tag_name"`
		HTMLURL string `json:"html_url"`
		Draft   bool   `json:"draft"`
		Assets  []struct {
			Name               string `json:"name"`
			BrowserDownloadURL string `json:"browser_download_url"`
		} `json:"assets"`
	}
	if err := json.Unmarshal(body, &rel); err != nil {
		return githubLatestServerRelease{}, err
	}
	if rel.Draft {
		return githubLatestServerRelease{}, errors.New("초안 릴리스는 건너뜁니다.")
	}
	ver := strings.TrimPrefix(strings.TrimPrefix(strings.TrimSpace(rel.TagName), "v"), "V")
	if _, ok := parseInstallerSemVer(ver); !ok {
		return githubLatestServerRelease{}, errors.New("유효하지 않은 릴리스 버전 태그입니다.")
	}
	setupName := "OnTechChat-Server-Setup-v" + ver + "-x64.exe"
	out := githubLatestServerRelease{
		Version:    ver,
		ReleaseURL: rel.HTMLURL,
		SetupName:  setupName,
	}
	for _, a := range rel.Assets {
		if a.Name == setupName {
			out.SetupURL = a.BrowserDownloadURL
		} else if a.Name == "SHA256SUMS.txt" {
			out.SumsURL = a.BrowserDownloadURL
		}
	}
	if !allowedGitHubDownloadURL(out.SetupURL) || !allowedGitHubDownloadURL(out.SumsURL) {
		return out, errors.New("릴리스에 서버 설치 파일 또는 SHA256SUMS.txt가 없습니다.")
	}
	return out, nil
}

func downloadAndVerifyServerSetup(destDir string, rel githubLatestServerRelease) (string, error) {
	// 1. Download SHA256SUMS.txt
	sumsReq, err := http.NewRequest(http.MethodGet, rel.SumsURL, nil)
	if err != nil {
		return "", err
	}
	sumsReq.Header.Set("User-Agent", "OnTechChat-Server-Updater/"+installerVersion)
	sumsResp, err := autoUpdateHTTPClient(20 * time.Second).Do(sumsReq)
	if err != nil {
		return "", fmt.Errorf("SHA256SUMS.txt 다운로드 실패: %w", err)
	}
	defer sumsResp.Body.Close()
	if sumsResp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("SHA256SUMS.txt HTTP %d", sumsResp.StatusCode)
	}
	sumsRaw, err := io.ReadAll(io.LimitReader(sumsResp.Body, 64<<10))
	if err != nil {
		return "", err
	}
	expectedHash, ok := parseSHA256SumsForFile(sumsRaw, rel.SetupName)
	if !ok {
		return "", errors.New("SHA256SUMS.txt에서 설치 파일 해시를 찾지 못했습니다.")
	}

	// 2. Download Setup EXE and verify SHA256 + MZ header
	if err := os.MkdirAll(destDir, 0700); err != nil {
		return "", err
	}
	if err := denyReparse(destDir); err != nil {
		return "", err
	}
	tmpPath := filepath.Join(destDir, rel.SetupName+".part")
	finalPath := filepath.Join(destDir, rel.SetupName)
	_ = os.Remove(tmpPath)

	exeReq, err := http.NewRequest(http.MethodGet, rel.SetupURL, nil)
	if err != nil {
		return "", err
	}
	exeReq.Header.Set("User-Agent", "OnTechChat-Server-Updater/"+installerVersion)
	exeResp, err := autoUpdateHTTPClient(5 * time.Minute).Do(exeReq)
	if err != nil {
		return "", fmt.Errorf("설치 파일 다운로드 실패: %w", err)
	}
	defer exeResp.Body.Close()
	if exeResp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("설치 파일 HTTP %d", exeResp.StatusCode)
	}
	f, err := os.OpenFile(tmpPath, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0600)
	if err != nil {
		return "", err
	}
	hasher := sha256.New()
	written, copyErr := io.Copy(io.MultiWriter(f, hasher), io.LimitReader(exeResp.Body, autoUpdateMaxBytes+1))
	closeErr := f.Close()
	if copyErr != nil || closeErr != nil {
		_ = os.Remove(tmpPath)
		return "", errors.Join(copyErr, closeErr)
	}
	if written < 1<<20 || written > autoUpdateMaxBytes {
		_ = os.Remove(tmpPath)
		return "", errors.New("다운로드된 설치 파일 크기가 허용 범위를 벗어났습니다.")
	}
	actualHash := hex.EncodeToString(hasher.Sum(nil))
	if subtle.ConstantTimeCompare([]byte(actualHash), []byte(expectedHash)) != 1 {
		_ = os.Remove(tmpPath)
		return "", fmt.Errorf("설치 파일 SHA-256 검증 실패 (expected %s, got %s)", expectedHash[:12], actualHash[:12])
	}
	header := make([]byte, 2)
	if hf, hErr := os.Open(tmpPath); hErr == nil {
		_, _ = io.ReadFull(hf, header)
		hf.Close()
	}
	if string(header) != "MZ" {
		_ = os.Remove(tmpPath)
		return "", errors.New("유효한 Windows 실행 파일(PE)이 아닙니다.")
	}
	_ = os.Remove(finalPath)
	if err := os.Rename(tmpPath, finalPath); err != nil {
		_ = os.Remove(tmpPath)
		return "", err
	}
	return finalPath, nil
}

func runServerAutoUpdate(interactive bool) error {
	unlock, err := autoUpdateMutex()
	if err != nil {
		if interactive {
			message(err.Error(), 0x40)
		}
		return nil
	}
	defer unlock()

	p, err := installPaths()
	if err != nil {
		return err
	}
	if err := checkOwned(p); err != nil {
		return err
	}
	enabled := readServerAutoUpdateEnabled(p.config)
	nowUnix := time.Now().Unix()
	if !interactive && !enabled {
		writeAutoUpdateStatusFile(p, installerAutoUpdateStatus{
			Enabled:        false,
			CurrentVersion: installerVersion,
			State:          "disabled",
			Message:        "PC 서버 자동 업데이트가 꺼져 있습니다.",
			CheckedAt:      nowUnix,
		})
		return nil
	}

	rel, err := fetchGitHubLatestRelease(autoUpdateReleaseAPI)
	if err != nil {
		writeAutoUpdateStatusFile(p, installerAutoUpdateStatus{
			Enabled:        enabled,
			CurrentVersion: installerVersion,
			State:          "error",
			Message:        "GitHub 업데이트 확인 실패: " + err.Error(),
			CheckedAt:      nowUnix,
		})
		if interactive {
			message("GitHub 최신 서버 버전을 확인하지 못했습니다.\n\n"+err.Error(), 0x10)
		}
		return err
	}

	if compareInstallerSemVer(rel.Version, installerVersion) <= 0 {
		writeAutoUpdateStatusFile(p, installerAutoUpdateStatus{
			Enabled:         enabled,
			CurrentVersion:  installerVersion,
			LatestVersion:   rel.Version,
			UpdateAvailable: false,
			ReleaseURL:      rel.ReleaseURL,
			State:           "up_to_date",
			Message:         fmt.Sprintf("현재 최신 서버 버전(v%s)입니다.", installerVersion),
			CheckedAt:       nowUnix,
		})
		if interactive {
			message(fmt.Sprintf("현재 최신 버전입니다.\n\n설치된 버전: v%s\nGitHub 최신 버전: v%s", installerVersion, rel.Version), 0x40)
		}
		return nil
	}

	if interactive {
		prompt := fmt.Sprintf("새 OnTechChat 서버 버전이 있습니다.\n\n현재 버전: v%s\n최신 버전: v%s\n\nGitHub에서 다운로드해 SHA-256 검증 후 자동으로 업데이트할까요?\n(업데이트 중 서버와 트레이가 잠시 재시작되며 모든 데이터는 보존됩니다.)", installerVersion, rel.Version)
		if message(prompt, 0x24) != 6 {
			return nil
		}
	}

	writeAutoUpdateStatusFile(p, installerAutoUpdateStatus{
		Enabled:         enabled,
		CurrentVersion:  installerVersion,
		LatestVersion:   rel.Version,
		UpdateAvailable: true,
		ReleaseURL:      rel.ReleaseURL,
		State:           "updating",
		Message:         fmt.Sprintf("v%s 다운로드 및 SHA-256 검증 중…", rel.Version),
		CheckedAt:       nowUnix,
	})

	stagingDir := filepath.Join(p.data, "updates")
	setupPath, err := downloadAndVerifyServerSetup(stagingDir, rel)
	if err != nil {
		writeAutoUpdateStatusFile(p, installerAutoUpdateStatus{
			Enabled:         enabled,
			CurrentVersion:  installerVersion,
			LatestVersion:   rel.Version,
			UpdateAvailable: true,
			ReleaseURL:      rel.ReleaseURL,
			State:           "error",
			Message:         "자동 업데이트 다운로드/검증 실패: " + err.Error(),
			CheckedAt:       time.Now().Unix(),
		})
		if interactive {
			message("서버 업데이트 다운로드·검증에 실패했습니다.\n\n"+err.Error(), 0x10)
		}
		return err
	}

	writeAutoUpdateStatusFile(p, installerAutoUpdateStatus{
		Enabled:         enabled,
		CurrentVersion:  installerVersion,
		LatestVersion:   rel.Version,
		UpdateAvailable: true,
		ReleaseURL:      rel.ReleaseURL,
		State:           "updating",
		Message:         fmt.Sprintf("v%s 무인 설치를 실행하고 있습니다…", rel.Version),
		CheckedAt:       time.Now().Unix(),
		UpdatedAt:       time.Now().Unix(),
	})

	// Launch Inno Setup silently; it extracts its own runtime to {tmp} and safely
	// stops the running service & tray, updates files, and restarts both.
	cmd := exec.Command(setupPath, "/VERYSILENT", "/SUPPRESSMSGBOXES", "/NORESTART", "/SP-")
	cmd.Dir = stagingDir
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	if err := cmd.Start(); err != nil {
		writeAutoUpdateStatusFile(p, installerAutoUpdateStatus{
			Enabled:         enabled,
			CurrentVersion:  installerVersion,
			LatestVersion:   rel.Version,
			UpdateAvailable: true,
			ReleaseURL:      rel.ReleaseURL,
			State:           "error",
			Message:         "자동 업데이트 설치 실행 실패: " + err.Error(),
			CheckedAt:       time.Now().Unix(),
		})
		if interactive {
			message("설치 파일을 시작하지 못했습니다.\n\n"+err.Error(), 0x10)
		}
		return err
	}
	_ = cmd.Process.Release()
	if interactive {
		message(fmt.Sprintf("OnTechChat 서버 v%s 업데이트를 시작했습니다.\n\n잠시 후 서버와 트레이가 새 버전으로 자동 재시작됩니다.", rel.Version), 0x40)
	}
	return nil
}
