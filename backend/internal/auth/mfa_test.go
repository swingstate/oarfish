package auth

import (
	"context"
	"errors"
	"os"
	"slices"
	"strings"
	"testing"
	"time"
)

// RFC 6238, appendix B, SHA-1 (8 digits there).
func TestTOTPVectors(t *testing.T) {
	secret := []byte("12345678901234567890")
	for at, want := range map[int64]string{59: "94287082", 1111111109: "07081804", 1111111111: "14050471",
		1234567890: "89005924", 2000000000: "69279037", 20000000000: "65353130"} {
		if got := totpCode(secret, at/totpPeriod, 8); got != want {
			t.Errorf("at %d: %s, want %s", at, got, want)
		}
	}
}

func TestOTPAuthURI(t *testing.T) {
	got := otpauthURI([]byte("12345678901234567890"), "admin@pi zero")
	want := "otpauth://totp/Oarfish:admin@pi%20zero?algorithm=SHA1&digits=6&issuer=Oarfish&period=30&secret=GEZDGNBVGY3TQOJQGEZDGNBVGY3TQOJQ"
	if got != want {
		t.Errorf("uri %s", got)
	}
}

// codeAt is the code an app shows now, shifted by steps.
func codeAt(c counted, secret string, steps int64) string {
	raw, _ := base32NoPad.DecodeString(secret)
	return totpCode(raw, c.clock.Now().Unix()/totpPeriod+steps, totpDigits)
}

// enable switches the factor on and moves past the step the enrolment used.
func enable(t *testing.T, c counted, s *Session) (string, []string) {
	t.Helper()
	secret, uri, err := c.m.MFAEnrol(context.Background(), s, sentinelPassword, "pi")
	if err != nil || !strings.Contains(uri, secret) {
		t.Fatalf("enrol: %v %q", err, uri)
	}
	codes, err := c.m.MFAEnable(s, codeAt(c, secret, 0))
	if err != nil || len(codes) != RecoveryCodes {
		t.Fatalf("enable: %v (%d codes)", err, len(codes))
	}
	c.clock.Advance(time.Minute)
	return secret, codes
}

// firstStep signs in with the password and returns the challenge.
func firstStep(t *testing.T, c counted) string {
	t.Helper()
	_, s, err := c.m.Login(context.Background(), Attempt{}, "admin-test", sentinelPassword)
	var need *MFARequiredError
	if !errors.As(err, &need) || s != nil {
		t.Fatalf("password step: %v %v", s, err)
	}
	return need.Challenge
}

func (c counted) code(token, code string) (bool, error) {
	_, _, recovery, err := c.m.LoginCode(context.Background(), Attempt{}, token, code)
	return recovery, err
}

func TestSecondFactorSignIn(t *testing.T) {
	c := newCounted(t)
	s := c.setup(t)
	other := c.login(t)
	secret, recovery := enable(t, c, s)
	if _, _, ok := c.m.Sessions().Lookup(other, false); ok {
		t.Error("another session survived switching on")
	}

	token := firstStep(t, c)
	before := codeAt(c, secret, -1)
	if _, err := c.code(token, "000000x"); !errors.Is(err, ErrWrongCode) {
		t.Errorf("malformed: %v", err)
	}
	if _, err := c.code(token, before); err != nil {
		t.Fatalf("code of the step before: %v", err)
	}
	if _, err := c.code(token, codeAt(c, secret, 0)); !errors.Is(err, ErrChallengeEnded) {
		t.Errorf("challenge used twice: %v", err)
	}
	token = firstStep(t, c)
	if _, err := c.code(token, before); !errors.Is(err, ErrWrongCode) {
		t.Errorf("a time step worked twice: %v", err)
	}
	// A recovery code works once, however it is typed.
	typed := strings.ToUpper(strings.ReplaceAll(recovery[0], "-", " "))
	if used, err := c.code(token, typed); err != nil || !used {
		t.Fatalf("recovery: %v %v", used, err)
	}
	if _, err := c.code(firstStep(t, c), recovery[0]); !errors.Is(err, ErrWrongCode) {
		t.Errorf("recovery code worked twice: %v", err)
	}
	if on, left := c.m.MFAStatus(); !on || left != RecoveryCodes-1 {
		t.Errorf("status %v %d", on, left)
	}
	data, err := os.ReadFile(MFAPath(c.dir))
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range recovery {
		if strings.Contains(string(data), strings.ReplaceAll(r, "-", "")) {
			t.Error("a recovery code is stored in clear text")
		}
	}
	if fi, _ := os.Stat(MFAPath(c.dir)); fi.Mode().Perm() != 0o600 {
		t.Errorf("mode %v", fi.Mode())
	}

	// The factor survives a restart, and so does the record of used steps.
	m := openManager(t, c.dir, NewHasherWithParams(cheap))
	if on, left := m.MFAStatus(); !on || left != RecoveryCodes-1 {
		t.Errorf("after a restart: %v %d", on, left)
	}
}

// A right password does not clear the count of wrong codes, and a challenge
// ends after a few of them.
func TestWrongCodesAreLimited(t *testing.T) {
	c := newCounted(t)
	s := c.setup(t)
	enable(t, c, s)
	var waited bool
	for i := 0; i < 12 && !waited; i++ {
		_, _, err := c.m.Login(context.Background(), Attempt{}, "admin-test", sentinelPassword)
		var need *MFARequiredError
		var limited *RateLimitedError
		if errors.As(err, &limited) {
			waited = true
			break
		}
		if !errors.As(err, &need) {
			t.Fatal(err)
		}
		_, err = c.code(need.Challenge, "abc")
		waited = errors.As(err, &limited)
	}
	if !waited {
		t.Fatal("no backoff after wrong codes")
	}
	c.clock.Advance(time.Hour)
	token := firstStep(t, c)
	for range challengeTries {
		c.clock.Advance(20 * time.Minute / challengeTries / 5)
		c.code(token, "abc")
		c.clock.Advance(20 * time.Second)
	}
	if _, err := c.code(token, "abc"); !errors.Is(err, ErrChallengeEnded) {
		t.Errorf("challenge still open: %v", err)
	}
}

func TestChallengeExpiresAndPasswordChangeEndsIt(t *testing.T) {
	c := newCounted(t)
	s := c.setup(t)
	secret, _ := enable(t, c, s)
	token := firstStep(t, c)
	c.clock.Advance(ChallengeTime)
	if _, err := c.code(token, codeAt(c, secret, 0)); !errors.Is(err, ErrChallengeEnded) {
		t.Errorf("expired: %v", err)
	}
	s = c.signInWithCode(t, secret)
	token = firstStep(t, c)
	if err := c.m.ChangePassword(context.Background(), s, sentinelPassword, sentinelPassword+"-2"); err != nil {
		t.Fatal(err)
	}
	if _, err := c.code(token, codeAt(c, secret, 1)); !errors.Is(err, ErrChallengeEnded) {
		t.Errorf("after a password change: %v", err)
	}
}

func (c counted) signInWithCode(t *testing.T, secret string) *Session {
	t.Helper()
	c.clock.Advance(time.Minute)
	_, s, _, err := c.m.LoginCode(context.Background(), Attempt{}, firstStep(t, c), codeAt(c, secret, 0))
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestNewRecoveryCodesAndSwitchingOff(t *testing.T) {
	c := newCounted(t)
	ctx := context.Background()
	s := c.setup(t)
	secret, first := enable(t, c, s)
	if _, _, err := c.m.MFAEnrol(ctx, s, sentinelPassword, ""); !errors.Is(err, ErrMFAOn) {
		t.Errorf("second enrolment: %v", err)
	}
	if _, _, err := c.m.MFANewRecoveryCodes(ctx, s, "wrong password", codeAt(c, secret, 0)); !errors.Is(err, ErrWrongPassword) {
		t.Errorf("wrong password: %v", err)
	}
	next, _, err := c.m.MFANewRecoveryCodes(ctx, s, sentinelPassword, codeAt(c, secret, 0))
	if err != nil || slices.Contains(next, first[0]) {
		t.Fatalf("new codes: %v", err)
	}
	if _, err := c.m.MFADisable(ctx, s, sentinelPassword, first[1]); !errors.Is(err, ErrWrongCode) {
		t.Errorf("an old recovery code: %v", err)
	}
	// Wrong codes in a session count, also with the right password.
	var last error
	for range SessionFailuresEnd {
		c.clock.Advance(SessionBackoffMax)
		_, last = c.m.MFADisable(ctx, s, sentinelPassword, "abc")
	}
	if !errors.Is(last, ErrSessionEnded) {
		t.Errorf("session still alive after wrong codes: %v", last)
	}
	s = c.signInWithCode(t, secret)
	c.clock.Advance(time.Minute)
	if used, err := c.m.MFADisable(ctx, s, sentinelPassword, next[0]); err != nil || !used {
		t.Fatalf("disable: %v %v", used, err)
	}
	if _, err := os.Stat(MFAPath(c.dir)); !os.IsNotExist(err) {
		t.Error("the file is still there")
	}
	c.login(t)
}

func TestEnrolmentNeedsItsSessionAndTime(t *testing.T) {
	c := newCounted(t)
	s := c.setup(t)
	other := c.session(t, c.login(t))
	secret, _, err := c.m.MFAEnrol(context.Background(), s, sentinelPassword, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.m.MFAEnable(other, codeAt(c, secret, 0)); !errors.Is(err, ErrNoEnrolment) {
		t.Errorf("another session: %v", err)
	}
	c.clock.Advance(EnrolmentTime)
	if _, err := c.m.MFAEnable(s, codeAt(c, secret, 0)); !errors.Is(err, ErrNoEnrolment) {
		t.Errorf("too late: %v", err)
	}
	if on, _ := c.m.MFAStatus(); on {
		t.Error("on without a confirmation")
	}
}

// A file that is present and unusable is never "off"; a new account removes it.
func TestBrokenFileRefusesTheSignIn(t *testing.T) {
	c := newCounted(t)
	c.setup(t)
	if err := os.WriteFile(MFAPath(c.dir), []byte("{}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	m := openManager(t, c.dir, NewHasherWithParams(cheap))
	if m.MFAFileError() == "" {
		t.Error("no message for the log")
	}
	if _, s, err := m.Login(context.Background(), Attempt{}, "admin-test", sentinelPassword); !errors.Is(err, ErrUnavailable) || s != nil {
		t.Fatalf("login: %v %v", s, err)
	}
	if err := os.Remove(AccountPath(c.dir)); err != nil {
		t.Fatal(err)
	}
	openManager(t, c.dir, NewHasherWithParams(cheap))
	if _, err := os.Stat(MFAPath(c.dir)); !os.IsNotExist(err) {
		t.Error("a new account keeps the old factor")
	}
}

func (c counted) login(t *testing.T) string {
	t.Helper()
	c.clock.Advance(time.Minute)
	token, _, err := c.m.Login(context.Background(), Attempt{}, "admin-test", sentinelPassword)
	if err != nil {
		t.Fatal(err)
	}
	return token
}

func (c counted) session(t *testing.T, token string) *Session {
	t.Helper()
	s, _, ok := c.m.Sessions().Lookup(token, false)
	if !ok {
		t.Fatal("no session")
	}
	return s
}
