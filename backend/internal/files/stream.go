package files

import (
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"net"
	"slices"
	"sync"
	"time"

	"github.com/swingstate/oarfish/backend/internal/brokerclient"
)

// The frames of a worker (ADR 0017 F-6): one byte for the kind, four for the
// length, at most maxPiece bytes. A header, data frames, one end frame.
const (
	frameHeader = 'H'
	frameData   = 'D'
	frameEnd    = 'E'
	// frameProgress: done of total entries and the bytes so far (F3).
	frameProgress = 'P'
	maxPiece      = 64 << 10
	maxControl    = 1 << 10 // a header or an end

	headerWait = 5 * time.Second
	// frameWait is long: a drive may have to start first.
	frameWait = 30 * time.Second
)

type header struct {
	V             int    `json:"v"`
	CorrelationID string `json:"correlation_id"`
	Op            string `json:"op"`
	Code          string `json:"code"`
	Kind          string `json:"kind"`
	Size          int64  `json:"size"`
}

type end struct {
	Code    string `json:"code"`
	Bytes   int64  `json:"bytes"`
	Changed bool   `json:"changed"`
	Total   int    `json:"total"`
	LeftOut int    `json:"left_out"`
	More    bool   `json:"more"`
	// Of a write (F3).
	Entries   int    `json:"entries"`
	Skipped   int    `json:"skipped"`
	Trashed   bool   `json:"trashed"`
	Elsewhere int    `json:"elsewhere,omitempty"`
	Name      string `json:"name,omitempty"`
}

// refusals are the codes a header may carry instead of success.
var refusals = []brokerclient.Code{brokerclient.CodeFilesRootUnknown, brokerclient.CodeFilesRootMissing, brokerclient.CodeFilesPathInvalid,
	brokerclient.CodeFilesBlocked, brokerclient.CodeFilesNotFound, brokerclient.CodeFilesNotADirectory, brokerclient.CodeFilesNotAFile,
	brokerclient.CodeFilesNotText, brokerclient.CodeFilesTooLarge, brokerclient.CodeFilesDirectoryTooLarge, brokerclient.CodeFilesReadFailed,
	brokerclient.CodeFilesWriteNotAllowed}

func (h header) valid() bool {
	if h.V != 1 {
		return false
	}
	if h.Code != string(brokerclient.CodeSuccess) {
		return slices.Contains(refusals, brokerclient.Code(h.Code))
	}
	switch brokerclient.FilesOp(h.Op) {
	case brokerclient.FilesMkdir, brokerclient.FilesRename, brokerclient.FilesMove, brokerclient.FilesCopy, brokerclient.FilesDelete, brokerclient.FilesCount,
		brokerclient.FilesTrashList, brokerclient.FilesRestore, brokerclient.FilesTrashEmpty,
		brokerclient.FilesUpload, brokerclient.FilesSave, brokerclient.FilesSymlink, brokerclient.FilesChmod, brokerclient.FilesPack, brokerclient.FilesUnpack:
		return h.Kind == "" && h.Size == 0
	case brokerclient.FilesList:
		return h.Kind == "list" && h.Size == 0
	case brokerclient.FilesView:
		return h.Kind == "text" && h.Size >= 0 && h.Size <= MaxView
	case brokerclient.FilesRead:
		return h.Kind == "binary" && h.Size >= 0 && h.Size <= MaxDownload
	}
	return false
}

var errFrame = errors.New("files: unusable frame")

// readFrame reads one frame into buf.
func readFrame(r io.Reader, buf []byte) (kind byte, body []byte, err error) {
	var head [5]byte
	if _, err := io.ReadFull(r, head[:]); err != nil {
		return 0, nil, err
	}
	n := binary.BigEndian.Uint32(head[1:])
	if n > uint32(len(buf)) || n > maxControl && head[0] != frameData {
		return 0, nil, errFrame
	}
	body = buf[:n]
	_, err = io.ReadFull(r, body)
	return head[0], body, err
}

func readHeader(c net.Conn) (header, error) {
	_ = c.SetReadDeadline(time.Now().Add(headerWait + connectWait)) // a large directory is read before the header
	kind, body, err := readFrame(c, make([]byte, maxControl))
	var h header
	if err != nil || kind != frameHeader || json.Unmarshal(body, &h) != nil {
		return header{}, errFrame
	}
	return h, nil
}

// Stream is what a worker sends after its header. It is used by one goroutine;
// Close may come from another.
type Stream struct {
	conn    net.Conn
	header  header
	buf     []byte
	got     int64
	end     end
	done    bool
	release func()
	gone    func()                   // the service forgets the stream
	used    []brokerclient.FilesUsed // of a listing, from the broker
	once    sync.Once

	// Of a download: the name of the file, for the browser, and what the audit
	// needs of the request that opened it.
	Name string
	Root string
	CID  string
}

func newStream(c net.Conn, h header) *Stream { return &Stream{conn: c, header: h} }

// Size is the size of the file when it was opened. Exactly so many bytes come,
// or Next fails.
func (s *Stream) Size() int64 { return s.header.Size }

// Next returns the next piece, valid until the call after it, and nil at the
// complete end. An error means that the answer is not complete.
func (s *Stream) Next() ([]byte, error) {
	if s.done {
		return nil, nil
	}
	if s.buf == nil {
		s.buf = make([]byte, maxPiece)
	}
	_ = s.conn.SetReadDeadline(time.Now().Add(frameWait))
	kind, body, err := readFrame(s.conn, s.buf)
	if err != nil {
		return nil, err
	}
	list := s.header.Kind == "list"
	switch kind {
	case frameData:
		s.got += int64(len(body))
		if len(body) == 0 || !list && s.got > s.header.Size || list && s.got > maxListing {
			return nil, errFrame
		}
		return body, nil
	case frameEnd:
		if json.Unmarshal(body, &s.end) != nil || s.end.Code != string(brokerclient.CodeSuccess) || !list && s.got != s.header.Size {
			return nil, errFrame
		}
		s.done = true
		return nil, nil
	}
	return nil, errFrame
}

// Close ends the stream, which ends the worker, and gives its place back.
func (s *Stream) Close() {
	s.once.Do(func() {
		_ = s.conn.Close()
		if s.gone != nil {
			s.gone()
		}
		if s.release != nil {
			s.release()
		}
	})
}
