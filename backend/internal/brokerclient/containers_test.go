package brokerclient

import "testing"

func TestDeployLibreChatAccount(t *testing.T) {
	d := Deploy{Template: "librechat", Port: 8080, LogMB: 5, MinFreeGB: 2,
		User: "me", Email: "me@example.org", Password: "a-long-password"}
	if !d.Valid() {
		t.Fatal("the LibreChat account is refused")
	}
	for name, change := range map[string]func(*Deploy){
		"no user":          func(d *Deploy) { d.User = "" },
		"bad user":         func(d *Deploy) { d.User = "Me Too" },
		"no email":         func(d *Deploy) { d.Email = "" },
		"bad email":        func(d *Deploy) { d.Email = "not-an-email" },
		"no password":      func(d *Deploy) { d.Password = "" },
		"short password":   func(d *Deploy) { d.Password = "short" },
		"password newline": func(d *Deploy) { d.Password = "a-long-password\nX=1" },
		"host":             func(d *Deploy) { d.Host = "192.0.2.7" },
	} {
		bad := d
		change(&bad)
		if bad.Valid() {
			t.Errorf("%s is accepted", name)
		}
	}
}
