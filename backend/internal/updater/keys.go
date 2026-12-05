package updater

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/swingstate/oarfish/backend/internal/relverify"
	"github.com/swingstate/oarfish/backend/internal/trustkey"
)

// The key list of ADR 0013 on the service side (R3). The service fetches the
// list, its root signatures and any root changes anonymously at the moments it
// asks for releases today (a check, the daily notice, an update): first the
// copy of the default branch on raw.githubusercontent.com, so that a
// revocation needs no release, then the copy of the release it looks at. It
// verifies them against the roots it embeds, keeps the newest list in memory
// for the advisory verification, and hands what it fetched to the helper
// (request keys), which verifies again and stores. The channel is untrusted:
// whoever controls it can hide a list (a freeze), not forge one.

const (
	defaultBranch = "main"
	keysRepoPath  = "release/keys"
	maxRootSteps  = 8
	// keysNoticeAfter is the number of failed fetches in a row after which
	// the page says that the key list could not be fetched (R3).
	keysNoticeAfter = 30
)

// keyState is what the service knows about the trust.
type keyState struct {
	roots    trustkey.Roots
	list     *relverify.KeyList
	fetched  time.Time // the last fetch that gave a list that verifies
	failures int       // fetches in a row that gave none
}

// KeysView is the part of the update page about the key list (R2, R3).
type KeysView struct {
	ListVersion   int    `json:"list_version"`
	RootsVersion  int    `json:"roots_version"`
	FetchedAt     string `json:"fetched_at,omitempty"`
	FailedFetches int    `json:"failed_fetches"`
	// Stale: keysNoticeAfter fetches in a row gave no list that verifies.
	Stale bool `json:"stale,omitempty"`
}

// initKeys verifies the embedded floor against the embedded roots.
func (u *Updater) initKeys() {
	u.keys.roots = u.cfg.Roots
	if u.cfg.FloorList == nil {
		return
	}
	if l, err := relverify.VerifyKeyList(u.cfg.FloorList, u.cfg.FloorSigs, u.cfg.Roots); err == nil {
		u.keys.list = l
	}
}

// keysView is the view of the key state; the caller holds u.mu.
func (u *Updater) keysViewLocked() KeysView {
	v := KeysView{RootsVersion: u.keys.roots.Version, FailedFetches: u.keys.failures, FetchedAt: ts(u.keys.fetched),
		Stale: u.keys.failures >= keysNoticeAfter}
	if u.keys.list != nil {
		v.ListVersion = u.keys.list.ListVersion
	}
	return v
}

// keyList is the list in effect for the advisory verification.
func (u *Updater) keyList() *relverify.KeyList {
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.keys.list
}

// fetched is one source's files that verified: the root changes in order and
// the list, by file name, as the helper reads them from the cache.
type fetched struct {
	files map[string][]byte
	roots trustkey.Roots
	list  *relverify.KeyList
}

// refreshKeys fetches the key material from the default branch and, when
// version is set, from that release, keeps the newest list that verifies, and
// hands the material of the source that gave it to the helper. A failure is
// counted and never fails the caller: the helper verifies on its own, with the
// list it stored.
func (u *Updater) refreshKeys(ctx context.Context, version string) {
	u.mu.Lock()
	roots, cur := u.keys.roots, u.keys.list
	u.mu.Unlock()
	sources := []func(string) string{u.gh.rawURL}
	if version != "" {
		sources = append(sources, func(name string) string { return u.gh.assetURL(version, name) })
	}
	var best *fetched
	for _, src := range sources {
		f := u.fetchKeys(ctx, src, roots)
		if f == nil {
			continue
		}
		if best == nil || f.roots.Version > best.roots.Version ||
			(f.roots.Version == best.roots.Version && f.list.ListVersion > best.list.ListVersion) {
			best = f
		}
	}
	u.mu.Lock()
	if best == nil {
		u.keys.failures++
		u.mu.Unlock()
		u.logf("update: no key list could be fetched", CodeKeyListInvalid)
		return
	}
	u.keys.failures, u.keys.fetched = 0, u.now()
	if best.roots.Version > u.keys.roots.Version {
		u.keys.roots, u.keys.list = best.roots, best.list
	} else if replace, err := relverify.CompareKeyLists(cur, best.list); err == nil && replace {
		u.keys.list = best.list
	} else if err != nil && codeOfRelverify(err) == relverify.CodeKeyListConflict {
		u.logf("update: a key list conflicts with the one in use", CodeKeyListConflict)
	}
	u.mu.Unlock()
	u.handKeys(ctx, best)
}

// fetchKeys fetches the root changes that follow roots and the list from one
// source and verifies them. nil: no list of this source verifies.
func (u *Updater) fetchKeys(ctx context.Context, url func(string) string, roots trustkey.Roots) *fetched {
	f := &fetched{files: map[string][]byte{}, roots: roots}
	for i := 0; i < maxRootSteps; i++ {
		name := relverify.RootChangeName(f.roots.Version + 1)
		data, e := u.gh.fetchURL(ctx, url(name), relverify.MaxKeyListFile)
		if e != nil {
			break // 404: no further root change
		}
		next, err := relverify.ParseRootChange(data)
		if err != nil {
			return nil
		}
		ids := map[string]bool{}
		for _, k := range append(append([]trustkey.Key(nil), f.roots.Keys...), next.Keys...) {
			ids[k.PrintedID()] = true
		}
		sigs := u.fetchSigs(ctx, url, name, ids, f.files)
		if next, err = relverify.VerifyRootChange(f.roots, data, sigs); err != nil {
			return nil
		}
		f.files[name], f.roots = data, next
	}
	data, e := u.gh.fetchURL(ctx, url(relverify.KeyListName), relverify.MaxKeyListFile)
	if e != nil {
		return nil
	}
	ids := map[string]bool{}
	for _, k := range f.roots.Keys {
		ids[k.PrintedID()] = true
	}
	sigs := u.fetchSigs(ctx, url, relverify.KeyListName, ids, f.files)
	l, err := relverify.VerifyKeyList(data, sigs, f.roots)
	if err != nil {
		return nil
	}
	f.files[relverify.KeyListName], f.list = data, l
	return f
}

// fetchSigs fetches name.sig.<id> for each id; a missing one is skipped.
func (u *Updater) fetchSigs(ctx context.Context, url func(string) string, name string, ids map[string]bool, into map[string][]byte) [][]byte {
	var out [][]byte
	for id := range ids {
		sn := relverify.SigName(name, id)
		if b, e := u.gh.fetchURL(ctx, url(sn), maxSmallFile); e == nil {
			out = append(out, b)
			into[sn] = b
		}
	}
	return out
}

// handKeys writes the material into <cache>/update/keys/ (directory 0755,
// files 0644, like the release files, U3) and asks the helper to verify and
// store it. A helper before protocol 2 does not know the request; an older
// list than the stored one is no failure.
func (u *Updater) handKeys(ctx context.Context, f *fetched) {
	if u.cfg.Helper == nil || u.cfg.CacheDir == "" {
		return
	}
	u.mu.Lock()
	proto := u.helperProto
	u.mu.Unlock()
	if proto < protocolKeys {
		return
	}
	base := filepath.Join(u.cfg.CacheDir, "update")
	dir := filepath.Join(base, "keys")
	_ = os.RemoveAll(dir)
	defer os.RemoveAll(dir)
	for _, d := range []string{base, dir} {
		if err := os.Mkdir(d, 0o755); err != nil && !os.IsExist(err) {
			return
		}
		if err := os.Chmod(d, 0o755); err != nil {
			return
		}
	}
	for name, b := range f.files {
		p := filepath.Join(dir, name)
		if os.WriteFile(p, b, 0o644) != nil || os.Chmod(p, 0o644) != nil {
			return
		}
	}
	if _, e := u.cfg.Helper.Keys(ctx); e != nil && e.Code != CodeKeyListOld {
		u.logf("update: the helper did not take the key list", e.Code)
	}
}

// ---- the requests ----------------------------------------------------------------

// rawURL is the address of a file of release/keys/ on the default branch.
func (g *ghClient) rawURL(name string) string {
	return g.rawBase + "/" + g.repo + "/" + defaultBranch + "/" + keysRepoPath + "/" + name
}

// fetchURL reads one small file of at most max bytes within 30 s. Any answer
// but 200 is an error; nothing of the answer is kept but the bytes.
func (g *ghClient) fetchURL(ctx context.Context, rawURL string, max int64) ([]byte, *Error) {
	if !strings.HasPrefix(rawURL, "https://") {
		return nil, fail(CodeInternal)
	}
	ctx, cancel := context.WithTimeout(ctx, smallTimeout)
	defer cancel()
	resp, e := g.get(ctx, rawURL, "application/octet-stream", "")
	if e != nil {
		return nil, e
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fail(httpCode(resp.StatusCode))
	}
	if resp.ContentLength > max {
		return nil, fail(CodeTooLarge)
	}
	return readBounded(resp.Body, max)
}

// ReleaseKeyIDs are the ids of the valid release keys of the key list in
// effect, sorted. It reads memory only.
func (u *Updater) ReleaseKeyIDs() []string {
	u.mu.Lock()
	defer u.mu.Unlock()
	ids := []string{}
	if u.keys.list == nil {
		return ids
	}
	for _, k := range u.keys.list.Keys {
		if k.Scope == relverify.ScopeRelease && !k.Revoked {
			ids = append(ids, k.ID)
		}
	}
	sort.Strings(ids)
	return ids
}
