// Signing in to a registry (ADR 0023 E) and what every download shares: the
// sign-in for the image's registry and the fixed codes for what the engine
// says. A token lies in one file only root reads. While the engine needs it, a
// second file on the memory file system of the engine's user holds the one
// entry; it goes when the step ends, and what a crash left goes with the next.
package main

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"unicode"

	"github.com/swingstate/oarfish/backend/internal/owncontainer"
)

const (
	registriesDir   = "registries"
	maxRegistries   = 8
	maxRegistryFile = 32 << 10
	maxToken        = 8 << 10

	// passPrefix starts the name of every short-lived file of a secret.
	passPrefix = "oarfish-pass-"
)

// The fixed codes for an image that did not come, and for a sign-in.
const (
	refusalRateLimited  = "image_rate_limited"
	refusalAuthRequired = "image_auth_required"
	refusalLoginFailed  = "image_login_failed"
	refusalImageMissing = "image_not_found"
	refusalImageArch    = "image_arch_mismatch"
	refusalNoRegistry   = "registry_unreachable"
	refusalRegistryTLS  = "registry_tls"
	refusalFull         = "registry_limit"
)

// engineTalk runs the engine with a text on its standard input and answers
// what it printed and, apart from it, its errors. Neither is shown or logged.
type engineTalk func(ctx context.Context, args []string, input string) (out, said []byte, exit int, err error)

// registryEntry is one stored sign-in.
type registryEntry struct {
	Registry string `json:"registry"`
	User     string `json:"user"`
	Token    string `json:"token"`
}

var reRegistryFile = regexp.MustCompile(`^[0-9a-f]{32}\.json$`)

func (e registryEntry) valid() bool {
	odd := func(r rune) bool { return !unicode.IsPrint(r) }
	return owncontainer.ValidRegistry(e.Registry) &&
		e.User != "" && len(e.User) <= 128 && !strings.ContainsRune(e.User, ':') && !strings.ContainsFunc(e.User, odd) &&
		e.Token != "" && len(e.Token) <= maxToken && !strings.ContainsFunc(e.Token, odd)
}

// imageProblems are parts of the engine's error text, the narrower first.
var imageProblems = []struct{ part, refusal string }{
	{"toomanyrequests", refusalRateLimited},
	{"429 (too many requests)", refusalRateLimited},
	{"429 too many requests", refusalRateLimited},
	{"no space left on device", refusalNoSpace},
	{"no image found in image index for architecture", refusalImageArch},
	{"no image found in manifest list for architecture", refusalImageArch},
	{"invalid username/password", refusalLoginFailed},
	{"incorrect username or password", refusalLoginFailed},
	{"manifest unknown", refusalImageMissing},
	{"name unknown", refusalImageMissing},
	{"tls: ", refusalRegistryTLS},
	{"x509: ", refusalRegistryTLS},
	{"server gave http response to https client", refusalRegistryTLS},
	{"dial tcp", refusalNoRegistry},
	{"i/o timeout", refusalNoRegistry},
	{"tls handshake timeout", refusalNoRegistry},
	{"connection reset", refusalNoRegistry},
	{"connection refused", refusalNoRegistry},
	{"no route to host", refusalNoRegistry},
	{"network is unreachable", refusalNoRegistry},
	{"unexpected eof", refusalNoRegistry},
	{"context deadline exceeded", refusalNoRegistry},
	{"unexpected http status: 5", refusalNoRegistry},
	{"invalid status code from registry 5", refusalNoRegistry},
	{"requested access to the resource is denied", refusalAuthRequired},
	{"authentication required", refusalAuthRequired},
	{"unauthorized", refusalAuthRequired},
	{"403 (forbidden)", refusalAuthRequired},
	{"403 forbidden", refusalAuthRequired},
}

// imageProblem is the code for what the engine said. The name of the image is
// a part of that text, so it is taken out first.
func imageProblem(said []byte, image string) string {
	text := string(said)
	if image != "" {
		text = strings.ReplaceAll(text, image, "")
	}
	text = strings.ToLower(text)
	for _, p := range imageProblems {
		if strings.Contains(text, p.part) {
			return p.refusal
		}
	}
	return refusalDownload
}

// registries reads the stored sign-ins, by file name.
func (h packageHost) registries() (map[string]registryEntry, error) {
	out := map[string]registryEntry{}
	dir := filepath.Join(h.stateDir, registriesDir)
	ents, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return out, nil
	}
	if err != nil {
		return nil, err
	}
	for _, e := range ents {
		if !reRegistryFile.MatchString(e.Name()) {
			continue
		}
		b, err := readBounded(filepath.Join(dir, e.Name()), maxRegistryFile)
		var r registryEntry
		if err != nil || json.Unmarshal(b, &r) != nil || !r.valid() {
			return nil, errors.New("a sign-in cannot be read")
		}
		out[e.Name()] = r
	}
	return out, nil
}

// passFolder is the runtime folder of the engine's user, in memory.
func passFolder(uid int) string { return "/run/user/" + strconv.Itoa(uid) }

// sweepPasses removes what an earlier step left when it was cut off.
func (h packageHost) sweepPasses(uid int) {
	left, _ := filepath.Glob(h.path(passFolder(uid)) + "/" + passPrefix + "*")
	for _, f := range left {
		_ = os.Remove(f)
	}
}

// pass writes a short-lived file for the engine's user under a name nobody can
// know before. The folder is the user's: nothing in it is followed.
func (h packageHost) pass(text string, uid, gid int) (name string, drop func(), err error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", nil, err
	}
	name = passFolder(uid) + "/" + passPrefix + hex.EncodeToString(b)
	at := h.path(name)
	f, err := os.OpenFile(at, os.O_WRONLY|os.O_CREATE|os.O_EXCL|syscall.O_NOFOLLOW, 0o600)
	if err != nil {
		return "", nil, err
	}
	_, err = f.WriteString(text)
	if err = errors.Join(err, f.Chown(uid, gid), f.Close()); err != nil {
		_ = os.Remove(at)
		return "", nil, err
	}
	return name, func() { _ = os.Remove(at) }, nil
}

// signedIn answers the arguments that hand the engine the sign-in for one
// registry: none when there is none.
func (h packageHost) signedIn(registry string, uid, gid int) (args []string, drop func(), refusal string) {
	all, err := h.registries()
	if err != nil {
		return nil, nil, refusalEngineFailed
	}
	for _, e := range all {
		if e.Registry != registry {
			continue
		}
		text, err := json.Marshal(map[string]any{"auths": map[string]any{
			e.Registry: map[string]string{"auth": base64.StdEncoding.EncodeToString([]byte(e.User + ":" + e.Token))}}})
		if err != nil {
			return nil, nil, refusalEngineFailed
		}
		name, drop, err := h.pass(string(text), uid, gid)
		if err != nil {
			return nil, nil, refusalEngineFailed
		}
		return []string{"--authfile", name}, drop, refusalNone
	}
	return nil, func() {}, refusalNone
}

// pull downloads one image, with the sign-in of its registry.
func (h packageHost) pull(ctx context.Context, image string, uid, gid int) string {
	if h.talk == nil {
		if !h.podman(ctx, "pull", "--quiet", image) {
			return refusalDownload
		}
		return refusalNone
	}
	h.sweepPasses(uid)
	auth, drop, refusal := h.signedIn(owncontainer.Registry(image), uid, gid)
	if refusal != refusalNone {
		return refusal
	}
	defer drop()
	_, said, code, err := h.talk(ctx, append(append([]string{"pull", "--quiet"}, auth...), image), "")
	if err != nil || code != 0 {
		return imageProblem(said, image)
	}
	return refusalNone
}

// registrySet tries a sign-in at the registry and keeps it only when it works.
// There is one for each registry: a new one takes the place of the old.
func (h packageHost) registrySet(ctx context.Context, e registryEntry, uid, gid int) string {
	if !e.valid() || h.talk == nil {
		return refusalBadRequest
	}
	all, err := h.registries()
	if err != nil {
		return refusalEngineFailed
	}
	file := ""
	for name, have := range all {
		if have.Registry == e.Registry {
			file = name
		}
	}
	if file == "" {
		if len(all) >= maxRegistries {
			return refusalFull
		}
		id, err := randomHex(16)
		if err != nil {
			return refusalEngineFailed
		}
		file = id + ".json"
	}
	// The engine writes the sign-in into this file; it is only for the trial.
	h.sweepPasses(uid)
	trial, drop, err := h.pass(`{"auths":{}}`, uid, gid)
	if err != nil {
		return refusalEngineFailed
	}
	defer drop()
	_, said, code, err := h.talk(ctx, []string{"login", "--authfile", trial, "--username=" + e.User, "--password-stdin", e.Registry}, e.Token)
	if err != nil || code != 0 {
		switch r := imageProblem(said, e.Registry); r {
		case refusalNoRegistry, refusalRegistryTLS, refusalRateLimited:
			return r
		}
		return refusalLoginFailed
	}
	if h.keep(filepath.Join(registriesDir, file), e, maxRegistryFile) != nil {
		return refusalEngineFailed
	}
	return refusalNone
}

// keep writes a file of the state folder that only root reads, whole or not at
// all.
func (h packageHost) keep(name string, v any, most int) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	if len(b) > most {
		return errors.New("too long to keep")
	}
	at := filepath.Join(h.stateDir, name)
	if err := os.MkdirAll(filepath.Dir(at), 0o700); err != nil {
		return err
	}
	next := at + ".new"
	if err := os.Remove(next); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	f, err := os.OpenFile(next, os.O_WRONLY|os.O_CREATE|os.O_EXCL|syscall.O_NOFOLLOW, 0o600)
	if err != nil {
		return err
	}
	_, err = f.Write(b)
	if err = errors.Join(err, f.Sync(), f.Close()); err != nil {
		_ = os.Remove(next)
		return err
	}
	return os.Rename(next, at)
}

// imageFacts is what the engine knows of a downloaded image.
type imageFacts struct {
	Digest       string `json:"Digest"`
	Architecture string `json:"Architecture"`
	Config       struct {
		Volumes map[string]struct{} `json:"Volumes"`
	} `json:"Config"`
}

func (f imageFacts) volumes() []string {
	out := []string{}
	for v := range f.Config.Volumes {
		out = append(out, v)
	}
	slices.Sort(out)
	return out
}
