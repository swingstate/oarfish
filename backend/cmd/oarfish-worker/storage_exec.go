package main

// The one place where the storage classes run a program of the system.

import (
	"context"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"time"
)

// productionStorage is the system of the device.
func productionStorage() storageHost {
	return storageHost{updateDir: updateDir, run: runStorage, claim: claimDevice, hold: holdDevice, nvme: nvmeHealthPage,
		wait: time.Sleep, chown: os.Lchown}
}

// runStorage runs a program of the system with the fixed environment and a
// fixed text as input. Only its standard output is kept, bounded.
func runStorage(ctx context.Context, program string, args []string, stdin string) ([]byte, int, error) {
	cmd := exec.CommandContext(ctx, program, args...)
	cmd.Env = programEnv
	cmd.Dir = "/"
	cmd.Stdin = strings.NewReader(stdin)
	out := &boundedOutput{max: maxProgramOutput}
	cmd.Stdout = out
	cmd.Cancel = func() error { return cmd.Process.Signal(syscall.SIGTERM) }
	cmd.WaitDelay = 5 * time.Second
	err := cmd.Run()
	if cmd.ProcessState == nil {
		return out.data, -1, err
	}
	return out.data, cmd.ProcessState.ExitCode(), nil
}
