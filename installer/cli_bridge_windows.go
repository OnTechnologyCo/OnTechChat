//go:build windows

package main

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"unsafe"
)

type installerCLIBridgeConfig struct {
	Enabled  bool   `json:"enabled"`
	Secret   string `json:"secret"`
	UserSID  string `json:"user_sid"`
	Username string `json:"username,omitempty"`
}

func cliBridgeDir(p paths) string { return filepath.Join(p.data, "cli-bridge") }
func cliBridgeFile(p paths) string {
	return filepath.Join(cliBridgeDir(p), "config.json")
}

func validWindowsSID(sid string) bool {
	sid = strings.TrimSpace(sid)
	if !strings.HasPrefix(sid, "S-1-5-21-") || len(sid) > 128 {
		return false
	}
	_, err := syscall.StringToSid(sid)
	return err == nil
}

func protectCLIBridgeWithSID(p paths, serviceSID, userSID string) error {
	dir := cliBridgeDir(p)
	if _, err := os.Stat(dir); os.IsNotExist(err) {
		return nil
	}
	if err := denyReparse(dir); err != nil {
		return err
	}
	sddl := "D:P(A;OICI;FA;;;SY)(A;OICI;FA;;;BA)"
	if serviceSID != "" {
		sddl += "(A;OICI;0x1200a9;;;" + serviceSID + ")"
	}
	if validWindowsSID(userSID) {
		sddl += "(A;OICI;0x1200a9;;;" + userSID + ")"
	}
	if err := applyPathDACL(dir, sddl); err != nil {
		return err
	}
	cfgPath := cliBridgeFile(p)
	if _, err := os.Stat(cfgPath); err == nil {
		if err := denyReparse(cfgPath); err != nil {
			return err
		}
		if err := applyPathDACL(cfgPath, sddl); err != nil {
			return err
		}
	}
	return nil
}

func protectCLIBridge(p paths, serviceSID string) error {
	raw, err := os.ReadFile(cliBridgeFile(p))
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	var cfg installerCLIBridgeConfig
	if json.Unmarshal(raw, &cfg) != nil {
		return nil
	}
	return protectCLIBridgeWithSID(p, serviceSID, cfg.UserSID)
}

func desktopUserFromToken(token syscall.Token) (sidText string, username string, ok bool) {
	tu, err := token.GetTokenUser()
	if err != nil || tu == nil || tu.User.Sid == nil {
		return "", "", false
	}
	sidStr, err := tu.User.Sid.String()
	if err != nil || !validWindowsSID(sidStr) {
		return "", "", false
	}
	acct, dom, _, err := tu.User.Sid.LookupAccount("")
	name := acct
	if err == nil && dom != "" {
		name = dom + `\` + acct
	}
	return sidStr, name, true
}

func desktopUserFromActiveConsoleSession() (sidText string, username string, ok bool) {
	sessionID, _, _ := kernel.NewProc("WTSGetActiveConsoleSessionId").Call()
	if uint32(sessionID) == 0xFFFFFFFF || uint32(sessionID) == 0 {
		return "", "", false
	}
	wtsapi := syscall.NewLazyDLL("wtsapi32.dll")
	var token syscall.Token
	r, _, _ := wtsapi.NewProc("WTSQueryUserToken").Call(sessionID, uintptr(unsafe.Pointer(&token)))
	if r == 0 {
		return "", "", false
	}
	defer token.Close()
	return desktopUserFromToken(token)
}

func desktopUserFromExplorer() (sidText string, username string, ok bool) {
	user := syscall.NewLazyDLL("user32.dll")
	hwnd, _, _ := user.NewProc("GetShellWindow").Call()
	if hwnd == 0 {
		return desktopUserFromActiveConsoleSession()
	}
	var pid uint32
	user.NewProc("GetWindowThreadProcessId").Call(hwnd, uintptr(unsafe.Pointer(&pid)))
	if pid == 0 {
		return desktopUserFromActiveConsoleSession()
	}
	proc, _, _ := kernel.NewProc("OpenProcess").Call(0x1000, 0, uintptr(pid))
	if proc == 0 {
		return desktopUserFromActiveConsoleSession()
	}
	defer syscall.CloseHandle(syscall.Handle(proc))
	var token syscall.Token
	r, _, _ := advapi.NewProc("OpenProcessToken").Call(proc, syscall.TOKEN_QUERY, uintptr(unsafe.Pointer(&token)))
	if r == 0 {
		return desktopUserFromActiveConsoleSession()
	}
	defer token.Close()
	return desktopUserFromToken(token)
}

// Automatically initializes the local desktop CLI bridge on interactive installs
// so Antigravity/Claude work out of the box without Windows service passwords,
// while preserving explicit user disablement across updates.
func ensureDesktopCLIBridge(p paths, serviceSID string) error {
	cfgPath := cliBridgeFile(p)
	if _, err := os.Stat(cfgPath); err == nil {
		return protectCLIBridge(p, serviceSID)
	}
	userSID, username, ok := desktopUserFromExplorer()
	if !ok {
		return nil
	}
	var key [32]byte
	if _, err := rand.Read(key[:]); err != nil {
		return err
	}
	cfg := installerCLIBridgeConfig{
		Enabled:  true,
		Secret:   hex.EncodeToString(key[:]),
		UserSID:  userSID,
		Username: username,
	}
	raw, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(cliBridgeDir(p), 0700); err != nil {
		return err
	}
	if err := os.WriteFile(cfgPath, raw, 0600); err != nil {
		return err
	}
	return protectCLIBridgeWithSID(p, serviceSID, userSID)
}

func configureCLIBridge(p paths, userSID, username string) error {
	if err := checkOwned(p); err != nil {
		return err
	}
	userSID = strings.TrimSpace(userSID)
	username = strings.TrimSpace(username)
	cfgPath := cliBridgeFile(p)
	if raw, err := os.ReadFile(cfgPath); err == nil {
		var cur installerCLIBridgeConfig
		if json.Unmarshal(raw, &cur) == nil && cur.Enabled {
			note := "로컬 AI CLI 연결(Antigravity · Claude Code)이 현재 켜져 있습니다.\n\n" +
				"Windows 비밀번호나 서비스 계정 변경 없이 현재 로그인된 계정의 agy / claude CLI를 OnTechChat 서버와 연결하고 있습니다.\n\n" +
				"연결을 해제할까요?"
			if message(note, 0x124) == 6 {
				cur.Enabled = false
				cur.Secret = ""
				if b, e := json.MarshalIndent(cur, "", "  "); e == nil {
					_ = os.WriteFile(cfgPath, b, 0600)
				}
				message("로컬 AI CLI 연결을 해제했습니다.", 0x40)
			}
			return nil
		}
	}
	if !validWindowsSID(userSID) {
		return errors.New("트레이 아이콘에서 실행해 현재 Windows 사용자 계정을 확인하세요.")
	}
	note := "Windows 비밀번호나 서비스 계정 변경 없이, 현재 로그인된 Windows 계정(" + username + ")의 Antigravity(agy)·Claude Code CLI를 OnTechChat 서버와 안전하게 연결합니다.\n\n" +
		"- 서버는 기본 LocalService 계정을 그대로 유지합니다.\n" +
		"- 개인 폴더 권한이나 인증 파일을 복사·변경하지 않습니다.\n" +
		"- PC에 트레이가 실행 중일 때 자동으로 연결됩니다.\n\n" +
		"로컬 AI CLI 연결을 켤까요?"
	if message(note, 0x24) != 6 {
		return nil
	}
	var key [32]byte
	if _, err := rand.Read(key[:]); err != nil {
		return err
	}
	cfg := installerCLIBridgeConfig{
		Enabled:  true,
		Secret:   hex.EncodeToString(key[:]),
		UserSID:  userSID,
		Username: username,
	}
	raw, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(cliBridgeDir(p), 0700); err != nil {
		return err
	}
	if err := os.WriteFile(cfgPath, raw, 0600); err != nil {
		return err
	}
	sid, err := sharedCodexServiceSID()
	if err != nil {
		return err
	}
	if err := protectCLIBridgeWithSID(p, sid, userSID); err != nil {
		return err
	}
	message("로컬 AI CLI 연결을 켰습니다.\n\n몇 초 안에 트레이가 서버에 자동 연결됩니다.\n웹/앱의 「서버 설정 → AI 대화」에서 '설정 확인'과 '실제 모델 테스트'를 눌러 확인하세요.", 0x40)
	return nil
}
