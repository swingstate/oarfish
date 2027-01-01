// Package hostobject joins the host inventory and the broker's ledger to the
// object a page or a plugin asks about (ADR 0015 P10 H3), and reads the state
// of Tailscale through the broker (ADR 0016 T2). It reads only when asked,
// keeps each answer a few seconds and has no timer. The daemon's socket is
// never touched: the only read of the daemon is the broker's operation, which
// the broker allows only for an object the ledger holds.
package hostobject

import (
	"context"
	"sync"
	"time"

	"github.com/swingstate/oarfish/backend/internal/appsettings"
	"github.com/swingstate/oarfish/backend/internal/brokerclient"
	"github.com/swingstate/oarfish/backend/internal/containerview"
	"github.com/swingstate/oarfish/backend/internal/host"
)

// keep is how long a ledger or a status answer is used again, and how long a
// refusal of the status is.
const keep = 5 * time.Second

// Inventory is the host inventory; *host.Reader is one.
type Inventory interface {
	Inventory(ctx context.Context) host.Inventory
}

// Config is what the source needs.
type Config struct {
	Broker brokerclient.HostAPI
	// Packages installs and removes the package of Tailscale; nil leaves the
	// two buttons without an effect.
	Packages brokerclient.PackageAPI
	// Containers lists and steers the containers of an engine.
	Containers brokerclient.ContainerAPI
	// Control signs in and out, connects and disconnects; nil leaves the
	// buttons without an effect.
	Control   brokerclient.ControlAPI
	Inventory Inventory
	Table     []host.Software
	NewCID    func() string
	// Changed is called after a change of the ledger.
	Changed func(ref string)
	// Refresh drops what the inventory and the service list have read, after
	// a package operation.
	Refresh func()
	Now     func() time.Time
	// Memory reads the state of the memory limits (host.Object.Memory); nil
	// reads the system.
	Memory func() string
}

// Source answers objects and status reads.
type Source struct {
	cfg Config

	mu       sync.Mutex
	rows     []brokerclient.LedgerRow
	rowsCode brokerclient.Code
	rowsAt   time.Time

	// statusMu is held over a read, so that two askers wait for one.
	statusMu   sync.Mutex
	status     brokerclient.TailscaleStatus
	statusCode brokerclient.Code
	statusAt   time.Time
	lastState  string // the state word of the last successful read
}

// New returns a source.
func New(cfg Config) *Source {
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	return &Source{cfg: cfg}
}

func (s *Source) software(ref string) (host.Software, bool) {
	for _, sw := range s.cfg.Table {
		if sw.Ref == ref {
			return sw, true
		}
	}
	return host.Software{}, false
}

func (s *Source) ledger(ctx context.Context) ([]brokerclient.LedgerRow, brokerclient.Code) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.rowsAt.IsZero() && s.cfg.Now().Sub(s.rowsAt) < keep {
		return s.rows, s.rowsCode
	}
	if s.cfg.Broker == nil || !s.cfg.Broker.Available() {
		return nil, brokerclient.CodeUnavailable
	}
	rows, code := s.cfg.Broker.HostLedger(ctx, s.cfg.NewCID())
	s.rows, s.rowsCode, s.rowsAt = rows, code, s.cfg.Now()
	return rows, code
}

// Object is the object of the software ref, or false for a ref that is not in
// the table. Without the ledger the state is unknown: what Oarfish may do with
// an object is never guessed.
func (s *Source) Object(ctx context.Context, ref string) (host.Object, bool) {
	sw, ok := s.software(ref)
	if !ok {
		return host.Object{}, false
	}
	inv := s.cfg.Inventory.Inventory(ctx)
	rows, code := s.ledger(ctx)
	recorded := ""
	for _, r := range rows {
		if r.Kind == string(host.ObjectKind) && r.Ref == ref {
			recorded = r.State
		}
	}
	o := host.ObjectOf(inv, sw, recorded)
	if code != brokerclient.CodeSuccess {
		o.State, o.Confirmable = host.HostUnknown, false
		o.Preflight = host.PreflightID(string(host.ObjectKind), ref, o.State)
	}
	if ref == host.RefPodman && o.State == host.HostManaged {
		if s.cfg.Memory != nil {
			o.Memory = s.cfg.Memory()
		} else {
			o.Memory = SystemMemory("/")
		}
	}
	return o, true
}

// Status reads the state of Tailscale. A state word other than that of the last
// read is a change: a sign-in that was completed elsewhere, for one.
func (s *Source) Status(ctx context.Context) (brokerclient.TailscaleStatus, brokerclient.Code) {
	st, code, changed := s.readStatus(ctx)
	if changed && s.cfg.Changed != nil {
		s.cfg.Changed(host.RefTailscale)
	}
	return st, code
}

func (s *Source) readStatus(ctx context.Context) (brokerclient.TailscaleStatus, brokerclient.Code, bool) {
	s.statusMu.Lock()
	defer s.statusMu.Unlock()
	if !s.statusAt.IsZero() && s.cfg.Now().Sub(s.statusAt) < keep {
		return s.status, s.statusCode, false
	}
	if s.cfg.Broker == nil || !s.cfg.Broker.Available() {
		return brokerclient.TailscaleStatus{}, brokerclient.CodeUnavailable, false
	}
	st, code := s.cfg.Broker.TailscaleStatus(ctx, s.cfg.NewCID())
	s.status, s.statusCode, s.statusAt = st, code, s.cfg.Now()
	changed := false
	if code == brokerclient.CodeSuccess {
		changed = s.lastState != "" && s.lastState != st.State
		s.lastState = st.State
	}
	return st, code, changed
}

// Use records the confirmed use of the foreign object ref. preflight is the id
// of the facts the dialog showed; other facts now are host_changed, and the
// broker checks them once more. Only Tailscale has this operation.
func (s *Source) Use(ctx context.Context, ref, preflight, grant, cid string) brokerclient.Code {
	o, ok := s.Object(ctx, ref)
	switch {
	case !ok || ref != host.RefTailscale:
		return brokerclient.CodeBadRequest
	case o.State == host.HostInUse:
		return brokerclient.CodeAlreadyInState
	case o.State == host.HostUnknown:
		return brokerclient.CodeHostUnknown
	case !o.Confirmable || o.Preflight != preflight:
		return brokerclient.CodeHostChanged
	case s.cfg.Broker == nil || !s.cfg.Broker.Available():
		return brokerclient.CodeUnavailable
	}
	code := s.cfg.Broker.TailscaleUse(ctx, preflight, grant, cid).Code
	s.forget()
	if code == brokerclient.CodeSuccess && s.cfg.Changed != nil {
		s.cfg.Changed(ref)
	}
	return code
}

// Adopt records the confirmed takeover of a foreign Tailscale, used or not.
// Only one installed as a package can be taken over.
func (s *Source) Adopt(ctx context.Context, ref, preflight, grant, cid string) brokerclient.Code {
	s.forget()
	o, ok := s.Object(ctx, ref)
	switch {
	case !ok || ref != host.RefTailscale:
		return brokerclient.CodeBadRequest
	case o.State == host.HostManaged:
		return brokerclient.CodeAlreadyInState
	case o.State == host.HostUnknown:
		return brokerclient.CodeHostUnknown
	case o.State != host.HostForeign && o.State != host.HostInUse || o.Preflight != preflight:
		return brokerclient.CodeHostChanged
	case o.Install != host.InstallPackage:
		return brokerclient.CodeHostForeignPresent
	case s.cfg.Broker == nil || !s.cfg.Broker.Available():
		return brokerclient.CodeUnavailable
	}
	code := s.cfg.Broker.TailscaleAdopt(ctx, preflight, grant, cid).Code
	s.forget()
	if code == brokerclient.CodeSuccess && s.cfg.Changed != nil {
		s.cfg.Changed(ref)
	}
	return code
}

// Package starts a package operation for the software ref: a plan or an
// installation where nothing is there, a removal of what Oarfish installed.
// preflight is the id of the facts the page showed; other facts now are
// host_changed, and the broker's worker checks them once more. accepted means
// it runs, and cid names it from then on.
func (s *Source) Package(ctx context.Context, ref string, action brokerclient.PackageAction, plan, preflight, grant, cid string) brokerclient.Code {
	// What the page showed may be older than what was read a moment ago.
	s.forget()
	s.refresh()
	o, ok := s.Object(ctx, ref)
	engine := ref == host.RefPodman
	switch {
	case !ok || ref != host.RefTailscale && !engine:
		return brokerclient.CodeBadRequest
	case engine && action == brokerclient.PackagePurgeAction:
		return brokerclient.CodeBadRequest // an engine has no purge (ADR 0019 C9)
	case action == brokerclient.PackageMemoryAction && !engine:
		return brokerclient.CodeBadRequest
	case o.State == host.HostUnknown:
		return brokerclient.CodeHostUnknown
	case action == brokerclient.PackageMemoryAction && o.State != host.HostManaged:
		return brokerclient.CodeHostNotManaged
	case action == brokerclient.PackageMemoryAction && o.Preflight != preflight:
		return brokerclient.CodeHostChanged
	case action == brokerclient.PackagePurgeAction && !Purgeable(o):
		return brokerclient.CodeHostChanged
	case action == brokerclient.PackagePurgeAction && o.Preflight != preflight:
		return brokerclient.CodeHostChanged
	case action == brokerclient.PackageRemoveAction && o.State != host.HostManaged:
		return brokerclient.CodeHostNotManaged
	case action != brokerclient.PackageRemoveAction && action != brokerclient.PackagePurgeAction && action != brokerclient.PackageMemoryAction && o.State == host.HostManaged:
		return brokerclient.CodeAlreadyInState
	case action != brokerclient.PackageRemoveAction && action != brokerclient.PackagePurgeAction && action != brokerclient.PackageMemoryAction && o.State != host.HostAbsent:
		return brokerclient.CodeHostForeignPresent
	case action != brokerclient.PackagePlanAction && o.Preflight != preflight:
		return brokerclient.CodeHostChanged
	case s.cfg.Packages == nil || !s.cfg.Packages.Available():
		return brokerclient.CodeUnavailable
	}
	if action == brokerclient.PackagePlanAction {
		preflight = ""
	}
	var code brokerclient.Code
	if engine {
		code = s.cfg.Packages.EnginePackage(ctx, ref, action, plan, preflight, grant, cid)
	} else {
		code = s.cfg.Packages.TailscalePackage(ctx, action, plan, preflight, grant, cid)
	}
	s.forget()
	return code
}

// Purgeable: there is an installed package to remove completely, whoever set
// it up.
func Purgeable(o host.Object) bool {
	return o.Install == host.InstallPackage && (o.State == host.HostForeign || o.State == host.HostInUse || o.State == host.HostManaged)
}

// Operation is the step or the end of the package operation operation. An
// ended one drops what was read, so that the next page shows the new state.
func (s *Source) Operation(ctx context.Context, ref, operation, cid string) (brokerclient.Operation, brokerclient.Code) {
	if s.cfg.Packages == nil || !s.cfg.Packages.Available() {
		return brokerclient.Operation{}, brokerclient.CodeUnavailable
	}
	o, code := s.cfg.Packages.OperationStatus(ctx, operation, cid)
	if code == brokerclient.CodeSuccess && o.Done {
		s.forget()
		s.refresh()
		if s.cfg.Changed != nil {
			s.cfg.Changed(ref)
		}
	}
	return o, code
}

func (s *Source) refresh() {
	if s.cfg.Refresh != nil {
		s.cfg.Refresh()
	}
}

// Control runs one of login_start, up, down and logout. A daemon Oarfish set up
// takes all four, one it only uses connects and disconnects; the broker decides
// again from its ledger.
func (s *Source) Control(ctx context.Context, ref string, action brokerclient.TailscaleAction, grant, cid string) brokerclient.Code {
	s.forget()
	o, ok := s.Object(ctx, ref)
	own := action == brokerclient.TailscaleLogin || action == brokerclient.TailscaleLogout
	switch {
	case !ok || ref != host.RefTailscale:
		return brokerclient.CodeBadRequest
	case o.State == host.HostUnknown:
		return brokerclient.CodeHostUnknown
	case own && o.State != host.HostManaged:
		return brokerclient.CodeHostNotManaged
	case o.State != host.HostManaged && o.State != host.HostInUse:
		return brokerclient.CodeHostUseNotConfirmed
	case s.cfg.Control == nil || !s.cfg.Control.Available():
		return brokerclient.CodeUnavailable
	}
	code := s.cfg.Control.TailscaleControl(ctx, action, grant, cid)
	s.forget()
	if s.cfg.Changed != nil {
		s.cfg.Changed(ref)
	}
	return code
}

// forget drops what was read.
func (s *Source) forget() {
	s.mu.Lock()
	s.rowsAt = time.Time{}
	s.mu.Unlock()
	s.statusMu.Lock()
	s.statusAt = time.Time{}
	s.statusMu.Unlock()
}

// Containers lists the containers of an engine; the broker decides.
func (s *Source) Containers(ctx context.Context, engine, cid string) (brokerclient.ContainerList, brokerclient.Code) {
	if s.cfg.Containers == nil || !s.cfg.Containers.Available() {
		return brokerclient.ContainerList{}, brokerclient.CodeUnavailable
	}
	return s.cfg.Containers.ContainerList(ctx, engine, cid)
}

// ContainerSizes asks how much room Podman's containers take; the broker decides.
func (s *Source) ContainerSizes(ctx context.Context, cid string) ([]brokerclient.ContainerSize, brokerclient.Code) {
	if s.cfg.Containers == nil || !s.cfg.Containers.Available() {
		return nil, brokerclient.CodeUnavailable
	}
	return s.cfg.Containers.ContainerSizes(ctx, cid)
}

// ContainerStep starts, stops or restarts a container; the broker decides.
func (s *Source) ContainerStep(ctx context.Context, engine, step, id, grant, cid string) brokerclient.Code {
	if s.cfg.Containers == nil || !s.cfg.Containers.Available() {
		return brokerclient.CodeUnavailable
	}
	return s.cfg.Containers.ContainerStep(ctx, engine, step, id, grant, cid)
}

// ContainerDeploy starts the setup of an app; the broker decides.
func (s *Source) ContainerDeploy(ctx context.Context, choice brokerclient.Deploy, grant, cid string) brokerclient.Code {
	if s.cfg.Containers == nil || !s.cfg.Containers.Available() {
		return brokerclient.CodeUnavailable
	}
	code := s.cfg.Containers.ContainerDeploy(ctx, choice, grant, cid)
	s.forget()
	return code
}

// ContainerRemove removes an app Oarfish set up; the broker decides.
func (s *Source) ContainerRemove(ctx context.Context, id, grant, cid string) brokerclient.Code {
	if s.cfg.Containers == nil || !s.cfg.Containers.Available() {
		return brokerclient.CodeUnavailable
	}
	code := s.cfg.Containers.ContainerRemove(ctx, id, grant, cid)
	s.forget()
	return code
}

// ContainerSettings asks for the settings of an app; the broker decides.
func (s *Source) ContainerSettings(ctx context.Context, id, grant, cid string) (*appsettings.View, brokerclient.Code) {
	if s.cfg.Containers == nil || !s.cfg.Containers.Available() {
		return nil, brokerclient.CodeUnavailable
	}
	return s.cfg.Containers.ContainerSettings(ctx, id, grant, cid)
}

// ContainerSettingsSet changes the settings of an app; the broker decides.
func (s *Source) ContainerSettingsSet(ctx context.Context, id string, set appsettings.Settings, grant, cid string) brokerclient.Code {
	if s.cfg.Containers == nil || !s.cfg.Containers.Available() {
		return brokerclient.CodeUnavailable
	}
	code := s.cfg.Containers.ContainerSettingsSet(ctx, id, set, grant, cid)
	s.forget()
	return code
}

// ContainerUpdate updates an app Oarfish set up, or takes a step on the version
// before the update; the broker decides.
func (s *Source) ContainerUpdate(ctx context.Context, step, id, grant, cid string) brokerclient.Code {
	if s.cfg.Containers == nil || !s.cfg.Containers.Available() {
		return brokerclient.CodeUnavailable
	}
	code := s.cfg.Containers.ContainerUpdate(ctx, step, id, grant, cid)
	s.forget()
	return code
}

// ContainerAutoSet stores or takes back the consent to automatic updates of an
// app; the broker decides.
func (s *Source) ContainerAutoSet(ctx context.Context, id string, on bool, grant, cid string) brokerclient.Code {
	if s.cfg.Containers == nil || !s.cfg.Containers.Available() {
		return brokerclient.CodeUnavailable
	}
	code := s.cfg.Containers.ContainerAutoSet(ctx, id, on, grant, cid)
	s.forget()
	return code
}

// ContainerUse records the confirmed use of a Docker that was there before.
func (s *Source) ContainerUse(ctx context.Context, preflight, grant, cid string) brokerclient.Code {
	if s.cfg.Containers == nil || !s.cfg.Containers.Available() {
		return brokerclient.CodeUnavailable
	}
	code := s.cfg.Containers.ContainerUse(ctx, preflight, grant, cid)
	s.forget()
	return code
}

// ContainerInspect asks what one container is set up with; the broker decides.
func (s *Source) ContainerInspect(ctx context.Context, engine, id, grant, cid string) (*containerview.Details, brokerclient.Code) {
	if s.cfg.Containers == nil || !s.cfg.Containers.Available() {
		return nil, brokerclient.CodeUnavailable
	}
	return s.cfg.Containers.ContainerInspect(ctx, engine, id, grant, cid)
}

// ContainerLogs asks for the end of what one container wrote.
func (s *Source) ContainerLogs(ctx context.Context, engine, id string, lines int, grant, cid string) (*containerview.Log, brokerclient.Code) {
	if s.cfg.Containers == nil || !s.cfg.Containers.Available() {
		return nil, brokerclient.CodeUnavailable
	}
	return s.cfg.Containers.ContainerLogs(ctx, engine, id, lines, grant, cid)
}

// ContainerImages asks which images Podman keeps; the broker decides.
func (s *Source) ContainerImages(ctx context.Context, cid string) ([]brokerclient.ContainerImage, brokerclient.Code) {
	if s.cfg.Containers == nil || !s.cfg.Containers.Available() {
		return nil, brokerclient.CodeUnavailable
	}
	return s.cfg.Containers.ContainerImages(ctx, cid)
}

// ContainerImageRemove removes an image nothing uses; the broker decides.
func (s *Source) ContainerImageRemove(ctx context.Context, id, grant, cid string) brokerclient.Code {
	if s.cfg.Containers == nil || !s.cfg.Containers.Available() {
		return brokerclient.CodeUnavailable
	}
	return s.cfg.Containers.ContainerImageRemove(ctx, id, grant, cid)
}
