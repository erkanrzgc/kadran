//go:build unix

package toolrun

import (
	"context"
	"os/exec"
	"syscall"
)

func command(ctx context.Context, path string, args []string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, path, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	return cmd
}

// detached, komutun kendisidir: süreç grubunu öldüren yalnız execute.
func detached(ctx context.Context, path string, args []string) *exec.Cmd {
	return command(ctx, path, args)
}

func execute(ctx context.Context, cmd *exec.Cmd) error {
	if e := cmd.Start(); e != nil {
		return e
	}
	return waitTree(ctx, cmd, func() { _ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) })
}
