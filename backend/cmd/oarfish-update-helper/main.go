// Command oarfish-update-helper is the privileged update helper of ADR 0010.
//
// Steps G6.5 and G6.6: the strict request decoder, the peer check, `status`,
// `stage`, `discard`, `activate` and `ack`, the release transaction with its
// health check and rollback, the boot recovery, the state file and the shared
// lock. Step G6.10: the unit lint and the component transaction (the
// replacement of the helper and its units). The component transaction has not
// been run on a device.
//
// The helper has exactly two subcommands. `serve` runs only when started by
// socket activation (U1, U2); `recover` is the boot-time recovery (U7).
//
// It is standard library plus this repository's relverify and trustkey
// packages. Since TR1a it embeds the root keys and a key list as its floor, and
// no release key (ADR 0013 R6, R7). It must not import net/http, os/exec, a third-party module, the
// version package or the service's web, auth, audit, clock, securefile or
// server packages; TestImports checks this against `go list -deps`.
package main

import (
	"fmt"
	"io"
	"net"
	"os"
	"os/user"
	"runtime"
	"runtime/debug"
	"strconv"
	"time"

	"github.com/swingstate/oarfish/backend/internal/trustkey"
)

const (
	// serviceUser is the only user whose connections are served (U2).
	serviceUser = "oarfish"
	// releaseRoot is the tree the helper manages (U5).
	releaseRoot = "/opt/oarfish"

	// helperID is helper_version in status and state.json. It names the
	// highest protocol the helper implements, not a release: the helper's bytes
	// must not depend on the release version or the commit, or every release
	// would differ in oarfish-update-helper and need the installer (D-C80, ADR
	// 0010 A13). TestHelperID keeps it equal to protocolMax.
	helperID = "protocol-3"

	// softMemoryLimit is the Go runtime's soft limit. The unit's MemoryMax=64M
	// is not enforced where the memory controller is absent (A4), so the
	// program limits itself; U12 expects a peak below 16 MB. The limit is
	// set by the program and not by an Environment= line (A4).
	softMemoryLimit = 16 << 20

	idleExit        = 30 * time.Second // U1: exit after 30 s without a connection
	requestDeadline = 5 * time.Second  // U2: time to send the request
	maxConnections  = 4                // U2
)

const usage = "usage: oarfish-update-helper serve|recover"

func main() {
	configureRuntime()
	os.Exit(run(os.Args[1:], os.Stderr, productionOptions()))
}

// configureRuntime sets the soft memory limit before anything allocates.
func configureRuntime() { debug.SetMemoryLimit(softMemoryLimit) }

// options holds everything the tests replace; productionOptions is what runs.
type options struct {
	getenv          func(string) string
	pid             int
	lookupUID       func(name string) (uint32, error)
	peerUID         func(net.Conn) (uint32, error)
	root            string // /opt/oarfish
	stateDir        string // /var/lib/oarfish-update
	cacheDir        string // /var/cache/oarfish
	grantsDir       string // /run/oarfish-broker/grants
	arch            string
	journal         io.Writer
	helperVersion   string
	idle            time.Duration
	requestDeadline time.Duration
	maxConnections  int
	maxResponse     int
}

func productionOptions() options {
	return options{
		getenv:          os.Getenv,
		pid:             os.Getpid(),
		lookupUID:       lookupUID,
		peerUID:         peerUID,
		root:            releaseRoot,
		stateDir:        stateDirPath,
		cacheDir:        cacheDirPath,
		grantsDir:       grantsDirPath,
		arch:            runtime.GOARCH,
		journal:         os.Stderr,
		helperVersion:   helperID,
		idle:            idleExit,
		requestDeadline: requestDeadline,
		maxConnections:  maxConnections,
		maxResponse:     maxResponseBytes,
	}
}

// run dispatches the subcommand and returns the process exit status: 0 on
// success, 1 when serve cannot run, 2 for a usage error, and 75 when serve
// hands over to the helper that components/active names (U15 rule 4).
func run(args []string, stderr io.Writer, o options) int {
	if len(args) != 1 {
		fmt.Fprintln(stderr, usage)
		return 2
	}
	switch args[0] {
	case "recover":
		return recoverMain(stderr, o)
	case "serve":
		return serve(stderr, o)
	default:
		fmt.Fprintln(stderr, usage)
		return 2
	}
}

// serve returns 1 with a fixed message for every start-up failure. The
// messages carry no environment value and no operating-system error text.
func serve(stderr io.Writer, o options) int {
	ln, err := activatedListener(o.getenv, o.pid)
	if err != nil {
		fmt.Fprintln(stderr, "oarfish-update-helper: "+err.Error())
		return 1
	}
	defer ln.Close()
	uid, err := o.lookupUID(serviceUser)
	if err != nil {
		fmt.Fprintln(stderr, "oarfish-update-helper: cannot determine the uid of the service user "+serviceUser)
		return 1
	}
	roots, err := trustkey.EmbeddedRoots()
	if err != nil {
		fmt.Fprintln(stderr, "oarfish-update-helper: the embedded roots are unusable")
		return 1
	}
	var floorSigs [][]byte
	floorList, sigs, ok := trustkey.Floor()
	if ok {
		for _, s := range sigs {
			floorSigs = append(floorSigs, s)
		}
	}
	h := newHandler(o, roots, floorList, floorSigs)
	code, err := serveLoop(h, newServer(o, uid, h), ln)
	if code != 0 {
		return code
	}
	if err != nil {
		fmt.Fprintln(stderr, "oarfish-update-helper: the listening socket failed")
		return 1
	}
	return 0
}

// serveLoop runs the start-up recovery and the accept loop. It returns the exit
// status of a hand-over (75, U15 rule 4 step 2), or 0. A hand-over stops the
// accept loop; when the loop has returned, every connection has been answered
// and closed, and when the transactions have ended the lock is free. The socket
// belongs to systemd and stays, so connections that arrive meanwhile wait for
// the next process.
func serveLoop(h *handler, s *server, ln *net.UnixListener) (int, error) {
	h.stop = func() { ln.Close() }
	h.startupRecovery()
	err := s.serve(ln)
	h.wait() // a transaction that is running is finished before the process ends
	return int(h.exit.Load()), err
}

// recoverMain is the recover subcommand (U7). It needs no socket, no service
// user and no key, and reads one environment variable: recovery verifies no
// release, so unusable embedded roots must not stop it.
func recoverMain(stderr io.Writer, o options) int {
	h := newHandler(o, trustkey.Roots{}, nil, nil)
	// Started by OnFailure= of the helper service, not by the boot: systemd
	// names the failed unit in the environment (assumption, see components.go).
	h.onFailure = o.getenv != nil && o.getenv(monitorUnitVar) == helperUnit
	return h.recoverBoot(stderr)
}

// lookupUID looks the user up once at start (U2). With CGO_ENABLED=0 this
// reads /etc/passwd.
func lookupUID(name string) (uint32, error) {
	u, err := user.Lookup(name)
	if err != nil {
		return 0, err
	}
	id, err := strconv.ParseUint(u.Uid, 10, 32)
	if err != nil {
		return 0, err
	}
	return uint32(id), nil
}
