package main

// The hook for the capability check (ADR 0011 B7, as amended by G8.2). The
// peer is the core: its uid comes from SO_PEERCRED and nothing else. Since
// G8.2 a request made for a plugin names it in the member plugin (ADR 0015
// P4), and Caller.Plugin is filled from that member, never from a peer uid: a
// plugin never reaches the broker's socket. The check of P4 itself is
// checkForPlugin (plugins.go); it runs after this policy and before any unit
// lookup.

// Caller is who connected, as the broker determined it from SO_PEERCRED, and
// the plugin the request names ("" for the core's own request).
type Caller struct {
	UID    uint32
	Plugin string
}

// Operation is one operation of the allowlist that needs a policy decision.
// status needs none (B2: peer only).
type Operation string

// Policy decides whether a caller may run an operation. unit is "" for the
// power operations; for a service operation it is the requested name before
// any check of B3.
type Policy interface {
	Allow(c Caller, op Operation, unit string) (ok bool, refusal code)
}

// corePolicy allows every operation of the allowlist for the core caller and
// nothing for any other caller. No other caller passes the peer check, so its
// refusal is not reachable through the socket; it answers internal. A request
// that names a plugin is allowed only for an operation that may carry the
// member (the decoder already refuses the member elsewhere); what the plugin
// may do is checkForPlugin's question.
type corePolicy struct{ coreUID uint32 }

func newCorePolicy(coreUID uint32) Policy { return corePolicy{coreUID: coreUID} }

func (p corePolicy) Allow(c Caller, op Operation, _ string) (bool, code) {
	if c.UID != p.coreUID {
		return false, codeInternal
	}
	if c.Plugin != "" && !optionalPlugin[string(op)] && !isPluginOp(string(op)) && !isTailscaleOp(string(op)) && !isPackageOp(string(op)) && !isContainersOp(string(op)) && !isPublishOp(string(op)) {
		return false, codeInternal
	}
	switch op {
	case opServiceStart, opServiceStop, opServiceRestart, opSystemReboot, opSystemPoweroff,
		opAdminEnroll, opAdminOpen, opAdminClose, opAdminCloseAll, opAdminChange, opWorkerProbe,
		opHostProbe, opHostLedger,
		opPluginList, opPluginInstall, opPluginGrant, opPluginRevoke, opPluginActivate, opPluginDeactivate,
		opPluginRemove, opPluginPurge, opPluginRun, opPluginStop, opPluginStopAll,
		opTailscaleStatus, opTailscaleUse, opTailscaleLogin, opTailscaleUp, opTailscaleDown, opTailscaleLogout, opTailscalePlan, opTailscaleInstall, opTailscaleRemove, opTailscaleAdopt, opTailscalePurge, opTailscaleShieldsDown, opTailscaleShieldsUp, opOperationStatus,
		opFilesRoots, opFilesList, opFilesView, opFilesRead, opJournalRead, opNetworkWifi, opBackupCreate,
		opFilesMkdir, opFilesRename, opFilesMove, opFilesCopy, opFilesDelete, opFilesCount,
		opFilesTrashList, opFilesRestore, opFilesTrashEmpty, opFilesUpload,
		opFilesSave, opFilesSymlink, opFilesChmod, opFilesPack, opFilesUnpack,
		opHostnameSet, opHostnameRevert, opHostnameConfirm,
		opNetworkState, opNetworkDNSSet, opNetworkConfirm, opNetworkRevert, opNetworkIPv4Set, opNetworkCable, opNetworkWifiAdd, opNetworkForget,
		opSSHState, opSSHInstall, opSSHEnable, opSSHDisable, opSSHPasswordSet,
		opStorageDrives, opStorageHealth, opStorageMount, opStorageUnmount, opStorageFormat, opStorageArrayCreate, opStorageArrayAdd, opStorageArrayRemove, opStorageToolInstall,
		opStorageArrayFormat, opStorageArrayCheck, opStorageArrayCheckStop,
		opSharesList, opSharesAdd, opSharesRemove, opSharesMount, opSharesUnmount,
		opAccountLinked, opAccountUsers, opAccountLink, opAccountCreate, opAccountUnlink, opAccountKeys, opAccountKeyAdd, opAccountKeyRemove,
		opEnginePlan, opEngineInstall, opEngineRemove, opMemorySwitch,
		opAppsListAccept, opContainersInspect, opContainersLogs, opContainersRecover, opContainersList, opContainersSizes, opContainersImages, opContainersImageRemove, opContainersStart, opContainersStop, opContainersRestart, opContainersUse, opContainersDeploy, opContainersRemove, opContainersUpdate, opContainersUpdateBack, opContainersUpdateForget, opContainersRemoveData,
		opOwnFolders, opOwnPlan, opOwnCreate, opRegistryList, opRegistrySet, opRegistryRemove,
		opOSState, opOSRefresh, opOSApply, opOSRepair,
		opPublishStatus, opPublishSetup, opPublishAdd, opPublishChange, opPublishRemove, opPublishOff, opPublishOn, opPublishUnlock, opPublishUpdate, opPublishSecond, opPublishSecondConfirm:
		return true, ""
	}
	return false, codeInternal
}
