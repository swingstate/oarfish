package auth

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/swingstate/oarfish/backend/internal/securefile"
)

// The second factor of the sign-in (ADR 0024, AUTH2). Everything that reads or
// changes the secret, the recovery codes and the last accepted time step is in
// this file and totp.go, so that a later step can move it to the root side.
const (
	MFAFileName   = "mfa.json"
	mfaSchema     = 1
	maxMFAFileLen = 4 << 10

	// RecoveryCodes is how many codes one set has; each has 80 random bits.
	RecoveryCodes     = 10
	recoveryCodeBytes = 10
	recoveryCodeLen   = 16 // base32 characters

	// EnrolmentTime is how long an unconfirmed enrolment lasts.
	EnrolmentTime = 10 * time.Minute
	// ChallengeTime is how long the second step of a sign-in may take.
	ChallengeTime = 5 * time.Minute
	// challengeTries is how many wrong codes end one challenge; the lanes of
	// the sign-in limit the attempts besides it.
	challengeTries = 5
	maxChallenges  = 8
)

// Errors of the second factor.
var (
	// ErrWrongCode means the code is not valid now, or was used before.
	ErrWrongCode = errors.New("the code is wrong")
	// ErrChallengeEnded means the first step of the sign-in has to be repeated.
	ErrChallengeEnded = errors.New("the sign-in has to start again")
	ErrMFAOn          = errors.New("the second factor is on already")
	ErrMFAOff         = errors.New("the second factor is off")
	ErrNoEnrolment    = errors.New("no enrolment is waiting")
)

// MFARequiredError is the answer to a correct password while the second factor
// is on: no session yet. Challenge is the token of the second step.
type MFARequiredError struct{ Challenge string }

func (e *MFARequiredError) Error() string { return "a one-time code is needed" }

type mfaFile struct {
	SchemaVersion int       `json:"schema_version"`
	Secret        string    `json:"secret"`
	Recovery      []string  `json:"recovery_sha256"`
	LastStep      int64     `json:"last_step"`
	CreatedAt     time.Time `json:"created_at"`
}

type enrolment struct {
	session string // Session.ID
	secret  []byte
	expires time.Time
}

type challenge struct {
	expires time.Time
	tries   int
}

// mfaState is guarded by Manager.mfaMu.
type mfaState struct {
	path       string
	file       *mfaFile // nil: off
	broken     bool     // a file that is present and does not validate
	enrol      *enrolment
	challenges map[[sha256.Size]byte]*challenge
	trusted    []trustEntry // trust.go
}

// MFAPath is the file of the second factor below a state directory.
func MFAPath(stateDir string) string { return filepath.Join(stateDir, AuthDirName, MFAFileName) }

// openMFA loads the file. A file that is present but unusable is remembered as
// broken, never as "off" (ADR 0024 T6).
func openMFA(stateDir string) (mfaState, error) {
	st := mfaState{path: MFAPath(stateDir), challenges: map[[sha256.Size]byte]*challenge{}}
	removeStaleTemps(filepath.Dir(st.path), MFAFileName)
	exists, err := securefile.CheckFile(st.path)
	if err != nil {
		st.broken = true
		return st, err
	}
	if !exists {
		// Without a factor there is nothing a browser could be trusted for.
		return st, st.removeTrust()
	}
	st.trusted = readTrust(trustPath(stateDir))
	if st.file, err = readMFA(st.path); err != nil {
		st.broken = true
		return st, err
	}
	return st, nil
}

func readMFA(path string) (*mfaFile, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxMFAFileLen+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxMFAFileLen {
		return nil, errors.New("file too large")
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	var v mfaFile
	if err := dec.Decode(&v); err != nil || dec.More() {
		return nil, errors.New("not valid JSON")
	}
	if v.SchemaVersion != mfaSchema {
		return nil, errors.New("unknown schema_version")
	}
	if b, err := base32NoPad.DecodeString(v.Secret); err != nil || len(b) != totpSecretBytes {
		return nil, errors.New("invalid secret")
	}
	if len(v.Recovery) > RecoveryCodes {
		return nil, errors.New("too many recovery codes")
	}
	for _, h := range v.Recovery {
		if len(h) != 2*sha256.Size || !lowerHex(h) {
			return nil, errors.New("invalid recovery code")
		}
	}
	return &v, nil
}

func (st *mfaState) save(v mfaFile) error {
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	if err := securefile.WriteAtomic(st.path, append(data, '\n')); err != nil {
		return err
	}
	st.file = &v
	return nil
}

// remove deletes the file and forgets everything about the factor.
func (st *mfaState) remove() error {
	if err := os.Remove(st.path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if err := st.removeTrust(); err != nil {
		return err
	}
	st.file, st.broken, st.enrol = nil, false, nil
	clear(st.challenges)
	return securefile.SyncDir(filepath.Dir(st.path))
}

// newRecoveryCodes returns the codes as a person reads them
// (abcd-efgh-ijkl-mnop) and their hashes.
func newRecoveryCodes() (codes, hashes []string, err error) {
	for range RecoveryCodes {
		b := make([]byte, recoveryCodeBytes)
		if _, err := rand.Read(b); err != nil {
			return nil, nil, err
		}
		c := strings.ToLower(base32NoPad.EncodeToString(b))
		codes = append(codes, c[0:4]+"-"+c[4:8]+"-"+c[8:12]+"-"+c[12:16])
		hashes = append(hashes, recoveryHash(c))
	}
	return codes, hashes, nil
}

func recoveryHash(normal string) string {
	sum := sha256.Sum256([]byte(normal))
	return hex.EncodeToString(sum[:])
}

// normalizeCode drops what a person adds when copying by hand.
func normalizeCode(code string) string {
	return strings.ToLower(strings.NewReplacer(" ", "", "-", "", "\t", "").Replace(code))
}

// useCode checks a one-time code or a recovery code and books its use. recovery
// says which of the two it was. The caller holds mfaMu.
func (m *Manager) useCode(code string) (recovery bool, err error) {
	f := m.mfa.file
	if f == nil {
		return false, ErrMFAOff
	}
	next := *f
	code = normalizeCode(code)
	switch len(code) {
	case totpDigits:
		secret, err := base32NoPad.DecodeString(f.Secret)
		if err != nil {
			return false, ErrUnavailable
		}
		step, ok := totpMatch(secret, code, m.clock.Now(), f.LastStep)
		if !ok {
			return false, ErrWrongCode
		}
		next.LastStep = step
	case recoveryCodeLen:
		h := recoveryHash(code)
		at := -1
		for i, known := range f.Recovery {
			if subtle.ConstantTimeCompare([]byte(known), []byte(h)) == 1 {
				at = i
			}
		}
		if at < 0 {
			return false, ErrWrongCode
		}
		next.Recovery = append(append([]string{}, f.Recovery[:at]...), f.Recovery[at+1:]...)
		recovery = true
	default:
		return false, ErrWrongCode
	}
	// The use is stored before anything is granted: a code never works twice,
	// also over a restart.
	if err := m.mfa.save(next); err != nil {
		return false, ErrUnavailable
	}
	return recovery, nil
}

// newChallenge starts the second step of a sign-in.
func (m *Manager) newChallenge() (string, error) {
	token, err := randomToken(tokenBytes)
	if err != nil {
		return "", err
	}
	now := m.clock.Now()
	m.mfaMu.Lock()
	defer m.mfaMu.Unlock()
	var oldest [sha256.Size]byte
	var at time.Time
	for d, c := range m.mfa.challenges {
		if !now.Before(c.expires) {
			delete(m.mfa.challenges, d)
		} else if at.IsZero() || c.expires.Before(at) {
			oldest, at = d, c.expires
		}
	}
	if len(m.mfa.challenges) >= maxChallenges {
		delete(m.mfa.challenges, oldest)
	}
	m.mfa.challenges[digest(token)] = &challenge{expires: now.Add(ChallengeTime)}
	return token, nil
}

// LoginCode is the second step of a sign-in: the challenge of the first step
// and a one-time or recovery code. It goes through the lanes of the sign-in
// like a password (ADR 0024 T4).
func (m *Manager) LoginCode(ctx context.Context, att Attempt, token, code string) (string, *Session, bool, error) {
	m.mu.Lock()
	acc := m.account
	m.mu.Unlock()
	if acc == nil {
		return "", nil, false, ErrSetupRequired
	}
	d := digest(token)
	m.mfaMu.Lock()
	defer m.mfaMu.Unlock()
	c := m.mfa.challenges[d]
	if c == nil || !m.clock.Now().Before(c.expires) {
		delete(m.mfa.challenges, d)
		return "", nil, false, ErrChallengeEnded
	}
	device, _ := m.DeviceID(att.Device)
	t, wait := m.lanes.admit(att, device)
	if wait > 0 {
		return "", nil, false, rateLimited(wait)
	}
	recovery, err := m.useCode(code)
	if errors.Is(err, ErrWrongCode) {
		m.lanes.failure(t)
		if c.tries++; c.tries >= challengeTries {
			delete(m.mfa.challenges, d)
		}
		return "", nil, false, ErrWrongCode
	}
	if err != nil {
		return "", nil, false, ErrUnavailable
	}
	delete(m.mfa.challenges, d)
	m.lanes.success(t)
	raw, s, err := m.sessions.Create(acc.Username)
	if err != nil {
		return "", nil, false, ErrUnavailable
	}
	return raw, s, recovery, nil
}

// MFAStatus says whether the second factor is on and how many recovery codes
// are left.
func (m *Manager) MFAStatus() (on bool, recoveryLeft int) {
	m.mfaMu.Lock()
	defer m.mfaMu.Unlock()
	if m.mfa.file == nil {
		return m.mfa.broken, 0
	}
	return true, len(m.mfa.file.Recovery)
}

// MFAFileError is why the file of the second factor is unusable, or "".
func (m *Manager) MFAFileError() string { return m.mfaProblem }

// checkPassword is the password check of lane L4 that does not reset the count
// of the session: a code follows, and a right password must not clear the
// count of wrong codes. The caller books the result of the whole step.
func (m *Manager) checkPassword(ctx context.Context, s *Session, password string) error {
	m.mu.Lock()
	acc := m.account
	m.mu.Unlock()
	if acc == nil {
		return ErrSetupRequired
	}
	if wait := m.SessionAllow(s); wait > 0 {
		return rateLimited(wait)
	}
	ok, _, err := m.hasher.Verify(withPriority(ctx, prioSession), acc.PasswordHash, password)
	if err != nil {
		return ErrUnavailable
	}
	if !ok {
		if m.SessionFailed(s) {
			return ErrSessionEnded
		}
		return ErrWrongPassword
	}
	return nil
}

// MFAEnrol starts an enrolment of the session: it needs the password and
// returns the secret, as text and as otpauth URI. Nothing is stored yet.
// hardware is the name of the hardware for the label in the app, or "".
func (m *Manager) MFAEnrol(ctx context.Context, s *Session, password, hardware string) (secret, uri string, err error) {
	if err := m.ConfirmPassword(ctx, s, password); err != nil {
		return "", "", err
	}
	raw, err := newTOTPSecret()
	if err != nil {
		return "", "", ErrUnavailable
	}
	account := s.Username
	if hardware != "" {
		account += "@" + hardware
	}
	m.mfaMu.Lock()
	defer m.mfaMu.Unlock()
	if m.mfa.file != nil || m.mfa.broken {
		return "", "", ErrMFAOn
	}
	m.mfa.enrol = &enrolment{session: s.ID, secret: raw, expires: m.clock.Now().Add(EnrolmentTime)}
	return base32NoPad.EncodeToString(raw), otpauthURI(raw, account), nil
}

// MFAEnable switches the factor on with one valid code of the enrolment,
// returns the recovery codes and ends every other session.
func (m *Manager) MFAEnable(s *Session, code string) ([]string, error) {
	m.mfaMu.Lock()
	defer m.mfaMu.Unlock()
	if m.mfa.file != nil {
		return nil, ErrMFAOn
	}
	e := m.mfa.enrol
	now := m.clock.Now()
	if e == nil || e.session != s.ID || !now.Before(e.expires) {
		return nil, ErrNoEnrolment
	}
	step, ok := totpMatch(e.secret, normalizeCode(code), now, 0)
	if !ok {
		return nil, ErrWrongCode
	}
	codes, hashes, err := newRecoveryCodes()
	if err != nil {
		return nil, ErrUnavailable
	}
	if err := m.mfa.removeTrust(); err != nil {
		return nil, ErrUnavailable
	}
	v := mfaFile{SchemaVersion: mfaSchema, Secret: base32NoPad.EncodeToString(e.secret), Recovery: hashes,
		LastStep: step, CreatedAt: now.UTC().Truncate(time.Second)}
	if err := m.mfa.save(v); err != nil {
		return nil, ErrUnavailable
	}
	m.mfa.enrol = nil
	m.sessions.DeleteOthers(s)
	return codes, nil
}

// confirmFactor asks a session for the password and a code, both counted in
// lane L4, and runs change while the factor is locked.
func (m *Manager) confirmFactor(ctx context.Context, s *Session, password, code string, change func() error) (recovery bool, err error) {
	if err := m.checkPassword(ctx, s, password); err != nil {
		return false, err
	}
	m.mfaMu.Lock()
	defer m.mfaMu.Unlock()
	recovery, err = m.useCode(code)
	if errors.Is(err, ErrWrongCode) {
		if m.SessionFailed(s) {
			return false, ErrSessionEnded
		}
		return false, err
	}
	if err != nil {
		return false, err
	}
	m.SessionOK(s)
	return recovery, change()
}

// MFADisable switches the factor off.
func (m *Manager) MFADisable(ctx context.Context, s *Session, password, code string) (recovery bool, err error) {
	return m.confirmFactor(ctx, s, password, code, func() error {
		if err := m.mfa.remove(); err != nil {
			return ErrUnavailable
		}
		return nil
	})
}

// MFANewRecoveryCodes replaces the set of recovery codes.
func (m *Manager) MFANewRecoveryCodes(ctx context.Context, s *Session, password, code string) (codes []string, recovery bool, err error) {
	recovery, err = m.confirmFactor(ctx, s, password, code, func() error {
		next := *m.mfa.file
		var hashes []string
		var err error
		if codes, hashes, err = newRecoveryCodes(); err != nil {
			return ErrUnavailable
		}
		next.Recovery = hashes
		if err := m.mfa.save(next); err != nil {
			return ErrUnavailable
		}
		return nil
	})
	if err != nil {
		return nil, recovery, err
	}
	return codes, recovery, nil
}

// endChallenges drops every half-done sign-in (a password change).
func (m *Manager) endChallenges() {
	m.mfaMu.Lock()
	defer m.mfaMu.Unlock()
	clear(m.mfa.challenges)
}
