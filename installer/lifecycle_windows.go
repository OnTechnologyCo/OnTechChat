//go:build windows

package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"
)

const (
	processTerminate               = 0x0001
	processQueryLimitedInformation = 0x1000
	processSynchronize             = 0x00100000
	stillActiveExitCode            = 259
	sePrivilegeEnabled             = 0x00000002
	tokenAdjustPrivileges          = 0x0020
	tokenQuery                     = 0x0008
)

type luid struct {
	LowPart  uint32
	HighPart int32
}

type luidAndAttributes struct {
	Luid       luid
	Attributes uint32
}

type tokenPrivileges struct {
	PrivilegeCount uint32
	Privileges     [1]luidAndAttributes
}

var (
	enumCloseMu  sync.Mutex
	enumClosePID uint32
	enumCloseCB  = syscall.NewCallback(func(hwnd, _ uintptr) uintptr {
		var pid uint32
		user := syscall.NewLazyDLL("user32.dll")
		user.NewProc("GetWindowThreadProcessId").Call(hwnd, uintptr(unsafe.Pointer(&pid)))
		if pid == enumClosePID {
			user.NewProc("PostMessageW").Call(hwnd, 0x10, 0, 0)
		}
		return 1
	})
)

// Best-effort SeDebugPrivilege elevation so an administrator installer can
// inspect and stop LocalService / SYSTEM / cross-session owned processes.
func enableDebugPrivilege() {
	proc, _, _ := kernel.NewProc("GetCurrentProcess").Call()
	var tok syscall.Handle
	r, _, _ := advapi.NewProc("OpenProcessToken").Call(proc, tokenAdjustPrivileges|tokenQuery, uintptr(unsafe.Pointer(&tok)))
	if r == 0 {
		return
	}
	defer syscall.CloseHandle(tok)
	var id luid
	name := wide("SeDebugPrivilege")
	r, _, _ = advapi.NewProc("LookupPrivilegeValueW").Call(0, ptr(name), uintptr(unsafe.Pointer(&id)))
	runtime.KeepAlive(name)
	if r == 0 {
		return
	}
	tp := tokenPrivileges{
		PrivilegeCount: 1,
		Privileges:     [1]luidAndAttributes{{Luid: id, Attributes: sePrivilegeEnabled}},
	}
	advapi.NewProc("AdjustTokenPrivileges").Call(uintptr(tok), 0, uintptr(unsafe.Pointer(&tp)), 0, 0, 0)
}

// Match full executable paths inside the verified installation directory; never
// terminate unrelated programs by image name alone.
func ownedRuntimePath(p paths, image string) bool {
	cleanImage := filepath.Clean(strings.TrimSpace(image))
	if cleanImage == "" || cleanImage == "." {
		return false
	}
	for _, candidate := range []string{
		p.exe,
		filepath.Join(p.program, "bin", "OnTechChat.Tray.exe"),
		filepath.Join(p.program, "Maintenance.exe"),
	} {
		if strings.TrimSpace(candidate) != "" && strings.EqualFold(cleanImage, filepath.Clean(candidate)) {
			return true
		}
	}
	if strings.TrimSpace(p.program) != "" {
		root := filepath.Clean(p.program)
		prefix := root
		if !strings.HasSuffix(prefix, string(filepath.Separator)) {
			prefix += string(filepath.Separator)
		}
		if len(cleanImage) > len(prefix) && strings.EqualFold(cleanImage[:len(prefix)], prefix) {
			return true
		}
	}
	return false
}

func processImage(h syscall.Handle) (string, error) {
	b := make([]uint16, 32768)
	n := uint32(len(b))
	ok, _, e := kernel.NewProc("QueryFullProcessImageNameW").Call(uintptr(h), 0, uintptr(unsafe.Pointer(&b[0])), uintptr(unsafe.Pointer(&n)))
	if ok == 0 {
		return "", apiError("QueryFullProcessImageNameW", e)
	}
	return syscall.UTF16ToString(b[:n]), nil
}

func processStillRunning(h syscall.Handle) bool {
	var code uint32
	if err := syscall.GetExitCodeProcess(h, &code); err != nil {
		return false
	}
	return code == stillActiveExitCode
}

func postCloseToProcessWindows(pid uint32) {
	enumCloseMu.Lock()
	enumClosePID = pid
	syscall.NewLazyDLL("user32.dll").NewProc("EnumWindows").Call(enumCloseCB, 0)
	enumCloseMu.Unlock()
}

// Gracefully close the desktop session's tray window first so its notification
// icon is removed cleanly from the Windows taskbar before termination checks.
func requestOwnedTrayClose(p paths) {
	user := syscall.NewLazyDLL("user32.dll")
	cls := wide(trayClass)
	hwnd, _, _ := user.NewProc("FindWindowW").Call(ptr(cls), 0)
	runtime.KeepAlive(cls)
	if hwnd == 0 {
		return
	}
	var pid uint32
	user.NewProc("GetWindowThreadProcessId").Call(hwnd, uintptr(unsafe.Pointer(&pid)))
	if pid == 0 || int(pid) == os.Getpid() {
		return
	}
	h, err := syscall.OpenProcess(processQueryLimitedInformation, false, pid)
	if err != nil {
		return
	}
	image, imgErr := processImage(h)
	syscall.CloseHandle(h)
	if imgErr == nil && ownedRuntimePath(p, image) {
		user.NewProc("PostMessageW").Call(hwnd, 0x10, 0, 0)
	}
}

func stopOwnedProcessesPass(p paths) (stopped int, err error) {
	snapshot, e := syscall.CreateToolhelp32Snapshot(2, 0)
	if e != nil {
		return 0, e
	}
	defer syscall.CloseHandle(snapshot)
	entry := syscall.ProcessEntry32{}
	entry.Size = uint32(unsafe.Sizeof(entry))
	var failures []error
	for e = syscall.Process32First(snapshot, &entry); e == nil; e = syscall.Process32Next(snapshot, &entry) {
		if entry.ProcessID == 0 || entry.ProcessID == 4 || int(entry.ProcessID) == os.Getpid() {
			continue
		}
		hQuery, qErr := syscall.OpenProcess(processQueryLimitedInformation, false, entry.ProcessID)
		if qErr != nil {
			// Skip already-exited or protected system processes that cannot be queried.
			continue
		}
		image, imgErr := processImage(hQuery)
		running := processStillRunning(hQuery)
		syscall.CloseHandle(hQuery)
		if imgErr != nil || !running || !ownedRuntimePath(p, image) {
			continue
		}
		stopped++
		h, openErr := syscall.OpenProcess(processSynchronize|processQueryLimitedInformation|processTerminate, false, entry.ProcessID)
		if errors.Is(openErr, syscall.Errno(87)) {
			continue
		}
		if openErr != nil {
			failures = append(failures, fmt.Errorf("프로세스 %d (%s) 열기 실패: %w", entry.ProcessID, image, openErr))
			continue
		}
		var termErr error
		if processStillRunning(h) {
			postCloseToProcessWindows(entry.ProcessID)
			result, _, _ := kernel.NewProc("WaitForSingleObject").Call(uintptr(h), 1500)
			if result != 0 && processStillRunning(h) {
				if err := syscall.TerminateProcess(h, 0); err != nil && processStillRunning(h) {
					termErr = fmt.Errorf("프로세스 종료 실패 %s: %w", image, err)
				}
				if termErr == nil {
					result, _, waitErr := kernel.NewProc("WaitForSingleObject").Call(uintptr(h), 10000)
					if result != 0 && processStillRunning(h) {
						termErr = fmt.Errorf("종료 대기 실패 %s: %d %v", image, result, waitErr)
					}
				}
			}
		}
		syscall.CloseHandle(h)
		if termErr != nil {
			failures = append(failures, termErr)
		}
	}
	if !errors.Is(e, syscall.ERROR_NO_MORE_FILES) {
		failures = append(failures, e)
	}
	return stopped, errors.Join(failures...)
}

func stopOwnedProcesses(p paths) error {
	enableDebugPrivilege()
	requestOwnedTrayClose(p)
	var lastErr error
	for pass := 0; pass < 5; pass++ {
		stopped, err := stopOwnedProcessesPass(p)
		if err != nil {
			lastErr = err
		} else {
			lastErr = nil
		}
		if stopped == 0 && err == nil {
			return nil
		}
		time.Sleep(150 * time.Millisecond)
	}
	return lastErr
}

// Disable restarts before stopping, including service failure recovery.
func stopInstallationRuntime(p paths) error {
	if e := ownedService(p); e != nil {
		return e
	}
	enableDebugPrivilege()
	requestOwnedTrayClose(p)
	exists, _, _, e := queryService()
	if e != nil {
		return e
	}
	if exists {
		if e = serviceCommand("config", serviceName, "start=", "disabled"); e != nil {
			return e
		}
		_ = serviceCommand("failure", serviceName, "reset=", "0", "actions=", "")
		_ = stopServiceWithTimeout(12 * time.Second) // An unresponsive owned process is terminated below.
	}
	if e = stopOwnedProcesses(p); e != nil {
		return e
	}
	if exists {
		if e = waitState(1, 8*time.Second); e != nil {
			_ = stopOwnedProcesses(p)
			return waitState(1, 10*time.Second)
		}
	}
	return nil
}

func removeTree(path string) (err error) {
	// Preserve the ownership marker if a locked child prevents complete removal.
	marker := filepath.Join(path, "install-record.json")
	record, recordErr := os.ReadFile(marker)
	defer func() {
		if err != nil && recordErr == nil {
			if _, e := os.Stat(path); e == nil {
				err = errors.Join(err, os.WriteFile(marker, record, 0600))
			}
		}
	}()
	if e := denyReparse(path); e != nil {
		return e
	}
	var e error
	for i := 0; i < 20; i++ {
		e = os.RemoveAll(path)
		if e == nil {
			return nil
		}
		time.Sleep(250 * time.Millisecond)
	}
	return fmt.Errorf("남은 폴더 %s: %w", path, e)
}

func renameWithRetry(src, dst string, onRetry func() error) error {
	var err error
	for i := 0; i < 20; i++ {
		err = os.Rename(src, dst)
		if err == nil || errors.Is(err, os.ErrNotExist) {
			return err
		}
		if i == 2 || i == 7 || i == 13 {
			if onRetry != nil {
				_ = onRetry()
			}
		}
		time.Sleep(250 * time.Millisecond)
	}
	return err
}

// The staged tree and previous tree stay on the same volume.
func replaceProgram(stage, destination string) (backup string, err error) {
	return replaceProgramWithRetry(stage, destination, nil)
}

func replaceProgramWithRetry(stage, destination string, onRetry func() error) (backup string, err error) {
	if _, e := os.Stat(destination); e == nil {
		backup, err = os.MkdirTemp(filepath.Dir(destination), "OnTechChat-rollback-")
		if err != nil {
			return "", err
		}
		if err = os.Remove(backup); err != nil {
			return "", err
		}
		if err = renameWithRetry(destination, backup, onRetry); err != nil {
			return "", err
		}
	} else if !os.IsNotExist(e) {
		return "", e
	}
	if err = renameWithRetry(stage, destination, onRetry); err != nil {
		if backup != "" {
			if restore := renameWithRetry(backup, destination, nil); restore != nil {
				return backup, errors.Join(err, fmt.Errorf("복원 실패; 이전 파일 %s: %w", backup, restore))
			}
		}
		return "", err
	}
	return backup, nil
}
