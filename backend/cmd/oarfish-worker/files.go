package main

import (
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"path"
	"slices"
	"strings"
	"unicode/utf8"
)

// The classes files and files-transfer (ADR 0017 F-2 to F-7; F2). They carry
// four operations that read and never write:
//
//	files.roots  which of the fixed roots exist (in the result file)
//	files.list   one page of a directory
//	files.view   a text file of at most 1 MiB
//	files.read   a file of at most 1 GiB (class files-transfer)
//
// The content of the last three goes to the service on the connected socket
// that systemd hands to the worker (OpenFile=), in frames of at most 64 KiB;
// the result file holds a code only. A request names a root of the table below
// and a relative path. The walk (files_linux.go) takes one name at a time and
// never follows a link. Nothing is masked (ADR 0017 R1).
const (
	classFiles    = "files"
	classTransfer = "files-transfer"

	opFilesRoots = "files.roots"
	opFilesList  = "files.list"
	opFilesView  = "files.view"
	opFilesRead  = "files.read"

	// The class and the six operations of the writing side (F3, fswrite_linux.go).
	classFilesWrite   = "files-write"
	opFilesMkdir      = "files.mkdir"
	opFilesRename     = "files.rename"
	opFilesMove       = "files.move"
	opFilesCopy       = "files.copy"
	opFilesDelete     = "files.delete"
	opFilesCount      = "files.count"
	opFilesTrashList  = "files.trash_list"
	opFilesRestore    = "files.restore"
	opFilesTrashEmpty = "files.trash_empty"
	opFilesUpload     = "files.upload"
	opFilesSave       = "files.save"
	opFilesSymlink    = "files.symlink"
	opFilesChmod      = "files.chmod"
	opFilesPack       = "files.pack"
	opFilesUnpack     = "files.unpack"
)

// filesWriteActions: the action of each writing operation.
var filesWriteActions = map[string]string{opFilesMkdir: "mkdir", opFilesRename: "rename", opFilesMove: "move",
	opFilesCopy: "copy", opFilesDelete: "delete", opFilesCount: "count",
	opFilesTrashList: "trash_list", opFilesRestore: "restore", opFilesTrashEmpty: "trash_empty", opFilesUpload: "upload",
	opFilesSave: "save", opFilesSymlink: "symlink", opFilesChmod: "chmod", opFilesPack: "pack", opFilesUnpack: "unpack"}

func isFilesWrite(op string) bool { _, ok := filesWriteActions[op]; return ok }

// The limits of F-7.
const (
	maxView       = 1 << 20
	maxDownload   = 1 << 30
	pageEntries   = 200
	maxEntries    = 50_000
	maxPathBytes  = 1024
	maxElements   = 32
	maxNameBytes  = 255
	filesMemLimit = 24 << 20
)

// The refusals. files_blocked is answered from the name alone, before the
// file system is asked, except for a mount that the mount rule refuses.
const (
	filesRootUnknown       = "files_root_unknown"
	filesRootMissing       = "files_root_missing"
	filesPathInvalid       = "files_path_invalid"
	filesBlocked           = "files_blocked"
	filesNotFound          = "files_not_found"
	filesNotADirectory     = "files_not_a_directory"
	filesNotAFile          = "files_not_a_file"
	filesNotText           = "files_not_text"
	filesTooLarge          = "files_too_large"
	filesDirectoryTooLarge = "files_directory_too_large"
	filesReadFailed        = "files_read_failed"
	filesClientGone        = "files_client_gone"
)

// fileRoot is one fixed root (F-1). The broker's table has the same rows and
// says which plugin a root belongs to; the worker needs only the place.
type fileRoot struct{ id, path string }

var fileRoots = []fileRoot{
	{"home", "/home"},
	{"media", "/media"},
	{"mnt", "/mnt"},
	{"srv", "/srv"},
}

// blockedPlaces are the system directories that no root may be or hold (F-2,
// ORB-FIL-002). The sandbox does not show them either; this check holds
// without it.
var blockedPlaces = []string{"/etc", "/usr", "/boot", "/opt/oarfish", "/var/lib", "/proc", "/sys", "/dev", "/root",
	"/run", "/var/backups", "/var/spool", "/bin", "/sbin", "/lib", "/lib32", "/lib64", "/libx32"}

// blockedPlace: p is one of the places, below one or above one.
func blockedPlace(p string) bool {
	for _, b := range blockedPlaces {
		if p == b || strings.HasPrefix(p, b+"/") || strings.HasPrefix(b, strings.TrimSuffix(p, "/")+"/") {
			return true
		}
	}
	return false
}

// secretNames are the names of key stores and secrets (F-2, R1.3), in lower
// case; a name is compared without regard to letter case. They are never
// listed and never read, hidden entries switched on or not.
var secretNames = []string{".ssh", ".gnupg",
	"id_rsa*", "id_dsa*", "id_ecdsa*", "id_ed25519*", "authorized_keys*", "known_hosts*", "*.pem", "*.key", "*.p12",
	"*.pfx", "*.jks", "*.keystore", "*.kdbx", "*.ovpn", "wg*.conf", "secring*", "shadow*", "gshadow*", "*htpasswd*",
	"credentials*", "*.credentials", "secret*", "*.secret", "*.secrets", "*.token", "*.kubeconfig", "kubeconfig",
	"wallet.dat", "tailscaled.state"}

func secretName(name string) bool {
	n := strings.ToLower(name)
	return slices.ContainsFunc(secretNames, func(p string) bool {
		ok, err := path.Match(p, n)
		return ok || err != nil
	})
}

func hiddenName(name string) bool { return strings.HasPrefix(name, ".") }

// validElement is one name of a path (F-3).
func validElement(s string) bool {
	if s == "" || len(s) > maxNameBytes || s == "." || s == ".." || !utf8.ValidString(s) {
		return false
	}
	for _, r := range s {
		switch {
		case r == '/', r < 0x20, r >= 0x7f && r <= 0x9f, r >= 0x202a && r <= 0x202e, r >= 0x2066 && r <= 0x2069:
			return false
		}
	}
	return true
}

// pathElements splits a relative path; empty is the root itself.
func pathElements(p string) ([]string, bool) {
	if p == "" {
		return nil, true
	}
	if len(p) > maxPathBytes {
		return nil, false
	}
	el := strings.Split(p, "/")
	return el, len(el) <= maxElements && !slices.ContainsFunc(el, func(s string) bool { return !validElement(s) })
}

// checkPath applies the rules of F-3 and F-2 to the names alone.
func checkPath(p string) ([]string, string) {
	el, ok := pathElements(p)
	switch {
	case !ok:
		return nil, filesPathInvalid
	case slices.ContainsFunc(el, secretName):
		return nil, filesBlocked
	}
	return el, ""
}

// fileEntry is one row of a listing.
type fileEntry struct {
	Name  string `json:"name"`
	Kind  string `json:"kind"` // file, directory, link or other
	Size  int64  `json:"size"` // of a file, else 0
	MTime int64  `json:"mtime"`
}

// page collects the names of one answer: the pageEntries smallest names after
// a given one, in byte order. Its size does not grow with the directory.
type page struct {
	after   string
	hidden  bool
	names   []string
	more    bool
	total   int // entries that can be shown
	leftOut int // hidden, secret and unusable names
	seen    int
}

// add takes one name; false means the directory has too many entries.
func (p *page) add(name string) bool {
	if p.seen++; p.seen > maxEntries {
		return false
	}
	if !validElement(name) || secretName(name) || hiddenName(name) && !p.hidden {
		p.leftOut++
		return true
	}
	p.total++
	if name <= p.after {
		return true
	}
	i, _ := slices.BinarySearch(p.names, name)
	if i >= pageEntries {
		p.more = true
		return true
	}
	p.names = slices.Insert(p.names, i, name)
	if len(p.names) > pageEntries {
		p.names, p.more = p.names[:pageEntries], true
	}
	return true
}

// ---- the stream (F-6) ----------------------------------------------------------

// A frame is one byte for its kind, four bytes for the length (big endian) and
// at most maxPiece bytes. An answer is one header, data frames and one end
// frame; a refusal is a header with its code and nothing after it.
const (
	frameHeader = 'H'
	frameData   = 'D'
	frameEnd    = 'E'
	// frameProgress reports the progress of a change: done of total entries and bytes.
	frameProgress = 'P'
	maxPiece      = 64 << 10
)

type streamHeader struct {
	V             int    `json:"v"`
	CorrelationID string `json:"correlation_id"`
	Op            string `json:"op"`
	Code          string `json:"code"`
	Kind          string `json:"kind,omitempty"` // list, text or binary
	Size          int64  `json:"size"`
}

type streamEnd struct {
	Code    string `json:"code"`
	Bytes   int64  `json:"bytes"`
	Changed bool   `json:"changed"`
	// Of a listing.
	Total   int  `json:"total"`
	LeftOut int  `json:"left_out"`
	More    bool `json:"more"`
	// Of a change (F3).
	Entries   int    `json:"entries,omitempty"`
	Skipped   int    `json:"skipped,omitempty"`
	Trashed   bool   `json:"trashed,omitempty"`
	Elsewhere int    `json:"elsewhere,omitempty"` // restore
	Name      string `json:"name,omitempty"`      // files_exists: the name that is taken
}

// streamProgress is the body of a progress frame.
type streamProgress struct {
	Done  int   `json:"done"`
	Total int   `json:"total"`
	Bytes int64 `json:"bytes"`
}

func writeFrame(w io.Writer, kind byte, data []byte) error {
	head := [5]byte{kind}
	binary.BigEndian.PutUint32(head[1:], uint32(len(data)))
	if _, err := w.Write(head[:]); err != nil {
		return err
	}
	if len(data) == 0 {
		return nil
	}
	_, err := w.Write(data)
	return err
}

func writeJSONFrame(w io.Writer, kind byte, v any) error {
	data, err := json.Marshal(v)
	if err != nil {
		return err
	}
	return writeFrame(w, kind, data)
}

// textStart says whether the first piece of a file is text: valid UTF-8
// without a NUL byte. A character cut by the end of the piece is not an error.
func textStart(b []byte, whole bool) bool {
	if slices.Contains(b, 0) {
		return false
	}
	if !whole {
		for i := 0; i < utf8.UTFMax-1 && len(b) > 0; i++ {
			if r, n := utf8.DecodeLastRune(b); r != utf8.RuneError || n != 1 {
				break
			}
			b = b[:len(b)-1]
		}
	}
	return utf8.Valid(b)
}

// openedFile is a regular file the walk opened.
type openedFile interface {
	io.ReadCloser
	// Changed: size or time differ from those at the open.
	Changed() bool
}

// fileSource is the file system as the operations see it.
type fileSource interface {
	Exists(root fileRoot) bool
	Page(root fileRoot, elements []string, p *page) ([]fileEntry, string)
	Open(root fileRoot, elements []string) (f openedFile, size int64, refusal string)
}

// filesRequest runs one of the operations and returns the code for the result
// file ("none" when nothing was refused) and, for files.roots, the ids of the
// roots that exist.
// sharing is a file system that may be told the mounted shares.
type sharing interface{ allowShares([]string) }

func filesRequest(src fileSource, req request, open func() (io.WriteCloser, error)) (refusal string, roots []string) {
	if req.Op == opFilesRoots {
		roots = []string{}
		for _, r := range fileRoots {
			if src.Exists(r) {
				roots = append(roots, r.id)
			}
		}
		return "none", roots
	}
	out, err := open()
	if err != nil {
		return filesClientGone, nil
	}
	defer out.Close()
	refuse := func(code string) (string, []string) {
		if writeJSONFrame(out, frameHeader, streamHeader{V: 1, CorrelationID: req.CorrelationID, Op: req.Op, Code: code}) != nil {
			return filesClientGone, nil
		}
		return code, nil
	}
	i := slices.IndexFunc(fileRoots, func(r fileRoot) bool { return r.id == req.Root })
	if i < 0 {
		return refuse(filesRootUnknown)
	}
	elements, code := checkPath(req.Path)
	if code == "" && req.After != "" && !validElement(req.After) {
		code = filesPathInvalid
	}
	if code != "" {
		return refuse(code)
	}
	header := streamHeader{V: 1, CorrelationID: req.CorrelationID, Op: req.Op, Code: "success"}
	if req.Op == opFilesList {
		p := page{after: req.After, hidden: req.Hidden}
		entries, code := src.Page(fileRoots[i], elements, &p)
		if code != "" {
			return refuse(code)
		}
		header.Kind = "list"
		if sendListing(out, header, entries, p) != nil {
			return filesClientGone, nil
		}
		return "none", nil
	}
	f, size, code := src.Open(fileRoots[i], elements)
	if code != "" {
		return refuse(code)
	}
	defer f.Close()
	limit := int64(maxDownload)
	header.Kind, header.Size = "binary", size
	if req.Op == opFilesView {
		limit, header.Kind = maxView, "text"
	}
	if size > limit {
		return refuse(filesTooLarge)
	}
	return sendFile(out, header, f, refuse)
}

func sendListing(out io.Writer, h streamHeader, entries []fileEntry, p page) error {
	if err := writeJSONFrame(out, frameHeader, h); err != nil {
		return err
	}
	var buf []byte
	for _, e := range entries {
		line, err := json.Marshal(e)
		if err != nil {
			return err
		}
		if len(buf)+len(line)+1 > maxPiece {
			if err := writeFrame(out, frameData, buf); err != nil {
				return err
			}
			buf = buf[:0]
		}
		buf = append(append(buf, line...), '\n')
	}
	if len(buf) > 0 {
		if err := writeFrame(out, frameData, buf); err != nil {
			return err
		}
	}
	return writeJSONFrame(out, frameEnd, streamEnd{Code: "success", Total: p.total, LeftOut: p.leftOut, More: p.more})
}

// sendFile sends exactly the size read at the open, one piece at a time. A
// file that grew is sent up to that size; one that shrank or cannot be read
// any more ends with files_read_failed, and the service aborts the answer.
func sendFile(out io.Writer, h streamHeader, f openedFile, refuse func(string) (string, []string)) (string, []string) {
	buf := make([]byte, maxPiece)
	left := h.Size
	next := func() (int, error) { return io.ReadFull(f, buf[:min(left, maxPiece)]) }
	n, err := next()
	if err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrUnexpectedEOF) {
		return refuse(filesReadFailed)
	}
	if h.Kind == "text" && !textStart(buf[:n], int64(n) == left) {
		return refuse(filesNotText)
	}
	if writeJSONFrame(out, frameHeader, h) != nil {
		return filesClientGone, nil
	}
	end := streamEnd{Code: "success"}
	for left > 0 {
		if n > 0 && writeFrame(out, frameData, buf[:n]) != nil {
			return filesClientGone, nil
		}
		left -= int64(n)
		end.Bytes += int64(n)
		if err != nil {
			end.Code, end.Changed = filesReadFailed, true
			break
		}
		if left > 0 {
			n, err = next()
		}
	}
	end.Changed = end.Changed || f.Changed()
	if writeJSONFrame(out, frameEnd, end) != nil {
		return filesClientGone, nil
	}
	if end.Code != "success" {
		return end.Code, nil
	}
	return "none", nil
}

// changeWork is the member change of the request (the broker checked it, and
// the worker checks it again).
type changeWork struct {
	Action string   `json:"action"`
	Names  []string `json:"names,omitempty"` // entries of the folder Root/Path
	Name   string   `json:"name,omitempty"`  // mkdir: the new folder
	// NewName: rename.
	NewName  string `json:"new_name,omitempty"`
	DestRoot string `json:"dest_root,omitempty"` // move and copy
	DestPath string `json:"dest_path,omitempty"`
	Replace  bool   `json:"replace,omitempty"`
	// Expect is the number of entries the dialog showed.
	Expect int `json:"expect,omitempty"`
	// Target: the text of a link.
	Target string `json:"target,omitempty"`
	// Mode and Recursive: chmod.
	Mode      int  `json:"mode,omitempty"`
	Recursive bool `json:"recursive,omitempty"`
	// BaseSize and BaseMTime: what the edited file was when it was opened.
	BaseSize  int64 `json:"base_size,omitempty"`
	BaseMTime int64 `json:"base_mtime,omitempty"`
	// Size is the announced size of an upload.
	Size int64 `json:"size,omitempty"`
	// TrashPercent is the setting of the owner; 0 switches the trash off.
	TrashPercent int `json:"trash_percent,omitempty"`
	// Permanent: delete for good, which the second question confirmed.
	Permanent bool `json:"permanent,omitempty"`
}
