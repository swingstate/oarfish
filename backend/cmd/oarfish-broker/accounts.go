package main

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// The user of the hardware at the root side (ADR 0021). The broker keeps the
// link, one name with its number, and starts a worker for everything that
// looks at the system. It also decides what a new key costs: for a user that
// Oarfish did not make, the password is checked here again, because a key for a
// user that can become root is root access that stays.
//
// A name, a key and its comment are in the answer to the service, in the
// request file and the result file, which are removed at once, and in the file
// of the link. They are not in the record and not in the journal.
const (
	classAccounts    = "accounts"
	classAccountKeys = "account-keys"

	opAccountLinked    = "account.linked"
	opAccountUsers     = "account.users"
	opAccountLink      = "account.link"
	opAccountCreate    = "account.create"
	opAccountUnlink    = "account.unlink"
	opAccountKeys      = "account.keys"
	opAccountKeyAdd    = "account.key_add"
	opAccountKeyRemove = "account.key_remove"

	accountFile   = "account.json"
	maxAccount    = 8 << 10
	maxAddedKeys  = 50
	maxAccountKey = 3 << 10
	maxAccountOut = 32 << 10
)

var accountRate = map[string]int{opAccountLinked: 240, opAccountUsers: 30, opAccountLink: 12, opAccountCreate: 6,
	opAccountUnlink: 12, opAccountKeys: 60, opAccountKeyAdd: 12, opAccountKeyRemove: 12}

func isAccountOp(op string) bool { _, ok := accountRate[op]; return ok }

var accountRefusals = []code{codeAccountName, codeAccountTaken, codeAccountUnknown, codeAccountCreate, codeAccountHome, codeAccountKey,
	codeAccountKeyWeak, codeAccountChanged, codeAccountFull, codeAccountKeyUnknown, codeAccountSSH, codeAccountFailed,
	codePasswordRequired, codeAlreadyInState}

var (
	accountNameForm = regexp.MustCompile(`^[a-z][a-z0-9-]{0,30}$`)
	systemNameForm  = regexp.MustCompile(`^[a-z_][a-z0-9_.-]{0,31}$`)
	fingerprintForm = regexp.MustCompile(`^SHA256:[A-Za-z0-9+/]{43}$`)
	revisionForm    = regexp.MustCompile(`^[0-9a-f]{32}$`)
)

// accountLink is account.json. Pending is the name of an account.create that
// has not ended; the other members are empty then.
type accountLink struct {
	Name    string   `json:"name,omitempty"`
	UID     int      `json:"uid,omitempty"`
	Made    bool     `json:"made,omitempty"`
	Added   []string `json:"added,omitempty"` // fingerprints of keys that Oarfish added
	Pending string   `json:"pending,omitempty"`
}

func (l accountLink) valid() bool {
	if l.Pending != "" {
		return accountNameForm.MatchString(l.Pending) && l.Name == "" && l.UID == 0 && !l.Made && l.Added == nil
	}
	return systemNameForm.MatchString(l.Name) && l.UID >= 1000 && l.UID < 60000 && len(l.Added) <= maxAddedKeys &&
		!slices.ContainsFunc(l.Added, func(f string) bool { return !fingerprintForm.MatchString(f) })
}

// accountWork is the member account of the worker's request.
type accountWork struct {
	Name        string `json:"name,omitempty"`
	UID         int    `json:"uid,omitempty"`
	Made        bool   `json:"made,omitempty"`
	Guarded     bool   `json:"guarded,omitempty"`
	Resume      bool   `json:"resume,omitempty"`
	Key         string `json:"key,omitempty"`
	Fingerprint string `json:"fingerprint,omitempty"`
	Revision    string `json:"revision,omitempty"`
}

// accountFacts is the member account of a result.
type accountFacts struct {
	Users    []accountUser `json:"users,omitempty"`
	Keys     []accountKey  `json:"keys,omitempty"`
	Revision string        `json:"revision,omitempty"`
	Other    bool          `json:"other,omitempty"`
	SSH      *accountSSH   `json:"ssh,omitempty"`
}

type accountUser struct {
	Name  string `json:"name"`
	UID   int    `json:"uid"`
	Extra bool   `json:"extra"`
}

type accountKey struct {
	Kind        string `json:"kind"`
	Fingerprint string `json:"fingerprint"`
	Comment     string `json:"comment"`
	Options     bool   `json:"options,omitempty"`
	Added       bool   `json:"added,omitempty"` // set by the broker
}

type accountSSH struct {
	Standard bool `json:"standard"`
	Password bool `json:"password"`
	Limited  bool `json:"limited"`
	Running  bool `json:"running"` // set by the broker
}

// accountAnswer is the member account of an answer. Name is the linked user,
// Users the names of the choice.
type accountAnswer struct {
	Name     string       `json:"name,omitempty"`
	Made     bool         `json:"made,omitempty"`
	Users    []string     `json:"users,omitempty"`
	Password bool         `json:"password,omitempty"` // a new key needs the password
	Keys     []accountKey `json:"keys,omitempty"`
	Revision string       `json:"revision,omitempty"`
	Other    bool         `json:"other,omitempty"`
	SSH      *accountSSH  `json:"ssh,omitempty"`
}

func accountText(s string, most int) bool {
	return len(s) <= most && strings.IndexFunc(s, func(r rune) bool { return r < ' ' || r > '~' }) < 0
}

// decodeAccountFacts checks what the worker says before any of it is used.
func decodeAccountFacts(op string, raw []byte) (*accountFacts, error) {
	var f accountFacts
	if !decodeInto(raw, &f) || len(f.Users) > 32 || len(f.Keys) > 50 {
		return nil, errResult
	}
	for _, u := range f.Users {
		if !systemNameForm.MatchString(u.Name) || u.UID < 1000 || u.UID > 59999 {
			return nil, errResult
		}
	}
	for _, k := range f.Keys {
		if k.Kind == "" || !accountText(k.Kind, 64) || !accountText(k.Comment, 64) || !fingerprintForm.MatchString(k.Fingerprint) || k.Added {
			return nil, errResult
		}
	}
	keys := op == opAccountKeys || op == opAccountKeyAdd || op == opAccountKeyRemove
	if keys != (f.SSH != nil) || keys != revisionForm.MatchString(f.Revision) || !keys && f.Keys != nil || op != opAccountUsers && len(f.Users) != 1 {
		return nil, errResult
	}
	return &f, nil
}

func (b *broker) readLink() (l accountLink, err error) {
	data, err := readSmallFile(filepath.Join(b.o.stateDir, accountFile), maxAccount)
	if errors.Is(err, os.ErrNotExist) {
		return accountLink{}, nil
	}
	if err != nil || !decodeInto(data, &l) || !l.valid() {
		return accountLink{}, errOperation
	}
	return l, nil
}

func (b *broker) writeLink(l accountLink) error {
	data, err := json.Marshal(l)
	if err != nil {
		return err
	}
	return writeAtomic(b.o.stateDir, accountFile, append(data, '\n'), true)
}

// sshRunning: the SSH server runs, or systemd listens for it.
func (b *broker) sshRunning() bool {
	for _, u := range []string{"ssh.service", "ssh.socket", "sshd.service"} {
		if raw, c := b.showRaw(u); c == "" && raw["ActiveState"] == "active" {
			return true
		}
	}
	return false
}

// accountOp runs an operation on the user of the hardware.
func (b *broker) accountOp(c Caller, req request) answer {
	if ok, refusal := b.policy.Allow(c, Operation(req.Op), ""); !ok {
		return answer{Code: refusal}
	}
	target := "account"
	counted := func(a answer) answer {
		b.recordFailed(req, b.rec.reject(req.Op, target, "-", a.Code))
		return a
	}
	refuse := func(code code) answer {
		b.recordWorker(req, target, code)
		return answer{Code: code}
	}
	if req.Op != opAccountLinked {
		if code := b.requireGrant(req); code != "" {
			return refuse(code)
		}
	}
	if ok, wait := b.takeNamedSlot(req.Op, accountRate[req.Op]); !ok {
		return counted(answer{Code: codeRateLimited, RetryAfterS: wait})
	}
	if req.Op == opAccountLinked {
		link, err := b.readLink()
		if err != nil {
			return counted(answer{Code: codeInternal})
		}
		return counted(answer{Code: codeSuccess, Account: &accountAnswer{Name: link.Name, Made: link.Made}})
	}
	// One operation at a time, whatever its class: they share the link.
	if !b.takeClass(classAccounts) {
		return refuse(codeBusy)
	}
	defer b.releaseClass(classAccounts)
	link, err := b.readLink()
	if req.Op == opAccountUnlink {
		// Also a file that cannot be read goes this way.
		if err == nil && link.Name == "" {
			return refuse(codeAlreadyInState)
		}
		if removeFile(b.o.stateDir, accountFile) != nil {
			return refuse(codeInternal)
		}
		return refuse(codeSuccess)
	}
	if err != nil {
		return refuse(codeInternal)
	}
	work := accountWork{}
	switch req.Op {
	case opAccountUsers:
	case opAccountLink, opAccountCreate:
		if link.Name != "" {
			return refuse(codeAccountLinked)
		}
		if form := map[bool]*regexp.Regexp{true: accountNameForm, false: systemNameForm}[req.Op == opAccountCreate]; !form.MatchString(req.Name) || strings.HasPrefix(req.Name, "oarfish") {
			return refuse(codeAccountName)
		}
		work.Name = req.Name
		work.Resume = req.Op == opAccountCreate && link.Pending == req.Name
	default:
		if link.Name == "" {
			return refuse(codeAccountNotLinked)
		}
		work.Name, work.UID, work.Made = link.Name, link.UID, link.Made
		work.Key, work.Fingerprint, work.Revision = req.Key, req.Fingerprint, req.Revision
	}
	if req.Op == opAccountKeyAdd {
		if !link.Made && req.Password == "" {
			return refuse(codePasswordRequired)
		}
		if req.Password != "" {
			if a, ok := b.checkAgain(req.Password); !ok {
				b.recordWorker(req, target, a.Code)
				return a
			}
			work.Guarded = true
		}
	}
	if req.Op == opAccountCreate {
		if b.packageRunning() { // a package may be making users of its own
			return refuse(codeOSBusy)
		}
		if b.writeLink(accountLink{Pending: req.Name}) != nil {
			return refuse(codeInternal)
		}
	}
	facts, refusal := b.runAccount(req, work)
	if refusal != "" {
		// The mark stays when nobody knows how the worker ended.
		if req.Op == opAccountCreate && slices.Contains(accountRefusals, refusal) {
			b.recordFailed(req, removeFile(b.o.stateDir, accountFile))
		}
		return refuse(refusal)
	}
	out := &accountAnswer{}
	switch req.Op {
	case opAccountUsers:
		for _, u := range facts.Users {
			out.Users = append(out.Users, u.Name)
		}
		// The mark of a create that was cut short: the page offers the name again.
		out.Name = link.Pending
	case opAccountLink, opAccountCreate:
		u := facts.Users[0]
		if u.Name != req.Name {
			return refuse(codeResultInvalid)
		}
		link = accountLink{Name: u.Name, UID: u.UID, Made: req.Op == opAccountCreate}
		if b.writeLink(link) != nil {
			return refuse(codePartial)
		}
		out.Name, out.Made = link.Name, link.Made
	default:
		if req.Op != opAccountKeys {
			b.noteKeys(req, &link, facts)
		}
		out.Name, out.Made = link.Name, link.Made
		out.Password = !link.Made || facts.Users[0].Extra
		out.Keys, out.Revision, out.Other, out.SSH = facts.Keys, facts.Revision, facts.Other, facts.SSH
		for i := range out.Keys {
			out.Keys[i].Added = slices.Contains(link.Added, out.Keys[i].Fingerprint)
		}
		out.SSH.Running = b.sshRunning()
	}
	if req.Op == opAccountUsers || req.Op == opAccountKeys {
		return counted(answer{Code: codeSuccess, Account: out})
	}
	b.recordWorker(req, target, codeSuccess)
	return answer{Code: codeSuccess, Account: out}
}

// noteKeys keeps the list of the keys Oarfish added: the last key of the file
// after an add, and only those the file still has.
func (b *broker) noteKeys(req request, link *accountLink, facts *accountFacts) {
	if n := len(facts.Keys); req.Op == opAccountKeyAdd && n > 0 {
		link.Added = append(link.Added, facts.Keys[n-1].Fingerprint)
	}
	var kept []string
	for _, k := range facts.Keys {
		if slices.Contains(link.Added, k.Fingerprint) && !slices.Contains(kept, k.Fingerprint) {
			kept = append(kept, k.Fingerprint)
		}
	}
	link.Added = kept
	b.recordFailed(req, b.writeLink(*link))
}

// checkAgain checks the password against the broker's own verifier, with the
// limiter and the window of admin.open. It opens nothing.
func (b *broker) checkAgain(password string) (answer, bool) {
	b.admin.mu.Lock()
	defer b.admin.mu.Unlock()
	now, err := b.admin.boot()
	if err != nil {
		return answer{Code: codeInternal}, false
	}
	return b.admin.checkPassword(now, password, 1)
}

// runAccount starts the worker of the operation and waits for it.
func (b *broker) runAccount(req request, work accountWork) (*accountFacts, code) {
	op, ok := lookupOp(req.Op)
	if !ok {
		return nil, codeInternal
	}
	class, ok := lookupClass(op.Class)
	if !ok || b.ensureWorkerDirs() != nil {
		return nil, codeInternal
	}
	b.pruneFiles()
	unit := workerUnit(class.name)
	if running, ok := b.unitRunning(unit); !ok {
		return nil, codeInternal
	} else if running {
		return nil, codeBusy
	}
	switch err := b.writeRequest(workerRequest{Op: req.Op, Class: class.name, CorrelationID: req.CorrelationID, Account: &work}); {
	case errors.Is(err, errExists):
		return nil, codeBadRequest
	case err != nil:
		return nil, codeInternal
	}
	defer b.dropRun(req.CorrelationID)
	r, err := b.systemdRun(class)
	if err != nil || r.TimedOut || r.Exit != 0 {
		return nil, codeInternal
	}
	res, refusal := b.awaitWorker(req, class, unit)
	if refusal == "" && res.Refusal != refusalNone {
		refusal = code(res.Refusal)
	}
	return res.Account, refusal
}

// accountsArgv is the vector of the two classes (ADR 0021, section 4 and A1).
// accounts runs useradd, which writes the user files in /etc and makes the
// home directory: it may give files away and change their mode. account-keys may
// become another user and has no other right: root without capabilities cannot
// even look into a home directory of mode 0700. It lacks NoNewPrivileges= for
// the reason of the writing class of Files, and its thread sets it itself.
// Neither hides /home, which is what they work on.
func accountsArgv(c workerClass) []string {
	a := []string{
		"--unit=" + workerUnit(c.name),
		"--collect",
		"--quiet",
		"--no-ask-password",
		"--service-type=exec",
	}
	p := func(kv string) { a = append(a, "--property="+kv) }
	p("User=root")
	p("Group=root")
	p("UMask=0027")
	if c.name == classAccounts {
		p("NoNewPrivileges=yes")
		p("CapabilityBoundingSet=CAP_CHOWN CAP_FOWNER")
	} else {
		p("CapabilityBoundingSet=CAP_SETUID CAP_SETGID")
	}
	p("AmbientCapabilities=")
	p("ProtectSystem=strict")
	p("PrivateTmp=yes")
	p("PrivateDevices=yes")
	p("PrivateNetwork=yes")
	p("ProtectKernelTunables=yes")
	p("ProtectKernelModules=yes")
	p("ProtectKernelLogs=yes")
	p("ProtectControlGroups=yes")
	p("ProtectClock=yes")
	p("ProtectHostname=yes")
	p("RestrictNamespaces=yes")
	p("RestrictRealtime=yes")
	p("LockPersonality=yes")
	p("MemoryDenyWriteExecute=yes")
	p("RestrictAddressFamilies=AF_UNIX")
	p("IPAddressDeny=any")
	p("SystemCallArchitectures=native")
	p("SystemCallFilter=@system-service")
	p("SystemCallErrorNumber=EPERM")
	p("ReadWritePaths=" + stateDir + "/" + resultsDirName)
	if c.name == classAccounts {
		p("ReadWritePaths=/etc")
	}
	p("ReadWritePaths=/home")
	p("TasksMax=16")
	p("MemoryMax=" + c.memoryMax)
	p("RuntimeMaxSec=" + c.runtimeMax)
	return append(a, "--", workerProgram, c.name)
}
