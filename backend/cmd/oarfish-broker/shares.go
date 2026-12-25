package main

import (
	"encoding/json"
	"errors"
	"net/netip"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// Network shares at the root side (ADR 0020): SMB and NFSv4 shares of another
// machine, mounted at /mnt/<name>. The broker keeps the list, writes the file
// with the password, and starts the worker of the class shares, which writes the
// mount unit and has systemd mount it. The password is in the request of the
// service to the broker and in that file, and nowhere else: not in the request
// to the worker, not in a result, the record or the journal.
const (
	classShares = "shares"

	opSharesList    = "shares.list"
	opSharesAdd     = "shares.add"
	opSharesRemove  = "shares.remove"
	opSharesMount   = "shares.mount"
	opSharesUnmount = "shares.unmount"

	sharesFile = "shares.json"
	sharesDir  = "shares" // the credential files, 0700
	maxShares  = 8
)

var sharesRate = map[string]int{opSharesList: 120, opSharesAdd: 6, opSharesRemove: 12, opSharesMount: 12, opSharesUnmount: 12}

func isShareOp(op string) bool { _, ok := sharesRate[op]; return ok }

var shareRefusals = []code{codeShareHost, codeShareUnreachable, codeShareMountFailed, codeShareToolMissing, codeNameTaken,
	codeNameInvalid, codeVolumeInUse, codeShareFailed, codeOSBusy}

// The forms of what a person types. Nothing of them can add a line to a unit or
// a credential file, start a specifier (%) or end a path early.
var (
	shareNameForm = regexp.MustCompile(`^[a-z][a-z0-9-]{0,30}$`)
	shareHostForm = regexp.MustCompile(`^[A-Za-z0-9]([A-Za-z0-9.-]{0,251}[A-Za-z0-9])?$`)
	smbShareForm  = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,80}\$?$`)
	nfsPathForm   = regexp.MustCompile(`^(/[A-Za-z0-9_.-]{1,60}){1,16}$`)
	shareUserForm = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_.@-]{0,63}$`)
)

// shareEntry is one share of shares.json, and of the list the service gets.
// Mounted is read from the mount table when asked, and is never stored.
type shareEntry struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Kind    string `json:"kind"`
	Host    string `json:"host"`
	Share   string `json:"share"`
	User    string `json:"user,omitempty"`
	Mounted bool   `json:"mounted,omitempty"`
}

// valid checks an entry from a request or from the file.
func (s shareEntry) valid() bool {
	if !shareNameForm.MatchString(s.Name) || !shareHostForm.MatchString(s.Host) {
		return false
	}
	// A name of digits and dots is an address and must be a whole one.
	if strings.Trim(s.Host, "0123456789.") == "" {
		if a, err := netip.ParseAddr(s.Host); err != nil || !a.Is4() {
			return false
		}
	}
	switch s.Kind {
	case "smb":
		return smbShareForm.MatchString(s.Share) && s.Share != "." && s.Share != ".." && (s.User == "" || shareUserForm.MatchString(s.User))
	case "nfs":
		return nfsPathForm.MatchString(s.Share) && !slices.ContainsFunc(strings.Split(s.Share[1:], "/"), func(e string) bool { return e == "." || e == ".." }) && s.User == ""
	}
	return false
}

// shareFSTypes are what the mount table names for a share of each kind.
var shareFSTypes = map[string][]string{"smb": {"cifs", "smb3"}, "nfs": {"nfs4"}}

func (b *broker) readShares() ([]shareEntry, error) {
	data, err := readSmallFile(filepath.Join(b.o.stateDir, sharesFile), maxStorageFile)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	var out []shareEntry
	if err != nil || !decodeInto(data, &out) || len(out) > maxShares ||
		slices.ContainsFunc(out, func(s shareEntry) bool { return !storageIDForm.MatchString(s.ID) || !s.valid() }) {
		return nil, errOperation
	}
	return out, nil
}

func (b *broker) writeShares(s []shareEntry) error {
	for i := range s {
		s[i].Mounted = false
	}
	data, err := json.Marshal(s)
	if err != nil {
		return err
	}
	return writeAtomic(b.o.stateDir, sharesFile, append(data, '\n'), true)
}

// markMounted reads the mount table: a share is mounted when the last mount at
// its place is of the file system of its kind. It does not touch the place
// itself, which would hang on a server that stopped answering.
func (b *broker) markMounted(shares []shareEntry) {
	data, err := os.ReadFile(b.o.mountinfo)
	if err != nil {
		return
	}
	last := map[string]string{}
	for _, line := range strings.Split(string(data), "\n") {
		left, right, ok := strings.Cut(line, " - ")
		l, r := strings.Fields(left), strings.Fields(right)
		if ok && len(l) > 4 && len(r) > 0 {
			last[l[4]] = r[0]
		}
	}
	for i := range shares {
		shares[i].Mounted = slices.Contains(shareFSTypes[shares[i].Kind], last["/mnt/"+shares[i].Name])
	}
}

// mountedShares are the names a files worker may enter (ADR 0020, F-3 widened).
func (b *broker) mountedShares() []string {
	shares, err := b.readShares()
	if err != nil {
		return nil
	}
	b.markMounted(shares)
	var out []string
	for _, s := range shares {
		if s.Mounted {
			out = append(out, s.Name)
		}
	}
	return out
}

func (b *broker) credPath(id string) string {
	return filepath.Join(b.o.stateDir, sharesDir, id+".cred")
}

func (b *broker) writeCredential(id, user, password string) error {
	dir := filepath.Join(b.o.stateDir, sharesDir)
	if err := ensurePrivateDir(dir); err != nil {
		return err
	}
	return writeAtomic(dir, id+".cred", []byte("username="+user+"\npassword="+password+"\n"), true)
}

// dropCredential removes the file. Writing over it first would not reach the
// old blocks of a flash card.
func (b *broker) dropCredential(id string) error {
	return removeFile(filepath.Join(b.o.stateDir, sharesDir), id+".cred")
}

// sharesOp runs an operation on network shares.
func (b *broker) sharesOp(c Caller, req request) answer {
	if ok, refusal := b.policy.Allow(c, Operation(req.Op), ""); !ok {
		return answer{Code: refusal}
	}
	target := "worker/" + classShares
	counted := func(a answer) answer {
		b.recordFailed(req, b.rec.reject(req.Op, target, "-", a.Code))
		return a
	}
	if code := b.checkFiles(req); code != "" {
		return counted(answer{Code: code})
	}
	if req.Op == opSharesList {
		if ok, wait := b.takeNamedSlot(req.Op, sharesRate[req.Op]); !ok {
			return counted(answer{Code: codeRateLimited, RetryAfterS: wait})
		}
		shares, err := b.readShares()
		if err != nil {
			return counted(answer{Code: codeInternal})
		}
		b.markMounted(shares)
		if shares == nil {
			shares = []shareEntry{}
		}
		return counted(answer{Code: codeSuccess, Shares: &shares})
	}
	refuse := func(code code) answer {
		b.recordWorker(req, target, code)
		return answer{Code: code}
	}
	if code := b.requireGrant(req); code != "" {
		return refuse(code)
	}
	class, ok := lookupClass(classShares)
	if !ok {
		return refuse(codeInternal)
	}
	if !b.takeClass(class.name) {
		return refuse(codeBusy)
	}
	defer b.releaseClass(class.name)
	if b.ensureWorkerDirs() != nil {
		return refuse(codeInternal)
	}
	if b.packageRunning() {
		return refuse(codeOSBusy)
	}
	unit := workerUnit(class.name)
	if running, ok := b.unitRunning(unit); !ok {
		return refuse(codeInternal)
	} else if running {
		return refuse(codeBusy)
	}
	shares, err := b.readShares()
	if err != nil {
		return refuse(codeInternal)
	}
	var entry shareEntry
	at := -1
	if req.Op == opSharesAdd {
		entry = shareEntry{ID: newCID() + newCID(), Name: req.Name, Kind: req.Kind, Host: req.Host, Share: req.Share, User: req.User}
		kept, err := b.readVolumes()
		switch {
		case err != nil || !storageIDForm.MatchString(entry.ID):
			return refuse(codeInternal)
		case !shareNameForm.MatchString(entry.Name):
			return refuse(codeNameInvalid)
		// A password without a user, a line end in it, or a user without one.
		case !entry.valid(), (req.User == "") != (req.Password == ""), strings.ContainsAny(req.Password, "\n\r\x00"):
			return refuse(codeBadRequest)
		case len(shares) >= maxShares:
			return refuse(codeShareFailed)
		case slices.ContainsFunc(shares, func(s shareEntry) bool { return s.Name == entry.Name }),
			slices.ContainsFunc(kept, func(k keptVolume) bool { return k.Name == entry.Name }):
			return refuse(codeNameTaken)
		}
	} else {
		at = slices.IndexFunc(shares, func(s shareEntry) bool { return s.ID == req.ID })
		if at < 0 {
			return refuse(codeShareUnknown)
		}
		entry = shares[at]
	}
	if ok, wait := b.takeNamedSlot(req.Op, sharesRate[req.Op]); !ok {
		return counted(answer{Code: codeRateLimited, RetryAfterS: wait})
	}
	b.pruneFiles()
	// The entry is written before the worker runs: a unit is never without one,
	// whatever happens to the worker or to this program.
	if req.Op == opSharesAdd {
		if entry.User != "" && b.writeCredential(entry.ID, entry.User, req.Password) != nil {
			return refuse(codeInternal)
		}
		if b.writeShares(append(shares, entry)) != nil {
			b.recordFailed(req, b.dropCredential(entry.ID))
			return refuse(codeInternal)
		}
	}
	refusal := b.runShares(req, class, unit, entry)
	switch {
	case refusal != "":
		// The worker takes back what it made when it says why. When it did not
		// answer, the entry stays, so that the share can be removed.
		if req.Op == opSharesAdd && slices.Contains(shareRefusals, refusal) {
			b.recordFailed(req, b.writeShares(shares))
			b.recordFailed(req, b.dropCredential(entry.ID))
		}
		return refuse(refusal)
	case req.Op == opSharesRemove:
		if b.writeShares(slices.Delete(shares, at, at+1)) != nil || b.dropCredential(entry.ID) != nil {
			return refuse(codePartial)
		}
	}
	b.recordWorker(req, target, codeSuccess)
	return answer{Code: codeSuccess}
}

// runShares starts the worker for one share and waits for it.
func (b *broker) runShares(req request, class workerClass, unit string, entry shareEntry) code {
	entry.Mounted = false
	switch err := b.writeRequest(workerRequest{Op: req.Op, Class: class.name, CorrelationID: req.CorrelationID, Share: &entry}); {
	case errors.Is(err, errExists):
		return codeBadRequest
	case err != nil:
		return codeInternal
	}
	defer b.dropRun(req.CorrelationID)
	r, err := b.systemdRun(class)
	if err != nil || r.TimedOut || r.Exit != 0 {
		return codeInternal
	}
	res, refusal := b.awaitWorker(req, class, unit)
	if refusal == "" && res.Refusal != refusalNone {
		refusal = code(res.Refusal)
	}
	return refusal
}
