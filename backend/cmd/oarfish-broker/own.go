// Own containers and the sign-ins at registries (ADR 0023 D, E). What a person
// wrote and a token never pass through this program: the worker gets them from
// the service on a socket, as the backup does. What is asked for here is only
// that it may start, and the id of the plan it made. The list of the sign-ins
// names registry and user; the token is not read into the answer.

package main

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"unicode"
)

const (
	opOwnFolders     = "containers.own_folders"
	opOwnPlan        = "containers.own_plan"
	opOwnSettings    = "containers.own_settings"
	opOwnCreate      = "containers.own_create"
	opRegistryList   = "containers.registry_list"
	opRegistrySet    = "containers.registry_set"
	opRegistryRemove = "containers.registry_remove"

	capContainerCreate = "container.create"
	capRegistries      = "registry.credentials"

	ownSocket = "/run/oarfish/containers/stream.sock"

	registriesDir   = "registries"
	maxRegistries   = 8
	maxRegistryFile = 32 << 10
)

// The codes of an image that did not come and of a plan that cannot run.
const (
	codeImageRateLimited code = "image_rate_limited"
	codeImageAuth        code = "image_auth_required"
	codeImageLogin       code = "image_login_failed"
	codeImageMissing     code = "image_not_found"
	codeImageArch        code = "image_arch_mismatch"
	codeRegistryAway     code = "registry_unreachable"
	codeRegistryTLS      code = "registry_tls"
	codePlanUnknown      code = "plan_unknown"
	codeFolderUnreadable code = "folder_not_readable"
	codeFolderReadOnly   code = "folder_not_writable"
	codeRegistryUnknown  code = "registry_unknown"
)

var ownRefusals = []code{codeImageRateLimited, codeImageAuth, codeImageLogin, codeImageMissing, codeImageArch,
	codeRegistryAway, codeRegistryTLS, codePlanUnknown, codeFolderUnreadable, codeFolderReadOnly}

var ownCapability = map[string]string{
	opOwnFolders: capContainerCreate, opOwnPlan: capContainerCreate, opOwnSettings: capContainerCreate, opOwnCreate: capContainerCreate,
	opRegistrySet: capRegistries, opRegistryRemove: capRegistries,
}

var (
	reOwnName      = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,30}[a-z0-9])?$`)
	reRegistryID   = regexp.MustCompile(`^[0-9a-f]{32}$`)
	reRegistryHost = regexp.MustCompile(`^[a-z0-9][a-z0-9.-]{0,251}(:[1-9][0-9]{0,4})?$`)
)

func isOwnOp(op string) bool { return ownCapability[op] != "" || op == opRegistryList }

// isOwnStream: the operations whose input and answer are on the socket.
func isOwnStream(op string) bool {
	return op == opOwnFolders || op == opOwnPlan || op == opOwnSettings || op == opRegistrySet
}

// isDeployOp: the operations that download and start, followed by op.status.
func isDeployOp(op string) bool {
	return op == opContainersDeploy || op == opContainersRecover || isUpdateOp(op) || op == opOwnCreate
}

// startOwn starts the worker with the socket and answers accepted; the service
// has the rest.
func (b *broker) startOwn(req request) answer {
	class, ok := lookupClass(classContainersOwn)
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
	if running, ok := b.unitRunning(workerUnit(class.name)); !ok {
		return answer{Code: codeInternal}
	} else if running {
		return answer{Code: codeBusy}
	}
	b.pruneFiles()
	b.dropFiles(class.name)
	switch err := b.writeRequest(workerRequest{Op: req.Op, Class: class.name, CorrelationID: req.CorrelationID, Engine: req.Engine}); {
	case errors.Is(err, errExists):
		return answer{Code: codeBadRequest}
	case err != nil:
		return answer{Code: codeInternal}
	}
	b.keepFiles(class.name, req.CorrelationID)
	r, err := b.systemdRun(class)
	if err != nil || r.TimedOut || r.Exit != 0 {
		b.dropFiles(class.name)
		return answer{Code: codeInternal}
	}
	return answer{Code: codeAccepted}
}

// registryRow is one sign-in as the page may see it.
type registryRow struct {
	ID       string `json:"id"`
	Registry string `json:"registry"`
	User     string `json:"user"`
}

func (b *broker) registryList() answer {
	rows := []registryRow{}
	dir := filepath.Join(b.o.stateDir, registriesDir)
	ents, err := os.ReadDir(dir)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return answer{Code: codeInternal}
	}
	for _, e := range ents {
		id, ok := strings.CutSuffix(e.Name(), ".json")
		if !ok || !reRegistryID.MatchString(id) {
			continue
		}
		data, err := readSmallFile(filepath.Join(dir, e.Name()), maxRegistryFile)
		var r registryRow
		if err != nil || json.Unmarshal(data, &r) != nil || !reRegistryHost.MatchString(r.Registry) || len(r.User) > 128 ||
			strings.ContainsFunc(r.User, func(c rune) bool { return !unicode.IsPrint(c) }) || len(rows) == maxRegistries {
			return answer{Code: codeInternal}
		}
		r.ID = id
		rows = append(rows, r)
	}
	slices.SortFunc(rows, func(x, y registryRow) int { return strings.Compare(x.Registry, y.Registry) })
	return answer{Code: codeSuccess, Registries: &rows}
}

func (b *broker) registryRemove(id string) answer {
	if !reRegistryID.MatchString(id) {
		return answer{Code: codeBadRequest}
	}
	dir := filepath.Join(b.o.stateDir, registriesDir)
	if _, err := os.Lstat(filepath.Join(dir, id+".json")); err != nil {
		return answer{Code: codeRegistryUnknown}
	}
	if removeFile(dir, id+".json") != nil {
		return answer{Code: codeInternal}
	}
	return answer{Code: codeSuccess}
}
