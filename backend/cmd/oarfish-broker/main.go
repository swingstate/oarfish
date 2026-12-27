// Command oarfish-broker is the privilege broker of ADR 0011 (step G7.2, with
// amendments A1, A3 and A4 and decisions D-C87 to D-C89).
//
// It is a root process started by socket activation. It serves exactly six
// requests: status, service.start, service.stop, service.restart,
// system.reboot and system.poweroff. Every argument is checked against the
// closed rules of B2 and B3 before anything runs, and the only program it
// starts is /usr/bin/systemctl with one of the fixed argument shapes of B2.
// There is no generic command, path, verb, option or property argument.
//
// The broker writes no file. It reads only the system user database (once, at
// start) and, for a power operation, the update helper's lock and the member
// `phase` of its state file in /var/lib/oarfish-update (B6, ADR 0010 A19).
//
// It has one subcommand, serve, and no flag. Everything the tests replace is in
// options, which only tests construct; main always runs productionOptions, so
// no test seam is reachable from the command line or the environment.
//
// It is standard library only: it imports no package of this module and no
// third-party module (TestImports).
package main

import (
	"crypto/rand"
	"fmt"
	"io"
	"net"
	"os"
	"os/user"
	"runtime/debug"
	"strconv"
	"sync"
	"time"
)

const (
	// serviceUser is the only user whose connections are served (B4).
	serviceUser = "oarfish"

	// buildID is build_id in status. It is a constant compiled into the
	// binary, changed by hand with the code, and never the release version or
	// the commit: the broker's bytes must not depend on either (D-C80 applied
	// to the broker, D-C89).
	buildID = "broker-6"

	// softMemoryLimit is the Go runtime's soft limit (B8). MemoryMax= of the
	// unit is not enforced where the memory controller is absent (ADR 0010
	// A4), so the program limits itself.
	softMemoryLimit = 40 << 20 // 16 MiB and, for the one Argon2id hash at a time, 24 MiB more (ADR 0014 S3)

	idleExit = 30 * time.Second // B8: exit 30 s after the last connection
	// activeComponents is the link the update helper switches.
	activeComponents = "/opt/oarfish/components/active"
	requestDeadline  = 5 * time.Second   // time to send the request line
	maxConnections   = 4                 // connections served at once; more wait in the backlog
	opDeadline       = 100 * time.Second // B2, A3.3: deadline of each mutating systemctl call
	showDeadline     = 5 * time.Second   // deadline of each show call (A4)
	verifyDelay      = 1 * time.Second   // A3.3: the verification read after start and restart
	rateWindow       = 60 * time.Second  // B4: the window of the rate limit
	rateMax          = 10                // B4: mutating service operations per window
	probeMax         = 4                 // worker.probe per window; each writes two lines of the record
)

const (
	// grantsDir is RuntimeDirectory=oarfish-broker/grants of the unit, kept when
	// the broker exits (RuntimeDirectoryPreserve=yes); stateDir is the root-only
	// directory of the verifier and the record (the installer makes it).
	grantsDir = "/run/oarfish-broker/grants"
	stateDir  = "/var/lib/oarfish-broker"
)

const usage = "usage: oarfish-broker serve"

func main() {
	configureRuntime()
	os.Exit(run(os.Args[1:], os.Stderr, productionOptions()))
}

// configureRuntime sets the soft memory limit before anything allocates.
func configureRuntime() { debug.SetMemoryLimit(softMemoryLimit) }

// options holds everything the tests replace; productionOptions is what runs.
type options struct {
	getenv    func(string) string
	pid       int
	lookupUID func(name string) (uint32, error)
	lookupGID func(name string) (uint32, error) // the group of the same name (the results folder, TR1b-2)
	rootUID   uint32                            // who must own the worker folders: 0
	rootGID   uint32
	peerUID   func(net.Conn) (uint32, error)
	journal   io.Writer
	now       func() time.Time

	systemctlPath  string
	systemdRunPath string
	// hostnameFile is the file of the system's static name (ONB2).
	hostnameFile string
	// runner starts systemctl; nil means runProgram. Only tests set it.
	runner    func(path string, deadline time.Duration, args []string) (runResult, error)
	updateDir string
	policy    func(coreUID uint32) Policy

	grantsDir string                        // the RuntimeDirectory of the grants (S3)
	stateDir  string                        // /var/lib/oarfish-broker: the verifier and the record
	boot      func() (time.Duration, error) // CLOCK_BOOTTIME
	kdf       kdfParams
	random    io.Reader
	release   func() // returns memory after a hash
	recordMax int64
	probeWait time.Duration // how long worker.probe waits for its result
	// controlWait is how long login_start, up, down and logout wait: they
	// read the state, act and, for the login, read again.
	controlWait time.Duration
	// storageTurn is how long a look at the drives waits for the one before.
	storageTurn time.Duration
	sysBlock    string        // /sys/block
	mountinfo   string        // the mount table, for the network shares
	pollEvery   time.Duration // the interval of the polls while it waits

	// The plugin system (G8.2).
	noPluginsPath string // the emergency switch
	// What the broker looks at to close a package operation (G9.2): the
	// vendor's programs and Oarfish's source file.
	vendorPrograms []string
	// enginePrograms: the program of Podman; present after an installation it
	// is Oarfish's (ADR 0019 A1).
	enginePrograms []string
	// dockerPrograms: the program of a Docker Oarfish uses; gone, the use ends.
	dockerPrograms  []string
	ownSourcePath   string
	platform        func() platformFacts // the architecture and the os-release ids
	privateStateDir string               // /var/lib/private: where systemd keeps a dynamic user's state

	idle time.Duration
	// activeLink is the link to the component set; see server.superseded.
	activeLink      string
	watchEvery      time.Duration
	requestDeadline time.Duration
	maxConnections  int
	opDeadline      time.Duration
	showDeadline    time.Duration
	verifyDelay     time.Duration
	rateWindow      time.Duration
	rateMax         int
	probeMax        int
	runMax          int // plugin.run per rateWindow
	openMax         int // hash computations of admin.open and admin.change per openWindow
}

func productionOptions() options {
	return options{
		getenv:          os.Getenv,
		pid:             os.Getpid(),
		lookupUID:       lookupUID,
		lookupGID:       lookupGID,
		peerUID:         peerUID,
		journal:         os.Stderr,
		now:             time.Now,
		systemctlPath:   systemctlPath,
		systemdRunPath:  systemdRunPath,
		hostnameFile:    staticHostnameFile,
		updateDir:       updateDir,
		policy:          newCorePolicy,
		grantsDir:       grantsDir,
		stateDir:        stateDir,
		boot:            bootTime,
		kdf:             productionKDF,
		random:          rand.Reader,
		release:         debug.FreeOSMemory,
		recordMax:       recordMaxSize,
		probeWait:       probeWait,
		controlWait:     controlWait,
		storageTurn:     5 * time.Second,
		sysBlock:        "/sys/block",
		mountinfo:       "/proc/self/mountinfo",
		pollEvery:       pollEvery,
		noPluginsPath:   noPluginsPath,
		vendorPrograms:  []string{tailscaleProgram, tailscaleDaemon},
		enginePrograms:  []string{podmanProgram},
		dockerPrograms:  []string{dockerProgram},
		ownSourcePath:   ownSourcePath,
		platform:        productionPlatform,
		privateStateDir: "/var/lib/private",
		idle:            idleExit,
		activeLink:      activeComponents,
		watchEvery:      2 * time.Second,
		requestDeadline: requestDeadline,
		maxConnections:  maxConnections,
		opDeadline:      opDeadline,
		showDeadline:    showDeadline,
		verifyDelay:     verifyDelay,
		rateWindow:      rateWindow,
		rateMax:         rateMax,
		probeMax:        probeMax,
		runMax:          pluginRunMax,
		openMax:         openMax,
	}
}

// run dispatches the subcommand and returns the exit status: 0 after an idle
// exit, 1 when serve cannot run, 2 for a usage error.
func run(args []string, stderr io.Writer, o options) int {
	if len(args) != 1 || args[0] != "serve" {
		fmt.Fprintln(stderr, usage)
		return 2
	}
	return serve(stderr, o)
}

// serve runs the broker. Every start-up message is fixed and carries no
// environment value and no operating-system error text.
func serve(stderr io.Writer, o options) int {
	ln, err := activatedListener(o.getenv, o.pid)
	if err != nil {
		fmt.Fprintln(stderr, "oarfish-broker: "+err.Error())
		return 1
	}
	defer ln.Close()
	j := &journal{w: o.journal}
	uid, err := o.lookupUID(serviceUser)
	refuseAll := err != nil
	if refuseAll {
		// B4: without the user every connection is closed without an answer.
		j.line("oarfish-broker: the user " + serviceUser + " does not exist; every connection is refused")
	}
	b := newBroker(o, uid, j)
	s := newServer(o, uid, refuseAll, b)
	err = s.serve(ln)
	// The counts of refused requests that no later request has written yet.
	b.recordFailed(request{}, b.rec.flush())
	if err != nil {
		fmt.Fprintln(stderr, "oarfish-broker: the listening socket failed")
		return 1
	}
	return 0
}

// lookupUID looks the user up once at start (B4). With CGO_ENABLED=0 the
// standard library reads /etc/passwd.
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

// lookupGID looks the group of the given name up (the results folder of the
// workers belongs to it).
func lookupGID(name string) (uint32, error) {
	g, err := user.LookupGroup(name)
	if err != nil {
		return 0, err
	}
	id, err := strconv.ParseUint(g.Gid, 10, 32)
	if err != nil {
		return 0, err
	}
	return uint32(id), nil
}

// journal writes whole lines to standard error, which systemd puts into the
// journal. Lines of concurrent connections never interleave.
type journal struct {
	mu sync.Mutex
	w  io.Writer
}

func (j *journal) line(s string) {
	j.mu.Lock()
	defer j.mu.Unlock()
	io.WriteString(j.w, s+"\n")
}
