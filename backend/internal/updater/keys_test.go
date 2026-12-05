package updater

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/swingstate/oarfish/backend/internal/relverify"
)

// The key list on the service side (ADR 0013 R3): fetched from the default
// branch first and from the release, verified against the embedded roots,
// kept for the advisory verification, handed to a helper of protocol 2.

func TestKeysFromTheFloor(t *testing.T) {
	e := newEnv(t, "0.1.0-alpha.6")
	st := e.u.State(e.u.ctx)
	if st.Keys.ListVersion != 1 || st.Keys.RootsVersion != 1 || st.Keys.FetchedAt != "" {
		t.Fatalf("keys view %+v", st.Keys)
	}
	// Without a floor and without a fetched list nothing verifies.
	e.u.keys.list = nil
	e.publish("0.1.0-alpha.9", relOpts{}, "")
	st = e.check(false)
	if st.Available == nil || st.Available.Verified || st.Available.VerifyError == nil || st.Available.VerifyError.Code != CodeKeyListInvalid {
		t.Fatalf("available %+v", st.Available)
	}
	if st.Keys.FailedFetches != 1 {
		t.Fatalf("failed fetches %d", st.Keys.FailedFetches)
	}
}

func TestKeysFromTheDefaultBranchRevokeARelease(t *testing.T) {
	e := newEnv(t, "0.1.0-alpha.6")
	e.publish("0.1.0-alpha.9", relOpts{}, "")
	// The default branch revokes the release key: list 2, signed by roots 2 and 3.
	revoked := listJSON(2, listEntry{e.key, relverify.ScopeRelease, "revoked"})
	e.gh.mu.Lock()
	e.gh.raw = e.trust.files(revoked, 1, 2)
	e.gh.mu.Unlock()
	st := e.check(false)
	if st.Keys.ListVersion != 2 || st.Keys.FetchedAt == "" || st.Keys.FailedFetches != 0 {
		t.Fatalf("keys view %+v", st.Keys)
	}
	if st.Available == nil || st.Available.Verified || st.Available.VerifyError == nil || st.Available.VerifyError.Code != CodeKeyRevoked {
		t.Fatalf("available %+v", st.Available)
	}
	e.gh.mu.Lock()
	raw := e.gh.rawReqs
	e.gh.mu.Unlock()
	if raw == 0 {
		t.Fatal("the default branch was not asked")
	}
}

func TestKeysOneRootIsNotEnough(t *testing.T) {
	e := newEnv(t, "0.1.0-alpha.6")
	e.publish("0.1.0-alpha.9", relOpts{}, "")
	revoked := listJSON(2, listEntry{e.key, relverify.ScopeRelease, "revoked"})
	e.gh.mu.Lock()
	e.gh.raw = e.trust.files(revoked, 2)
	e.gh.mu.Unlock()
	st := e.check(false)
	// The release has no copy, the branch's copy does not verify: the floor
	// stays and the fetch counts as failed.
	if st.Keys.ListVersion != 1 || st.Keys.FailedFetches != 1 {
		t.Fatalf("keys view %+v", st.Keys)
	}
	if st.Available == nil || !st.Available.Verified {
		t.Fatalf("a list with one root signature changed the verification: %+v", st.Available)
	}
}

func TestKeysAnOlderListDoesNotReplace(t *testing.T) {
	e := newEnv(t, "0.1.0-alpha.6")
	e.publish("0.1.0-alpha.9", relOpts{}, "")
	e.gh.mu.Lock()
	e.gh.raw = e.trust.files(listJSON(5, listEntry{e.key, relverify.ScopeRelease, "valid"}), 0, 1)
	e.gh.extra["0.1.0-alpha.9"] = e.trust.files(listJSON(3, listEntry{e.key, relverify.ScopeRelease, "revoked"}), 0, 1)
	e.gh.mu.Unlock()
	st := e.check(false)
	if st.Keys.ListVersion != 5 || st.Available == nil || !st.Available.Verified {
		t.Fatalf("keys %+v available %+v", st.Keys, st.Available)
	}
}

// The helper of protocol 2 gets the files in <cache>/update/keys/ and the
// request keys; the directory is gone afterwards.
func TestKeysAreHandedToTheHelper(t *testing.T) {
	e := newEnv(t, "0.1.0-alpha.6")
	e.helper.mu.Lock()
	e.helper.status.ProtocolMax = 2
	e.helper.mu.Unlock()
	e.u.State(e.u.ctx) // learns the protocol from status
	e.publish("0.1.0-alpha.9", relOpts{}, "")
	list := listJSON(4, listEntry{e.key, relverify.ScopeRelease, "valid"})
	e.gh.mu.Lock()
	e.gh.raw = e.trust.files(list, 0, 2)
	e.gh.mu.Unlock()
	var seen map[string][]byte
	e.helper.mu.Lock()
	e.helper.keysHook = func() {
		dir := filepath.Join(e.cache, "update", "keys")
		ents, _ := os.ReadDir(dir)
		seen = map[string][]byte{}
		for _, en := range ents {
			b, _ := os.ReadFile(filepath.Join(dir, en.Name()))
			fi, _ := os.Stat(filepath.Join(dir, en.Name()))
			if fi.Mode().Perm() != 0o644 {
				t.Errorf("%s mode %o", en.Name(), fi.Mode().Perm())
			}
			seen[en.Name()] = b
		}
	}
	e.helper.mu.Unlock()
	e.check(false)
	if e.helper.count("keys") != 1 {
		t.Fatalf("keys sent %d times", e.helper.count("keys"))
	}
	if string(seen[relverify.KeyListName]) != string(list) || len(seen) != 3 {
		t.Fatalf("cache files %v", seen)
	}
	if _, err := os.Stat(filepath.Join(e.cache, "update", "keys")); !os.IsNotExist(err) {
		t.Fatal("the keys directory stayed in the cache")
	}
}

// A helper of protocol 1 is not asked.
func TestKeysNotSentToAnOldHelper(t *testing.T) {
	e := newEnv(t, "0.1.0-alpha.6")
	e.publish("0.1.0-alpha.9", relOpts{}, "")
	e.gh.mu.Lock()
	e.gh.raw = e.trust.files(listJSON(4, listEntry{e.key, relverify.ScopeRelease, "valid"}), 0, 2)
	e.gh.mu.Unlock()
	e.check(false)
	if e.helper.count("keys") != 0 {
		t.Fatal("keys sent to a helper of protocol 1")
	}
}

func TestKeysStaleAfterThirtyFailures(t *testing.T) {
	e := newEnv(t, "0.1.0-alpha.6")
	for i := 0; i < keysNoticeAfter; i++ {
		e.u.refreshKeys(e.u.ctx, "")
	}
	if v := e.u.State(e.u.ctx).Keys; !v.Stale || v.FailedFetches != keysNoticeAfter {
		t.Fatalf("%+v", v)
	}
}

// SET1: the about answer names the valid release keys of the list in effect.
func TestReleaseKeyIDs(t *testing.T) {
	e := newEnv(t, "v1.0.0")
	ids := e.u.ReleaseKeyIDs()
	if len(ids) != 1 || len(ids[0]) != 16 {
		t.Errorf("ids %v", ids)
	}
}
