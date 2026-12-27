package brokerclient

import (
	"context"
	"strings"
	"testing"
)

// A request of Files names no plugin, one of a restore names Backup (ADR 0017
// A4), and the broker's refusals reach the caller.
func TestSharesNameThePlugin(t *testing.T) {
	b := newFakeBroker(t, answering(`{"v":1,"code":"plugin_inactive"}`+"\n"))
	c := client(b.path)
	id := strings.Repeat("a", 32)
	for plugin, want := range map[string]string{"": "", "backup": `"plugin":"backup"`} {
		if _, code := c.Shares(context.Background(), plugin, filesCID); code != CodePluginInactive || !SwitchedOff(code) {
			t.Errorf("list for %q: %s", plugin, code)
		}
		if code, _ := c.ShareChange(context.Background(), ShareRequest{Action: ShareUnmount, ID: id, Plugin: plugin}, testGrant, filesCID); code != CodePluginInactive {
			t.Errorf("change for %q: %s", plugin, code)
		}
		b.mu.Lock()
		for _, l := range b.lines[len(b.lines)-2:] {
			if strings.Contains(l, `"plugin"`) != (want != "") || !strings.Contains(l, want) {
				t.Errorf("for %q: %s", plugin, l)
			}
		}
		b.mu.Unlock()
	}
	if a := c.Files(context.Background(), FilesView, FilesRequest{Root: "home", Path: "a"}, filesCID); a.Code != CodePluginInactive {
		t.Errorf("a view: %s", a.Code)
	}
	if a := c.FilesWrite(context.Background(), FilesMkdir, FilesChange{Root: "home", Name: "a"}, testGrant, filesCID); a.Code != CodePluginInactive {
		t.Errorf("a write: %s", a.Code)
	}
	if SwitchedOff(CodeBusy) || SwitchedOff(CodeSuccess) {
		t.Error("a code that is no refusal of the plugin")
	}
}
