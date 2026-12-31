package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// librechatProvisionTimeout bounds the database wait and the account creation.
const librechatProvisionTimeout = 2 * time.Minute

const (
	librechatDBContainer = "oarfish-librechat-db"
	librechatSetupLabel  = "oarfish.setup"
)

var reLibreChatSetupToken = regexp.MustCompile(`^[0-9a-f]{32}$`)

// librechatNewSetupToken makes the ownership label of one setup attempt.
func (h packageHost) librechatNewSetupToken() (string, error) {
	if h.newSetupToken != nil {
		return h.newSetupToken()
	}
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(b[:]), nil
}

// librechatCleanupTimeout is fresh for every cleanup, even after a cancelled
// setup. Tests shorten it; production always has a bounded removal.
var librechatCleanupTimeout = 30 * time.Second

// librechatUserCount reads the account collection until MongoDB answers or the
// caller's deadline ends.
func (h packageHost) librechatUserCount(ctx context.Context) (int, bool) {
	pause := h.pause
	if pause <= 0 {
		pause = 2 * time.Second
	}
	args := []string{"exec", librechatDBContainer, "mongosh", "--host", "127.0.0.1", "--quiet", "--eval", "db.getSiblingDB(\"LibreChat\").users.countDocuments({})"}
	for {
		out, code, err := h.run(ctx, podmanTool, args)
		count, parseErr := strconv.Atoi(strings.TrimSpace(string(out)))
		if err == nil && code == 0 && parseErr == nil && count >= 0 {
			return count, true
		}
		select {
		case <-ctx.Done():
			return 0, false
		case <-time.After(pause):
		}
	}
}

// librechatNames reads the raw engine names, including parts hidden by the
// app list.
func (h packageHost) librechatNames(ctx context.Context) ([]string, string) {
	out, code, err := h.run(ctx, podmanTool, []string{"ps", "--all", "--format", "{{.Names}}"})
	if err != nil || code != 0 {
		return nil, refusalEngineFailed
	}
	return strings.Fields(string(out)), refusalNone
}

// librechatNameCollision refuses a setup before it pulls or starts anything
// when any of its fixed names already exists.
func (h packageHost) librechatNameCollision(ctx context.Context) string {
	existing, refusal := h.librechatNames(ctx)
	if refusal != refusalNone {
		return refusal
	}
	for _, name := range containerNames("librechat") {
		if slices.Contains(existing, name) {
			return refusalExists
		}
	}
	return refusalNone
}

// librechatUpdateRefusal protects an old installation with no local account:
// changing its version must not close registration before it has one.
func (h packageHost) librechatUpdateRefusal(ctx context.Context, app string) string {
	if app != "librechat" {
		return refusalNone
	}
	ctx, cancel := context.WithTimeout(ctx, librechatProvisionTimeout)
	defer cancel()
	out, code, err := h.run(ctx, podmanTool, []string{"inspect", "--type", "container", "--format", "{{.State.Running}}", librechatDBContainer})
	if err != nil || code != 0 || strings.TrimSpace(string(out)) != "true" {
		return refusalUpdateFailed
	}
	count, ok := h.librechatUserCount(ctx)
	if !ok {
		return refusalUpdateFailed
	}
	if count == 0 {
		return refusalAccountRequired
	}
	return refusalNone
}

// librechatRecoveryRefusal checks an interrupted rollback without running
// mongosh in a stopped database. If the database was stopped, it is started for
// the check and stopped again when the check refuses; a successful check leaves
// it running for restartOld or wayBack, which finish the recovery.
func (h packageHost) librechatRecoveryRefusal(ctx context.Context) string {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), wayBackDeadline)
	defer cancel()
	out, code, err := h.run(ctx, podmanTool, []string{"inspect", "--type", "container", "--format", "{{.State.Running}}", librechatDBContainer})
	if err != nil || code != 0 {
		return refusalUpdateFailed
	}
	switch strings.TrimSpace(string(out)) {
	case "true":
		return h.librechatUpdateRefusal(ctx, "librechat")
	case "false":
		if !h.podman(ctx, "start", librechatDBContainer) {
			return refusalUpdateFailed
		}
		refusal := h.librechatUpdateRefusal(ctx, "librechat")
		if refusal == refusalNone {
			return refusalNone
		}
		if !h.podman(ctx, "stop", librechatDBContainer) {
			return refusalUpdateFailed
		}
		return refusal
	default:
		return refusalUpdateFailed
	}
}

// provisionLibreChat creates the first account only when the user collection is
// empty. Existing accounts stay untouched, so a retry or a new setup with kept
// data is idempotent. The password goes only over standard input: neither the
// command line, app.env nor the engine's error log contains it. Registration is
// already off; create-user writes directly to the database and the first account
// becomes ADMIN in LibreChat's registerUser.
func (h packageHost) provisionLibreChat(ctx context.Context, c deployChoice) string {
	ctx, cancel := context.WithTimeout(ctx, librechatProvisionTimeout)
	defer cancel()
	count, ok := h.librechatUserCount(ctx)
	if !ok {
		return refusalEngineFailed
	}
	if count > 0 {
		return refusalNone
	}
	if h.talk == nil {
		return refusalEngineFailed
	}
	args := []string{"exec", "-i", "oarfish-librechat", "node", "/app/config/create-user.js",
		c.Email, c.User, c.User, "--email-verified=true"}
	_, _, code, err := h.talk(ctx, args, c.Password+"\n")
	if err != nil || code != 0 {
		return refusalEngineFailed
	}
	return refusalNone
}

// librechatSetupIDs answers the IDs of the known LibreChat containers that
// carry this attempt's ownership label. Removal by ID, rather than by name,
// cannot delete a foreign container that won a name race or replaced one.
func (h packageHost) librechatSetupIDs(ctx context.Context, token string) ([]string, bool) {
	out, code, err := h.run(ctx, podmanTool, []string{"ps", "--all", "--no-trunc", "--format", "json"})
	if err != nil || code != 0 || len(out) > maxContainerOutput {
		return nil, false
	}
	var rows []struct {
		ID     string            `json:"Id"`
		Names  []string          `json:"Names"`
		Labels map[string]string `json:"Labels"`
	}
	if json.Unmarshal(out, &rows) != nil {
		return nil, false
	}
	knownNames := containerNames("librechat")
	ids := []string{}
	for _, row := range rows {
		if row.Labels[librechatSetupLabel] != token {
			continue
		}
		known := false
		for _, name := range row.Names {
			known = known || slices.Contains(knownNames, name)
		}
		if !known || !reContainerID.MatchString(row.ID) || slices.Contains(ids, row.ID) {
			return nil, false
		}
		ids = append(ids, row.ID)
	}
	return ids, true
}

// undoLibreChat removes only containers carrying this setup attempt's random
// ownership label, by their IDs, with a fresh bounded context. Foreign
// containers are ignored even when their names collide. The raw engine list is
// checked again afterwards, including after an ambiguous or cancelled run.
func (h packageHost) undoLibreChat(ctx context.Context, refusal, token string) string {
	if !reLibreChatSetupToken.MatchString(token) {
		return refusalEngineFailed
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), librechatCleanupTimeout)
	defer cancel()
	ids, ok := h.librechatSetupIDs(ctx, token)
	if !ok {
		return refusalEngineFailed
	}
	failed := false
	for _, id := range ids {
		if _, code, err := h.run(ctx, podmanTool, []string{"rm", "--force", "--ignore", "--volumes", id}); err != nil || code != 0 {
			failed = true
		}
	}
	left, ok := h.librechatSetupIDs(ctx, token)
	if failed || !ok || len(left) != 0 {
		return refusalEngineFailed
	}
	return refusal
}
