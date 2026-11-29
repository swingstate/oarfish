package main

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"strconv"
	"strings"

	"github.com/swingstate/oarfish/backend/internal/relverify"
	"github.com/swingstate/oarfish/backend/internal/trustkey"
)

// The trust of ADR 0013 (TR1a): the helper embeds the roots and a key list as
// its floor, and stores below /var/lib/oarfish-update/keys/ (root-owned, 0700)
// what it accepted later: root changes (R8), the newest key list (R4) and the
// highest component set number (R1). Everything stored is verified again at
// every use, against the embedded roots. The request `keys` (protocol 2) is
// the one way a list or a root change gets in; the service downloads them into
// its cache, which the helper reads like the release files (U3), as hostile
// input.
//
//	keys/roots.<n>/release-roots-<n>.json and its signature files
//	keys/list.<n>/release-keys.json and its signature files
//	keys/set-number    "<number>\n"
//	keys/.tmp.<id>     a directory or a file being written; renamed into place
//
// A directory is written completely below a temporary name and renamed, so a
// power cut leaves the old or the new list, never a mixture (RK8).

const (
	keysDir         = "keys"
	listDirPrefix   = "list."
	rootsDirPrefix  = "roots."
	setNumberFile   = "set-number"
	keysTempPrefix  = ".tmp."
	cacheKeysDir    = "keys" // below the cache's update/
	maxRootSteps    = 8
	maxStoredDirs   = 16
	maxSetNumberLen = 20
)

// trust is what one request trusts: the roots in effect (the embedded ones and
// the stored chain), the key list in effect (the higher of the embedded floor
// and the stored list, nil when neither verifies) and the highest accepted
// component set number (0 when none is stored).
type trust struct {
	roots     trustkey.Roots
	list      *relverify.KeyList
	setNumber int64
}

func (t *trust) listVersion() int {
	if t == nil || t.list == nil {
		return 0
	}
	return t.list.ListVersion
}

// errTrustDamaged marks a stored set number that cannot be read; a component
// update is then refused rather than run against an unknown floor.
var errTrustDamaged = errors.New("stored set number unreadable")

// loadTrust reads the trust from the embedded roots and floor and from the
// store. A stored root change or list that does not verify is not used (RK5:
// the embedded list applies, nothing older); a set number file that exists
// and cannot be read is an error.
func (e *env) loadTrust() (*trust, error) {
	h := e.h
	t := &trust{roots: h.roots}
	if len(t.roots.Keys) == 0 {
		return nil, errors.New("no embedded roots")
	}
	if e.state != nil {
		for i := 0; i < maxRootSteps; i++ {
			n := t.roots.Version + 1
			dir := keysDir + "/" + rootsDirPrefix + strconv.Itoa(n)
			data, sigs, ok := readSigned(e.state, dir, relverify.RootChangeName(n))
			if !ok {
				break
			}
			next, err := relverify.VerifyRootChange(t.roots, data, sigs)
			if err != nil {
				break
			}
			t.roots = next
		}
	}
	if h.floorList != nil {
		if l, err := relverify.VerifyKeyList(h.floorList, h.floorSigs, t.roots); err == nil {
			t.list = l
		}
	}
	if stored := e.storedList(t.roots); stored != nil && (t.list == nil || stored.ListVersion > t.list.ListVersion) {
		t.list = stored
	}
	n, err := e.storedSetNumber()
	if err != nil {
		return nil, err
	}
	t.setNumber = n
	return t, nil
}

// storedList is the highest stored list that verifies against roots.
func (e *env) storedList(roots trustkey.Roots) *relverify.KeyList {
	var best *relverify.KeyList
	for _, n := range e.storedVersions(listDirPrefix) {
		if best != nil && n <= best.ListVersion {
			continue
		}
		data, sigs, ok := readSigned(e.state, keysDir+"/"+listDirPrefix+strconv.Itoa(n), relverify.KeyListName)
		if !ok {
			continue
		}
		if l, err := relverify.VerifyKeyList(data, sigs, roots); err == nil && l.ListVersion == n {
			best = l
		}
	}
	return best
}

// storedVersions lists the numbers of the stored directories with prefix.
func (e *env) storedVersions(prefix string) []int {
	if e.state == nil {
		return nil
	}
	d, err := e.state.Open(keysDir)
	if err != nil {
		return nil
	}
	defer d.Close()
	entries, err := d.ReadDir(-1)
	if err != nil {
		return nil
	}
	var out []int
	for _, ent := range entries {
		s, ok := strings.CutPrefix(ent.Name(), prefix)
		if !ok || !ent.IsDir() || len(out) >= maxStoredDirs {
			continue
		}
		if n, ok := positiveNumber(s); ok {
			out = append(out, int(n))
		}
	}
	return out
}

// storedSetNumber reads keys/set-number: missing is 0.
func (e *env) storedSetNumber() (int64, error) {
	if e.state == nil {
		return 0, nil
	}
	b, err := readSmall(e.state, keysDir+"/"+setNumberFile, maxSetNumberLen+1)
	if errors.Is(err, fs.ErrNotExist) {
		return 0, nil
	}
	if err != nil || len(b) < 2 || b[len(b)-1] != '\n' {
		return 0, errTrustDamaged
	}
	n, ok := positiveNumber(string(b[:len(b)-1]))
	if !ok {
		return 0, errTrustDamaged
	}
	return n, nil
}

// positiveNumber reads a decimal number from 1 without a sign or a leading
// zero.
func positiveNumber(s string) (int64, bool) {
	if s == "" || len(s) > 12 || s[0] == '0' {
		return 0, false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return 0, false
		}
	}
	n, err := strconv.ParseInt(s, 10, 64)
	return n, err == nil
}

// readSigned reads name and every file name.sig.<id> of a directory below
// root.
func readSigned(root *os.Root, dir, name string) ([]byte, [][]byte, bool) {
	if root == nil {
		return nil, nil, false
	}
	data, err := readSmall(root, dir+"/"+name, relverify.MaxKeyListFile)
	if err != nil {
		return nil, nil, false
	}
	d, err := root.Open(dir)
	if err != nil {
		return nil, nil, false
	}
	entries, err := d.ReadDir(maxStoredDirs + 1)
	d.Close()
	if err != nil && !errors.Is(err, io.EOF) {
		return nil, nil, false
	}
	var sigs [][]byte
	for _, ent := range entries {
		id, ok := strings.CutPrefix(ent.Name(), name+relverify.SigSuffix)
		if !ok || !printedID(id) {
			continue
		}
		if b, err := readSmall(root, dir+"/"+ent.Name(), maxSmallFile); err == nil {
			sigs = append(sigs, b)
		}
	}
	return data, sigs, true
}

// readSmall reads a regular file of at most max bytes (openRegular: no link,
// no FIFO).
func readSmall(root *os.Root, name string, max int64) ([]byte, error) {
	f, fi, err := openRegular(root, name)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	if fi.Size() > max {
		return nil, errNotRegular
	}
	b, err := io.ReadAll(io.LimitReader(f, max+1))
	if err != nil || int64(len(b)) > max {
		return nil, errNotRegular
	}
	return b, nil
}

func printedID(s string) bool {
	if len(s) != 16 {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if (c < '0' || c > '9') && (c < 'A' || c > 'F') {
			return false
		}
	}
	return true
}

// ---- the request keys ----------------------------------------------------------

// keysResponse is the answer to a successful `keys`: the list and roots in
// effect after the request, and whether it stored anything.
type keysResponse struct {
	V            int  `json:"v"`
	OK           bool `json:"ok"`
	ListVersion  int  `json:"list_version"`
	RootsVersion int  `json:"roots_version"`
	Stored       bool `json:"stored"`
}

// keys answers the request `keys` (ADR 0013 R3, R4, R8; ADR 0010 U2 as
// amended): verify the key list and any root changes that the service put into
// the cache directory update/keys/, and store what is newer. A list that is
// older than the one in effect is key_list_old, the same version with other
// bytes key_list_conflict, a list or a root change that does not verify
// key_list_invalid; in each case nothing is stored. A cache without a list is
// not_found.
func (h *handler) keys() []byte {
	lk, code := h.lockState()
	if code != "" {
		return errorBody(code)
	}
	defer lk.release()
	e, code := h.open(true)
	if code != "" {
		return errorBody(code)
	}
	defer e.close()
	tr, err := e.loadTrust()
	if err != nil {
		return errorBody(codeIOError)
	}
	cache, code := openCacheKeys(h.cacheDir)
	if code != "" {
		return errorBody(code)
	}
	defer cache.Close()

	stored := false
	// Root changes first, one step at a time from the roots in effect.
	for i := 0; i < maxRootSteps; i++ {
		n := tr.roots.Version + 1
		data, sigs, ok := readSigned(cache, ".", relverify.RootChangeName(n))
		if !ok {
			break
		}
		next, err := relverify.VerifyRootChange(tr.roots, data, sigs)
		if err != nil {
			return errorBody(relCode(err))
		}
		if err := e.storeSigned(rootsDirPrefix+strconv.Itoa(n), relverify.RootChangeName(n), data, sigs); err != nil {
			return errorBody(codeIOError)
		}
		tr.roots, stored = next, true
		h.logKeys("roots", n)
	}
	data, sigs, ok := readSigned(cache, ".", relverify.KeyListName)
	if !ok {
		if stored {
			return encode(keysResponse{V: protocolMax, OK: true, ListVersion: e.mustTrust(tr).listVersion(), RootsVersion: tr.roots.Version, Stored: true})
		}
		return errorBody(codeNotFound)
	}
	if stored {
		// The list in effect is the one of the new roots.
		if tr, err = e.loadTrust(); err != nil {
			return errorBody(codeIOError)
		}
	}
	cand, err := relverify.VerifyKeyList(data, sigs, tr.roots)
	if err != nil {
		return errorBody(relCode(err))
	}
	replace, err := relverify.CompareKeyLists(tr.list, cand)
	if err != nil {
		return errorBody(relCode(err))
	}
	if replace {
		if err := e.storeSigned(listDirPrefix+strconv.Itoa(cand.ListVersion), relverify.KeyListName, data, sigs); err != nil {
			return errorBody(codeIOError)
		}
		e.pruneLists(cand.ListVersion)
		tr.list, stored = cand, true
		h.logKeys("list", cand.ListVersion)
	}
	return encode(keysResponse{V: protocolMax, OK: true, ListVersion: tr.listVersion(), RootsVersion: tr.roots.Version, Stored: stored})
}

// logKeys writes the journal line of a stored root change or key list:
// exactly keys=<roots|list> version=<n>.
func (h *handler) logKeys(what string, version int) {
	if h.journal != nil {
		fmt.Fprintf(h.journal, "keys=%s version=%d\n", what, version)
	}
}

// mustTrust reloads the trust after a store; on an error the given one stays.
func (e *env) mustTrust(t *trust) *trust {
	if n, err := e.loadTrust(); err == nil {
		return n
	}
	return t
}

// openCacheKeys opens update/keys below the cache, refusing a link at every
// level (U3).
func openCacheKeys(cacheDir string) (*os.Root, errorCode) {
	top, err := os.OpenRoot(cacheDir)
	if err != nil {
		return nil, cacheOpenError(err)
	}
	defer top.Close()
	if code := requireDir(top, cacheUpdateDir); code != "" {
		return nil, code
	}
	upd, err := top.OpenRoot(cacheUpdateDir)
	if err != nil {
		return nil, cacheOpenError(err)
	}
	defer upd.Close()
	if code := requireDir(upd, cacheKeysDir); code != "" {
		return nil, code
	}
	r, err := upd.OpenRoot(cacheKeysDir)
	if err != nil {
		return nil, cacheOpenError(err)
	}
	return r, ""
}

// storeSigned writes name and its signature files into keys/<dir> through a
// temporary directory and one rename. Each signature file is named by the key
// id it carries, so a name in the cache never becomes a name in the store. An
// existing keys/<dir> (a stored copy that no longer verifies) is moved aside
// and removed first.
func (e *env) storeSigned(dir, name string, data []byte, sigs [][]byte) error {
	if err := e.ensureKeysDir(); err != nil {
		return err
	}
	id, err := e.h.newID()
	if err != nil {
		return err
	}
	tmp := keysDir + "/" + keysTempPrefix + id
	if err := e.fs.Mkdir(treeState, tmp, 0o700); err != nil {
		return err
	}
	if err := e.fs.Chmod(treeState, tmp, 0o700); err != nil {
		e.fs.RemoveAll(treeState, tmp)
		return err
	}
	files := map[string][]byte{name: data}
	for _, s := range sigs {
		kid, err := relverify.SignatureKeyID(s)
		if err != nil {
			continue
		}
		files[relverify.SigName(name, strings.ToUpper(kid))] = s
	}
	for n, b := range files {
		if err := e.writeNew(tmp+"/"+n, b); err != nil {
			e.fs.RemoveAll(treeState, tmp)
			return err
		}
	}
	if err := e.fs.SyncDir(treeState, tmp); err != nil {
		e.fs.RemoveAll(treeState, tmp)
		return err
	}
	target := keysDir + "/" + dir
	if _, err := e.state.Lstat(target); err == nil {
		nid, err := e.h.newID()
		if err != nil {
			e.fs.RemoveAll(treeState, tmp)
			return err
		}
		aside := keysDir + "/" + keysTempPrefix + nid
		if err := e.fs.Rename(treeState, target, aside); err != nil {
			e.fs.RemoveAll(treeState, tmp)
			return err
		}
		defer e.fs.RemoveAll(treeState, aside)
	}
	if err := e.fs.Rename(treeState, tmp, target); err != nil {
		e.fs.RemoveAll(treeState, tmp)
		return err
	}
	return e.fs.SyncDir(treeState, keysDir)
}

// pruneLists removes the stored lists below version; a failure leaves them,
// and they are never used while a higher one verifies.
func (e *env) pruneLists(version int) {
	for _, n := range e.storedVersions(listDirPrefix) {
		if n < version {
			e.fs.RemoveAll(treeState, keysDir+"/"+listDirPrefix+strconv.Itoa(n))
		}
	}
}

// storeSetNumber records the highest accepted set number (R1), atomically.
// A number that is not higher than the stored one changes nothing.
func (e *env) storeSetNumber(n int64) error {
	cur, err := e.storedSetNumber()
	if err == nil && n <= cur {
		return nil
	}
	if err := e.ensureKeysDir(); err != nil {
		return err
	}
	id, err := e.h.newID()
	if err != nil {
		return err
	}
	tmp := keysDir + "/" + keysTempPrefix + id
	if err := e.writeNew(tmp, []byte(strconv.FormatInt(n, 10)+"\n")); err != nil {
		e.fs.RemoveAll(treeState, tmp)
		return err
	}
	if err := e.fs.Rename(treeState, tmp, keysDir+"/"+setNumberFile); err != nil {
		e.fs.RemoveAll(treeState, tmp)
		return err
	}
	return e.fs.SyncDir(treeState, keysDir)
}

// ensureKeysDir makes keys/ (0700) when it is missing.
func (e *env) ensureKeysDir() error {
	if e.state == nil {
		return errors.New("no state directory")
	}
	fi, err := e.state.Lstat(keysDir)
	if err == nil {
		if !fi.IsDir() {
			return errNotRegular
		}
		return nil
	}
	if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if err := e.fs.Mkdir(treeState, keysDir, 0o700); err != nil {
		return err
	}
	if err := e.fs.Chmod(treeState, keysDir, 0o700); err != nil {
		return err
	}
	return e.fs.SyncDir(treeState, ".")
}

// writeNew creates a 0600 file with data, synced.
func (e *env) writeNew(name string, data []byte) error {
	w, err := e.fs.Create(treeState, name, 0o600)
	if err != nil {
		return err
	}
	if n, err := w.Write(data); err != nil || n != len(data) {
		w.Close()
		return errors.New("short write")
	}
	if err := w.Sync(); err != nil {
		w.Close()
		return err
	}
	return w.Close()
}

// sweepKeys removes temporaries that an interrupted store left (recovery).
func (e *env) sweepKeys() {
	if e.state == nil {
		return
	}
	d, err := e.state.Open(keysDir)
	if err != nil {
		return
	}
	entries, err := d.ReadDir(-1)
	d.Close()
	if err != nil {
		return
	}
	for _, ent := range entries {
		if id, ok := strings.CutPrefix(ent.Name(), keysTempPrefix); ok && isHex(16)(id) {
			e.fs.RemoveAll(treeState, keysDir+"/"+ent.Name())
		}
	}
}
