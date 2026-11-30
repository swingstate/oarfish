package main

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/swingstate/oarfish/backend/internal/trustkey"
)

const (
	// stageDeadline is the deadline of one stage request (U3), measured on a
	// monotonic clock.
	stageDeadline = 180 * time.Second
	// spaceReserve is the reserve that stays free after a stage (U5, the
	// installer's MIN_FREE_KB).
	spaceReserve = 64 << 20

	stateDirPath = "/var/lib/oarfish-update"
	cacheDirPath = "/var/cache/oarfish"
	// chunk is the buffer size of every copy and hash (U12).
	chunk = 32 << 10
)

// handler answers the requests. Its fields are set once before serving and are
// read only afterwards, so it is safe for concurrent connections. Everything
// the tests replace is a field; productionHandler leaves the seams nil.
type handler struct {
	helperVersion string
	// roots are the embedded roots, floorList and floorSigs the embedded key
	// list and its signatures (ADR 0013 R4, R6); loadTrust adds what is stored.
	roots       trustkey.Roots
	floorList   []byte
	floorSigs   [][]byte
	root        string // /opt/oarfish
	stateDir    string // /var/lib/oarfish-update
	cacheDir    string // /var/cache/oarfish
	grantsDir   string // the broker's grants, read before activate (ADR 0014 S3)
	arch        string
	maxResponse int
	deadline    time.Duration

	uptime    func() (int64, error)          // CLOCK_BOOTTIME seconds
	monotonic func() time.Duration           // deadline clock
	wall      func() time.Time               // display only
	newID     func() (string, error)         // 16 random hexadecimal digits
	freeBytes func(*os.File) (uint64, error) // space of the file system of an open directory
	journal   io.Writer

	// Transactions that run after "accepted" (activate, and a recovery that
	// serve starts). The server does not exit on its idle timer while one runs.
	running atomic.Int32
	wg      sync.WaitGroup

	// The protocol range this helper reports and proves (U15 rule 6); the
	// constants in production.
	protoMin, protoMax int
	// onFailure: this is the recover subcommand started by OnFailure= of the
	// helper service, not by the boot (U15 rule 4, failure handling).
	onFailure bool
	// The hand-over (U15 rule 4 step 2): exit holds the exit status that serve
	// returns once the accept loop has stopped, and stop stops that loop.
	exit atomic.Int32
	stop func()
	// recoveryPending: the start-up recovery could not take the lock; the next
	// request tries again.
	recoveryPending atomic.Bool
	// The SHA-256 of the process's own executable image, read once (D1).
	ownOnce sync.Once
	ownSum  string
	ownErr  error

	// Test seams. They are nil (or false) in production.
	selfImage func() (io.ReadCloser, error) // the executable image of this process
	wrapFS    func(fsops) fsops
	onChunk   func(file string, copied int64) // between two chunks of a copy
	sysrun    func(args []string) ([]byte, error)
	healthGet func(addr, path string) (int, []byte, error)
	lanProbe  *lanProber // the LAN criteria's port and ranges (ADR 0012 N9)
	sleep     func(time.Duration)
	syncTxn   bool // run a transaction inline instead of in a goroutine
}

func newHandler(o options, roots trustkey.Roots, floorList []byte, floorSigs [][]byte) *handler {
	h := &handler{
		helperVersion: o.helperVersion, roots: roots, floorList: floorList, floorSigs: floorSigs,
		root: o.root, stateDir: o.stateDir, cacheDir: o.cacheDir, grantsDir: o.grantsDir, arch: o.arch,
		maxResponse: o.maxResponse, deadline: stageDeadline,
		protoMin: protocolMin, protoMax: protocolMax,
		uptime: bootSeconds, wall: time.Now, newID: randomID, freeBytes: fstatfsFree, journal: o.journal,
	}
	start := time.Now()
	h.monotonic = func() time.Duration { return time.Since(start) }
	return h
}

// randomID returns 16 random lowercase hexadecimal digits.
func randomID() (string, error) {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(b[:]), nil
}

func fstatfsFree(f *os.File) (uint64, error) {
	var st syscall.Statfs_t
	if err := syscall.Fstatfs(int(f.Fd()), &st); err != nil {
		return 0, err
	}
	return uint64(st.Bavail) * uint64(st.Bsize), nil
}

// log writes the journal line of a phase change (U8): exactly
// phase=<name> to=<version> from=<version> cid=<id> result=<code>. Every value
// is a validated version, id or fixed code, so the line holds no path and no
// operating-system error string.
func (h *handler) log(phase, to, from, cid, result string) {
	if h.journal == nil {
		return
	}
	fmt.Fprintf(h.journal, "phase=%s to=%s from=%s cid=%s result=%s\n", phase, to, from, cid, result)
}

// env is what one request works with: read access to both trees, the mutating
// seam, and the handler.
type env struct {
	h     *handler
	opt   *os.Root
	state *os.Root // nil when the state directory does not exist
	fs    fsops
}

// open opens the trees. needState makes a missing state directory an error;
// status works without it.
func (h *handler) open(needState bool) (*env, errorCode) {
	opt, err := os.OpenRoot(h.root)
	if err != nil {
		return nil, codeIOError
	}
	st, err := os.OpenRoot(h.stateDir)
	if err != nil {
		if needState {
			opt.Close()
			return nil, codeIOError
		}
		st = nil
	}
	roots := map[tree]*os.Root{treeOpt: opt}
	if st != nil {
		roots[treeState] = st
	}
	var f fsops = wrapFaults(realFS{roots: roots})
	if h.wrapFS != nil {
		f = h.wrapFS(f)
	}
	return &env{h: h, opt: opt, state: st, fs: f}, ""
}

func (e *env) close() {
	e.opt.Close()
	if e.state != nil {
		e.state.Close()
	}
}

// loadState reads state.json; a missing state directory is a fresh state.
func (e *env) loadState() (*state, error) {
	if e.state == nil {
		return freshState(e.h.helperVersion), nil
	}
	return loadState(e.state, e.h.helperVersion)
}

// lockState takes the shared lock without waiting.
func (h *handler) lockState() (*dirLock, errorCode) {
	l, err := lockDir(h.stateDir)
	switch {
	case err == nil:
		return l, ""
	case err == errLockBusy:
		return nil, codeBusy
	}
	return nil, codeIOError
}

// respond answers one request line.
func (h *handler) respond(line []byte) []byte {
	req, err := decodeRequest(line)
	if err != nil {
		return errorBody(codeBadRequest)
	}
	if h.recoveryPending.Load() {
		h.startupRecovery() // the lock was held when serve started
	}
	var out []byte
	switch req.Op {
	case opStatus:
		out = h.status()
	case opStage:
		out = h.stage(req)
	case opDiscard:
		out = h.discard(req)
	case opActivate:
		out = h.activate(req)
	case opAck:
		out = h.ack(req)
	case opKeyList:
		out = h.keys()
	default:
		return errorBody(codeBadRequest)
	}
	if len(out) > h.maxResponse {
		return errorBody(codeInternal)
	}
	return out
}

// status answers `status`. When a staged release has expired and the lock can
// be taken without waiting, the expiry cleanup runs first (U5, U7 row 4). A
// status request that has no cleanup work never touches the lock.
func (h *handler) status() []byte {
	free, err := freeBytes(h.root)
	if err != nil {
		return errorBody(codeIOError)
	}
	e, code := h.open(false)
	if code != "" {
		return errorBody(code)
	}
	defer e.close()
	st, needs := h.statusState(e)
	resp := statusResponse{
		V: protocolMax, OK: true, ProtocolMin: h.protoMin, ProtocolMax: h.protoMax,
		HelperVersion: h.helperVersion, InstalledVersion: installedVersion(h.root),
		Phase: st.Txn.Phase, PreviousVersion: st.Previous, LastResult: toJSONLast(st.Last),
		NeedsAttention: needs || st.NeedsAttention || st.Txn.Phase == phaseRollbackFailed, FreeBytes: free,
	}
	resp.CooldownVersion, resp.CooldownRemainingS = h.cooldownView(st)
	resp.StagedDiffers = []string{}
	if st.Txn.Phase == phaseStaged {
		resp.StagedVersion = st.Txn.To
		resp.StagedDiffers = append(resp.StagedDiffers, st.Txn.Differs...)
	}
	resp.SocketRestartPending = h.socketRestartPending(st)
	if tr, err := e.loadTrust(); err == nil {
		resp.RootsVersion, resp.KeyListVersion, resp.SetNumber = tr.roots.Version, tr.listVersion(), tr.setNumber
	} else {
		resp.RootsVersion, resp.NeedsAttention = h.roots.Version, true
	}
	return encode(resp)
}

// socketRestartPending reports the flag of D4. It is void when the uptime is
// smaller than the uptime at which it was set: a reboot happened, and the
// socket was created from the new text.
func (h *handler) socketRestartPending(st *state) bool {
	if !st.Txn.SocketRestartPending {
		return false
	}
	now, err := h.uptime()
	return err != nil || now >= st.Txn.SocketRestartSetAtUptimeS
}

// cooldownView reports the version that is refused and the seconds left of the
// longer of the two markers (U6). It is 0 and empty when no marker holds, or
// when the boot clock can not be read.
func (h *handler) cooldownView(st *state) (string, int64) {
	now, err := h.uptime()
	if err != nil {
		return "", 0
	}
	var left int64
	version := ""
	if st.Cool.RefuseVersion != "" && st.Cool.refuse().active(now) {
		left, version = st.Cool.RefuseUntilUptimeS-now, st.Cool.RefuseVersion
	}
	if st.Cool.LastActivateSetAtUptimeS > 0 {
		m := cooldownMarker{SetAtUptimeS: st.Cool.LastActivateSetAtUptimeS, UntilUptimeS: st.Cool.LastActivateUptimeS + cooldownAnyS}
		if m.active(now) && m.UntilUptimeS-now > left {
			left = m.UntilUptimeS - now
		}
	}
	return version, left
}

// statusState reads the state. A file that is not valid is reported as idle
// with needs_attention; nothing is repaired (G6.6).
func (h *handler) statusState(e *env) (*state, bool) {
	st, err := e.loadState()
	if err != nil {
		return freshState(h.helperVersion), true
	}
	if st.Txn.Phase != phaseStaged || e.state == nil {
		return st, false
	}
	now, err := h.uptime()
	if err != nil || !stageExpired(st.Txn.StagedAtUptimeS, now) {
		return st, false
	}
	installed := installedVersion(h.root)
	if installed == "" {
		return st, false
	}
	lk, err := lockDir(h.stateDir)
	if err != nil {
		return st, false // busy or unavailable: the answer shows the staged release
	}
	defer lk.release()
	// Re-read under the lock: another request may have changed it.
	cur, err := e.loadState()
	if err != nil {
		return freshState(h.helperVersion), true
	}
	if cur.Txn.Phase == phaseStaged && stageExpired(cur.Txn.StagedAtUptimeS, now) {
		if e.expireStaged(cur, installed) == "" {
			if again, err := e.loadState(); err == nil {
				return again, false
			}
		}
	}
	return cur, false
}
