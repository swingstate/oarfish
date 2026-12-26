package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type accountStore struct {
	*rig
	refusal string
	extra   bool
	silent  bool
	keys    []accountKey
	works   []workerRequest
}

const (
	testFP    = "SHA256:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"
	testFP2   = "SHA256:BBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBB"
	testRev   = "00000000000000000000000000000000"
	testKeyIn = "ssh-ed25519 AAAA laptop-of-anna"
)

// accountStoreRig is a broker with a fake worker that knows the user anna.
func accountStoreRig(t *testing.T) *accountStore {
	t.Helper()
	s := &accountStore{rig: newRig(t)}
	s.onRun = func(r *rig) {
		paths, _ := filepath.Glob(filepath.Join(s.requestsDir(), "*.json"))
		for _, p := range paths {
			data, err := os.ReadFile(p)
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(string(data), testPassword) {
				t.Error("the request of the worker carries the password")
			}
			var q workerRequest
			if err := json.Unmarshal(data, &q); err != nil || q.Account == nil {
				t.Fatal(err, string(data))
			}
			s.works = append(s.works, q)
			if s.silent {
				return
			}
			res := map[string]any{"v": 1, "correlation_id": q.CorrelationID, "op": q.Op, "class": q.Class, "code": "success",
				"catalogue_version": catalogueVersion, "worker_version": "worker-30", "refusal": "none"}
			f := accountFacts{Users: []accountUser{{Name: "anna", UID: 1000, Extra: s.extra}}}
			switch q.Op {
			case opAccountLink, opAccountCreate:
				f.Users[0].Name = q.Account.Name
			case opAccountKeyAdd:
				s.keys = append(s.keys, accountKey{Kind: "ssh-ed25519", Fingerprint: testFP2, Comment: "laptop-of-anna"})
			case opAccountKeyRemove:
				s.keys = nil
			}
			if strings.HasPrefix(q.Op, "account.key") {
				f.Keys, f.Revision, f.SSH = s.keys, testRev, &accountSSH{Standard: true}
			}
			if s.refusal != "" {
				res["refusal"] = s.refusal
			} else {
				res["account"] = f
			}
			line, _ := json.Marshal(res)
			s.putResult(t, q.CorrelationID, string(line)+"\n")
		}
	}
	return s
}

func accountLine(op string, members ...string) string {
	m := map[string]any{"v": 1, "op": op, "correlation_id": testCID}
	if op != opAccountLinked {
		m["grant"] = testGrant
	}
	for i := 0; i+1 < len(members); i += 2 {
		m[members[i]] = members[i+1]
	}
	b, _ := json.Marshal(m)
	return string(b)
}

func (s *accountStore) want(t *testing.T, line string, want code) answer {
	t.Helper()
	a := s.ask(t, line)
	if a.Code != want {
		t.Fatalf("%s: %s, want %s", line, a.Code, want)
	}
	return a
}

// ORB-ONB-007: one user is linked; taking the link away changes nothing else.
func TestAccountIsLinkedAndUnlinked(t *testing.T) {
	s := accountStoreRig(t)
	if a := s.want(t, accountLine(opAccountLinked), codeSuccess); a.Account == nil || a.Account.Name != "" {
		t.Fatalf("%+v", a.Account)
	}
	s.want(t, accountLine(opAccountKeys), codeAccountNotLinked)
	s.want(t, accountLine(opAccountUnlink), codeAlreadyInState)
	if a := s.want(t, accountLine(opAccountUsers), codeSuccess); len(a.Account.Users) != 1 || a.Account.Users[0] != "anna" {
		t.Fatalf("%+v", a.Account)
	}
	s.want(t, accountLine(opAccountLink, "name", "../x"), codeAccountName)
	s.want(t, accountLine(opAccountCreate, "name", "Anna"), codeAccountName)
	s.want(t, accountLine(opAccountCreate, "name", "oarfish-x"), codeAccountName)
	if a := s.want(t, accountLine(opAccountLink, "name", "anna"), codeSuccess); a.Account.Name != "anna" || a.Account.Made {
		t.Fatalf("%+v", a.Account)
	}
	s.want(t, accountLine(opAccountCreate, "name", "files"), codeAccountLinked)
	if a := s.want(t, accountLine(opAccountLinked), codeSuccess); a.Account.Name != "anna" {
		t.Fatalf("%+v", a.Account)
	}
	n := len(s.works)
	s.want(t, accountLine(opAccountUnlink), codeSuccess)
	if len(s.works) != n || exists(filepath.Join(s.o.stateDir, accountFile)) {
		t.Error("unlinking ran a worker, or the file stayed")
	}
}

// Every change needs the grant of the administration mode.
func TestAccountNeedsTheMode(t *testing.T) {
	for _, line := range []string{accountLine(opAccountUsers), accountLine(opAccountLink, "name", "anna"), accountLine(opAccountCreate, "name", "files"),
		accountLine(opAccountUnlink), accountLine(opAccountKeys), accountLine(opAccountKeyAdd, "key", testKeyIn, "password", testPassword),
		accountLine(opAccountKeyRemove, "fingerprint", testFP, "revision", testRev)} {
		s := accountStoreRig(t)
		s.want(t, strings.Replace(line, testGrant, strings.Repeat("b", 64), 1), codeAdminRequired)
		if len(s.works) != 0 {
			t.Error("a worker ran")
		}
	}
}

// ORB-AUTH-006: a key for a user that Oarfish did not make needs the password
// at the broker, also with an open administration mode.
func TestKeyForAnotherUserNeedsThePassword(t *testing.T) {
	s := accountStoreRig(t)
	s.want(t, adminLine(opAdminEnroll, "password", testPassword), codeSuccess)
	s.want(t, accountLine(opAccountLink, "name", "anna"), codeSuccess)
	n := len(s.works)
	s.want(t, accountLine(opAccountKeyAdd, "key", testKeyIn, "password", ""), codePasswordRequired)
	s.want(t, accountLine(opAccountKeyAdd, "key", testKeyIn, "password", "wrong"), codeWrongPassword)
	if len(s.works) != n {
		t.Fatal("a worker ran without the password")
	}
	a := s.want(t, accountLine(opAccountKeyAdd, "key", testKeyIn, "password", testPassword), codeSuccess)
	if q := s.works[n].Account; !q.Guarded || q.Made || q.Name != "anna" || q.UID != 1000 || q.Key != testKeyIn {
		t.Errorf("work %+v", q)
	}
	if !a.Account.Password || len(a.Account.Keys) != 1 || !a.Account.Keys[0].Added {
		t.Errorf("answer %+v", a.Account)
	}
	// Wrong passwords wait like those of the administration mode.
	for range limiterFreeFails + 1 {
		s.ask(t, accountLine(opAccountKeyAdd, "key", testKeyIn, "password", "wrong"))
	}
	if a := s.ask(t, accountLine(opAccountKeyAdd, "key", testKeyIn, "password", testPassword)); a.Code == codeSuccess {
		t.Error("no limit on wrong passwords")
	}
}

func TestKeyForTheNewUser(t *testing.T) {
	s := accountStoreRig(t)
	if a := s.want(t, accountLine(opAccountCreate, "name", "files"), codeSuccess); !a.Account.Made {
		t.Fatalf("%+v", a.Account)
	}
	s.keys = []accountKey{{Kind: "ssh-rsa", Fingerprint: testFP}}
	a := s.want(t, accountLine(opAccountKeyAdd, "key", testKeyIn, "password", ""), codeSuccess)
	if q := s.works[len(s.works)-1].Account; q.Guarded || !q.Made {
		t.Errorf("work %+v", q)
	}
	if a.Account.Password || a.Account.Keys[0].Added || !a.Account.Keys[1].Added {
		t.Errorf("answer %+v", a.Account)
	}
	s.extra = true // the user was put into another group later
	if a := s.want(t, accountLine(opAccountKeys), codeSuccess); !a.Account.Password {
		t.Error("the page is not told to ask for the password")
	}
	if a := s.want(t, accountLine(opAccountKeyRemove, "fingerprint", testFP, "revision", testRev), codeSuccess); len(a.Account.Keys) != 0 {
		t.Errorf("answer %+v", a.Account)
	}
}

// A create whose worker did not answer leaves a mark, and the same name goes on.
func TestCreateIsMarked(t *testing.T) {
	s := accountStoreRig(t)
	s.silent = true
	if a := s.ask(t, accountLine(opAccountCreate, "name", "files")); a.Code == codeSuccess {
		t.Fatal("success without a result")
	}
	s.silent = false
	if a := s.want(t, accountLine(opAccountUsers), codeSuccess); a.Account.Name != "files" {
		t.Errorf("the page is not told: %+v", a.Account)
	}
	s.want(t, accountLine(opAccountCreate, "name", "files"), codeSuccess)
	if q := s.works[len(s.works)-1].Account; !q.Resume {
		t.Errorf("work %+v", q)
	}
}

// Every refusal of a worker reaches the service, and nothing of a person or a
// key stays: not in the record, the journal, the requests or the results.
func TestAccountRefusalsAndTraces(t *testing.T) {
	for _, c := range accountRefusals {
		s := accountStoreRig(t)
		s.want(t, accountLine(opAccountLink, "name", "anna"), codeSuccess)
		s.refusal = string(c)
		s.want(t, accountLine(opAccountKeyRemove, "fingerprint", testFP, "revision", testRev), c)
		s.want(t, accountLine(opAccountUnlink), codeSuccess)
		s.want(t, accountLine(opAccountCreate, "name", "files"), c)
		if exists(filepath.Join(s.o.stateDir, accountFile)) {
			t.Errorf("%s: the mark stayed", c)
		}
		filepath.Walk(s.o.stateDir, func(p string, i os.FileInfo, err error) error {
			if err == nil && i.Mode().IsRegular() {
				if data, _ := os.ReadFile(p); strings.Contains(string(data), "anna") || strings.Contains(string(data), "files\"") || strings.Contains(string(data), testFP) {
					t.Errorf("a trace in %s: %s", p, data)
				}
			}
			return nil
		})
	}
}

func TestAccountFactsAreChecked(t *testing.T) {
	good := `{"users":[{"name":"anna","uid":1000,"extra":false}],"keys":[{"kind":"ssh-rsa","fingerprint":"` + testFP + `","comment":"x"}],"revision":"` + testRev + `","ssh":{"standard":true,"password":false,"limited":false}}`
	if _, err := decodeAccountFacts(opAccountKeys, []byte(good)); err != nil {
		t.Fatal(err)
	}
	for _, c := range [][2]string{{`"uid":1000`, `"uid":0`}, {`"anna"`, `"an na"`}, {testFP, "SHA256:x"}, {`"comment":"x"`, `"comment":"\u001b[0m"`},
		{testRev, ""}, {`"users":[{"name":"anna","uid":1000,"extra":false}],`, ""}, {`"comment":"x"`, `"comment":"x","added":true`}, {`"standard"`, `"other"`}} {
		if _, err := decodeAccountFacts(opAccountKeys, []byte(strings.Replace(good, c[0], c[1], 1))); err == nil {
			t.Errorf("%s was accepted", c[1])
		}
	}
	if _, err := decodeAccountFacts(opAccountLink, []byte(good)); err == nil {
		t.Error("keys in the answer of a link")
	}
}
