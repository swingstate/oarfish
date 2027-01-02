// Deploying a template and removing what Oarfish deployed (G10.3, ADR 0019
// C6). A template is data of this program: the image by its digest, the port
// inside, the limits and the restart policy. A person chooses a template, a
// port of a closed range and the two limits of closed lists; nothing is typed.
// Only rootless Podman is ever deployed into.

package main

import (
	"context"
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"

	"github.com/swingstate/oarfish/backend/internal/applist"
	"github.com/swingstate/oarfish/backend/internal/owncontainer"
	"github.com/swingstate/oarfish/backend/internal/sticks"
)

// containerTemplate is one application Oarfish can set up.
type containerTemplate struct {
	// version as the list names it.
	version  string
	image    string // repository@digest of a multi-architecture index
	port     int    // inside the container
	memoryMB int
	// folders are the folders inside the container that lie in the app's
	// folder on the chosen place; they stay when the app is removed.
	folders []appMount
	// extra are further ports with a fixed number, "port/protocol".
	extra []extraPort
	env   []string
	// parts are further containers, the first of which holds the network all of
	// them share (parts.go); minMemoryMB is the hardware an app needs.
	parts       []partTemplate
	minMemoryMB int
	// state are the folders an update copies first (settings, database).
	state  []string
	health applist.Health
	// args replace the command of the image.
	args []string
	// dns: the app answers DNS on port 53 (appdns.go).
	dns bool
	// secretAfter: the app prints its first password behind these words.
	secretAfter string
	// passwordEnv: the variable that takes the password a person chose for the
	// first account.
	passwordEnv string
	// userEnv: the variable that takes the user name of that account.
	userEnv string
	// secrets are the secret lines of the environment file of an app with parts.
	secrets func(appKeys) []string
	// pids is the limit of processes where 256 are too few.
	pids int
	// https: the port is published on loopback only, and the service answers
	// HTTPS for it (ADR 0012 A10).
	https bool
	// blocked: a newer list withdrew it; it is not set up any more.
	blocked bool
	// marks are the "Verified" marks of this very image (ADR 0023 C).
	marks []applist.Mark
}

type appMount struct{ sub, inside string }

type extraPort struct {
	port  int
	proto string
}

// The templates come from the app list (ADR 0023 A): data only. What needs more
// than data stays here: the second container of an entry that requires it and
// the further ports an entry may publish. A list cannot widen either.
var containerTemplates = templatesOf(floorList())

// extraPorts are the further ports an entry of a list may publish.
var extraPorts = map[extraPort]bool{{22000, "tcp"}: true, {22000, "udp"}: true}

// featuresByRequirement is what else an entry gets for a requirement: a fixed
// part of this program (ADR 0019 A18). adguard: its web page stays on port 80
// inside, the default of its first setup.
var featuresByRequirement = map[string]func(*containerTemplate){
	applist.FeaturePort53: func(t *containerTemplate) { t.dns = true },
	applist.FeatureHTTPS: func(t *containerTemplate) {
		t.https = true
		// The service passes the caller's address on; only it reaches the port.
		t.env = append(slices.Clone(t.env), "IP_HEADER=X-Real-IP", "IP_HEADER_TRUSTED_PROXIES=all")
	},
	applist.FeatureAdGuard: func(t *containerTemplate) {
		t.args = []string{"--no-check-update", "-c", "/opt/adguardhome/conf/AdGuardHome.yaml", "-w", "/opt/adguardhome/work", "--web-addr", "0.0.0.0:80"}
	},
	applist.FeaturePhotoPrism: func(t *containerTemplate) {
		t.userEnv, t.passwordEnv = "PHOTOPRISM_ADMIN_USER", "PHOTOPRISM_ADMIN_PASSWORD"
	},
	applist.FeaturePaperless: func(t *containerTemplate) {
		t.userEnv, t.passwordEnv = "PAPERLESS_ADMIN_USER", "PAPERLESS_ADMIN_PASSWORD"
		t.pids = 1024
	},
	applist.FeatureImmich: func(t *containerTemplate) { t.pids = 1024 },
	applist.FeatureAFFiNE: func(t *containerTemplate) {
		t.args = []string{"sh", "-c", affineStart}
		t.pids = 1024
	},
	applist.FeaturePihole: func(t *containerTemplate) {
		// It answers every address that reaches it, as the router's devices do.
		t.env = append(slices.Clone(t.env), "FTLCONF_dns_listeningMode=all")
		t.secretAfter = "assigning random password: "
	},
}

// floorList is the list the program carries. A test keeps it valid, so that a
// failure here cannot reach a release.
func floorList() *applist.List {
	l, err := applist.Floor()
	if err != nil {
		return nil
	}
	return l
}

// templatesOf takes the entries of a list that this program can set up: offered,
// with requirements and further ports it knows.
func templatesOf(l *applist.List) map[string]containerTemplate {
	out := map[string]containerTemplate{}
	if l == nil {
		return out
	}
next:
	for _, a := range l.Apps {
		if a.State != applist.Offered || a.Needs() != "" {
			continue
		}
		t := containerTemplate{image: a.Image, version: a.Version, port: a.Port, memoryMB: a.MemoryMB, env: a.Env, minMemoryMB: a.MinMemoryMB, health: a.Health}
		for _, f := range a.Folders {
			t.folders = append(t.folders, appMount{f.Name, f.Inside})
			if f.Kind == applist.KindState {
				t.state = append(t.state, f.Name)
			}
		}
		for _, p := range a.ExtraPorts {
			x := extraPort{p.Port, p.Proto}
			if !extraPorts[x] {
				continue next
			}
			t.extra = append(t.extra, x)
		}
		for _, r := range a.Requires {
			if p, ok := partsByFeature[r]; ok {
				t.parts = p
			}
			if e, ok := appEnvByFeature[r]; ok {
				t.secrets = e
			}
			if f, ok := featuresByRequirement[r]; ok {
				f(&t)
			}
		}
		if a.ID == "librechat" {
			// Without exactly its database part this template is not offered.
			// The registration invariant does not depend on optional list data.
			if len(a.Requires) != 1 || a.Requires[0] != applist.FeatureLibreChat {
				continue next
			}
			t.env = slices.DeleteFunc(slices.Clone(t.env), func(e string) bool {
				return strings.HasPrefix(e, "ALLOW_REGISTRATION=")
			})
			t.env = append(t.env, "ALLOW_REGISTRATION=false")
		}
		for _, m := range a.Verified {
			if m.Image == a.Image {
				t.marks = append(t.marks, m)
			}
		}
		out[a.ID] = t
	}
	return out
}

const (
	templateLabel = "oarfish.template"
	firstPort     = 8080
	lastPort      = 8099

	systemctlUserUnit = "podman-restart.service"
)

// The closed lists of the two settings (ADR 0019 A1).
var (
	logSizesMB = []int{1, 5, 10, 50}
	minFreeGB  = []int{1, 2, 5, 10}
)

// The refusals of a deploy, beside refusalNoSpace and refusalPortInUse.
const (
	refusalNoMemoryLimit = "memory_limit_unavailable"
	refusalExists        = "already_in_state"
	refusalDownload      = "image_download_failed"
)

// deployChoice is what a person chose.
type deployChoice struct {
	Template  string `json:"template"`
	Port      int    `json:"port"`
	LogMB     int    `json:"log_mb"`
	MinFreeGB int    `json:"min_free_gb"`
	// Place: where the app's folders go; "" is the system card.
	Place string `json:"place,omitempty"`
	// Host, Email, Password: the address the person used and the first account
	// of an app with a part; an app with passwordEnv takes user name and password.
	Host     string `json:"host,omitempty"`
	Email    string `json:"email,omitempty"`
	Password string `json:"password,omitempty"`
	// User: the name of the account of an app with passwordEnv.
	User string `json:"user,omitempty"`
	// Stick: the radio stick of an app that may have one (stick.go).
	Stick string `json:"stick,omitempty"`
	// setupToken is generated inside the worker for one LibreChat setup and
	// labels only the containers of that attempt. It is never wire data.
	setupToken string
	// memory, vars and varFile are the settings of a person (appsettings.go):
	// how many times the limit, the names of the variables and their file.
	memory  int
	vars    []string
	varFile string
	// given are the existing folders of the person.
	given []owncontainer.Folder
}

func (c deployChoice) valid() bool {
	_, ok := containerTemplates[c.Template]
	return ok && c.Port >= firstPort && c.Port <= lastPort &&
		slices.Contains(logSizesMB, c.LogMB) && slices.Contains(minFreeGB, c.MinFreeGB) &&
		(c.Place == "" || validVolumeName(c.Place)) && c.validAccount() && c.validStick()
}

func (c deployChoice) validStick() bool {
	if c.Stick == "" {
		return true
	}
	_, ok := stickRule(c.Template, c.Stick)
	return ok
}

func (c deployChoice) validAccount() bool {
	if c.Template == "affine" {
		return c.Host == "" && reAppUser.MatchString(c.User) && reAppEmail.MatchString(c.Email) && reAppPassword.MatchString(c.Password) && len(c.Password) <= affinePasswordMax
	}
	if c.Template == "librechat" {
		return c.Host == "" && reAppUser.MatchString(c.User) && reAppEmail.MatchString(c.Email) && reAppPassword.MatchString(c.Password)
	}
	if t := containerTemplates[c.Template]; t.passwordEnv != "" {
		return c.Host == "" && c.Email == "" && reAppUser.MatchString(c.User) && reAppPassword.MatchString(c.Password)
	} else if c.Template != "safebucket" {
		return c.Host == "" && c.Email == "" && c.User == "" && c.Password == ""
	}
	return c.User == "" && reAppHost.MatchString(c.Host) && reAppEmail.MatchString(c.Email) && reAppPassword.MatchString(c.Password)
}

// accountLines are the lines of the environment file for the first account.
func (t containerTemplate) accountLines(c deployChoice) string {
	return t.userEnv + "=" + c.User + "\n" + t.passwordEnv + "=" + c.Password
}

// deployArgs is the fixed vector of "podman run" for a choice.
// folder is the app's folder on the chosen place.
func deployArgs(c deployChoice, folder, dnsBind string) []string {
	t := containerTemplates[c.Template]
	args := []string{"run", "--detach",
		"--name", "oarfish-" + c.Template,
		"--label", templateLabel + "=" + c.Template,
		"--restart", "always",
		"--memory", strconv.Itoa(t.memoryMB*max(1, c.memory)) + "m",
		"--pids-limit", strconv.Itoa(max(256, t.pids)),
		"--log-driver", "k8s-file",
		"--log-opt", "max-size=" + strconv.Itoa(c.LogMB) + "mb"}
	if c.setupToken != "" {
		args = append(args, "--label", librechatSetupLabel+"="+c.setupToken)
	}
	if len(t.parts) == 0 {
		at := ""
		if t.https {
			at = "127.0.0.1:"
		}
		args = append(args, "--publish", at+strconv.Itoa(c.Port)+":"+strconv.Itoa(t.port))
	} else {
		// The first part publishes the port; the app lives in its network.
		args = append(args, "--network", "container:oarfish-"+c.Template+"-"+t.parts[0].name,
			"--user", "0:0", "--env-file", folder+"/app.env")
	}
	// The password stands in a file, never on the command line.
	if t.passwordEnv != "" && len(t.parts) == 0 {
		args = append(args, "--env-file", folder+"/app.env")
	}
	for _, x := range t.extra {
		args = append(args, "--publish", strconv.Itoa(x.port)+":"+strconv.Itoa(x.port)+"/"+x.proto)
	}
	if t.dns {
		at := ""
		if dnsBind != "" {
			at = dnsBind + ":"
		}
		for _, proto := range []string{"tcp", "udp"} {
			args = append(args, "--publish", at+"53:53/"+proto)
		}
	}
	if c.Stick != "" && stickApps[c.Template] {
		args = append(args, "--device", stickDeviceArg(c.Template))
	}
	for _, e := range t.env {
		// The name the person chose stands in the file; the list's own would win over it.
		if t.userEnv != "" && strings.HasPrefix(e, t.userEnv+"=") {
			continue
		}
		// A variable of the person takes the place of the list's own.
		if name, _, _ := strings.Cut(e, "="); slices.Contains(c.vars, name) {
			continue
		}
		args = append(args, "--env", e)
	}
	if c.varFile != "" {
		args = append(args, "--env-file", c.varFile)
	}
	for _, m := range t.folders {
		args = append(args, "--volume", folder+"/"+m.sub+":"+m.inside)
	}
	for _, f := range c.given {
		args = append(args, "--volume", givenVolume(f))
	}
	return append(append(args, t.image), t.args...)
}

// deployHost is what the checks of a deploy need to know of the hardware.
type deployHost struct {
	freeBytes   uint64
	portInUse   bool
	memoryLimit bool
	memoryMB    uint64
	// dnsBind and dnsFree: where port 53 goes and whether it can.
	dnsBind string
	dnsFree bool
	// uid and gid of the engine's user, the owner of an app's folders.
	uid, gid int
}

// deployFacts reads what a choice is checked against: the space where the
// images go, whether the port is taken and whether the engine's user may limit
// memory. A fact that cannot be read refuses.
func (h packageHost) deployFacts(c deployChoice) (on deployHost) {
	if h.free != nil {
		if n, ok := h.free(h.path(engineHome)); ok {
			on.freeBytes = n
		}
	}
	on.portInUse = c.Port != 0 && h.portBusy(c.Port)
	for _, x := range containerTemplates[c.Template].extra {
		on.portInUse = on.portInUse || x.proto == "tcp" && h.portBusy(x.port)
	}
	for _, p := range containerTemplates[c.Template].parts {
		on.portInUse = on.portInUse || p.port != 0 && h.portBusy(p.port)
	}
	if b, err := os.ReadFile(h.path("/proc/meminfo")); err == nil {
		for _, line := range strings.Split(string(b), "\n") {
			if f := strings.Fields(line); len(f) > 1 && f[0] == "MemTotal:" {
				kb, _ := strconv.ParseUint(f[1], 10, 64)
				on.memoryMB = kb >> 10
			}
		}
	}
	if containerTemplates[c.Template].dns {
		on.dnsBind, on.dnsFree = h.dnsBind(h.lanAddress())
	}
	line, found, ok := h.userLine(engineUser)
	if f := strings.Split(line, ":"); ok && found && len(f) > 2 {
		uid := f[2]
		if len(f) > 3 {
			on.uid, _ = strconv.Atoi(f[2])
			on.gid, _ = strconv.Atoi(f[3])
		}
		if _, err := strconv.ParseUint(uid, 10, 32); err == nil {
			b, err := os.ReadFile(h.path("/sys/fs/cgroup/user.slice/user-" + uid + ".slice/user@" + uid + ".service/cgroup.controllers"))
			on.memoryLimit = err == nil && slices.Contains(strings.Fields(string(b)), "memory")
		}
	}
	return on
}

// portBusy reports whether something listens on the port, by the kernel's
// tables of TCP sockets (state 0A, listening). A table that cannot be read
// counts as taken.
func (h packageHost) portBusy(port int) bool {
	suffix := fmt.Sprintf(":%04X", port)
	for _, table := range []string{"/proc/net/tcp", "/proc/net/tcp6"} {
		b, err := os.ReadFile(h.path(table))
		if err != nil {
			return true
		}
		for _, line := range strings.Split(string(b), "\n") {
			if f := strings.Fields(line); len(f) > 3 && f[3] == "0A" && strings.HasSuffix(f[1], suffix) {
				return true
			}
		}
	}
	return false
}

// step writes the phase for the page, where there is one.
func (h packageHost) step(word string) {
	if h.phase != nil {
		h.phase(word)
	}
}

// deploy checks the choice against the hardware and the engine and starts the
// container. The containers of a restart policy come back after a restart of
// the hardware through the user's podman-restart.service.
func (h packageHost) deploy(ctx context.Context, c deployChoice, on deployHost) string {
	if !c.valid() {
		return refusalEngineFailed
	}
	t := containerTemplates[c.Template]
	switch {
	case t.blocked:
		return refusalEngineFailed
	case on.memoryMB < uint64(t.minMemoryMB):
		return refusalSmall
	case on.freeBytes < uint64(c.MinFreeGB)<<30:
		return refusalNoSpace
	case on.portInUse:
		return refusalPortInUse
	case !on.memoryLimit:
		return refusalNoMemoryLimit
	}
	h.step("checking")
	if refusal := h.recoverUpdates(ctx); refusal != refusalNone {
		return refusal
	}
	rows, _, refusal := h.listContainers(ctx, engineRef)
	if refusal != refusalNone {
		return refusal
	}
	if t.dns {
		if slices.ContainsFunc(rows, func(r containerRow) bool {
			return r.Name != "oarfish-"+c.Template && containerTemplates[r.Template].dns
		}) {
			return refusalDNSExists
		}
	}
	if slices.ContainsFunc(rows, func(r containerRow) bool { return r.Name == "oarfish-"+c.Template }) {
		return refusalExists
	}
	if c.Template == "librechat" {
		if refusal := h.librechatNameCollision(ctx); refusal != refusalNone {
			return refusal
		}
	}
	if len(t.folders) > 0 && !h.placeUsable(c.Place, on.uid, on.gid) {
		return refusalFolder
	}
	// A stick that is gone refuses before anything is downloaded.
	if c.Stick != "" && !slices.ContainsFunc(sticks.List(h.root), func(s sticks.Stick) bool { return s.ID == c.Stick }) {
		return refusalStick
	}
	// The download first, so that the page can say what takes the time.
	h.step("downloading")
	images := []string{t.image}
	for _, p := range t.parts {
		images = append(images, p.image)
	}
	for _, image := range images {
		if refusal := h.pull(ctx, image, on.uid, on.gid); refusal != refusalNone {
			return refusal
		}
	}
	h.step("starting")
	// Only now: whether the port is free matters when the app is not there yet.
	if t.dns && !on.dnsFree {
		return refusalPortInUse
	}
	folder := ""
	if len(t.folders) > 0 {
		var subs []string
		for _, m := range t.folders {
			subs = append(subs, m.sub)
		}
		for _, p := range t.parts {
			subs = append(subs, p.folder.sub)
		}
		if folder, refusal = h.appFolders(c.Place, c.Template, subs, on.uid, on.gid); refusal != refusalNone {
			return refusal
		}
	}
	if t.dns && !h.openDNSPort() {
		return refusalEngineFailed
	}
	if t.dns && on.dnsBind != "" && !h.retryRestart() {
		h.closeDNSPort()
		return refusalEngineFailed
	}
	if t.passwordEnv != "" && len(t.parts) == 0 && h.privateFile(folder+"/app.env", t.accountLines(c)+"\n", on.uid, on.gid) != nil {
		return refusalFolder
	}
	if stickApps[c.Template] {
		// A new set-up without a stick takes an old rule away.
		if c.Stick == "" && !h.releaseStick(ctx, c.Template) {
			return refusalEngineFailed
		}
		if c.Stick != "" {
			if refusal := h.grantStick(ctx, c.Template, c.Stick); refusal != refusalNone {
				return refusal
			}
		}
	}
	if c.Template == "librechat" {
		token, err := h.librechatNewSetupToken()
		if err != nil || !reLibreChatSetupToken.MatchString(token) {
			return refusalEngineFailed
		}
		c.setupToken = token
	}
	if len(t.parts) > 0 {
		if refusal = h.deployWithParts(ctx, c, on, folder); refusal != refusalNone {
			return refusal
		}
	} else if _, code, err := h.run(ctx, podmanTool, deployArgs(c, folder, on.dnsBind)); err != nil || code != 0 {
		if c.Stick != "" {
			_, _, _ = h.run(ctx, podmanTool, []string{"rm", "--force", "--ignore", "--volumes", "oarfish-" + c.Template})
			h.releaseStick(ctx, c.Template)
		}
		if t.dns {
			// A container that was made but did not start would hold the name.
			_, _, _ = h.run(ctx, podmanTool, []string{"rm", "--force", "--ignore", "--volumes", "oarfish-" + c.Template})
			h.closeDNSPort()
		}
		return refusalEngineFailed
	}
	if t.secretAfter != "" {
		h.keepSecret(ctx, "oarfish-"+c.Template, t.secretAfter, folder, on.uid, on.gid)
	}
	// The size of the log is kept for a later change.
	if h.keepSettings(c.Template, keptSettings{Port: c.Port, Memory: 1, LogMB: c.LogMB}) != nil {
		return refusalEngineFailed
	}
	h.keepStartedApps()
	if _, code, err := h.run(ctx, systemctl, []string{"--user", "enable", systemctlUserUnit}); err != nil || code != 0 {
		if c.Template == "librechat" {
			return h.undoLibreChat(ctx, refusalEngineFailed, c.setupToken)
		}
		return refusalEngineFailed
	}
	if c.Template == "affine" {
		if refusal := h.provisionAFFiNE(ctx, c); refusal != refusalNone {
			return h.undo(ctx, c.Template, refusal)
		}
	}
	if c.Template == "librechat" {
		// Account creation is last: no later setup step can fail after it.
		if refusal := h.provisionLibreChat(ctx, c); refusal != refusalNone {
			return h.undoLibreChat(ctx, refusal, c.setupToken)
		}
	}
	return refusalNone
}

// removeContainer removes a container that Oarfish deployed, with what it
// wrote inside itself; the app's folders with its data stay. Any other
// container is left alone.
func (h packageHost) removeContainer(ctx context.Context, id string) string {
	if !reContainerID.MatchString(id) {
		return refusalContainerGone
	}
	rows, _, refusal := h.listContainers(ctx, engineRef)
	if refusal != refusalNone {
		return refusal
	}
	i := slices.IndexFunc(rows, func(r containerRow) bool { return r.ID == id })
	if i >= 0 && rows[i].Own != "" {
		if !h.podman(ctx, "rm", "--force", "--volumes", id) {
			return refusalEngineFailed
		}
		h.dropRecord(ctx, rows[i])
		return refusalNone
	}
	if i < 0 || rows[i].Template == "" || !strings.HasPrefix(rows[i].Name, "oarfish-") {
		return refusalContainerGone
	}
	if _, code, err := h.run(ctx, podmanTool, []string{"rm", "--force", "--volumes", id}); err != nil || code != 0 {
		return refusalEngineFailed
	}
	h.dropRecord(ctx, rows[i])
	if !h.releaseStick(ctx, rows[i].Template) {
		return refusalEngineFailed
	}
	for _, name := range containerNames(rows[i].Template)[1:] {
		if _, code, err := h.run(ctx, podmanTool, []string{"rm", "--force", "--volumes", name}); err != nil || code != 0 {
			return refusalEngineFailed
		}
	}
	if containerTemplates[rows[i].Template].dns && !h.closeDNSPort() {
		return refusalEngineFailed
	}
	return refusalNone
}
