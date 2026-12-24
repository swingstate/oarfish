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
)

// containerTemplate is one application Oarfish can set up.
type containerTemplate struct {
	image    string // repository@digest of a multi-architecture index
	port     int    // inside the container
	memoryMB int
	// folders are the folders inside the container that lie in the app's
	// folder on the chosen place; they stay when the app is removed.
	folders []appMount
	// extra are further ports with a fixed number, "port/protocol".
	extra []extraPort
	env   []string
	// part is a second container; minMemoryMB is the hardware an app needs.
	part        *partTemplate
	minMemoryMB int
	// args replace the command of the image.
	args []string
	// dns: the app answers DNS on port 53 (appdns.go).
	dns bool
	// secretAfter: the app prints its first password behind these words.
	secretAfter string
}

// appMount is one folder of an app. content marks what a person puts there or
// gets from the app (music, films), apart from its settings and database.
type appMount struct {
	sub, inside string
	content     bool
}

type extraPort struct {
	port  int
	proto string
}

// The templates. The digest pins the content; no publisher signature is
// checked. excalidraw: the official image, served by its own nginx.
// uptime-kuma: the official image "2-slim" (no browser, no bundled database).
// syncthing: the official image; PUID 0 is the engine's user, so that what it
// syncs belongs to that user. navidrome, audiobookshelf, jellyfin: the
// official images; the media lie in the app's own folders. adguard: the web
// page stays on port 80 inside, the default of its first setup. pihole: it
// answers every address that reaches it, as the router's devices do.
var containerTemplates = map[string]containerTemplate{
	"excalidraw":  {image: "docker.io/excalidraw/excalidraw@sha256:f7ee194addd607bf831d2af0f0a34463dd4225e426cf35199ef0b12a803398e9", port: 80, memoryMB: 128},
	"uptime-kuma": {image: "docker.io/louislam/uptime-kuma@sha256:4028be66c425621731407e992343d486f7b74e4e28956de032ce85552285beaa", port: 3001, memoryMB: 256, folders: []appMount{{sub: "data", inside: "/app/data"}}},
	"syncthing": {image: "docker.io/syncthing/syncthing@sha256:49a99e4b6c1304ecd7b726a0fc04c6481a51aa47b5b1cecfb7b595f2ef4f9078", port: 8384, memoryMB: 256,
		folders: []appMount{{sub: "config", inside: "/var/syncthing"}, {sub: "sync", inside: "/var/syncthing/Sync", content: true}},
		extra:   []extraPort{{22000, "tcp"}, {22000, "udp"}},
		env:     []string{"PUID=0", "PGID=0"}},
	"navidrome": {image: "docker.io/deluan/navidrome@sha256:3df0fca81d2b81d3ccff31ab654dff091f87925aaf88ff1724fc4a6baed2e04f", port: 4533, memoryMB: 256,
		folders: []appMount{{sub: "data", inside: "/data"}, {sub: "music", inside: "/music", content: true}}},
	"audiobookshelf": {image: "ghcr.io/advplyr/audiobookshelf@sha256:75bb72d40f0bc36791f24c3a1aef95cd4ddab3e1e39ad5eab9ea4fca91a9ef69", port: 80, memoryMB: 512,
		folders: []appMount{{sub: "config", inside: "/config"}, {sub: "metadata", inside: "/metadata"},
			{sub: "audiobooks", inside: "/audiobooks", content: true}, {sub: "podcasts", inside: "/podcasts", content: true}}},
	// Not for hardware below 2 GB, which shows less than that as its total.
	"jellyfin": {image: "docker.io/jellyfin/jellyfin@sha256:fea863d0cd9ec445985d9c75fc6ed64e38a1d2766cf0c250a33d553f4fc1b771", port: 8096, memoryMB: 1536, minMemoryMB: 1800,
		folders: []appMount{{sub: "config", inside: "/config"}, {sub: "cache", inside: "/cache"}, {sub: "media", inside: "/media", content: true}}},
	"adguard": {image: "docker.io/adguard/adguardhome@sha256:3b4649c9b1488ba0f4aca57c9a054bf70af1d712d34accd061c7d6fb7e450eb5", port: 80, memoryMB: 256, dns: true,
		folders: []appMount{{sub: "conf", inside: "/opt/adguardhome/conf"}, {sub: "work", inside: "/opt/adguardhome/work"}},
		args:    []string{"--no-check-update", "-c", "/opt/adguardhome/conf/AdGuardHome.yaml", "-w", "/opt/adguardhome/work", "--web-addr", "0.0.0.0:80"}},
	"pihole": {image: "docker.io/pihole/pihole@sha256:dfc42061ef48df869b8ac128ff7a5d4af021d113419ac1458995f100f870d026", port: 80, memoryMB: 256, dns: true,
		folders:     []appMount{{sub: "etc", inside: "/etc/pihole"}},
		env:         []string{"FTLCONF_dns_listeningMode=all"},
		secretAfter: "assigning random password: "},
	"safebucket": {image: "ghcr.io/safebucket/safebucket@sha256:d6687abe2eb32dcabccc4a4612995d03113b4cbd813ea6a845078fed87df7dc4", port: 8080, memoryMB: 384,
		folders: []appMount{{sub: "data", inside: "/app/data"}}, minMemoryMB: 900,
		part: &partTemplate{name: "store", image: "docker.io/rustfs/rustfs@sha256:1803faef57627e2d9c2e7d89d655d712ddded5389040054987163043fecb6a3c",
			memoryMB: 384, port: 9000, folder: appMount{sub: "store", inside: "/data"}}},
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
	// Host, Email, Password: for a template with a part only; the address the
	// person used and the first account of the app.
	Host     string `json:"host,omitempty"`
	Email    string `json:"email,omitempty"`
	Password string `json:"password,omitempty"`
}

func (c deployChoice) valid() bool {
	_, ok := containerTemplates[c.Template]
	return ok && c.Port >= firstPort && c.Port <= lastPort &&
		slices.Contains(logSizesMB, c.LogMB) && slices.Contains(minFreeGB, c.MinFreeGB) &&
		(c.Place == "" || validVolumeName(c.Place)) && c.validAccount()
}

func (c deployChoice) validAccount() bool {
	if containerTemplates[c.Template].part == nil {
		return c.Host == "" && c.Email == "" && c.Password == ""
	}
	return reAppHost.MatchString(c.Host) && reAppEmail.MatchString(c.Email) && reAppPassword.MatchString(c.Password)
}

// deployArgs is the fixed vector of "podman run" for a choice.
// folder is the app's folder on the chosen place.
func deployArgs(c deployChoice, folder, dnsBind string) []string {
	t := containerTemplates[c.Template]
	args := []string{"run", "--detach",
		"--name", "oarfish-" + c.Template,
		"--label", templateLabel + "=" + c.Template,
		"--restart", "always",
		"--memory", strconv.Itoa(t.memoryMB) + "m",
		"--pids-limit", "256",
		"--log-driver", "k8s-file",
		"--log-opt", "max-size=" + strconv.Itoa(c.LogMB) + "mb"}
	if t.part == nil {
		args = append(args, "--publish", strconv.Itoa(c.Port)+":"+strconv.Itoa(t.port))
	} else {
		// The part publishes the port; the app lives in its network.
		args = append(args, "--network", "container:oarfish-"+c.Template+"-"+t.part.name,
			"--user", "0:0", "--env-file", folder+"/app.env")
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
	for _, e := range t.env {
		args = append(args, "--env", e)
	}
	for _, m := range t.folders {
		args = append(args, "--volume", folder+"/"+m.sub+":"+m.inside)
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
	on.portInUse = h.portBusy(c.Port)
	for _, x := range containerTemplates[c.Template].extra {
		on.portInUse = on.portInUse || x.proto == "tcp" && h.portBusy(x.port)
	}
	if p := containerTemplates[c.Template].part; p != nil {
		on.portInUse = on.portInUse || h.portBusy(p.port)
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
	// The download first, so that the page can say what takes the time.
	h.step("downloading")
	images := []string{t.image}
	if t.part != nil {
		images = append(images, t.part.image)
	}
	for _, image := range images {
		if _, code, err := h.run(ctx, podmanTool, []string{"pull", "--quiet", image}); err != nil || code != 0 {
			return refusalDownload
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
		if t.part != nil {
			subs = append(subs, t.part.folder.sub)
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
	if t.part != nil {
		if refusal = h.deployWithPart(ctx, c, on, folder); refusal != refusalNone {
			return refusal
		}
	} else if _, code, err := h.run(ctx, podmanTool, deployArgs(c, folder, on.dnsBind)); err != nil || code != 0 {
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
	if _, code, err := h.run(ctx, systemctl, []string{"--user", "enable", systemctlUserUnit}); err != nil || code != 0 {
		return refusalEngineFailed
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
	if i < 0 || rows[i].Template == "" || !strings.HasPrefix(rows[i].Name, "oarfish-") {
		return refusalContainerGone
	}
	if _, code, err := h.run(ctx, podmanTool, []string{"rm", "--force", "--volumes", id}); err != nil || code != 0 {
		return refusalEngineFailed
	}
	if p := containerTemplates[rows[i].Template].part; p != nil {
		name := "oarfish-" + rows[i].Template + "-" + p.name
		if _, code, err := h.run(ctx, podmanTool, []string{"rm", "--force", "--volumes", name}); err != nil || code != 0 {
			return refusalEngineFailed
		}
	}
	if containerTemplates[rows[i].Template].dns && !h.closeDNSPort() {
		return refusalEngineFailed
	}
	return refusalNone
}
