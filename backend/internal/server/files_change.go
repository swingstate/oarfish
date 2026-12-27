package server

import (
	"context"
	"net/http"
	"time"

	"github.com/swingstate/oarfish/backend/internal/audit"
	"github.com/swingstate/oarfish/backend/internal/auth"
	"github.com/swingstate/oarfish/backend/internal/brokerclient"
	"github.com/swingstate/oarfish/backend/internal/files"
)

// The writing side of the routes of files (ADR 0017 A3; F3). A change needs the
// administration mode, except for the count, and runs on after the answer; the
// page asks for its state and may end it. Names and paths are in the body only,
// and the record has the root, never a name.

// WithFilesTrash sets where the percentage of the trash comes from (A3.5); the
// default is 5.
func WithFilesTrash(percent func() int) Option { return func(c *config) { c.filesTrash = percent } }

// WithFilesTrashSet lets the page change that percentage.
func WithFilesTrashSet(set func(int) error) Option { return func(c *config) { c.filesTrashSet = set } }

const (
	defaultTrashPercent = 5
	maxChangeBody       = 4 << 10
	countWait           = 20 * time.Second
)

var changeOps = map[string]struct {
	op     brokerclient.FilesOp
	action audit.Action
}{
	"mkdir":       {brokerclient.FilesMkdir, audit.FilesCreated},
	"rename":      {brokerclient.FilesRename, audit.FilesRenamed},
	"move":        {brokerclient.FilesMove, audit.FilesMoved},
	"copy":        {brokerclient.FilesCopy, audit.FilesCopied},
	"delete":      {brokerclient.FilesDelete, audit.FilesDeleted},
	"count":       {brokerclient.FilesCount, audit.FilesListed},
	"trash_list":  {brokerclient.FilesTrashList, audit.FilesListed},
	"restore":     {brokerclient.FilesRestore, audit.FilesRestored},
	"trash_empty": {brokerclient.FilesTrashEmpty, audit.FilesDeleted},
	"symlink":     {brokerclient.FilesSymlink, audit.FilesCreated},
	"chmod":       {brokerclient.FilesChmod, audit.FilesModeChanged},
	"pack":        {brokerclient.FilesPack, audit.FilesCreated},
	"unpack":      {brokerclient.FilesUnpack, audit.FilesCreated},
}

// change answers POST /api/v1/files/change.
func (a *filesAPI) change(w http.ResponseWriter, r *http.Request, s *auth.Session) {
	var body struct {
		Op        string   `json:"op"`
		Root      string   `json:"root"`
		Path      string   `json:"path"`
		Names     []string `json:"names"`
		Name      string   `json:"name"`
		NewName   string   `json:"new_name"`
		DestRoot  string   `json:"dest_root"`
		DestPath  string   `json:"dest_path"`
		Replace   bool     `json:"replace"`
		Expect    int      `json:"expect"`
		Permanent bool     `json:"permanent"`
		Target    string   `json:"target"`
		Mode      int      `json:"mode"`
		Recursive bool     `json:"recursive"`
	}
	if a.missing(w, r) || !decodePluginBody(w, r, &body, maxChangeBody) {
		return
	}
	kind, known := changeOps[body.Op]
	if !known {
		writeError(w, r, http.StatusBadRequest, errInvalidRequest)
		return
	}
	if a.shareDown(w, r, body.Root, body.Path, body.Names...) || a.shareDown(w, r, body.DestRoot, body.DestPath) {
		return
	}
	cid := correlationID(r)
	var grant string
	if kind.op != brokerclient.FilesCount {
		if a.cfg.admin == nil {
			writeError(w, r, http.StatusServiceUnavailable, errAdminUnavailable)
			return
		}
		var open bool
		if grant, open = a.cfg.admin.Grant(s); !open {
			a.record(s, kind.action, body.Root, string(audit.AdminRequired), cid)
			writeError(w, r, http.StatusForbidden, errAdminRequired)
			return
		}
	}
	percent := defaultTrashPercent
	if a.cfg.filesTrash != nil {
		percent = a.cfg.filesTrash()
	}
	q := files.ChangeRequest{Root: body.Root, Path: body.Path, Names: body.Names, Name: body.Name, NewName: body.NewName,
		DestRoot: body.DestRoot, DestPath: body.DestPath, Replace: body.Replace, Expect: body.Expect, Permanent: body.Permanent,
		Target: body.Target, Mode: body.Mode, Recursive: body.Recursive}
	if kind.op == brokerclient.FilesDelete {
		q.TrashPercent = percent
	}
	ctx, cancel := context.WithTimeout(r.Context(), filesDeadline)
	defer cancel()
	c, ref := a.f.BeginChange(ctx, s, kind.op, q, grant, cid)
	if ref != nil {
		if !waits(kind.op) || ref.Code != brokerclient.CodeBusy {
			a.record(s, kind.action, body.Root, string(ref.Code), cid)
		}
		a.refused(w, r, ref)
		return
	}
	if waits(kind.op) {
		select {
		case <-c.Ended():
		case <-time.After(countWait):
		case <-r.Context().Done():
		}
		st := c.State()
		if st.State != files.StateDone {
			a.f.CancelChange(s, cid)
			a.refused(w, r, &files.Refusal{Code: brokerclient.CodeTimeout})
			return
		}
		if st.Code != string(brokerclient.CodeSuccess) {
			a.refused(w, r, &files.Refusal{Code: brokerclient.Code(st.Code)})
			return
		}
		writeJSON(w, http.StatusOK, changeAnswer{SchemaVersion: FilesSchemaVersion, ID: cid, ChangeState: st})
		return
	}
	go a.watch(s.Username, kind.action, c)
	writeJSON(w, http.StatusOK, changeAnswer{SchemaVersion: FilesSchemaVersion, ID: cid, ChangeState: c.State()})
}

// waits: an operation that only looks is answered with its result.
func waits(op brokerclient.FilesOp) bool {
	return op == brokerclient.FilesCount || op == brokerclient.FilesTrashList
}

type changeAnswer struct {
	SchemaVersion int    `json:"schema_version"`
	ID            string `json:"id"`
	files.ChangeState
}

// watch records the end of a change.
func (a *filesAPI) watch(user string, action audit.Action, c *files.Change) {
	<-c.Ended()
	st := c.State()
	if a.cfg.audit == nil {
		return
	}
	ev := audit.Event{User: user, Action: action, Target: audit.FilesTarget(c.Root()), Result: audit.FilesResult(st.Code), CorrelationID: st.ID}
	if st.Code == string(brokerclient.CodeFilesCancelled) && c.Cancelled() {
		ev.Action, ev.Result = audit.FilesCancelled, audit.Success
	}
	a.cfg.audit.Record(ev)
}

// changeState answers GET /api/v1/files/change?id=<id>.
func (a *filesAPI) changeState(w http.ResponseWriter, r *http.Request, s *auth.Session) {
	if a.missing(w, r) {
		return
	}
	id := r.URL.Query().Get("id")
	c, ok := a.f.CurrentChange(s, id)
	if !ok {
		writeError(w, r, http.StatusNotFound, apiError{Code: "change_unknown", Message: "This change is not known.", Recovery: "Reload the folder."})
		return
	}
	writeJSON(w, http.StatusOK, changeAnswer{SchemaVersion: FilesSchemaVersion, ID: id, ChangeState: c.State()})
}

// changeCancel answers POST /api/v1/files/change/cancel {id}.
func (a *filesAPI) changeCancel(w http.ResponseWriter, r *http.Request, s *auth.Session) {
	var body struct {
		ID string `json:"id"`
	}
	if a.missing(w, r) || !decodePluginBody(w, r, &body, 256) {
		return
	}
	if !a.f.CancelChange(s, body.ID) {
		writeError(w, r, http.StatusNotFound, apiError{Code: "change_unknown", Message: "No change is running.", Recovery: "Reload the folder."})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"schema_version": FilesSchemaVersion})
}

func init() {
	for code, e := range map[brokerclient.Code]struct {
		status            int
		message, recovery string
	}{
		brokerclient.CodeAdminRequired:        {http.StatusForbidden, "The administration mode is not open.", "Enter your password to open it."},
		brokerclient.CodeFilesWriteNotAllowed: {http.StatusForbidden, "Oarfish cannot change this folder.", "Only folders of a user can be changed here."},
		brokerclient.CodeFilesExists:          {http.StatusConflict, "An entry with this name exists already.", "Choose another name, or replace it."},
		brokerclient.CodeFilesIsDirectory:     {http.StatusConflict, "A folder cannot be replaced.", "Choose another name."},
		brokerclient.CodeFilesOwnerDiffers:    {http.StatusConflict, "The two folders belong to different users.", "Copy instead of moving."},
		brokerclient.CodeFilesIsMount:         {http.StatusConflict, "This entry is another drive or share.", "Open it and change what is inside."},
		brokerclient.CodeFilesInUse:           {http.StatusConflict, "A container uses this folder.", "Remove the app on the page Apps first."},
		brokerclient.CodeFilesInvalidTarget:   {http.StatusConflict, "This target does not work.", "A folder cannot go into itself, and a folder cannot be its own target."},
		brokerclient.CodeFilesTooMany:         {http.StatusConflict, "This is too much for one step.", "Change up to 10,000 entries and 8 GiB at a time."},
		brokerclient.CodeFilesChanged:         {http.StatusConflict, "The content changed in the meantime.", "Reload the folder and try again."},
		brokerclient.CodeFilesNoSpace:         {http.StatusConflict, "There is not enough space.", "Free some space, then try again."},
		brokerclient.CodeFilesWouldLose:       {http.StatusConflict, "Moving this would lose links or special files.", "Copy it instead, or move it on the same drive."},
		brokerclient.CodeFilesNeedsPermanent:  {http.StatusConflict, "This cannot go into the trash.", "Delete it for good, or make room in the trash."},
		brokerclient.CodeFilesCancelled:       {http.StatusConflict, "The change was cancelled.", "What was done stays as it is."},
		brokerclient.CodeFilesWriteFailed:     {http.StatusConflict, "The change did not work.", "Try again."},
		brokerclient.CodeFilesArchiveBomb:     {http.StatusConflict, "This archive unpacks to far more than its size.", "It is not unpacked."},
		brokerclient.CodeFilesArchiveInvalid:  {http.StatusConflict, "This is not an archive that can be unpacked.", "Zip, tar and tar.gz work."},
		brokerclient.CodeTimeout:              {http.StatusGatewayTimeout, "This took too long.", "Try again."},
		brokerclient.CodeBadRequest:           {http.StatusBadRequest, "This request cannot be used.", "Reload the page."},
	} {
		filesRefusals[code] = e
	}
}
