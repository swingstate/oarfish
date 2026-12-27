package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// The user of the hardware and its SSH keys (ADR 0021). Two classes:
//
//	accounts      makes an ordinary user with the system's own program. It may
//	              write /etc and /home, because that program does.
//	account-keys  reads the list of users, and reads and writes the one file
//	              authorized_keys of the linked user. What it does in a home
//	              directory it does as that user, on a thread that gave up root.
//
// The name of a user, a key and its comment are in the request, the result and
// the page, and nowhere else.
const (
	classAccounts    = "accounts"
	classAccountKeys = "account-keys"

	opAccountUsers     = "account.users"
	opAccountLink      = "account.link"
	opAccountCreate    = "account.create"
	opAccountKeys      = "account.keys"
	opAccountKeyAdd    = "account.key_add"
	opAccountKeyRemove = "account.key_remove"

	userdelTool    = "/usr/sbin/userdel"
	sshdTool       = "/usr/sbin/sshd"
	accountComment = "Oarfish user"
	accountTimeout = 18 * time.Second // below what the broker waits

	firstUserID  = 1000
	lastUserID   = 59999
	maxUsers     = 32
	maxKeysFile  = 64 << 10
	maxKeys      = 50
	maxComment   = 64
	minRSABits   = 3072
	keysFolder   = ".ssh"
	keysFileName = "authorized_keys"
	keysOther    = "authorized_keys2"
	keysTemp     = ".oarfish-keys.tmp"

	refusalAccountName       = "account_name_invalid"
	refusalAccountTaken      = "account_name_taken"
	refusalAccountUnknown    = "account_user_unknown"
	refusalAccountCreate     = "account_create_failed"
	refusalAccountHome       = "account_home_unsafe"
	refusalAccountKey        = "account_key_invalid"
	refusalAccountKeyWeak    = "account_key_weak"
	refusalAccountChanged    = "account_keys_changed"
	refusalAccountFull       = "account_keys_full"
	refusalAccountKeyUnknown = "account_key_unknown"
	refusalAccountSSH        = "account_ssh_unsupported"
	refusalPasswordRequired  = "password_required"
	refusalAccountFailed     = "account_failed"
)

// accountRequest is the member account of a request. Guarded: the broker has
// checked the password for this request. Resume: an earlier account.create of
// the same name was cut short.
type accountRequest struct {
	Name        string `json:"name,omitempty"`
	UID         int    `json:"uid,omitempty"`
	Made        bool   `json:"made,omitempty"`
	Guarded     bool   `json:"guarded,omitempty"`
	Resume      bool   `json:"resume,omitempty"`
	Key         string `json:"key,omitempty"`
	Fingerprint string `json:"fingerprint,omitempty"`
	Revision    string `json:"revision,omitempty"`
}

// accountResult is the member account of a result. Extra: the user is a member
// of a group besides its own.
type accountResult struct {
	Users    []accountUser `json:"users,omitempty"`
	Keys     []accountKey  `json:"keys,omitempty"`
	Revision string        `json:"revision,omitempty"`
	Other    bool          `json:"other,omitempty"` // keys in authorized_keys2 or lines that are no key
	SSH      *accountSSH   `json:"ssh,omitempty"`
}

type accountUser struct {
	Name  string `json:"name"`
	UID   int    `json:"uid"`
	Extra bool   `json:"extra"`

	gid  int
	home string
}

type accountKey struct {
	Kind        string `json:"kind"`
	Fingerprint string `json:"fingerprint"`
	Comment     string `json:"comment"`
	Options     bool   `json:"options,omitempty"`
}

// accountSSH is what the SSH server says about this user. Standard: keys are
// allowed and read from the usual file. Limited: a list of users or groups is
// configured, which may keep the user out.
type accountSSH struct {
	Standard bool `json:"standard"`
	Password bool `json:"password"`
	Limited  bool `json:"limited"`
}

var (
	accountNameForm = regexp.MustCompile(`^[a-z][a-z0-9-]{0,30}$`)
	fingerprintForm = regexp.MustCompile(`^SHA256:[A-Za-z0-9+/]{43}$`)
	revisionForm    = regexp.MustCompile(`^[0-9a-f]{32}$`)
	// systemNameForm is what a name of an existing user may look like.
	systemNameForm = regexp.MustCompile(`^[a-z_][a-z0-9_.-]{0,31}$`)
)

func (q *accountRequest) valid(op string) bool {
	linked := systemNameForm.MatchString(q.Name) && q.UID >= firstUserID && q.UID <= lastUserID
	bare := q.UID == 0 && !q.Made && !q.Guarded && q.Key == "" && q.Fingerprint == "" && q.Revision == ""
	switch op {
	case opAccountUsers:
		return *q == accountRequest{}
	case opAccountLink:
		return bare && !q.Resume && systemNameForm.MatchString(q.Name)
	case opAccountCreate:
		return bare && accountNameForm.MatchString(q.Name)
	case opAccountKeys:
		return linked && !q.Guarded && !q.Resume && q.Key == "" && q.Fingerprint == "" && q.Revision == ""
	case opAccountKeyAdd:
		return linked && !q.Resume && q.Key != "" && q.Fingerprint == "" && q.Revision == ""
	case opAccountKeyRemove:
		return linked && !q.Resume && !q.Guarded && q.Key == "" && fingerprintForm.MatchString(q.Fingerprint) && revisionForm.MatchString(q.Revision)
	}
	return false
}

func isAccountOp(op string) bool { return strings.HasPrefix(op, "account.") }

// accountHost is the system as the classes see it. Only tests replace it.
type accountHost struct {
	root string // "" in production
	run  func(ctx context.Context, path string, args []string) ([]byte, int, error)
	// as runs f with the rights of a user and no others.
	as func(uid, gid int, f func()) error
}

var accountsHost = accountHost{run: runSystem, as: asUser}

func (h accountHost) path(p string) string { return filepath.Join("/", h.root, p) }

// change carries every operation of the two classes.
func (h accountHost) change(op string, q accountRequest) (string, *accountResult) {
	ctx, cancel := context.WithTimeout(context.Background(), accountTimeout)
	defer cancel()
	switch op {
	case opAccountUsers:
		users, ok := h.users()
		if !ok {
			return refusalAccountFailed, nil
		}
		return refusalNone, &accountResult{Users: users}
	case opAccountLink:
		u, ok := h.candidate(q.Name)
		if !ok {
			return refusalAccountUnknown, nil
		}
		return refusalNone, &accountResult{Users: []accountUser{u}}
	case opAccountCreate:
		refusal, u := h.create(ctx, q.Name, q.Resume)
		if refusal != refusalNone {
			return refusal, nil
		}
		return refusalNone, &accountResult{Users: []accountUser{u}}
	}
	// The keys: the link counts only while name and number both match.
	u, ok := h.candidate(q.Name)
	if !ok || u.UID != q.UID {
		return refusalAccountUnknown, nil
	}
	ssh := h.sshFacts(ctx, u.Name)
	if ssh == nil {
		return refusalAccountSSH, nil
	}
	if op != opAccountKeys && !ssh.Standard {
		return refusalAccountSSH, nil
	}
	if op == opAccountKeyAdd && !q.Guarded && (!q.Made || u.Extra) {
		return refusalPasswordRequired, nil
	}
	out := &accountResult{Users: []accountUser{u}, SSH: ssh}
	refusal := refusalAccountFailed
	if err := h.as(u.UID, u.gid, func() { refusal = h.keys(op, q, u, out) }); err != nil {
		return refusalAccountFailed, nil
	}
	if refusal != refusalNone {
		return refusal, nil
	}
	return refusalNone, out
}

// ---- users ------------------------------------------------------------------

// users lists the ordinary users: a number from 1000 to 59999, a login shell,
// and a home directory of their own right below /home.
func (h accountHost) users() ([]accountUser, bool) {
	data, err := readBounded(h.path("/etc/passwd"), 1<<20)
	if err != nil {
		return nil, false
	}
	groups, err := readBounded(h.path("/etc/group"), 1<<20)
	if err != nil {
		return nil, false
	}
	out := []accountUser{}
	for line := range strings.Lines(string(data)) {
		f := strings.Split(strings.TrimRight(line, "\n"), ":")
		if len(f) != 7 || !systemNameForm.MatchString(f[0]) || strings.HasPrefix(f[0], "oarfish") {
			continue
		}
		uid, e1 := strconv.Atoi(f[2])
		gid, e2 := strconv.Atoi(f[3])
		if e1 != nil || e2 != nil || uid < firstUserID || uid > lastUserID || gid < 1 {
			continue
		}
		if f[6] == "" || strings.HasSuffix(f[6], "/nologin") || strings.HasSuffix(f[6], "/false") || f[5] != "/home/"+f[0] {
			continue
		}
		fi, err := os.Lstat(h.path(f[5]))
		if err != nil || !fi.IsDir() || h.root == "" && ownerOf(fi) != uid {
			continue
		}
		out = append(out, accountUser{Name: f[0], UID: uid, Extra: extraGroups(string(groups), f[0], gid), gid: gid, home: f[5]})
		if len(out) == maxUsers {
			break
		}
	}
	return out, true
}

// extraGroups: the user's main group is not the one of its own name, or
// another group names it.
func extraGroups(groups, name string, gid int) bool {
	own := false
	for line := range strings.Lines(groups) {
		f := strings.Split(strings.TrimRight(line, "\n"), ":")
		if len(f) != 4 {
			continue
		}
		if f[0] == name && f[2] == strconv.Itoa(gid) {
			own = true
			continue
		}
		if slices.Contains(strings.Split(f[3], ","), name) {
			return true
		}
	}
	return !own
}

func (h accountHost) candidate(name string) (accountUser, bool) {
	users, ok := h.users()
	if !ok {
		return accountUser{}, false
	}
	i := slices.IndexFunc(users, func(u accountUser) bool { return u.Name == name })
	if i < 0 {
		return accountUser{}, false
	}
	return users[i], true
}

// named reports whether a line of a file of the user database starts with name.
func (h accountHost) named(file, name string) (found, ok bool) {
	data, err := readBounded(h.path(file), 1<<20)
	if err != nil {
		return false, false
	}
	return strings.Contains("\n"+string(data), "\n"+name+":"), true
}

// create makes the user: a home directory, a group of its own, no password and
// no other group. A home directory is never deleted, also not after a failure.
func (h accountHost) create(ctx context.Context, name string, resume bool) (string, accountUser) {
	none := accountUser{}
	if !accountNameForm.MatchString(name) || strings.HasPrefix(name, "oarfish") {
		return refusalAccountName, none
	}
	home := "/home/" + name
	user, ok1 := h.named("/etc/passwd", name)
	group, ok2 := h.named("/etc/group", name)
	if !ok1 || !ok2 {
		return refusalAccountFailed, none
	}
	if user && resume {
		// The user of a cut-short run: it is taken over when it is whole, and
		// made anew when it is not.
		if u, good := h.finish(name); good {
			return refusalNone, u
		}
		if _, exit, err := h.run(ctx, userdelTool, []string{name}); err != nil || exit != 0 {
			return refusalAccountCreate, none
		}
		user = false
		if group, ok2 = h.named("/etc/group", name); !ok2 {
			return refusalAccountFailed, none
		}
	}
	if user || group {
		return refusalAccountTaken, none
	}
	if _, err := os.Lstat(h.path(home)); !errors.Is(err, fs.ErrNotExist) {
		return refusalAccountTaken, none
	}
	if _, exit, err := h.run(ctx, useraddTool, []string{"--create-home", "--home-dir", home, "--shell", "/bin/bash",
		"--user-group", "--comment", accountComment, name}); err == nil && exit == 0 {
		if u, good := h.finish(name); good {
			return refusalNone, u
		}
	}
	// Also a failed useradd may have written the user already.
	if left, _ := h.named("/etc/passwd", name); left {
		_, _, _ = h.run(ctx, userdelTool, []string{name})
	}
	return refusalAccountCreate, none
}

// finish closes the home directory for others and reads the new user back.
func (h accountHost) finish(name string) (accountUser, bool) {
	u, ok := h.candidate(name)
	if !ok || u.Extra || u.home != "/home/"+name {
		return accountUser{}, false
	}
	if os.Chmod(h.path(u.home), 0o700) != nil {
		return accountUser{}, false
	}
	return u, true
}

// ---- the SSH server -----------------------------------------------------------

// sshFacts asks the SSH server for its settings for this user; nil when there
// is none or it does not answer.
func (h accountHost) sshFacts(ctx context.Context, name string) *accountSSH {
	if _, err := os.Lstat(h.path(sshdTool)); os.IsNotExist(err) {
		// No server yet: keys can be added before it is there (ADR 0028 W7).
		return &accountSSH{Standard: true}
	}
	if !h.installed() {
		return nil
	}
	out, exit, err := h.run(ctx, sshdTool, []string{"-T", "-C", "user=" + name + ",host=localhost,addr=127.0.0.1"})
	if err != nil || exit != 0 {
		return nil
	}
	s := accountSSH{}
	keys, file := false, false
	for line := range strings.Lines(string(out)) {
		f := strings.Fields(line)
		if len(f) < 2 {
			continue
		}
		switch f[0] {
		case "pubkeyauthentication":
			keys = f[1] == "yes"
		case "authorizedkeysfile":
			file = slices.Contains(f[1:], ".ssh/authorized_keys") || slices.Contains(f[1:], "%h/.ssh/authorized_keys")
		case "passwordauthentication", "kbdinteractiveauthentication":
			s.Password = s.Password || f[1] == "yes"
		case "allowusers", "denyusers", "allowgroups", "denygroups":
			s.Limited = true
		}
	}
	s.Standard = keys && file
	return &s
}

// ---- keys -------------------------------------------------------------------

// keys reads or changes authorized_keys. It runs with the rights of the user.
func (h accountHost) keys(op string, q accountRequest, u accountUser, out *accountResult) string {
	dir, refusal := openKeys(h.path(u.home), u, h.root == "", op == opAccountKeyAdd)
	if refusal != refusalNone {
		return refusal
	}
	var data []byte
	if dir != nil { // else there is no folder yet, which is an empty list
		defer dir.Close()
		var ok bool
		if data, ok = dir.read(keysFileName); !ok {
			return refusalAccountHome
		}
		other, ok := dir.read(keysOther)
		out.Other = !ok || len(bytes.TrimSpace(other)) > 0
	}
	lines := bytes.SplitAfter(data, []byte("\n"))
	switch op {
	case opAccountKeyAdd:
		key, refusal := parseNewKey(q.Key)
		if refusal != refusalNone {
			return refusal
		}
		count := 0
		for _, l := range lines {
			if k, ok := parseKeyLine(l); ok {
				count++
				if k.Fingerprint == key.Fingerprint {
					return refusalAlreadyInState
				}
			}
		}
		next := slices.Clone(data)
		if len(next) > 0 && next[len(next)-1] != '\n' {
			next = append(next, '\n')
		}
		next = append(next, key.line...)
		if count >= maxKeys || len(next) > maxKeysFile {
			return refusalAccountFull
		}
		if !dir.write(next) {
			return refusalAccountFailed
		}
		data = next
	case opAccountKeyRemove:
		if revisionOf(data) != q.Revision {
			return refusalAccountChanged
		}
		var next []byte
		found := false
		for _, l := range lines {
			if k, ok := parseKeyLine(l); ok && k.Fingerprint == q.Fingerprint {
				found = true
				continue
			}
			next = append(next, l...)
		}
		if !found {
			return refusalAccountKeyUnknown
		}
		if !dir.write(next) {
			return refusalAccountFailed
		}
		data = next
	}
	out.Revision = revisionOf(data)
	for line := range bytes.Lines(data) {
		t := bytes.TrimSpace(line)
		if len(t) == 0 || t[0] == '#' {
			continue
		}
		k, ok := parseKeyLine(line)
		if !ok || len(out.Keys) == maxKeys {
			out.Other = true
			continue
		}
		out.Keys = append(out.Keys, k)
	}
	return refusalNone
}

func revisionOf(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:16])
}

// keyKinds are the types a new key may have.
var keyKinds = []string{"ssh-ed25519", "ecdsa-sha2-nistp256", "ecdsa-sha2-nistp384", "ecdsa-sha2-nistp521", "ssh-rsa",
	"sk-ssh-ed25519@openssh.com", "sk-ecdsa-sha2-nistp256@openssh.com"}

type newKey struct {
	accountKey
	line string
}

// parseNewKey checks a key a person entered: one line, a type of the list, a
// binary part that is a whole key of that type, and a comment. The line that
// is written is put together anew. internal/sshkey/testdata/keys.json is the
// test vector of this rule.
func parseNewKey(s string) (newKey, string) {
	s = strings.Trim(s, " \t\r\n")
	if len(s) > 3<<10 || strings.ContainsAny(s, "\r\n\x00") {
		return newKey{}, refusalAccountKey
	}
	f := strings.Fields(s)
	if len(f) < 2 || !slices.Contains(keyKinds, f[0]) {
		return newKey{}, refusalAccountKey
	}
	blob, err := base64.StdEncoding.Strict().DecodeString(f[1])
	if err != nil {
		return newKey{}, refusalAccountKey
	}
	if refusal := checkBlob(f[0], blob); refusal != refusalNone {
		return newKey{}, refusal
	}
	comment := shownComment(strings.Join(f[2:], " "))
	line := f[0] + " " + f[1]
	if comment != "" {
		line += " " + comment
	}
	return newKey{accountKey{Kind: f[0], Fingerprint: fingerprintOf(blob), Comment: comment}, line + "\n"}, refusalNone
}

// shownComment keeps the printable ASCII of a comment, at most maxComment, with
// one blank between words: what is left out must not leave a double blank that
// reads back differently.
func shownComment(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r >= ' ' && r <= '~' && b.Len() < maxComment {
			b.WriteRune(r)
		}
	}
	return strings.Join(strings.Fields(b.String()), " ")
}

func fingerprintOf(blob []byte) string {
	sum := sha256.Sum256(blob)
	return "SHA256:" + base64.RawStdEncoding.EncodeToString(sum[:])
}

// part takes one length-prefixed string of a key.
func part(b []byte) (p, rest []byte, ok bool) {
	if len(b) < 4 {
		return nil, nil, false
	}
	n := binary.BigEndian.Uint32(b)
	if uint64(n) > uint64(len(b)-4) {
		return nil, nil, false
	}
	return b[4 : 4+n], b[4+n:], true
}

func checkBlob(kind string, blob []byte) string {
	var parts [][]byte
	for rest := blob; len(rest) > 0; {
		p, r, ok := part(rest)
		if !ok || len(parts) == 4 {
			return refusalAccountKey
		}
		parts, rest = append(parts, p), r
	}
	if len(parts) < 2 || string(parts[0]) != kind {
		return refusalAccountKey
	}
	point := func(curve string, size int) bool {
		return string(parts[1]) == curve && len(parts[2]) == 1+2*size && parts[2][0] == 4
	}
	good := false
	switch kind {
	case "ssh-ed25519":
		good = len(parts) == 2 && len(parts[1]) == 32
	case "sk-ssh-ed25519@openssh.com":
		good = len(parts) == 3 && len(parts[1]) == 32 && len(parts[2]) > 0
	case "ecdsa-sha2-nistp256":
		good = len(parts) == 3 && point("nistp256", 32)
	case "ecdsa-sha2-nistp384":
		good = len(parts) == 3 && point("nistp384", 48)
	case "ecdsa-sha2-nistp521":
		good = len(parts) == 3 && point("nistp521", 66)
	case "sk-ecdsa-sha2-nistp256@openssh.com":
		good = len(parts) == 4 && point("nistp256", 32) && len(parts[3]) > 0
	case "ssh-rsa":
		if len(parts) != 3 || len(parts[1]) == 0 || len(parts[1]) > 8 {
			return refusalAccountKey
		}
		n := bytes.TrimLeft(parts[2], "\x00")
		if len(n) == 0 || parts[2][0]&0x80 != 0 || len(n) > 2048 {
			return refusalAccountKey
		}
		bits := len(n) * 8
		for top := n[0]; top&0x80 == 0; top <<= 1 {
			bits--
		}
		if bits < minRSABits {
			return refusalAccountKeyWeak
		}
		good = true
	}
	if !good {
		return refusalAccountKey
	}
	return refusalNone
}

// parseKeyLine reads a line of the file, which others may have written: also
// with options before the key and with types a new key may not have.
func parseKeyLine(line []byte) (accountKey, bool) {
	s := strings.TrimSpace(string(line))
	if s == "" || s[0] == '#' {
		return accountKey{}, false
	}
	read := func(s string, options bool) (accountKey, bool) {
		f := strings.Fields(s)
		if len(f) < 2 {
			return accountKey{}, false
		}
		blob, err := base64.StdEncoding.DecodeString(f[1])
		if err != nil {
			return accountKey{}, false
		}
		kind, _, ok := part(blob)
		if !ok || string(kind) != f[0] || !slices.Contains(keyKinds, f[0]) && f[0] != "ssh-dss" {
			return accountKey{}, false
		}
		return accountKey{Kind: f[0], Fingerprint: fingerprintOf(blob), Comment: shownComment(strings.Join(f[2:], " ")), Options: options}, true
	}
	if k, ok := read(s, false); ok {
		return k, true
	}
	// Options end at the first blank outside quotes.
	quoted := false
	for i := 0; i < len(s); i++ {
		switch {
		case s[i] == '\\' && quoted:
			i++
		case s[i] == '"':
			quoted = !quoted
		case (s[i] == ' ' || s[i] == '\t') && !quoted:
			return read(s[i:], true)
		}
	}
	return accountKey{}, false
}
