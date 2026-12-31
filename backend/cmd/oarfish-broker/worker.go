package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"syscall"
	"time"

	"github.com/swingstate/oarfish/backend/internal/containerview"
)

// The workers (ADR 0014 S1, S2; amendment A4). The broker starts one transient
// unit per running operation with /usr/bin/systemd-run: a fixed argument list
// per class, compiled in, in which nothing comes from a request. The worker
// gets its request as a file the broker wrote before the start and writes its
// result as a file; the broker reads it. Neither needs the other to be alive
// (P-SPK1-3). A worker is its own unit, so it outlives the broker's idle exit.
//
// The files, below the broker's state directory:
//
//	requests/<cid>.json   root 0600 in a root 0700 folder; written by the broker
//	results/<cid>.json    root:oarfish 0640 in a root:oarfish 2750 folder; written by the worker
//
// Request and result are one JSON object, at most maxFileBytes, named by the
// correlation id. At most retainCount of each are kept and none older than
// retainAge.
const (
	systemdRunPath = "/usr/bin/systemd-run"
	workerProgram  = "/opt/oarfish/components/active/oarfish-worker"
	// tailscaleProgram is the vendor's program of the class tailscale.
	tailscaleProgram = "/usr/bin/tailscale"

	requestsDirName = "requests"
	resultsDirName  = "results"
	requestsDirMode = 0o700
	resultsDirMode  = 0o750 | os.ModeSetgid // 2750

	maxFileBytes = 4 << 10 // request and result

	retainCount = 32             // entries kept per folder
	retainAge   = 24 * time.Hour // entries older than this are removed

	workerStartDeadline = 20 * time.Second // deadline of one systemd-run call
	probeWait           = 10 * time.Second // how long worker.probe waits for its result
	// controlWait is below the core's deadline of one request (25 s).
	controlWait = 22 * time.Second
	pollEvery   = 100 * time.Millisecond
)

// workerClass is the compiled-in description of one class: what differs between
// the classes. Everything else of the argument list is the same for all.
type workerClass struct {
	name       string
	runtimeMax string // RuntimeMaxSec=, seconds
	// strict: the file system is read-only except the results folder, and the
	// kernel's tunables and control groups are read-only. packages writes the
	// system, so it is not.
	strict    bool
	families  string // RestrictAddressFamilies=
	noNetwork bool   // PrivateNetwork=yes and no address
	// mdwe: MemoryDenyWriteExecute=yes. The package tools run scripts, so
	// packages leaves it to OSU1.
	mdwe bool
	// exec is one program besides the worker that the class may execute.
	exec string
	// write is one file besides the results folder that the class may write.
	write string
	// reader: the class sees the roots of Files and nothing else (ADR 0017
	// F-4), with a vector of its own.
	reader bool
	// writer: a reader whose roots are bound read-write and that may become
	// the owner of a folder (ADR 0017 A3.2).
	writer bool
	// memoryMax: MemoryMax=. apt needs more than the other classes where the
	// kernel enforces the limit.
	memoryMax string
	// storage: one of the three classes of ADR 0018 ST-7, with a vector of
	// their own; devices is the rule for the chosen devices (ST-3), of the
	// class storage only.
	storage bool
	devices []string
	// startImage: the class may build the start image (initramfs). For that it
	// sees the kernel's modules, reads block devices, copies programs with
	// their set-user-id bit, and what it writes is readable for all.
	startImage bool
	// containers: the class of the engine's user (ADR 0019 A2).
	containers bool
	// shares: the class of network shares (ADR 0020).
	shares bool
	// accounts: the two classes of the user of the hardware (ADR 0021).
	accounts bool
	// network: the classes of the network settings, with a vector of their own.
	network bool
	// ssh: the class of SSH access, with a vector of its own.
	ssh bool
	// stream: the socket of the service that is handed to the worker.
	stream string
	// host: the updates of the operating system (ADR 0014, class os), with a
	// vector of their own.
	host bool
}

var workerTable = []workerClass{
	{name: classPackages, runtimeMax: "3600", strict: false, families: "AF_UNIX AF_INET AF_INET6 AF_NETLINK", noNetwork: false, mdwe: false, memoryMax: "512M"},
	{name: classHostRead, runtimeMax: "60", strict: true, families: "AF_UNIX", noNetwork: true, mdwe: true, memoryMax: "64M"},
	{name: classNetRead, runtimeMax: "60", strict: true, families: "AF_UNIX AF_NETLINK", noNetwork: false, mdwe: true, memoryMax: "64M"},
	// tailscale reaches the daemon's local socket and nothing else; the vendor's
	// program is named as the one other file it may execute.
	{name: classTailscale, runtimeMax: "60", strict: true, families: "AF_UNIX", noNetwork: true, mdwe: true, exec: tailscaleProgram, memoryMax: "64M"},
	// The two classes of Files differ in their time only: a download must not
	// stop browsing.
	{name: classFiles, runtimeMax: "20", reader: true, memoryMax: "64M"},
	{name: classTransfer, runtimeMax: "1800", reader: true, memoryMax: "64M"},
	// files-write writes below the roots (F3): it may change user and group and
	// read what it must, nothing else.
	{name: classFilesWrite, runtimeMax: "1800", reader: true, writer: true, memoryMax: "128M"},
	// hostname reaches the system bus and nothing else, runs the system's
	// program for the name, and writes the one line of /etc/hosts (ADR 0014
	// A9.3). It never sets the name itself: ProtectHostname=yes stays.
	{name: classHostname, runtimeMax: "60", strict: true, families: "AF_UNIX", noNetwork: true, mdwe: true, exec: hostnameProgram, write: hostsFile, memoryMax: "64M"},
	{name: classStorageRead, runtimeMax: "60", storage: true, memoryMax: "128M"},
	{name: classStorageHealth, runtimeMax: "60", storage: true, memoryMax: "64M"},
	// shares writes the mount unit of a network share and has systemd mount it.
	// It reaches private addresses only, to look the server up and to try it.
	{name: classShares, runtimeMax: "60", shares: true, memoryMax: "64M"},
	{name: classStorage, runtimeMax: "3600", storage: true, memoryMax: "256M"},
	// As packages, but the package mdadm has the system's start image built
	// anew, and what is built has to be what the system itself would build.
	{name: classStorageTools, runtimeMax: "3600", families: "AF_UNIX AF_INET AF_INET6 AF_NETLINK", memoryMax: "512M", startImage: true},
	// containers runs the engine's program as the engine's user (ADR 0019 A2),
	// with a vector of its own.
	{name: classContainers, runtimeMax: "60", memoryMax: "256M", containers: true},
	// containers-root reaches the socket of the root engine Docker, to read
	// and to steer what runs there; nothing is created or installed by it.
	// containers-sizes is containers a second time, to add up folders beside it.
	{name: classContainersSizes, runtimeMax: "60", memoryMax: "256M", containers: true},
	// containers-deploy is containers with time and room for a download.
	{name: classContainersDeploy, runtimeMax: "900", memoryMax: "512M", containers: true},
	// containers-own gets a description or a token from the service on a socket
	// and asks a registry; it creates no container (ADR 0023 D, E).
	{name: classContainersOwn, runtimeMax: "120", memoryMax: "256M", containers: true, stream: ownSocket},
	{name: classAccounts, runtimeMax: "60", accounts: true, memoryMax: "64M"},
	{name: classAccountKeys, runtimeMax: "60", accounts: true, memoryMax: "64M"},
	// apps-list reads the downloaded list and writes the accepted one (ADR 0023
	// A3). No network and no capability.
	{name: classAppsList, runtimeMax: "60", strict: true, families: "AF_UNIX", noNetwork: true, mdwe: true, write: stateDir + "/" + appsDir, memoryMax: "64M"},
	{name: classContainersRoot, runtimeMax: "60", strict: true, families: "AF_UNIX", noNetwork: true, exec: dockerProgram, memoryMax: "256M"},
	// backup reads what only root can read and encrypts it for the service
	// (ADR 0022 B-4). The data passes on the socket only.
	{name: classBackup, runtimeMax: "120", strict: true, families: "AF_UNIX", noNetwork: true, mdwe: true, stream: backupSocket, memoryMax: "192M"},
	// journal reads log lines and masks them (ADR 0027). No network and no
	// capability; the lines pass on the socket only.
	{name: classJournal, runtimeMax: "20", strict: true, families: "AF_UNIX", noNetwork: true, mdwe: true, exec: journalProgram, stream: journalSocket, memoryMax: "128M"},
	// os installs the updates of the operating system.
	{name: classOS, runtimeMax: "7200", host: true},
	// ssh starts and stops the SSH server over the system bus and writes the
	// one file of Oarfish; it reads the keys as the linked user (ADR 0028 W7).
	{name: classSSH, runtimeMax: "60", ssh: true, memoryMax: "64M"},
	// ssh-install is packages for the one package openssh-server, with the
	// folder the server wants for its own check.
	{name: classSSHInstall, runtimeMax: "3600", families: "AF_UNIX AF_INET AF_INET6 AF_NETLINK", memoryMax: "512M"},
	// network asks NetworkManager or networkd to change the DNS servers and
	// writes the drop-ins of networkd (ADR 0028 W3). network-revert is the same,
	// started by a timer.
	{name: classNetwork, runtimeMax: "60", network: true, memoryMax: "64M"},
	{name: classNetworkRevert, runtimeMax: "60", network: true, memoryMax: "64M"},
	// network-radio is the same, repeated by a timer: "Wi-Fi off with cable".
	{name: classNetworkRadio, runtimeMax: "60", network: true, memoryMax: "64M"},
}

func lookupClass(name string) (workerClass, bool) {
	for _, c := range workerTable {
		if c.name == name {
			return c, true
		}
	}
	return workerClass{}, false
}

// workerUnit is the unit name of a class.
func workerUnit(class string) string { return "oarfish-op-" + class + ".service" }

// workerArgv is the argument vector of systemd-run for a class (without the
// program name). The ADR's table in amendment A4 lists the same lines;
// TestWorkerArgvMatchesTheADR compares them.
func workerArgv(c workerClass) []string {
	if c.host {
		return hostArgv(c)
	}
	if c.reader {
		return readerArgv(c)
	}
	if c.storage {
		return storageArgv(c)
	}
	if c.containers {
		return containersArgv(c)
	}
	if c.shares {
		return sharesArgv(c)
	}
	if c.accounts {
		return accountsArgv(c)
	}
	if c.ssh {
		return sshArgv(c)
	}
	if c.network {
		return networkArgv(c)
	}
	a := []string{
		"--unit=" + workerUnit(c.name),
		"--collect",
		"--quiet",
		"--no-ask-password",
		"--service-type=exec",
	}
	p := func(kv string) { a = append(a, "--property="+kv) }
	p("User=root")
	p("Group=root")
	// The class of the packages installs from the distribution: its maintainer
	// scripts make users and folders and set set-user-id bits (uidmap).
	install := c.name == classPackages || c.name == classSSHInstall
	if c.startImage || install {
		p("UMask=0022")
	} else {
		p("UMask=0027")
	}
	p("NoNewPrivileges=yes")
	if install {
		p("CapabilityBoundingSet=CAP_CHOWN CAP_DAC_OVERRIDE CAP_FOWNER CAP_FSETID CAP_SETGID CAP_SETUID CAP_SETFCAP CAP_MAC_ADMIN")
	} else {
		p("CapabilityBoundingSet=")
	}
	p("AmbientCapabilities=")
	if c.strict {
		p("ProtectSystem=strict")
	}
	if c.startImage {
		p("ProtectHome=read-only")
		p("PrivateTmp=yes")
		p("DevicePolicy=closed")
		p("DeviceAllow=block-* r")
	} else {
		p("ProtectHome=yes")
		p("PrivateTmp=yes")
		p("PrivateDevices=yes")
	}
	if c.noNetwork {
		p("PrivateNetwork=yes")
	}
	if c.strict {
		p("ProtectKernelTunables=yes")
	}
	if !c.startImage {
		p("ProtectKernelModules=yes")
	}
	p("ProtectKernelLogs=yes")
	if c.strict {
		p("ProtectControlGroups=yes")
	}
	p("ProtectClock=yes")
	p("ProtectHostname=yes")
	p("RestrictNamespaces=yes")
	p("RestrictRealtime=yes")
	if !c.startImage && !install {
		p("RestrictSUIDSGID=yes")
	}
	p("LockPersonality=yes")
	if c.mdwe {
		p("MemoryDenyWriteExecute=yes")
	}
	p("RestrictAddressFamilies=" + c.families)
	if c.strict {
		p("IPAddressDeny=any")
	}
	p("SystemCallArchitectures=native")
	p("SystemCallFilter=@system-service")
	p("SystemCallErrorNumber=EPERM")
	p("ReadOnlyPaths=/run")
	if c.name == classSSHInstall {
		p("RuntimeDirectory=sshd") // sshd reads its configuration only where this is
		p("RuntimeDirectoryPreserve=yes")
	}
	p("ReadWritePaths=" + stateDir + "/" + resultsDirName)
	if c.write != "" {
		p("ReadWritePaths=" + c.write)
	}
	p("ExecPaths=" + workerProgram)
	if c.exec != "" {
		p("ExecPaths=" + c.exec)
	}
	if c.stream != "" {
		p("OpenFile=" + c.stream + ":" + filesSocketName)
	}
	p("Nice=10")
	p("IOSchedulingClass=idle")
	if c.startImage {
		p("TasksMax=256") // the scripts of the start image go wrong when they cannot fork
	} else {
		p("TasksMax=16")
	}
	p("MemoryMax=" + c.memoryMax)
	p("RuntimeMaxSec=" + c.runtimeMax)
	return append(a, "--", workerProgram, c.name)
}

// hostArgv is the vector of the class os. An update of the system runs the
// maintainer scripts of whatever it updates: they write anywhere, build the
// start image and restart services, and one that a sandbox stops leaves the
// system half configured. So the unit has no sandbox; what bounds it is that
// the request brings a plan id and a group only. It has no MemoryMax= either,
// because being killed in the middle of dpkg is the worse outcome.
func hostArgv(c workerClass) []string {
	a := []string{
		"--unit=" + workerUnit(c.name),
		"--collect",
		"--quiet",
		"--no-ask-password",
		"--service-type=exec",
	}
	for _, kv := range []string{"User=root", "Group=root", "UMask=0022", "Nice=10", "IOSchedulingClass=idle", "RuntimeMaxSec=" + c.runtimeMax} {
		a = append(a, "--property="+kv)
	}
	return append(a, "--", workerProgram, c.name)
}

// readerArgv is the vector of the two classes of Files. Its / is an empty
// folder, and what the worker needs is bound into it: the roots, read-only and
// each only where the device has it, its program, the requests, the results,
// and the list of its mounts. Its one capability reads without regard to the
// mode of a file, so open_by_handle_at, which opens by number and not by path,
// is taken out of the filter. Two lines of the other classes are missing on
// purpose: ProtectHome= would empty /home, and RestrictSUIDSGID= makes openat2
// fail, on which the walk rests (it guards writing, and nothing is writable
// here but the results).
func readerArgv(c workerClass) []string {
	a := []string{
		"--unit=" + workerUnit(c.name),
		"--collect",
		"--quiet",
		"--no-ask-password",
		"--service-type=exec",
	}
	p := func(kv string) { a = append(a, "--property="+kv) }
	results := stateDir + "/" + resultsDirName
	p("User=root")
	p("Group=root")
	p("UMask=0027")
	if c.writer {
		// Not NoNewPrivileges=: with the system call filter it takes the capability to
		// change the user away. The worker sets it itself after the change.
		p("CapabilityBoundingSet=CAP_DAC_READ_SEARCH CAP_SETUID CAP_SETGID")
	} else {
		p("NoNewPrivileges=yes")
		p("CapabilityBoundingSet=CAP_DAC_READ_SEARCH")
	}
	p("AmbientCapabilities=")
	p("RootDirectory=" + filesEmptyRoot)
	p("MountAPIVFS=no")
	p("ProtectSystem=strict")
	p("ReadWritePaths=" + results)
	for _, r := range filesRoots {
		if c.writer {
			p("BindPaths=-" + r.Path)
			p("ReadWritePaths=-" + r.Path)
		} else {
			p("BindReadOnlyPaths=-" + r.Path)
		}
	}
	p("BindReadOnlyPaths=" + workerProgram)
	p("BindReadOnlyPaths=" + stateDir + "/" + requestsDirName)
	p("BindPaths=" + results)
	p("ProtectProc=invisible")
	p("ProcSubset=pid")
	p("BindReadOnlyPaths=/proc/self/mountinfo")
	p("PrivateDevices=yes")
	p("DevicePolicy=closed")
	p("PrivateNetwork=yes")
	p("ProtectKernelTunables=yes")
	p("ProtectKernelModules=yes")
	p("ProtectKernelLogs=yes")
	p("ProtectControlGroups=yes")
	p("ProtectClock=yes")
	p("ProtectHostname=yes")
	p("RestrictNamespaces=yes")
	p("RestrictRealtime=yes")
	p("LockPersonality=yes")
	p("MemoryDenyWriteExecute=yes")
	p("RestrictAddressFamilies=AF_UNIX")
	p("IPAddressDeny=any")
	p("SystemCallArchitectures=native")
	p("SystemCallFilter=@system-service")
	p("SystemCallFilter=~open_by_handle_at")
	p("SystemCallErrorNumber=EPERM")
	p("NoExecPaths=/")
	p("ExecPaths=" + workerProgram)
	p("OpenFile=" + filesSocket + ":" + filesSocketName)
	p("Nice=10")
	p("IOSchedulingClass=idle")
	p("TasksMax=16")
	p("MemoryMax=" + c.memoryMax)
	p("RuntimeMaxSec=" + c.runtimeMax)
	return append(a, "--", workerProgram, c.name)
}

// storageArgv is the vector of the three classes of storage (ADR 0018 ST-7).
// storage-read has no capability and opens block devices to read, nothing else.
// storage-health asks the drives and needs the two capabilities the kernel
// wants for that. storage may write, but only to the chosen devices and to the
// folders of its units and mount points; systemd itself mounts and unmounts. It
// may make a device node, which mdadm does for a new array: the device rule
// allows that for the one number the broker names.
// Two lines of the other classes are missing on purpose: ProtectHome=yes would
// hide a drive mounted at /home from the look at the mount table, and
// ProtectKernelModules= hides the list of the kernel's file systems.
func storageArgv(c workerClass) []string {
	a := []string{
		"--unit=" + workerUnit(c.name),
		"--collect",
		"--quiet",
		"--no-ask-password",
		"--service-type=exec",
	}
	p := func(kv string) { a = append(a, "--property="+kv) }
	change := c.name == classStorage
	p("User=root")
	p("Group=root")
	p("UMask=0027")
	p("NoNewPrivileges=yes")
	switch c.name {
	case classStorageRead:
		p("CapabilityBoundingSet=")
	case classStorageHealth:
		p("CapabilityBoundingSet=CAP_SYS_ADMIN CAP_SYS_RAWIO")
	case classStorage:
		p("CapabilityBoundingSet=CAP_SYS_ADMIN CAP_CHOWN CAP_MKNOD")
	}
	p("AmbientCapabilities=")
	p("ProtectSystem=strict")
	p("ProtectHome=read-only")
	p("PrivateTmp=yes")
	p("DevicePolicy=closed")
	if !change {
		p("DeviceAllow=block-* r")
	}
	p("PrivateNetwork=yes")
	if !change {
		p("ProtectKernelTunables=yes") // mdadm makes an array through /sys
	}
	p("ProtectKernelLogs=yes")
	p("ProtectControlGroups=yes")
	p("ProtectClock=yes")
	p("ProtectHostname=yes")
	p("RestrictNamespaces=yes")
	p("RestrictRealtime=yes")
	p("RestrictSUIDSGID=yes")
	p("LockPersonality=yes")
	p("MemoryDenyWriteExecute=yes")
	p("RestrictAddressFamilies=AF_UNIX")
	p("IPAddressDeny=any")
	p("SystemCallArchitectures=native")
	p("SystemCallFilter=@system-service")
	p("SystemCallErrorNumber=EPERM")
	p("ReadOnlyPaths=/run")
	p("ReadWritePaths=" + stateDir + "/" + resultsDirName)
	if change {
		p("ReadWritePaths=/etc/systemd/system")
		p("ReadWritePaths=/mnt")
		p("ReadWritePaths=-/run/mdadm")
		p("RuntimeDirectory=mdadm") // where mdadm keeps udev away while it works
		p("RuntimeDirectoryPreserve=yes")
	}
	p("Nice=10")
	p("IOSchedulingClass=idle")
	p("TasksMax=16")
	p("MemoryMax=" + c.memoryMax)
	p("RuntimeMaxSec=" + c.runtimeMax)
	for _, d := range c.devices {
		p("DeviceAllow=" + d)
	}
	return append(a, "--", workerProgram, c.name)
}

// containersArgv is the vector of the class containers. The worker stays root to
// read its request and starts the engine as the engine's user; what protects
// the system is that user. The unit has no file system, system call or
// NoNewPrivileges restriction: rootless Podman keeps a process that holds the
// mount and user namespace of the first command for all later ones, so a
// restriction here would stay on the containers. newuidmap, set-user-id, needs
// the capabilities of the bounding set (device test: with fewer it cannot write
// the id map).
func containersArgv(c workerClass) []string {
	a := []string{
		"--unit=" + workerUnit(c.name),
		"--collect",
		"--quiet",
		"--no-ask-password",
		"--service-type=exec",
	}
	p := func(kv string) { a = append(a, "--property="+kv) }
	p("User=root")
	p("Group=root")
	p("UMask=0022")
	// A deploy gives the app's folders to the engine's user.
	bounding := "CAP_SETUID CAP_SETGID CAP_SYS_ADMIN CAP_DAC_OVERRIDE CAP_SYS_PTRACE"
	if c.name == classContainersDeploy || c.name == classContainersOwn {
		bounding += " CAP_CHOWN"
	}
	p("CapabilityBoundingSet=" + bounding)
	p("AmbientCapabilities=")
	p("SystemCallArchitectures=native")
	if c.stream != "" {
		p("OpenFile=" + c.stream + ":" + filesSocketName)
	}
	p("TasksMax=256")
	p("MemoryMax=" + c.memoryMax)
	p("RuntimeMaxSec=" + c.runtimeMax)
	return append(a, "--", workerProgram, c.name)
}

// sharesArgv is the vector of the class shares (ADR 0020). It has no
// capability: it writes a unit and a folder, and systemd mounts. Its network is
// the private address ranges, to look a server up and to try its port.
func sharesArgv(c workerClass) []string {
	a := []string{
		"--unit=" + workerUnit(c.name),
		"--collect",
		"--quiet",
		"--no-ask-password",
		"--service-type=exec",
	}
	p := func(kv string) { a = append(a, "--property="+kv) }
	p("User=root")
	p("Group=root")
	p("UMask=0027")
	p("NoNewPrivileges=yes")
	p("CapabilityBoundingSet=")
	p("AmbientCapabilities=")
	p("ProtectSystem=strict")
	p("ProtectHome=yes")
	p("PrivateTmp=yes")
	p("PrivateDevices=yes")
	p("ProtectKernelTunables=yes")
	p("ProtectKernelModules=yes")
	p("ProtectKernelLogs=yes")
	p("ProtectControlGroups=yes")
	p("ProtectClock=yes")
	p("ProtectHostname=yes")
	p("RestrictNamespaces=yes")
	p("RestrictRealtime=yes")
	p("RestrictSUIDSGID=yes")
	p("LockPersonality=yes")
	p("MemoryDenyWriteExecute=yes")
	p("RestrictAddressFamilies=AF_UNIX AF_INET AF_INET6 AF_NETLINK")
	p("IPAddressDeny=any")
	p("IPAddressAllow=" + privateRanges)
	p("SystemCallArchitectures=native")
	p("SystemCallFilter=@system-service")
	p("SystemCallErrorNumber=EPERM")
	p("ReadOnlyPaths=/run")
	p("ReadWritePaths=" + stateDir + "/" + resultsDirName)
	p("ReadWritePaths=/etc/systemd/system")
	p("ReadWritePaths=/mnt")
	p("TasksMax=16")
	p("MemoryMax=" + c.memoryMax)
	p("RuntimeMaxSec=" + c.runtimeMax)
	return append(a, "--", workerProgram, c.name)
}

// sshArgv is the vector of the class ssh (ADR 0028 W7). systemd starts, stops
// and enables the units itself, asked over the bus, so the class writes only
// the results and the folder of the drop-ins of sshd. It may become the linked
// user, to count that user's keys, and lacks NoNewPrivileges= for the reason of
// the class account-keys. /run/sshd is the folder sshd wants for its own check
// also while no server runs.
func sshArgv(c workerClass) []string {
	a := []string{
		"--unit=" + workerUnit(c.name),
		"--collect",
		"--quiet",
		"--no-ask-password",
		"--service-type=exec",
	}
	p := func(kv string) { a = append(a, "--property="+kv) }
	p("User=root")
	p("Group=root")
	p("UMask=0027")
	p("CapabilityBoundingSet=CAP_SETUID CAP_SETGID")
	p("AmbientCapabilities=")
	p("ProtectSystem=strict")
	p("PrivateTmp=yes")
	p("PrivateDevices=yes")
	p("PrivateNetwork=yes")
	p("ProtectKernelTunables=yes")
	p("ProtectKernelModules=yes")
	p("ProtectKernelLogs=yes")
	p("ProtectControlGroups=yes")
	p("ProtectClock=yes")
	p("ProtectHostname=yes")
	p("RestrictNamespaces=yes")
	p("RestrictRealtime=yes")
	p("LockPersonality=yes")
	p("MemoryDenyWriteExecute=yes")
	p("RestrictAddressFamilies=AF_UNIX AF_NETLINK")
	p("IPAddressDeny=any")
	p("SystemCallArchitectures=native")
	p("SystemCallFilter=@system-service")
	p("SystemCallErrorNumber=EPERM")
	p("RuntimeDirectory=sshd")
	p("RuntimeDirectoryPreserve=yes")
	p("ReadWritePaths=" + stateDir + "/" + resultsDirName)
	p("ReadWritePaths=-/etc/ssh/sshd_config.d")
	p("TasksMax=16")
	p("MemoryMax=" + c.memoryMax)
	p("RuntimeMaxSec=" + c.runtimeMax)
	return append(a, "--", workerProgram, c.name)
}

// networkArgv is the vector of the two classes of the network settings (ADR
// 0028 W3). The network managers do the work, asked over the bus; the class
// writes only the results and the drop-ins of networkd. It sees the network of
// the system, because it looks at its interfaces. network-revert is started by
// a timer of systemd after the time of the confirmation.
func networkArgv(c workerClass) []string {
	a := []string{
		"--unit=" + workerUnit(c.name),
		"--collect",
		"--quiet",
		"--no-ask-password",
		"--service-type=exec",
	}
	if c.name == classNetworkRevert {
		a = append(a, "--on-active="+strconv.Itoa(int(networkWindow/time.Second)), "--timer-property=AccuracySec=1s")
	}
	if c.name == classNetworkRadio {
		a = append(a, "--on-active="+radioEverySecs, "--on-unit-active="+radioEverySecs, "--timer-property=AccuracySec=1s")
	}
	p := func(kv string) { a = append(a, "--property="+kv) }
	p("User=root")
	p("Group=root")
	p("UMask=0027")
	p("NoNewPrivileges=yes")
	// networkctl sets a link down and up itself, over netlink ("Wi-Fi off
	// with cable" under networkd).
	p("CapabilityBoundingSet=CAP_NET_ADMIN")
	p("AmbientCapabilities=")
	p("ProtectSystem=strict")
	p("ProtectHome=yes")
	p("PrivateTmp=yes")
	p("PrivateDevices=yes")
	p("ProtectKernelTunables=yes")
	p("ProtectKernelModules=yes")
	p("ProtectKernelLogs=yes")
	p("ProtectControlGroups=yes")
	p("ProtectClock=yes")
	p("ProtectHostname=yes")
	p("RestrictNamespaces=yes")
	p("RestrictRealtime=yes")
	p("RestrictSUIDSGID=yes")
	p("LockPersonality=yes")
	p("MemoryDenyWriteExecute=yes")
	p("RestrictAddressFamilies=AF_UNIX AF_NETLINK")
	p("IPAddressDeny=any")
	p("SystemCallArchitectures=native")
	p("SystemCallFilter=@system-service")
	p("SystemCallErrorNumber=EPERM")
	p("ReadOnlyPaths=/run")
	p("ReadWritePaths=" + stateDir + "/" + resultsDirName)
	p("ReadWritePaths=-/run/systemd/network")
	p("ReadWritePaths=-/etc/systemd/network")
	p("ReadWritePaths=-/etc/netplan")
	p("ReadWritePaths=-/etc/NetworkManager/system-connections")
	p("TasksMax=16")
	p("MemoryMax=" + c.memoryMax)
	p("RuntimeMaxSec=" + c.runtimeMax)
	return append(a, "--", workerProgram, c.name)
}

// privateRanges are the addresses a share server may have (ADR 0020), and
// loopback for the resolver of the system.
const privateRanges = "10.0.0.0/8 172.16.0.0/12 192.168.0.0/16 100.64.0.0/10 169.254.0.0/16 fc00::/7 fe80::/10 127.0.0.0/8 ::1/128"

// deviceRule is the one form of a device of the class storage: a drive, a
// partition or an array with its access, or the number of a new array.
var deviceRule = regexp.MustCompile(`^--property=DeviceAllow=(/dev/(nvme[0-9]{1,4}n[0-9]{1,4}(p[0-9]{1,3})?|sd[a-z]{1,3}[0-9]{0,3}|mmcblk[0-9]{1,3}(p[0-9]{1,3})?|vd[a-z]{1,3}[0-9]{0,3}|md[0-9]{1,7}(p[0-9]{1,3})?) rw?|/dev/block/9:[0-9]{1,3} rwm)$`)

// allowedWorkerShape reports whether args is exactly the vector of one class;
// that of storage may name devices, and needs at least one. It is the last
// check before systemd-run starts.
func allowedWorkerShape(args []string) bool {
	for _, c := range workerTable {
		if c.name == classStorage {
			// The devices are the lines before the last three.
			from, to := len(workerArgv(c))-3, len(args)-3
			if to <= from || to-from > maxStorageDevices || slices.ContainsFunc(args[from:to], func(d string) bool { return !deviceRule.MatchString(d) }) {
				continue
			}
			args = slices.Concat(args[:from], args[to:])
		}
		if slices.Equal(args, workerArgv(c)) {
			return true
		}
	}
	return false
}

var errNotStartRun = errors.New("systemd-run could not be started")

// systemdRun runs the vector of a class. The error is errShape or
// errNotStartRun and never carries an operating-system text.
func (b *broker) systemdRun(c workerClass) (runResult, error) {
	args := workerArgv(c)
	if !allowedWorkerShape(args) {
		return runResult{}, errShape
	}
	run := b.o.runner
	if run == nil {
		run = runProgram
	}
	r, err := run(b.o.systemdRunPath, workerStartDeadline, slices.Clone(args))
	if err != nil {
		return runResult{}, errNotStartRun
	}
	return r, nil
}

// ---- the files ---------------------------------------------------------------

// workerResult is the strict form of a result (the members are fixed per
// operation). Code is the worker's own word: success or failed.
type workerResult struct {
	V                int    `json:"v"`
	CorrelationID    string `json:"correlation_id"`
	Op               string `json:"op"`
	Class            string `json:"class"`
	Code             string `json:"code"`
	CatalogueVersion int    `json:"catalogue_version"`
	WorkerVersion    string `json:"worker_version"`
	// host.probe only: the worker's refusal (a host_* code, or "none") and
	// the state of the object, after the change when it allows one, else as
	// it found it ("unknown" when a fact could not be read).
	Refusal   string `json:"refusal,omitempty"`
	HostState string `json:"host_state,omitempty"`
	// tailscale.status with refusal "none" only.
	Tailscale *tailscaleStatus `json:"-"`
	// tailscale.plan with refusal "none" only.
	Plan *packagePlan `json:"-"`
	// The operations of the class ssh with refusal "none" only.
	SSH *sshFacts `json:"-"`
	// network.state with refusal "none" only.
	Network *networkFacts `json:"-"`
	// files.roots only.
	Roots []string `json:"-"`
	// network.wifi only.
	Wifi *[]wifiNetwork `json:"-"`
	// storage.drives, storage.health, and a change that made a volume.
	Storage *storageList     `json:"-"`
	Health  *[]storageHealth `json:"-"`
	Made    *storageMade     `json:"-"`
	// containers.list only.
	Containers *containerList `json:"-"`
	// containers.sizes only.
	Sizes *[]containerSize `json:"-"`
	// containers.images only.
	Images *[]containerImage `json:"-"`
	// containers.inspect and containers.logs only.
	Details *containerview.Details `json:"-"`
	Log     *containerview.Log     `json:"-"`
	// The operations on the user of the hardware.
	Account *accountFacts `json:"-"`
	// publish.status and publish.setup only (ADR 0030 V7).
	Publish *publishState `json:"-"`
}

const (
	resultSuccess = "success"
	resultFailed  = "failed"
)

var errResult = errors.New("malformed result")

// resultKeys is the exact member set of the result of worker.probe;
// hostProbeKeys that of host.probe.
var (
	resultKeys       = []string{"v", "correlation_id", "op", "class", "code", "catalogue_version", "worker_version"}
	hostProbeKeys    = append(slices.Clone(resultKeys), "refusal", "host_state")
	refusalKeys      = append(slices.Clone(resultKeys), "refusal")
	statusResultKeys = append(slices.Clone(resultKeys), "refusal", "tailscale")
	planResultKeys   = append(slices.Clone(resultKeys), "refusal", "plan")
	rootsResultKeys  = append(slices.Clone(resultKeys), "refusal", "roots")
)

// decodeResult is the strict decoder of a result: at most maxFileBytes, one
// object with exactly the members of resultKeys (no other, none twice, none
// null), nothing after it, v the integer 1, and the correlation id, operation
// and class the ones of the request. Any other result is errResult.
func decodeResult(data []byte, cid, op, class string) (workerResult, error) {
	keys, limit := resultKeys, maxFileBytes
	switch op {
	case opHostProbe:
		keys = hostProbeKeys
	case opTailscaleUse, opTailscaleInstall, opTailscaleRemove, opTailscaleAdopt, opTailscalePurge, opEngineInstall, opEngineRemove, opMemorySwitch,
		opTailscaleLogin, opTailscaleUp, opTailscaleDown, opTailscaleLogout, opTailscaleShieldsDown, opTailscaleShieldsUp,
		opFilesList, opFilesView, opFilesRead, opHostnameSet, opHostnameRevert,
		opSharesAdd, opSharesRemove, opSharesMount, opSharesUnmount, opAppsListAccept, opOSRefresh, opOSApply, opOSRepair:
		keys = refusalKeys
	case opFilesRoots:
		keys = rootsResultKeys
	case opNetworkWifi:
		keys = append(slices.Clone(refusalKeys), "wifi")
	case opTailscalePlan, opEnginePlan:
		keys, limit = planResultKeys, maxStatusResultBytes
	case opTailscaleStatus:
		keys, limit = statusResultKeys, maxStatusResultBytes
	case opStorageDrives:
		keys, limit = append(slices.Clone(refusalKeys), "storage"), maxStorageResult
	case opStorageHealth:
		keys, limit = append(slices.Clone(refusalKeys), "health"), maxStatusResultBytes
	case opContainersList:
		keys, limit = append(slices.Clone(refusalKeys), "containers"), maxContainerList
	case opContainersSizes:
		keys, limit = append(slices.Clone(refusalKeys), "sizes"), maxContainerList
	case opContainersImages:
		keys, limit = append(slices.Clone(refusalKeys), "images"), maxContainerList
	case opContainersInspect:
		keys, limit = append(slices.Clone(refusalKeys), "details"), maxContainerList
	case opContainersLogs:
		keys, limit = append(slices.Clone(refusalKeys), "log"), maxLogResult
	case opContainersRecover, opContainersImageRemove, opContainersStart, opContainersStop, opContainersRestart, opContainersUse, opContainersDeploy, opContainersRemove, opContainersUpdate, opContainersUpdateBack, opContainersUpdateForget, opContainersRemoveData, opOwnCreate:
		keys = refusalKeys
	case opStorageUnmount, opStorageArrayAdd, opStorageArrayRemove, opStorageToolInstall, opStorageArrayCheck, opStorageArrayCheckStop:
		keys = refusalKeys
	case opAccountUsers, opAccountLink, opAccountCreate, opAccountKeys, opAccountKeyAdd, opAccountKeyRemove:
		keys, limit = append(slices.Clone(refusalKeys), "account"), maxAccountOut
	case opSSHInstall, opNetworkDNSSet, opNetworkConfirm, opNetworkRevert, opNetworkIPv4Set, opNetworkCable, opNetworkWifiAdd, opNetworkForget:
		keys = refusalKeys
	case opNetworkState:
		keys, limit = append(slices.Clone(refusalKeys), "network"), maxNetworkOut
	case opSSHState, opSSHEnable, opSSHDisable, opSSHPasswordSet:
		keys = append(slices.Clone(refusalKeys), "ssh")
	case opStorageMount, opStorageFormat, opStorageArrayCreate, opStorageArrayFormat:
		keys = append(slices.Clone(refusalKeys), "made")
	case opPublishStatus, opPublishSetup, opPublishSecond, opPublishSecondConfirm:
		keys, limit = append(slices.Clone(refusalKeys), "publish"), maxPublishOut
	case opPublishAdd, opPublishChange, opPublishRemove, opPublishOff, opPublishOn, opPublishUnlock, opPublishUpdate:
		keys = refusalKeys
	}
	if len(data) > limit {
		return workerResult{}, errResult
	}
	m, err := strictMembers(data, keys)
	if err != nil {
		return workerResult{}, errResult
	}
	// A status carries the member tailscale, a plan the member plan, exactly
	// when the worker refused nothing.
	want := len(keys)
	extra := map[string]string{opTailscaleStatus: "tailscale", opTailscalePlan: "plan", opEnginePlan: "plan", opContainersList: "containers", opContainersSizes: "sizes", opContainersImages: "images", opContainersInspect: "details", opContainersLogs: "log"}[op]
	if isAccountOp(op) {
		extra = "account"
	}
	if isSSHOp(op) && op != opSSHInstall {
		extra = "ssh"
	}
	if op == opNetworkState {
		extra = "network"
	}
	if op == opPublishStatus || op == opPublishSetup || op == opPublishSecond || op == opPublishSecondConfirm {
		extra = "publish"
	}
	if extra != "" && string(bytes.TrimSpace(m["refusal"])) != `"`+refusalNone+`"` {
		want--
		if _, has := m[extra]; has {
			return workerResult{}, errResult
		}
	}
	// made is there or not; the operation that needs it checks (keepMade).
	if _, has := m["made"]; !has && slices.Contains(keys, "made") {
		want--
	}
	if len(m) != want {
		return workerResult{}, errResult
	}
	var r workerResult
	if string(bytes.TrimSpace(m["v"])) != "1" {
		return workerResult{}, errResult
	}
	r.V = 1
	for _, f := range []struct {
		key string
		dst *string
	}{{"correlation_id", &r.CorrelationID}, {"op", &r.Op}, {"class", &r.Class}, {"code", &r.Code}, {"worker_version", &r.WorkerVersion}} {
		var s *string
		if json.Unmarshal(m[f.key], &s) != nil || s == nil {
			return workerResult{}, errResult
		}
		*f.dst = *s
	}
	n, err := strconv.Atoi(string(bytes.TrimSpace(m["catalogue_version"])))
	if err != nil || n < 1 || n > 1<<20 {
		return workerResult{}, errResult
	}
	r.CatalogueVersion = n
	if r.CorrelationID != cid || r.Op != op || r.Class != class ||
		(r.Code != resultSuccess && r.Code != resultFailed) || !validWorkerVersion(r.WorkerVersion) {
		return workerResult{}, errResult
	}
	if op == opHostProbe {
		for _, f := range []struct {
			key string
			dst *string
		}{{"refusal", &r.Refusal}, {"host_state", &r.HostState}} {
			var s *string
			if json.Unmarshal(m[f.key], &s) != nil || s == nil {
				return workerResult{}, errResult
			}
			*f.dst = *s
		}
		if r.Refusal != "none" && r.Refusal != string(codeAlreadyInState) && !slices.Contains(hostCodes, code(r.Refusal)) {
			return workerResult{}, errResult
		}
		if r.HostState != "unknown" && !slices.Contains(hostStates, hostState(r.HostState)) {
			return workerResult{}, errResult
		}
	}
	if isTailscaleOp(op) {
		var s *string
		if json.Unmarshal(m["refusal"], &s) != nil || s == nil {
			return workerResult{}, errResult
		}
		r.Refusal = *s
		allowed := statusRefusals
		switch {
		case op == opTailscaleUse:
			allowed = useRefusals
		case op == opTailscaleAdopt:
			allowed = adoptRefusals
		case isControlOp(op):
			allowed = controlRefusals
		}
		if r.Refusal != refusalNone && !slices.Contains(allowed, code(r.Refusal)) {
			return workerResult{}, errResult
		}
		if op == opTailscaleStatus && r.Refusal == refusalNone {
			st, err := decodeTailscaleStatus(m["tailscale"])
			if err != nil {
				return workerResult{}, errResult
			}
			r.Tailscale = &st
		}
	}
	if isPackageOp(op) {
		var s *string
		if json.Unmarshal(m["refusal"], &s) != nil || s == nil {
			return workerResult{}, errResult
		}
		r.Refusal = *s
		if r.Refusal != refusalNone && !slices.Contains(packageRefusals[op], code(r.Refusal)) {
			return workerResult{}, errResult
		}
		if isPlanOp(op) && r.Refusal == refusalNone {
			p, err := decodePlan(m["plan"], refOfOp(op))
			if err != nil {
				return workerResult{}, errResult
			}
			r.Plan = p
		}
	}
	if isHostnameOp(op) {
		var s *string
		if json.Unmarshal(m["refusal"], &s) != nil || s == nil || *s != refusalNone && !slices.Contains(hostnameRefusals, code(*s)) {
			return workerResult{}, errResult
		}
		r.Refusal = *s
	}
	if isOSOp(op) {
		var s *string
		if json.Unmarshal(m["refusal"], &s) != nil || s == nil || *s != refusalNone && !slices.Contains(osRefusals[op], code(*s)) {
			return workerResult{}, errResult
		}
		r.Refusal = *s
	}
	if op == opAppsListAccept {
		var s *string
		if json.Unmarshal(m["refusal"], &s) != nil || s == nil || *s != refusalNone && !slices.Contains(appListRefusals, code(*s)) {
			return workerResult{}, errResult
		}
		r.Refusal = *s
	}
	if op == opNetworkWifi {
		var list []wifiNetwork
		if string(bytes.TrimSpace(m["refusal"])) != `"`+refusalNone+`"` || json.Unmarshal(m["wifi"], &list) != nil || list == nil || len(list) > maxWifi ||
			slices.ContainsFunc(list, func(w wifiNetwork) bool { return !w.valid() }) {
			return workerResult{}, errResult
		}
		r.Refusal, r.Wifi = refusalNone, &list
	}
	if isShareOp(op) {
		var s *string
		if json.Unmarshal(m["refusal"], &s) != nil || s == nil || *s != refusalNone && !slices.Contains(shareRefusals, code(*s)) {
			return workerResult{}, errResult
		}
		r.Refusal = *s
	}
	if isAccountOp(op) {
		var s *string
		if json.Unmarshal(m["refusal"], &s) != nil || s == nil || *s != refusalNone && !slices.Contains(accountRefusals, code(*s)) {
			return workerResult{}, errResult
		}
		r.Refusal = *s
		if raw, has := m["account"]; has {
			if r.Account, err = decodeAccountFacts(op, raw); err != nil {
				return workerResult{}, errResult
			}
		}
	}
	if isSSHOp(op) {
		allowed := sshRefusals
		if op == opSSHInstall {
			allowed = sshInstallRefusals
		}
		var s *string
		if json.Unmarshal(m["refusal"], &s) != nil || s == nil || *s != refusalNone && !slices.Contains(allowed, code(*s)) {
			return workerResult{}, errResult
		}
		r.Refusal = *s
		if raw, has := m["ssh"]; has {
			if r.SSH, err = decodeSSHFacts(raw); err != nil {
				return workerResult{}, errResult
			}
		}
	}
	if isNetworkSettingsOp(op) {
		var s *string
		if json.Unmarshal(m["refusal"], &s) != nil || s == nil || *s != refusalNone && !slices.Contains(networkRefusals, code(*s)) {
			return workerResult{}, errResult
		}
		r.Refusal = *s
		if raw, has := m["network"]; has {
			if r.Network, err = decodeNetworkFacts(raw); err != nil {
				return workerResult{}, errResult
			}
		}
	}
	if isStorageOp(op) {
		allowed := storageRefusals
		if op == opStorageToolInstall {
			allowed = storageToolRefusals
		} else if !isStorageChange(op) {
			allowed = nil
		}
		var s *string
		if json.Unmarshal(m["refusal"], &s) != nil || s == nil || *s != refusalNone && !slices.Contains(allowed, code(*s)) {
			return workerResult{}, errResult
		}
		r.Refusal = *s
		var err error
		if raw, has := m["storage"]; has {
			r.Storage, err = decodeStorageList(raw)
		}
		if raw, has := m["health"]; has {
			r.Health, err = decodeStorageHealth(raw)
		}
		if raw, has := m["made"]; has {
			r.Made, err = decodeStorageMade(raw)
		}
		if err != nil {
			return workerResult{}, errResult
		}
	}
	if isContainersOp(op) {
		var s *string
		if json.Unmarshal(m["refusal"], &s) != nil || s == nil || *s != refusalNone && !slices.Contains(containersRefusals, code(*s)) &&
			!(isDeployOp(op) && slices.Contains(deployRefusals, code(*s))) {
			return workerResult{}, errResult
		}
		r.Refusal = *s
		if raw, has := m["containers"]; has {
			var l containerList
			if json.Unmarshal(raw, &l) != nil {
				return workerResult{}, errResult
			}
			r.Containers = &l
		}
		if raw, has := m["details"]; has {
			if json.Unmarshal(raw, &r.Details) != nil {
				return workerResult{}, errResult
			}
		}
		if raw, has := m["log"]; has {
			if json.Unmarshal(raw, &r.Log) != nil {
				return workerResult{}, errResult
			}
		}
		if raw, has := m["images"]; has {
			var l []containerImage
			if json.Unmarshal(raw, &l) != nil {
				return workerResult{}, errResult
			}
			r.Images = &l
		}
		if raw, has := m["sizes"]; has {
			var l []containerSize
			if json.Unmarshal(raw, &l) != nil {
				return workerResult{}, errResult
			}
			r.Sizes = &l
		}
	}
	if isPublishOp(op) {
		var s *string
		if json.Unmarshal(m["refusal"], &s) != nil || s == nil || *s != refusalNone && !slices.Contains(publishRefusals, code(*s)) {
			return workerResult{}, errResult
		}
		r.Refusal = *s
		if raw, has := m["publish"]; has {
			var st publishState
			if json.Unmarshal(raw, &st) != nil || !st.valid() {
				return workerResult{}, errResult
			}
			r.Publish = &st
		}
	}
	if isFilesOp(op) {
		var s *string
		if json.Unmarshal(m["refusal"], &s) != nil || s == nil || *s != refusalNone && !slices.Contains(filesRefusals[op], code(*s)) {
			return workerResult{}, errResult
		}
		r.Refusal = *s
		if op == opFilesRoots {
			if r.Roots, err = decodeRoots(m["roots"]); err != nil {
				return workerResult{}, errResult
			}
		}
	}
	return r, nil
}

// validWorkerVersion: 1 to 16 of lower case letters, digits, dots and hyphens.
func validWorkerVersion(s string) bool {
	if len(s) < 1 || len(s) > 16 {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '.' || c == '-') {
			return false
		}
	}
	return true
}

// strictMembers splits one JSON object into its members. It refuses a member
// that is not in allowed (also a known name in another letter case), a repeated
// member, and data after the object. Like requestMembers, for a result.
func strictMembers(data []byte, allowed []string) (map[string]json.RawMessage, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	if t, err := dec.Token(); err != nil || t != json.Delim('{') {
		return nil, errResult
	}
	m := map[string]json.RawMessage{}
	for dec.More() {
		t, err := dec.Token()
		key, ok := t.(string)
		if err != nil || !ok || !slices.Contains(allowed, key) {
			return nil, errResult
		}
		if _, dup := m[key]; dup {
			return nil, errResult
		}
		var v json.RawMessage
		if dec.Decode(&v) != nil || bytes.Equal(bytes.TrimSpace(v), []byte("null")) {
			return nil, errResult
		}
		m[key] = v
	}
	if t, err := dec.Token(); err != nil || t != json.Delim('}') {
		return nil, errResult
	}
	if _, err := dec.Token(); err != io.EOF {
		return nil, errResult
	}
	return m, nil
}

// workerRequest is the request file. The worker reads it; nothing in it is a
// command or a program, and the one path in it is relative to a root of Files.
type workerRequest struct {
	V             int    `json:"v"`
	Op            string `json:"op"`
	Class         string `json:"class"`
	CorrelationID string `json:"correlation_id"`
	// host.probe only: the action and preflight id of the request, and
	// whether the ledger holds the diagnostic object. The ledger is the
	// broker's own record; the host facts the worker reads itself.
	Action    string `json:"action,omitempty"`
	Preflight string `json:"preflight,omitempty"` // also tailscale.use, .install, .remove
	Managed   *bool  `json:"managed,omitempty"`   // also tailscale.login_start, .up, .down, .logout
	Plan      string `json:"plan,omitempty"`      // tailscale.install
	// Engine: the engine operations (ADR 0019 A1).
	Engine string `json:"engine,omitempty"`
	// Container: the containers steps.
	Container string `json:"container,omitempty"`
	// Lines: containers.logs.
	Lines int `json:"lines,omitempty"`
	// Image: containers.image_remove.
	Image string `json:"image,omitempty"`
	// Deploy: containers.deploy.
	Deploy  *deployChoice `json:"deploy,omitempty"`
	Shields string        `json:"shields,omitempty"` // tailscale.login_start, .up: the kept shield
	// The operations of files (ADR 0017 F-5).
	Root   string `json:"root,omitempty"`
	Path   string `json:"path,omitempty"`
	After  string `json:"after,omitempty"`
	Hidden bool   `json:"hidden,omitempty"`
	// The writing side of files (F3).
	Change *changeWork `json:"change,omitempty"`
	// system.hostname_set, .hostname_revert: the name to set (ADR 0014 A9).
	Name string `json:"name,omitempty"`
	// The changes of storage (ADR 0018 ST-4).
	Storage *storageWork `json:"storage,omitempty"`
	// The operations of network shares (ADR 0020), except shares.list.
	Share *shareEntry `json:"share,omitempty"`
	// The operations of files: the mounted shares the worker may enter.
	Shares []string `json:"shares,omitempty"`
	// The operations on the user of the hardware (ADR 0021).
	Account *accountWork `json:"account,omitempty"`
	// The operations on SSH access (ADR 0028 W7).
	SSH *sshWork `json:"ssh,omitempty"`
	// The operations on the network settings (ADR 0028 W3).
	Network *networkWork `json:"network,omitempty"`
	// Group: os.apply.
	Group string `json:"group,omitempty"`
	// Journal: journal.read (ADR 0027).
	Journal *journalWork `json:"journal,omitempty"`
	// Publish: the operations of publishing (ADR 0030 V7; PUB1). The
	// password of a setup is never a member here: the worker reads it from
	// the memory-backed file of the fixed rule (publishPWPath).
	Publish *publishWork `json:"publish,omitempty"`
}

// publishWork is what the broker tells the worker of the class
// containers-deploy about publishing. No port, address, path, image or
// configuration line travels in it (ADR 0030 V7).
type publishWork struct {
	Base   string `json:"base,omitempty"`
	User   string `json:"user,omitempty"`
	App    string `json:"app,omitempty"`
	Sub    string `json:"sub,omitempty"`
	Login  string `json:"login,omitempty"`
	Second bool   `json:"second,omitempty"`
}

func (b *broker) requestsDir() string { return filepath.Join(b.o.stateDir, requestsDirName) }
func (b *broker) resultsDir() string  { return filepath.Join(b.o.stateDir, resultsDirName) }

var errWorkerDirs = errors.New("worker folders not as required")

// ensureWorkerDirs makes the two folders when they are missing and checks the
// modes and owners every time (P-SPK1-3): requests root 0700, results root
// with the group of the service user and mode 2750. The broker has an empty
// capability set, so it can set the group only when it is allowed to; the
// installer makes the results folder (ADR 0014 A4), and a folder that is not
// as required is an error.
func (b *broker) ensureWorkerDirs() error {
	serviceGID, err := b.o.lookupGID(serviceUser)
	if err != nil {
		return errWorkerDirs
	}
	for _, d := range []struct {
		path string
		mode os.FileMode
		gid  uint32
	}{{b.requestsDir(), requestsDirMode, b.o.rootGID}, {b.resultsDir(), resultsDirMode, serviceGID},
		// The accepted app list (ADR 0023): a missing path would fail its unit.
		{filepath.Join(b.o.stateDir, appsDir), requestsDirMode, b.o.rootGID}} {
		if _, err := os.Lstat(d.path); errors.Is(err, os.ErrNotExist) {
			if err := os.Mkdir(d.path, 0o700); err != nil {
				return errWorkerDirs
			}
			if err := os.Lchown(d.path, int(b.o.rootUID), int(d.gid)); err != nil {
				os.Remove(d.path)
				return errWorkerDirs
			}
			if err := os.Chmod(d.path, d.mode); err != nil {
				os.Remove(d.path)
				return errWorkerDirs
			}
		}
		fi, err := os.Lstat(d.path)
		if err != nil || !fi.IsDir() || fi.Mode()&(os.ModePerm|os.ModeSetgid|os.ModeSetuid|os.ModeSticky) != d.mode {
			return errWorkerDirs
		}
		st, ok := fi.Sys().(*syscall.Stat_t)
		if !ok || st.Uid != b.o.rootUID || st.Gid != d.gid {
			return errWorkerDirs
		}
	}
	return nil
}

// writeRequest writes requests/<cid>.json atomically: a temporary file made
// with O_EXCL and mode 0600, written and synced, renamed into place, and the
// folder synced. A request or a result with that correlation id that exists
// already makes it errExists: a correlation id is used once.
func (b *broker) writeRequest(wr workerRequest) error {
	cid := wr.CorrelationID
	final := filepath.Join(b.requestsDir(), cid+".json")
	if exists(final) || exists(filepath.Join(b.resultsDir(), cid+".json")) {
		return errExists
	}
	wr.V = 1
	// Without the escapes for markup: a path of the longest form has to fit
	// into maxFileBytes, and "<" would take six bytes.
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(wr); err != nil {
		return err
	}
	data := buf.Bytes()
	tmp := filepath.Join(b.requestsDir(), "."+cid+".tmp")
	f, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	_, werr := f.Write(data)
	serr := f.Sync()
	cerr := f.Close()
	if err := errors.Join(werr, serr, cerr); err != nil {
		os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, final); err != nil {
		os.Remove(tmp)
		return err
	}
	return syncDir(b.requestsDir())
}

var errExists = errors.New("correlation id used")

func exists(path string) bool {
	_, err := os.Lstat(path)
	return err == nil
}

func syncDir(path string) error {
	d, err := os.Open(path)
	if err != nil {
		return err
	}
	defer d.Close()
	return d.Sync()
}

// readResult reads results/<cid>.json: a regular file of at most maxFileBytes,
// opened without following a link. found is false when there is no file;
// errResult says the file is there but is not acceptable (not regular, a link,
// too large, unreadable).
func (b *broker) readResult(cid string) (data []byte, found bool, err error) {
	// The largest result of all operations; decodeResult applies the bound
	// of its operation.
	const most = maxStorageResult
	path := filepath.Join(b.resultsDir(), cid+".json")
	fi, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, false, nil
	}
	if err != nil || !fi.Mode().IsRegular() || fi.Size() > most {
		return nil, true, errResult
	}
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, true, errResult
	}
	defer f.Close()
	data, err = io.ReadAll(io.LimitReader(f, most+1))
	if err != nil || len(data) > most {
		return nil, true, errResult
	}
	return data, true, nil
}

// pruneFiles removes what is older than retainAge and then the oldest entries
// beyond retainCount, in both folders. Only names of the forms the broker and
// the worker make are touched; nothing else in the folders is.
func (b *broker) pruneFiles() {
	now := b.now()
	// A network change that waits needs its files for the way back.
	waiting := ""
	if c := b.readChange(); c != nil {
		waiting = c.CID + ".json"
	}
	for _, dir := range []string{b.requestsDir(), b.resultsDir()} {
		ents, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		type entry struct {
			name string
			mod  time.Time
		}
		var keep []entry
		for _, e := range ents {
			if !managedName(e.Name()) || e.Name() == waiting {
				continue
			}
			fi, err := e.Info()
			if err != nil || !fi.Mode().IsRegular() {
				continue
			}
			if now.Sub(fi.ModTime()) > retainAge {
				os.Remove(filepath.Join(dir, e.Name()))
				continue
			}
			keep = append(keep, entry{e.Name(), fi.ModTime()})
		}
		sort.Slice(keep, func(i, j int) bool {
			if !keep[i].mod.Equal(keep[j].mod) {
				return keep[i].mod.After(keep[j].mod)
			}
			return keep[i].name > keep[j].name
		})
		for i := retainCount; i < len(keep); i++ {
			os.Remove(filepath.Join(dir, keep[i].name))
		}
	}
}

// managedName is <cid>.json, <cid>.phase or a temporary name .<cid>.tmp.
func managedName(n string) bool {
	switch {
	case len(n) == cidLength+6 && n[cidLength:] == ".phase":
		return validCorrelationID(n[:cidLength])
	case len(n) == cidLength+5 && n[cidLength:] == ".json":
		return validCorrelationID(n[:cidLength])
	case len(n) == cidLength+5 && n[0] == '.' && n[cidLength+1:] == ".tmp":
		return validCorrelationID(n[1 : cidLength+1])
	}
	return false
}

// ---- the operation -------------------------------------------------------------

// unitRunning reads the state of a worker unit. ok is false when the read
// failed in any way.
func (b *broker) unitRunning(unit string) (running, ok bool) {
	raw, c := b.showRaw(unit)
	if c != "" {
		return false, false
	}
	switch raw["ActiveState"] {
	case "active", "activating", "reloading", "deactivating", "refreshing":
		return true, true
	case "inactive", "failed", "maintenance":
		return false, true
	}
	return false, false
}

// takeClass and releaseClass are the in-process half of "one worker per
// class": the broker's own requests. The other half is the unit itself, whose
// state is read before a start, because a worker outlives the broker.
func (b *broker) takeClass(class string) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.classes[class] {
		return false
	}
	if b.classes == nil {
		b.classes = map[string]bool{}
	}
	b.classes[class] = true
	return true
}

func (b *broker) releaseClass(class string) {
	b.mu.Lock()
	delete(b.classes, class)
	b.mu.Unlock()
}

// workerOp runs an operation of the catalogue that a worker carries: policy,
// then the class slot, the folders, the state of the unit, the request file,
// the start, and the wait for the result. A refusal before the start is one
// line of the record; a start is a line "started" and its end a line with the
// code (S10). No request body and no output of the worker is recorded.
func (b *broker) workerOp(c Caller, req request) answer {
	if ok, refusal := b.policy.Allow(c, Operation(req.Op), ""); !ok {
		return answer{Code: refusal}
	}
	op, ok := lookupOp(req.Op)
	if !ok {
		return answer{Code: codeOperationUnknown}
	}
	class, ok := lookupClass(op.Class)
	if !ok {
		return answer{Code: codeInternal}
	}
	target := "worker/" + class.name
	refuse := func(code code) answer {
		b.recordWorker(req, target, code)
		return answer{Code: code}
	}
	// The probe needs no grant, and each one writes lines and a file and starts
	// a root unit: its rate is bounded before anything else happens.
	if ok, wait := b.takeProbeSlot(); !ok {
		b.recordWorker(req, target, codeRateLimited)
		return answer{Code: codeRateLimited, RetryAfterS: wait}
	}
	if !b.takeClass(class.name) {
		return refuse(codeBusy)
	}
	defer b.releaseClass(class.name)
	if err := b.ensureWorkerDirs(); err != nil {
		return refuse(codeInternal)
	}
	b.pruneFiles()
	unit := workerUnit(class.name)
	if running, ok := b.unitRunning(unit); !ok {
		return refuse(codeInternal)
	} else if running {
		return refuse(codeBusy)
	}
	wr := workerRequest{Op: req.Op, Class: class.name, CorrelationID: req.CorrelationID}
	managed := false
	if req.Op == opHostProbe {
		// The ledger stays locked from this read until the change is written,
		// so the worker decides on the ledger that the change is made to.
		b.ledgerMu.Lock()
		defer b.ledgerMu.Unlock()
		entries, err := b.readLedger()
		if err != nil {
			return refuse(codeHostUnknown) // unknown is not absent (H4 rule 4)
		}
		managed = slices.ContainsFunc(entries, func(e ledgerEntry) bool { return e.Kind == diagnosticKind && e.Ref == diagnosticRef })
		wr.Action, wr.Preflight, wr.Managed = req.Action, req.Preflight, &managed
	}
	switch err := b.writeRequest(wr); {
	case errors.Is(err, errExists):
		return refuse(codeBadRequest)
	case err != nil:
		return refuse(codeInternal)
	}
	r, err := b.systemdRun(class)
	if err != nil || r.TimedOut || r.Exit != 0 {
		b.removeRequest(req.CorrelationID)
		return refuse(codeInternal)
	}
	b.recordWorkerStart(req, target)
	a := b.awaitResult(req, class, unit)
	if req.Op == opHostProbe && a.Code == codeSuccess {
		a = b.applyHostProbe(req, managed, a.HostState)
	}
	b.recordWorker(req, target, a.Code)
	return a
}

// awaitResult waits for the result of the worker of this request and turns it
// into the answer. The result file is the only record of a worker's end (X4):
// when the unit has ended and there is no file, the code is
// ended_without_result; the unit's Result= is never read.
func (b *broker) awaitResult(req request, class workerClass, unit string) answer {
	res, refusal := b.awaitWorker(req, class, unit)
	if refusal != "" {
		return answer{Code: refusal}
	}
	a := answer{Code: codeSuccess}
	switch {
	case req.Op == opHostProbe:
		a.HostState = res.HostState
	case isTailscaleOp(req.Op):
		a.Tailscale = res.Tailscale
	case req.Op == opFilesRoots:
		a.Roots = &res.Roots
	case !isHostnameOp(req.Op):
		a.Class, a.CatalogueVersion, a.WorkerVersion = res.Class, res.CatalogueVersion, res.WorkerVersion
	}
	if res.Refusal != "" && res.Refusal != refusalNone && req.Op != opFilesRoots {
		return answer{Code: code(res.Refusal), HostState: a.HostState}
	}
	return a
}

// awaitWorker waits for the result and decodes it; refusal is the code when
// there is none that counts.
func (b *broker) awaitWorker(req request, class workerClass, unit string) (res workerResult, refusal code) {
	wait := b.o.probeWait
	if isControlOp(req.Op) || isHostnameOp(req.Op) || isStorageOp(req.Op) || isContainersOp(req.Op) || isShareOp(req.Op) || isAccountOp(req.Op) || isSSHOp(req.Op) || isNetworkSettingsOp(req.Op) || req.Op == opAppsListAccept {
		wait = b.o.controlWait
	}
	if isPublishOp(req.Op) {
		// The followed publish operations never wait here (PUB2): they run
		// detached and op.status follows them. The rest waits below the
		// core's deadline of one request.
		wait = b.o.controlWait
	}
	deadline := time.Now().Add(wait)
	for {
		data, found, err := b.readResult(req.CorrelationID)
		if !found {
			if running, ok := b.unitRunning(unit); ok && !running {
				// The worker may have written between the two reads.
				data, found, err = b.readResult(req.CorrelationID)
				if !found {
					return workerResult{}, codeEndedWithoutResult
				}
			}
		}
		if found {
			if err != nil {
				return workerResult{}, codeResultInvalid
			}
			res, err := decodeResult(data, req.CorrelationID, req.Op, class.name)
			if err != nil {
				return workerResult{}, codeResultInvalid
			}
			if res.Code != resultSuccess {
				return workerResult{}, codeJobFailed
			}
			return res, ""
		}
		if !time.Now().Before(deadline) {
			return workerResult{}, codeTimeout
		}
		time.Sleep(b.o.pollEvery)
	}
}

// recordWorkerStart and recordWorker write the lines of S10 for a worker:
// time, operation, class (in the target), result, correlation id. The grant
// tag is "-" because worker.probe needs no grant. Everything after a probe slot
// is bounded by the window and keeps its line; the refusals of the full window
// are counted for a summary.
func (b *broker) recordWorkerStart(req request, target string) {
	b.recordFailed(req, b.rec.add(req.Op, target, "-", "started", req.CorrelationID, "-"))
}

func (b *broker) recordWorker(req request, target string, c code) {
	if c == codeRateLimited {
		b.recordFailed(req, b.rec.reject(req.Op, target, "-", c))
		return
	}
	b.recordFailed(req, b.rec.add(req.Op, target, "-", c, req.CorrelationID, "-"))
}

// removeResult removes a result that holds what must not stay on the card.
func (b *broker) removeResult(cid string) {
	os.Remove(filepath.Join(b.resultsDir(), cid+".json"))
}

// emptyRequest takes the content out of the request of a worker that has ended:
// it may hold a password. The file stays, so that its id is not used again.
func (b *broker) emptyRequest(cid string) {
	if err := os.Truncate(filepath.Join(b.requestsDir(), cid+".json"), 0); err != nil && !errors.Is(err, os.ErrNotExist) {
		b.j.line("cid=" + cid + " request=not_emptied")
	}
}

// removeRequest takes back the request of a worker that was not started.
func (b *broker) removeRequest(cid string) {
	os.Remove(filepath.Join(b.requestsDir(), cid+".json"))
}
