// Package backup is the file of the plugin Backup (ADR 0022, B-3): one
// encrypted document with the settings of Oarfish. It holds the format and
// the encryption only. What is collected and how it is applied is decided by
// the callers; no name in a file ever becomes a path.
package backup

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"time"
	"unicode/utf8"

	"golang.org/x/crypto/argon2"
)

// MaxSize is the largest backup file that is written or read (B-3).
const MaxSize = 8 << 20

// Password bounds, in characters (B-3).
const (
	MinPasswordRunes = 12
	maxPasswordBytes = 256
)

// The envelope: magic, format version, Argon2id parameters, salt, nonce. All
// of it is authenticated as additional data.
const (
	magic      = "OARFISHBAK"
	format     = 1
	saltLen    = 16
	nonceLen   = 12
	headerLen  = len(magic) + 1 + 4 + 4 + 1 + saltLen + nonceLen
	keyLen     = 32
	tagLen     = 16
	maxHWName  = 63
	maxRelease = 64
)

// The sections of B-2 that this release knows, each with the newest schema it
// reads.
const (
	SectionAccount  = "account"
	SectionSettings = "settings"
	SectionShares   = "shares"
	SectionApps     = "apps"
)

var knownSections = map[string]int{SectionAccount: 1, SectionSettings: 1, SectionShares: 1, SectionApps: 1}

// Params are the cost parameters of the key derivation.
type Params struct {
	MemoryKiB uint32
	Time      uint32
	Threads   uint8
}

// DefaultParams are the parameters new files use (B-3).
var DefaultParams = Params{MemoryKiB: 64 * 1024, Time: 3, Threads: 1}

// The bounds a reader accepts, so that a crafted header cannot use up the
// memory (TB6).
func (p Params) valid() bool {
	return p.MemoryKiB >= 8*1024 && p.MemoryKiB <= 128*1024 &&
		p.Time >= 1 && p.Time <= 6 && p.Threads >= 1 && p.Threads <= 2
}

// The errors a caller tells apart.
var (
	ErrNotBackup    = errors.New("backup: not a backup file of Oarfish")
	ErrPassword     = errors.New("backup: wrong password, or the file is damaged")
	ErrNewer        = errors.New("backup: the file is from a newer release")
	ErrTooLarge     = errors.New("backup: the file is too large")
	ErrWeakPassword = errors.New("backup: the password is too short or too long")
	ErrDocument     = errors.New("backup: the content is not valid")
)

// Section is one part of a backup with its own schema version. Data is read
// by the owner of the section with the same checks as any other input.
type Section struct {
	Schema int             `json:"schema"`
	Data   json.RawMessage `json:"data"`
}

// Document is the content of a backup file.
type Document struct {
	Created  time.Time          `json:"created"`
	Hardware string             `json:"hardware"`
	Release  string             `json:"release"`
	Sections map[string]Section `json:"sections"`
}

func (d Document) check() error {
	if d.Created.IsZero() || len(d.Hardware) > maxHWName || len(d.Release) > maxRelease || len(d.Sections) == 0 {
		return ErrDocument
	}
	for name, s := range d.Sections {
		newest, ok := knownSections[name]
		if !ok || s.Schema > newest {
			return ErrNewer
		}
		if s.Schema < 1 || len(s.Data) == 0 || !json.Valid(s.Data) {
			return ErrDocument
		}
	}
	return nil
}

// CheckPassword applies the bounds of a new password.
func CheckPassword(pw string) error {
	if !utf8.ValidString(pw) || len(pw) > maxPasswordBytes || utf8.RuneCountInString(pw) < MinPasswordRunes || strings.TrimSpace(pw) == "" {
		return ErrWeakPassword
	}
	return nil
}

// Seal writes the encrypted file of a document. There is no unencrypted form
// (ORB-BAK-002).
func Seal(d Document, password string, p Params) ([]byte, error) {
	if err := CheckPassword(password); err != nil {
		return nil, err
	}
	if !p.valid() {
		return nil, ErrDocument
	}
	if err := d.check(); err != nil {
		return nil, err
	}
	plain, err := json.Marshal(d)
	if err != nil {
		return nil, ErrDocument
	}
	defer clear(plain)
	if headerLen+len(plain)+tagLen > MaxSize {
		return nil, ErrTooLarge
	}
	head := make([]byte, 0, headerLen+len(plain)+tagLen)
	head = append(head, magic...)
	head = append(head, format)
	head = binary.BigEndian.AppendUint32(head, p.MemoryKiB)
	head = binary.BigEndian.AppendUint32(head, p.Time)
	head = append(head, p.Threads)
	random := make([]byte, saltLen+nonceLen)
	if _, err := io.ReadFull(rand.Reader, random); err != nil {
		return nil, err
	}
	head = append(head, random...)
	gcm, err := newGCM(password, random[:saltLen], p)
	if err != nil {
		return nil, err
	}
	return gcm.Seal(head, random[saltLen:], plain, head), nil
}

// Open reads a backup file. A wrong password and a changed file give the same
// error and no part of the content.
func Open(file []byte, password string) (Document, error) {
	var none Document
	if len(file) > MaxSize {
		return none, ErrTooLarge
	}
	if len(file) < headerLen+tagLen || string(file[:len(magic)]) != magic {
		return none, ErrNotBackup
	}
	at := len(magic)
	if v := file[at]; v != format {
		if v > format {
			return none, ErrNewer
		}
		return none, ErrNotBackup
	}
	at++
	p := Params{
		MemoryKiB: binary.BigEndian.Uint32(file[at:]),
		Time:      binary.BigEndian.Uint32(file[at+4:]),
		Threads:   file[at+8],
	}
	at += 9
	if !p.valid() {
		return none, ErrNotBackup
	}
	if len(password) > maxPasswordBytes {
		return none, ErrPassword
	}
	salt, nonce := file[at:at+saltLen], file[at+saltLen:headerLen]
	gcm, err := newGCM(password, salt, p)
	if err != nil {
		return none, err
	}
	plain, err := gcm.Open(nil, nonce, file[headerLen:], file[:headerLen])
	if err != nil {
		return none, ErrPassword
	}
	defer clear(plain)
	var d Document
	dec := json.NewDecoder(bytes.NewReader(plain))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&d); err != nil {
		return none, ErrDocument
	}
	if _, err := dec.Token(); err != io.EOF {
		return none, ErrDocument
	}
	if err := d.check(); err != nil {
		return none, err
	}
	return d, nil
}

func newGCM(password string, salt []byte, p Params) (cipher.AEAD, error) {
	key := argon2.IDKey([]byte(password), salt, p.Time, p.MemoryKiB, p.Threads, keyLen)
	defer clear(key)
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}
