package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type shareStore struct {
	*rig
	refusal string
	works   []workerRequest
	n       int
}

func shareRig(t *testing.T) *shareStore {
	t.Helper()
	s := &shareStore{rig: newFilesRig(t)}
	s.answerShares(t)
	return s
}

// answerShares lets the workers of the class shares answer.
func (s *shareStore) answerShares(t *testing.T) {
	t.Helper()
	s.o.mountinfo = filepath.Join(t.TempDir(), "mountinfo")
	s.onRun = func(r *rig) {
		paths, _ := filepath.Glob(filepath.Join(s.requestsDir(), "*.json"))
		for _, p := range paths {
			cid := strings.TrimSuffix(filepath.Base(p), ".json")
			if exists(filepath.Join(s.resultsDir(), cid+".json")) {
				continue
			}
			data, err := os.ReadFile(p)
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(string(data), "secret") {
				t.Error("the request of the worker carries the password")
			}
			var q workerRequest
			if err := json.Unmarshal(data, &q); err != nil {
				t.Fatal(err)
			}
			if q.Share == nil {
				continue
			}
			s.works = append(s.works, q)
			refusal := "none"
			if s.refusal != "" {
				refusal = s.refusal
			}
			s.putResult(t, cid, `{"v":1,"correlation_id":"`+cid+`","op":"`+q.Op+`","class":"shares","code":"success","catalogue_version":30,"worker_version":"worker-30","refusal":"`+refusal+`"}`+"\n")
		}
	}
}

func addShare(name, kind, host, share, user, password string) string {
	q := func(s string) string { b, _ := json.Marshal(s); return string(b) }
	return `{"v":1,"op":"shares.add","correlation_id":"` + testCID + `","grant":"` + testGrant + `","name":` + q(name) + `,"kind":` + q(kind) +
		`,"host":` + q(host) + `,"share":` + q(share) + `,"user":` + q(user) + `,"password":` + q(password) + `}`
}

func shareByID(op, id string) string {
	return `{"v":1,"op":"` + op + `","correlation_id":"` + testCID + `","grant":"` + testGrant + `","id":"` + id + `"}`
}

const listShares = `{"v":1,"op":"shares.list","correlation_id":"` + testCID + `"}`

// ORB-FIL-008: the password is in the credential file, mode 0600, and in no
// request of the worker, list or record.
func TestShareIsAddedListedAndRemoved(t *testing.T) {
	s := shareRig(t)
	if a := s.ask(t, addShare("nas", "smb", "nas.lan", "media", "anna", "secret")); a.Code != codeSuccess {
		t.Fatalf("add: %s", a.Code)
	}
	a := s.ask(t, listShares)
	if a.Code != codeSuccess || a.Shares == nil || len(*a.Shares) != 1 {
		t.Fatalf("list: %+v", a)
	}
	e := (*a.Shares)[0]
	if e.Mounted || e.Name != "nas" || e.Host != "nas.lan" || e.User != "anna" {
		t.Errorf("entry %+v", e)
	}
	fi, err := os.Stat(filepath.Join(s.o.stateDir, sharesDir, e.ID+".cred"))
	if err != nil || fi.Mode().Perm()&0o077 != 0 {
		t.Fatalf("credential file: %v %v", fi, err)
	}
	filepath.Walk(s.o.stateDir, func(p string, i os.FileInfo, err error) error {
		if err == nil && i.Mode().IsRegular() && !strings.HasSuffix(p, ".cred") {
			if data, _ := os.ReadFile(p); strings.Contains(string(data), "secret") {
				t.Errorf("the password is in %s", p)
			}
		}
		return nil
	})
	writeFile(t, s.o.mountinfo, "40 1 0:50 / /mnt/nas rw shared:1 - autofs x rw\n41 40 0:51 / /mnt/nas rw shared:2 - cifs //nas.lan/media rw\n", 0o644)
	if got := s.mountedShares(); len(got) != 1 || got[0] != "nas" {
		t.Errorf("mounted shares %v", got)
	}
	if a := s.ask(t, addShare("nas", "nfs", "10.0.0.2", "/srv/x", "", "")); a.Code != codeNameTaken {
		t.Errorf("a second share of that name: %s", a.Code)
	}
	if a := s.ask(t, shareByID(opSharesRemove, e.ID)); a.Code != codeSuccess {
		t.Fatalf("remove: %s", a.Code)
	}
	if exists(filepath.Join(s.o.stateDir, sharesDir, e.ID+".cred")) || len(s.mountedShares()) != 0 {
		t.Error("the password or the entry stayed")
	}
}

// A refused mount leaves neither an entry nor a password.
func TestRefusedShareLeavesNothing(t *testing.T) {
	s := shareRig(t)
	s.refusal = string(codeShareMountFailed)
	if a := s.ask(t, addShare("nas", "smb", "nas.lan", "media", "anna", "secret")); a.Code != codeShareMountFailed {
		t.Fatalf("add: %s", a.Code)
	}
	left, _ := filepath.Glob(filepath.Join(s.o.stateDir, sharesDir, "*"))
	if a := s.ask(t, listShares); len(*a.Shares) != 0 || len(left) != 0 {
		t.Errorf("left %v %v", *a.Shares, left)
	}
}

// Nothing a person types can add a line or an option to a unit.
func TestShareForms(t *testing.T) {
	for _, c := range [][6]string{
		{"Nas", "smb", "nas", "media", "", ""},
		{"nas", "ftp", "nas", "media", "", ""},
		{"nas", "smb", "nas lan", "media", "", ""},
		{"nas", "smb", "nas,uid=0", "media", "", ""},
		{"nas", "smb", "999.1.1.1", "media", "", ""},
		{"nas", "smb", "nas", "me dia", "", ""},
		{"nas", "smb", "nas", "%h", "", ""},
		{"nas", "smb", "nas", "..", "", ""},
		{"nas", "nfs", "nas", "relative", "", ""},
		{"nas", "nfs", "nas", "/srv/../etc", "", ""},
		{"nas", "nfs", "nas", "/srv", "anna", "secret"},
		{"nas", "smb", "nas", "media", "anna", ""},
		{"nas", "smb", "nas", "media", "", "secret"},
		{"nas", "smb", "nas", "media", "anna", "a\nb"},
		{"nas", "smb", "nas", "media", "an\nna", "secret"},
	} {
		s := shareRig(t)
		if a := s.ask(t, addShare(c[0], c[1], c[2], c[3], c[4], c[5])); a.Code != codeBadRequest && a.Code != codeNameInvalid || len(s.works) != 0 {
			t.Errorf("%q: %s, %d workers", c, a.Code, len(s.works))
		}
	}
}
