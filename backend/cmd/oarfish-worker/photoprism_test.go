package main

import (
	"strings"
	"testing"
)

func TestPhotoPrismPassword(t *testing.T) {
	c := deployChoice{Template: "photoprism", Port: 8090, LogMB: 5, MinFreeGB: 2, Password: "a-long-password", User: "me"}
	if !c.valid() {
		t.Fatal("the choice is refused")
	}
	for name, bad := range map[string]func(*deployChoice){
		"no password":     func(c *deployChoice) { c.Password = "" },
		"short password":  func(c *deployChoice) { c.Password = "short" },
		"line break":      func(c *deployChoice) { c.Password = "a-long-password\nX=1" },
		"no user":         func(c *deployChoice) { c.User = "" },
		"user line break": func(c *deployChoice) { c.User = "me\nX=1" },
		"email":           func(c *deployChoice) { c.Email = "me@example.org" },
	} {
		d := c
		bad(&d)
		if d.valid() {
			t.Errorf("%s is accepted", name)
		}
	}
	line := strings.Join(deployArgs(c, "/srv/oarfish-apps/photoprism", ""), " ")
	if !strings.Contains(line, "--env-file /srv/oarfish-apps/photoprism/app.env") || strings.Contains(line, c.Password) {
		t.Errorf("the password must come from the file alone: %s", line)
	}
}
