// Package auth is the local access control of ADR 0009: one administrator
// account with an Argon2id password hash (account.go, password.go, policy.go),
// the first-start setup token (setuptoken.go), in-memory sessions
// (session.go), the login lanes (lanes.go) and the device cookie (device.go).
// It knows nothing
// about HTTP; the server package maps its results to requests and responses.
package auth

import (
	"context"
	"crypto/subtle"
	"errors"
	"fmt"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"

	"github.com/swingstate/oarfish/backend/internal/clock"
	"github.com/swingstate/oarfish/backend/internal/securefile"
)

// Errors of the account operations. None of them says whether a user name
// exists.
var (
	ErrSetupRequired      = errors.New("no administrator account exists yet")
	ErrSetupDone          = errors.New("the administrator account exists already")
	ErrInvalidSetupToken  = errors.New("invalid setup token")
	ErrInvalidCredentials = errors.New("invalid user name or password")
	ErrWrongPassword      = errors.New("the current password is wrong")
	ErrUnavailable        = errors.New("the account could not be read or written")
	// ErrSessionEnded means the session made SessionFailuresEnd wrong password
	// checks in a row and has ended (lane L4).
	ErrSessionEnded = errors.New("the session ended after too many wrong passwords")
)

// RateLimitedError means the attempt was refused before any hash was computed.
type RateLimitedError struct{ RetryAfter time.Duration }

func (e *RateLimitedError) Error() string {
	return fmt.Sprintf("rate limited, retry after %s", e.RetryAfter)
}

// Config configures Open.
type Config struct {
	StateDir string
	Clock    clock.Clock // default clock.System()
	Hasher   *Hasher     // default NewHasher(); tests pass cheaper parameters
}

// Manager holds the account state of the running service.
type Manager struct {
	stateDir string
	hasher   *Hasher
	lanes    *lanes
	device   *deviceKey
	sessions *Sessions
	store    *AccountStore
	clock    clock.Clock

	hashOK atomic.Bool // one run on the dummy hash succeeded since the start

	// changeMu serializes password changes, so that the two stores of one change
	// (RootStep, then the account) do not interleave with another's.
	changeMu sync.Mutex

	// mfaMu guards mfa (mfa.go). It may be held while mu is not; never take it
	// while holding mu.
	mfaMu      sync.Mutex
	mfa        mfaState
	mfaProblem string // set at Open, then read only

	mu      sync.Mutex
	account *Account    // nil while setup is required
	setup   *SetupToken // non-nil exactly while account is nil
}

// Open checks the state directory, loads the account and, while none exists,
// creates a new setup token. An unusable state directory or account file is an
// error: the service does not start (ORB-SEC-005, E4).
func Open(cfg Config) (*Manager, error) {
	if cfg.StateDir == "" {
		return nil, errors.New("no state directory: systemd sets STATE_DIRECTORY, or pass -state-dir")
	}
	if err := securefile.CheckWritableDir(cfg.StateDir); err != nil {
		return nil, err
	}
	if cfg.Clock == nil {
		cfg.Clock = clock.System()
	}
	if cfg.Hasher == nil {
		cfg.Hasher = NewHasher()
	}
	store, acc, err := OpenAccountStore(cfg.StateDir)
	if err != nil {
		return nil, err
	}
	dev, err := openDeviceKey(filepath.Join(cfg.StateDir, AuthDirName))
	if err != nil {
		return nil, fmt.Errorf("the device key: %w", err)
	}
	m := &Manager{
		stateDir: cfg.StateDir, hasher: cfg.Hasher, clock: cfg.Clock, store: store, account: acc,
		lanes: newLanes(cfg.Clock), device: dev, sessions: NewSessions(cfg.Clock),
	}
	// An unusable file of the second factor does not stop the service: the
	// sign-in is refused instead (ADR 0024 T6).
	if m.mfa, err = openMFA(cfg.StateDir); err != nil {
		m.mfaProblem = fmt.Sprintf("the file %s of the second factor is unusable (%v); sign-in is refused; to switch the factor off: stop the service, remove the file as root, start the service (docs/AUTH.md)", MFAPath(cfg.StateDir), err)
	}
	if acc == nil {
		// A new account starts without the factor of an old one.
		if err := m.mfa.remove(); err != nil {
			return nil, fmt.Errorf("remove the second factor of an old account: %w", err)
		}
		m.mfaProblem = ""
		if m.setup, err = NewSetupToken(cfg.StateDir); err != nil {
			return nil, fmt.Errorf("create the setup token: %w", err)
		}
	} else if err := RemoveSetupToken(cfg.StateDir); err != nil {
		return nil, fmt.Errorf("remove the stale setup token: %w", err)
	}
	return m, nil
}

// SelfTest runs the hash once on the dummy hash, off the request path, and
// remembers that it worked (ADR 0012 N9, criterion 4). Call it once at start.
func (m *Manager) SelfTest(ctx context.Context) {
	if m.hasher.SelfTest(ctx) {
		m.hashOK.Store(true)
	}
}

// HashReady says that the self-test succeeded since the start.
func (m *Manager) HashReady() bool { return m.hashOK.Load() }

// HashRuns is the number of hashes this process has made.
func (m *Manager) HashRuns() uint64 { return m.hasher.Runs() }

// AccountFileOK reads the account file again and says whether it parses. While
// no account exists there is no file to parse, and the answer is yes only if
// there is still none.
func (m *Manager) AccountFileOK() bool {
	m.mu.Lock()
	acc := m.account
	m.mu.Unlock()
	exists, err := securefile.CheckFile(m.store.path)
	if err != nil {
		return false
	}
	if !exists {
		return acc == nil
	}
	_, err = readAccount(m.store.path)
	return err == nil
}

// Sessions is the session store.
func (m *Manager) Sessions() *Sessions { return m.sessions }

// SetupRequired reports whether no account exists yet.
func (m *Manager) SetupRequired() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.account == nil
}

// SetupTokenPath is where the setup token is written; it is safe to log.
func (m *Manager) SetupTokenPath() string { return SetupTokenPath(m.stateDir) }

func rateLimited(wait time.Duration) error { return &RateLimitedError{RetryAfter: wait} }

// Setup creates the administrator account with the setup token, removes the
// token file and starts a session. The token is checked before anything is
// said about the user name or password.
func (m *Manager) Setup(ctx context.Context, att Attempt, token, username, password string) (string, *Session, error) {
	m.mu.Lock()
	setup := m.setup
	m.mu.Unlock()
	if setup == nil {
		return "", nil, ErrSetupDone
	}
	// L5: per source, no backoff, and the token is compared before any hash.
	if wait := m.lanes.admitSetup(att); wait > 0 {
		return "", nil, rateLimited(wait)
	}
	if !setup.Matches(token) {
		return "", nil, ErrInvalidSetupToken
	}
	if err := ValidateUsername(username); err != nil {
		return "", nil, err
	}
	if err := ValidatePassword(password); err != nil {
		return "", nil, err
	}
	hash, err := m.hasher.Hash(withPriority(ctx, prioSetup), password)
	if err != nil {
		return "", nil, ErrUnavailable
	}
	m.mu.Lock()
	if m.account != nil {
		m.mu.Unlock()
		return "", nil, ErrSetupDone // a parallel setup won
	}
	acc := Account{Username: username, PasswordHash: hash, CreatedAt: m.clock.Now().UTC().Truncate(time.Second)}
	if err := m.store.Save(acc); err != nil {
		m.mu.Unlock()
		return "", nil, ErrUnavailable
	}
	m.account, m.setup = &acc, nil
	m.mu.Unlock()
	_ = setup.Remove() // the token is dead in memory either way
	raw, s, err := m.sessions.Create(username)
	if err != nil {
		return "", nil, ErrUnavailable
	}
	return raw, s, nil
}

// Login checks user name and password and starts a session. A wrong user name
// and a wrong password give the same error after the same amount of work.
func (m *Manager) Login(ctx context.Context, att Attempt, username, password string) (string, *Session, error) {
	m.mu.Lock()
	acc := m.account
	m.mu.Unlock()
	if acc == nil {
		return "", nil, ErrSetupRequired
	}
	device, _ := m.DeviceID(att.Device)
	t, wait := m.lanes.admit(att, device)
	if wait > 0 {
		return "", nil, rateLimited(wait)
	}
	ctx = withPriority(ctx, t.priority())
	if subtle.ConstantTimeCompare([]byte(username), []byte(acc.Username)) != 1 {
		m.hasher.VerifyDummy(ctx, password)
		m.lanes.failure(t)
		return "", nil, ErrInvalidCredentials
	}
	ok, rehash, err := m.hasher.Verify(ctx, acc.PasswordHash, password)
	if err != nil {
		return "", nil, ErrUnavailable
	}
	if !ok {
		m.lanes.failure(t)
		return "", nil, ErrInvalidCredentials
	}
	m.mfaMu.Lock()
	factor, broken := m.mfa.file != nil, m.mfa.broken
	if factor && m.trusts(att.Trust, acc.PasswordHash) {
		factor = false
	}
	m.mfaMu.Unlock()
	if broken {
		return "", nil, ErrUnavailable
	}
	// With the second factor the lane is not reset here: somebody who knows the
	// password must not clear the count of wrong codes with it.
	if !factor {
		m.lanes.success(t)
	}
	if rehash {
		m.rehash(ctx, acc, password)
	}
	if factor {
		token, err := m.newChallenge()
		if err != nil {
			return "", nil, ErrUnavailable
		}
		return "", nil, &MFARequiredError{Challenge: token}
	}
	raw, s, err := m.sessions.Create(acc.Username)
	if err != nil {
		return "", nil, ErrUnavailable
	}
	return raw, s, nil
}

// rehash stores the password again with the current parameters. A failure is
// not an error for the login: the old hash still verifies.
func (m *Manager) rehash(ctx context.Context, old *Account, password string) {
	hash, err := m.hasher.Hash(ctx, password)
	if err != nil {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.account != old {
		return // changed meanwhile
	}
	acc := *old
	acc.PasswordHash = hash
	if m.store.Save(acc) == nil {
		m.account = &acc
	}
}

// RootStep changes the password at the root side, before the account is stored
// (ADR 0014 TP6, A5). When it succeeds it returns how to take that back.
type RootStep func() (undo func() error, err error)

// RootNotRestoredError means that the account could not be stored after the
// root side had changed, and that the root side could not be changed back: the
// two differ now.
type RootNotRestoredError struct{ Err error }

func (e *RootNotRestoredError) Error() string {
	return "the root side keeps the new password and the account the old one: " + e.Err.Error()
}

func (e *RootNotRestoredError) Unwrap() error { return e.Err }

// ChangePassword replaces the password of the signed-in administrator. It
// needs the current password, goes through the lane L4 of its session, replaces
// the device key (every device cookie is void) and ends every other session.
func (m *Manager) ChangePassword(ctx context.Context, s *Session, current, next string) error {
	return m.ChangePasswordWith(ctx, s, current, next, nil)
}

// ChangePasswordWith is ChangePassword with a second store of the password that
// is changed first. root may be nil. Its error is returned as it is and nothing
// of the account has changed then. If the account cannot be stored afterwards,
// the root step is undone.
func (m *Manager) ChangePasswordWith(ctx context.Context, s *Session, current, next string, root RootStep) error {
	return m.changeAccount(ctx, s, current, next, "", root)
}

// changeAccount changes the password and, when username is not empty, the name.
func (m *Manager) changeAccount(ctx context.Context, s *Session, current, next, username string, root RootStep) (err error) {
	m.changeMu.Lock()
	defer m.changeMu.Unlock()
	m.mu.Lock()
	acc := m.account
	m.mu.Unlock()
	if acc == nil {
		return ErrSetupRequired
	}
	if err := ValidatePassword(next); err != nil {
		return err
	}
	if err := m.confirm(ctx, s, acc, current); err != nil {
		return err
	}
	hash, err := m.hasher.Hash(withPriority(ctx, prioSession), next)
	if err != nil {
		return ErrUnavailable
	}
	if root != nil {
		undo, rootErr := root()
		if rootErr != nil {
			return rootErr
		}
		defer func() {
			if err == nil {
				return
			}
			if undoErr := undo(); undoErr != nil {
				err = &RootNotRestoredError{Err: undoErr}
			}
		}()
	}
	if err := m.device.replace(); err != nil {
		return ErrUnavailable
	}
	m.lanes.forgetDevices()
	m.mu.Lock()
	updated := *m.account
	updated.PasswordHash = hash
	if username != "" {
		updated.Username = username
	}
	if err := m.store.Save(updated); err != nil {
		m.mu.Unlock()
		return ErrUnavailable
	}
	m.account = &updated
	m.mu.Unlock()
	m.endChallenges()
	// The new password voids every trust by itself; the file goes too.
	_, _ = m.Untrust("")
	m.sessions.DeleteOthers(s)
	return nil
}

// ConfirmPassword checks the password of the signed-in administrator again,
// for an action that asks for a fresh confirmation (ADR 0010 U9, D-C55). It
// goes through the lane L4 of the session, like the password change, and costs
// a single Argon2id hash, whose memory the hasher returns to the system. It
// changes nothing but the failure count of the session.
func (m *Manager) ConfirmPassword(ctx context.Context, s *Session, current string) error {
	m.mu.Lock()
	acc := m.account
	m.mu.Unlock()
	if acc == nil {
		return ErrSetupRequired
	}
	return m.confirm(ctx, s, acc, current)
}

// Matches says whether password is the account's, without counting anything for
// the session. It is only for telling a wrong password from a root side that no
// longer matches the account, after the root side has refused the password; the
// refusal there is what is limited and counted.
func (m *Manager) Matches(ctx context.Context, password string) (bool, error) {
	m.mu.Lock()
	acc := m.account
	m.mu.Unlock()
	if acc == nil {
		return false, ErrSetupRequired
	}
	ok, _, err := m.hasher.Verify(withPriority(ctx, prioSession), acc.PasswordHash, password)
	if err != nil {
		return false, ErrUnavailable
	}
	return ok, nil
}

// confirm is the password check of L4: refused while the session waits,
// counted per session, and the SessionFailuresEnd-th failure in a row ends it.
func (m *Manager) confirm(ctx context.Context, s *Session, acc *Account, current string) error {
	if wait := m.SessionAllow(s); wait > 0 {
		return rateLimited(wait)
	}
	ok, _, err := m.hasher.Verify(withPriority(ctx, prioSession), acc.PasswordHash, current)
	if err != nil {
		return ErrUnavailable
	}
	if !ok {
		if m.SessionFailed(s) {
			return ErrSessionEnded
		}
		return ErrWrongPassword
	}
	m.SessionOK(s)
	return nil
}

// Logout ends the session of a raw token.
func (m *Manager) Logout(token string) { m.sessions.Delete(token) }

// Username is the administrator's name, or "" while setup is required.
func (m *Manager) Username() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.account == nil {
		return ""
	}
	return m.account.Username
}
