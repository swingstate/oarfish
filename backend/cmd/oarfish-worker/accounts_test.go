package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

type keyVector struct {
	Keys []struct{ Why, Key, Code, Kind, Comment string }
}

func keyVectors(t testing.TB) keyVector {
	t.Helper()
	data, err := os.ReadFile("../../internal/sshkey/testdata/keys.json")
	if err != nil {
		t.Fatal(err)
	}
	var v keyVector
	if err := json.Unmarshal(data, &v); err != nil || len(v.Keys) < 10 {
		t.Fatal(err, len(v.Keys))
	}
	return v
}

// ORB-AUTH-006: only whole public keys of the accepted types.
func TestNewKeysFollowTheVector(t *testing.T) {
	for _, c := range keyVectors(t).Keys {
		k, refusal := parseNewKey(c.Key)
		if refusal != c.Code || k.Kind != c.Kind || k.Comment != c.Comment {
			t.Errorf("%s: %q %+v", c.Why, refusal, k.accountKey)
		}
		if refusal != refusalNone {
			continue
		}
		back, ok := parseKeyLine([]byte(k.line))
		if !ok || back != k.accountKey || strings.Count(k.line, "\n") != 1 || !fingerprintForm.MatchString(k.Fingerprint) {
			t.Errorf("%s: the written line reads back as %+v", c.Why, back)
		}
	}
	// SHA-256 of the binary part, as ssh-keygen -l prints it.
	k, _ := parseNewKey(keyVectors(t).Keys[0].Key)
	if k.Fingerprint != "SHA256:ZkAslGjFiUHdGf/WUL8rQvkib4PTvQatUV0OUQSncCA" {
		t.Errorf("fingerprint %s", k.Fingerprint)
	}
}

func FuzzKeyLines(f *testing.F) {
	for _, c := range keyVectors(f).Keys {
		f.Add(c.Key)
	}
	f.Add(keyVectors(f).Keys[0].Key + " a \xc6 b")
	f.Fuzz(func(t *testing.T, s string) {
		parseKeyLine([]byte(s))
		if k, refusal := parseNewKey(s); refusal == refusalNone {
			back, ok := parseKeyLine([]byte(k.line))
			if !ok || back != k.accountKey || strings.Count(k.line, "\n") != 1 || strings.Contains(k.line, `"`) && !strings.Contains(k.Comment, `"`) {
				t.Fatalf("%q was written as %q", s, k.line)
			}
		}
	})
}

type accountTree struct {
	accountHost
	t    *testing.T
	runs []string
	sshd string
	// add is what the fake useradd does.
	add func(name string) int
}

const plainSSHD = "pubkeyauthentication yes\nauthorizedkeysfile .ssh/authorized_keys .ssh/authorized_keys2\npasswordauthentication no\nkbdinteractiveauthentication no\n"

func accountRig(t *testing.T) *accountTree {
	t.Helper()
	a := &accountTree{t: t, sshd: plainSSHD}
	a.root = t.TempDir()
	a.as = func(_, _ int, f func()) error { f(); return nil }
	a.put("/etc/passwd", "root:x:0:0:root:/root:/bin/bash\n"+
		"daemon:x:1:1::/usr/sbin:/usr/sbin/nologin\n"+
		"anna:x:1000:1000:Anna,,,:/home/anna:/bin/bash\n"+
		"bert:x:1001:1001::/home/bert:/usr/sbin/nologin\n"+
		"carl:x:1002:1002::/srv/carl:/bin/bash\n"+
		"dora:x:1003:1003::/home/dora:/bin/sh\n"+
		"nohome:x:1004:1004::/home/nohome:/bin/sh\n"+
		"oarfish-x:x:1005:1005::/home/oarfish-x:/bin/sh\n"+
		"nobody:x:65534:65534::/nonexistent:/usr/sbin/nologin\n")
	a.put("/etc/group", "root:x:0:\nsudo:x:27:anna\nanna:x:1000:\ndora:x:1003:\nvideo:x:44:\n")
	a.put(sshdTool, "")
	for _, d := range []string{"anna", "bert", "dora", "oarfish-x"} {
		if err := os.MkdirAll(a.path("/home/"+d), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	a.add = func(name string) int {
		a.more("/etc/passwd", name+":x:1010:1010:"+accountComment+":/home/"+name+":/bin/bash\n")
		a.more("/etc/group", name+":x:1010:\n")
		os.Mkdir(a.path("/home/"+name), 0o755)
		return 0
	}
	a.run = func(_ context.Context, path string, args []string) ([]byte, int, error) {
		a.runs = append(a.runs, path+" "+strings.Join(args, " "))
		name := args[len(args)-1]
		switch path {
		case sshdTool:
			return []byte(a.sshd), 0, nil
		case useraddTool:
			return nil, a.add(name), nil
		case userdelTool:
			for _, f := range []string{"/etc/passwd", "/etc/group"} {
				data, _ := os.ReadFile(a.path(f))
				var keep string
				for l := range strings.Lines(string(data)) {
					if !strings.HasPrefix(l, name+":") {
						keep += l
					}
				}
				a.put(f, keep)
			}
			return nil, 0, nil
		}
		t.Fatalf("ran %s", path)
		return nil, 1, nil
	}
	return a
}

func (a *accountTree) put(path, text string) {
	a.t.Helper()
	p := a.path(path)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		a.t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(text), 0o600); err != nil {
		a.t.Fatal(err)
	}
}

func (a *accountTree) more(path, text string) {
	data, _ := os.ReadFile(a.path(path))
	a.put(path, string(data)+text)
}

// ORB-ONB-007: only ordinary users with a login shell and a home of their own.
func TestUsersOfTheChoice(t *testing.T) {
	a := accountRig(t)
	refusal, r := a.change(opAccountUsers, accountRequest{})
	if refusal != refusalNone || len(r.Users) != 2 || r.Users[0].Name != "anna" || !r.Users[0].Extra || r.Users[1].Name != "dora" || r.Users[1].Extra {
		t.Fatalf("%s %+v", refusal, r)
	}
	for _, name := range []string{"root", "bert", "carl", "nohome", "nobody", "oarfish-x", "nadja"} {
		if refusal, _ := a.change(opAccountLink, accountRequest{Name: name}); refusal != refusalAccountUnknown {
			t.Errorf("link %s: %s", name, refusal)
		}
	}
	if refusal, r := a.change(opAccountLink, accountRequest{Name: "anna"}); refusal != refusalNone || r.Users[0].UID != 1000 {
		t.Errorf("link anna: %s", refusal)
	}
	if len(a.runs) != 0 {
		t.Errorf("programs ran: %v", a.runs)
	}
}

func TestCreateUser(t *testing.T) {
	a := accountRig(t)
	refusal, r := a.change(opAccountCreate, accountRequest{Name: "files"})
	if refusal != refusalNone || r.Users[0].Name != "files" || r.Users[0].Extra {
		t.Fatalf("%s %+v", refusal, r)
	}
	if want := []string{"/usr/sbin/useradd --create-home --home-dir /home/files --shell /bin/bash --user-group --comment Oarfish user files"}; !slices.Equal(a.runs, want) {
		t.Errorf("ran %q", a.runs)
	}
	if fi, err := os.Stat(a.path("/home/files")); err != nil || fi.Mode().Perm() != 0o700 {
		t.Errorf("home %v %v", fi, err)
	}
}

func TestCreateRefuses(t *testing.T) {
	a := accountRig(t)
	if err := os.Mkdir(a.path("/home/left"), 0o700); err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]string{"anna": refusalAccountTaken, "video": refusalAccountTaken, "left": refusalAccountTaken,
		"oarfish-me": refusalAccountName, "Files": refusalAccountName, "-x": refusalAccountName, "a b": refusalAccountName, "../x": refusalAccountName} {
		if got, _ := a.change(opAccountCreate, accountRequest{Name: name}); got != want {
			t.Errorf("%q: %s", name, got)
		}
	}
	if len(a.runs) != 0 {
		t.Errorf("programs ran: %v", a.runs)
	}
}

// A user that the system's defaults put into another group, or a program that
// failed half way, leaves no user behind.
func TestCreateTakesBack(t *testing.T) {
	for why, add := range map[string]func(a *accountTree, name string) int{
		"another group": func(a *accountTree, name string) int {
			data, _ := os.ReadFile(a.path("/etc/group"))
			a.put("/etc/group", strings.Replace(string(data), "video:x:44:", "video:x:44:"+name, 1))
			a.more("/etc/passwd", name+":x:1010:1010::/home/"+name+":/bin/bash\n")
			a.more("/etc/group", name+":x:1010:\n")
			os.Mkdir(a.path("/home/"+name), 0o755)
			return 0
		},
		"half way": func(a *accountTree, name string) int {
			a.more("/etc/passwd", name+":x:1010:1010::/home/"+name+":/bin/bash\n")
			return 1
		},
	} {
		a := accountRig(t)
		a.add = func(name string) int { return add(a, name) }
		if got, _ := a.change(opAccountCreate, accountRequest{Name: "files"}); got != refusalAccountCreate {
			t.Errorf("%s: %s", why, got)
		}
		if found, _ := a.named("/etc/passwd", "files"); found {
			t.Errorf("%s: the user stayed", why)
		}
	}
}

func TestCreateResumes(t *testing.T) {
	a := accountRig(t)
	a.add("files")
	if got, _ := a.change(opAccountCreate, accountRequest{Name: "files"}); got != refusalAccountTaken {
		t.Errorf("without the mark: %s", got)
	}
	if got, _ := a.change(opAccountCreate, accountRequest{Name: "files", Resume: true}); got != refusalNone || len(a.runs) != 0 {
		t.Errorf("whole user: %s %v", got, a.runs)
	}
	a = accountRig(t)
	a.more("/etc/passwd", "files:x:1010:1010::/home/files:/bin/bash\n") // no home, no group
	if got, _ := a.change(opAccountCreate, accountRequest{Name: "files", Resume: true}); got != refusalNone || len(a.runs) != 2 {
		t.Errorf("half a user: %s %v", got, a.runs)
	}
}

var anna = accountRequest{Name: "anna", UID: 1000}

func (a *accountTree) keysText() string {
	data, _ := os.ReadFile(a.path("/home/anna/.ssh/authorized_keys"))
	return string(data)
}

func TestKeysAreAddedAndRemoved(t *testing.T) {
	a := accountRig(t)
	v := keyVectors(t).Keys
	refusal, r := a.change(opAccountKeys, anna)
	if refusal != refusalNone || len(r.Keys) != 0 || r.Revision == "" || r.SSH.Password || !r.SSH.Standard {
		t.Fatalf("empty: %s %+v", refusal, r)
	}
	if _, err := os.Stat(a.path("/home/anna/.ssh")); err == nil {
		t.Error("reading made the folder")
	}
	q := anna
	q.Key = v[0].Key
	if got, _ := a.change(opAccountKeyAdd, q); got != refusalPasswordRequired {
		t.Fatalf("a user that Oarfish did not make: %s", got)
	}
	q.Made = true // but it is in the group sudo by now
	if got, _ := a.change(opAccountKeyAdd, q); got != refusalPasswordRequired {
		t.Fatalf("a user of another group: %s", got)
	}
	q.Guarded = true
	refusal, r = a.change(opAccountKeyAdd, q)
	if refusal != refusalNone || len(r.Keys) != 1 || r.Keys[0].Comment != "laptop" || a.keysText() != v[0].Key+"\n" {
		t.Fatalf("add: %s %+v %q", refusal, r, a.keysText())
	}
	for p, mode := range map[string]os.FileMode{"/home/anna/.ssh": 0o700, "/home/anna/.ssh/authorized_keys": 0o600} {
		if fi, err := os.Stat(a.path(p)); err != nil || fi.Mode().Perm() != mode {
			t.Errorf("%s: %v %v", p, fi, err)
		}
	}
	if got, _ := a.change(opAccountKeyAdd, q); got != refusalAlreadyInState {
		t.Errorf("twice: %s", got)
	}
	first := r.Keys[0].Fingerprint
	// Lines of others stay as they are, also one without a line end.
	const others = "# mine\n\n  not a key\nfrom=\"10.0.0.0/8 ,x\" "
	a.put("/home/anna/.ssh/authorized_keys", v[0].Key+"\n"+others+v[3].Key)
	refusal, r = a.change(opAccountKeys, anna)
	if refusal != refusalNone || len(r.Keys) != 2 || !r.Keys[1].Options || !r.Other {
		t.Fatalf("others: %s %+v", refusal, r)
	}
	del := anna
	del.Fingerprint, del.Revision = first, strings.Repeat("0", 32)
	if got, _ := a.change(opAccountKeyRemove, del); got != refusalAccountChanged {
		t.Errorf("an old view: %s", got)
	}
	del.Revision = r.Revision
	refusal, r = a.change(opAccountKeyRemove, del)
	if refusal != refusalNone || len(r.Keys) != 1 || a.keysText() != others+v[3].Key {
		t.Fatalf("remove: %s %q", refusal, a.keysText())
	}
	del.Revision = r.Revision
	if got, _ := a.change(opAccountKeyRemove, del); got != refusalAccountKeyUnknown {
		t.Errorf("again: %s", got)
	}
	q.Key = v[0].Key
	if got, _ := a.change(opAccountKeyAdd, q); got != refusalNone || a.keysText() != others+v[3].Key+"\n"+v[0].Key+"\n" {
		t.Errorf("after a line without an end: %s %q", got, a.keysText())
	}
}

// Nothing is followed and nothing unsafe is written into.
func TestKeysRefuseAnUnsafeHome(t *testing.T) {
	q := anna
	q.Key, q.Guarded = keyVectors(t).Keys[0].Key, true
	for why, f := range map[string]func(a *accountTree){
		"the folder is a link": func(a *accountTree) {
			os.Mkdir(a.path("/home/dora/.ssh"), 0o700)
			os.Symlink(a.path("/home/dora/.ssh"), a.path("/home/anna/.ssh"))
		},
		"the file is a link": func(a *accountTree) {
			a.put("/home/anna/.ssh/x", "")
			os.Symlink("x", a.path("/home/anna/.ssh/authorized_keys"))
		},
		"the home is open": func(a *accountTree) { os.Chmod(a.path("/home/anna"), 0o770) },
		"the folder is open": func(a *accountTree) {
			os.Mkdir(a.path("/home/anna/.ssh"), 0o700)
			os.Chmod(a.path("/home/anna/.ssh"), 0o777)
		},
		"a file in place of the folder": func(a *accountTree) { a.put("/home/anna/.ssh", "") },
		"too large":                     func(a *accountTree) { a.put("/home/anna/.ssh/authorized_keys", strings.Repeat("#", maxKeysFile+1)) },
	} {
		a := accountRig(t)
		f(a)
		if got, _ := a.change(opAccountKeyAdd, q); got != refusalAccountHome {
			t.Errorf("%s: %s", why, got)
		}
	}
}

func TestKeysNeedTheLinkedUserAndAnUsualServer(t *testing.T) {
	a := accountRig(t)
	if got, _ := a.change(opAccountKeys, accountRequest{Name: "anna", UID: 1003}); got != refusalAccountUnknown {
		t.Errorf("another number: %s", got)
	}
	a.sshd = "pubkeyauthentication yes\nauthorizedkeysfile /etc/ssh/keys/%u\npasswordauthentication yes\nallowusers bert\n"
	refusal, r := a.change(opAccountKeys, anna)
	if refusal != refusalNone || r.SSH.Standard || !r.SSH.Password || !r.SSH.Limited {
		t.Errorf("another file: %s %+v", refusal, r)
	}
	q := anna
	q.Key, q.Guarded = keyVectors(t).Keys[0].Key, true
	if got, _ := a.change(opAccountKeyAdd, q); got != refusalAccountSSH {
		t.Errorf("a key nobody reads: %s", got)
	}
	// ADR 0028 W7: keys can be added before the server is there.
	os.Remove(a.path(sshdTool))
	if got, r := a.change(opAccountKeys, anna); got != refusalNone || !r.SSH.Standard || r.SSH.Password {
		t.Errorf("no server: %s", got)
	}
}

func TestAccountRequestForms(t *testing.T) {
	good := accountRequest{Name: "anna", UID: 1000}
	bad := good
	bad.UID = 0
	extra := good
	extra.Key = "x"
	for _, c := range []struct {
		op   string
		q    accountRequest
		want bool
	}{{opAccountUsers, accountRequest{}, true}, {opAccountUsers, good, false}, {opAccountLink, accountRequest{Name: "anna"}, true},
		{opAccountLink, good, false}, {opAccountKeys, good, true}, {opAccountKeys, bad, false}, {opAccountKeys, extra, false},
		{opAccountKeyAdd, extra, true}, {opAccountKeyAdd, good, false}, {opAccountKeyRemove, extra, false},
		{opAccountCreate, accountRequest{Name: "Anna"}, false}, {"account.unlink", accountRequest{}, false}} {
		if c.q.valid(c.op) != c.want {
			t.Errorf("%s %+v", c.op, c.q)
		}
	}
}
