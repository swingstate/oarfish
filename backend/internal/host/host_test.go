package host

import (
	"context"
	"encoding/json"
	"io/fs"
	"regexp"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/fstest"
	"time"

	"github.com/swingstate/oarfish/backend/internal/audit"
)

// fakeTable is a software table of visibly fake refs (Product is empty).
var fakeTable = []Software{
	{Ref: "demo-vpn-fake", Domain: DomainNetwork, Units: []string{"demo-vpnd-fake.service"},
		Packages: []string{"demo-vpn-fake"}, Binaries: []string{"/usr/bin/demo-vpn-fake"}},
	{Ref: "demo-engine-fake", Domain: DomainContainers, Units: []string{"demo-engined-fake.service"},
		Sockets: []string{"/run/demo-engine-fake.sock"}, Snaps: []string{"demo-engine-fake"}},
	{Ref: "demo-tool-fake", Domain: DomainPackages, Binaries: []string{"/usr/local/bin/demo-tool-fake"}},
}

// The fixture host: a Raspberry Pi OS like card with NetworkManager, a
// wireguard and a tun interface, a stub resolver and four listeners.
func fixtureFS() fstest.MapFS {
	return fstest.MapFS{
		"var/lib/dpkg/status": {Data: []byte("Package: base-files\nStatus: install ok installed\nVersion: 12.4\n\n" +
			"Package: demo-vpn-fake\nStatus: install ok installed\nPriority: optional\nVersion: 1.2.3-1\nDescription: fake\n continuation\n\n" +
			"Package: demo-other-fake\nStatus: deinstall ok config-files\nVersion: 9\n")},
		"usr/local/bin/demo-tool-fake":           {Data: []byte("x"), Mode: 0o755},
		"run/demo-engine-fake.sock":              {Mode: fs.ModeSocket},
		"sys/class/net/eth0/uevent":              {Data: []byte("INTERFACE=eth0\nIFINDEX=2\n")},
		"sys/class/net/eth0/device":              {Mode: fs.ModeDir},
		"sys/class/net/lo/uevent":                {Data: []byte("INTERFACE=lo\n")},
		"sys/class/net/wg0/uevent":               {Data: []byte("DEVTYPE=wireguard\nINTERFACE=wg0\n")},
		"sys/class/net/tun0/uevent":              {Data: []byte("INTERFACE=tun0\n")},
		"sys/class/net/tun0/tun_flags":           {Data: []byte("0x1001\n")},
		"sys/class/net/br0/bridge":               {Mode: fs.ModeDir},
		"sys/class/net/br0/uevent":               {Data: []byte("DEVTYPE=bridge\n")},
		"sys/class/net/veth1a2b/uevent":          {Data: []byte("INTERFACE=veth1a2b\n")},
		"sys/class/net/eth0.7/uevent":            {Data: []byte("DEVTYPE=vlan\n")},
		"sys/module/tun":                         {Mode: fs.ModeDir},
		"sys/module/nf_tables":                   {Mode: fs.ModeDir},
		"proc/filesystems":                       {Data: []byte("nodev\tsysfs\n\text4\nnodev\toverlay\n")},
		"etc/NetworkManager/NetworkManager.conf": {Data: []byte("[main]\n")},
		"etc/resolv.conf":                        {Data: []byte("../run/systemd/resolve/stub-resolv.conf"), Mode: fs.ModeSymlink},
		// Installed but not loaded (not in the list), and masked.
		"usr/lib/systemd/system/firewalld.service": {Data: []byte("[Unit]\n")},
		"etc/systemd/system/cockpit.service":       {Data: []byte("/dev/null"), Mode: fs.ModeSymlink},
		"run/systemd/resolve/stub-resolv.conf":     {Data: []byte("nameserver 127.0.0.53\n")},
		"proc/net/tcp": {Data: []byte("  sl  local_address rem_address   st tx_queue rx_queue tr tm->when retrnsmt   uid  timeout inode\n" +
			"   0: 0100007F:2124 00000000:0000 0A 00000000:00000000 00:00000000 00000000   998        0 1 1 0 100 0 0 10 0\n" +
			"   1: 00000000:0016 00000000:0000 0A 00000000:00000000 00:00000000 00000000     0        0 2 1 0 100 0 0 10 0\n" +
			"   2: 0F02000A:0050 00000000:0000 0A 00000000:00000000 00:00000000 00000000  1000        0 3 1 0 100 0 0 10 0\n" +
			"   3: 0100007F:2124 0100007F:C350 01 00000000:00000000 00:00000000 00000000   998        0 4 1 0 100 0 0 10 0\n")},
		"proc/net/tcp6": {Data: []byte("  sl  local_address                         remote_address                        st tx_queue rx_queue tr tm->when retrnsmt   uid  timeout inode\n" +
			"   0: 00000000000000000000000000000000:0016 00000000000000000000000000000000:0000 0A 00000000:00000000 00:00000000 00000000     0        0 5 1 0 100 0 0 10 0\n")},
		"proc/net/udp": {Data: []byte("  sl  local_address rem_address   st tx_queue rx_queue tr tm->when retrnsmt   uid  timeout inode ref pointer drops\n" +
			"  10: 00000000:14E9 00000000:0000 07 00000000:00000000 00:00000000 00000000   105        0 6 2 0 0\n" +
			"  11: 0F02000A:A1B2 0102000A:0035 01 00000000:00000000 00:00000000 00000000  1000        0 7 2 0 0\n")},
		"proc/net/udp6": {Data: []byte("  sl  local_address                         remote_address                        st tx_queue rx_queue tr tm->when retrnsmt   uid  timeout inode ref pointer drops\n")},
		"proc/net/route": {Data: []byte("Iface\tDestination\tGateway \tFlags\tRefCnt\tUse\tMetric\tMask\t\tMTU\tWindow\tIRTT\n" +
			"wlan0\t00000000\t0102000A\t0003\t0\t0\t600\t00000000\t0\t0\t0\n")},
		"proc/net/ipv6_route": {Data: []byte("")},
	}
}

func fixtureUnits(context.Context) ([]UnitRow, bool) {
	return []UnitRow{
		{Name: "NetworkManager.service", LoadState: "loaded", ActiveState: "active", StartMode: "enabled"},
		{Name: "dhcpcd.service", LoadState: "loaded", ActiveState: "inactive", StartMode: "disabled"},
		{Name: "nftables.service", LoadState: "loaded", ActiveState: "inactive", StartMode: "disabled"},
		{Name: "demo-vpnd-fake.service", LoadState: "loaded", ActiveState: "active", StartMode: "enabled"},
		{Name: "unattended-upgrades.service", LoadState: "loaded", ActiveState: "active", StartMode: "enabled"},
		{Name: "ufw.service", LoadState: "not-found", ActiveState: "inactive"},
	}, true
}

func newFixture(t *testing.T) (*Reader, *recorder) {
	t.Helper()
	rec := &recorder{fsys: fixtureFS()}
	return New(Config{FS: rec, Units: fixtureUnits, UID: 998, Table: fakeTable}), rec
}

func kind(inv Inventory, k Kind) KindResult {
	for _, kr := range inv.Kinds {
		if kr.Kind == k {
			return kr
		}
	}
	return KindResult{}
}

func fact(t *testing.T, kr KindResult, ref string) Fact {
	t.Helper()
	for _, f := range kr.Facts {
		if f.Ref == ref {
			return f
		}
	}
	t.Fatalf("%s: no fact %s in %+v", kr.Kind, ref, kr.Facts)
	return Fact{}
}

func TestInventoryOfTheFixture(t *testing.T) {
	r, _ := newFixture(t)
	inv := r.Inventory(context.Background())
	if inv.SchemaVersion != 1 || len(inv.Kinds) != len(Kinds) {
		t.Fatalf("%+v", inv)
	}
	for i, kr := range inv.Kinds {
		if kr.Kind != Kinds[i] || kr.Status != StatusOK {
			t.Errorf("kind %d: %s %s", i, kr.Kind, kr.Status)
		}
	}
	units := kind(inv, KindUnit)
	if f := fact(t, units, "demo-vpnd-fake.service"); f.State != StatePresent || f.Active != "active" || f.StartMode != "enabled" {
		t.Errorf("unit %+v", f)
	}
	if f := fact(t, units, "demo-engined-fake.service"); f.State != StateAbsent {
		t.Errorf("unit %+v", f)
	}
	pk := kind(inv, KindPackage)
	if f := fact(t, pk, "demo-vpn-fake"); f.State != StateInstalled || f.Install != InstallPackage || f.Version != "1.2.3-1" {
		t.Errorf("package %+v", f)
	}
	if f := fact(t, pk, "demo-tool-fake"); f.State != StateInstalled || f.Install != InstallBinary {
		t.Errorf("package %+v", f)
	}
	if f := fact(t, pk, "demo-engine-fake"); f.State != StateNotInstalled {
		t.Errorf("package %+v", f)
	}
	ifs := kind(inv, KindInterface)
	for ref, want := range map[string]string{"wg0": IfWireguard, "tun0": IfTun, "br0": IfBridge, "veth1a2b": IfVeth, "eth0.7": IfVLAN} {
		if f := fact(t, ifs, ref); f.State != want {
			t.Errorf("interface %s: %+v", ref, f)
		}
	}
	if len(ifs.Facts) != 5 {
		t.Errorf("ethernet or loopback is a fact: %+v", ifs.Facts)
	}
	kf := kind(inv, KindKernelFeature)
	for ref, want := range map[string]string{"tun": StatePresent, "nf_tables": StatePresent, "overlay": StatePresent, "wireguard": StateNotLoaded, "bridge": StateNotLoaded} {
		if f := fact(t, kf, ref); f.State != want {
			t.Errorf("feature %s: %+v", ref, f)
		}
	}
	nb := kind(inv, KindNetworkBackend)
	if f := fact(t, nb, "network_manager"); f.State != StateActive || f.Config != StatePresent {
		t.Errorf("backend %+v", f)
	}
	if f := fact(t, nb, "dhcpcd"); f.State != StateInactive || f.Config != StateAbsent {
		t.Errorf("backend %+v", f)
	}
	if f := fact(t, nb, "netplan"); f.State != StateAbsent {
		t.Errorf("backend %+v", f)
	}
	if f := fact(t, kind(inv, KindResolver), "resolv_conf"); f.State != ResolverSystemdResolved {
		t.Errorf("resolver %+v", f)
	}
	ls := kind(inv, KindListener)
	for ref, want := range map[string][2]string{
		"tcp4:8484": {ScopeLoopback, OwnerOarfish}, "tcp4:22": {ScopeAll, OwnerRoot}, "tcp4:80": {ScopeSpecific, OwnerOther},
		"tcp6:22": {ScopeAll, OwnerRoot}, "udp4:5353": {ScopeAll, OwnerOther},
	} {
		if f := fact(t, ls, ref); f.Scope != want[0] || f.Owner != want[1] || f.State != StateListening {
			t.Errorf("listener %s: %+v", ref, f)
		}
	}
	if len(ls.Facts) != 5 {
		t.Errorf("an established connection is a listener: %+v", ls.Facts)
	}
	rt := kind(inv, KindRoute)
	if f := fact(t, rt, "default_ipv4"); f.State != StatePresent || f.Interface != "wlan0" {
		t.Errorf("route %+v", f)
	}
	if f := fact(t, rt, "default_ipv6"); f.State != StateAbsent {
		t.Errorf("route %+v", f)
	}
	fw := kind(inv, KindFirewallBackend)
	if f := fact(t, fw, "nftables"); f.State != StateInactive {
		t.Errorf("firewall %+v", f)
	}
	if f := fact(t, fw, "ufw"); f.State != StateAbsent {
		t.Errorf("a not-found unit is present: %+v", f)
	}
	// A unit the list does not name is looked up among the unit files.
	if f := fact(t, fw, "firewalld"); f.State != StateInactive || f.Active != "inactive" || f.StartMode != "" {
		t.Errorf("an installed unit that is not loaded: %+v", f)
	}
	if f := fact(t, kind(inv, KindManager), "cockpit"); f.State != StateInactive || f.StartMode != "masked" {
		t.Errorf("a masked unit: %+v", f)
	}
	if f := fact(t, kind(inv, KindManager), "webmin"); f.State != StateAbsent {
		t.Errorf("no unit and no unit file: %+v", f)
	}
	if f := fact(t, kind(inv, KindContainerEngine), "demo-engine-fake"); f.State != StatePresent {
		t.Errorf("engine %+v", f)
	}
	if f := fact(t, kind(inv, KindManager), "unattended_upgrades"); f.State != StateActive {
		t.Errorf("manager %+v", f)
	}
}

// The words of every fact are from the closed sets.
func TestWordsAreClosed(t *testing.T) {
	r, _ := newFixture(t)
	states := []string{StatePresent, StateAbsent, StateActive, StateInactive, StateInstalled, StateNotInstalled, StateNotLoaded,
		StateListening, StateUnknown, IfWireguard, IfTun, IfBridge, IfVeth, IfVLAN, ResolverSystemdResolved,
		ResolverNetworkManager, ResolverResolvconf, ResolverPlainFile, ResolverOther, ResolverMissing}
	for _, kr := range r.Inventory(context.Background()).Kinds {
		for _, f := range kr.Facts {
			if !slices.Contains(states, f.State) {
				t.Errorf("%s %s: state %q", kr.Kind, f.Ref, f.State)
			}
			for _, pair := range [][2]string{{f.Install, "package binary snap"}, {f.Config, "present absent unknown"},
				{f.Family, "tcp4 tcp6 udp4 udp6"}, {f.Scope, "loopback all specific"}, {f.Owner, "root oarfish other"}} {
				if pair[0] != "" && !slices.Contains(strings.Fields(pair[1]), pair[0]) {
					t.Errorf("%s %s: %q", kr.Kind, f.Ref, pair[0])
				}
			}
		}
	}
}

// A source that cannot be read makes its kind unknown, never empty or absent.
func TestUnknownIsNotAbsent(t *testing.T) {
	r := New(Config{FS: fstest.MapFS{}, Units: nil, Table: fakeTable})
	inv := r.Inventory(context.Background())
	for _, k := range []Kind{KindUnit, KindPackage, KindInterface, KindKernelFeature, KindNetworkBackend,
		KindListener, KindFirewallBackend, KindContainerEngine, KindManager} {
		if kr := kind(inv, k); kr.Status != StatusUnknown || len(kr.Facts) != 0 {
			t.Errorf("%s: %+v", k, kr)
		}
	}
	if f := fact(t, kind(inv, KindResolver), "resolv_conf"); f.State != ResolverMissing {
		t.Errorf("resolver %+v", f)
	}
	for _, f := range kind(inv, KindRoute).Facts {
		if f.State != StateUnknown {
			t.Errorf("route %+v", f)
		}
	}
	// A failing read path of the units.
	r = New(Config{FS: fixtureFS(), Units: func(context.Context) ([]UnitRow, bool) { return nil, false }, Table: fakeTable})
	if kr := r.Kind(context.Background(), KindNetworkBackend); kr.Status != StatusUnknown {
		t.Errorf("%+v", kr)
	}
	// One unreadable listener table makes the kind unknown.
	m := fixtureFS()
	delete(m, "proc/net/udp6")
	r = New(Config{FS: m, Units: fixtureUnits, Table: fakeTable})
	if kr := r.Kind(context.Background(), KindListener); kr.Status != StatusUnknown {
		t.Errorf("%+v", kr)
	}
}

// With an empty table nothing of the software table is read, and the kinds
// that only the table fills are empty and ok.
func TestAnEmptyTableFillsNothing(t *testing.T) {
	if len(Product) != 4 || Product[0].Ref != RefTailscale || Product[2].Ref != RefPodman {
		t.Fatalf("Product %+v", Product)
	}
	rec := &recorder{fsys: fixtureFS()}
	r := New(Config{FS: rec, Units: fixtureUnits})
	inv := r.Inventory(context.Background())
	for _, k := range []Kind{KindUnit, KindPackage, KindContainerEngine} {
		if kr := kind(inv, k); kr.Status != StatusOK || len(kr.Facts) != 0 {
			t.Errorf("%s: %+v", k, kr)
		}
	}
	if slices.Contains(rec.names(), pathDpkgStatus) {
		t.Error("the package database was read although the table names no package")
	}
}

func TestTables(t *testing.T) {
	if !validTable(fakeTable) {
		t.Fatal("the fake table is not valid")
	}
	for name, bad := range map[string]Software{
		"ref":     {Ref: "Demo", Domain: DomainNetwork},
		"domain":  {Ref: "demo-fake", Domain: "files"},
		"unit":    {Ref: "demo-fake", Domain: DomainNetwork, Units: []string{"demo.socket"}},
		"package": {Ref: "demo-fake", Domain: DomainNetwork, Packages: []string{"Demo Pkg"}},
		"binary":  {Ref: "demo-fake", Domain: DomainNetwork, Binaries: []string{"usr/bin/x"}},
		"dotdot":  {Ref: "demo-fake", Domain: DomainNetwork, Binaries: []string{"/usr/../etc/shadow"}},
		"socket":  {Ref: "demo-fake", Domain: DomainNetwork, Sockets: []string{"/run/a b"}},
	} {
		if validTable([]Software{bad}) {
			t.Errorf("%s: accepted", name)
		}
	}
	if validTable([]Software{fakeTable[0], fakeTable[0]}) {
		t.Error("a ref twice is accepted")
	}
	// No entry for a product of G9 to G11 in any table of this build.
	for _, tbl := range [][]backendUnit{networkBackends, firewallBackends, managers} {
		for _, b := range tbl {
			if !refPattern.MatchString(b.Ref) || (b.Unit != "" && !unitPattern.MatchString(b.Unit)) {
				t.Errorf("entry %+v", b)
			}
			for _, never := range []string{"tailscale", "docker", "podman", "containerd"} {
				if strings.Contains(strings.ToLower(b.Ref+b.Unit), never) {
					t.Errorf("entry %+v names a product of G9 to G11", b)
				}
			}
		}
	}
}

// The kinds are the audit's host kinds (the target host/<kind>/<ref>).
func TestKindsAreTheAuditKinds(t *testing.T) {
	for _, k := range Kinds {
		if !slices.Contains(audit.HostKinds, string(k)) {
			t.Errorf("kind %s is not in audit.HostKinds", k)
		}
	}
	if len(audit.HostKinds) != len(Kinds)+1 || !slices.Contains(audit.HostKinds, "diagnostic") {
		t.Errorf("audit.HostKinds %v", audit.HostKinds)
	}
}

// The vector of the worker's test and of the broker's: the diagnostic object
// of host.probe in state absent.
func TestPreflightID(t *testing.T) {
	if got := PreflightID("diagnostic", "probe", HostAbsent); got != "565906efbce335142b9e1665d7407261e279fe0d766069d101d930d55f5af5fa" {
		t.Fatalf("vector %s", got)
	}
	ids := map[string]bool{}
	for _, s := range []string{HostAbsent, HostForeign, HostInUse, HostManaged, HostDrifted} {
		ids[PreflightID("diagnostic", "probe", s)] = true
	}
	if len(ids) != 5 {
		t.Error("states share an id")
	}
}

// ---- cache, coalescing, reads only on demand -------------------------------------------

// After a change of the host what was read is dropped: the next asker reads
// again, within the TTL too.
func TestForget(t *testing.T) {
	var unitReads atomic.Int32
	units := func(ctx context.Context) ([]UnitRow, bool) { unitReads.Add(1); return fixtureUnits(ctx) }
	r := New(Config{FS: fixtureFS(), Units: units, Table: fakeTable})
	r.Inventory(context.Background())
	first := unitReads.Load()
	r.Inventory(context.Background())
	r.Forget()
	r.Inventory(context.Background())
	if got := unitReads.Load(); first == 0 || got != 2*first {
		t.Errorf("unit reads %d, then %d", first, got)
	}
}

func TestCacheAndOnDemand(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	var mu sync.Mutex
	clock := func() time.Time { mu.Lock(); defer mu.Unlock(); return now }
	rec := &recorder{fsys: fixtureFS()}
	var unitReads atomic.Int32
	units := func(ctx context.Context) ([]UnitRow, bool) { unitReads.Add(1); return fixtureUnits(ctx) }
	r := New(Config{FS: rec, Units: units, Table: fakeTable, Now: clock})
	if len(rec.names()) != 0 || unitReads.Load() != 0 {
		t.Fatal("New read something")
	}
	r.Inventory(context.Background())
	first := len(rec.names())
	r.Inventory(context.Background())
	if len(rec.names()) != first {
		t.Error("a second ask within the TTL read again")
	}
	mu.Lock()
	now = now.Add(FileTTL)
	mu.Unlock()
	r.Kind(context.Background(), KindListener)
	if len(rec.names()) == first {
		t.Error("an ask after the TTL did not read")
	}
}

// Askers that come while a read runs get the same answer; one read runs.
func TestCoalescing(t *testing.T) {
	release := make(chan struct{})
	started := make(chan struct{}, 1)
	units := func(ctx context.Context) ([]UnitRow, bool) {
		started <- struct{}{}
		<-release
		return fixtureUnits(ctx)
	}
	r := New(Config{FS: fixtureFS(), Units: units, Table: fakeTable})
	var wg sync.WaitGroup
	results := make([]KindResult, 8)
	wg.Add(1)
	go func() { defer wg.Done(); results[0] = r.Kind(context.Background(), KindManager) }()
	<-started
	for i := 1; i < len(results); i++ {
		wg.Add(1)
		go func(i int) { defer wg.Done(); results[i] = r.Kind(context.Background(), KindManager) }(i)
	}
	// The waiters are queued before the read ends.
	time.Sleep(20 * time.Millisecond)
	close(release)
	wg.Wait()
	for i, res := range results {
		a, _ := json.Marshal(res)
		b, _ := json.Marshal(results[0])
		if string(a) != string(b) {
			t.Errorf("asker %d got another answer", i)
		}
	}
	r.mu.Lock()
	reads := r.reads
	r.mu.Unlock()
	if reads != 1 {
		t.Errorf("%d reads", reads)
	}
	// A waiter whose context ends gets unknown, and the read goes on.
	release2 := make(chan struct{})
	r2 := New(Config{FS: fixtureFS(), Units: func(ctx context.Context) ([]UnitRow, bool) { <-release2; return fixtureUnits(ctx) }, Table: fakeTable})
	go r2.Kind(context.Background(), KindManager)
	time.Sleep(10 * time.Millisecond)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if kr := r2.Kind(ctx, KindManager); kr.Status != StatusUnknown {
		t.Errorf("%+v", kr)
	}
	close(release2)
}

// ---- the read recorder: only allow-listed files ----------------------------------------

type recorder struct {
	fsys fs.FS
	mu   sync.Mutex
	seen []string
}

func (r *recorder) note(name string) {
	r.mu.Lock()
	r.seen = append(r.seen, name)
	r.mu.Unlock()
}

func (r *recorder) names() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.seen)
}

func (r *recorder) Open(name string) (fs.File, error) { r.note(name); return r.fsys.Open(name) }
func (r *recorder) ReadLink(name string) (string, error) {
	r.note(name)
	return fs.ReadLink(r.fsys, name)
}
func (r *recorder) Lstat(name string) (fs.FileInfo, error) {
	r.note(name)
	return fs.Lstat(r.fsys, name)
}

// allowedRead is the allow list: the files of facts.go, the per-interface
// and per-module entries below their folders, and the paths of the tables.
var allowedRead = []*regexp.Regexp{
	regexp.MustCompile(`^(var/lib/dpkg/status|proc/filesystems|etc/resolv\.conf|proc/net/(tcp6?|udp6?|route|ipv6_route)|sys/class/misc/tun|sys/module|sys/module/tun|run/tmpfiles\.d/static-nodes\.conf|sys/class/net)$`),
	regexp.MustCompile(`^sys/class/net/[A-Za-z0-9_.:@-]{1,15}/(uevent|tun_flags|bridge|device)$`),
	regexp.MustCompile(`^sys/module/(tun|wireguard|bridge|nf_tables|overlay)$`),
	regexp.MustCompile(`^etc/(NetworkManager/NetworkManager\.conf|dhcpcd\.conf|network/interfaces|netplan)$`),
	regexp.MustCompile(`^snap/bin/[a-z][a-z0-9_-]{0,31}$`),
	// The unit files of the tables' units, in systemd's folders.
	regexp.MustCompile(`^(etc|run|usr/lib|lib)/systemd/system/[A-Za-z0-9_.@-]{1,64}\.(service|socket)$`),
	// The resolver file's target, followed by the file system.
	regexp.MustCompile(`^run/systemd/resolve/stub-resolv\.conf$`),
}

func TestOnlyAllowListedFilesAreRead(t *testing.T) {
	r, rec := newFixture(t)
	r.Inventory(context.Background())
	var table []string
	for _, s := range fakeTable {
		for _, p := range append(append([]string{}, s.Binaries...), s.Sockets...) {
			table = append(table, strings.TrimPrefix(p, "/"))
		}
	}
	for _, name := range rec.names() {
		ok := slices.Contains(table, name)
		for _, re := range allowedRead {
			ok = ok || re.MatchString(name)
		}
		if !ok {
			t.Errorf("read %s, which is not on the allow list", name)
		}
		for _, never := range []string{"etc/passwd", "etc/shadow", "etc/hostname", "proc/sys/kernel/hostname", "/address", "dev/", "home/"} {
			if strings.Contains(name, never) {
				t.Errorf("read %s", name)
			}
		}
	}
	if len(rec.names()) == 0 {
		t.Fatal("the recorder saw nothing")
	}
}

// ---- privacy --------------------------------------------------------------------------

// The answer holds no host name, user name, address or hardware address,
// even when the host's files hold them.
func TestPrivacy(t *testing.T) {
	m := fixtureFS()
	m["etc/hostname"] = &fstest.MapFile{Data: []byte("private-host-fake\n")}
	m["etc/passwd"] = &fstest.MapFile{Data: []byte("pi-fake:x:1000:1000::/home/pi-fake:/bin/sh\n")}
	m["sys/class/net/eth0/address"] = &fstest.MapFile{Data: []byte("02:00:00:aa:bb:cc\n")}
	m["etc/resolv.conf"] = &fstest.MapFile{Data: []byte("nameserver 203.0.113.9\nsearch private-domain-fake\n")}
	r := New(Config{FS: m, Units: fixtureUnits, UID: 998, Table: fakeTable})
	out, err := json.Marshal(r.Inventory(context.Background()))
	if err != nil {
		t.Fatal(err)
	}
	for _, re := range []*regexp.Regexp{
		regexp.MustCompile(`(?i)\b[0-9a-f]{2}([:-][0-9a-f]{2}){5}\b`),
		regexp.MustCompile(`\b(\d{1,3}\.){3}\d{1,3}\b`),
		regexp.MustCompile(`private-host-fake|pi-fake|private-domain-fake|/home/`),
		regexp.MustCompile(`(?i)[0-9a-f]{1,4}(:[0-9a-f]{1,4}){7}`),
	} {
		if loc := re.Find(out); loc != nil {
			t.Errorf("the answer holds %q", loc)
		}
	}
	if f := fact(t, kind(r.Inventory(context.Background()), KindResolver), "resolv_conf"); f.State != ResolverPlainFile {
		t.Errorf("resolver %+v", f)
	}
}

// ---- bounds ----------------------------------------------------------------------------

func TestAtMostMaxFactsPerKind(t *testing.T) {
	m := fixtureFS()
	var b strings.Builder
	b.WriteString("header\n")
	for p := 1; p <= 200; p++ {
		b.WriteString("0: 00000000:" + strings.ToUpper(hex4(p)) + " 00000000:0000 0A 0:0 0:0 0 0 0 1\n")
	}
	m["proc/net/tcp"] = &fstest.MapFile{Data: []byte(b.String())}
	r := New(Config{FS: m, Units: fixtureUnits, Table: fakeTable})
	kr := r.Kind(context.Background(), KindListener)
	if len(kr.Facts) != MaxFacts || !kr.Truncated {
		t.Fatalf("%d facts, truncated %v", len(kr.Facts), kr.Truncated)
	}
	// A table above its limit makes the kind unknown.
	m["proc/net/tcp"] = &fstest.MapFile{Data: []byte(strings.Repeat("x", limitNetTable+1))}
	if kr := New(Config{FS: m, Units: fixtureUnits, Table: fakeTable}).Kind(context.Background(), KindListener); kr.Status != StatusUnknown {
		t.Errorf("%+v", kr)
	}
}

func hex4(n int) string {
	const digits = "0123456789abcdef"
	return string([]byte{digits[n>>12&15], digits[n>>8&15], digits[n>>4&15], digits[n&15]})
}

// ---- the filter for plugins ------------------------------------------------------------

func TestForPlugin(t *testing.T) {
	r, _ := newFixture(t)
	inv := r.Inventory(context.Background())
	got := ForPlugin(inv, []string{"host.read:network", "system.read"}, []string{"demo-vpn-fake"}, fakeTable)
	var kinds []Kind
	for _, kr := range got.Kinds {
		kinds = append(kinds, kr.Kind)
	}
	want := []Kind{KindUnit, KindInterface, KindKernelFeature, KindNetworkBackend, KindResolver, KindRoute, KindFirewallBackend}
	if !slices.Equal(kinds, want) {
		t.Fatalf("kinds %v, want %v", kinds, want)
	}
	if u := kind(got, KindUnit); len(u.Facts) != 1 || u.Facts[0].Ref != "demo-vpnd-fake.service" {
		t.Errorf("units %+v", u.Facts)
	}
	// No grant, nothing; a grant for another domain, only that domain.
	if g := ForPlugin(inv, []string{"system.read"}, []string{"demo-vpn-fake"}, fakeTable); len(g.Kinds) != 0 {
		t.Errorf("%+v", g)
	}
	g := ForPlugin(inv, []string{"host.read:packages"}, []string{"demo-tool-fake"}, fakeTable)
	if p := kind(g, KindPackage); len(p.Facts) != 1 || p.Facts[0].Ref != "demo-tool-fake" {
		t.Errorf("packages %+v", p)
	}
	if l := kind(g, KindListener); l.Kind != "" {
		t.Error("listeners without host.read:listeners")
	}
	g = ForPlugin(inv, []string{"host.read:containers", "host.read:files"}, []string{"demo-vpn-fake"}, fakeTable)
	if c := kind(g, KindContainerEngine); len(c.Facts) != 0 {
		t.Errorf("another plugin's engine: %+v", c)
	}
}

// A removal by hand leaves a row in the cached list of unit files; without a
// file the unit is gone.
func TestUnitStateOfARemovedFile(t *testing.T) {
	r := &Reader{cfg: Config{FS: fstest.MapFS{}}}
	rows := map[string]UnitRow{"x.service": {Name: "x.service", LoadState: notLoaded, ActiveState: "inactive"}}
	if state, _ := r.unitState(rows, "x.service"); state != StateAbsent {
		t.Errorf("state %s", state)
	}
}
