// Own containers (ADR 0023 D): any image a person names, in the box this
// program builds around it. The description comes on the connected socket and is
// checked by internal/owncontainer. It is kept as a plan with the digest of the
// image; creating runs that plan once, by its id. What the person wrote never
// becomes an option of the engine: every value stands behind its own option,
// the arguments behind the image, the values of the variables in a file.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/swingstate/oarfish/backend/internal/owncontainer"
)

const (
	// classContainersOwn is the class containers with the socket of the service.
	classContainersOwn = "containers-own"

	opOwnPlan     = "containers.own_plan"
	opOwnSettings = "containers.own_settings"
	opOwnFolders  = "containers.own_folders"
	opRegistrySet = "containers.registry_set"
	opOwnCreate   = "containers.own_create"

	ownLabel = "oarfish.own"

	refusalBadRequest = "bad_request"
	refusalPlanGone   = "plan_unknown"
	refusalNotRead    = "folder_not_readable"
	refusalNotWritten = "folder_not_writable"

	maxOwnInput = 192 << 10
	maxOwnFile  = 512 << 10
	planAge     = 30 * time.Minute
	ownDeadline = 100 * time.Second

	maxSubfolders = 500

	testTool = "/usr/bin/test"
)

var rePlanID = regexp.MustCompile(`^[0-9a-f]{64}$`)

// ownPlan is a checked description waiting for its creation. Image is what will
// be downloaded: by the digest for this hardware's architecture, or as typed
// when the registry has one image only.
type ownPlan struct {
	Spec  owncontainer.Spec `json:"spec"`
	Image string            `json:"image"`
	Made  time.Time         `json:"made"`
	// Change: the plan changes a container that is there.
	Change bool `json:"change,omitempty"`
}

// ownRecord is a container that was created. Next is there while an update
// runs, with its step.
type ownRecord struct {
	Spec  owncontainer.Spec  `json:"spec"`
	Image string             `json:"image"` // by its digest
	Step  string             `json:"step"`
	Next  *owncontainer.Spec `json:"next,omitempty"`
	// Prev is the version before the last good update, while it is kept.
	Prev *ownBefore `json:"previous,omitempty"`
	// Settings: what runs is a change of the settings, so the way back leaves
	// the data as it is.
	Settings bool `json:"settings,omitempty"`
}

func ownRecordName(name string) string { return filepath.Join(appsDir, "own", name+".json") }
func planName(id string) string        { return filepath.Join(appsDir, "plans", id+".json") }

func (h packageHost) readOwn(name string) (*ownRecord, error) {
	if !owncontainer.ValidName(name) {
		return nil, errors.New("not a name")
	}
	b, err := readBounded(filepath.Join(h.stateDir, ownRecordName(name)), maxOwnFile)
	if err != nil {
		return nil, err
	}
	var r ownRecord
	if err := json.Unmarshal(b, &r); err != nil {
		return nil, err
	}
	if r.Spec.Name != name || !r.Spec.ValidStored() || !reImageRef.MatchString(r.Image) ||
		r.Next != nil && (r.Next.Name != name || !r.Next.ValidStored()) ||
		r.Prev != nil && (r.Prev.Spec.Name != name || !r.Prev.Spec.ValidStored() || !reImageRef.MatchString(r.Prev.Image)) ||
		r.Step != stepDone && r.Step != stepCopying && r.Step != stepRunning {
		return nil, errors.New("the record of a container is not valid")
	}
	return &r, nil
}

func (h packageHost) keepOwn(r ownRecord) error {
	return h.keep(ownRecordName(r.Spec.Name), r, maxOwnFile)
}

func (h packageHost) goarch() string {
	if h.arch != "" {
		return h.arch
	}
	return runtime.GOARCH
}

// repository is a reference without its tag or digest.
func repository(ref string) string {
	ref, _, _ = strings.Cut(ref, "@")
	if i := strings.LastIndexByte(ref, ':'); i > strings.LastIndexByte(ref, '/') {
		ref = ref[:i]
	}
	return ref
}

var reDigestForm = regexp.MustCompile(`^sha256:[0-9a-f]{64}$`)

// resolve asks the registry for the image of this architecture. An image
// without an index has no list to read: it answers the reference as it is, and
// the architecture is looked at after the download.
func (h packageHost) resolve(ctx context.Context, ref string, uid, gid int) (string, string) {
	if h.talk == nil {
		return "", refusalEngineFailed
	}
	h.sweepPasses(uid)
	auth, drop, refusal := h.signedIn(owncontainer.Registry(ref), uid, gid)
	if refusal != refusalNone {
		return "", refusal
	}
	defer drop()
	out, said, code, err := h.talk(ctx, append(append([]string{"manifest", "inspect"}, auth...), ref), "")
	if err != nil || code != 0 {
		// The registry gave a manifest, but not a list of them.
		if strings.Contains(string(said), "parsing manifest blob") {
			return ref, refusalNone
		}
		return "", imageProblem(said, ref)
	}
	var index struct {
		Manifests []struct {
			Digest   string `json:"digest"`
			Platform struct {
				Architecture string `json:"architecture"`
				OS           string `json:"os"`
			} `json:"platform"`
		} `json:"manifests"`
	}
	if len(out) > maxContainerOutput || json.Unmarshal(out, &index) != nil {
		return "", refusalEngineOutput
	}
	if len(index.Manifests) == 0 {
		return ref, refusalNone
	}
	for _, m := range index.Manifests {
		if m.Platform.OS == "linux" && m.Platform.Architecture == h.goarch() {
			if !reDigestForm.MatchString(m.Digest) {
				return "", refusalEngineOutput
			}
			return repository(ref) + "@" + m.Digest, refusalNone
		}
	}
	return "", refusalImageArch
}

// ownFacts refuses what the hardware cannot do, before anything is downloaded.
func (h packageHost) ownFacts(ctx context.Context, s *owncontainer.Spec, on deployHost) string {
	switch {
	case on.memoryMB < uint64(s.MemoryMB):
		return refusalSmall
	case on.freeBytes < uint64(s.MinFreeGB)<<30:
		return refusalNoSpace
	case !on.memoryLimit:
		return refusalNoMemoryLimit
	}
	for _, p := range s.Ports {
		if p.Proto == "tcp" && h.portBusy(p.Host) || p.Proto == "udp" && h.udpBusy(p.Host) {
			return refusalPortInUse
		}
	}
	if len(s.Own()) > 0 {
		if _, ok := h.appBase(s.Place); !ok {
			return refusalFolder
		}
	}
	rows, _, refusal := h.listContainers(ctx, engineRef)
	if refusal != refusalNone {
		return refusal
	}
	if slices.ContainsFunc(rows, func(r containerRow) bool { return r.Name == s.Container() }) {
		return refusalExists
	}
	return h.givenFolders(ctx, s)
}

// udpBusy reports whether a UDP socket is bound to the port.
func (h packageHost) udpBusy(port int) bool {
	suffix := fmt.Sprintf(":%04X", port)
	for _, table := range []string{"/proc/net/udp", "/proc/net/udp6"} {
		b, err := os.ReadFile(h.path(table))
		if err != nil {
			return true
		}
		for line := range strings.Lines(string(b)) {
			if f := strings.Fields(line); len(f) > 3 && strings.HasSuffix(f[1], suffix) {
				return true
			}
		}
	}
	return false
}

// givenTypes are the file systems a drive of the storage may have.
var givenTypes = []string{"ext4", "xfs", "btrfs", "vfat", "exfat", "ntfs3"}

// openGiven opens a folder below a drive, each step without following a link
// and without leaving the drive. A path of "" is the drive itself.
func (h packageHost) openGiven(drive, below string, write bool) (*os.File, error) {
	if !validVolumeName(drive) || below != "" && !owncontainer.ValidPath(below) {
		return nil, errors.New("not a folder of a drive")
	}
	data, err := readBounded(h.path("/proc/self/mountinfo"), maxMountTable)
	if err != nil {
		return nil, err
	}
	point := mountRoot + "/" + drive
	full := point
	if below != "" {
		full += "/" + below
	}
	var found *mountLine
	for _, m := range parseMountTable(data) {
		if m.point == point {
			found = &m
		}
		// What is mounted inside would come with the folder.
		if below != "" && (m.point == full || strings.HasPrefix(m.point, full+"/")) {
			return nil, errors.New("another mount below the folder")
		}
	}
	if found == nil || !slices.Contains(givenTypes, found.fs) || !strings.HasPrefix(found.source, "/dev/") || write && found.readOnly {
		return nil, errors.New("the drive is not there")
	}
	f, err := os.OpenFile(h.path(point), os.O_RDONLY|syscall.O_DIRECTORY|syscall.O_NOFOLLOW, 0)
	if err != nil {
		return nil, err
	}
	home, err := deviceOf(f)
	if err != nil {
		f.Close()
		return nil, err
	}
	if below == "" {
		return f, nil
	}
	for _, step := range strings.Split(below, "/") {
		fd, err := syscall.Openat(int(f.Fd()), step, syscall.O_RDONLY|syscall.O_DIRECTORY|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, 0)
		f.Close()
		if err != nil {
			return nil, err
		}
		f = os.NewFile(uintptr(fd), step)
		if dev, err := deviceOf(f); err != nil || dev != home {
			f.Close()
			return nil, errors.New("another file system")
		}
	}
	return f, nil
}

func deviceOf(f *os.File) (uint64, error) {
	info, err := f.Stat()
	if err != nil {
		return 0, err
	}
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return 0, errors.New("no device")
	}
	return uint64(st.Dev), nil
}

func givenPath(f owncontainer.Folder) string { return mountRoot + "/" + f.Drive + "/" + f.Path }

// givenVolume is the value of "--volume" for an existing folder.
func givenVolume(f owncontainer.Folder) string {
	if f.Write {
		return givenPath(f) + ":" + f.Inside
	}
	return givenPath(f) + ":" + f.Inside + ":ro"
}

// givenFolders checks the existing folders of a container: that they are where
// the person chose them, and that the engine's user can use them. Nothing of
// them is changed.
func (h packageHost) givenFolders(ctx context.Context, s *owncontainer.Spec) string {
	for _, f := range s.Folders {
		if f.Drive == "" {
			continue
		}
		d, err := h.openGiven(f.Drive, f.Path, f.Write)
		if err != nil {
			return refusalFolder
		}
		d.Close()
		can := func(what string) bool {
			_, code, err := h.run(ctx, testTool, []string{what, givenPath(f)})
			return err == nil && code == 0
		}
		if !can("-r") || !can("-x") {
			return refusalNotRead
		}
		if f.Write && !can("-w") {
			return refusalNotWritten
		}
	}
	return refusalNone
}

// ownArgs is the vector of "podman run" for an own container. folder is its
// folder on the chosen place, env the file of the variables.
func ownArgs(s *owncontainer.Spec, folder, env, image string) []string {
	args := []string{"run", "--detach", "--pull", "never",
		"--name", s.Container(),
		// The labels of the list apps are emptied: an image could bring them and
		// pass for one.
		"--label", templateLabel + "=", "--label", partLabel + "=", "--label", ownLabel + "=" + s.Name,
		// Not "always" from the start: an image that ends at once would be started
		// again several times a second, without an end. See stayOwn.
		"--restart", "on-failure:5",
		"--security-opt", "no-new-privileges",
		"--memory", strconv.Itoa(s.MemoryMB) + "m",
		"--pids-limit", "256",
		"--log-driver", "k8s-file",
		"--log-opt", "max-size=" + strconv.Itoa(s.LogMB) + "mb"}
	for _, p := range s.Ports {
		args = append(args, "--publish", strconv.Itoa(p.Host)+":"+strconv.Itoa(p.Inside)+"/"+p.Proto)
	}
	for _, f := range s.Folders {
		switch {
		case f.Drive == "":
			args = append(args, "--volume", folder+"/"+f.Sub()+":"+f.Inside)
		default:
			args = append(args, "--volume", givenVolume(f))
		}
	}
	if env != "" {
		args = append(args, "--env-file", env)
	}
	return append(append(args, image), s.Args...)
}

// startOwn makes the folders that are missing and starts the container.
func (h packageHost) startOwn(ctx context.Context, s *owncontainer.Spec, image string, uid, gid int) string {
	folder := ""
	if own := s.Own(); len(own) > 0 {
		var subs []string
		for _, f := range own {
			subs = append(subs, f.Sub())
		}
		var refusal string
		if folder, refusal = h.appFolders(s.Place, s.Key(), subs, uid, gid); refusal != refusalNone {
			return refusal
		}
	}
	env := ""
	if len(s.Env) > 0 {
		var b strings.Builder
		for _, v := range s.Env {
			b.WriteString(v.Name + "=" + v.Value + "\n")
		}
		name, drop, err := h.pass(b.String(), uid, gid)
		if err != nil {
			return refusalEngineFailed
		}
		defer drop()
		env = name
	}
	if !h.podman(ctx, ownArgs(s, folder, env, image)...) {
		return refusalEngineFailed
	}
	return refusalNone
}

// stayOwn waits until a started container stays up; only then it is started
// again whenever it ends and after a restart of the hardware.
func (h packageHost) stayOwn(ctx context.Context, s *owncontainer.Spec, want []int) bool {
	return h.steady(ctx, s.Container(), want) && (!s.Boot || h.podman(ctx, "update", "--restart", "always", s.Container()))
}

// imageFacts reads a downloaded image.
func (h packageHost) imageFacts(ctx context.Context, image string) (imageFacts, bool) {
	out, code, err := h.run(ctx, podmanTool, []string{"image", "inspect", "--format", "json", image})
	var list []imageFacts
	if err != nil || code != 0 || len(out) > maxContainerOutput || json.Unmarshal(out, &list) != nil || len(list) != 1 ||
		!reDigestForm.MatchString(list[0].Digest) {
		return imageFacts{}, false
	}
	return list[0], true
}

// fetchOwn downloads the image and checks it: the architecture and the room it
// leaves. An image that does not pass is removed again. It answers the image by
// its digest.
func (h packageHost) fetchOwn(ctx context.Context, image string, minFreeGB, uid, gid int) (string, imageFacts, string) {
	if refusal := h.pull(ctx, image, uid, gid); refusal != refusalNone {
		return "", imageFacts{}, refusal
	}
	facts, ok := h.imageFacts(ctx, image)
	refusal := refusalNone
	free, known := uint64(0), false
	if h.free != nil {
		free, known = h.free(h.path(engineHome))
	}
	switch {
	case !ok:
		refusal = refusalEngineOutput
	case facts.Architecture != h.goarch():
		refusal = refusalImageArch
	case !known || free < uint64(minFreeGB)<<30:
		refusal = refusalNoSpace
	}
	if refusal != refusalNone {
		h.dropImage(ctx, image)
		return "", imageFacts{}, refusal
	}
	if !strings.Contains(image, "@") {
		image = repository(image) + "@" + facts.Digest
	}
	return image, facts, refusalNone
}

// dropImage removes an image that no container uses; without force the engine
// keeps one that is in use.
func (h packageHost) dropImage(ctx context.Context, image string) {
	_ = h.podman(ctx, "image", "rm", image)
}

// planOwn checks a description and keeps it as the one plan.
func (h packageHost) planOwn(ctx context.Context, s *owncontainer.Spec, on deployHost, now time.Time) (string, *ownAnswerPlan) {
	if !s.Valid() {
		return refusalBadRequest, nil
	}
	if s.Change {
		return h.planChange(ctx, s, on, now)
	}
	if refusal := h.ownFacts(ctx, s, on); refusal != refusalNone {
		return refusal, nil
	}
	image, refusal := h.resolve(ctx, s.Image, on.uid, on.gid)
	if refusal != refusalNone {
		return refusal, nil
	}
	id, err := randomHex(32)
	if err != nil || h.dropPlans() != nil || h.keep(planName(id), ownPlan{Spec: *s, Image: image, Made: now.UTC()}, maxOwnFile) != nil {
		return refusalEngineFailed, nil
	}
	p := &ownAnswerPlan{ID: id, Registry: owncontainer.Registry(s.Image), Image: s.Image, Arch: h.goarch(), Folder: ""}
	if _, digest, ok := strings.Cut(image, "@"); ok {
		p.Digest = digest
	}
	if base, ok := h.appBase(s.Place); ok && len(s.Own()) > 0 {
		p.Folder = base + "/" + appsFolder + "/" + s.Key()
	}
	return refusalNone, p
}

// dropPlans removes every plan: there is one at a time, and it holds secrets.
func (h packageHost) dropPlans() error {
	return os.RemoveAll(filepath.Join(h.stateDir, appsDir, "plans"))
}

// createOwn runs a plan, once.
func (h packageHost) createOwn(ctx context.Context, id string, now time.Time) string {
	if !rePlanID.MatchString(id) {
		return refusalPlanGone
	}
	b, err := readBounded(filepath.Join(h.stateDir, planName(id)), maxOwnFile)
	if h.dropPlans() != nil || err != nil {
		return refusalPlanGone
	}
	var p ownPlan
	if json.Unmarshal(b, &p) != nil || !p.Spec.Valid() || p.Image != p.Spec.Image && !reImageRef.MatchString(p.Image) {
		return refusalPlanGone
	}
	if age := now.Sub(p.Made); age < 0 || age > planAge {
		return refusalPlanGone
	}
	h.step("checking")
	if refusal := h.recoverUpdates(ctx); refusal != refusalNone {
		return refusal
	}
	s := &p.Spec
	on := h.deployFacts(deployChoice{})
	if p.Change {
		return h.changeOwn(ctx, s, p.Image, on)
	}
	if refusal := h.ownFacts(ctx, s, on); refusal != refusalNone {
		return refusal
	}
	// An image may ask for folders of its own, so the place counts in any case.
	if !h.placeUsable(s.Place, on.uid, on.gid) {
		return refusalFolder
	}
	h.step("downloading")
	image, facts, refusal := h.fetchOwn(ctx, p.Image, s.MinFreeGB, on.uid, on.gid)
	if refusal != refusalNone {
		return refusal
	}
	s.Cover(facts.volumes())
	h.step("starting")
	// The download took its time; the folders are looked at again.
	if refusal := h.givenFolders(ctx, s); refusal != refusalNone {
		return refusal
	}
	if !s.ValidStored() || h.keepOwn(ownRecord{Spec: *s, Image: image, Step: stepDone}) != nil {
		return refusalEngineFailed
	}
	refusal = h.startOwn(ctx, s, image, on.uid, on.gid)
	if refusal == refusalNone && !h.stayOwn(ctx, s, nil) {
		refusal = refusalStore
	}
	if refusal != refusalNone {
		_ = h.podman(ctx, "rm", "--force", "--ignore", "--volumes", s.Container())
		_ = os.Remove(filepath.Join(h.stateDir, ownRecordName(s.Name)))
		h.dropImage(ctx, image)
		return refusal
	}
	h.keepStartedApps()
	if _, code, err := h.run(ctx, systemctl, []string{"--user", "enable", systemctlUserUnit}); err != nil || code != 0 {
		return refusalEngineFailed
	}
	return refusalNone
}

// ---- the socket -----------------------------------------------------------

// ownAnswerPlan is the plan as the person sees it.
type ownAnswerPlan struct {
	ID       string `json:"id"`
	Registry string `json:"registry"`
	Image    string `json:"image"`
	// Digest: "" when the registry has no list; it is known after the download.
	Digest string `json:"digest,omitempty"`
	Arch   string `json:"arch"`
	Folder string `json:"folder,omitempty"`
}

// ownAnswer is the one line the worker answers.
type ownAnswer struct {
	Code string         `json:"code"`
	Plan *ownAnswerPlan `json:"plan,omitempty"`
	// Spec: the description of one container, without the values.
	Spec *owncontainer.Spec `json:"spec,omitempty"`
	// Names and More: the folders below a place, or the drives.
	Names []string `json:"names,omitempty"`
	More  bool     `json:"more,omitempty"`
}

// ownRequest reads what the service sends to its end and answers one line. The
// text holds secrets: it is in no file but the plan and the sign-in.
func ownRequest(h packageHost, op string, both io.ReadWriter, now time.Time) {
	ctx, cancel := context.WithTimeout(context.Background(), ownDeadline)
	defer cancel()
	a := h.ownAnswer(ctx, op, both, now)
	if a.Code == refusalNone {
		a.Code = "success"
	}
	if b, err := json.Marshal(a); err == nil {
		_, _ = both.Write(append(b, '\n'))
	}
}

func (h packageHost) ownAnswer(ctx context.Context, op string, in io.Reader, now time.Time) ownAnswer {
	raw, err := io.ReadAll(io.LimitReader(in, maxOwnInput+1))
	defer clear(raw)
	if err != nil || len(raw) > maxOwnInput {
		return ownAnswer{Code: refusalBadRequest}
	}
	h, ok := h.asEngine()
	if !ok {
		return ownAnswer{Code: refusalEngineMissing}
	}
	switch op {
	case opOwnPlan:
		s, err := owncontainer.Parse(raw)
		if err != nil {
			return ownAnswer{Code: refusalBadRequest}
		}
		refusal, plan := h.planOwn(ctx, s, h.deployFacts(deployChoice{}), now)
		return ownAnswer{Code: refusal, Plan: plan}
	case opOwnSettings:
		var at struct {
			Name string `json:"name"`
		}
		if json.Unmarshal(raw, &at) != nil {
			return ownAnswer{Code: refusalBadRequest}
		}
		return h.ownSettings(ctx, at.Name)
	case opRegistrySet:
		var e registryEntry
		if json.Unmarshal(raw, &e) != nil {
			return ownAnswer{Code: refusalBadRequest}
		}
		on := h.deployFacts(deployChoice{})
		return ownAnswer{Code: h.registrySet(ctx, e, on.uid, on.gid)}
	case opOwnFolders:
		var at struct {
			Drive string `json:"drive"`
			Path  string `json:"path"`
		}
		if json.Unmarshal(raw, &at) != nil {
			return ownAnswer{Code: refusalBadRequest}
		}
		return h.ownFolders(at.Drive, at.Path)
	}
	return ownAnswer{Code: refusalBadRequest}
}

// ownFolders names the folders a person can choose from: the drives, or what
// lies below a place on one. Only what a container could be given is named.
func (h packageHost) ownFolders(drive, below string) ownAnswer {
	a := ownAnswer{Code: refusalNone, Names: []string{}}
	if drive == "" {
		if below != "" {
			return ownAnswer{Code: refusalBadRequest}
		}
		data, err := readBounded(h.path("/proc/self/mountinfo"), maxMountTable)
		if err != nil {
			return ownAnswer{Code: refusalFolder}
		}
		for _, m := range parseMountTable(data) {
			name, ok := strings.CutPrefix(m.point, mountRoot+"/")
			if !ok || slices.Contains(a.Names, name) {
				continue
			}
			if f, err := h.openGiven(name, "", false); err == nil {
				f.Close()
				a.Names = append(a.Names, name)
			}
		}
		slices.Sort(a.Names)
		return a
	}
	f, err := h.openGiven(drive, below, false)
	if err != nil {
		return ownAnswer{Code: refusalFolder}
	}
	defer f.Close()
	for len(a.Names) < maxSubfolders {
		ents, err := f.ReadDir(256)
		for _, e := range ents {
			full := e.Name()
			if below != "" {
				full = below + "/" + full
			}
			if e.IsDir() && owncontainer.ValidPath(full) {
				a.Names = append(a.Names, e.Name())
			}
		}
		if err != nil {
			slices.Sort(a.Names)
			return a
		}
	}
	a.Names, a.More = a.Names[:maxSubfolders], true
	slices.Sort(a.Names)
	return a
}
