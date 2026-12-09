//go:build windows

package main

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sort"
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

func enablePrivilege(privName string) {
	proc, _, _ := kernel.NewProc("GetCurrentProcess").Call()
	var tok syscall.Handle
	r, _, _ := advapi.NewProc("OpenProcessToken").Call(proc, tokenAdjustPrivileges|tokenQuery, uintptr(unsafe.Pointer(&tok)))
	if r == 0 {
		return
	}
	defer syscall.CloseHandle(tok)
	var id luid
	name := wide(privName)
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

// Best-effort SeDebugPrivilege elevation so an administrator installer can
// inspect and stop LocalService / SYSTEM / cross-session owned processes.
func enableDebugPrivilege() {
	enablePrivilege("SeDebugPrivilege")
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

// Terminate a verified owned PID and its child process tree (never by image name).
func terminateVerifiedPIDTree(pid uint32, h syscall.Handle, image string) error {
	_ = command(systemExe("taskkill.exe"), "/PID", fmt.Sprint(pid), "/T", "/F")
	result, _, _ := kernel.NewProc("WaitForSingleObject").Call(uintptr(h), 3000)
	if result == 0 || !processStillRunning(h) {
		return nil
	}
	if err := syscall.TerminateProcess(h, 0); err != nil && processStillRunning(h) {
		return fmt.Errorf("프로세스 종료 실패 %s (PID %d): %w", image, pid, err)
	}
	result, _, waitErr := kernel.NewProc("WaitForSingleObject").Call(uintptr(h), 10000)
	if result != 0 && processStillRunning(h) {
		return fmt.Errorf("종료 대기 실패 %s (PID %d): %d %v", image, pid, result, waitErr)
	}
	return nil
}

func stopVerifiedPID(p paths, pid uint32) error {
	if pid == 0 || pid == 4 || int(pid) == os.Getpid() {
		return nil
	}
	h, err := syscall.OpenProcess(processSynchronize|processQueryLimitedInformation|processTerminate, false, pid)
	if errors.Is(err, syscall.Errno(87)) {
		return nil
	}
	if err != nil {
		return nil
	}
	defer syscall.CloseHandle(h)
	image, imgErr := processImage(h)
	if imgErr != nil || !processStillRunning(h) || !ownedRuntimePath(p, image) {
		return nil
	}
	return terminateVerifiedPIDTree(pid, h, image)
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
				termErr = terminateVerifiedPIDTree(entry.ProcessID, h, image)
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
	svcPID, _, exists := queryServicePID()
	if exists {
		if e := serviceCommand("config", serviceName, "start=", "disabled"); e != nil {
			return e
		}
		_ = serviceCommand("failure", serviceName, "reset=", "0", "actions=", "")
		_ = stopServiceWithTimeout(10 * time.Second) // An unresponsive owned process is terminated below.
		if currentPID, _, _ := queryServicePID(); currentPID != 0 {
			_ = stopVerifiedPID(p, currentPID)
		} else if svcPID != 0 {
			_ = stopVerifiedPID(p, svcPID)
		}
	}
	if e := stopOwnedProcesses(p); e != nil {
		return e
	}
	if exists {
		if e := waitState(1, 8*time.Second); e != nil {
			if currentPID, _, _ := queryServicePID(); currentPID != 0 {
				_ = stopVerifiedPID(p, currentPID)
			}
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

func renameWithRetry(src, dst string, retries int, onRetry func() error) error {
	var err error
	for i := 0; i < retries; i++ {
		err = os.Rename(src, dst)
		if err == nil || errors.Is(err, os.ErrNotExist) {
			return err
		}
		if (i == 1 || i == 5) && onRetry != nil {
			_ = onRetry()
		}
		time.Sleep(200 * time.Millisecond)
	}
	return err
}

func filesEqual(a, b string) bool {
	ba, ea := os.ReadFile(a)
	if ea != nil {
		return false
	}
	bb, eb := os.ReadFile(b)
	if eb != nil {
		return false
	}
	return bytes.Equal(ba, bb)
}

func collectRelativeFiles(root string) ([]string, error) {
	var files []string
	err := filepath.WalkDir(root, func(path string, d os.DirEntry, e error) error {
		if e != nil {
			return e
		}
		if d.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		files = append(files, rel)
		return nil
	})
	sort.Strings(files)
	return files, err
}

func moveFileOrCopy(src, dst string, onRetry func() error) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0755); err != nil {
		return err
	}
	if err := renameWithRetry(src, dst, 12, onRetry); err == nil {
		return nil
	} else {
		// Fall back to copy+remove if rename hits a transient lock.
		if cErr := copyFile(src, dst); cErr == nil {
			_ = os.Remove(src)
			return nil
		}
		return err
	}
}

// Replace files inside destination when an external handle (e.g. Explorer,
// terminal CWD, icon cache) prevents renaming the top-level directory itself.
func replaceProgramInPlace(stage, destination, backup string, onRetry func() error) error {
	stageFiles, err := collectRelativeFiles(stage)
	if err != nil {
		return err
	}
	destFiles, err := collectRelativeFiles(destination)
	if err != nil {
		return err
	}
	if err = os.MkdirAll(backup, 0755); err != nil {
		return err
	}
	stageSet := map[string]bool{}
	for _, rel := range stageFiles {
		stageSet[strings.ToLower(rel)] = true
	}
	backedUp := make([]string, 0, len(destFiles))
	skippedIdentical := map[string]bool{}
	rollback := func() {
		for _, rel := range backedUp {
			src := filepath.Join(backup, rel)
			dst := filepath.Join(destination, rel)
			_ = os.Remove(dst)
			_ = moveFileOrCopy(src, dst, nil)
		}
	}
	for _, rel := range destFiles {
		src := filepath.Join(destination, rel)
		bak := filepath.Join(backup, rel)
		if err = os.MkdirAll(filepath.Dir(bak), 0755); err != nil {
			rollback()
			return err
		}
		if rErr := renameWithRetry(src, bak, 10, onRetry); rErr != nil {
			// A read-locked non-executable asset (like app.ico) with identical bytes can remain safely.
			if stageSet[strings.ToLower(rel)] && filesEqual(src, filepath.Join(stage, rel)) {
				if cErr := copyFile(src, bak); cErr == nil {
					skippedIdentical[strings.ToLower(rel)] = true
					continue
				}
			}
			rollback()
			return fmt.Errorf("기존 파일 교체 실패 (%s): %w", src, rErr)
		}
		backedUp = append(backedUp, rel)
	}
	placed := make([]string, 0, len(stageFiles))
	for _, rel := range stageFiles {
		if skippedIdentical[strings.ToLower(rel)] {
			continue
		}
		src := filepath.Join(stage, rel)
		dst := filepath.Join(destination, rel)
		if err = moveFileOrCopy(src, dst, onRetry); err != nil {
			for _, pRel := range placed {
				_ = os.Remove(filepath.Join(destination, pRel))
			}
			rollback()
			return fmt.Errorf("새 파일 배치 실패 (%s): %w", dst, err)
		}
		placed = append(placed, rel)
	}
	return nil
}

func restoreProgramBackup(backup, destination string) error {
	if backup == "" {
		return nil
	}
	if e := removeTree(destination); e == nil {
		if e = renameWithRetry(backup, destination, 10, nil); e == nil {
			return nil
		}
	}
	// If destination directory itself is held open, restore backed-up files in place.
	backupFiles, err := collectRelativeFiles(backup)
	if err != nil {
		return fmt.Errorf("이전 파일 복원 실패 %s: %w", backup, err)
	}
	var errs []error
	for _, rel := range backupFiles {
		src := filepath.Join(backup, rel)
		dst := filepath.Join(destination, rel)
		_ = os.Remove(dst)
		if e := moveFileOrCopy(src, dst, nil); e != nil {
			errs = append(errs, fmt.Errorf("%s: %w", dst, e))
		}
	}
	if len(errs) > 0 {
		return fmt.Errorf("이전 파일 복원 실패 %s: %w", backup, errors.Join(errs...))
	}
	_ = removeTree(backup)
	return nil
}

// The staged tree and previous tree stay on the same volume.
func replaceProgram(stage, destination string) (backup string, err error) {
	return replaceProgramWithRetry(stage, destination, nil)
}

func replaceProgramWithRetry(stage, destination string, onRetry func() error) (backup string, err error) {
	if _, e := os.Stat(stage); e != nil {
		return "", e
	}
	if _, e := os.Stat(destination); e == nil {
		backup, err = os.MkdirTemp(filepath.Dir(destination), "OnTechChat-rollback-")
		if err != nil {
			return "", err
		}
		if err = os.Remove(backup); err != nil {
			return "", err
		}
		if err = renameWithRetry(destination, backup, 10, onRetry); err != nil {
			if onRetry != nil {
				_ = onRetry()
			}
			if inPlaceErr := replaceProgramInPlace(stage, destination, backup, onRetry); inPlaceErr != nil {
				_ = os.RemoveAll(backup)
				return "", errors.Join(err, inPlaceErr)
			}
			return backup, nil
		}
	} else if !os.IsNotExist(e) {
		return "", e
	}
	if err = renameWithRetry(stage, destination, 10, onRetry); err != nil {
		if backup != "" {
			if restore := restoreProgramBackup(backup, destination); restore != nil {
				return backup, errors.Join(err, restore)
			}
		}
		return "", err
	}
	return backup, nil
}
