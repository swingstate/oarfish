package main

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/argon2"
)

// The administration mode at the root side (ADR 0014 S3, TR1b-1).
//
// The broker keeps a root-owned verifier of the password, an Argon2id PHC
// string. admin.open checks a password against it and hands out a grant: 256
// random bits, of which only the SHA-256 and the deadline are stored, as one
// small file per grant in the grants directory (a RuntimeDirectory= that
// outlives the broker, because the broker exits when idle). Every changing
// operation carries its grant and the broker checks the file. The helper reads
// the same files before `activate`, with its own code.
//
// What this protects, and what not, is said in ADR 0014 S3: it does not protect
// against a service that has captured the password.

const (
	grantLifetime = 15 * time.Minute // from the password, not extended by use (S3 item 4); the default
	// The other lifetimes a request may ask for (ADR 0014 A15): 5 to 60 whole
	// minutes, or exactly the longest time a session can live.
	minGrantMinutes     = 5
	maxGrantMinutes     = 60
	sessionGrantMinutes = 12 * 60
	maxGrants           = 8 // the session maximum (S3 item 3)
	bootWindow          = 180 * time.Second

	limiterFreeFails = 4           // the 5th consecutive wrong password is the first one that waits
	limiterBase      = time.Second // 1 s from the 5th, doubling
	limiterMax       = time.Minute // up to 1 minute
	limiterFile      = "limiter"   // in the grants directory; not a grant
	verifierFile     = "verifier"  // in the state directory
	maxVerifierBytes = 512         // a PHC string of the fixed parameters is about 100 bytes
	tmpPrefix        = ".tmp-"     // a file that is being written; never a grant
	saltLen          = 16
	keyLen           = 32

	// The open window bounds the Argon2id work of admin.open and admin.change,
	// whatever the outcome. It is apart from the limiter of wrong passwords.
	openMax    = 6            // hash computations per openWindow
	openWindow = time.Minute  // sliding, in CLOCK_BOOTTIME
	openFile   = "openwindow" // in the grants directory; not a grant
	// A change needs room for its own two hashes and for the two of the
	// change-back the service sends when it cannot store its account (ADR 0014
	// TP6, A5). The two of the change-back are not taken in advance.
	changeHashes = 2
	changeRoom   = 2 * changeHashes
	maxOpen      = 1024 // bytes; openMax boot times are about 100
)

// kdfParams are the Argon2id parameters. The production values are those of
// S3 (about 19 MiB, about 0.45 s on the reference device). A verifier with
// other parameters is not accepted: the parameters are not read from the file
// to size an allocation.
type kdfParams struct {
	memKiB  uint32
	iters   uint32
	threads uint8
}

var productionKDF = kdfParams{memKiB: 19456, iters: 2, threads: 1}

func (k kdfParams) prefix() string {
	return fmt.Sprintf("$argon2id$v=%d$m=%d,t=%d,p=%d$", argon2.Version, k.memKiB, k.iters, k.threads)
}

// hash returns the PHC string of password with a fresh salt.
func (k kdfParams) hash(r io.Reader, password string) (string, error) {
	salt := make([]byte, saltLen)
	if _, err := io.ReadFull(r, salt); err != nil {
		return "", err
	}
	key := argon2.IDKey([]byte(password), salt, k.iters, k.memKiB, k.threads, keyLen)
	enc := base64.RawStdEncoding
	return k.prefix() + enc.EncodeToString(salt) + "$" + enc.EncodeToString(key), nil
}

var errBadVerifier = errors.New("the verifier is not usable")

// verify checks password against a PHC string in constant time. A string that
// is not exactly of the form hash() makes (also other parameters) is an error.
func (k kdfParams) verify(phc, password string) (bool, error) {
	rest, ok := strings.CutPrefix(phc, k.prefix())
	if !ok {
		return false, errBadVerifier
	}
	saltB64, keyB64, ok := strings.Cut(rest, "$")
	if !ok {
		return false, errBadVerifier
	}
	enc := base64.RawStdEncoding.Strict()
	salt, err1 := enc.DecodeString(saltB64)
	want, err2 := enc.DecodeString(keyB64)
	if err1 != nil || err2 != nil || len(salt) != saltLen || len(want) != keyLen {
		return false, errBadVerifier
	}
	got := argon2.IDKey([]byte(password), salt, k.iters, k.memKiB, k.threads, keyLen)
	return subtle.ConstantTimeCompare(got, want) == 1, nil
}

// admin holds the paths and the seams of the administration mode. mu
// serializes every operation that changes the grants, the limiter or the
// verifier, and with it the hashing: one hash at a time, so the raised memory
// limit is needed for one.
type admin struct {
	grantsDir string
	stateDir  string
	boot      func() (time.Duration, error)
	kdf       kdfParams
	rand      io.Reader
	release   func() // returns the hash memory to the system; nil in tests
	openMax   int

	mu sync.Mutex
	// A change that ran with changeRoom free places leaves a marker until
	// reserveUntil (boot time): within it one admin.change, the change-back,
	// needs changeHashes places only. It names no password. In memory is
	// enough: the broker does not exit while the change's slots are in the
	// window, which is as long as the marker lives. Guarded by mu.
	reserveUntil time.Duration
}

func newAdmin(o options) *admin {
	return &admin{grantsDir: o.grantsDir, stateDir: o.stateDir, boot: o.boot, kdf: o.kdf, rand: o.random, release: o.release, openMax: o.openMax}
}

func grantName(grant string) string {
	sum := sha256.Sum256([]byte(grant))
	return hex.EncodeToString(sum[:])
}

// grantTag is the first 8 hexadecimal digits of the grant's hash: what the
// operations record keeps (S10) and the service's audit can match.
func grantTag(grant string) string {
	if grant == "" {
		return "-"
	}
	return grantName(grant)[:8]
}

func seconds(d time.Duration) int64 { return int64(d / time.Second) }

// ---- grants ------------------------------------------------------------------

// readDeadline reads the one decimal number of a grant file. Anything else is
// an error and the file counts as expired.
func readDeadline(path string) (int64, error) {
	fi, err := os.Lstat(path)
	if err != nil {
		return 0, err
	}
	if !fi.Mode().IsRegular() || fi.Size() > 32 {
		return 0, errors.New("not a grant file")
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return 0, err
	}
	return parseDeadline(b)
}

func parseDeadline(b []byte) (int64, error) {
	s, ok := strings.CutSuffix(string(b), "\n")
	if !ok || s == "" || len(s) > 12 || (len(s) > 1 && s[0] == '0') {
		return 0, errors.New("bad deadline")
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return 0, errors.New("bad deadline")
		}
	}
	return strconv.ParseInt(s, 10, 64)
}

// check reports whether grant is a live grant now: a file named by its hash
// whose deadline is in the future. Every changing operation calls it.
func (a *admin) check(grant string) (live bool, err error) {
	if !validGrant(grant) {
		return false, nil
	}
	now, err := a.boot()
	if err != nil {
		return false, err
	}
	deadline, err := readDeadline(filepath.Join(a.grantsDir, grantName(grant)))
	if err != nil {
		return false, nil
	}
	return seconds(now) < deadline, nil
}

func isGrantName(n string) bool { return len(n) == grantHexLen && isLowerHex(n) }

// liveGrants prunes the expired and unreadable grant files and returns how many
// live ones remain. Called with a.mu held.
func (a *admin) liveGrants(now time.Duration) (int, error) {
	entries, err := os.ReadDir(a.grantsDir)
	if err != nil {
		return 0, err
	}
	live := 0
	for _, e := range entries {
		n := e.Name()
		switch {
		case isGrantName(n):
			p := filepath.Join(a.grantsDir, n)
			if d, err := readDeadline(p); err == nil && seconds(now) < d {
				live++
			} else {
				os.Remove(p)
			}
		case strings.HasPrefix(n, tmpPrefix):
			os.Remove(filepath.Join(a.grantsDir, n)) // left by a broker that died while writing
		}
	}
	return live, nil
}

// removeGrants deletes every grant file (admin.close_all, admin.change).
func (a *admin) removeGrants() error {
	entries, err := os.ReadDir(a.grantsDir)
	if err != nil {
		return err
	}
	var first error
	for _, e := range entries {
		if n := e.Name(); isGrantName(n) || strings.HasPrefix(n, tmpPrefix) {
			if err := os.Remove(filepath.Join(a.grantsDir, n)); err != nil && !errors.Is(err, os.ErrNotExist) && first == nil {
				first = err
			}
		}
	}
	return first
}

// writePublishPW writes the credentials of a publish operation to the
// memory-backed grants directory (ADR 0030 V6, like a share password of ADR
// 0020 N-6, D-C183, PUB2): root only, a tmpfs, so a reboot leaves nothing on
// disk. Line 1 is the password of the extra login, line 2 (when present) the
// one-time code of a confirmation. The worker reads the file by the fixed
// rule of the correlation id and removes it; the broker removes it after a
// failed start and sweeps stale files before every operation.
func (a *admin) writePublishPW(cid, password, code string) error {
	data := password
	if code != "" {
		data += "\n" + code
	}
	return writeAtomic(a.grantsDir, publishPWPrefix+cid+publishPWSuffix, []byte(data), true)
}

// removePublishPW removes the password file of a setup; idempotent, so the
// worker and the broker can both call it.
func (a *admin) removePublishPW(cid string) {
	os.Remove(filepath.Join(a.grantsDir, publishPWPrefix+cid+publishPWSuffix))
}

// sweepPublishPW removes stale password files of earlier setups (a broker
// that died between writing the file and the worker's end). A reboot needs no
// sweep: the grants directory is a tmpfs.
func (a *admin) sweepPublishPW() {
	ents, err := os.ReadDir(a.grantsDir)
	if err != nil {
		return
	}
	for _, e := range ents {
		n := e.Name()
		if strings.HasPrefix(n, publishPWPrefix) && strings.HasSuffix(n, publishPWSuffix) {
			os.Remove(filepath.Join(a.grantsDir, n))
		}
	}
}

// writeAtomic writes data to dir/name through a file of the same directory and
// a rename, so a reader sees the old file or the whole new one.
func writeAtomic(dir, name string, data []byte, sync bool) error {
	var rnd [6]byte
	if _, err := rand.Read(rnd[:]); err != nil {
		return err
	}
	tmp := filepath.Join(dir, tmpPrefix+hex.EncodeToString(rnd[:]))
	f, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	if _, err := f.Write(data); err != nil {
		f.Close()
		os.Remove(tmp)
		return err
	}
	if sync {
		if err := f.Sync(); err != nil {
			f.Close()
			os.Remove(tmp)
			return err
		}
	}
	if err := f.Close(); err != nil {
		os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, filepath.Join(dir, name)); err != nil {
		os.Remove(tmp)
		return err
	}
	if sync {
		if d, err := os.Open(dir); err == nil {
			d.Sync()
			d.Close()
		}
	}
	return nil
}

// newGrant makes and stores a grant. Called with a.mu held.
func (a *admin) newGrant(now, lifetime time.Duration) (grant string, expiresInS int, c code) {
	live, err := a.liveGrants(now)
	if err != nil {
		return "", 0, codeInternal
	}
	if live >= maxGrants {
		return "", 0, codeTooManyGrants
	}
	var raw [grantHexLen / 2]byte
	if _, err := io.ReadFull(a.rand, raw[:]); err != nil {
		return "", 0, codeInternal
	}
	grant = hex.EncodeToString(raw[:])
	deadline := seconds(now + lifetime)
	if err := writeAtomic(a.grantsDir, grantName(grant), []byte(strconv.FormatInt(deadline, 10)+"\n"), false); err != nil {
		return "", 0, codeInternal
	}
	return grant, int(deadline - seconds(now)), ""
}

// ---- the limiter -------------------------------------------------------------

// The limiter state is two numbers in a file of the grants directory, so it
// survives the broker's exit: the consecutive wrong passwords and the boot time
// (in milliseconds) before which no password is tried. From the 5th wrong
// password in a row the wait is 1 s and doubles up to 1 minute (S3).

func limiterDelay(fails int) time.Duration {
	if fails <= limiterFreeFails {
		return 0
	}
	d := limiterBase
	for i := limiterFreeFails + 1; i < fails && d < limiterMax; i++ {
		d *= 2
	}
	return min(d, limiterMax)
}

func (a *admin) readLimiter() (fails int, until time.Duration) {
	b, err := os.ReadFile(filepath.Join(a.grantsDir, limiterFile))
	if err != nil || len(b) > 64 {
		return 0, 0
	}
	f, u, ok := strings.Cut(strings.TrimSuffix(string(b), "\n"), " ")
	if !ok {
		return 0, 0
	}
	nf, err1 := strconv.Atoi(f)
	nu, err2 := strconv.ParseInt(u, 10, 64)
	if err1 != nil || err2 != nil || nf < 0 || nu < 0 {
		return 0, 0
	}
	return nf, time.Duration(nu) * time.Millisecond
}

func (a *admin) writeLimiter(fails int, until time.Duration) error {
	return writeAtomic(a.grantsDir, limiterFile, []byte(fmt.Sprintf("%d %d\n", fails, until.Milliseconds())), false)
}

// limited returns the seconds to wait (at least 1) when a password may not be
// tried now.
func (a *admin) limited(now time.Duration) (wait int, limited bool) {
	_, until := a.readLimiter()
	if now >= until {
		return 0, false
	}
	return max(int((until-now+time.Second-1)/time.Second), 1), true
}

func (a *admin) failure(now time.Duration) {
	fails, _ := a.readLimiter()
	fails++
	until := time.Duration(0)
	if d := limiterDelay(fails); d > 0 {
		until = now + d
	}
	a.writeLimiter(fails, until)
}

func (a *admin) success() { os.Remove(filepath.Join(a.grantsDir, limiterFile)) }

// ---- the open window ---------------------------------------------------------

// The window is one line of boot times in nanoseconds, one per hash
// computation, in a file of the grants directory, so it survives the broker's
// exit like the limiter does.

// openSlots returns the boot times that are still inside the window.
func (a *admin) openSlots(now time.Duration) []time.Duration {
	b, err := os.ReadFile(filepath.Join(a.grantsDir, openFile))
	if err != nil || len(b) > maxOpen {
		return nil
	}
	var live []time.Duration
	for _, f := range strings.Fields(string(b)) {
		n, err := strconv.ParseInt(f, 10, 64)
		if t := time.Duration(n); err == nil && n >= 0 && t <= now && now-t < openWindow {
			live = append(live, t)
		}
	}
	return live
}

// takeOpenSlots records n hash computations. Called with a.mu held, before the
// computation.
func (a *admin) takeOpenSlots(now time.Duration, n int) error {
	var line []byte
	slots := a.openSlots(now)
	for range n {
		slots = append(slots, now)
	}
	for _, t := range slots {
		line = append(strconv.AppendInt(line, int64(t), 10), ' ')
	}
	line[len(line)-1] = '\n'
	return writeAtomic(a.grantsDir, openFile, line, false)
}

// openLeft is how long the window still holds a slot (zero when it is empty).
// It needs no lock: the file is replaced by a rename.
func (a *admin) openLeft() time.Duration {
	now, err := a.boot()
	if err != nil {
		return 0
	}
	var left time.Duration
	for _, t := range a.openSlots(now) {
		left = max(left, t+openWindow-now)
	}
	return left
}

// ---- the verifier ------------------------------------------------------------

func (a *admin) verifierPath() string { return filepath.Join(a.stateDir, verifierFile) }

// enrolled reports whether a verifier file exists. A path that exists but is
// not a regular file is an error: nothing is enrolled over it.
func (a *admin) enrolled() (bool, error) {
	fi, err := os.Lstat(a.verifierPath())
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil || !fi.Mode().IsRegular() {
		return false, errBadVerifier
	}
	return true, nil
}

func (a *admin) readVerifier() (string, error) {
	fi, err := os.Lstat(a.verifierPath())
	if err != nil || !fi.Mode().IsRegular() || fi.Size() > maxVerifierBytes || fi.Mode().Perm()&0o077 != 0 {
		return "", errBadVerifier
	}
	b, err := os.ReadFile(a.verifierPath())
	if err != nil {
		return "", errBadVerifier
	}
	return strings.TrimSuffix(string(b), "\n"), nil
}

func (a *admin) hashed(password string) (string, error) {
	defer a.giveBack()
	return a.kdf.hash(a.rand, password)
}

func (a *admin) verified(phc, password string) (bool, error) {
	defer a.giveBack()
	return a.kdf.verify(phc, password)
}

func (a *admin) giveBack() {
	if a.release != nil {
		a.release()
	}
}

// ---- the operations ----------------------------------------------------------

// adminOp runs one of the five admin operations. The policy has been asked.
func (b *broker) adminOp(req request) (a answer, tag string) {
	ad := b.admin
	ad.mu.Lock()
	defer ad.mu.Unlock()
	now, err := ad.boot()
	if err != nil {
		return answer{Code: codeInternal}, "-"
	}
	switch req.Op {
	case opAdminEnroll:
		return ad.enroll(req), "-"
	case opAdminOpen:
		return ad.open(now, req)
	case opAdminClose:
		os.Remove(filepath.Join(ad.grantsDir, grantName(req.Grant)))
		return answer{Code: codeSuccess}, grantTag(req.Grant)
	case opAdminCloseAll:
		if err := ad.removeGrants(); err != nil {
			return answer{Code: codeInternal}, "-"
		}
		return answer{Code: codeSuccess}, "-"
	case opAdminChange:
		return ad.change(now, req), "-"
	}
	return answer{Code: codeInternal}, "-"
}

// enroll writes the verifier when there is none (first setup, or the first
// password entry on a device that already has an account). The service has
// checked the password against its own account first; the broker trusts the
// service of that moment (S3, stated).
func (a *admin) enroll(req request) answer {
	if have, err := a.enrolled(); err != nil {
		return answer{Code: codeInternal}
	} else if have {
		return answer{Code: codeAlreadyEnrolled}
	}
	phc, err := a.hashed(req.Password)
	if err != nil {
		return answer{Code: codeInternal}
	}
	if err := writeAtomic(a.stateDir, verifierFile, []byte(phc+"\n"), true); err != nil {
		return answer{Code: codeInternal}
	}
	return answer{Code: codeSuccess}
}

// checkPassword is the part of admin.open and admin.change that is the same:
// the verifier must exist, the limiter must allow a try, the open window must
// have room free places, and the password must match. It returns the answer
// when the operation ends here.
func (a *admin) checkPassword(now time.Duration, password string, room int) (answer, bool) {
	have, err := a.enrolled()
	if err != nil {
		return answer{Code: codeInternal}, false
	}
	if !have {
		return answer{Code: codeNotEnrolled}, false
	}
	if wait, limited := a.limited(now); limited {
		return answer{Code: codeRateLimited, RetryAfterS: wait}, false
	}
	phc, err := a.readVerifier()
	if err != nil {
		return answer{Code: codeInternal}, false
	}
	if len(a.openSlots(now))+room > a.openMax {
		return answer{Code: codeOpenRateLimited}, false
	}
	// A slot that cannot be recorded is not used: no hash without a count.
	if err := a.takeOpenSlots(now, 1); err != nil {
		return answer{Code: codeInternal}, false
	}
	ok, err := a.verified(phc, password)
	if err != nil {
		return answer{Code: codeInternal}, false
	}
	if !ok {
		a.failure(now)
		return answer{Code: codeWrongPassword}, false
	}
	a.success()
	return answer{}, true
}

func (a *admin) open(now time.Duration, req request) (answer, string) {
	if ans, ok := a.checkPassword(now, req.Password, 1); !ok {
		return ans, "-"
	}
	lifetime := grantLifetime
	if req.Minutes != 0 {
		lifetime = time.Duration(req.Minutes) * time.Minute
	}
	grant, expires, c := a.newGrant(now, lifetime)
	if c != "" {
		return answer{Code: c}, "-"
	}
	return answer{Code: codeSuccess, Grant: grant, ExpiresInS: expires}, grantTag(grant)
}

// change replaces the verifier and deletes every grant (S3: a password change
// ends the mode everywhere). The grants go first: if writing the verifier fails
// the old password still works and the person opens the mode again.
//
// It needs changeRoom free places in the open window, or changeHashes while the
// marker of an earlier change is there. The marker is used once, by the first
// change that needs it and reaches the password check.
func (a *admin) change(now time.Duration, req request) answer {
	room := changeRoom
	reserved := a.openMax-len(a.openSlots(now)) < changeRoom && now < a.reserveUntil
	if reserved {
		room = changeHashes
	}
	ans, ok := a.checkPassword(now, req.Password, room)
	if reserved && (ok || ans.Code == codeWrongPassword) {
		a.reserveUntil = 0
	}
	if !ok {
		return ans
	}
	if err := a.takeOpenSlots(now, 1); err != nil {
		return answer{Code: codeInternal}
	}
	phc, err := a.hashed(req.NewPassword)
	if err != nil {
		return answer{Code: codeInternal}
	}
	if err := a.removeGrants(); err != nil {
		return answer{Code: codeInternal}
	}
	if err := writeAtomic(a.stateDir, verifierFile, []byte(phc+"\n"), true); err != nil {
		return answer{Code: codeInternal}
	}
	if !reserved {
		a.reserveUntil = now + openWindow
	}
	return answer{Code: codeSuccess}
}
