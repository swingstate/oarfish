package server

// docs/openapi.json is the OpenAPI description of /api/v1 (specification 8.7).
// It is made from the route table, so a route, a method or a session rule that
// changes makes this test fail until the file is written again:
//
//	go test ./internal/server -run TestOpenAPIMatchesTheRoutes -update-openapi

import (
	"bytes"
	"encoding/json"
	"flag"
	"net/http"
	"os"
	"strings"
	"testing"
)

var updateOpenAPI = flag.Bool("update-openapi", false, "write docs/openapi.json")

const openAPIFile = "../../../docs/openapi.json"

// openAPISummaries names every operation in one line.
var openAPISummaries = map[string]string{
	"GET /healthz": "Health of the service and its version",
	"GET /readyz":  "Whether the service is ready; loopback only",
	"GET /ca.crt":  "Certificate of the own certificate authority",

	"GET /api/v1/session":      "State of the session",
	"POST /api/v1/session":     "Sign in with user name and password",
	"DELETE /api/v1/session":   "Sign out",
	"POST /api/v1/session/mfa": "Second step of the sign-in with a one-time code",
	"POST /api/v1/setup":       "Create the account with the setup token",

	"GET /api/v1/account":               "The account and its sessions",
	"POST /api/v1/account/password":     "Change the password",
	"POST /api/v1/account/profile":      "Change the profile",
	"POST /api/v1/account/sessions":     "End sessions",
	"GET /api/v1/account/mfa":           "State of the second factor",
	"POST /api/v1/account/mfa/setup":    "Start the enrolment of the second factor",
	"POST /api/v1/account/mfa/enable":   "Switch the second factor on",
	"POST /api/v1/account/mfa/disable":  "Switch the second factor off",
	"POST /api/v1/account/mfa/recovery": "Make new recovery codes",
	"POST /api/v1/account/mfa/trusted":  "Remove trusted browsers",
	"GET /api/v1/account/user":          "The Linux user of the hardware",
	"POST /api/v1/account/user":         "Link, create or unlink the Linux user",
	"POST /api/v1/account/keys":         "List, add or remove SSH keys",
	"GET /api/v1/network/ssh":           "Whether SSH access can be managed",
	"POST /api/v1/network/ssh":          "Read or change SSH access",
	"GET /api/v1/network/config":        "The network settings and a change that waits",
	"POST /api/v1/network/config":       "Change, confirm or take back network settings",
	"POST /api/v1/network/test":         "Test the DNS servers, name lookups and the way to the internet",
	"POST /api/v1/admin":                "Open the administration mode",
	"DELETE /api/v1/admin":              "Close the administration mode",
	"GET /api/v1/changes":               "Recent changes from the audit log",
	"GET /api/v1/settings":              "Settings and addresses",
	"POST /api/v1/settings":             "Change a setting",
	"POST /api/v1/settings/confirm":     "Confirm a change that would otherwise be undone",
	"DELETE /api/v1/settings/notice":    "Dismiss the notice about an undone change",
	"GET /api/v1/about":                 "Version and licenses",
	"GET /api/v1/device":                "Detected hardware and operating system",
	"GET /api/v1/host":                  "Facts about the host",
	"GET /api/v1/metrics":               "Current values and alerts",
	"GET /api/v1/events":                "Server-sent events with current values",
	"GET /api/v1/network/wifi":          "Names of the connected wireless networks",

	"GET /api/v1/update":            "State of the Oarfish update",
	"GET /api/v1/update/notice":     "Whether a new release exists",
	"POST /api/v1/update/check":     "Look for a new release",
	"POST /api/v1/update/apply":     "Install the release",
	"POST /api/v1/update/discard":   "Discard the downloaded release",
	"POST /api/v1/update/channel":   "Choose the update channel",
	"GET /api/v1/monitor":           "The checks of the plugin Überwachung and their state",
	"GET /api/v1/monitor/history":   "The history of the checks",
	"POST /api/v1/monitor/check":    "Run one check now",
	"POST /api/v1/monitor/settings": "Change the settings of the checks",
	"POST /api/v1/apps/check":       "Look for a new app list",
	"POST /api/v1/boards/check":     "Look for new board profiles",
	"POST /api/v1/boards/upload":    "Add signed board profiles from a file",
	"GET /api/v1/os":                "Updates of the operating system",
	"POST /api/v1/os/action":        "Start a step of the system update",
	"GET /api/v1/os/operation":      "Progress of the system update",

	"GET /api/v1/services":         "Services of the system",
	"GET /api/v1/services/usage":   "Processor and memory of the services",
	"GET /api/v1/services/action":  "The last action on a service",
	"POST /api/v1/services/action": "Start, stop or restart a service",
	"GET /api/v1/processes":        "The processes that use the most",
	"GET /api/v1/processes/all":    "All processes",
	"GET /api/v1/power":            "What waits before a restart or shutdown",
	"POST /api/v1/power":           "Restart or shut down",
	"POST /api/v1/journal":         "Read lines of the journal",

	"GET /api/v1/plugins":                 "Plugins and their state",
	"GET /api/v1/plugins/detail":          "One plugin",
	"POST /api/v1/plugins/manage":         "Install, activate or remove a plugin",
	"GET /api/v1/plugins/view":            "Content of a plugin view",
	"POST /api/v1/plugins/action":         "Run an action of a plugin",
	"GET /api/v1/plugins/object":          "Objects on the host that a plugin touches",
	"POST /api/v1/plugins/use":            "Confirm the use of software found on the host",
	"POST /api/v1/plugins/package":        "Install or remove the software of a plugin",
	"GET /api/v1/plugins/operation":       "Progress of a plugin operation",
	"GET /api/v1/plugins/control":         "State of a plugin's software",
	"POST /api/v1/plugins/control":        "Control a plugin's software",
	"GET /api/v1/plugins/connectivity":    "Remote access offered by plugins",
	"GET /api/v1/plugins/containers":      "Apps and containers",
	"POST /api/v1/plugins/containers":     "Run a step on an app or container",
	"POST /api/v1/apps/own/folders":       "Folders an own container may use",
	"POST /api/v1/apps/own/plan":          "Check the plan of an own container",
	"POST /api/v1/apps/own/settings":      "The settings of an own container, without the values",
	"POST /api/v1/apps/own/create":        "Create an own container",
	"GET /api/v1/apps/registries":         "Signed-in image registries",
	"POST /api/v1/apps/registries":        "Sign in to an image registry",
	"POST /api/v1/apps/registries/remove": "Sign out of an image registry",

	"GET /api/v1/storage":           "Drives, volumes and arrays",
	"GET /api/v1/storage/health":    "Health of the drives",
	"POST /api/v1/storage/action":   "Mount, format or change drives",
	"GET /api/v1/storage/operation": "Progress of a drive operation",

	"GET /api/v1/backup/state":     "Whether the settings are saved, and the copy before a restore",
	"POST /api/v1/backup/notice":   "Dismiss the notice about unsaved settings",
	"POST /api/v1/backup/saved":    "Note that the backup file was saved",
	"POST /api/v1/backup/previous": "Use the copy taken before a restore",
	"POST /api/v1/backup":          "Make a backup file",
	"POST /api/v1/backup/inspect":  "Show what a backup file holds",
	"POST /api/v1/backup/restore":  "Restore from a backup file",

	"GET /api/v1/shares":                  "Network shares",
	"POST /api/v1/shares/action":          "Add, remove, mount or unmount a share",
	"GET /api/v1/files":                   "Whether Files is available",
	"GET /api/v1/files/settings":          "Settings of Files",
	"POST /api/v1/files/settings":         "Change the settings of Files",
	"GET /api/v1/files/roots":             "The folders Files starts from",
	"POST /api/v1/files/list":             "List a folder",
	"POST /api/v1/files/view":             "Show a file",
	"POST /api/v1/files/download":         "Get a download ticket",
	"GET /api/v1/files/download/{ticket}": "Download the file of a ticket",
	"GET /api/v1/files/change":            "State of a running file change",
	"POST /api/v1/files/change":           "Change files and folders",
	"POST /api/v1/files/change/cancel":    "Cancel a file change",
	"POST /api/v1/files/upload":           "Get an upload ticket",
	"PUT /api/v1/files/upload/{ticket}":   "Send the content of the ticket's file",
}

type object = map[string]any

func openAPIDocument(t *testing.T) object {
	t.Helper()
	used := map[string]bool{}
	summary := func(method, path string) string {
		key := method + " " + path
		s, ok := openAPISummaries[key]
		if !ok {
			t.Errorf("no summary for %s", key)
		}
		used[key] = true
		return s
	}
	ref := func(name string) object { return object{"$ref": "#/components/" + name} }
	paths := object{}
	for _, path := range []string{"/healthz", "/readyz", "/ca.crt"} {
		paths[path] = object{"get": object{"summary": summary("GET", path), "security": []any{},
			"responses": object{"200": object{"description": "OK"}}}}
	}
	for route, rt := range apiRoutes(config{}, &authAPI{}) {
		path := route
		if route == filesDownloadPath || route == filesUploadPath {
			path = route + "{ticket}"
		}
		item := object{}
		if path != route {
			item["parameters"] = []any{object{"name": "ticket", "in": "path", "required": true, "schema": object{"type": "string"}}}
		}
		for method, ep := range rt.endpoints {
			op := object{"summary": summary(method, path), "responses": object{
				"200": object{"description": "OK"}, "default": ref("responses/Error")}}
			security := []any{object{"session": []any{}}}
			if ep.access == public {
				security = []any{}
			} else if stateChanging(method) {
				op["parameters"] = []any{ref("parameters/CSRF")}
			}
			op["security"] = security
			if method == http.MethodPost || method == http.MethodPut {
				kind := "application/json"
				if ep.content {
					kind = "application/octet-stream"
				}
				op["requestBody"] = object{"content": object{kind: object{}}}
			}
			item[strings.ToLower(method)] = op
		}
		paths[path] = item
	}
	for key := range openAPISummaries {
		if !used[key] {
			t.Errorf("summary for a route that does not exist: %s", key)
		}
	}
	str := object{"type": "string"}
	return object{
		"openapi": "3.1.0",
		"info": object{"title": "Oarfish API", "version": "1", "license": object{"name": "Apache-2.0", "identifier": "Apache-2.0"},
			"description": "The API of the Oarfish web page. Made from the route table of the service. It names every route, method, session rule and the error form; the fields of request and answer bodies are not described yet. A state-changing request needs Content-Type application/json (an upload: application/octet-stream) and an Origin of the Oarfish page."},
		"paths": paths,
		"components": object{
			"securitySchemes": object{"session": object{"type": "apiKey", "in": "cookie", "name": cookieNameTLS,
				"description": "Set by the sign-in. Over plain HTTP on loopback the cookie is named " + cookieName + "."}},
			"parameters": object{"CSRF": object{"name": csrfHeader, "in": "header", "required": true, "schema": str,
				"description": "The token of the session, from GET /api/v1/session."}},
			"schemas": object{"Error": object{"type": "object", "required": []any{"error"}, "properties": object{"error": object{
				"type": "object", "required": []any{"code", "message"}, "properties": object{
					"code": str, "message": str, "recovery": str, "correlation_id": str, "retry_after_seconds": object{"type": "integer"}}}}}},
			"responses": object{"Error": object{"description": "A typed error", "content": object{"application/json": object{"schema": ref("schemas/Error")}}}},
		},
	}
}

func TestOpenAPIMatchesTheRoutes(t *testing.T) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetIndent("", "  ")
	enc.SetEscapeHTML(false)
	if err := enc.Encode(openAPIDocument(t)); err != nil {
		t.Fatal(err)
	}
	if *updateOpenAPI {
		if err := os.WriteFile(openAPIFile, buf.Bytes(), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	have, err := os.ReadFile(openAPIFile)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(have, buf.Bytes()) {
		t.Error("docs/openapi.json differs from the route table; run: go test ./internal/server -run TestOpenAPIMatchesTheRoutes -update-openapi")
	}
}
