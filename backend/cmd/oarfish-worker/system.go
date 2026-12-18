package main

// The one place where the class packages runs a program of the system.

import (
	"context"
	"os/exec"
	"syscall"
	"time"
)

// runSystem runs a program of the system with the fixed environment. Its two
// outputs are kept together and bounded; they are only searched for a few
// facts. At the deadline the program is asked to end and killed a minute later.
func runSystem(ctx context.Context, path string, args []string) ([]byte, int, error) {
	cmd := exec.CommandContext(ctx, path, args...)
	cmd.Env = programEnv
	cmd.Dir = "/"
	out := &boundedOutput{max: maxProgramOutput}
	cmd.Stdout, cmd.Stderr = out, out
	cmd.Cancel = func() error { return cmd.Process.Signal(syscall.SIGTERM) }
	cmd.WaitDelay = time.Minute
	err := cmd.Run()
	if cmd.ProcessState == nil {
		return out.data, -1, err
	}
	return out.data, cmd.ProcessState.ExitCode(), err
}
