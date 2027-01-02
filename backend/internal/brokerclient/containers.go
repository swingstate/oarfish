package brokerclient

import (
	"context"
	"encoding/json"
	"regexp"
	"slices"
	"time"

	"github.com/swingstate/oarfish/backend/internal/applist"
	"github.com/swingstate/oarfish/backend/internal/appsettings"
	"github.com/swingstate/oarfish/backend/internal/containerview"
	"github.com/swingstate/oarfish/backend/internal/sticks"
)

// The operations on the containers of an engine (ADR 0019 C4).
const (
	CodeEngineMissing   Code = "engine_not_installed"
	CodeEngineOutput    Code = "engine_output_invalid"
	CodeEngineFailed    Code = "engine_cli_failed"
	CodeContainerGone   Code = "container_gone"
	CodeNoMemoryLimit   Code = "memory_limit_unavailable"
	CodeImageDownload   Code = "image_download_failed"
	CodeAppFolder       Code = "app_folder_unusable"
	CodeAppDataKept     Code = "app_data_kept"
	CodeHardwareSmall   Code = "hardware_too_small"
	CodeAppSetup        Code = "app_setup_failed"
	CodeDNSExists       Code = "dns_app_exists"
	CodeStickMissing    Code = "stick_missing"
	CodeAccountRequired Code = "account_required"
	// An automatic update (ADR 0031 M7).
	CodeAutoNotAllowed Code = "auto_not_allowed"
	CodeVersionRefused Code = "version_refused"
	CodeAppStopped     Code = "app_stopped"
	CodeVarLocked      Code = "variable_locked"
	CodeFolderLocked   Code = "folder_locked"
	CodeFolderMissing  Code = "folder_missing"

	containersDeadline = 60 * time.Second
	// maxContainerAnswer holds a full list, and a log (containerview).
	maxContainerAnswer = containerview.MaxEncoded + 8<<10
	maxContainerRows   = 64
)

// ContainerEngines are the engines whose containers can be read: Podman, and
// a Docker the person confirmed to use.
var ContainerEngines = []string{"podman", "docker"}

// ContainerSteps is the closed list of steps on a container.
var ContainerSteps = []string{"start", "stop", "restart"}

var containerCodeSet = setOf(append([]Code{CodeEngineMissing, CodeEngineOutput, CodeEngineFailed, CodeContainerGone, CodeHostUseNotConfirmed, CodeHostChanged, CodeNoMemoryLimit, CodeImageDownload, CodeAppFolder, CodeHardwareSmall, CodeAppSetup, CodeDNSExists, CodeStickMissing, CodeAccountRequired, CodeUpdateRolledBack, CodeUpdateFailed, CodeAutoNotAllowed, CodeVersionRefused, CodeAppStopped, CodeVarLocked, CodeFolderLocked, CodeFolderMissing}, append(ImageCodes, PackageCodes...)...))

// Container is one container of an engine. Name and image are untrusted text.
type Container struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Image string `json:"image"`
	State string `json:"state"`
	// Template and Port: set for a container Oarfish deployed.
	Template string `json:"template,omitempty"`
	Port     int    `json:"port,omitempty"`
	// HTTPS: the service answers HTTPS on that port (ADR 0012 A10).
	HTTPS bool `json:"https,omitempty"`
	// Own: the name of an own container (ADR 0023 D).
	Own string `json:"own,omitempty"`
	// What a running container uses (ADR 0019 A14).
	MemoryKiB  int64 `json:"memory_kib,omitempty"`
	CPUPercent int   `json:"cpu_percent,omitempty"`
	// Health, Restarts, Expected (it should run) and PartDown of an app
	// Auto: a person allowed automatic updates; Held: the version of the list
	// is not installed by itself.
	Auto bool `json:"auto,omitempty"`
	Held bool `json:"held,omitempty"`
	// (ADR 0031 M6).
	Health   string `json:"health,omitempty"`
	Restarts int    `json:"restarts,omitempty"`
	Expected bool   `json:"expected,omitempty"`
	PartDown bool   `json:"part_down,omitempty"`
	// Update: the app list has another version of this app.
	Update bool `json:"update,omitempty"`
	// Current: it runs the version the app list has.
	Current bool `json:"current,omitempty"`
	// Previous: the version before the last update is kept.
	Previous bool `json:"previous,omitempty"`
	// Settable: its settings can be changed (ADR 0019 A30).
	Settable bool `json:"settable,omitempty"`
	// PartID: the second container of an app.
	PartID  string   `json:"part_id,omitempty"`
	PartIDs []string `json:"part_ids,omitempty"`
}

// ContainerSize is the room one container takes (ADR 0019 A16): the image with
// what it wrote inside itself, and the folder of its data when it has one that
// could be added up.
type ContainerSize struct {
	ID      string `json:"id"`
	AppKiB  int64  `json:"app_kib"`
	DataKiB *int64 `json:"data_kib,omitempty"`
	// Folder: where the app keeps its data.
	Folder string `json:"folder,omitempty"`
	// ImageKiB and Version: the image alone, and the version it says it has,
	// which is foreign text.
	ImageKiB int64  `json:"image_kib,omitempty"`
	Version  string `json:"version,omitempty"`
	// PreviousKiB: the kept version before the last update.
	PreviousKiB *int64 `json:"previous_kib,omitempty"`
}

// ContainerList is what the broker answers to containers.list.
type ContainerList struct {
	Rows []Container `json:"rows"`
	More bool        `json:"more"`
	// Marks are the "Verified" marks of the versions the app list has.
	Marks []AppMark `json:"marks,omitempty"`
}

// AppMark is one "Verified" mark (ADR 0023 C): the board profile, the system as
// "<adapter> <version>", the Oarfish version from which it holds, the date.
type AppMark struct {
	Template string `json:"template"`
	Board    string `json:"board"`
	System   string `json:"system"`
	Oarfish  string `json:"oarfish"`
	Date     string `json:"date"`
}

// ContainerAPI is what the core needs of the broker for the containers.
type ContainerAPI interface {
	Available() bool
	ContainerList(ctx context.Context, engine, cid string) (ContainerList, Code)
	ContainerSizes(ctx context.Context, cid string) ([]ContainerSize, Code)
	ContainerImages(ctx context.Context, cid string) ([]ContainerImage, Code)
	ContainerImageRemove(ctx context.Context, id, grant, cid string) Code
	ContainerStep(ctx context.Context, engine, step, id, grant, cid string) Code
	ContainerUse(ctx context.Context, preflight, grant, cid string) Code
	ContainerDeploy(ctx context.Context, choice Deploy, grant, cid string) Code
	ContainerRemove(ctx context.Context, id, grant, cid string) Code
	ContainerSettings(ctx context.Context, id, grant, cid string) (*appsettings.View, Code)
	ContainerSettingsSet(ctx context.Context, id string, s appsettings.Settings, grant, cid string) Code
	ContainerAutoSet(ctx context.Context, id string, on bool, grant, cid string) Code
	ContainerUpdate(ctx context.Context, step, id, grant, cid string) Code
	ContainerInspect(ctx context.Context, engine, id, grant, cid string) (*containerview.Details, Code)
	ContainerLogs(ctx context.Context, engine, id string, lines int, grant, cid string) (*containerview.Log, Code)
}

var _ ContainerAPI = (*Client)(nil)

// ValidContainerID: 64 lowercase hexadecimal digits.
func ValidContainerID(id string) bool { return len(id) == 64 && isLowerHex(id) }

// Deploy is the choice of a new app: a template, the port it is reached on and
// the two limits, each of a closed list.
type Deploy struct {
	Template  string `json:"template"`
	Port      int    `json:"port"`
	LogMB     int    `json:"log_mb"`
	MinFreeGB int    `json:"min_free_gb"`
	// Place: where the app's data goes, "" the system card or a volume name.
	Place string `json:"place,omitempty"`
	// Host: Safebucket only. Email: Safebucket and LibreChat.
	// User: PhotoPrism, Paperless-ngx and LibreChat. Password: all four.
	Host     string `json:"host,omitempty"`
	Email    string `json:"email,omitempty"`
	Password string `json:"password,omitempty"`
	User     string `json:"user,omitempty"`
	// Stick: the ID of a radio stick, Home Assistant only.
	Stick string `json:"stick,omitempty"`
}

// DeployTemplates, the ports and the limits the broker accepts.
var (
	DeployTemplates = applist.FloorIDs()
	DeployLogMB     = []int{1, 5, 10, 50}
	DeployMinFreeGB = []int{1, 2, 5, 10}
)

// The ports a new app may be reached on.
const (
	FirstDeployPort = 8080
	LastDeployPort  = 8099
)

// Valid: every value is one of its list.
func (d Deploy) Valid() bool {
	return slices.Contains(DeployTemplates, d.Template) && d.Port >= FirstDeployPort && d.Port <= LastDeployPort &&
		slices.Contains(DeployLogMB, d.LogMB) && slices.Contains(DeployMinFreeGB, d.MinFreeGB) && (d.Place == "" || ValidPlace(d.Place)) && d.validAccount() && d.validStick()
}

func (d Deploy) validStick() bool {
	_, _, _, _, ok := sticks.Parts(d.Stick)
	return d.Stick == "" || ok && d.Template == "home-assistant"
}

func (d Deploy) validAccount() bool {
	if d.Template == "affine" && len(d.Password) > 32 {
		return false
	}
	if d.Template == "librechat" || d.Template == "affine" {
		return d.Host == "" && reAppUser.MatchString(d.User) && reAppEmail.MatchString(d.Email) && reAppPassword.MatchString(d.Password)
	}
	if d.Template == "photoprism" || d.Template == "paperless-ngx" {
		return d.Host == "" && d.Email == "" && reAppUser.MatchString(d.User) && reAppPassword.MatchString(d.Password)
	}
	if d.Template != "safebucket" {
		return d.Host == "" && d.Email == "" && d.User == "" && d.Password == ""
	}
	return d.User == "" && reAppHost.MatchString(d.Host) && reAppEmail.MatchString(d.Email) && reAppPassword.MatchString(d.Password)
}

var (
	reAppHost     = regexp.MustCompile(`^[A-Za-z0-9]([A-Za-z0-9.-]{0,251}[A-Za-z0-9])?$`)
	reAppEmail    = regexp.MustCompile(`^[A-Za-z0-9._%+-]{1,64}@[A-Za-z0-9.-]{1,185}$`)
	reAppPassword = regexp.MustCompile(`^[!-~]{12,72}$`)
	reAppUser     = regexp.MustCompile(`^[a-z][a-z0-9._-]{0,31}$`)
)

// ValidPlace: a volume name of the storage (ADR 0018).
func ValidPlace(s string) bool { return rePlace.MatchString(s) }

// reAppFolder is the one form of an app's own folder.
var reAppFolder = regexp.MustCompile(`^(?:/srv|/mnt/[a-z][a-z0-9]{0,10})/oarfish-apps/(?:[a-z][a-z-]{0,30}|own-[a-z0-9-]{1,32})$`)

var rePlace = regexp.MustCompile(`^[a-z][a-z0-9]{0,10}$`)

// ContainerDeploy starts a deploy. CodeAccepted means that it runs; its steps
// and its end are read with OperationStatus and cid.
func (c *Client) ContainerDeploy(ctx context.Context, choice Deploy, grant, cid string) Code {
	if !validCorrelationID(cid) || !ValidGrant(grant) || !choice.Valid() {
		return CodeInternal
	}
	return c.outcome(ctx, struct {
		head
		Grant  string `json:"grant"`
		Plugin string `json:"plugin"`
		Engine string `json:"engine"`
		Deploy Deploy `json:"deploy"`
	}{head{protocolVersion, "containers.deploy", cid}, grant, containersID, "podman", choice})
}

// ContainerRemove removes a container Oarfish deployed.
func (c *Client) ContainerRemove(ctx context.Context, id, grant, cid string) Code {
	if !validCorrelationID(cid) || !ValidGrant(grant) || !ValidContainerID(id) {
		return CodeInternal
	}
	return c.outcome(ctx, struct {
		head
		Grant     string `json:"grant"`
		Plugin    string `json:"plugin"`
		Engine    string `json:"engine"`
		Container string `json:"container"`
	}{head{protocolVersion, "containers.remove", cid}, grant, containersID, "podman", id})
}

// updateOps are the update of an app to the version of the list, the way back
// to the version before it, and deleting that version.
var updateOps = map[string]string{"update": "containers.update", "update_back": "containers.update_back", "update_forget": "containers.update_forget", "remove_data": "containers.remove_data"}

// ContainerUpdate starts one of the steps of updateOps. Like a deploy,
// CodeAccepted means that it runs.
func (c *Client) ContainerUpdate(ctx context.Context, step, id, grant, cid string) Code {
	if !validCorrelationID(cid) || !ValidGrant(grant) || !ValidContainerID(id) || updateOps[step] == "" {
		return CodeInternal
	}
	return c.outcome(ctx, struct {
		head
		Grant     string `json:"grant"`
		Plugin    string `json:"plugin"`
		Engine    string `json:"engine"`
		Container string `json:"container"`
	}{head{protocolVersion, updateOps[step], cid}, grant, containersID, "podman", id})
}

// ContainerAutoSet stores or takes back a person's consent to automatic
// updates of one app.
func (c *Client) ContainerAutoSet(ctx context.Context, id string, on bool, grant, cid string) Code {
	if !validCorrelationID(cid) || !ValidGrant(grant) || !ValidContainerID(id) {
		return CodeInternal
	}
	return c.outcome(ctx, struct {
		head
		Grant     string `json:"grant"`
		Plugin    string `json:"plugin"`
		Engine    string `json:"engine"`
		Container string `json:"container"`
		Auto      bool   `json:"auto"`
	}{head{protocolVersion, "containers.auto_set", cid}, grant, containersID, "podman", id, on})
}

// ContainerAutoUpdate starts the update of an app nobody clicked; the root
// service refuses it without the stored consent. CodeAccepted means it runs.
func (c *Client) ContainerAutoUpdate(ctx context.Context, id, cid string) Code {
	if !validCorrelationID(cid) || !ValidContainerID(id) {
		return CodeInternal
	}
	return c.outcome(ctx, struct {
		head
		Plugin    string `json:"plugin"`
		Engine    string `json:"engine"`
		Container string `json:"container"`
	}{head{protocolVersion, "containers.auto_update", cid}, containersID, "podman", id})
}

// ContainerList asks for the containers of an engine.
func (c *Client) ContainerList(ctx context.Context, engine, cid string) (ContainerList, Code) {
	var none ContainerList
	if !slices.Contains(ContainerEngines, engine) {
		return none, CodeInternal
	}
	raw, code := c.readContainers(ctx, "containers.list", engine, "containers", cid)
	if code != CodeSuccess {
		return none, code
	}
	var l ContainerList
	if json.Unmarshal(raw, &l) != nil || l.Rows == nil || len(l.Rows) > maxContainerRows ||
		slices.ContainsFunc(l.Rows, func(r Container) bool { return !ValidContainerID(r.ID) }) {
		return none, CodeInternal
	}
	return l, CodeSuccess
}

// ContainerSizes asks how much room the containers of Podman take.
func (c *Client) ContainerSizes(ctx context.Context, cid string) ([]ContainerSize, Code) {
	raw, code := c.readContainers(ctx, "containers.sizes", "podman", "sizes", cid)
	if code != CodeSuccess {
		return nil, code
	}
	var l []ContainerSize
	if json.Unmarshal(raw, &l) != nil || l == nil || len(l) > maxContainerRows ||
		slices.ContainsFunc(l, func(s ContainerSize) bool {
			return !ValidContainerID(s.ID) || s.AppKiB < 0 || s.DataKiB != nil && *s.DataKiB < 0 || s.PreviousKiB != nil && *s.PreviousKiB < 0 || s.ImageKiB < 0 ||
				s.Folder != "" && !reAppFolder.MatchString(s.Folder)
		}) {
		return nil, CodeInternal
	}
	return l, CodeSuccess
}

// OwnImage is what containers.own_check says of one own container: whether
// its tag names the image it runs ("current"), another one ("newer"), or
// "pinned" or "unknown".
type OwnImage struct {
	Name  string `json:"name"`
	State string `json:"state"`
}

// ContainerOwnCheck asks the registries about the tags of the own containers.
func (c *Client) ContainerOwnCheck(ctx context.Context, cid string) ([]OwnImage, Code) {
	raw, code := c.readContainers(ctx, "containers.own_check", "podman", "own_images", cid)
	if code != CodeSuccess {
		return nil, code
	}
	var l []OwnImage
	if json.Unmarshal(raw, &l) != nil || l == nil || len(l) > maxContainerRows ||
		slices.ContainsFunc(l, func(o OwnImage) bool {
			return len(o.Name) == 0 || len(o.Name) > 64 || !slices.Contains([]string{"current", "newer", "pinned", "unknown"}, o.State)
		}) {
		return nil, CodeInternal
	}
	return l, CodeSuccess
}

// ContainerImage is one image Podman keeps (ADR 0019 A18).
type ContainerImage struct {
	ID      string `json:"id"`
	Name    string `json:"name,omitempty"`
	Version string `json:"version,omitempty"`
	SizeKiB int64  `json:"size_kib"`
	// Used: the containers made from it; Kept: the version before an update.
	Used []string `json:"used,omitempty"`
	Kept bool     `json:"kept,omitempty"`
}

// ContainerImages asks which images Podman keeps.
func (c *Client) ContainerImages(ctx context.Context, cid string) ([]ContainerImage, Code) {
	raw, code := c.readContainers(ctx, "containers.images", "podman", "images", cid)
	if code != CodeSuccess {
		return nil, code
	}
	var l []ContainerImage
	if json.Unmarshal(raw, &l) != nil || l == nil || len(l) > maxContainerRows ||
		slices.ContainsFunc(l, func(i ContainerImage) bool { return !ValidContainerID(i.ID) || i.SizeKiB < 0 }) {
		return nil, CodeInternal
	}
	return l, CodeSuccess
}

// ContainerImageRemove removes one image that nothing uses.
func (c *Client) ContainerImageRemove(ctx context.Context, id, grant, cid string) Code {
	if !validCorrelationID(cid) || !ValidGrant(grant) || !ValidContainerID(id) {
		return CodeInternal
	}
	return c.outcome(ctx, struct {
		head
		Grant  string `json:"grant"`
		Plugin string `json:"plugin"`
		Engine string `json:"engine"`
		Image  string `json:"image"`
	}{head{protocolVersion, "containers.image_remove", cid}, grant, containersID, "podman", id})
}

// readContainers sends a reading operation and returns the one member its
// answer carries when it succeeded.
func (c *Client) readContainers(ctx context.Context, op, engine, member, cid string) (json.RawMessage, Code) {
	if !validCorrelationID(cid) {
		return nil, CodeInternal
	}
	raw, code := c.containers(ctx, struct {
		head
		Plugin string `json:"plugin"`
		Engine string `json:"engine"`
	}{head{protocolVersion, op, cid}, containersID, engine})
	if code != "" {
		return nil, code
	}
	m, ok := strictMembers(raw, []string{"v", "code", "retry_after_s", member})
	if !ok || string(m["v"]) != "1" {
		return nil, CodeInternal
	}
	got, ok := codeIn(m, containerCodeSet)
	if !ok || (m[member] != nil) != (got == CodeSuccess) {
		return nil, CodeInternal
	}
	return m[member], got
}

// ContainerStep starts, stops or restarts one container.
func (c *Client) ContainerStep(ctx context.Context, engine, step, id, grant, cid string) Code {
	if !validCorrelationID(cid) || !ValidGrant(grant) || !slices.Contains(ContainerEngines, engine) || !slices.Contains(ContainerSteps, step) || !ValidContainerID(id) {
		return CodeInternal
	}
	return c.outcome(ctx, struct {
		head
		Grant     string `json:"grant"`
		Plugin    string `json:"plugin"`
		Engine    string `json:"engine"`
		Container string `json:"container"`
	}{head{protocolVersion, "containers." + step, cid}, grant, containersID, engine, id})
}

// outcome sends a request whose answer is a code alone.
func (c *Client) outcome(ctx context.Context, body any) Code {
	raw, code := c.containers(ctx, body)
	if code != "" {
		return code
	}
	m, ok := strictMembers(raw, []string{"v", "code", "retry_after_s"})
	if !ok || string(m["v"]) != "1" {
		return CodeInternal
	}
	got, ok := codeIn(m, containerCodeSet)
	if !ok {
		return CodeInternal
	}
	return got
}

// ContainerUse records the confirmed use of a Docker that was there before.
func (c *Client) ContainerUse(ctx context.Context, preflight, grant, cid string) Code {
	if !validCorrelationID(cid) || !ValidGrant(grant) || len(preflight) != 64 || !isLowerHex(preflight) {
		return CodeInternal
	}
	return c.outcome(ctx, struct {
		head
		Grant     string `json:"grant"`
		Plugin    string `json:"plugin"`
		Engine    string `json:"engine"`
		Preflight string `json:"preflight"`
	}{head{protocolVersion, "containers.engine_use", cid}, grant, containersID, "docker", preflight})
}

func (c *Client) containers(ctx context.Context, body any) ([]byte, Code) {
	b, ok := line(body)
	if !ok {
		return nil, CodeInternal
	}
	return c.exchangeUpTo(ctx, containersDeadline, b, maxContainerAnswer)
}
