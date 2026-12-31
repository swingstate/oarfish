package main

// The root side of publishing apps (ADR 0030 V5, V6, V7, V11; PUB1). The
// broker fixes the class of every app of the list (V5), checks the forms of
// what a person typed (V7) and the account rules of the extra login (V6),
// writes the password of a setup to a memory-backed file that the worker
// reads (like a share password, ADR 0020 N-6: never a member of the request
// to the worker, never in a result, the record or the journal), and starts
// the worker of the class containers-deploy. No request carries a port, an
// address, a path, an image or a line of configuration.
//
// The capability of V7 is publish.manage. The plugin that holds it (id
// "publish") comes with PUB2: until its entry of the compiled-in table and
// its manifest exist, checkForPlugin refuses every operation with
// plugin_unknown, and nothing can reach the worker through these operations.

import (
	"errors"
	"maps"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/swingstate/oarfish/backend/internal/owncontainer"
)

const (
	opPublishStatus        = "publish.status"
	opPublishSetup         = "publish.setup"
	opPublishAdd           = "publish.add"
	opPublishChange        = "publish.change"
	opPublishRemove        = "publish.remove"
	opPublishOff           = "publish.off"
	opPublishOn            = "publish.on"
	opPublishUnlock        = "publish.unlock"
	opPublishUpdate        = "publish.update"
	opPublishSecond        = "publish.second"
	opPublishSecondConfirm = "publish.secondconfirm"

	capPublishManage = "publish.manage"

	// publishPWPrefix and publishPWSuffix name the password file of a setup
	// in the grants directory, the RuntimeDirectory of the broker's unit: a
	// tmpfs, so a reboot leaves no password on disk. The broker writes the
	// file, the worker reads it by the same fixed rule (its correlation id,
	// never a path in the request) and both remove it; a stale file of a
	// broker that died is swept before every setup.
	publishPWPrefix = "publish-"
	publishPWSuffix = ".pw"
)

var publishRate = map[string]int{
	opPublishStatus:        60,
	opPublishSetup:         4,
	opPublishAdd:           12,
	opPublishChange:        12,
	opPublishRemove:        12,
	opPublishOff:           4,
	opPublishOn:            4,
	opPublishUnlock:        6,
	opPublishUpdate:        2,
	opPublishSecond:        6,
	opPublishSecondConfirm: 6,
}

func isPublishOp(op string) bool { _, ok := publishRate[op]; return ok }

// publishFollowed are the operations that take longer than one request (PUB2:
// the owner decision of PUB2): they start containers or answer one-time
// material, so the broker answers accepted and op.status follows them, as the
// deploys do. The others answer in one request.
var publishFollowed = map[string]bool{
	opPublishSetup:         true,
	opPublishOn:            true,
	opPublishUnlock:        true,
	opPublishUpdate:        true,
	opPublishSecond:        true,
	opPublishSecondConfirm: true,
}

// The refusals of V5, V6 and V7, named so that every one has a test.
const (
	codePublishNameInvalid  code = "publish_name_invalid"  // a base name, sub-name, user name or login of the wrong form
	codePublishPasswordWeak code = "publish_password_weak" // shorter than 12, longer than 72 bytes, or a line end or colon in it
	codePublishPasswordSame code = "publish_password_same" // matches the verifier of the Oarfish account (V6, ADR 0029 H3)
	codePublishAppNever     code = "publish_app_never"     // the class of the app is "never" (V5)
	codePublishLoginForced  code = "publish_login_forced"  // login "app" for a class that forces the extra login (V5)
)

// publishRefusals is the closed set of refusals the worker of publishing
// answers; decodeResult refuses any other word. Besides the words of V7 it
// holds the raw words the worker can answer from a publish operation: the
// engine words of the container list (engine_not_installed, engine_cli_failed,
// engine_output_invalid), the folder and memory words, and the words of the
// image pull of publish.setup and publish.update (second review of PUB1,
// D-C188 item 4: the set was incomplete, and the broker answered
// result_invalid instead of the refusal).
var publishRefusals = []code{
	codePublishNotSetup, codePublishAlreadySetup, codePublishNameTaken, codePublishNotPublished,
	codePublishAppUnknown, codePublishAppNotUp, codePublishMemoryLow, codePublishEngineMissing, codePublishFailed,
	codePublishOff, codePublishPasswordWrong, codePublishCodeInvalid, codePublishSecondPending,
	codeEngineMissing, codeEngineFailed, codeEngineOutput, codeImageDownload, codeNoMemoryLimit, codeBusy,
	codeAppFolder,
	codeImageRateLimited, codeImageAuth, codeImageLogin, codeImageMissing, codeImageArch, codeRegistryAway,
	codeRegistryTLS, codeNotEnoughSpace,
}

// The refusals the worker answers, named here so that both sides share the
// words (the worker defines the same strings).
const (
	codePublishNotSetup      code = "publish_not_setup"
	codePublishAlreadySetup  code = "publish_already_setup"
	codePublishNameTaken     code = "publish_name_taken"
	codePublishNotPublished  code = "publish_not_published"
	codePublishAppUnknown    code = "publish_app_unknown"
	codePublishAppNotUp      code = "publish_app_not_up"
	codePublishMemoryLow     code = "publish_memory_low"
	codePublishEngineMissing code = "publish_engine_missing"
	codePublishFailed        code = "publish_failed"
	// codePublishOff refuses a change while publishing is off (review PUB1,
	// blocker 1): publish.on switches it on again.
	codePublishOff code = "publish_off"
	// The refusals of the second factor (D-C185, PUB2): the password of the
	// extra login does not match, the one-time code does not match the
	// pending secret, and there is nothing to confirm.
	codePublishPasswordWrong code = "publish_password_wrong"
	codePublishCodeInvalid   code = "publish_code_invalid"
	codePublishSecondPending code = "publish_second_pending"
)

// maxPublishOut bounds the answer of publish.status and publish.setup.
const maxPublishOut = 8 << 10

// publishComponent is the state of one of the two hidden containers (V1,
// V11): whether it runs, and whether its image is the one this version of
// Oarfish names (the update check of V11).
type publishComponent struct {
	Running bool `json:"running"`
	Pinned  bool `json:"pinned"`
}

// publishAppState is one published app (V7, V11): its binding and whether
// the worker sees its container on its port.
type publishAppState struct {
	App   string `json:"app"`
	Sub   string `json:"sub"`
	Login string `json:"login"`
	Class string `json:"class"`
	Up    bool   `json:"up"`
}

// publishState is the answer of publish.status and publish.setup (V7). The
// provisioning URI of the second factor (V6) travels in the answer of
// publish.setup only: it is shown once and is in no record or journal line.
// Pending says that a second factor waits for its one code (PUB2). Classes is
// the table of V5, filled by the broker (PUB2): the page offers an app only
// when its class is not "never"; an app the table does not name is "never".
type publishState struct {
	Setup        bool              `json:"setup"`
	Base         string            `json:"base,omitempty"`
	User         string            `json:"user,omitempty"`
	Second       bool              `json:"second"`
	Off          bool              `json:"off"`
	Pending      bool              `json:"pending"`
	Proxy        publishComponent  `json:"proxy"`
	Login        publishComponent  `json:"login"`
	Apps         []publishAppState `json:"apps"`
	Classes      map[string]string `json:"classes,omitempty"`
	Provisioning string            `json:"provisioning,omitempty"`
}

// valid checks the forms of a publishState the worker answered.
func (s publishState) valid() bool {
	if !s.Setup && (s.Base != "" || s.User != "" || s.Second || s.Off || s.Pending || len(s.Apps) > 0 || s.Provisioning != "") {
		return false // nothing is set up, so nothing of a setup may be there
	}
	for app, class := range s.Classes {
		if !publishAppForm.MatchString(app) || len(s.Classes) > 64 {
			return false
		}
		switch class {
		case publishClassOwn, publishClassOwnOpen, publishClassForced, publishClassNever:
		default:
			return false
		}
	}
	if s.Setup && !publishBaseForm.MatchString(s.Base) {
		return false
	}
	if s.Setup && !publishUserForm.MatchString(s.User) {
		return false
	}
	if len(s.Apps) > 64 {
		return false
	}
	seen := map[string]bool{}
	for _, a := range s.Apps {
		if !publishSubForm.MatchString(a.Sub) || a.Sub == "auth" || seen[a.Sub] {
			return false
		}
		seen[a.Sub] = true
		if a.Login != publishLoginApp && a.Login != publishLoginExtra {
			return false
		}
		// Class is filled by the broker from its table of V5; the worker
		// does not send it.
		if a.Class != "" && a.Class != publishClassOwn && a.Class != publishClassOwnOpen && a.Class != publishClassForced {
			return false
		}
	}
	if s.Provisioning != "" && len(s.Provisioning) > 512 {
		return false
	}
	return true
}

// The classes of V5. An app the table does not name is "never", and a new app
// of the list is "never" until the table names it.
const (
	publishClassOwn     = "own"      // own login; the extra login is preselected and can be switched off
	publishClassOwnOpen = "own-open" // as own, and anyone can create an account
	publishClassForced  = "forced"   // the extra login is forced, no choice
	publishClassNever   = "never"    // not offered
)

// publishClasses is the table of V5 for the apps of the current list. Own
// containers are "forced" (publishClassOfOwn). Oarfish itself is never
// published: no name, port or template can express it, and its id is not in
// the list.
var publishClasses = map[string]string{
	"jellyfin":       publishClassOwn,
	"navidrome":      publishClassOwn,
	"audiobookshelf": publishClassOwn,
	"photoprism":     publishClassOwn,
	"paperless-ngx":  publishClassOwn,
	"immich":         publishClassOwn,
	"vaultwarden":    publishClassOwnOpen,
	"excalidraw":     publishClassForced,
	"uptime-kuma":    publishClassForced,
	"syncthing":      publishClassForced,
	"safebucket":     publishClassForced,
	"librechat":      publishClassForced,
	"adguard":        publishClassNever,
	"pihole":         publishClassNever,
	"home-assistant": publishClassNever,
}

// publishClassOf answers the class of an app id. The apps of the list come
// from the table; an own container is named oarfish-own-<name> (ADR 0023 D)
// and is classed "forced" (V5), the worker verifying that it exists;
// everything else is "never".
func publishClassOf(app string) string {
	if c, ok := publishClasses[app]; ok {
		return c
	}
	if name, ok := strings.CutPrefix(app, owncontainer.Prefix); ok && owncontainer.ValidName(name) {
		return publishClassForced
	}
	return publishClassNever
}

// The forms of what a person types (V6, V7). Nothing of them can add a line
// to the configuration or the users file.
var (
	// V7: a base name is a checked DNS name, lower case, at least two labels.
	publishBaseForm = regexp.MustCompile(`^([a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z]{2,63}$`)
	// V7: a sub-name is a single label of a-z0-9-, never "auth".
	publishSubForm = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)
	// V6: the user name of the extra login. No colon and no line end: the
	// users file separates its fields with a colon.
	publishUserForm = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.@-]{0,63}$`)
	// An app id of the list (ADR 0023).
	publishAppForm = regexp.MustCompile(`^[a-z0-9][a-z0-9+.-]{0,63}$`)
)

const (
	// V6: the password of the extra login has at least 12 characters.
	publishMinPassword = 12
	// bcrypt considers 72 bytes at most. A longer password is refused so
	// that no character is silently dropped (V6, stored only as a bcrypt
	// hash).
	publishMaxPassword = 72
)

// The logins of V7.
const (
	publishLoginApp   = "app"
	publishLoginExtra = "extra"
)

// publishPWPath is the memory-backed password file of a setup, by the fixed
// rule both sides share: the grants directory and the correlation id.
func publishPWPath(dir, cid string) string {
	return filepath.Join(dir, publishPWPrefix+cid+publishPWSuffix)
}

// checkPublishRequest answers the refusal of V5, V6 and V7 for a request, or
// "" when nothing refuses it. It reads and changes nothing.
func (b *broker) checkPublishRequest(req request) code {
	switch req.Op {
	case opPublishStatus, opPublishOff, opPublishOn, opPublishUnlock, opPublishUpdate:
		return ""
	case opPublishSecond:
		// The password of the extra login: the worker verifies it against
		// the bcrypt hash of its users file. The form only keeps the
		// memory-backed file line-based.
		if len(req.Password) == 0 || len(req.Password) > maxPassword || strings.ContainsAny(req.Password, "\n\r\x00:") {
			return codePublishPasswordWeak
		}
		return ""
	case opPublishSecondConfirm:
		if len(req.Password) == 0 || len(req.Password) > maxPassword || strings.ContainsAny(req.Password, "\n\r\x00:") {
			return codePublishPasswordWeak
		}
		if len(req.Code) != 6 || strings.Trim(req.Code, "0123456789") != "" {
			return codePublishCodeInvalid
		}
		return ""
	case opPublishSetup:
		switch {
		case !publishBaseForm.MatchString(req.Base):
			return codePublishNameInvalid
		case !publishUserForm.MatchString(req.User):
			return codePublishNameInvalid
		case len(req.Password) < publishMinPassword || len(req.Password) > publishMaxPassword:
			return codePublishPasswordWeak
		case strings.ContainsAny(req.Password, "\n\r\x00:"):
			return codePublishPasswordWeak
		}
		// V6 and ADR 0029 H3: the password of the extra login is never the
		// Oarfish password; the broker refuses a match with its verifier.
		if enrolled, err := b.admin.enrolled(); err != nil {
			return codeInternal
		} else if enrolled {
			phc, err := b.admin.readVerifier()
			if err != nil {
				return codeInternal
			}
			ok, err := b.admin.verified(phc, req.Password)
			if err != nil {
				return codeInternal
			}
			if ok {
				return codePublishPasswordSame
			}
		}
		return ""
	case opPublishAdd:
		switch {
		case !publishSubForm.MatchString(req.Sub) || req.Sub == "auth":
			return codePublishNameInvalid
		case req.Login != publishLoginApp && req.Login != publishLoginExtra:
			return codePublishNameInvalid
		}
		class := publishClassOf(req.App)
		switch class {
		case publishClassNever:
			return codePublishAppNever
		case publishClassForced:
			if req.Login != publishLoginExtra {
				return codePublishLoginForced
			}
		}
		return ""
	case opPublishChange:
		if req.Login != publishLoginApp && req.Login != publishLoginExtra {
			return codePublishNameInvalid
		}
		if publishClassOf(req.App) == publishClassForced && req.Login != publishLoginExtra {
			return codePublishLoginForced
		}
		if publishClassOf(req.App) == publishClassNever {
			return codePublishAppNever
		}
		return ""
	case opPublishRemove:
		if publishClassOf(req.App) == publishClassNever {
			return codePublishAppNever
		}
		return ""
	}
	return codeBadRequest
}

// publishOp carries the operations of V7. The class table, the forms and the
// account rules are checked here, on the root side, before the worker runs.
func (b *broker) publishOp(c Caller, req request) answer {
	if ok, refusal := b.policy.Allow(c, Operation(req.Op), ""); !ok {
		return answer{Code: refusal}
	}
	target := "worker/" + classContainersDeploy
	done := func(a answer) answer {
		b.recordWorker(req, target, a.Code)
		return a
	}
	// V7: every change needs the administration mode; the status reads with
	// the session. The engine of the containers plugin must be managed, as
	// for the containers operations.
	var proof func() code
	if req.Op != opPublishStatus {
		proof = func() code { return b.requireGrant(req) }
	}
	held := func() code {
		b.ledgerMu.Lock()
		defer b.ledgerMu.Unlock()
		entries, err := b.readLedger()
		if err != nil {
			return codeHostUnknown
		}
		i := packageEntry(entries, podmanRef)
		if i < 0 || entries[i].State != string(hostManaged) {
			return codeHostNotManaged
		}
		return ""
	}
	if code := b.checkForPlugin(req, capPublishManage, held, proof); code != "" {
		return done(answer{Code: code})
	}
	if ok, wait := b.takeNamedSlot(req.Op, publishRate[req.Op]); !ok {
		return done(answer{Code: codeRateLimited, RetryAfterS: wait})
	}
	if refusal := b.checkPublishRequest(req); refusal != "" {
		return done(answer{Code: refusal})
	}
	if b.packageRunning() {
		return done(answer{Code: codeOSBusy})
	}
	// The credentials of the extra login travel like a share password
	// (ADR 0020 N-6, D-C183): the broker writes them to a memory-backed
	// file, root only, and the worker reads them by the fixed rule of the
	// correlation id — line 1 the password, line 2 the one-time code of a
	// confirmation. They are never a member of the request to the worker, a
	// record or a journal line.
	if req.Op == opPublishSetup || req.Op == opPublishSecond || req.Op == opPublishSecondConfirm {
		b.admin.sweepPublishPW()
		if err := b.admin.writePublishPW(req.CorrelationID, req.Password, req.Code); err != nil {
			return done(answer{Code: codeInternal})
		}
	}
	if publishFollowed[req.Op] {
		// The operation takes longer than one request (PUB2): it runs
		// detached and op.status follows it, as the deploys do. The worker
		// removes the credentials file after reading; close() removes it as
		// a backstop, and a start that fails here takes it back.
		a := b.startPublishOp(req)
		if a.Code == codeAccepted {
			b.recordWorkerStart(req, target)
			return a
		}
		b.admin.removePublishPW(req.CorrelationID)
		return done(a)
	}
	res, refusal := b.runPublish(req)
	if refusal != "" {
		return done(answer{Code: refusal})
	}
	a := answer{Code: codeSuccess}
	if res.Publish != nil {
		// The class of every app comes from the table of V5, which the
		// broker holds; the worker does not send it. The whole table goes
		// with the answer (PUB2), so that the page offers only what V5
		// allows.
		for i := range res.Publish.Apps {
			res.Publish.Apps[i].Class = publishClassOf(res.Publish.Apps[i].App)
		}
		res.Publish.Classes = maps.Clone(publishClasses)
		a.Publish = res.Publish
	}
	return done(a)
}

// startPublishOp starts the worker of a followed publish operation and
// answers accepted (PUB2): the download and the starts take minutes, so the
// operation runs detached in the class containers-deploy and op.status
// follows it. Nothing else that installs runs beside it.
func (b *broker) startPublishOp(req request) answer {
	class, ok := lookupClass(classContainersDeploy)
	if !ok {
		return answer{Code: codeInternal}
	}
	if !b.takeClass(class.name) {
		return answer{Code: codeBusy}
	}
	defer b.releaseClass(class.name)
	if b.ensureWorkerDirs() != nil {
		return answer{Code: codeInternal}
	}
	b.pruneFiles()
	unit := workerUnit(class.name)
	if running, ok := b.unitRunning(unit); !ok {
		return answer{Code: codeInternal}
	} else if running {
		return answer{Code: codeBusy}
	}
	wr := workerRequest{Op: req.Op, Class: class.name, CorrelationID: req.CorrelationID,
		Publish: &publishWork{Base: req.Base, User: req.User, App: req.App, Sub: req.Sub, Login: req.Login, Second: req.Second}}
	switch err := b.writeRequest(wr); {
	case errors.Is(err, errExists):
		return answer{Code: codeBadRequest}
	case err != nil:
		return answer{Code: codeInternal}
	}
	b.opMu.Lock()
	defer b.opMu.Unlock()
	o := packageOperation{Op: req.Op, CID: req.CorrelationID, Plugin: req.Plugin}
	if err := b.writeOperation(o); err != nil {
		b.removeRequest(req.CorrelationID)
		return answer{Code: codeInternal}
	}
	r, err := b.systemdRun(class)
	if err != nil || r.TimedOut || r.Exit != 0 {
		b.removeRequest(req.CorrelationID)
		o.Code = string(codeInternal)
		_ = b.writeOperation(o)
		return answer{Code: codeInternal}
	}
	return answer{Code: codeAccepted}
}

// runPublish starts the worker of the class containers-deploy and waits for
// its end, as runContainers does.
func (b *broker) runPublish(req request) (workerResult, code) {
	class, ok := lookupClass(classContainersDeploy)
	if !ok {
		return workerResult{}, codeInternal
	}
	if !b.takeClass(class.name) {
		return workerResult{}, codeBusy
	}
	defer b.releaseClass(class.name)
	if b.ensureWorkerDirs() != nil {
		return workerResult{}, codeInternal
	}
	b.pruneFiles()
	unit := workerUnit(class.name)
	if running, ok := b.unitRunning(unit); !ok {
		return workerResult{}, codeInternal
	} else if running {
		return workerResult{}, codeBusy
	}
	wr := workerRequest{Op: req.Op, Class: class.name, CorrelationID: req.CorrelationID,
		Publish: &publishWork{Base: req.Base, User: req.User, App: req.App, Sub: req.Sub, Login: req.Login, Second: req.Second}}
	switch err := b.writeRequest(wr); {
	case errors.Is(err, errExists):
		return workerResult{}, codeBadRequest
	case err != nil:
		return workerResult{}, codeInternal
	}
	defer b.dropRun(req.CorrelationID)
	r, err := b.systemdRun(class)
	if err != nil || r.TimedOut || r.Exit != 0 {
		return workerResult{}, codeInternal
	}
	res, refusal := b.awaitWorker(req, class, unit)
	if refusal == "" && res.Refusal != refusalNone {
		refusal = code(res.Refusal)
	}
	return res, refusal
}
