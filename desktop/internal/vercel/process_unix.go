//go:build unix

package vercel

import (
	"context"
	"os/exec"
	"syscall"
)

func command(path string, args []string) *exec.Cmd {
	cmd := exec.Command(path, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	return cmd
}

func execute(ctx context.Context, cmd *exec.Cmd) error {
	if e := cmd.Start(); e != nil {
		return e
	}
	return waitTree(ctx, cmd, func() { syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) })
}
