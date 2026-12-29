package main

import (
	"fmt"
	"io"
	"slices"
	"strings"
)

// The steps whose failure is worth its reason; other calls fail on purpose,
// to ask whether something is there.
var loggedSteps = []string{"start", "stop", "run", "pull", "rm"}

// maxEngineReason bounds the text of the engine in one line of the journal.
const maxEngineReason = 500

// logEngineFailure keeps what Podman said about a failed step: the answer to
// the page is only a code. The line goes to the journal of the worker's unit,
// which the page Aktivität shows with its masking (ADR 0027).
func logEngineFailure(w io.Writer, args []string, code int, said []byte) {
	if len(args) == 0 || !slices.Contains(loggedSteps, args[0]) {
		return
	}
	// The end says why; what stands before it is progress.
	lines := strings.Split(strings.TrimSpace(string(said)), "\n")
	text := strings.Join(lines[max(0, len(lines)-4):], " | ")
	fmt.Fprintf(w, "podman %s failed (exit %d): %s\n", args[0], code, engineText(text, maxEngineReason))
}
