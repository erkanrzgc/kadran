package toolrun

import (
	"context"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"unsafe"
)

var kernel = syscall.NewLazyDLL("kernel32.dll")
var systemDirectory = kernel.NewProc("GetSystemDirectoryW")
var createJob = kernel.NewProc("CreateJobObjectW")
var assignJob = kernel.NewProc("AssignProcessToJobObject")
var terminateJob = kernel.NewProc("TerminateJobObject")
var resumeProcess = syscall.NewLazyDLL("ntdll.dll").NewProc("NtResumeProcess")

const createSuspended = 4

// detached, iş nesnesine bağlanmayacak komut: askıda başlatılmaz.
func detached(ctx context.Context, path string, args []string) *exec.Cmd {
	cmd := command(ctx, path, args)
	if cmd != nil {
		cmd.SysProcAttr.CreationFlags &^= createSuspended
	}
	return cmd
}

func command(ctx context.Context, path string, args []string) *exec.Cmd {
	const createNoWindow = 0x08000000
	attr := &syscall.SysProcAttr{HideWindow: true, CreationFlags: createNoWindow | createSuspended}
	cmd := exec.CommandContext(ctx, path, args...)
	if strings.EqualFold(filepath.Ext(path), ".cmd") {
		var buf [32768]uint16
		n, _, _ := systemDirectory.Call(uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
		if n == 0 || n >= uintptr(len(buf)) || strings.ContainsAny(path, "%\"\r\n") {
			return nil
		}
		shell := filepath.Join(syscall.UTF16ToString(buf[:n]), "cmd.exe")
		cmd = exec.CommandContext(ctx, shell)
		// /d AutoRun'ı, /v:off gecikmeli genişletmeyi kapatır. Yol tırnaklı,
		// argümanları çağıran paket sabit tutar veya süzer.
		attr.CmdLine = `cmd.exe /d /v:off /s /c ""` + path + `" ` + strings.Join(args, " ") + `"`
	}
	cmd.SysProcAttr = attr
	return cmd
}

// İlk komut çalışmadan süreç işe bağlanır. Böylece cmd'nin başlattığı
// node da aynı işin içinde kalır ve iptalde birlikte sonlandırılır.
func execute(ctx context.Context, cmd *exec.Cmd) error {
	job, _, _ := createJob.Call(0, 0)
	if job == 0 {
		return errStart
	}
	defer func() { _ = syscall.CloseHandle(syscall.Handle(job)) }()
	if e := cmd.Start(); e != nil {
		return e
	}
	kill := func() {
		if ok, _, _ := terminateJob.Call(job, 1); ok == 0 {
			_ = cmd.Process.Kill()
		}
	}
	if !attach(job, uint32(cmd.Process.Pid)) {
		kill()
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		return errStart
	}
	return waitTree(ctx, cmd, kill)
}

func attach(job uintptr, pid uint32) bool {
	const rights = 0x100 | 0x800 | 1 // SET_QUOTA, SUSPEND_RESUME, TERMINATE
	p, e := syscall.OpenProcess(rights, false, pid)
	if e != nil {
		return false
	}
	defer func() { _ = syscall.CloseHandle(p) }()
	ok, _, _ := assignJob.Call(job, uintptr(p))
	if ok == 0 || resumeProcess.Find() != nil {
		return false
	}
	status, _, _ := resumeProcess.Call(uintptr(p))
	return status == 0
}
