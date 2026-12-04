// Command bundlegen builds and checks the Oarfish release bundle.
//
// It is the single place that knows the bundle layout, the manifest format and
// the checksums format, so local builds (make release-bundle) and the release
// workflow cannot diverge. It uses only the standard library; tar and gzip are
// written by Go rather than by the platform tar, so macOS and Linux produce the
// same bytes for the same inputs and Go version.
//
// Subcommands:
//
//	bundlegen bundle    -binary F -license F -notices F -unit F -version V -commit C -epoch N -out DIR
//	                    [-components-dir DIR -components-protocol N -roots-version N
//	                     [-set-number N -set-sig F -components-key-id HEX16]]
//	                    [-min-installed-version V] [-requires-helper-protocol N]
//	bundlegen checksums -dir DIR FILE...
//	bundlegen check     -dir DIR [-expect-key-id HEX16] [-roots F [-allow-unsigned-set]]
//	bundlegen history   -manifest F [-exception TAG] [-dry-run] (-base-url URL | -manifests-dir DIR) TAG...
//	bundlegen sethash   -dir DIR
//	bundlegen keys      -roots F -dir DIR [-key-for SIGFILE -scope S -out PUBFILE]
//	bundlegen setsig    -roots F -keys DIR -sets DIR -hash HEX
//	bundlegen setline   -dir DIR
//	bundlegen resign    -dir DIR -set-sig F
//
// Without -components-dir, bundle writes the legacy bundle (docs/RELEASING.md).
// history is the release check of D-C92 with the set number of ADR 0013 R1
// (history.go); sethash, keys and setsig are the producer side of the release
// keys (trust.go); setline and resign serve the dry run only (resign.go).
package main

import (
	"fmt"
	"os"
)

func main() {
	if len(os.Args) < 2 {
		usage()
	}
	var err error
	switch os.Args[1] {
	case "bundle":
		err = runBundle(os.Args[2:])
	case "checksums":
		err = runChecksums(os.Args[2:])
	case "check":
		err = runCheck(os.Args[2:])
	case "history":
		err = runHistory(os.Args[2:])
	case "sethash":
		err = runSetHash(os.Args[2:])
	case "keys":
		err = runKeys(os.Args[2:])
	case "setsig":
		err = runSetSig(os.Args[2:])
	case "setline":
		err = runSetLine(os.Args[2:])
	case "resign":
		err = runResign(os.Args[2:])
	default:
		usage()
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "bundlegen:", err)
		os.Exit(1)
	}
}

func usage() {
	fmt.Fprintln(os.Stderr, "usage: bundlegen bundle|checksums|check|history|sethash|keys|setsig|setline|resign [flags]")
	os.Exit(2)
}
