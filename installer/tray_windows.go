//go:build windows

package main

import (
	"bytes"
	"encoding/binary"
	"encoding/xml"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"
	"unicode/utf16"
	"unsafe"
)

const trayRunKey = `HKLM\SOFTWARE\Microsoft\Windows\CurrentVersion\Run`
const trayClass = "OnTechChat.Tray.Window.v1"
const trayAutoStartTaskName = "OnTechChatTrayAutoStart"

type wtsSessionInfoW struct {
	SessionID         uint32
	WinStationNamePtr *uint16
	State             uint32
}

func trayExe(p paths) string { return p.exe }

func xmlEscapeString(s string) string {
	var b bytes.Buffer
	_ = xml.EscapeText(&b, []byte(s))
	return b.String()
}

func buildTrayAutoStartTaskXML(exe, workDir string) []byte {
	doc := fmt.Sprintf(`<?xml version="1.0" encoding="UTF-16"?>
<Task version="1.2" xmlns="http://schemas.microsoft.com/windows/2004/02/mit/task">
  <RegistrationInfo>
    <Description>OnTech Chat Server Tray auto-start for interactive users</Description>
  </RegistrationInfo>
  <Triggers>
    <LogonTrigger>
      <Enabled>true</Enabled>
      <Delay>PT5S</Delay>
    </LogonTrigger>
  </Triggers>
  <Principals>
    <Principal id="Author">
      <GroupId>S-1-5-32-545</GroupId>
      <RunLevel>LeastPrivilege</RunLevel>
    </Principal>
  </Principals>
  <Settings>
    <MultipleInstancesPolicy>IgnoreNew</MultipleInstancesPolicy>
    <DisallowStartIfOnBatteries>false</DisallowStartIfOnBatteries>
    <StopIfGoingOnBatteries>false</StopIfGoingOnBatteries>
    <AllowHardTerminate>false</AllowHardTerminate>
    <StartWhenAvailable>false</StartWhenAvailable>
    <RunOnlyIfNetworkAvailable>false</RunOnlyIfNetworkAvailable>
    <IdleSettings>
      <StopOnIdleEnd>false</StopOnIdleEnd>
      <RestartOnIdle>false</RestartOnIdle>
    </IdleSettings>
    <AllowStartOnDemand>true</AllowStartOnDemand>
    <Enabled>true</Enabled>
    <Hidden>false</Hidden>
    <RunOnlyIfIdle>false</RunOnlyIfIdle>
    <WakeToRun>false</WakeToRun>
    <ExecutionTimeLimit>PT0S</ExecutionTimeLimit>
    <Priority>7</Priority>
  </Settings>
  <Actions Context="Author">
    <Exec>
      <Command>%s</Command>
      <Arguments>--tray --startup --tray-direct</Arguments>
      <WorkingDirectory>%s</WorkingDirectory>
    </Exec>
  </Actions>
</Task>
`, xmlEscapeString(exe), xmlEscapeString(workDir))
	units := utf16.Encode([]rune(strings.ReplaceAll(doc, "\n", "\r\n")))
	out := make([]byte, 2+len(units)*2)
	out[0], out[1] = 0xFF, 0xFE // UTF-16LE BOM
	for i, u := range units {
		binary.LittleEndian.PutUint16(out[2+i*2:], u)
	}
	return out
}

func registerTrayTask(p paths) error {
	f, err := os.CreateTemp("", "ontech-tray-task-*.xml")
	if err != nil {
		return err
	}
	xmlPath := f.Name()
	defer os.Remove(xmlPath)
	if _, err := f.Write(buildTrayAutoStartTaskXML(trayExe(p), p.program)); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return command(systemExe("schtasks.exe"), "/Create", "/F", "/TN", trayAutoStartTaskName, "/XML", xmlPath)
}

func unregisterTrayTask() error {
	cmd := exec.Command(systemExe("schtasks.exe"), "/Delete", "/F", "/TN", trayAutoStartTaskName)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	out, err := cmd.CombinedOutput()
	if err != nil {
		txt := strings.ToLower(string(out))
		if strings.Contains(txt, "cannot find") || strings.Contains(txt, "찾을 수 없") || strings.Contains(txt, "does not exist") {
			return nil
		}
		return fmt.Errorf("트레이 자동 시작 작업 제거 실패: %w", err)
	}
	return nil
}

func runTrayAutoStartTask() error {
	return command(systemExe("schtasks.exe"), "/Run", "/TN", trayAutoStartTaskName)
}

func registerTray(p paths) error {
	value := syscall.EscapeArg(trayExe(p)) + " --tray --startup"
	if e := command(systemExe("reg.exe"), "add", trayRunKey, "/v", "OnTechChatTray", "/t", "REG_SZ", "/d", value, "/f", "/reg:64"); e != nil {
		return e
	}
	got, exists, e := registryReadText(`SOFTWARE\Microsoft\Windows\CurrentVersion\Run`, "OnTechChatTray")
	if e != nil {
		return e
	}
	if !exists || got != value {
		return errors.New("트레이 자동 시작 등록 확인 실패")
	}
	if taskErr := registerTrayTask(p); taskErr != nil {
		fmt.Fprintln(os.Stderr, "트레이 로그온 예약 작업 등록 건너뜀:", taskErr)
	}
	return registerShortcuts(p)
}

func enumerateUserSessionIDs() []uint32 {
	var active []uint32
	var disconnected []uint32
	seen := map[uint32]bool{}
	wtsapi := syscall.NewLazyDLL("wtsapi32.dll")
	var ptrInfo uintptr
	var count uint32
	r, _, _ := wtsapi.NewProc("WTSEnumerateSessionsW").Call(0, 0, 1, uintptr(unsafe.Pointer(&ptrInfo)), uintptr(unsafe.Pointer(&count)))
	if r != 0 && ptrInfo != 0 {
		defer wtsapi.NewProc("WTSFreeMemory").Call(ptrInfo)
		size := unsafe.Sizeof(wtsSessionInfoW{})
		for i := uint32(0); i < count; i++ {
			info := (*wtsSessionInfoW)(unsafe.Pointer(ptrInfo + uintptr(i)*size))
			if info.SessionID == 0 || seen[info.SessionID] {
				continue
			}
			switch info.State {
			case 0: // WTSActive
				seen[info.SessionID] = true
				active = append(active, info.SessionID)
			case 4: // WTSDisconnected (e.g. RDP session still logged in)
				seen[info.SessionID] = true
				disconnected = append(disconnected, info.SessionID)
			}
		}
	}
	consoleID, _, _ := kernel.NewProc("WTSGetActiveConsoleSessionId").Call()
	cid := uint32(consoleID)
	if cid != 0 && cid != 0xFFFFFFFF && !seen[cid] {
		active = append(active, cid)
	}
	return append(active, disconnected...)
}

func launchTrayInUserSession(p paths, sessionID uint32) error {
	wtsapi := syscall.NewLazyDLL("wtsapi32.dll")
	var userToken syscall.Handle
	r, _, e := wtsapi.NewProc("WTSQueryUserToken").Call(uintptr(sessionID), uintptr(unsafe.Pointer(&userToken)))
	if r == 0 {
		return apiError(fmt.Sprintf("WTSQueryUserToken(session=%d)", sessionID), e)
	}
	defer syscall.CloseHandle(userToken)
	var primary syscall.Handle
	r, _, e = advapi.NewProc("DuplicateTokenEx").Call(uintptr(userToken), 0x02000000, 0, 2, 1, uintptr(unsafe.Pointer(&primary)))
	if r == 0 {
		return apiError("DuplicateTokenEx(WTS)", e)
	}
	defer syscall.CloseHandle(primary)
	userenv := syscall.NewLazyDLL("userenv.dll")
	var env uintptr
	r, _, e = userenv.NewProc("CreateEnvironmentBlock").Call(uintptr(unsafe.Pointer(&env)), uintptr(primary), 0)
	if r == 0 {
		return apiError("CreateEnvironmentBlock(WTS)", e)
	}
	defer userenv.NewProc("DestroyEnvironmentBlock").Call(env)
	exe := wide(trayExe(p))
	line, e := syscall.UTF16FromString(syscall.EscapeArg(trayExe(p)) + " --tray --startup --tray-direct")
	if e != nil {
		return e
	}
	desktop := wide(`winsta0\default`)
	workDir := wide(p.program)
	si := syscall.StartupInfo{Desktop: desktop, Flags: 1, ShowWindow: 0}
	si.Cb = uint32(unsafe.Sizeof(si))
	var pi syscall.ProcessInformation
	// Try CREATE_BREAKAWAY_FROM_JOB first so Task Scheduler job cleanup never kills the tray.
	flagsList := []uintptr{0x01000000 | 0x08000400, 0x08000400}
	var lastErr error
	for _, flags := range flagsList {
		r, _, e = advapi.NewProc("CreateProcessAsUserW").Call(
			uintptr(primary),
			ptr(exe),
			uintptr(unsafe.Pointer(&line[0])),
			0, 0, 0,
			flags,
			env,
			ptr(workDir),
			uintptr(unsafe.Pointer(&si)),
			uintptr(unsafe.Pointer(&pi)),
		)
		runtime.KeepAlive(exe)
		runtime.KeepAlive(line)
		runtime.KeepAlive(desktop)
		runtime.KeepAlive(workDir)
		runtime.KeepAlive(si)
		if r != 0 {
			syscall.CloseHandle(pi.Process)
			syscall.CloseHandle(pi.Thread)
			return nil
		}
		lastErr = apiError(fmt.Sprintf("CreateProcessAsUserW(session=%d)", sessionID), e)
	}
	return lastErr
}

// 설치기에서 브라우저나 트레이를 관리자 권한으로 실행하지 않습니다.
// 현재 세션의 Explorer 토큰으로 일반 사용자 트레이를 시작하며,
// Session 0(SYSTEM 자동 업데이트 등)에서는 모든 활성/원격(RDP) 로그인 세션(WTSEnumerateSessionsW)과
// OnTechChatTrayAutoStart 예약 작업으로 트레이를 확실하게 다시 실행합니다.
func launchTrayAsDesktopUser(p paths) error {
	user := syscall.NewLazyDLL("user32.dll")
	hwnd, _, _ := user.NewProc("GetShellWindow").Call()
	if hwnd == 0 {
		return launchTrayInAllUserSessions(p)
	}
	if err := launchTrayViaExplorerToken(p, hwnd); err == nil {
		return nil
	} else {
		// Fallback (e.g. Secondary Logon service disabled): trigger the interactive logon task.
		if taskErr := runTrayAutoStartTask(); taskErr == nil {
			if waitErr := waitForInstalledTray(p); waitErr == nil {
				return nil
			}
		}
		return err
	}
}

func launchTrayViaExplorerToken(p paths, hwnd uintptr) error {
	user := syscall.NewLazyDLL("user32.dll")
	var pid uint32
	user.NewProc("GetWindowThreadProcessId").Call(hwnd, uintptr(unsafe.Pointer(&pid)))
	process, _, e := kernel.NewProc("OpenProcess").Call(0x1000, 0, uintptr(pid))
	if process == 0 {
		return apiError("OpenProcess(Explorer)", e)
	}
	defer syscall.CloseHandle(syscall.Handle(process))
	var token syscall.Handle
	r, _, e := advapi.NewProc("OpenProcessToken").Call(process, 0xa, uintptr(unsafe.Pointer(&token)))
	if r == 0 {
		return apiError("OpenProcessToken", e)
	}
	defer syscall.CloseHandle(token)
	var primary syscall.Handle
	r, _, e = advapi.NewProc("DuplicateTokenEx").Call(uintptr(token), 0xb, 0, 2, 1, uintptr(unsafe.Pointer(&primary)))
	if r == 0 {
		return apiError("DuplicateTokenEx", e)
	}
	defer syscall.CloseHandle(primary)
	userenv := syscall.NewLazyDLL("userenv.dll")
	var env uintptr
	r, _, e = userenv.NewProc("CreateEnvironmentBlock").Call(uintptr(unsafe.Pointer(&env)), uintptr(primary), 0)
	if r == 0 {
		return apiError("CreateEnvironmentBlock", e)
	}
	defer userenv.NewProc("DestroyEnvironmentBlock").Call(env)
	exe := wide(trayExe(p))
	line, e := syscall.UTF16FromString(syscall.EscapeArg(trayExe(p)) + " --tray --startup --tray-direct")
	if e != nil {
		return e
	}
	desktop := wide(`winsta0\default`)
	workDir := wide(p.program)
	si := syscall.StartupInfo{Desktop: desktop, Flags: 1, ShowWindow: 0}
	si.Cb = uint32(unsafe.Sizeof(si))
	var pi syscall.ProcessInformation
	r, _, e = advapi.NewProc("CreateProcessWithTokenW").Call(uintptr(primary), 0, ptr(exe), uintptr(unsafe.Pointer(&line[0])), 0x08000400, env, ptr(workDir), uintptr(unsafe.Pointer(&si)), uintptr(unsafe.Pointer(&pi)))
	runtime.KeepAlive(exe)
	runtime.KeepAlive(line)
	runtime.KeepAlive(desktop)
	runtime.KeepAlive(workDir)
	runtime.KeepAlive(si)
	if r == 0 {
		return apiError("CreateProcessWithTokenW(tray)", e)
	}
	syscall.CloseHandle(pi.Process)
	syscall.CloseHandle(pi.Thread)
	return waitForInstalledTray(p)
}

func launchTrayInAllUserSessions(p paths) error {
	enablePrivilege("SeTcbPrivilege")
	enablePrivilege("SeAssignPrimaryTokenPrivilege")
	enablePrivilege("SeIncreaseQuotaPrivilege")
	sessions := enumerateUserSessionIDs()
	launched := 0
	var errs []string
	for _, sid := range sessions {
		if err := launchTrayInUserSession(p, sid); err != nil {
			errs = append(errs, err.Error())
		} else {
			launched++
		}
	}
	// Also run the interactive logon task as belt-and-suspenders fallback (single-instance mutex deduplicates).
	taskErr := runTrayAutoStartTask()
	if launched > 0 || taskErr == nil {
		return nil
	}
	if len(errs) == 0 {
		return fmt.Errorf("활성 데스크톱 세션이 없습니다 (%v)", taskErr)
	}
	return fmt.Errorf("%s; task=%v", strings.Join(errs, "; "), taskErr)
}

func logTrayLaunchResult(p paths, contextLabel string, err error) {
	logPath := filepath.Join(p.data, "private", "tray-launch.log")
	status := "OK"
	if err != nil {
		status = "ERROR: " + err.Error()
	}
	line := fmt.Sprintf("[%s] %s: %s\r\n", time.Now().Format(time.RFC3339), contextLabel, status)
	f, openErr := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0600)
	if openErr != nil {
		return
	}
	_, _ = f.WriteString(line)
	_ = f.Close()
}
func waitForInstalledTray(p paths) error {
	user := syscall.NewLazyDLL("user32.dll")
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		hwnd, _, _ := user.NewProc("FindWindowW").Call(ptr(wide(trayClass)), 0)
		if hwnd != 0 {
			var pid uint32
			user.NewProc("GetWindowThreadProcessId").Call(hwnd, uintptr(unsafe.Pointer(&pid)))
			h, e := syscall.OpenProcess(0x1000, false, pid)
			if e == nil {
				image, e := processImage(h)
				syscall.CloseHandle(h)
				if e == nil && ownedRuntimePath(p, image) {
					var ready uintptr
					ok, _, _ := user.NewProc("SendMessageTimeoutW").Call(hwnd, 0x8004, 0, 0, 2, 200, uintptr(unsafe.Pointer(&ready)))
					if ok != 0 && ready == 1 {
						return nil
					}
				}
			}
		}
		time.Sleep(100 * time.Millisecond)
	}
	return errors.New("트레이 아이콘이 시작 시간 안에 등록되지 않았습니다")
}
func startTrayWithoutElevation() error {
	p, e := installPaths()
	if e != nil {
		return e
	}
	if isAdmin() {
		return launchTrayAsDesktopUser(p)
	}
	cmd := exec.Command(trayExe(p), "--tray")
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	if e = cmd.Start(); e != nil {
		return e
	}
	return cmd.Process.Release()
}
func unregisterTray() error {
	// 이 제품의 고유 Run 값과 로그온 예약 작업만 제거합니다. 다른 프로그램의 자동 시작은 변경하지 않습니다.
	taskErr := unregisterTrayTask()
	key, err := syscall.UTF16PtrFromString(`SOFTWARE\Microsoft\Windows\CurrentVersion\Run`)
	if err != nil {
		return errors.Join(err, taskErr)
	}
	var h syscall.Handle
	r, _, _ := advapi.NewProc("RegOpenKeyExW").Call(0x80000002, ptr(key), 0, 0x102, uintptr(unsafe.Pointer(&h)))
	if r == 2 {
		return taskErr
	}
	if r != 0 {
		return errors.Join(fmt.Errorf("RegOpenKeyExW: Windows %d", r), taskErr)
	}
	defer syscall.RegCloseKey(h)
	r, _, _ = advapi.NewProc("RegDeleteValueW").Call(uintptr(h), ptr(wide("OnTechChatTray")))
	if r != 0 && r != 2 {
		return errors.Join(fmt.Errorf("RegDeleteValueW: Windows %d", r), taskErr)
	}
	return taskErr
}
