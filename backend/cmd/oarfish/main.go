// Command oarfish is the Oarfish core process.
package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"math"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"

	"github.com/swingstate/oarfish/backend/internal/admin"
	"github.com/swingstate/oarfish/backend/internal/audit"
	"github.com/swingstate/oarfish/backend/internal/auth"
	"github.com/swingstate/oarfish/backend/internal/backup"
	"github.com/swingstate/oarfish/backend/internal/backupsvc"
	"github.com/swingstate/oarfish/backend/internal/boardlist"
	"github.com/swingstate/oarfish/backend/internal/brokerclient"
	"github.com/swingstate/oarfish/backend/internal/clock"
	"github.com/swingstate/oarfish/backend/internal/files"
	"github.com/swingstate/oarfish/backend/internal/host"
	"github.com/swingstate/oarfish/backend/internal/hostname"
	"github.com/swingstate/oarfish/backend/internal/hostobject"
	"github.com/swingstate/oarfish/backend/internal/journalsvc"
	"github.com/swingstate/oarfish/backend/internal/lanaddr"
	"github.com/swingstate/oarfish/backend/internal/lanset"
	"github.com/swingstate/oarfish/backend/internal/metrics"
	"github.com/swingstate/oarfish/backend/internal/metrics/parse"
	"github.com/swingstate/oarfish/backend/internal/monitor"
	"github.com/swingstate/oarfish/backend/internal/ownsvc"
	"github.com/swingstate/oarfish/backend/internal/platform/capabilities"
	"github.com/swingstate/oarfish/backend/internal/platform/detector"
	"github.com/swingstate/oarfish/backend/internal/platform/hardware"
	"github.com/swingstate/oarfish/backend/internal/platform/profiles"
	"github.com/swingstate/oarfish/backend/internal/platform/source"
	"github.com/swingstate/oarfish/backend/internal/plugin/vocab"
	"github.com/swingstate/oarfish/backend/internal/pluginhost"
	"github.com/swingstate/oarfish/backend/internal/procs"
	"github.com/swingstate/oarfish/backend/internal/server"
	"github.com/swingstate/oarfish/backend/internal/services"
	"github.com/swingstate/oarfish/backend/internal/tlscert"
	"github.com/swingstate/oarfish/backend/internal/trustkey"
	"github.com/swingstate/oarfish/backend/internal/updater"
	"github.com/swingstate/oarfish/backend/internal/usage"
	"github.com/swingstate/oarfish/backend/internal/version"
	"github.com/swingstate/oarfish/backend/internal/web"
)

// defaultListen is loopback only. -listen accepts no other address
// (server.ValidateListen, ADR 0012 N1): the LAN listeners are opened by the
// service from the settings file, with TLS, one per LAN address.
const defaultListen = "127.0.0.1:8484"

// The container routes look for this interface when a request comes: a method
// that is missing here fails the build instead of every page view.
var _ server.Containers = (*hostobject.Source)(nil)

func main() {
	if len(os.Args) > 1 && os.Args[1] == pluginMode {
		os.Exit(runPlugin(os.Args[2:]))
	}
	listen := flag.String("listen", defaultListen, "loopback IP address and port to listen on (127.0.0.0/8 or [::1])")
	stateDir := flag.String("state-dir", "", "directory for the account, setup token and audit file (default: $STATE_DIRECTORY, set by systemd)")
	cacheDir := flag.String("cache-dir", "", "directory for downloaded updates (default: $CACHE_DIRECTORY, set by systemd; empty disables downloads)")
	showVersion := flag.Bool("version", false, "print version and exit")
	flag.Parse()

	if *showVersion {
		fmt.Printf("oarfish %s (%s)\n", version.Version, version.Commit)
		return
	}

	log := slog.New(slog.NewTextHandler(os.Stderr, nil))
	addr, err := server.ValidateListen(*listen)
	if err != nil {
		log.Error("oarfish refuses to start", "error", err)
		os.Exit(1)
	}
	dir := resolveStateDir(*stateDir, os.Getenv("STATE_DIRECTORY"))
	if err := run(addr, dir, resolveStateDir(*cacheDir, os.Getenv("CACHE_DIRECTORY")), log); err != nil {
		log.Error("oarfish stopped", "error", err)
		os.Exit(1)
	}
}

// resolveStateDir prefers the flag; otherwise it takes the first path of
// STATE_DIRECTORY, which systemd sets from StateDirectory= (a colon-separated
// list when there are several).
func resolveStateDir(flagValue, env string) string {
	if flagValue != "" {
		return flagValue
	}
	first, _, _ := strings.Cut(env, ":")
	return first
}

func run(addr, stateDir, cacheDir string, log *slog.Logger) error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	// Access control (ADR 0009). An unusable state directory or account file
	// stops the process here, before it listens (ORB-SEC-005).
	am, err := auth.Open(auth.Config{StateDir: stateDir})
	if err != nil {
		return fmt.Errorf("access control: %w", err)
	}
	auditLog, err := audit.Open(stateDir, clock.System(), func(msg string) { log.Warn(msg) })
	if err != nil {
		return fmt.Errorf("audit: %w", err)
	}
	// One hash on the dummy hash, off the request path: /readyz reports that it
	// ran (ADR 0012 N9, criterion 4).
	go am.SelfTest(ctx)
	if msg := am.MFAFileError(); msg != "" {
		log.Error(msg)
	}
	// The audit buffer is written on every way out of run, including SIGTERM
	// and SIGINT (systemctl stop), which end the select below.
	defer auditLog.Close()
	if am.SetupRequired() {
		// The path only; the token itself never goes to the log (AT-023).
		log.Info("no administrator account yet; the GUI asks for the setup token", "token_file", am.SetupTokenPath())
	}

	// The update (ADR 0010, G6.7). It has no timer and no goroutine of its own:
	// a check or a job runs only after a request asked for it. The cache is
	// recoverable, so what an interrupted download left is removed now.
	// The release key comes from the signed key list (ADR 0013 R7): the
	// service embeds the roots and the list of trustkey/floor, and fetches
	// newer lists at the moments it checks.
	roots, err := trustkey.EmbeddedRoots()
	if err != nil {
		return fmt.Errorf("root keys: %w", err)
	}
	floorList, floorSigMap, _ := trustkey.Floor()
	var floorSigs [][]byte
	for _, s := range floorSigMap {
		floorSigs = append(floorSigs, s)
	}
	upd := updater.New(updater.Config{
		Version: version.Version, StateDir: stateDir, CacheDir: cacheDir, Helper: updater.NewHelper(updater.SocketPath),
		Audit: auditLog.Record, Log: log, Roots: roots, FloorList: floorList, FloorSigs: floorSigs,
	})
	defer upd.Close()
	upd.CleanCache()

	// The services of the Activity page (ADR 0011, G7.4): the list is read with
	// the two fixed systemctl shapes only when a request asks for it, and an
	// action goes to the privilege broker as a job. No timer and no goroutine
	// while idle. On a system without systemd the routes answer
	// services_unavailable. Close runs before the audit log's Close (defers run
	// in reverse), so a job ended by the shutdown is still audited and flushed.
	broker := brokerclient.New(brokerclient.SocketPath)
	network := &server.NetworkConfig{Broker: broker, NewID: newCorrelationID}
	svc := services.New(services.Config{Broker: broker, Audit: auditLog.Record})
	defer svc.Close()

	// The administration mode (ADR 0014 S3): the broker holds the grants, the
	// sessions hold their own in memory. A start of the service holds none, so
	// every grant the broker still knows is ended now (best effort: a broker
	// that is not there has none).
	mode := admin.New(admin.Config{Broker: broker, Account: am, Audit: auditLog.Record, NewID: newCorrelationID})
	closeCtx, closeCancel := context.WithTimeout(ctx, 5*time.Second)
	if err := mode.CloseAll(closeCtx); err != nil && !errors.Is(err, admin.ErrUnavailable) {
		log.Warn("the administration mode could not be reset", "error", err.Error())
	}
	closeCancel()

	// Detection runs once, now. It only reads files and cannot fail; the
	// profiles are embedded, so an error here is a defect in the build.
	reg, err := profiles.Load()
	if err != nil {
		return fmt.Errorf("embedded profiles: %w", err)
	}
	dev := detector.New(source.Host(), hardware.HostEnv(), reg)
	// Installed board profiles (ADR 0026): a signed list in the state folder
	// stands over the built-in ones. Without a usable folder or list the
	// built-in ones are used.
	boards := &boardlist.Manager{Keys: storedKeys}
	boardDir := filepath.Join(stateDir, "boards")
	if err := os.MkdirAll(boardDir, 0o700); err == nil {
		if root, err := os.OpenRoot(boardDir); err == nil {
			defer root.Close()
			boards.Store = root
		}
	}
	applyBoards := func() {
		if l := boards.Current(); l != nil {
			dev.Reload(reg.With(l.Profiles), l.Number, l.Skipped)
		}
	}
	applyBoards()
	res := dev.Result()
	log.Info("platform detected",
		"arch", res.Hardware.Arch, "os_adapter", res.OS.Adapter, "profile", res.Profile.ID,
		"tier", res.Support.Tier, "reason", res.Support.Reason)

	// The host inventory (ADR 0015 P10 H1, G8.2): read when a page asks, kept
	// 10 s per kind, no timer. Unit facts come through the service list's read
	// path; everything else is files.
	inventory := host.New(host.Config{
		FS: source.Host(), UID: os.Getuid(), Table: host.Product,
		Units: func(ctx context.Context) ([]host.UnitRow, bool) {
			l, e := svc.List(ctx)
			if e != nil {
				return nil, false
			}
			rows := make([]host.UnitRow, 0, len(l.Rows))
			for _, r := range l.Rows {
				rows = append(rows, host.UnitRow{Name: r.Name, LoadState: r.LoadState, ActiveState: r.ActiveState, StartMode: r.StartMode})
			}
			return rows, true
		},
	})

	// The plugin host (ADR 0015 P6, G8.3): it starts no plugin at the start of
	// the service. In its own goroutine it sends plugin.stop_all (no plugin of
	// a former core runs on) and reads the broker's status and registry once;
	// a plugin starts only when a page asks for one of its views.
	plugins, objects, err := newPluginHost(broker, svc, res, auditLog, inventory)
	if err != nil {
		return fmt.Errorf("plugin host: %w", err)
	}
	go plugins.Start(ctx)

	// Files (ADR 0017, F2): the broker starts a worker per request, and what it
	// reads arrives on a socket that is opened at the first use.
	fileSource := files.New(files.Config{Broker: broker, Writer: broker, MainPID: svc.MainPID})
	defer fileSource.Close()

	// Metrics are read only while a browser watches (ORB-DASH-006): the sampler
	// has no goroutine, timer or file read until the first client connects.
	collector := metrics.NewCollector(source.Host(), metrics.HostStatfs)
	// The device name after a change by the person (ADR 0012 A7 H-1): the
	// service's own copy of the kernel's name does not follow one.
	deviceNameNow := &hostname.Current{}
	collector.SetHostname(deviceNameNow.Name)
	collector.SetInterfaceAddress(interfaceIPv4)
	// Storage (ADR 0018, ST2): a page or an action starts a worker, nothing
	// else does. An alert uses the last reading of the drives.
	storage := server.NewStorageManager(server.StorageConfig{Broker: broker, NewID: newCorrelationID})
	// The plugin Überwachung (ADR 0031, stage M1): one scheduler of the core
	// with a closed job table, running only while the plugin is active. Its
	// sensors reading has its own collector, so that it does not refresh the
	// cache of the sampler. The app list is the same instance as the route's,
	// so that the bookkeeping stays in one place.
	appList := &server.AppList{Fetch: upd, Broker: broker, NewID: newCorrelationID, Dir: stateDir}
	mon := monitor.New(monitor.Config{
		Dir:     stateDir,
		Active:  func(ctx context.Context) bool { return plugins.SwitchedOn(ctx, "monitor") },
		Sensors: metrics.NewCollector(source.Host(), metrics.HostStatfs),
		Health:  storage,
		Release: upd,
		AppList: appList,
		System:  broker,
		Apps:    broker,
		Places:  broker,
		Updates: broker,
		Audit: func(cid string, result brokerclient.Code) {
			e := audit.Event{User: "scheduler", Action: audit.ContainerUpdated, Target: audit.PluginTarget("containers"), Result: audit.PackageResult(string(result)), CorrelationID: cid}
			if result != brokerclient.CodeSuccess {
				e.Action = audit.ContainerFailed
			}
			auditLog.Record(e)
		},
		DriveWarnings: storage.Warnings,
		ContainersOn:  func(ctx context.Context) bool { return plugins.SwitchedOn(ctx, "containers") },
		Busy:          func() bool { return upd.Running() || storage.Running() },
		NewID:         newCorrelationID,
		// While the registry was never read (the root service may not be
		// reachable yet at this moment), Sync retries until it was, so that
		// the scheduler starts after boot (ADR 0031 M1, corrected 2027-01-01).
		RegistryKnown: plugins.RegistryRead,
	})
	defer mon.Close()
	// Start the scheduler when the plugin is already on (ADR 0031 M1); while
	// the registry was never read, Sync retries on its own (see above).
	mon.Sync(ctx)
	sampler := metrics.NewSampler(metrics.Config{
		Collector: collector,
		AlertContext: func() metrics.AlertContext {
			drives, at := storage.Warnings()
			limits := mon.Limits()
			return metrics.AlertContext{SupportTier: dev.Result().Support.Tier, Drives: drives, DrivesAt: at, Scheduled: mon.Findings(), Thresholds: &limits}
		},
	})

	// Reboot and shutdown (ADR 0011 B4 to B6, G7.5): the request goes to the
	// broker inside the HTTP request after the password; the accepted entry is
	// flushed and fsynced before the answer. The waiting list reads the update
	// job and the helper's status (as GET /api/v1/update does), the service
	// action job, the sessions and the open event streams; no logind.
	power := server.PowerConfig{Broker: broker, Updates: upd, Services: svc, Views: sampler.Clients}

	// LAN access (ADR 0012, TR1c-1 and TR1c-3). The settings file decides, and
	// a change that was never confirmed is rolled back here, before any
	// listener opens (N8). An absent or doubtful file is off. The loopback
	// listener below stays as it is.
	gate := server.NewGate(server.DefaultGateLimits)
	var srv *http.Server
	var lanOn bool
	var ctlRef *lanset.Controller
	tlsDir := filepath.Join(stateDir, "tls")
	// Access through the tailnet (ADR 0012 A6, G9.4): off unless the person
	// switched it on; it needs a broker with the shield operations.
	var rt *server.LANRuntime
	tailnet := server.NewTailnetAccess(server.TailnetConfig{
		Broker: broker,
		PluginActive: func(ctx context.Context) bool {
			for _, p := range plugins.Overview(ctx, false).Plugins {
				if p.ID == "tailscale" {
					return p.State == pluginhost.StateActive
				}
			}
			return false
		},
		Filter:  lanaddr.Host().Tailnet,
		Wanted:  func() bool { return ctlRef != nil && ctlRef.State().Tailnet },
		Changed: func() { rt.Sync() },
		Lapse: func() {
			if ctlRef != nil {
				ctlRef.DropTailnet()
			}
		},
		NewID: newCorrelationID,
		Log:   func(msg string, args ...any) { log.Warn(msg, args...) },
	})
	lanAddrs := lanaddr.Host()
	lanAddrs.Name = deviceNameNow.Name
	// The change of the device name (ADR 0012 A7, ADR 0014 A9, ONB2): it needs
	// a broker with the three operations.
	deviceName := server.NewDeviceName(server.HostnameConfig{
		Broker:  broker,
		Current: deviceNameNow,
		Kernel: func() string {
			name, err := os.Hostname()
			if err != nil {
				return ""
			}
			return name
		},
		Changed: func() { rt.Renamed() },
		NewID:   newCorrelationID,
		Log:     func(msg string, args ...any) { log.Warn(msg, args...) },
	})
	// Apps whose page needs HTTPS get it from the service (ADR 0012 A10).
	appFront := server.NewAppFront(stateDir, func() { rt.Sync() })
	rt = &server.LANRuntime{
		Context: ctx,
		OpenKeys: func() (server.KeyManager, error) {
			return tlscert.Open(tlscert.Config{Dir: tlsDir, Floor: version.BuildDate()})
		},
		Open: func(k server.KeyManager) (*server.LAN, error) {
			return server.NewLAN(server.LANConfig{
				Addrs: lanAddrs, Certs: k, Handler: srv.Handler, Gate: gate, Tailnet: tailnet.Addresses, Apps: appFront,
				Log: func(msg string, args ...any) { log.Info(msg, args...) },
			}), nil
		},
	}
	gate.ServeAuthority(rt.Authority)
	errc := make(chan error, 1)
	trash := files.NewTrashSetting(filepath.Join(stateDir, "files.json"))
	err = startLAN(lanset.Config{
		StateDir: stateDir, Net: rt, Tailnet: tailnet, Names: deviceName, Audit: auditLog.Record,
		Log: func(msg string, args ...any) { log.Warn(msg, args...) },
	}, log, func(ctl *lanset.Controller) error {
		ctlRef = ctl
		srv = server.New(addr, server.NewHandler(web.Assets(),
			server.WithDevice(dev), server.WithHost(inventory), server.WithMetrics(sampler), server.WithAuth(am), server.WithAudit(auditLog), server.WithUpdater(upd),
			server.WithServices(svc), server.WithUsage(usage.New(source.Host(), runtime.NumCPU(), time.Now)), server.WithProcesses(procs.New(source.Host(), os.Getpagesize(), time.Now)), server.WithPower(power), server.WithAdmin(mode), server.WithPlugins(plugins), server.WithHostObjects(objects), server.WithAppPlace(server.NewAppPlace(stateDir)), server.WithAppFront(appFront), server.WithFiles(fileSource), server.WithFilesActive(func(ctx context.Context) bool { return plugins.SwitchedOn(ctx, "files") }), server.WithFilesTrash(trash.Percent), server.WithFilesTrashSet(trash.Set), server.WithStorage(storage),
			server.WithBoards(&server.Boards{Fetch: upd, Install: boards.Install, Apply: applyBoards, Audit: auditLog.Record, NewID: newCorrelationID}),
			server.WithAppList(appList),
			server.WithMonitor(mon), server.WithMonitorActive(func(ctx context.Context) bool { return plugins.SwitchedOn(ctx, "monitor") }),
			server.WithMonitorSync(func(ctx context.Context) { mon.Sync(ctx) }),
			server.WithOwn(&server.Own{Asker: ownsvc.New(ownsvc.Config{Broker: broker, MainPID: svc.MainPID}), Broker: broker}),
			server.WithHardwareUser(&server.HardwareUser{Broker: broker, NewID: newCorrelationID}),
			server.WithSSHAccess(&server.SSHAccess{Broker: broker, NewID: newCorrelationID}),
			server.WithNetworkConfig(network),
			server.WithOS(broker, newCorrelationID),
			server.WithWifi(broker, newCorrelationID),
			server.WithShares(&server.Shares{Broker: broker, NewID: newCorrelationID}),
			server.WithJournal(journalsvc.New(journalsvc.Config{Broker: broker, MainPID: svc.MainPID})),
			server.WithBackup(&server.Backup{
				Maker: backupsvc.New(backupsvc.Config{Broker: broker, MainPID: svc.MainPID, StateDir: stateDir, Release: version.Version,
					Extra: func() (backup.Profile, backup.Settings) {
						p := am.Profile()
						logMB, free := server.NewAppPlace(stateDir).AppLimits()
						return backup.Profile{DisplayName: p.DisplayName, StartFolder: p.StartFolder},
							backup.Settings{TrashPercent: trash.Percent(), AppLogMB: logMB, AppMinFreeGB: free, Monitor: mon.Saved()}
					}}),
				Active:   func(ctx context.Context) bool { return plugins.SwitchedOn(ctx, "backup") },
				StateDir: stateDir,
				Log:      log,
				Monitor:  mon.Saved,
			}),
			server.WithLAN(rt.Status), server.WithSettings(ctl), server.WithLANInfo(rt.Info), server.WithAuthority(rt.Authority),
			server.WithTailnetInfo(func(r *http.Request) server.TailnetInfo {
				return server.TailnetInfo{Reason: tailnet.Reason(r.Context()), Addresses: rt.TailnetAddresses()}
			}),
			server.WithHostname(deviceName, upd),
			server.WithAbout(server.AboutConfig{Architecture: res.Hardware.Arch, BoardProfile: res.Profile.ID, ReleaseKeys: upd.ReleaseKeyIDs})))
		ln, err := net.Listen("tcp", addr)
		if err != nil {
			return err
		}
		go func() { errc <- srv.Serve(server.GateLoopback(ln, gate)) }()
		return nil
	}, &lanOn)
	if err != nil {
		return err
	}
	// After the rollback of a pending change and the LAN listeners: the first
	// pass brings the shield up unless the setting is on.
	go tailnet.Run(ctx)
	// After a restart of the hardware: "Wi-Fi off with cable" (ADR 0028 W5).
	go network.Resume(ctx)
	// An app update that a power cut stopped goes back now (ADR 0019 A22).
	go recoverApps(ctx, broker.ContainerRecover, recoverWaits, newCorrelationID)
	log.Info("oarfish listening", "addr", addr, "lan", lanOn, "version", version.Version, "commit", version.Commit)

	select {
	case err := <-errc:
		return err
	case <-ctx.Done():
	}

	log.Info("shutting down")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_ = rt.Shutdown(shutdownCtx)
	if err := srv.Shutdown(shutdownCtx); err != nil {
		return err
	}
	if err := <-errc; !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

// startLAN is the order of the start (ADR 0012 N8): the settings are read and a
// change that was never confirmed is rolled back, then serve builds the handler
// and opens the loopback listener, and only then the LAN listeners open, from
// the value after the rollback. lanOn says whether they did.
func startLAN(cfg lanset.Config, log *slog.Logger, serve func(*lanset.Controller) error, lanOn *bool) error {
	ctl, err := lanset.Open(cfg)
	if err != nil {
		return fmt.Errorf("settings: %w", err)
	}
	if ctl.RolledBackAtStart() {
		log.Warn("a change of the LAN setting was not confirmed and has been taken back")
	}
	if err := serve(ctl); err != nil {
		return err
	}
	if ctl.State().LAN {
		if err := cfg.Net.Enable(); err != nil {
			// No key, no LAN: the service goes on over loopback.
			log.Error("the certificate store is not usable; LAN access stays off", "error", err.Error())
		} else {
			*lanOn = true
		}
	}
	return nil
}

// newPluginHost builds the plugin host of this build: the broker's plugin
// operations, the unit's MainPID for the peer check (D-C124 item 1a), the
// platform for the manifests, and the one core call of G8.3,
// system.summary (capability system.read): the share of the memory in use,
// read from /proc/meminfo when a plugin asks; and the two of G9.1
// (hostcalls.go). No call changes anything.
func newPluginHost(broker *brokerclient.Client, svc *services.Manager, res detector.Result, log *audit.Log, inventory *host.Reader) (*pluginhost.Host, *hostobject.Source, error) {
	v, err := vocab.Product()
	if err != nil {
		return nil, nil, err
	}
	platform := pluginhost.Platform{Arch: res.Hardware.Arch, OSAdapter: res.OS.Adapter, Board: res.Profile.ID}
	for _, c := range res.Capabilities {
		if c.Available {
			platform.Detected = append(platform.Detected, c.ID)
		} else if c.Reason == capabilities.ReasonUnreadable {
			platform.Unknown = append(platform.Unknown, c.ID)
		}
	}
	var plugins *pluginhost.Host
	objects := hostobject.New(hostobject.Config{
		Broker: broker, Packages: broker, Containers: broker, Control: broker, Inventory: inventory, Table: host.Product, NewCID: newCorrelationID,
		Changed: func(ref string) { plugins.Forget(ref) },
		Refresh: func() {
			svc.InvalidateUnitFiles()
			inventory.Forget()
		},
	})
	calls := hostCalls(objects, func(id string) []string {
		if p, ok := plugins.Plugin(id); ok && p.Manifest != nil {
			return p.Manifest.HostSoftware
		}
		return nil
	})
	calls["system.summary"] = pluginhost.Call{
		Capability: func(args map[string]string) (string, bool) { return "system.read", len(args) == 0 },
		Family:     "system.read",
		Run:        systemSummary,
	}
	plugins = pluginhost.New(pluginhost.Config{
		Broker:   broker,
		MainPID:  svc.MainPID,
		Platform: platform,
		Vocab:    v,
		Audit:    log,
		Calls:    calls,
	})
	return plugins, objects, nil
}

// systemSummary answers the call system.summary.
func systemSummary(context.Context, pluginhost.CallEnv, map[string]string) (any, string) {
	data, err := source.ReadFile(source.Host(), "proc/meminfo", 16<<10)
	if err != nil {
		return nil, "unavailable"
	}
	m, ok := parse.ParseMeminfo(data)
	if !ok || m.Total == 0 {
		return nil, "unavailable"
	}
	avail := m.Available
	if !m.HasAvailable {
		avail = min(m.Free+m.Buffers+m.Cached, m.Total)
	}
	ratio := float64(m.Total-avail) / float64(m.Total)
	return map[string]any{"memory_used_ratio": math.Round(ratio*1000) / 1000}, ""
}

// newCorrelationID is 16 random hexadecimal digits, the form of the broker's
// correlation_id, for an operation that no request started.
func newCorrelationID() string {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "0000000000000000"
	}
	return hex.EncodeToString(b[:])
}
