// Command oarfish-worker is the one program of the workers of ADR 0014 S1. The
// privilege broker starts it as a transient systemd unit with the class as the
// only argument, `oarfish-worker <class>`, inside the sandbox of that class. It
// has no socket and no protocol: it reads the request file the broker wrote
// before the start and writes one result file. It writes no other file.
//
// It carries two diagnostic operations of class hostread: worker.probe
// (TR1b-2) and host.probe (G8.2, the preflight of ADR 0015 P10 H4 on the
// diagnostic object of the ledger). The real classes' operations come with
// OSU1.
//
// The locations are constants, and the program reads neither a flag nor the
// environment: nothing in how it runs comes from a request. It is standard
// library only.
package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"syscall"
	"time"
)

const (
	// The numbers of the catalogue of the broker that this program belongs to,
	// and its own. The broker's test compares catalogueVersion with the
	// broker's constant.
	catalogueVersion = 2
	workerVersion    = "worker-2"

	stateDir   = "/var/lib/oarfish-broker"
	requestsIn = "requests"
	resultsOut = "results"

	maxFileBytes = 4 << 10
	cidLength    = 16

	// hostProbeMarker is the host part of the diagnostic object of host.probe
	// (kind diagnostic, ref probe): a file that nothing of Oarfish makes. The
	// worker only looks at it.
	hostProbeMarker = "/run/oarfish-host-probe"
)

// The exit codes. 0 is a result written; the others write no result, so the
// broker answers ended_without_result.
const (
	exitOK           = 0
	exitUsage        = 2  // not exactly one argument
	exitUnknownClass = 64 // the class is not one of the closed list
	exitNoRequest    = 65 // no usable request for this class
	exitWrongClass   = 67 // the operation is not carried by this class
	exitNoResult     = 66 // the result could not be written
)

var classes = []string{"packages", "hostread", "netread"}

// operations is the worker's side of the catalogue: the operations it carries
// and the class of each.
var operations = map[string]string{"worker.probe": "hostread", "host.probe": "hostread"}

func main() {
	os.Exit(run(os.Args[1:], stateDir, hostProbeMarker, time.Now, os.Stderr))
}

// run is main without the process: the state directory and the marker are
// parameters so that the tests can use temporary ones. The production call
// passes the constants.
func run(args []string, dir, marker string, now func() time.Time, stderr io.Writer) int {
	if len(args) != 1 {
		fmt.Fprintln(stderr, "usage: oarfish-worker <class>")
		return exitUsage
	}
	class := args[0]
	if !slices.Contains(classes, class) {
		fmt.Fprintln(stderr, "oarfish-worker: unknown class")
		return exitUnknownClass
	}
	req, err := findRequest(filepath.Join(dir, requestsIn), filepath.Join(dir, resultsOut), class)
	if err != nil {
		fmt.Fprintln(stderr, "oarfish-worker: no request")
		return exitNoRequest
	}
	if operations[req.Op] != class {
		fmt.Fprintln(stderr, "oarfish-worker: operation not carried by this class")
		return exitWrongClass
	}
	res := result{V: 1, CorrelationID: req.CorrelationID, Op: req.Op, Class: class, Code: "success",
		CatalogueVersion: catalogueVersion, WorkerVersion: workerVersion}
	if req.Op == "host.probe" {
		refusal, state := hostProbe(req, marker)
		res.Refusal, res.HostState = &refusal, &state
	}
	if err := writeResult(filepath.Join(dir, resultsOut), res); err != nil {
		fmt.Fprintln(stderr, "oarfish-worker: result not written")
		return exitNoResult
	}
	return exitOK
}

// request is the file of the broker. Action, Preflight and Managed belong to
// host.probe and to it only.
type request struct {
	V             int    `json:"v"`
	Op            string `json:"op"`
	Class         string `json:"class"`
	CorrelationID string `json:"correlation_id"`
	Action        string `json:"action,omitempty"`
	Preflight     string `json:"preflight,omitempty"`
	Managed       *bool  `json:"managed,omitempty"`
}

// result is the file of the worker. The members are fixed per operation:
// host.probe adds refusal and host_state.
type result struct {
	V                int     `json:"v"`
	CorrelationID    string  `json:"correlation_id"`
	Op               string  `json:"op"`
	Class            string  `json:"class"`
	Code             string  `json:"code"`
	CatalogueVersion int     `json:"catalogue_version"`
	WorkerVersion    string  `json:"worker_version"`
	Refusal          *string `json:"refusal,omitempty"`
	HostState        *string `json:"host_state,omitempty"`
}

var errNoRequest = errors.New("no request")

// findRequest picks the request of this class: of the files <cid>.json in the
// requests folder that are regular, private, small, strict and of this class,
// and that have no result yet, the newest. The broker lets one worker of a
// class run at a time, so there is one; the newest wins when an earlier start
// failed after its request was written.
func findRequest(reqDir, resDir, class string) (request, error) {
	ents, err := os.ReadDir(reqDir)
	if err != nil {
		return request{}, errNoRequest
	}
	var best request
	var bestTime time.Time
	found := false
	for _, e := range ents {
		n := e.Name()
		if len(n) != cidLength+5 || n[cidLength:] != ".json" || !lowerHex(n[:cidLength]) {
			continue
		}
		if _, err := os.Lstat(filepath.Join(resDir, n)); err == nil {
			continue // has its result already
		}
		r, mod, err := readRequest(filepath.Join(reqDir, n), n[:cidLength])
		if err != nil || r.Class != class {
			continue
		}
		if !found || mod.After(bestTime) {
			best, bestTime, found = r, mod, true
		}
	}
	if !found {
		return request{}, errNoRequest
	}
	return best, nil
}

func lowerHex(s string) bool {
	for i := 0; i < len(s); i++ {
		if c := s[i]; !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
			return false
		}
	}
	return true
}

// readRequest reads and checks one request file: a regular file, no link, no
// access for group or others, at most maxFileBytes, exactly the four members,
// v 1, and the correlation id equal to the file name.
func readRequest(path, cid string) (request, time.Time, error) {
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return request{}, time.Time{}, err
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil || !fi.Mode().IsRegular() || fi.Mode().Perm()&0o077 != 0 || fi.Size() > maxFileBytes {
		return request{}, time.Time{}, errNoRequest
	}
	data, err := io.ReadAll(io.LimitReader(f, maxFileBytes+1))
	if err != nil || len(data) > maxFileBytes {
		return request{}, time.Time{}, errNoRequest
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	var r request
	if dec.Decode(&r) != nil {
		return request{}, time.Time{}, errNoRequest
	}
	if _, err := dec.Token(); err != io.EOF {
		return request{}, time.Time{}, errNoRequest
	}
	if r.V != 1 || r.CorrelationID != cid || r.Op == "" || r.Class == "" {
		return request{}, time.Time{}, errNoRequest
	}
	// The members of host.probe are there for it and for nothing else.
	hostMembers := r.Action != "" || r.Preflight != "" || r.Managed != nil
	if hostMembers != (r.Op == "host.probe") || hostMembers && (r.Action == "" || r.Preflight == "" || r.Managed == nil) {
		return request{}, time.Time{}, errNoRequest
	}
	return r, fi.ModTime(), nil
}

// writeResult writes <cid>.json atomically: a temporary file created with
// O_EXCL (the folder's group comes from its setgid bit and the mode from the
// unit's UMask=0027), synced, renamed into place, and the folder synced. A
// result that exists already is never replaced: one result per correlation id.
func writeResult(dir string, r result) error {
	final := filepath.Join(dir, r.CorrelationID+".json")
	if _, err := os.Lstat(final); err == nil {
		return errors.New("result exists")
	}
	data, err := json.Marshal(r)
	if err != nil {
		return err
	}
	data = append(data, '\n')
	tmp := filepath.Join(dir, "."+r.CorrelationID+".tmp")
	f, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o666)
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
	d, err := os.Open(dir)
	if err != nil {
		return err
	}
	defer d.Close()
	return d.Sync()
}
