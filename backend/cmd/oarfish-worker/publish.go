package main

// The worker side of publishing apps (ADR 0030 V1, V3, V4, V6, V7, V11;
// PUB1, direct way only). The worker writes the configuration of the proxy
// from the fixed template of V4, runs the two hidden containers of V1 pinned
// by their digests, and keeps the record of what is published. No request
// carries a port, an address, a path, an image or a line of configuration:
// the worker resolves the app's container and its port itself (V11), and the
// password of a setup arrives in the memory-backed file of the fixed rule,
// never in the request (ADR 0020 N-6).
//
// The two containers are not apps: they carry the label oarfish.publish
// instead of oarfish.template, are filtered out of containers.list, and
// containers.start, .stop, .restart and .remove refuse them (V1).

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1"
	"encoding/base32"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"golang.org/x/crypto/bcrypt"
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

	// The two hidden containers of V1, pinned by digest. The proxy keeps the
	// one capability net_bind_service (V3, corrected after PUB0: without it
	// the kernel refuses to execute the binary, which carries the file
	// capability); the login gets the same form (the gate of PUB1).
	publishProxyImage = "docker.io/library/caddy:2.11.4-alpine@sha256:6aeddd44c3078b0f9a35206472a11420648a79c184603ef95957d0a20044cb2b"
	publishLoginImage = "ghcr.io/tinyauthapp/tinyauth:v5.2.0@sha256:220aa235c76393a73fece831d7ba967b8698d3907fd8e3c4c952f699c7b142a5"

	publishProxyName = "oarfish-publish-proxy"
	publishLoginName = "oarfish-publish-login"
	// publishLabel marks the two hidden containers (V1).
	publishLabel = "oarfish.publish"

	publishHTTPPort  = 8880 // V2: outside the range of the apps and not 8484
	publishHTTPSPort = 8943
	publishLoginPort = 8478 // V4: the login on 127.0.0.1 only

	// publishAdminSock is the admin socket of the proxy (D-C185): a unix
	// socket in its data folder, which only the engine's user can enter; no
	// TCP listener appears. Inside the container the data folder is /data.
	publishAdminSock = "publish-admin.sock"

	// V11: setup is refused below this free memory. Measured on the Zero 2 W
	// in PUB1 (owner, 2026-12-29, provisional value confirmed): with the proxy,
	// the login, a stand-in and a real app of the list running, the available
	// memory went from 201 MB before to 190 MB idle and 181 MB at the lowest
	// under load (4 parallel authenticated request loops, 15 s); the proxy
	// itself peaked at about 13 MB (24 MB host-side RSS with the certificate
	// cache), the login at about 3 MB. The threshold refuses setup only when
	// less than 128 MB is free, which leaves at least about 100 MB for Oarfish
	// and the apps after the stack starts; on the reference board (201 MB
	// available) setup is allowed. The limits of the two containers are
	// ceilings, not reservations; their higher out-of-memory score makes them
	// die before Oarfish (V11).
	publishMinFreeMB = 128

	// Memory and log limits of the two containers (V11: limits where the
	// kernel offers them; error logs capped like those of the apps). The
	// out-of-memory score is higher than Oarfish's own (0), so that Oarfish
	// survives (V11).
	publishProxyMemoryMB = 128
	publishLoginMemoryMB = 96
	publishLogMB         = 5
	publishOOMScoreAdj   = 500

	// The password file of a setup, by the fixed rule both sides share (the
	// broker writes it, this worker reads and removes it): the grants
	// directory of the broker's unit, a tmpfs, and the correlation id.
	publishPWDir    = "/run/oarfish-broker/grants"
	publishPWPrefix = "publish-"
	publishPWSuffix = ".pw"

	// The record of what is published, kept like the records of the apps.
	publishRecordName = "apps/publish.json"
	// publishPendingName keeps the secret of a second factor that is not
	// confirmed yet (root only, like the record): the setup and the switch
	// on answer its provisioning URI once, and publish.secondconfirm writes
	// it into the users file only after one matching code.
	publishPendingName = "apps/publish-pending.json"
	maxPublishRecord   = 8 << 10
	maxPublishApps     = 32

	// The folder of the two containers below the apps folder (ADR 0019 A10).
	publishFolder = "publish"

	// publishDeadline bounds one publish operation; the unit of the class
	// allows 900 s (RuntimeMaxSec of containers-deploy).
	publishDeadline = 600 * time.Second
	// publishAnswerTries bounds the wait for a fresh container to answer
	// (review PUB1, board finding D-C188: the login needed up to six
	// seconds on the slow card, and a single ask failed the operation
	// spuriously). With the pause of the host (2 s in production) the wait
	// is bounded by about half a minute.
	publishAnswerTries = 15
)

// The refusals of the worker; the broker names the same words.
const (
	refusalPublishNotSetup      = "publish_not_setup"
	refusalPublishAlreadySetup  = "publish_already_setup"
	refusalPublishNameTaken     = "publish_name_taken"
	refusalPublishNotPublished  = "publish_not_published"
	refusalPublishAppUnknown    = "publish_app_unknown"
	refusalPublishAppNotUp      = "publish_app_not_up"
	refusalPublishMemoryLow     = "publish_memory_low"
	refusalPublishEngineMissing = "publish_engine_missing"
	refusalPublishFailed        = "publish_failed"
	// refusalPublishOff refuses a change while publishing is off (review
	// PUB1, blocker 1): while off, nothing starts either container.
	refusalPublishOff = "publish_off"
	// The refusals of the second factor (D-C186, PUB2): the password of the
	// extra login does not match its hash, the one-time code does not match
	// the pending secret, and there is nothing to confirm.
	refusalPublishPasswordWrong = "publish_password_wrong"
	refusalPublishCodeInvalid   = "publish_code_invalid"
	refusalPublishSecondPending = "publish_second_pending"
)

// publishRecordApp is one published app (V7, V11): the binding of a name to
// an app, and the port the worker last saw its container on.
type publishRecordApp struct {
	App   string `json:"app"`
	Sub   string `json:"sub"`
	Login string `json:"login"`
	Port  int    `json:"port"`
}

// publishRecord is what the worker keeps (V7): the setup and the bindings.
// The password is never in it, only the user name and whether the second
// factor is on (V6). Off says that publishing is switched off (review PUB1,
// blocker 1): while off, no operation starts either container and no name
// comes back; publish.on switches it on again.
type publishRecord struct {
	Base   string             `json:"base"`
	User   string             `json:"user"`
	Second bool               `json:"second"`
	Off    bool               `json:"off"`
	Apps   []publishRecordApp `json:"apps"`
}

// publishRequest is what the broker tells the worker (V7). The password of a
// setup and of the second factor, and the one-time code of a confirmation,
// are not members: the worker reads the file of the fixed rule.
type publishRequest struct {
	Base   string `json:"base,omitempty"`
	User   string `json:"user,omitempty"`
	App    string `json:"app,omitempty"`
	Sub    string `json:"sub,omitempty"`
	Login  string `json:"login,omitempty"`
	Second bool   `json:"second,omitempty"`
}

// publishComponentState and publishAppState mirror the broker's answer forms.
type publishComponentState struct {
	Running bool `json:"running"`
	Pinned  bool `json:"pinned"`
}

type publishAppState struct {
	App   string `json:"app"`
	Sub   string `json:"sub"`
	Login string `json:"login"`
	Up    bool   `json:"up"`
}

// publishState is the answer of publish.status and publish.setup. Class is
// filled by the broker, which holds the table of V5. Off mirrors the record
// (review PUB1, blocker 1). Pending says that a second factor waits for its
// one code (PUB2): the setup or the switch on does not count as done yet.
type publishState struct {
	Setup        bool                  `json:"setup"`
	Base         string                `json:"base,omitempty"`
	User         string                `json:"user,omitempty"`
	Second       bool                  `json:"second"`
	Off          bool                  `json:"off"`
	Pending      bool                  `json:"pending"`
	Proxy        publishComponentState `json:"proxy"`
	Login        publishComponentState `json:"login"`
	Apps         []publishAppState     `json:"apps"`
	Provisioning string                `json:"provisioning,omitempty"`
}

// publishPWPath is the password file of a setup, by the fixed rule.
func publishPWPath(cid string) string {
	return filepath.Join(publishPWDir, publishPWPrefix+cid+publishPWSuffix)
}

// readPublishRecord answers nil when nothing is set up. A record that cannot
// be read or does not have the fixed form is an error: nothing is guessed.
func (h packageHost) readPublishRecord() (*publishRecord, error) {
	b, err := readBounded(filepath.Join(h.stateDir, publishRecordName), maxPublishRecord)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var r publishRecord
	if json.Unmarshal(b, &r) != nil || r.Base == "" || len(r.Apps) > maxPublishApps {
		return nil, errors.New("publish record")
	}
	seen := map[string]bool{}
	for _, a := range r.Apps {
		if a.App == "" || a.Sub == "" || a.Sub == "auth" || seen[a.Sub] || a.Port < firstPort || a.Port > lastPort ||
			a.Login != "app" && a.Login != "extra" {
			return nil, errors.New("publish record")
		}
		seen[a.Sub] = true
	}
	return &r, nil
}

// writePublishRecord keeps the record atomically, like the records of apps.
func (h packageHost) writePublishRecord(r *publishRecord) error {
	return h.keep(publishRecordName, r, maxPublishRecord)
}

// renderCaddyfile writes the configuration of V4 from the fixed template,
// direct way only. An app's name is written only when the worker sees its
// container running on its port (V11): ups says which apps are up, and ports
// comes from the live list, not from the record. The admin API listens on a
// unix socket in the data folder instead of being off (D-C185): changes are
// applied by a reload over it, and no TCP control port appears anywhere.
func renderCaddyfile(r *publishRecord, ups map[string]int) []byte {
	var b strings.Builder
	b.WriteString("{\n\tadmin unix//data/")
	b.WriteString(publishAdminSock)
	b.WriteString("\n\thttp_port ")
	b.WriteString(strconv.Itoa(publishHTTPPort))
	b.WriteString("\n\thttps_port ")
	b.WriteString(strconv.Itoa(publishHTTPSPort))
	b.WriteString("\n\tservers {\n\t\tprotocols h1 h2\n\t}\n}\n")
	b.WriteString("(strip_identity) {\n\trequest_header -Remote-User\n\trequest_header -Remote-Name\n\trequest_header -Remote-Email\n\trequest_header -Remote-Groups\n}\n")
	fmt.Fprintf(&b, "auth.%s {\n\timport strip_identity\n\treverse_proxy 127.0.0.1:%d\n}\n", r.Base, publishLoginPort)
	for _, a := range r.Apps {
		port, up := ups[a.App]
		if !up {
			continue // V11: a name answers nothing rather than something unprotected
		}
		name := a.Sub + "." + r.Base
		if a.Login == "extra" {
			fmt.Fprintf(&b, "%s {\n\troute {\n\t\timport strip_identity\n\t\tforward_auth 127.0.0.1:%d {\n\t\t\turi /api/auth/caddy\n\t\t\tcopy_headers Remote-User Remote-Name Remote-Email Remote-Groups\n\t\t}\n\t\treverse_proxy 127.0.0.1:%d\n\t}\n}\n", name, publishLoginPort, port)
		} else {
			fmt.Fprintf(&b, "%s {\n\timport strip_identity\n\treverse_proxy 127.0.0.1:%d\n}\n", name, port)
		}
	}
	return []byte(b.String())
}

// publishUps answers the live ports of the published apps: app id to port,
// only for containers running now (V11).
func (h packageHost) publishUps(ctx context.Context, r *publishRecord) (map[string]int, string) {
	rows, _, refusal := h.listContainers(ctx, engineRef)
	if refusal != refusalNone {
		return nil, refusal
	}
	ups := map[string]int{}
	for _, a := range r.Apps {
		for _, row := range rows {
			if row.State != "running" {
				continue
			}
			// A list app by its template, an own container by its name.
			if row.Template == a.App || row.Own != "" && row.Name == a.App {
				if row.Port >= firstPort && row.Port <= lastPort {
					ups[a.App] = row.Port
				}
				break
			}
		}
	}
	return ups, refusalNone
}

// publishComponentRow finds the row of one of the two hidden containers.
func publishComponentRow(rows []containerRow, name string) *containerRow {
	for i := range rows {
		if rows[i].Name == name {
			return &rows[i]
		}
	}
	return nil
}

// isPublishRow says whether a row is one of the two hidden containers (V1).
func isPublishRow(row containerRow) bool {
	return row.Name == publishProxyName || row.Name == publishLoginName
}

// publishProxyArgs is the argv of the proxy (V2, V3 corrected, V11): host
// networking, all capabilities dropped plus net_bind_service, no-new-privileges,
// memory and log limits, a higher out-of-memory score than Oarfish.
func publishProxyArgs(folder string) []string {
	return []string{"run", "--detach",
		"--name", publishProxyName,
		"--label", publishLabel + "=proxy",
		"--restart", "always",
		"--network", "host",
		"--cap-drop", "ALL",
		"--cap-add", "net_bind_service",
		"--security-opt", "no-new-privileges",
		"--memory", strconv.Itoa(publishProxyMemoryMB) + "m",
		"--pids-limit", "256",
		"--oom-score-adj", strconv.Itoa(publishOOMScoreAdj),
		"--log-driver", "k8s-file",
		"--log-opt", "max-size=" + strconv.Itoa(publishLogMB) + "mb",
		"--volume", folder + "/Caddyfile:/etc/caddy/Caddyfile:ro",
		"--volume", folder + "/proxy-data:/data",
		"--volume", folder + "/proxy-config:/config",
		publishProxyImage}
}

// publishLoginArgs is the argv of the login (V4, V6, V11): on 127.0.0.1 only,
// the same capability form as the proxy, memory and log limits.
func publishLoginArgs(folder string) []string {
	return []string{"run", "--detach",
		"--name", publishLoginName,
		"--label", publishLabel + "=login",
		"--restart", "always",
		"--cap-drop", "ALL",
		"--cap-add", "net_bind_service",
		"--security-opt", "no-new-privileges",
		"--memory", strconv.Itoa(publishLoginMemoryMB) + "m",
		"--pids-limit", "256",
		"--oom-score-adj", strconv.Itoa(publishOOMScoreAdj),
		"--log-driver", "k8s-file",
		"--log-opt", "max-size=" + strconv.Itoa(publishLogMB) + "mb",
		"--publish", "127.0.0.1:" + strconv.Itoa(publishLoginPort) + ":" + strconv.Itoa(publishLoginPort),
		"--env-file", folder + "/login.env",
		"--volume", folder + "/login-data:/data",
		publishLoginImage}
}

// publishValidateArgs validates the NEW configuration beside the old file
// (V11: write beside, validate, swap — review PUB1, blocker 7: a power cut
// between swap and validate would leave an unchecked file that the proxy
// loads at boot). The one capability is needed to execute the binary at all
// (V3, corrected). The image has no entrypoint (measured on the board in
// PUB1: its Cmd is "caddy run ..."), so the command names the binary
// itself; without it the runtime looks for a program called "validate".
func publishValidateArgs(folder string) []string {
	return []string{"run", "--rm",
		"--cap-drop", "ALL",
		"--cap-add", "net_bind_service",
		"--security-opt", "no-new-privileges",
		"--volume", folder + "/Caddyfile.new:/etc/caddy/Caddyfile:ro",
		publishProxyImage, "caddy", "validate", "--config", "/etc/caddy/Caddyfile", "--adapter", "caddyfile"}
}

// publishReloadArgs is the argv of the reload (D-C185): a throwaway container
// of the pinned proxy image with the same capability form as the proxy (its
// binary carries the file capability net_bind_service, V3 corrected), the new
// configuration file and the data folder with the admin socket mounted. A
// fresh container sees the new file after the atomic swap; a bind mount of
// the file into the running container would pin the old inode. The reload
// answers only when the admin API has taken the new configuration.
func publishReloadArgs(folder string) []string {
	return []string{"run", "--rm",
		"--cap-drop", "ALL",
		"--cap-add", "net_bind_service",
		"--security-opt", "no-new-privileges",
		"--volume", folder + "/Caddyfile:/etc/caddy/Caddyfile:ro",
		"--volume", folder + "/proxy-data:/data",
		publishProxyImage, "caddy", "reload",
		"--config", "/etc/caddy/Caddyfile", "--adapter", "caddyfile",
		"--address", "unix//data/" + publishAdminSock}
}

// digestOf answers the digest of a pinned image reference (the part after
// the last @), "" when there is none.
func digestOf(image string) string {
	if i := strings.LastIndex(image, "@"); i >= 0 {
		return image[i+1:]
	}
	return ""
}

// imagePinned says whether an image reference of the engine is the pinned
// one, by digest (review PUB1, blocker 5): the engine lists a pinned image
// as repository@sha256:... without the tag, so comparing the whole
// reference never matches. The digest identifies the content.
func imagePinned(rowImage, pinned string) bool {
	d := digestOf(pinned)
	return d != "" && strings.HasSuffix(rowImage, "@"+d)
}

// loginEnv is the environment of the login program (V4, V6): loopback port,
// secure cookie, analytics off, label provider none, one user from a file
// readable by the engine's user only, its database in its own folder, five
// wrong attempts lock a name for 300 s, a session lasts 7 days.
func loginEnv(base string) string {
	return "TINYAUTH_SERVER_PORT=" + strconv.Itoa(publishLoginPort) + "\n" +
		"TINYAUTH_APPURL=https://auth." + base + "\n" +
		"TINYAUTH_LABELPROVIDER=none\n" +
		"TINYAUTH_ANALYTICS_ENABLED=false\n" +
		"TINYAUTH_DATABASE_DRIVER=sqlite\n" +
		"TINYAUTH_DATABASE_PATH=/data/tinyauth.db\n" +
		"TINYAUTH_AUTH_USERSFILE=/data/users.txt\n" +
		"TINYAUTH_AUTH_SECURECOOKIE=true\n" +
		"TINYAUTH_AUTH_SESSIONEXPIRY=604800\n" +
		"TINYAUTH_AUTH_LOGINMAXRETRIES=5\n" +
		"TINYAUTH_AUTH_LOGINTIMEOUT=300\n"
}

// newTOTPSecret makes the secret of the second factor (V6): 20 random bytes,
// base32 without padding, the form an authenticator app takes.
func newTOTPSecret() (string, error) {
	var b [20]byte
	if _, err := io.ReadFull(rand.Reader, b[:]); err != nil {
		return "", err
	}
	return base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(b[:]), nil
}

// freeMemoryMB answers the available memory of the hardware in MB
// (MemAvailable of /proc/meminfo), bounded.
func (h packageHost) freeMemoryMB() (uint64, bool) {
	b, err := readBounded(h.path("/proc/meminfo"), 64<<10)
	if err != nil {
		return 0, false
	}
	for _, line := range strings.Split(string(b), "\n") {
		if strings.HasPrefix(line, "MemAvailable:") {
			fields := strings.Fields(line)
			if len(fields) < 2 {
				return 0, false
			}
			kb, err := strconv.ParseUint(fields[1], 10, 64)
			if err != nil {
				return 0, false
			}
			return kb / 1024, true
		}
	}
	return 0, false
}

// readPublishGrant reads the memory-backed file of the fixed rule and removes
// it in every case (owner, 2026-12-29): here after reading, by the broker
// after the worker's end, by the sweep before the next operation, and by the
// tmpfs on a reboot. Line 1 is the password, line 2 (when present) the
// one-time code of a confirmation; both are credentials of the extra login
// and never a member of the request, a record or a journal line.
func (h packageHost) readPublishGrant(cid string) (password, code string, err error) {
	path := h.path(publishPWPath(cid))
	defer os.Remove(path)
	b, err := readBounded(path, 1<<10)
	if err != nil {
		return "", "", err
	}
	lines := strings.Split(strings.TrimRight(string(b), "\n"), "\n")
	if len(lines) > 2 {
		return "", "", errors.New("publish grant file")
	}
	pw := lines[0]
	if pw == "" || strings.ContainsAny(pw, "\r\x00:") {
		return "", "", errors.New("publish grant file")
	}
	cd := ""
	if len(lines) == 2 {
		cd = lines[1]
		if len(cd) != 6 || strings.Trim(cd, "0123456789") != "" {
			return "", "", errors.New("publish grant file")
		}
	}
	return pw, cd, nil
}

// totpCode is the one-time code of one time step (RFC 4226, 5.3; ADR 0024 T1:
// HMAC-SHA-1, 6 digits, 30 seconds — the values every authenticator app
// accepts). The worker verifies the code of a confirmation itself, against
// the secret it generated; the login program offers no check of its own.
func totpCode(secret []byte, step int64) string {
	var msg [8]byte
	binary.BigEndian.PutUint64(msg[:], uint64(step))
	mac := hmac.New(sha1.New, secret)
	mac.Write(msg[:])
	sum := mac.Sum(nil)
	off := sum[len(sum)-1] & 0x0f
	v := binary.BigEndian.Uint32(sum[off:]) & 0x7fffffff
	return fmt.Sprintf("%06d", v%1000000)
}

// totpMatch says whether code is the code of a step within one step before or
// after now (RFC 6238, the window of ADR 0024 T1).
func totpMatch(secret []byte, code string, now time.Time) bool {
	cur := now.Unix() / 30
	for step := cur - 1; step <= cur+1; step++ {
		if hmac.Equal([]byte(totpCode(secret, step)), []byte(code)) {
			return true
		}
	}
	return false
}

// publishPending is the secret of a second factor that waits for its
// confirmation (root only, next to the record): setup and the switch on
// answer its provisioning URI once, and publish.secondconfirm writes it into
// the users file only after one matching code.
type publishPending struct {
	User   string `json:"user"`
	Secret string `json:"secret"`
}

// readPublishPending answers the pending secret; nil when there is none. A
// file that cannot be read or does not have the fixed form is an error:
// nothing is guessed.
func (h packageHost) readPublishPending() (*publishPending, error) {
	b, err := readBounded(filepath.Join(h.stateDir, publishPendingName), 1<<10)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var p publishPending
	if json.Unmarshal(b, &p) != nil || p.User == "" || strings.ContainsAny(p.User, ":\n\r\x00") {
		return nil, errors.New("publish pending")
	}
	raw, err := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(p.Secret)
	if err != nil || len(raw) != 20 {
		return nil, errors.New("publish pending")
	}
	return &p, nil
}

// writePublishPending keeps the pending secret root-only, like the record.
func (h packageHost) writePublishPending(p *publishPending) error {
	return h.keep(publishPendingName, p, 1<<10)
}

// removePublishPending drops the pending secret (after a confirmation, a
// switch off, or a failed setup).
func (h packageHost) removePublishPending() {
	_ = os.Remove(filepath.Join(h.stateDir, publishPendingName))
}

// publishUsersPath is the users file of the extra login below the folder.
func publishUsersPath(folder string) string { return folder + "/login-data/users.txt" }

// readPublishUsers reads the users file of the extra login (V6: one user from
// a file readable by the engine's user only): the user name, the bcrypt hash
// and, when the second factor is on, the secret.
func (h packageHost) readPublishUsers(folder string) (user, hash, secret string, err error) {
	b, err := readBounded(h.path(publishUsersPath(folder)), 1<<10)
	if err != nil {
		return "", "", "", err
	}
	line := strings.TrimRight(string(b), "\n")
	parts := strings.Split(line, ":")
	if len(parts) < 2 || len(parts) > 3 || parts[0] == "" || parts[1] == "" || strings.ContainsAny(line, "\r\x00") {
		return "", "", "", errors.New("publish users file")
	}
	if len(parts) == 3 {
		raw, err := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(parts[2])
		if err != nil || len(raw) != 20 {
			return "", "", "", errors.New("publish users file")
		}
		secret = parts[2]
	}
	return parts[0], parts[1], secret, nil
}

// writePublishUsers writes the users file for the engine's user (0600, like
// every private file of the folder).
func (h packageHost) writePublishUsers(folder, user, hash, secret string, on deployHost) string {
	line := user + ":" + hash
	if secret != "" {
		line += ":" + secret
	}
	if err := h.privateFile(publishUsersPath(folder), line+"\n", on.uid, on.gid); err != nil {
		return refusalFolder
	}
	return refusalNone
}

// applyCaddyfile writes the new configuration beside the old file, owned by
// the engine's user (review PUB1, blocker 3: the worker runs as root, and a
// root-owned file of mode 0600 is unreadable for the rootless container),
// validates it with the pinned image BEFORE the swap (V11: write beside,
// validate, swap), swaps it atomically, and applies it to the proxy by a
// reload over its private admin socket (D-C185) when the proxy runs, or by a
// fresh start when it does not (never podman restart, V11 and ADR 0019 A15).
// start says whether an absent proxy may be started (setup and publish.on pass
// true; the name-follows-app paths pass false, so that a proxy removed
// fail-closed stays absent, review PUB1, blockers 1 and 2); a proxy that
// exists is always brought to the new file. failClosed (review PUB1, blocker
// 2, and D-C185) says that the operation takes a name out or adds protection:
// on ANY failure no name may keep being served — before the swap the old file
// is still in place, so the proxy is removed; after the swap the new file
// without the removed name is in place, so the proxy is stopped (D-C185:
// when the reload fails while a name is removed, the proxy is stopped) and
// the old file is never put back. On a path that does not take a name out, a
// failure puts the old state back (a failed change keeps the old state).
//
// The presence of the proxy is determined FIRST, before anything changes
// (review PUB1, second round item 1): when the container list cannot be
// read, unknown must not count as absent. An unreadable list refuses the
// apply before the first byte is written.
func (h packageHost) applyCaddyfile(ctx context.Context, folder string, data []byte, on deployHost, start, failClosed bool) string {
	row, refusal := h.publishProxyRow(ctx)
	if refusal != refusalNone {
		if failClosed {
			h.publishFailClosed(ctx)
		}
		return refusal
	}
	present := row != nil
	running := present && row.State == "running"
	path := h.path(folder + "/Caddyfile")
	old, err := readBounded(path, maxPublishRecord)
	hasOld := err == nil
	swapped := false
	// back returns the old state on a path that does not take a name out:
	// the old file, and a proxy that existed answers with the old
	// configuration again — by reload when it runs, else by a fresh start.
	back := func() {
		if hasOld {
			_ = h.privateFile(folder+"/Caddyfile", string(old), on.uid, on.gid)
		} else {
			_ = os.Remove(path)
		}
		if !present {
			return
		}
		if running {
			if _, code, err := h.run(ctx, podmanTool, publishReloadArgs(folder)); err == nil && code == 0 {
				return
			}
		}
		h.run(ctx, podmanTool, []string{"stop", publishProxyName})
		h.run(ctx, podmanTool, []string{"rm", "--force", publishProxyName})
		_, _, _ = h.run(ctx, podmanTool, publishProxyArgs(folder))
	}
	// fail answers a refusal, as failClosed above says.
	fail := func(refusal string) string {
		if failClosed {
			if swapped {
				// The new file without the removed name is in place; a
				// stopped proxy serves nothing, and a reboot starts it
				// with the new file (D-C185).
				h.run(ctx, podmanTool, []string{"stop", publishProxyName})
			} else {
				h.publishFailClosed(ctx)
			}
			return refusal
		}
		back()
		return refusal
	}
	// Write beside, for the engine's user (privateFile chowns to it).
	if err := h.privateFile(folder+"/Caddyfile.new", string(data), on.uid, on.gid); err != nil {
		return fail(refusalPublishFailed)
	}
	// Validate the new file before the proxy ever sees it.
	if _, code, err := h.run(ctx, podmanTool, publishValidateArgs(folder)); err != nil || code != 0 {
		_ = os.Remove(h.path(folder + "/Caddyfile.new"))
		return fail(refusalPublishFailed)
	}
	// Swap atomically; the old bytes stay in memory for the way back.
	if err := os.Rename(h.path(folder+"/Caddyfile.new"), path); err != nil {
		_ = os.Remove(h.path(folder + "/Caddyfile.new"))
		return fail(refusalPublishFailed)
	}
	swapped = true
	if !start && !present {
		return refusalNone // the file is swapped; an absent proxy stays absent
	}
	if running {
		// Reload over the private admin socket (D-C185): the proxy keeps
		// answering while the new configuration takes effect.
		if _, code, err := h.run(ctx, podmanTool, publishReloadArgs(folder)); err != nil || code != 0 {
			return fail(refusalPublishFailed)
		}
		if !h.publishAnswers(ctx, publishHTTPPort) {
			return fail(refusalPublishFailed)
		}
		return refusalNone
	}
	// Absent, or present but not running: a fresh start with the new file. A
	// stale socket of a killed proxy would refuse the bind, so it goes first
	// (only ever when the proxy is not running); a leftover container of the
	// same name goes too (review PUB1, blocker 4).
	_ = os.Remove(h.path(folder + "/proxy-data/" + publishAdminSock))
	h.run(ctx, podmanTool, []string{"rm", "--force", "--ignore", publishProxyName})
	run := func() bool {
		_, code, err := h.run(ctx, podmanTool, publishProxyArgs(folder))
		return err == nil && code == 0
	}
	if !run() && !run() {
		return fail(refusalPublishFailed)
	}
	if !h.publishAnswers(ctx, publishHTTPPort) {
		return fail(refusalPublishFailed)
	}
	return refusalNone
}

// publishAnswers waits until the program on the port answers, with a bounded
// number of tries (review PUB1, board finding D-C188): a fresh container
// needs seconds before it listens, and a single ask would fail the operation
// spuriously. Without a check it refuses, as before.
func (h packageHost) publishAnswers(ctx context.Context, port int) bool {
	if h.answersHTTP == nil {
		return false
	}
	pause := h.pause
	if pause == 0 {
		pause = 2 * time.Second
	}
	for i := 0; i < publishAnswerTries; i++ {
		if h.answersHTTP(ctx, port, "/") {
			return true
		}
		if i+1 < publishAnswerTries {
			select {
			case <-ctx.Done():
				return false
			case <-time.After(pause):
			}
		}
	}
	return false
}

// publishProxyRow answers the row of the proxy container from the live list:
// nil when it is absent. The refusal says that the list could not be read:
// unknown must not count as absent (review PUB1, second round item 1).
func (h packageHost) publishProxyRow(ctx context.Context) (*containerRow, string) {
	rows, _, refusal := h.listContainers(ctx, engineRef)
	if refusal != refusalNone {
		return nil, refusal
	}
	return publishComponentRow(rows, publishProxyName), refusalNone
}

// publishFailClosed removes the proxy (review PUB1, blocker 2): when a name
// must go out and the new configuration cannot be applied, or the record or
// the container list cannot be read, no name may keep being served. The
// login stays (loopback only); the proxy is what serves names.
func (h packageHost) publishFailClosed(ctx context.Context) {
	h.run(ctx, podmanTool, []string{"rm", "--force", "--ignore", publishProxyName})
}

// runPublish carries the operations of V7 in the class containers-deploy.
func (h packageHost) runPublish(ctx context.Context, req request, res *result) {
	as, ok := h.asEngine()
	if !ok {
		// The engine is gone (removed outside Oarfish, review PUB1 second
		// round item 3): there is no container any more. Off still works — it
		// marks the record off and succeeds, so that the removal of the engine
		// entry and of the containers plugin is not blocked for ever. Every
		// other operation refuses, as before.
		if req.Op == opPublishOff {
			refusal := h.publishOffNoEngine()
			res.Refusal = &refusal
			return
		}
		refusal := refusalPublishEngineMissing
		res.Refusal = &refusal
		return
	}
	h = as
	on := h.deployFacts(deployChoice{})
	rec, err := h.readPublishRecord()
	if err != nil {
		// The record cannot be read: nothing is guessed. Only the two
		// operations that must keep working still run (V11, review PUB1
		// blocker 8): off removes the containers even without a readable
		// record, and status answers the live components without one.
		switch req.Op {
		case opPublishOff:
			refusal := h.publishOff(ctx, nil)
			res.Refusal = &refusal
		case opPublishStatus:
			refusal, st := h.publishStatusNoRecord(ctx)
			res.Refusal = &refusal
			if refusal == refusalNone && st != nil {
				res.Publish = st
			}
		default:
			refusal := refusalPublishFailed
			res.Refusal = &refusal
		}
		return
	}
	var refusal string
	var st *publishState
	switch req.Op {
	case opPublishStatus:
		refusal, st = h.publishStatus(ctx, rec)
	case opPublishSetup:
		refusal, st = h.publishSetup(ctx, req, rec, on)
	case opPublishAdd:
		refusal = h.publishAdd(ctx, req, rec, on)
	case opPublishChange:
		refusal = h.publishChange(ctx, req, rec, on)
	case opPublishRemove:
		refusal = h.publishRemove(ctx, req, rec, on)
	case opPublishOff:
		refusal = h.publishOff(ctx, rec)
	case opPublishOn:
		refusal = h.publishOn(ctx, rec, on)
	case opPublishUnlock:
		refusal = h.publishUnlock(ctx, rec, on)
	case opPublishUpdate:
		refusal = h.publishUpdate(ctx, rec, on)
	case opPublishSecond:
		refusal, st = h.publishSecond(ctx, req, rec, on)
	case opPublishSecondConfirm:
		refusal, st = h.publishSecondConfirm(ctx, req, rec, on)
	default:
		refusal = refusalPublishFailed
	}
	res.Refusal = &refusal
	if refusal == refusalNone && st != nil {
		res.Publish = st
	}
}

// publishStatus answers the state of V7 and the update check of V11.
func (h packageHost) publishStatus(ctx context.Context, rec *publishRecord) (string, *publishState) {
	st := &publishState{Apps: []publishAppState{}}
	if rec == nil {
		return refusalNone, st
	}
	st.Setup, st.Base, st.User, st.Second, st.Off = true, rec.Base, rec.User, rec.Second, rec.Off
	if pend, err := h.readPublishPending(); err == nil && pend != nil && pend.User == rec.User {
		st.Pending = true // a second factor waits for its one code (PUB2)
	}
	rows, _, refusal := h.listContainers(ctx, engineRef)
	if refusal != refusalNone {
		return refusal, nil
	}
	if row := publishComponentRow(rows, publishProxyName); row != nil {
		st.Proxy.Running = row.State == "running"
		st.Proxy.Pinned = imagePinned(row.Image, publishProxyImage)
	}
	if row := publishComponentRow(rows, publishLoginName); row != nil {
		st.Login.Running = row.State == "running"
		st.Login.Pinned = imagePinned(row.Image, publishLoginImage)
	}
	ups, refusal := h.publishUps(ctx, rec)
	if refusal != refusalNone {
		return refusal, nil
	}
	for _, a := range rec.Apps {
		_, up := ups[a.App]
		st.Apps = append(st.Apps, publishAppState{App: a.App, Sub: a.Sub, Login: a.Login, Up: up})
	}
	return refusalNone, st
}

// publishStatusNoRecord answers the status when the record cannot be read
// (review PUB1, blocker 8): the live components from the container list,
// nothing guessed from a record. Setup stays false — the broker refuses any
// setup state without a base name, and a setup is refused on this path
// anyway, so nothing can overwrite an unreadable record.
func (h packageHost) publishStatusNoRecord(ctx context.Context) (string, *publishState) {
	st := &publishState{Apps: []publishAppState{}}
	rows, _, refusal := h.listContainers(ctx, engineRef)
	if refusal != refusalNone {
		return refusal, nil
	}
	proxy := publishComponentRow(rows, publishProxyName)
	login := publishComponentRow(rows, publishLoginName)
	if proxy != nil {
		st.Proxy.Running = proxy.State == "running"
		st.Proxy.Pinned = imagePinned(proxy.Image, publishProxyImage)
	}
	if login != nil {
		st.Login.Running = login.State == "running"
		st.Login.Pinned = imagePinned(login.Image, publishLoginImage)
	}
	return refusalNone, st
}

// publishSetup makes the setup of V4 and V6: the folders, the users file with
// the bcrypt hash, the environment of the login, the configuration of V4, and
// the two containers. The second factor is optional (owner, 2026-12-29) and
// counts only after one matching code (PUB2): its secret waits root-only as
// pending, the users file gets it from publish.secondconfirm, and the
// provisioning URI travels in this answer only.
func (h packageHost) publishSetup(ctx context.Context, req request, rec *publishRecord, on deployHost) (string, *publishState) {
	if rec != nil {
		return refusalPublishAlreadySetup, nil
	}
	if free, ok := h.freeMemoryMB(); !ok || free < publishMinFreeMB {
		return refusalPublishMemoryLow, nil
	}
	if !on.memoryLimit {
		return refusalNoMemoryLimit, nil
	}
	p := req.Publish
	if p == nil {
		return refusalPublishFailed, nil
	}
	pw, _, err := h.readPublishGrant(req.CorrelationID)
	if err != nil {
		return refusalPublishFailed, nil
	}
	// The account of V6: stored only as a bcrypt hash, never shown, logged
	// or audited.
	hash, err := bcrypt.GenerateFromPassword([]byte(pw), bcrypt.DefaultCost)
	if err != nil {
		return refusalPublishFailed, nil
	}
	secret := ""
	if p.Second {
		if secret, err = newTOTPSecret(); err != nil {
			return refusalPublishFailed, nil
		}
		// The pending secret is written before anything starts; every
		// failure below takes it back.
		if err := h.writePublishPending(&publishPending{User: p.User, Secret: secret}); err != nil {
			return refusalPublishFailed, nil
		}
	}
	ok := false
	defer func() {
		if !ok {
			h.removePublishPending()
		}
	}()
	// The folders of the two containers, owned by the engine's user.
	folder, refusal := h.appFolders("", publishFolder, []string{"proxy-data", "proxy-config", "login-data"}, on.uid, on.gid)
	if refusal != refusalNone {
		return refusal, nil
	}
	// The download first (V11: download first, replace, check).
	for _, image := range []string{publishProxyImage, publishLoginImage} {
		if refusal := h.pull(ctx, image, on.uid, on.gid); refusal != refusalNone {
			return refusal, nil
		}
	}
	// The users file still without the secret of the second factor: it goes
	// in only after the one code of publish.secondconfirm.
	if refusal := h.writePublishUsers(folder, p.User, string(hash), "", on); refusal != refusalNone {
		return refusal, nil
	}
	if err := h.privateFile(folder+"/login.env", loginEnv(p.Base), on.uid, on.gid); err != nil {
		return refusalFolder, nil
	}
	rec = &publishRecord{Base: p.Base, User: p.User, Second: false, Apps: []publishRecordApp{}}
	// The login first: without it every protected name would answer 502.
	// Remove a leftover of an interrupted setup first (review PUB1,
	// blocker 4): the engine refuses a run whose name is already in use.
	h.run(ctx, podmanTool, []string{"rm", "--force", "--ignore", publishLoginName})
	if _, code, err := h.run(ctx, podmanTool, publishLoginArgs(folder)); err != nil || code != 0 {
		return refusalPublishFailed, nil
	}
	if !h.publishAnswers(ctx, publishLoginPort) {
		h.run(ctx, podmanTool, []string{"rm", "--force", publishLoginName})
		return refusalPublishFailed, nil
	}
	// The configuration of V4, validated before the proxy starts (V11); on a
	// failure the login goes back too, so that nothing half-set-up runs. A
	// new name never went live, so this path is not fail-closed.
	if refusal := h.applyCaddyfile(ctx, folder, renderCaddyfile(rec, map[string]int{}), on, true, false); refusal != refusalNone {
		h.run(ctx, podmanTool, []string{"rm", "--force", publishLoginName})
		return refusal, nil
	}
	if err := h.writePublishRecord(rec); err != nil {
		h.run(ctx, podmanTool, []string{"rm", "--force", publishProxyName})
		h.run(ctx, podmanTool, []string{"rm", "--force", publishLoginName})
		return refusalPublishFailed, nil
	}
	h.keepStartedApps()
	if _, code, err := h.run(ctx, systemctl, []string{"--user", "enable", systemctlUserUnit}); err != nil || code != 0 {
		return refusalPublishFailed, nil
	}
	// Both containers come back after a reboot through the same
	// podman-restart.service as the apps (V11).
	st := &publishState{Setup: true, Base: rec.Base, User: rec.User, Second: rec.Second, Apps: []publishAppState{}}
	if p.Second {
		// The provisioning URI of the second factor (V6): shown once, in
		// this answer only, never in a record or a journal line. The setup
		// counts as done only after the one code of publish.secondconfirm
		// (D-C195), and the answer says so: the second factor is pending,
		// so that the page asks for the code.
		st.Provisioning = "otpauth://totp/" + p.User + "?secret=" + secret + "&issuer=Oarfish"
		st.Pending = true
	}
	ok = true
	return refusalNone, st
}

// publishAppRow resolves an app id to its live container row (V11: the worker
// sees the container itself; no request carries a port).
func (h packageHost) publishAppRow(ctx context.Context, app string) (*containerRow, string) {
	rows, _, refusal := h.listContainers(ctx, engineRef)
	if refusal != refusalNone {
		return nil, refusal
	}
	for i := range rows {
		row := &rows[i]
		// A list app by its template, an own container by its name
		// (oarfish-own-<name>, ADR 0023 D).
		if row.Template == app || row.Own != "" && row.Name == app {
			return row, refusalNone
		}
	}
	return nil, refusalPublishAppUnknown
}

// publishAdd publishes one app (V5, V7, V11).
func (h packageHost) publishAdd(ctx context.Context, req request, rec *publishRecord, on deployHost) string {
	if rec == nil {
		return refusalPublishNotSetup
	}
	if rec.Off {
		return refusalPublishOff // while off, nothing starts (review PUB1, blocker 1)
	}
	p := req.Publish
	if p == nil {
		return refusalPublishFailed
	}
	if p.Sub == "auth" {
		return refusalPublishNameTaken
	}
	for _, a := range rec.Apps {
		if a.Sub == p.Sub || a.App == p.App {
			return refusalPublishNameTaken
		}
	}
	if len(rec.Apps) >= maxPublishApps {
		return refusalPublishNameTaken
	}
	row, refusal := h.publishAppRow(ctx, p.App)
	if refusal != refusalNone {
		return refusal
	}
	if row.State != "running" || row.Port < firstPort || row.Port > lastPort {
		return refusalPublishAppNotUp
	}
	rec.Apps = append(rec.Apps, publishRecordApp{App: p.App, Sub: p.Sub, Login: p.Login, Port: row.Port})
	// A new name never went live, so the way back is safe (review PUB1,
	// blocker 2: only the paths that take a name out fail closed).
	return h.publishApply(ctx, rec, on, false)
}

// publishChange changes the login of a published app (V7).
func (h packageHost) publishChange(ctx context.Context, req request, rec *publishRecord, on deployHost) string {
	if rec == nil {
		return refusalPublishNotSetup
	}
	if rec.Off {
		return refusalPublishOff
	}
	p := req.Publish
	if p == nil {
		return refusalPublishFailed
	}
	i := slices.IndexFunc(rec.Apps, func(a publishRecordApp) bool { return a.App == p.App })
	if i < 0 {
		return refusalPublishNotPublished
	}
	// Towards more protection (app -> extra) the change fails closed: if the
	// new configuration cannot be applied, the old one without the extra
	// login must not keep serving the name (review PUB1, blocker 2).
	failClosed := rec.Apps[i].Login == "app" && p.Login == "extra"
	rec.Apps[i].Login = p.Login
	return h.publishApply(ctx, rec, on, failClosed)
}

// publishRemove takes the name of an app out of the proxy (V7, V11). It
// fails closed (review PUB1, blocker 2): if the new configuration cannot be
// applied, the proxy is removed instead of keeping the name served.
func (h packageHost) publishRemove(ctx context.Context, req request, rec *publishRecord, on deployHost) string {
	if rec == nil {
		return refusalPublishNotSetup
	}
	if rec.Off {
		return refusalPublishOff
	}
	p := req.Publish
	if p == nil {
		return refusalPublishFailed
	}
	i := slices.IndexFunc(rec.Apps, func(a publishRecordApp) bool { return a.App == p.App })
	if i < 0 {
		return refusalPublishNotPublished
	}
	rec.Apps = slices.Delete(rec.Apps, i, i+1)
	return h.publishApply(ctx, rec, on, true)
}

// publishApply writes the record and applies the configuration of V4 with
// the way back of V11. failClosed (review PUB1, blocker 2 and second round
// item 1) says that the operation takes a name out or adds protection: on
// ANY failure — including the early returns before the configuration is
// applied, a failed record read or write, an unreadable container list, a
// failed folder step — the proxy is removed and the new record stays, so
// that no name keeps being served unprotected; otherwise the old record and
// file go back.
func (h packageHost) publishApply(ctx context.Context, rec *publishRecord, on deployHost, failClosed bool) string {
	// fail answers a refusal of an early return: on a fail-closed path the
	// proxy is removed first (review PUB1, second round item 1).
	fail := func(refusal string) string {
		if failClosed {
			h.publishFailClosed(ctx)
		}
		return refusal
	}
	old, err := h.readPublishRecord()
	if err != nil {
		return fail(refusalPublishFailed)
	}
	if err := h.writePublishRecord(rec); err != nil {
		return fail(refusalPublishFailed)
	}
	ups, refusal := h.publishUps(ctx, rec)
	if refusal != refusalNone {
		return fail(refusal)
	}
	folder, refusal := h.appFolders("", publishFolder, []string{"proxy-data", "proxy-config", "login-data"}, on.uid, on.gid)
	if refusal != refusalNone {
		return fail(refusal)
	}
	if refusal := h.applyCaddyfile(ctx, folder, renderCaddyfile(rec, ups), on, true, failClosed); refusal != refusalNone {
		// The apply has already failed closed when the path is one (D-C185:
		// removed before the swap, stopped after it); on the other paths the
		// old record and file go back.
		if !failClosed {
			if old != nil {
				_ = h.writePublishRecord(old)
			} else {
				_ = os.Remove(filepath.Join(h.stateDir, publishRecordName))
			}
		}
		return refusal
	}
	return refusalNone
}

// publishOff removes the two containers and marks the record off (V7, V11,
// review PUB1, blockers 1 and 8): no reboot and no app change brings them
// back, because they are removed and the record says off. It works even
// when the record cannot be read (rec is nil then): the containers are
// removed regardless, and an unreadable record makes every other path
// return early anyway. Settings, certificates and accounts are kept.
func (h packageHost) publishOff(ctx context.Context, rec *publishRecord) string {
	worst := refusalNone
	for _, name := range []string{publishProxyName, publishLoginName} {
		_, code, err := h.run(ctx, podmanTool, []string{"rm", "--force", "--ignore", name})
		if errors.Is(err, fs.ErrNotExist) {
			// The engine binary is gone (review PUB1, second round item 3):
			// there is no container to remove.
			continue
		}
		if err != nil || code != 0 {
			worst = refusalPublishFailed
		}
	}
	if rec != nil && !rec.Off {
		rec.Off = true
		if err := h.writePublishRecord(rec); err != nil {
			return refusalPublishFailed
		}
	}
	return worst
}

// publishOffNoEngine marks the record off when the engine is gone (review
// PUB1, second round item 3): without an engine there is no container to
// remove, and the record is the only state left. An unreadable or missing
// record is left alone — nothing is guessed — and answers success all the
// same, because there is nothing to remove. No engine command is run: the
// worker stays root, and root must never touch the engine's store.
func (h packageHost) publishOffNoEngine() string {
	rec, err := h.readPublishRecord()
	if err != nil || rec == nil || rec.Off {
		return refusalNone
	}
	rec.Off = true
	if err := h.writePublishRecord(rec); err != nil {
		return refusalPublishFailed
	}
	return refusalNone
}

// publishOn switches publishing on again after publish.off (review PUB1,
// blocker 1): the containers are started from the kept record and the
// configuration is applied from the live state. It is idempotent — called
// when everything already runs, it changes nothing. On a failure it goes
// back to off and removes what it started, so that nothing half-on runs.
func (h packageHost) publishOn(ctx context.Context, rec *publishRecord, on deployHost) string {
	if rec == nil {
		return refusalPublishNotSetup
	}
	folder, refusal := h.appFolders("", publishFolder, []string{"proxy-data", "proxy-config", "login-data"}, on.uid, on.gid)
	if refusal != refusalNone {
		return refusal
	}
	back := func() string {
		rec.Off = true
		_ = h.writePublishRecord(rec)
		h.run(ctx, podmanTool, []string{"rm", "--force", "--ignore", publishProxyName})
		h.run(ctx, podmanTool, []string{"rm", "--force", "--ignore", publishLoginName})
		return refusalPublishFailed
	}
	// The record says on first: a power cut between the record and the
	// containers leaves no container that the record disowns.
	wasOff := rec.Off
	rec.Off = false
	if err := h.writePublishRecord(rec); err != nil {
		rec.Off = wasOff
		return refusalPublishFailed
	}
	// The login first: without it every protected name would answer 502.
	h.run(ctx, podmanTool, []string{"rm", "--force", "--ignore", publishLoginName})
	start := func() bool {
		_, code, err := h.run(ctx, podmanTool, publishLoginArgs(folder))
		return err == nil && code == 0
	}
	if !start() && !start() {
		return back()
	}
	if !h.publishAnswers(ctx, publishLoginPort) {
		return back()
	}
	ups, refusal := h.publishUps(ctx, rec)
	if refusal != refusalNone {
		return back()
	}
	if refusal := h.applyCaddyfile(ctx, folder, renderCaddyfile(rec, ups), on, true, false); refusal != refusalNone {
		return back()
	}
	h.keepStartedApps()
	if _, code, err := h.run(ctx, systemctl, []string{"--user", "enable", systemctlUserUnit}); err != nil || code != 0 {
		return back()
	}
	return refusalNone
}

// restartLogin stops and starts the login program (V6): the lock is gone and
// the sessions stay. Never podman restart (V11). The stopped container is
// removed before the run (review PUB1, blocker 4): the engine refuses a run
// whose name is already in use, and the login would stay down.
func (h packageHost) restartLogin(ctx context.Context, folder string) string {
	h.run(ctx, podmanTool, []string{"stop", publishLoginName})
	h.run(ctx, podmanTool, []string{"rm", "--force", "--ignore", publishLoginName})
	start := func() bool {
		_, code, err := h.run(ctx, podmanTool, publishLoginArgs(folder))
		return err == nil && code == 0
	}
	if !start() && !start() {
		return refusalPublishFailed
	}
	if !h.publishAnswers(ctx, publishLoginPort) {
		return refusalPublishFailed
	}
	return refusalNone
}

// publishUnlock stops and starts the login program (V6): the lock is gone and
// the sessions stay.
func (h packageHost) publishUnlock(ctx context.Context, rec *publishRecord, on deployHost) string {
	if rec == nil {
		return refusalPublishNotSetup
	}
	if rec.Off {
		return refusalPublishOff
	}
	folder, refusal := h.appFolders("", publishFolder, []string{"proxy-data", "proxy-config", "login-data"}, on.uid, on.gid)
	if refusal != refusalNone {
		return refusal
	}
	return h.restartLogin(ctx, folder)
}

// publishSecond switches the second factor of the extra login on or off after
// the setup (D-C186): it needs the password of the extra login, which the
// worker verifies against the bcrypt hash of its users file, and the
// administration mode (the broker checks the grant). Switching off is one
// step — the lost-phone case needs no code. Switching on makes a new secret
// that waits root-only as pending; its provisioning URI travels in this
// answer only, and publish.secondconfirm activates it after one matching
// code. A failed change keeps the old state.
func (h packageHost) publishSecond(ctx context.Context, req request, rec *publishRecord, on deployHost) (string, *publishState) {
	if rec == nil {
		return refusalPublishNotSetup, nil
	}
	if rec.Off {
		return refusalPublishOff, nil
	}
	p := req.Publish
	if p == nil {
		return refusalPublishFailed, nil
	}
	pw, _, err := h.readPublishGrant(req.CorrelationID)
	if err != nil {
		return refusalPublishFailed, nil
	}
	folder, refusal := h.appFolders("", publishFolder, []string{"proxy-data", "proxy-config", "login-data"}, on.uid, on.gid)
	if refusal != refusalNone {
		return refusal, nil
	}
	user, hash, secret, err := h.readPublishUsers(folder)
	if err != nil || user != rec.User {
		return refusalPublishFailed, nil
	}
	if bcrypt.CompareHashAndPassword([]byte(hash), []byte(pw)) != nil {
		return refusalPublishPasswordWrong, nil
	}
	if p.Second {
		// Switch on: a new secret waits for the one code. Nothing on the
		// host changes yet, so a failure here keeps the old state.
		newSecret, err := newTOTPSecret()
		if err != nil {
			return refusalPublishFailed, nil
		}
		if err := h.writePublishPending(&publishPending{User: rec.User, Secret: newSecret}); err != nil {
			return refusalPublishFailed, nil
		}
		refusal, st := h.publishStatus(ctx, rec)
		if refusal == refusalNone && st != nil {
			st.Provisioning = "otpauth://totp/" + rec.User + "?secret=" + newSecret + "&issuer=Oarfish"
		}
		return refusal, st
	}
	// Switch off: a confirmed secret goes out of the users file and the login
	// starts again without it. A pending secret is only discarded: while it
	// waits the users file carries no secret, so the login needs no restart.
	// On a failure the old users file and the old record go back.
	if !rec.Second && secret == "" {
		pend, err := h.readPublishPending()
		if err != nil {
			return refusalPublishFailed, nil
		}
		if pend != nil {
			// A pending secret without a confirmed factor: discarding it
			// changes nothing but the pending file.
			h.removePublishPending()
		}
		refusal, st := h.publishStatus(ctx, rec)
		return refusal, st // nothing confirmed to switch off
	}
	oldLine := user + ":" + hash
	if secret != "" {
		oldLine += ":" + secret
	}
	back := func() {
		_ = h.privateFile(publishUsersPath(folder), oldLine+"\n", on.uid, on.gid)
		_ = h.restartLogin(ctx, folder)
	}
	if refusal := h.writePublishUsers(folder, user, hash, "", on); refusal != refusalNone {
		return refusal, nil
	}
	if refusal := h.restartLogin(ctx, folder); refusal != refusalNone {
		back()
		return refusalPublishFailed, nil
	}
	rec.Second = false
	if err := h.writePublishRecord(rec); err != nil {
		rec.Second = true
		back()
		return refusalPublishFailed, nil
	}
	h.removePublishPending()
	refusal, st := h.publishStatus(ctx, rec)
	return refusal, st
}

// publishSecondConfirm activates a pending second factor after one matching
// code (PUB2, the owner decision of PUB2): the password of the extra login
// and the code both travel in the memory-backed file of the fixed rule; the
// worker verifies the password against the bcrypt hash of its users file and
// the code against the pending secret (RFC 6238, the window of ADR 0024 T1).
// Only then does the secret go into the users file, the login starts again
// with it, and the record says the second factor is on — before that, a setup
// or a switch on does not count as done. A wrong code changes nothing.
func (h packageHost) publishSecondConfirm(ctx context.Context, req request, rec *publishRecord, on deployHost) (string, *publishState) {
	if rec == nil {
		return refusalPublishNotSetup, nil
	}
	if rec.Off {
		return refusalPublishOff, nil
	}
	pw, code, err := h.readPublishGrant(req.CorrelationID)
	if err != nil {
		return refusalPublishFailed, nil
	}
	folder, refusal := h.appFolders("", publishFolder, []string{"proxy-data", "proxy-config", "login-data"}, on.uid, on.gid)
	if refusal != refusalNone {
		return refusal, nil
	}
	pend, err := h.readPublishPending()
	if err != nil {
		return refusalPublishFailed, nil
	}
	if pend == nil || pend.User != rec.User {
		return refusalPublishSecondPending, nil
	}
	user, hash, secret, err := h.readPublishUsers(folder)
	if err != nil || user != rec.User {
		return refusalPublishFailed, nil
	}
	if bcrypt.CompareHashAndPassword([]byte(hash), []byte(pw)) != nil {
		return refusalPublishPasswordWrong, nil
	}
	raw, err := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(pend.Secret)
	if err != nil || len(raw) != 20 {
		return refusalPublishFailed, nil
	}
	if !totpMatch(raw, code, h.clock()) {
		return refusalPublishCodeInvalid, nil
	}
	// One matching code: the secret goes into the users file and the login
	// starts again with it. On a failure the old state goes back.
	oldLine := user + ":" + hash
	if secret != "" {
		oldLine += ":" + secret
	}
	back := func() {
		_ = h.privateFile(publishUsersPath(folder), oldLine+"\n", on.uid, on.gid)
		_ = h.restartLogin(ctx, folder)
	}
	if refusal := h.writePublishUsers(folder, user, hash, pend.Secret, on); refusal != refusalNone {
		return refusal, nil
	}
	if refusal := h.restartLogin(ctx, folder); refusal != refusalNone {
		back()
		return refusalPublishFailed, nil
	}
	rec.Second = true
	if err := h.writePublishRecord(rec); err != nil {
		rec.Second = false
		back()
		return refusalPublishFailed, nil
	}
	h.removePublishPending()
	refusal, st := h.publishStatus(ctx, rec)
	return refusal, st
}

// publishUpdate replaces the two containers with the images this version
// names (V11): download first, replace, check, go back on failure.
func (h packageHost) publishUpdate(ctx context.Context, rec *publishRecord, on deployHost) string {
	if rec == nil {
		return refusalPublishNotSetup
	}
	if rec.Off {
		return refusalPublishOff
	}
	folder, refusal := h.appFolders("", publishFolder, []string{"proxy-data", "proxy-config", "login-data"}, on.uid, on.gid)
	if refusal != refusalNone {
		return refusal
	}
	rows, _, refusal := h.listContainers(ctx, engineRef)
	if refusal != refusalNone {
		return refusal
	}
	for _, image := range []string{publishProxyImage, publishLoginImage} {
		if refusal := h.pull(ctx, image, on.uid, on.gid); refusal != refusalNone {
			return refusal
		}
	}
	for _, c := range []struct {
		name  string
		args  []string
		image string
		port  int
	}{
		{publishLoginName, publishLoginArgs(folder), publishLoginImage, publishLoginPort},
		{publishProxyName, publishProxyArgs(folder), publishProxyImage, publishHTTPPort},
	} {
		row := publishComponentRow(rows, c.name)
		if row == nil {
			continue // not running; nothing to replace
		}
		if imagePinned(row.Image, c.image) {
			continue // already the pinned image (compared by digest, review PUB1, blocker 5)
		}
		old := row.Image
		h.run(ctx, podmanTool, []string{"stop", c.name})
		h.run(ctx, podmanTool, []string{"rm", "--force", c.name})
		ok := false
		for attempt := 0; attempt < 2 && !ok; attempt++ {
			_, code, err := h.run(ctx, podmanTool, c.args)
			ok = err == nil && code == 0
		}
		if !ok || !h.publishAnswers(ctx, c.port) {
			// Go back (V11): the old image is still there.
			h.run(ctx, podmanTool, []string{"rm", "--force", "--ignore", c.name})
			back := slices.Clone(c.args)
			back[len(back)-1] = old
			_, _, _ = h.run(ctx, podmanTool, back)
			return refusalPublishFailed
		}
	}
	return refusalNone
}

// publishChangesContainer says whether an operation changes an app's
// container, so that a published name must follow it (V11).
func publishChangesContainer(op string) bool {
	switch op {
	case opContainersStart, opContainersStop, opContainersRestart,
		opContainersRemove, opContainersRemoveData, opContainersUpdate, opContainersUpdateBack:
		return true
	}
	return false
}

// publishBeforeChange takes the name of the app of a container out of the
// proxy before the container changes (V11: the same root-side operation
// takes the name out first). With drop, the binding goes too (a removed app:
// a publication never outlives its app). It fails closed (review PUB1,
// blocker 2): when the record or the container list cannot be read, or the
// new configuration cannot be applied, the proxy is removed, so that no name
// keeps being served. While publishing is off it only keeps the record (a
// removed app loses its binding); nothing starts.
func (h packageHost) publishBeforeChange(ctx context.Context, containerID string, drop bool, on deployHost) {
	rec, err := h.readPublishRecord()
	if err != nil {
		h.publishFailClosed(ctx)
		return
	}
	if rec == nil {
		return
	}
	rows, _, refusal := h.listContainers(ctx, engineRef)
	if refusal != refusalNone {
		if !rec.Off {
			h.publishFailClosed(ctx)
		}
		return
	}
	i := slices.IndexFunc(rows, func(r containerRow) bool { return r.ID == containerID })
	if i < 0 {
		return
	}
	app := rows[i].Template
	if app == "" && rows[i].Own != "" {
		app = rows[i].Name // an own container is named oarfish-own-<name>
	}
	j := slices.IndexFunc(rec.Apps, func(a publishRecordApp) bool { return a.App == app })
	if j < 0 {
		return
	}
	if rec.Off {
		// While off only the record changes: a removed app loses its
		// binding, and nothing starts (review PUB1, blocker 1).
		if drop {
			rec.Apps = slices.Delete(rec.Apps, j, j+1)
			if err := h.writePublishRecord(rec); err != nil {
				h.publishFailClosed(ctx)
			}
		}
		return
	}
	if drop {
		rec.Apps = slices.Delete(rec.Apps, j, j+1)
		if err := h.writePublishRecord(rec); err != nil {
			h.publishFailClosed(ctx)
			return
		}
	}
	// renderWithout fails closed itself (D-C185): on a refusal the proxy is
	// removed before the swap or stopped after it.
	_ = h.renderWithout(ctx, rec, app, on)
}

// renderWithout applies the configuration without one app, whatever its
// container does right now (V11: the name goes out first). It answers the
// refusal of the apply, so that the caller can fail closed (review PUB1,
// blocker 2). An absent proxy stays absent (start=false). The path takes a
// name out, so it is fail-closed (D-C185): its own early returns remove the
// proxy, and the apply stops it after the swap.
func (h packageHost) renderWithout(ctx context.Context, rec *publishRecord, without string, on deployHost) string {
	fail := func(refusal string) string {
		h.publishFailClosed(ctx)
		return refusal
	}
	folder, refusal := h.appFolders("", publishFolder, []string{"proxy-data", "proxy-config", "login-data"}, on.uid, on.gid)
	if refusal != refusalNone {
		return fail(refusal)
	}
	ups, refusal := h.publishUps(ctx, rec)
	if refusal != refusalNone {
		return fail(refusal)
	}
	delete(ups, without)
	return h.applyCaddyfile(ctx, folder, renderCaddyfile(rec, ups), on, false, true)
}

// syncPublish re-renders the configuration after a change of an app's
// container (V11: a name follows its app, not a port number; it is written
// again only after the worker has seen the container on its port). It does
// nothing when nothing is set up, when the record cannot be read (the path
// before the change already failed closed), and while publishing is off
// (review PUB1, blocker 1: no name comes back, nothing starts). An absent
// proxy stays absent (start=false).
func (h packageHost) syncPublish(ctx context.Context, on deployHost) {
	rec, err := h.readPublishRecord()
	if err != nil || rec == nil || rec.Off {
		return
	}
	folder, refusal := h.appFolders("", publishFolder, []string{"proxy-data", "proxy-config", "login-data"}, on.uid, on.gid)
	if refusal != refusalNone {
		return
	}
	ups, refusal := h.publishUps(ctx, rec)
	if refusal != refusalNone {
		return
	}
	// The ports of the record follow the live containers (V11).
	for i := range rec.Apps {
		if port, up := ups[rec.Apps[i].App]; up {
			rec.Apps[i].Port = port
		}
	}
	_ = h.writePublishRecord(rec)
	// A name comes back here, never goes out: a failure puts the old file
	// back, so the direction stays safe.
	_ = h.applyCaddyfile(ctx, folder, renderCaddyfile(rec, ups), on, false, false)
}

// publishPortHeld says whether a port belongs to a published app (V11: a port
// of a published app is not handed to another one).
func (h packageHost) publishPortHeld(port int) bool {
	rec, err := h.readPublishRecord()
	if err != nil || rec == nil {
		return false
	}
	return slices.ContainsFunc(rec.Apps, func(a publishRecordApp) bool { return a.Port == port })
}
