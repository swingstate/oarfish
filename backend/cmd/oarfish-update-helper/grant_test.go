package main

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// testGrant is a visibly fake grant: 64 lowercase hexadecimal digits.
const testGrant = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"

// storeGrant writes a grant file as the broker does: named by the SHA-256 of
// the grant, holding the deadline in whole seconds of CLOCK_BOOTTIME.
func storeGrant(t *testing.T, dir, grant string, deadline int64) {
	t.Helper()
	sum := sha256.Sum256([]byte(grant))
	name := filepath.Join(dir, hex.EncodeToString(sum[:]))
	if err := os.WriteFile(name, []byte(strconv.FormatInt(deadline, 10)+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
}

func rawGrantFile(t *testing.T, dir, grant, content string) {
	t.Helper()
	sum := sha256.Sum256([]byte(grant))
	if err := os.WriteFile(filepath.Join(dir, hex.EncodeToString(sum[:])), []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func activateWith(version, grant string, proto int) []byte {
	if proto < protocolGrant {
		return []byte(fmt.Sprintf(`{"v":%d,"op":"activate","version":%q,"correlation_id":%q,"components_confirmed":false}`+"\n", proto, version, testCID))
	}
	return []byte(fmt.Sprintf(`{"v":%d,"op":"activate","version":%q,"correlation_id":%q,"components_confirmed":false,"grant":%q}`+"\n", proto, version, testCID, grant))
}

// ADR 0014 S3: the helper checks the broker's grant before `activate`, and
// nothing changes when it is refused: the release stays staged.
func TestActivateNeedsALiveGrant(t *testing.T) {
	const (
		now = 1000 // the uptime newTenv sets
		bad = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	)
	v := newActiveEnv(t)
	storeGrant(t, v.grantsDir, bad, now) // the deadline is now: not live
	storeGrant(t, v.grantsDir, strings.Repeat("c", 64), now+1)
	rawGrantFile(t, v.grantsDir, strings.Repeat("d", 64), "99999999999")     // no newline
	rawGrantFile(t, v.grantsDir, strings.Repeat("e", 64), "-1\n")            // a sign
	rawGrantFile(t, v.grantsDir, strings.Repeat("f", 64), "007\n")           // a leading zero
	rawGrantFile(t, v.grantsDir, strings.Repeat("1", 64), "9999999999999\n") // too long
	for _, line := range map[string][]byte{
		"protocol 1, no grant":     activateWith("1.1.0", "", 1),
		"protocol 2, no grant":     activateWith("1.1.0", "", 2),
		"unknown grant":            activateWith("1.1.0", strings.Repeat("9", 64), 3),
		"grant that ends now":      activateWith("1.1.0", bad, 3),
		"no newline":               activateWith("1.1.0", strings.Repeat("d", 64), 3),
		"a sign":                   activateWith("1.1.0", strings.Repeat("e", 64), 3),
		"a leading zero":           activateWith("1.1.0", strings.Repeat("f", 64), 3),
		"too many digits":          activateWith("1.1.0", strings.Repeat("1", 64), 3),
		"a link instead of a file": nil,
	} {
		if line == nil {
			sum := sha256.Sum256([]byte(strings.Repeat("2", 64)))
			if err := os.Symlink(filepath.Join(v.grantsDir, hex.EncodeToString(func() []byte { s := sha256.Sum256([]byte(testGrant)); return s[:] }())),
				filepath.Join(v.grantsDir, hex.EncodeToString(sum[:]))); err != nil {
				t.Fatal(err)
			}
			line = activateWith("1.1.0", strings.Repeat("2", 64), 3)
		}
		wantError(t, v.request(line), codeAdminRequired)
	}
	if st, ok := v.readState(); !ok || st.Txn.Phase != phaseStaged {
		t.Fatalf("a refused activate changed the state: %+v", st)
	}
	wantOK(t, v.request(activateWith("1.1.0", strings.Repeat("c", 64), 3))) // one second to go: live
}

func TestActivateGrantExpires(t *testing.T) {
	v := newActiveEnv(t)
	storeGrant(t, v.grantsDir, testGrant, 1000+899) // 15 minutes after the password, less a second
	v.uptime.Add(898)                               // now 1898
	if !v.h.grantOK(testGrant) {
		t.Fatal("the grant ended early")
	}
	v.uptime.Add(1) // 1899 = the deadline
	wantError(t, v.request(activateWith("1.1.0", testGrant, 3)), codeAdminRequired)
}

// The request form: from protocol 3 the grant is a member; before it, it is not.
func TestActivateGrantMember(t *testing.T) {
	for _, line := range []string{
		`{"v":3,"op":"activate","version":"1.2.3","correlation_id":"0123456789abcdef","components_confirmed":false}`,
		`{"v":3,"op":"activate","version":"1.2.3","correlation_id":"0123456789abcdef","components_confirmed":false,"grant":"` + strings.Repeat("A", 64) + `"}`,
		`{"v":3,"op":"activate","version":"1.2.3","correlation_id":"0123456789abcdef","components_confirmed":false,"grant":"abc"}`,
		`{"v":3,"op":"activate","version":"1.2.3","correlation_id":"0123456789abcdef","components_confirmed":false,"grant":null}`,
		`{"v":3,"op":"activate","version":"1.2.3","correlation_id":"0123456789abcdef","components_confirmed":false,"grant":"` + testGrant + `","grant":"` + testGrant + `"}`,
		`{"v":2,"op":"activate","version":"1.2.3","correlation_id":"0123456789abcdef","components_confirmed":false,"grant":"` + testGrant + `"}`,
		`{"v":3,"op":"stage","version":"1.2.3","correlation_id":"0123456789abcdef","grant":"` + testGrant + `"}`,
		`{"v":3,"op":"status","grant":"` + testGrant + `"}`,
	} {
		if _, err := decodeRequest([]byte(line)); err == nil {
			t.Errorf("accepted %s", line)
		}
	}
	r, err := decodeRequest([]byte(`{"v":3,"op":"activate","version":"1.2.3","correlation_id":"0123456789abcdef","components_confirmed":true,"grant":"` + testGrant + `"}`))
	if err != nil || r.Grant != testGrant || !r.Confirmed {
		t.Fatalf("%+v %v", r, err)
	}
}

// The grant is a secret of the session: the helper never writes it anywhere.
func TestGrantNotInJournalOrState(t *testing.T) {
	v := newActiveEnv(t)
	wantOK(t, v.request(activateWith("1.1.0", testGrant, 3)))
	wantError(t, v.request(activateWith("1.1.0", strings.Repeat("9", 64), 3)), codeAdminRequired)
	if strings.Contains(v.journal.String(), testGrant) || strings.Contains(v.journal.String(), strings.Repeat("9", 64)) {
		t.Error("the journal holds a grant")
	}
	b, _ := os.ReadFile(filepath.Join(v.stateDir, "state.json"))
	if strings.Contains(string(b), testGrant) {
		t.Error("the state file holds a grant")
	}
}

func FuzzParseGrantDeadline(f *testing.F) {
	for _, s := range []string{"1\n", "0\n", "99999999999\n", "", "\n", "-1\n", "01\n", "1", "1\n\n", "٣\n"} {
		f.Add([]byte(s))
	}
	f.Fuzz(func(t *testing.T, b []byte) {
		n, ok := parseGrantDeadline(b)
		if !ok {
			return
		}
		if n < 0 || strconv.FormatInt(n, 10)+"\n" != string(b) {
			t.Fatalf("%q parsed as %d", b, n)
		}
	})
}
