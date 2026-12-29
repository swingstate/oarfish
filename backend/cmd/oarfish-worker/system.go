package main

// The one place where the class packages runs a program of the system.

import (
	"context"
	"io"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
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
		env, sys := engineIdentity(uid, gid)
		// Only the answer: a warning beside it would not parse.
		out, said := &boundedOutput{max: maxProgramOutput}, &boundedOutput{max: maxProgramOutput}
		code, err := start(ctx, path, args, env, engineHome, sys, nil, out, said)
		if code != 0 || err != nil {
			logEngineFailure(os.Stderr, args, code, said.data)
		}
		return out.data, code, err
	}
}

// runStdout is runSystem without what the program says beside its answer.
func runStdout(ctx context.Context, path string, args []string) ([]byte, int, error) {
	return runProgram(ctx, path, args, programEnv, "/", nil, false)
}

func runProgram(ctx context.Context, path string, args, env []string, dir string, sys *syscall.SysProcAttr, withErrors bool) ([]byte, int, error) {
	out := &boundedOutput{max: maxProgramOutput}
	var said io.Writer
	if withErrors {
		said = out
	}
	code, err := start(ctx, path, args, env, dir, sys, nil, out, said)
	return out.data, code, err
}

func start(ctx context.Context, path string, args, env []string, dir string, sys *syscall.SysProcAttr, in io.Reader, out, said io.Writer) (int, error) {
	cmd := exec.CommandContext(ctx, path, args...)
	cmd.Env, cmd.Dir, cmd.SysProcAttr = env, dir, sys
	cmd.Stdin, cmd.Stdout, cmd.Stderr = in, out, said
	cmd.Cancel = func() error { return cmd.Process.Signal(syscall.SIGTERM) }
	cmd.WaitDelay = time.Minute
	err := cmd.Run()
	if cmd.ProcessState == nil {
		return -1, err
	}
	return cmd.ProcessState.ExitCode(), err
}

// tailAsUser runs the engine as its user and answers the end of both its
// outputs: a container's own error output comes out of the engine's.
func tailAsUser(uid, gid uint32) engineLogs {
	return func(ctx context.Context, path string, args []string) ([]byte, bool, int, error) {
		env, sys := engineIdentity(uid, gid)
		return runTail(ctx, path, args, env, engineHome, sys)
	}
}

// tailAsRoot is the same for the root engine Docker.
func tailAsRoot(ctx context.Context, path string, args []string) ([]byte, bool, int, error) {
	return runTail(ctx, path, args, programEnv, "/", nil)
}

func runTail(ctx context.Context, path string, args, env []string, dir string, sys *syscall.SysProcAttr) ([]byte, bool, int, error) {
	out := &tailOutput{max: maxLogRead}
	// One writer for both, so the program writes them into one pipe in order.
	code, err := start(ctx, path, args, env, dir, sys, nil, out, out)
	data, cut := out.end()
	return data, cut, code, err
}

// tailOutput keeps the last max bytes that are written to it.
type tailOutput struct {
	max  int
	data []byte
	cut  bool
}

func (t *tailOutput) Write(p []byte) (int, error) {
	t.data = append(t.data, p...)
	if len(t.data) > 2*t.max {
		t.data = append(t.data[:0], t.data[len(t.data)-t.max:]...)
		t.cut = true
	}
	return len(p), nil
}

func (t *tailOutput) end() ([]byte, bool) {
	if len(t.data) > t.max {
		return t.data[len(t.data)-t.max:], true
	}
	return t.data, t.cut
}

// engineIdentity is the environment and the identity of the engine's user.
func engineIdentity(uid, gid uint32) ([]string, *syscall.SysProcAttr) {
	runtime := "/run/user/" + strconv.FormatUint(uint64(uid), 10)
	return append(slices.Clone(programEnv), "HOME="+engineHome, "XDG_RUNTIME_DIR="+runtime, "DBUS_SESSION_BUS_ADDRESS=unix:path="+runtime+"/bus"),
		&syscall.SysProcAttr{Credential: &syscall.Credential{Uid: uid, Gid: gid, Groups: []uint32{}}}
}

// talkAsUser runs the engine as its user with a text on the standard input, and
// keeps what it says apart from its answer.
func talkAsUser(uid, gid uint32) engineTalk {
	return func(ctx context.Context, args []string, input string) ([]byte, []byte, int, error) {
		env, sys := engineIdentity(uid, gid)
		out, said := &boundedOutput{max: maxProgramOutput}, &boundedOutput{max: maxProgramOutput}
		code, err := start(ctx, podmanTool, args, env, engineHome, sys, strings.NewReader(input), out, said)
		return out.data, said.data, code, err
	}
}
