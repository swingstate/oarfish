// Package backupsvc is the service's side of the plugin Backup (ADR 0022,
// B-4): it has the broker start the worker of the class backup, takes the
// connection of that worker, hands it the password and the service's own
// parts, and receives the encrypted file. It never sees a secret of the root
// side.
package backupsvc

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"time"

	"github.com/swingstate/oarfish/backend/internal/backup"
	"github.com/swingstate/oarfish/backend/internal/brokerclient"
	"github.com/swingstate/oarfish/backend/internal/workersock"
)

// Unit is the unit of the worker, whose MainPID names the one peer of the
// socket.
const Unit = "oarfish-op-backup.service"

const (
	// SocketDir holds the socket the worker is given (OpenFile=).
	SocketDir = "/run/oarfish/backup"

	workWait = 90 * time.Second
)

// The codes of the answer besides those of the broker.
const (
	CodeWeakPassword brokerclient.Code = "weak_password"
	CodeFailed       brokerclient.Code = "backup_failed"
)

// Config is what the package needs. Dir and Peer are replaced by tests.
type Config struct {
	Broker  brokerclient.BackupAPI
	MainPID func(unit string) (int, error)
	// StateDir is the service's own state, from which the parts are read.
	StateDir string
	Release  string
	// Extra gives the parts of the service that are not read from its files
	// here: the profile, the trash setting and the limits of apps.
	Extra func() (backup.Profile, backup.Settings)
	Dir   string
	Peer  func(net.Conn) (uid, pid int, err error)
}

// Service makes backups, one at a time.
type Service struct {
	cfg  Config
	turn chan struct{}
}

// New returns the service.
func New(cfg Config) *Service {
	if cfg.Dir == "" {
		cfg.Dir = SocketDir
	}
	return &Service{cfg: cfg, turn: make(chan struct{}, 1)}
}

// parts builds the sections of the service. A settings file that was never
// written stands for the defaults: everything off.
func (s *Service) parts() (account, settings json.RawMessage, err error) {
	acc, err := os.ReadFile(filepath.Join(s.cfg.StateDir, "auth", "account.json"))
	if err != nil || !json.Valid(acc) {
		return nil, nil, errors.New("backup: no account")
	}
	set, err := os.ReadFile(filepath.Join(s.cfg.StateDir, "settings.json"))
	if errors.Is(err, os.ErrNotExist) {
		set = []byte(`{"schema_version":3,"lan":"off","update_notice":"on"}`)
	} else if err != nil || !json.Valid(set) {
		return nil, nil, errors.New("backup: settings not readable")
	}
	profile, extra := s.cfg.Extra()
	extra.Settings = set
	if account, err = json.Marshal(backup.Account{Account: acc, Profile: profile}); err != nil {
		return nil, nil, err
	}
	settings, err = json.Marshal(extra)
	return account, settings, err
}

// Create makes one encrypted backup file of the chosen sections; nil is all.
func (s *Service) Create(ctx context.Context, password string, sections []string, grant, cid string) ([]byte, brokerclient.Code) {
	if backup.CheckPassword(password) != nil {
		return nil, CodeWeakPassword
	}
	select {
	case s.turn <- struct{}{}:
		defer func() { <-s.turn }()
	default:
		return nil, brokerclient.CodeBusy
	}
	account, settings, err := s.parts()
	if err != nil {
		return nil, CodeFailed
	}
	input, err := json.Marshal(struct {
		Password string          `json:"password"`
		Release  string          `json:"release"`
		Account  json.RawMessage `json:"account"`
		Settings json.RawMessage `json:"settings"`
		Sections []string        `json:"sections,omitempty"`
	}{password, s.cfg.Release, account, settings, sections})
	if err != nil {
		return nil, brokerclient.CodeInternal
	}
	defer clear(input)
	sock := workersock.Socket{Dir: s.cfg.Dir, Unit: Unit, MainPID: s.cfg.MainPID, Peer: s.cfg.Peer}
	conn, code := sock.Send(func() brokerclient.Code { return s.cfg.Broker.BackupCreate(ctx, grant, cid) }, input, workWait)
	if code != brokerclient.CodeSuccess {
		return nil, code
	}
	defer conn.Close()
	return readAnswer(conn)
}

// readAnswer reads the line with the code and the size, then the file.
func readAnswer(r io.Reader) ([]byte, brokerclient.Code) {
	br := bufio.NewReaderSize(r, 512)
	head, err := br.ReadSlice('\n')
	var h struct {
		Code string `json:"code"`
		Size int    `json:"size"`
	}
	if err != nil || json.Unmarshal(head, &h) != nil {
		return nil, brokerclient.CodeInternal
	}
	switch h.Code {
	case "success":
	case string(CodeWeakPassword):
		return nil, CodeWeakPassword
	default:
		return nil, CodeFailed
	}
	if h.Size <= 0 || h.Size > backup.MaxSize {
		return nil, brokerclient.CodeInternal
	}
	file := make([]byte, h.Size)
	if _, err := io.ReadFull(br, file); err != nil {
		return nil, brokerclient.CodeInternal
	}
	return file, brokerclient.CodeSuccess
}
