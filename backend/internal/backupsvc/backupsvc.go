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
)

// Unit is the unit of the worker, whose MainPID names the one peer of the
// socket.
const Unit = "oarfish-op-backup.service"

const (
	// SocketDir holds the socket the worker is given (OpenFile=).
	SocketDir  = "/run/oarfish/backup"
	socketName = "stream.sock"

	connectWait = 15 * time.Second
	workWait    = 90 * time.Second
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
	if cfg.Peer == nil {
		cfg.Peer = peerCredentials
	}
	return &Service{cfg: cfg, turn: make(chan struct{}, 1)}
}

var errPeer = errors.New("backup: no peer credentials")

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

// Create makes one encrypted backup file.
func (s *Service) Create(ctx context.Context, password, grant, cid string) ([]byte, brokerclient.Code) {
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
	}{password, s.cfg.Release, account, settings})
	if err != nil {
		return nil, brokerclient.CodeInternal
	}
	defer clear(input)
	ln, err := s.listen()
	if err != nil {
		return nil, brokerclient.CodeUnavailable
	}
	defer ln.Close()
	if code := s.cfg.Broker.BackupCreate(ctx, grant, cid); code != brokerclient.CodeAccepted {
		return nil, code
	}
	conn, err := s.accept(ln)
	if err != nil {
		return nil, brokerclient.CodeInternal
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(workWait))
	if _, err := conn.Write(input); err != nil {
		return nil, brokerclient.CodeInternal
	}
	if err := conn.CloseWrite(); err != nil {
		return nil, brokerclient.CodeInternal
	}
	return readAnswer(conn)
}

// listen makes the folder (0700) and the socket (0600) anew for one request.
func (s *Service) listen() (*net.UnixListener, error) {
	if err := os.Mkdir(s.cfg.Dir, 0o700); err != nil && !errors.Is(err, os.ErrExist) {
		return nil, err
	}
	fi, err := os.Lstat(s.cfg.Dir)
	if err != nil || !fi.IsDir() || fi.Mode().Perm() != 0o700 {
		return nil, errors.New("backup: the socket folder is not usable")
	}
	path := filepath.Join(s.cfg.Dir, socketName)
	_ = os.Remove(path)
	ln, err := net.ListenUnix("unix", &net.UnixAddr{Name: path, Net: "unix"})
	if err != nil {
		return nil, err
	}
	if err := os.Chmod(path, 0o600); err != nil {
		_ = ln.Close()
		return nil, err
	}
	return ln, nil
}

// accept takes the one connection: root, and the main process of the unit.
func (s *Service) accept(ln *net.UnixListener) (*net.UnixConn, error) {
	_ = ln.SetDeadline(time.Now().Add(connectWait))
	conn, err := ln.AcceptUnix()
	if err != nil {
		return nil, err
	}
	uid, pid, err := s.cfg.Peer(conn)
	if err == nil && uid == 0 {
		var main int
		if main, err = s.cfg.MainPID(Unit); err == nil && main == pid {
			return conn, nil
		}
	}
	_ = conn.Close()
	return nil, errPeer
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
