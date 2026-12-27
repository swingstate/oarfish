package auth

import (
	"context"
	"errors"
	"testing"
	"time"
)

func (c counted) signInTrusted(token string) (*Session, error) {
	c.clock.Advance(time.Minute)
	_, s, err := c.m.Login(context.Background(), Attempt{Trust: token}, "admin-test", sentinelPassword)
	return s, err
}

func TestTrustedBrowser(t *testing.T) {
	c := newCounted(t)
	ctx := context.Background()
	s := c.setup(t)
	secret, _ := enable(t, c, s)
	token, err := c.m.TrustBrowser("Safari · Mac")
	if err != nil {
		t.Fatal(err)
	}
	asked := func(s *Session, err error) bool {
		var need *MFARequiredError
		return s == nil && errors.As(err, &need)
	}
	if s, err := c.signInTrusted(token); err != nil || s == nil {
		t.Fatalf("trusted: %v", err)
	}
	if !asked(c.signInTrusted("")) || !asked(c.signInTrusted(token+"x")) {
		t.Error("no code asked without the cookie")
	}
	// The password is still needed.
	if _, _, err := c.m.Login(ctx, Attempt{Trust: token}, "admin-test", "wrong password"); !errors.Is(err, ErrInvalidCredentials) {
		t.Errorf("wrong password: %v", err)
	}
	// It survives a restart.
	m := openManager(t, c.dir, NewHasherWithParams(cheap))
	if got := m.TrustedBrowsers(token); len(got) != 1 || !got[0].Current || got[0].Client != "Safari · Mac" {
		t.Errorf("after a restart: %+v", got)
	}

	// Removing it.
	if ok, err := c.m.Untrust(c.m.TrustedBrowsers("")[0].ID); !ok || err != nil {
		t.Fatalf("untrust: %v %v", ok, err)
	}
	if !asked(c.signInTrusted(token)) {
		t.Error("still trusted after removal")
	}

	// It ends after TrustTime.
	token, _ = c.m.TrustBrowser("x")
	c.clock.Advance(TrustTime)
	if !asked(c.signInTrusted(token)) {
		t.Error("still trusted after 30 days")
	}

	// A new password ends it.
	token, _ = c.m.TrustBrowser("x")
	s = c.signInWithCode(t, secret)
	if err := c.m.ChangePassword(ctx, s, sentinelPassword, sentinelPassword+"-2"); err != nil {
		t.Fatal(err)
	}
	if len(c.m.TrustedBrowsers(token)) != 0 {
		t.Error("still trusted after a password change")
	}
}

func TestTrustEndsWithTheFactor(t *testing.T) {
	c := newCounted(t)
	s := c.setup(t)
	_, recovery := enable(t, c, s)
	token, _ := c.m.TrustBrowser("x")
	if _, err := c.m.MFADisable(context.Background(), s, sentinelPassword, recovery[0]); err != nil {
		t.Fatal(err)
	}
	if _, err := c.m.TrustBrowser("x"); !errors.Is(err, ErrMFAOff) {
		t.Errorf("trust without a factor: %v", err)
	}
	enable(t, c, s)
	var need *MFARequiredError
	if _, err := c.signInTrusted(token); !errors.As(err, &need) {
		t.Errorf("an old trust counts for a new factor: %v", err)
	}
	for range maxTrustedBrowsers + 2 {
		if _, err := c.m.TrustBrowser("x"); err != nil {
			t.Fatal(err)
		}
	}
	if n := len(c.m.TrustedBrowsers("")); n != maxTrustedBrowsers {
		t.Errorf("%d entries", n)
	}
}
