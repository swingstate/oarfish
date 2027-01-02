package main

import (
	"strings"
	"testing"
)

// A change of settings takes exactly these members, and nothing reaches a
// worker otherwise.
func TestSettingsRequest(t *testing.T) {
	id := strings.Repeat("a", 64)
	line := `{"v":1,"op":"containers.settings_set","correlation_id":"` + testCID + `","grant":"` + testGrant + `","plugin":"containers","engine":"podman","container":"` + id +
		`","settings":{"port":8085,"memory":2,"log_mb":5,"env":[{"name":"TZ","value":"UTC"},{"name":"API_KEY","keep":true}],"folders":[{"inside":"/films","drive":"daten","path":"Filme"}]}}`
	r, err := decodeRequest([]byte(line))
	if err != nil || r.Settings == nil || r.Settings.Port != 8085 || len(r.Settings.Env) != 2 || r.Settings.Folders == nil || (*r.Settings.Folders)[0].Write {
		t.Fatalf("%+v %v", r.Settings, err)
	}
	for _, c := range [][2]string{
		{`"port":8085`, `"port":80`},
		{`"memory":2`, `"memory":3`},
		{`"log_mb":5`, `"log_mb":6`},
		{`"memory":2`, `"memory":2,"memory":4`},
		{`"memory":2`, `"memory":2,"image":"x"`},
		{`"name":"TZ"`, `"name":"T Z"`},
		{`"value":"UTC"`, `"value":"a\nb"`},
		{`"name":"TZ","value":"UTC"`, `"name":"API_KEY","value":"x"`},
		{`"keep":true`, `"keep":true,"value":"x"`},
		{`"drive":"daten",`, ``},
		{`"drive":"daten"`, `"drive":"../etc"`},
		{`"path":"Filme"`, `"path":"../etc"`},
		{`"path":"Filme"`, `"path":"Filme:/x"`},
		{`"path":"Filme"`, `"path":"oarfish-apps/pihole"`},
		{`"path":"Filme"`, `"path":"Filme","options":"dev"`},
		{`"inside":"/films"`, `"inside":"/proc/films"`},
	} {
		if _, err := decodeRequest([]byte(strings.Replace(line, c[0], c[1], 1))); err == nil {
			t.Errorf("accepted %s", c[1])
		}
	}
}
