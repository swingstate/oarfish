package main

// The one place where the class packages runs a program of the system.

import (
	"context"
	"os/exec"
	"slices"
	"strconv"
	"syscall"
	"time"
)

// runSystem runs a program of the system with the fixed environment. Its two
// outputs are kept together and bounded; they are only searched for a few
// facts. At the deadline the program is asked to end and killed a minute later.
func runSystem(ctx context.Context, path string, args []string) ([]byte, int, error) {
	return runProgram(ctx, path, args, programEnv, "/", nil, true)
}

// runAsUser is runSystem for the engine's user (ADR 0019 C4).
func runAsUser(uid, gid uint32) func(context.Context, string, []string) ([]byte, int, error) {
	return func(ctx context.Context, path string, args []string) ([]byte, int, error) {
		runtime := "/run/user/" + strconv.FormatUint(uint64(uid), 10)
		env := append(slices.Clone(programEnv), "HOME="+engineHome, "XDG_RUNTIME_DIR="+runtime,
			"DBUS_SESSION_BUS_ADDRESS=unix:path="+runtime+"/bus")
		// Only the answer: a warning beside it would not parse.
		return runProgram(ctx, path, args, env, engineHome,
			&syscall.SysProcAttr{Credential: &syscall.Credential{Uid: uid, Gid: gid, Groups: []uint32{}}}, false)
	}
}

// runStdout is runSystem without what the program says beside its answer.
func runStdout(ctx context.Context, path string, args []string) ([]byte, int, error) {
	return runProgram(ctx, path, args, programEnv, "/", nil, false)
}

func runProgram(ctx context.Context, path string, args, env []string, dir string, sys *syscall.SysProcAttr, withErrors bool) ([]byte, int, error) {
	cmd := exec.CommandContext(ctx, path, args...)
	cmd.Env, cmd.Dir, cmd.SysProcAttr = env, dir, sys
	out := &boundedOutput{max: maxProgramOutput}
	cmd.Stdout = out
	if withErrors {
		cmd.Stderr = out
	}
	cmd.Cancel = func() error { return cmd.Process.Signal(syscall.SIGTERM) }
	cmd.WaitDelay = time.Minute
	err := cmd.Run()
	if cmd.ProcessState == nil {
		return out.data, -1, err
	}
	return out.data, cmd.ProcessState.ExitCode(), err
}
