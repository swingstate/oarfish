package main

import (
	"bytes"
	"encoding/json"
	"strings"
)

// The catalogue (ADR 0014 S2). An operation is code: a name, a version, a
// class, a risk level and the proof it needs. No file, plugin or request can
// add one. catalogue.json in the component set is the readable form of this
// table; TestCatalogueFileEqualsCode keeps the two equal.
//
// The version of the catalogue is raised by hand with every change of the
// table. The worker program has its own constant of the same number and
// answers it in the probe, so a set whose broker and worker disagree shows.
const catalogueVersion = 39

// The classes of workers (S1). One worker per class runs at a time.
const (
	classPackages = "packages"
	classHostRead = "hostread"
	classNetRead  = "netread"
	// classTailscale talks to the daemon of the plugin Tailscale through the
	// vendor's program (ADR 0016 T2). No network.
	classTailscale = "tailscale"
)

// classBroker is the class of an operation the broker does itself, without a
// worker (ADR 0014 S4, the column "Class").
const classBroker = "broker"

// workerClasses is the closed list of classes, in the order of the ADR.
var workerClasses = []string{classPackages, classHostRead, classNetRead, classTailscale, classFiles, classTransfer, classFilesWrite, classHostname,
	classStorageRead, classStorageHealth, classStorage, classStorageTools, classShares, classContainers, classContainersRoot, classContainersDeploy, classContainersOwn, classContainersSizes, classAccounts, classAccountKeys, classBackup, classJournal, classAppsList, classOS, classSSH, classSSHInstall, classNetwork, classNetworkRevert, classNetworkRadio}

// The risk levels and proofs of S2, S3 and S4 as far as the catalogue uses
// them. L reads, M changes something that can be undone, H is close to root.
const (
	riskLow       = "L"
	riskMedium    = "M"
	riskHigh      = "H"
	proofSession  = "session"      // a signed-in session, no administration mode (level State)
	proofAdmin    = "admin"        // the administration mode: the request carries a grant (level Change)
	proofCore     = "core"         // the core itself, no person's proof (ADR 0015 P4: plugin.run, .stop, .stop_all)
	opWorkerProbe = "worker.probe" // the diagnostic operation of TR1b-2
	probeVersion  = 1              // the version of worker.probe
)

// catalogueOp is one operation of the catalogue.
type catalogueOp struct {
	Name    string `json:"name"`
	Version int    `json:"version"`
	Class   string `json:"class"`
	Risk    string `json:"risk"`
	Proof   string `json:"proof"`
}

// catalogue is the table. worker.probe is a diagnostic: it returns the
// catalogue version, the worker's version and its class, and exists so that
// the path through the broker, systemd-run and a worker can be exercised on
// a device. It changes nothing.
//
// G8.2 adds the operations of the plugin system and the host ledger (ADR 0015
// P4, P6, P10). host.probe is a diagnostic of the preflight: it claims and
// releases the diagnostic object of the ledger and changes nothing else.
var catalogue = []catalogueOp{
	{Name: opWorkerProbe, Version: probeVersion, Class: classHostRead, Risk: riskLow, Proof: proofSession},
	{Name: opHostProbe, Version: 1, Class: classHostRead, Risk: riskLow, Proof: proofSession},
	{Name: opHostLedger, Version: 1, Class: classBroker, Risk: riskLow, Proof: proofSession},
	{Name: opPluginList, Version: 1, Class: classBroker, Risk: riskLow, Proof: proofSession},
	{Name: opPluginInstall, Version: 1, Class: classBroker, Risk: riskHigh, Proof: proofAdmin},
	{Name: opPluginGrant, Version: 1, Class: classBroker, Risk: riskHigh, Proof: proofAdmin},
	{Name: opPluginRevoke, Version: 1, Class: classBroker, Risk: riskMedium, Proof: proofAdmin},
	{Name: opPluginActivate, Version: 1, Class: classBroker, Risk: riskMedium, Proof: proofAdmin},
	{Name: opPluginDeactivate, Version: 1, Class: classBroker, Risk: riskMedium, Proof: proofAdmin},
	{Name: opPluginRemove, Version: 1, Class: classBroker, Risk: riskMedium, Proof: proofAdmin},
	{Name: opPluginPurge, Version: 1, Class: classBroker, Risk: riskMedium, Proof: proofAdmin},
	{Name: opPluginRun, Version: 1, Class: classBroker, Risk: riskMedium, Proof: proofCore},
	{Name: opPluginStop, Version: 1, Class: classBroker, Risk: riskLow, Proof: proofCore},
	{Name: opPluginStopAll, Version: 1, Class: classBroker, Risk: riskLow, Proof: proofCore},
	{Name: opTailscaleStatus, Version: 1, Class: classTailscale, Risk: riskLow, Proof: proofSession},
	{Name: opTailscaleUse, Version: 1, Class: classTailscale, Risk: riskMedium, Proof: proofAdmin},
	{Name: opTailscalePlan, Version: 1, Class: classPackages, Risk: riskMedium, Proof: proofAdmin},
	{Name: opTailscaleInstall, Version: 1, Class: classPackages, Risk: riskHigh, Proof: proofAdmin},
	{Name: opTailscaleRemove, Version: 1, Class: classPackages, Risk: riskHigh, Proof: proofAdmin},
	{Name: opOperationStatus, Version: 1, Class: classBroker, Risk: riskLow, Proof: proofSession},
	{Name: opTailscaleLogin, Version: 1, Class: classTailscale, Risk: riskHigh, Proof: proofAdmin},
	{Name: opTailscaleUp, Version: 1, Class: classTailscale, Risk: riskMedium, Proof: proofAdmin},
	{Name: opTailscaleDown, Version: 1, Class: classTailscale, Risk: riskMedium, Proof: proofAdmin},
	{Name: opTailscaleLogout, Version: 1, Class: classTailscale, Risk: riskMedium, Proof: proofAdmin},
	{Name: opTailscaleAdopt, Version: 1, Class: classTailscale, Risk: riskHigh, Proof: proofAdmin},
	{Name: opTailscalePurge, Version: 1, Class: classPackages, Risk: riskHigh, Proof: proofAdmin},
	{Name: opTailscaleShieldsDown, Version: 1, Class: classTailscale, Risk: riskHigh, Proof: proofAdmin},
	{Name: opTailscaleShieldsUp, Version: 1, Class: classTailscale, Risk: riskLow, Proof: proofCore},
	{Name: opFilesRoots, Version: 1, Class: classFiles, Risk: riskLow, Proof: proofSession},
	{Name: opFilesList, Version: 1, Class: classFiles, Risk: riskLow, Proof: proofSession},
	{Name: opFilesView, Version: 1, Class: classFiles, Risk: riskLow, Proof: proofSession},
	{Name: opFilesRead, Version: 1, Class: classTransfer, Risk: riskLow, Proof: proofSession},
	{Name: opFilesMkdir, Version: 1, Class: classFilesWrite, Risk: riskMedium, Proof: proofAdmin},
	{Name: opFilesRename, Version: 1, Class: classFilesWrite, Risk: riskMedium, Proof: proofAdmin},
	{Name: opFilesMove, Version: 1, Class: classFilesWrite, Risk: riskMedium, Proof: proofAdmin},
	{Name: opFilesCopy, Version: 1, Class: classFilesWrite, Risk: riskMedium, Proof: proofAdmin},
	{Name: opFilesDelete, Version: 1, Class: classFilesWrite, Risk: riskHigh, Proof: proofAdmin},
	{Name: opFilesCount, Version: 1, Class: classFilesWrite, Risk: riskLow, Proof: proofSession},
	{Name: opFilesTrashList, Version: 1, Class: classFilesWrite, Risk: riskLow, Proof: proofAdmin},
	{Name: opFilesRestore, Version: 1, Class: classFilesWrite, Risk: riskMedium, Proof: proofAdmin},
	{Name: opFilesTrashEmpty, Version: 1, Class: classFilesWrite, Risk: riskHigh, Proof: proofAdmin},
	{Name: opFilesUpload, Version: 1, Class: classFilesWrite, Risk: riskMedium, Proof: proofAdmin},
	{Name: opFilesSave, Version: 1, Class: classFilesWrite, Risk: riskMedium, Proof: proofAdmin},
	{Name: opFilesSymlink, Version: 1, Class: classFilesWrite, Risk: riskMedium, Proof: proofAdmin},
	{Name: opFilesChmod, Version: 1, Class: classFilesWrite, Risk: riskMedium, Proof: proofAdmin},
	{Name: opFilesPack, Version: 1, Class: classFilesWrite, Risk: riskMedium, Proof: proofAdmin},
	{Name: opFilesUnpack, Version: 1, Class: classFilesWrite, Risk: riskMedium, Proof: proofAdmin},
	{Name: opHostnameSet, Version: 1, Class: classHostname, Risk: riskHigh, Proof: proofAdmin},
	{Name: opHostnameRevert, Version: 1, Class: classHostname, Risk: riskMedium, Proof: proofCore},
	{Name: opHostnameConfirm, Version: 1, Class: classBroker, Risk: riskLow, Proof: proofCore},
	{Name: opStorageDrives, Version: 1, Class: classStorageRead, Risk: riskLow, Proof: proofSession},
	{Name: opStorageHealth, Version: 1, Class: classStorageHealth, Risk: riskLow, Proof: proofSession},
	{Name: opStorageMount, Version: 1, Class: classStorage, Risk: riskMedium, Proof: proofAdmin},
	{Name: opStorageUnmount, Version: 1, Class: classStorage, Risk: riskMedium, Proof: proofAdmin},
	{Name: opStorageFormat, Version: 1, Class: classStorage, Risk: riskHigh, Proof: proofAdmin},
	{Name: opStorageArrayCreate, Version: 1, Class: classStorage, Risk: riskHigh, Proof: proofAdmin},
	{Name: opStorageArrayAdd, Version: 1, Class: classStorage, Risk: riskHigh, Proof: proofAdmin},
	{Name: opStorageArrayRemove, Version: 1, Class: classStorage, Risk: riskHigh, Proof: proofAdmin},
	{Name: opStorageArrayFormat, Version: 1, Class: classStorage, Risk: riskHigh, Proof: proofAdmin},
	{Name: opStorageArrayCheck, Version: 1, Class: classStorage, Risk: riskMedium, Proof: proofAdmin},
	{Name: opStorageArrayCheckStop, Version: 1, Class: classStorage, Risk: riskMedium, Proof: proofAdmin},
	{Name: opStorageToolInstall, Version: 1, Class: classStorageTools, Risk: riskMedium, Proof: proofAdmin},
	{Name: opSharesList, Version: 1, Class: classBroker, Risk: riskLow, Proof: proofSession},
	{Name: opSharesAdd, Version: 1, Class: classShares, Risk: riskHigh, Proof: proofAdmin},
	{Name: opSharesRemove, Version: 1, Class: classShares, Risk: riskMedium, Proof: proofAdmin},
	{Name: opSharesMount, Version: 1, Class: classShares, Risk: riskMedium, Proof: proofAdmin},
	{Name: opSharesUnmount, Version: 1, Class: classShares, Risk: riskMedium, Proof: proofAdmin},
	{Name: opEnginePlan, Version: 1, Class: classPackages, Risk: riskMedium, Proof: proofAdmin},
	{Name: opEngineInstall, Version: 1, Class: classPackages, Risk: riskHigh, Proof: proofAdmin},
	{Name: opEngineRemove, Version: 1, Class: classPackages, Risk: riskHigh, Proof: proofAdmin},
	{Name: opMemorySwitch, Version: 1, Class: classPackages, Risk: riskHigh, Proof: proofAdmin},
	{Name: opContainersList, Version: 1, Class: classContainers, Risk: riskLow, Proof: proofSession},
	{Name: opContainersSizes, Version: 1, Class: classContainersSizes, Risk: riskLow, Proof: proofSession},
	{Name: opContainersImages, Version: 1, Class: classContainers, Risk: riskLow, Proof: proofSession},
	{Name: opContainersInspect, Version: 1, Class: classContainers, Risk: riskLow, Proof: proofAdmin},
	{Name: opContainersLogs, Version: 1, Class: classContainers, Risk: riskLow, Proof: proofAdmin},
	{Name: opContainersRecover, Version: 1, Class: classContainersDeploy, Risk: riskMedium, Proof: proofSession},
	{Name: opContainersImageRemove, Version: 1, Class: classContainers, Risk: riskMedium, Proof: proofAdmin},
	{Name: opContainersStart, Version: 1, Class: classContainers, Risk: riskMedium, Proof: proofAdmin},
	{Name: opContainersStop, Version: 1, Class: classContainers, Risk: riskMedium, Proof: proofAdmin},
	{Name: opContainersRestart, Version: 1, Class: classContainers, Risk: riskMedium, Proof: proofAdmin},
	{Name: opContainersUse, Version: 1, Class: classContainersRoot, Risk: riskMedium, Proof: proofAdmin},
	{Name: opContainersDeploy, Version: 1, Class: classContainersDeploy, Risk: riskHigh, Proof: proofAdmin},
	{Name: opContainersUpdate, Version: 1, Class: classContainersDeploy, Risk: riskHigh, Proof: proofAdmin},
	{Name: opContainersUpdateBack, Version: 1, Class: classContainersDeploy, Risk: riskHigh, Proof: proofAdmin},
	{Name: opContainersUpdateForget, Version: 1, Class: classContainersDeploy, Risk: riskHigh, Proof: proofAdmin},
	{Name: opContainersRemoveData, Version: 1, Class: classContainersDeploy, Risk: riskHigh, Proof: proofAdmin},
	{Name: opOwnFolders, Version: 1, Class: classContainersOwn, Risk: riskLow, Proof: proofAdmin},
	{Name: opOwnPlan, Version: 1, Class: classContainersOwn, Risk: riskMedium, Proof: proofAdmin},
	{Name: opOwnCreate, Version: 1, Class: classContainersDeploy, Risk: riskHigh, Proof: proofAdmin},
	{Name: opRegistryList, Version: 1, Class: classBroker, Risk: riskLow, Proof: proofSession},
	{Name: opRegistrySet, Version: 1, Class: classContainersOwn, Risk: riskMedium, Proof: proofAdmin},
	{Name: opRegistryRemove, Version: 1, Class: classBroker, Risk: riskMedium, Proof: proofAdmin},
	{Name: opContainersRemove, Version: 1, Class: classContainers, Risk: riskMedium, Proof: proofAdmin},
	{Name: opAccountLinked, Version: 1, Class: classBroker, Risk: riskLow, Proof: proofSession},
	{Name: opAccountUsers, Version: 1, Class: classAccountKeys, Risk: riskLow, Proof: proofAdmin},
	{Name: opAccountLink, Version: 1, Class: classAccountKeys, Risk: riskHigh, Proof: proofAdmin},
	{Name: opAccountCreate, Version: 1, Class: classAccounts, Risk: riskHigh, Proof: proofAdmin},
	{Name: opAccountUnlink, Version: 1, Class: classBroker, Risk: riskMedium, Proof: proofAdmin},
	{Name: opAccountKeys, Version: 1, Class: classAccountKeys, Risk: riskLow, Proof: proofAdmin},
	{Name: opAccountKeyAdd, Version: 1, Class: classAccountKeys, Risk: riskHigh, Proof: proofAdmin},
	{Name: opAccountKeyRemove, Version: 1, Class: classAccountKeys, Risk: riskHigh, Proof: proofAdmin},
	{Name: opNetworkWifi, Version: 1, Class: classNetRead, Risk: riskLow, Proof: proofSession},
	{Name: opBackupCreate, Version: 1, Class: classBackup, Risk: riskMedium, Proof: proofAdmin},
	{Name: opJournalRead, Version: 1, Class: classJournal, Risk: riskLow, Proof: proofSession},
	{Name: opAppsListAccept, Version: 1, Class: classAppsList, Risk: riskLow, Proof: proofSession},
	{Name: opOSState, Version: 1, Class: classBroker, Risk: riskLow, Proof: proofSession},
	{Name: opOSRefresh, Version: 1, Class: classOS, Risk: riskMedium, Proof: proofAdmin},
	{Name: opOSApply, Version: 1, Class: classOS, Risk: riskHigh, Proof: proofAdmin},
	{Name: opOSRepair, Version: 1, Class: classOS, Risk: riskMedium, Proof: proofAdmin},
	{Name: opSSHState, Version: 1, Class: classSSH, Risk: riskLow, Proof: proofAdmin},
	{Name: opSSHInstall, Version: 1, Class: classSSHInstall, Risk: riskHigh, Proof: proofAdmin},
	{Name: opSSHEnable, Version: 1, Class: classSSH, Risk: riskHigh, Proof: proofAdmin},
	{Name: opSSHDisable, Version: 1, Class: classSSH, Risk: riskMedium, Proof: proofAdmin},
	{Name: opSSHPasswordSet, Version: 1, Class: classSSH, Risk: riskHigh, Proof: proofAdmin},
	{Name: opNetworkState, Version: 1, Class: classNetwork, Risk: riskLow, Proof: proofSession},
	{Name: opNetworkDNSSet, Version: 1, Class: classNetwork, Risk: riskMedium, Proof: proofAdmin},
	{Name: opNetworkConfirm, Version: 1, Class: classNetwork, Risk: riskLow, Proof: proofAdmin},
	{Name: opNetworkRevert, Version: 1, Class: classNetwork, Risk: riskMedium, Proof: proofAdmin},
	{Name: opNetworkIPv4Set, Version: 1, Class: classNetwork, Risk: riskHigh, Proof: proofAdmin},
	{Name: opNetworkCable, Version: 1, Class: classNetwork, Risk: riskHigh, Proof: proofAdmin},
	{Name: opNetworkWifiAdd, Version: 1, Class: classNetwork, Risk: riskMedium, Proof: proofAdmin},
	{Name: opNetworkForget, Version: 1, Class: classNetwork, Risk: riskMedium, Proof: proofAdmin},
	// Publishing (ADR 0030 V7; PUB1). The class is the containers class with
	// time for a download; the capability publish.manage and the plugin that
	// holds it come with PUB2, until then checkForPlugin refuses.
	{Name: opPublishStatus, Version: 1, Class: classContainersDeploy, Risk: riskLow, Proof: proofSession},
	{Name: opPublishSetup, Version: 1, Class: classContainersDeploy, Risk: riskHigh, Proof: proofAdmin},
	{Name: opPublishAdd, Version: 1, Class: classContainersDeploy, Risk: riskHigh, Proof: proofAdmin},
	{Name: opPublishChange, Version: 1, Class: classContainersDeploy, Risk: riskMedium, Proof: proofAdmin},
	{Name: opPublishRemove, Version: 1, Class: classContainersDeploy, Risk: riskMedium, Proof: proofAdmin},
	{Name: opPublishOff, Version: 1, Class: classContainersDeploy, Risk: riskMedium, Proof: proofAdmin},
	{Name: opPublishOn, Version: 1, Class: classContainersDeploy, Risk: riskMedium, Proof: proofAdmin},
	{Name: opPublishUnlock, Version: 1, Class: classContainersDeploy, Risk: riskMedium, Proof: proofAdmin},
	{Name: opPublishUpdate, Version: 1, Class: classContainersDeploy, Risk: riskHigh, Proof: proofAdmin},
	{Name: opPublishSecond, Version: 1, Class: classContainersDeploy, Risk: riskHigh, Proof: proofAdmin},
	{Name: opPublishSecondConfirm, Version: 1, Class: classContainersDeploy, Risk: riskHigh, Proof: proofAdmin},
}

// catalogueNames is the list of operation names that status answers.
func catalogueNames() []string {
	out := make([]string, 0, len(catalogue))
	for _, o := range catalogue {
		out = append(out, o.Name)
	}
	return out
}

// lookupOp finds an operation of the catalogue by name.
func lookupOp(name string) (catalogueOp, bool) {
	for _, o := range catalogue {
		if o.Name == name {
			return o, true
		}
	}
	return catalogueOp{}, false
}

// catalogueFile is catalogue.json.
type catalogueFile struct {
	CatalogueVersion int           `json:"catalogue_version"`
	Operations       []catalogueOp `json:"operations"`
}

// catalogueJSON is the exact text of catalogue.json: two-space indentation and
// one newline at the end.
func catalogueJSON() []byte {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetIndent("", "  ")
	if err := enc.Encode(catalogueFile{CatalogueVersion: catalogueVersion, Operations: catalogue}); err != nil {
		panic("catalogueJSON: " + err.Error())
	}
	return buf.Bytes()
}

// validOpForm is the form of an operation name that is not in the table: lower
// case letters, one dot, lower case letters and underscores. A name of this
// form is "unknown"; any other name is a malformed request.
func validOpForm(s string) bool {
	if len(s) < 3 || len(s) > 32 {
		return false
	}
	dot := strings.IndexByte(s, '.')
	if dot < 1 || dot == len(s)-1 || strings.IndexByte(s[dot+1:], '.') >= 0 {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !(c >= 'a' && c <= 'z' || c == '.' || c == '_' && i > dot) {
			return false
		}
	}
	return true
}
