package main

import (
	"context"
	"os"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestSafebucket(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(root+"/srv", 0o755); err != nil {
		t.Fatal(err)
	}
	var calls []string
	h := packageHost{stateDir: t.TempDir(), root: root, pause: time.Millisecond, run: func(_ context.Context, path string, args []string) ([]byte, int, error) {
		calls = append(calls, path+" "+strings.Join(args, " "))
		switch args[0] {
		case "ps":
			return []byte("[]"), 0, nil
		case "exec":
			return []byte("200"), 0, nil
		}
		return nil, 0, nil
	}}
	c := deployChoice{Template: "safebucket", Port: 8090, LogMB: 5, MinFreeGB: 2, Host: "192.0.2.7", Email: "me@example.org", Password: "a-long-password"}
	on := deployHost{freeBytes: 3 << 30, memoryLimit: true, memoryMB: 3800, uid: os.Geteuid(), gid: os.Getegid()}
	if got := h.deploy(context.Background(), c, on); got != refusalNone {
		t.Fatal(got, calls)
	}
	all := strings.Join(calls, "\n")
	for _, want := range []string{"--publish 8090:8080 --publish 9000:9000", "--network container:oarfish-safebucket-store",
		"exec oarfish-safebucket-store curl", "<AllowedOrigin>http://192.0.2.7:8090</AllowedOrigin>"} {
		if !strings.Contains(all, want) {
			t.Errorf("%s is missing:\n%s", want, all)
		}
	}
	// No secret is an argument of a program.
	keys, err := os.ReadFile(root + "/srv/oarfish-apps/safebucket/keys")
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range append(strings.Fields(string(keys)), c.Password) {
		if strings.Contains(all, secret) {
			t.Error("a secret is in a command line")
		}
	}
	env, _ := os.ReadFile(root + "/srv/oarfish-apps/safebucket/app.env")
	if !slices.Contains(strings.Split(string(env), "\n"), "APP__ADMIN_PASSWORD=a-long-password") {
		t.Error("the password is missing")
	}
	// Adding again keeps the keys.
	if got := h.deploy(context.Background(), c, on); got != refusalNone {
		t.Fatal(got)
	}
	if again, _ := os.ReadFile(root + "/srv/oarfish-apps/safebucket/keys"); string(again) != string(keys) {
		t.Error("the keys changed")
	}
	// Too little memory, and input that does not belong.
	on.memoryMB = 415
	if got := h.deploy(context.Background(), c, on); got != refusalSmall {
		t.Error(got)
	}
	for _, bad := range []func(*deployChoice){
		func(c *deployChoice) { c.Host = "a b" },
		func(c *deployChoice) { c.Email = "x\ny@example.org" },
		func(c *deployChoice) { c.Password = "short" },
		func(c *deployChoice) { c.Password = "with\nnewline-and-long" },
		func(c *deployChoice) { c.Template = "excalidraw" },
	} {
		x := c
		bad(&x)
		if x.valid() {
			t.Errorf("valid: %+v", x)
		}
	}
}

func TestJoinParts(t *testing.T) {
	rows := joinParts([]containerRow{{Name: "oarfish-safebucket", Template: "safebucket"}, {Name: "oarfish-safebucket-store", part: "safebucket", Port: 8090}, {Name: "db"}})
	if len(rows) != 2 || rows[0].Port != 8090 {
		t.Fatal(rows)
	}
}
