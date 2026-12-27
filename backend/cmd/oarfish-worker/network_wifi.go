package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Further Wi-Fi networks (ADR 0028 W4, W6, ORB-NET-007). Each is one file of
// Oarfish that only root reads; the password is in it and nowhere else. The
// active connection is not touched, and only files of Oarfish are removed.

const (
	nmConnections = "/etc/NetworkManager/system-connections"
	netplanDir    = "/etc/netplan"
	netplanTool   = "/usr/sbin/netplan"
	nmPrefix      = "oarfish-"
	netplanPrefix = "95-oarfish-wifi-"
	nameComment   = "# oarfish-name: "
	maxSavedWifi  = 8

	refusalWifiExists  = "network_wifi_exists"
	refusalWifiFull    = "network_wifi_full"
	refusalWifiUnknown = "network_wifi_unknown"
	refusalWifiActive  = "network_wifi_active"
)

var wifiIDForm = regexp.MustCompile(`^[0-9a-f]{8}$`)

type savedWifi struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// usableWifiName: 1 to 32 bytes of printable text.
func usableWifiName(s string) bool {
	return len(s) >= 1 && len(s) <= 32 && utf8.ValidString(s) && !strings.ContainsFunc(s, func(r rune) bool { return !unicode.IsPrint(r) })
}

// usableWifiPassword: a WPA passphrase, 8 to 63 printable ASCII characters.
func usableWifiPassword(s string) bool {
	return len(s) >= 8 && len(s) <= 63 && !strings.ContainsFunc(s, func(r rune) bool { return r < ' ' || r > '~' })
}

func wifiFile(backend, id string) string {
	if backend == backendNM {
		return filepath.Join(nmConnections, nmPrefix+id+".nmconnection")
	}
	return filepath.Join(netplanDir, netplanPrefix+id+".yaml")
}

// savedWifi lists the networks added here.
func (h networkHost) savedWifi(backend string) []savedWifi {
	out := []savedWifi{}
	found, err := filepath.Glob(h.path(wifiFile(backend, "????????")))
	if err != nil {
		return out
	}
	for _, f := range found {
		id := strings.TrimPrefix(strings.TrimPrefix(filepath.Base(f), netplanPrefix), nmPrefix)
		id, _, _ = strings.Cut(id, ".")
		data, err := os.ReadFile(f)
		if err != nil || !wifiIDForm.MatchString(id) || len(out) == maxSavedWifi {
			continue
		}
		first, _, _ := strings.Cut(string(data), "\n")
		var name string
		if rest, ok := strings.CutPrefix(first, nameComment); ok && json.Unmarshal([]byte(rest), &name) == nil && usableWifiName(name) {
			out = append(out, savedWifi{ID: id, Name: name})
		}
	}
	return out
}

func quoted(s string) string {
	b, _ := json.Marshal(s) // also a double-quoted YAML scalar
	return string(b)
}

// keyfileValue escapes a string for a NetworkManager keyfile.
func keyfileValue(s string) string {
	s = strings.ReplaceAll(s, `\`, `\\`)
	if strings.HasPrefix(s, " ") {
		s = `\s` + s[1:]
	}
	return s
}

// nmUUID is the id of the connection of a network added here.
func nmUUID(id string) string { return id + "-0000-4000-8000-000000000000" }

func nmKeyfile(q networkRequest) []byte {
	// The name as a list of bytes, so no character of it means anything.
	var ssid strings.Builder
	for _, b := range []byte(q.Name) {
		ssid.WriteString(strconv.Itoa(int(b)) + ";")
	}
	return []byte(nameComment + quoted(q.Name) + "\n[connection]\nid=" + nmPrefix + q.ID + "\nuuid=" + nmUUID(q.ID) +
		"\ntype=wifi\nautoconnect-priority=-10\n\n[wifi]\nmode=infrastructure\nssid=" + ssid.String() +
		"\n\n[wifi-security]\nkey-mgmt=wpa-psk\npsk=" + keyfileValue(q.Password) + "\n\n[ipv4]\nmethod=auto\n\n[ipv6]\nmethod=auto\n")
}

// netplanFile adds an access point to an interface. address says that no file
// of the system says anything about the interface yet.
func netplanFile(q networkRequest, iface string, address bool) []byte {
	text := nameComment + quoted(q.Name) + "\nnetwork:\n  version: 2\n  wifis:\n    " + quoted(iface) + ":\n"
	if address {
		text += "      dhcp4: true\n      optional: true\n"
	}
	return []byte(text + "      access-points:\n        " + quoted(q.Name) + ":\n          password: " + quoted(q.Password) + "\n")
}

func (h networkHost) wifiAdd(ctx context.Context, q networkRequest) string {
	backend := h.backend(ctx)
	if backend == "" {
		return refusalNetworkUnsupported
	}
	i := slices.IndexFunc(h.physical(), h.wireless)
	if i < 0 {
		return refusalNetworkNoWifi
	}
	iface := h.physical()[i]
	saved := h.savedWifi(backend)
	if slices.ContainsFunc(saved, func(w savedWifi) bool { return w.Name == q.Name }) {
		return refusalWifiExists
	}
	if len(saved) >= maxSavedWifi {
		return refusalWifiFull
	}
	content := nmKeyfile(q)
	if backend == backendNetworkd {
		known, ok := h.out(ctx, netplanTool, "get", "network.wifis."+iface)
		if !ok {
			return refusalNetworkFailed
		}
		content = netplanFile(q, iface, known == "null")
	}
	file := h.path(wifiFile(backend, q.ID))
	if os.WriteFile(file, content, 0o600) != nil || os.Chmod(file, 0o600) != nil {
		os.Remove(file)
		return refusalNetworkFailed
	}
	// NetworkManager loads the one file. netplan is not applied, which would
	// interrupt the active connection: the network counts from the next start.
	var ok bool
	if backend == backendNM {
		ok = h.ok(ctx, nmcliTool, "connection", "load", wifiFile(backend, q.ID))
	} else {
		ok = h.ok(ctx, netplanTool, "get")
	}
	if !ok {
		os.Remove(file)
		return refusalNetworkFailed
	}
	return refusalNone
}

// inUse reports whether the hardware is connected through a saved network.
func (h networkHost) inUse(ctx context.Context, backend string, w savedWifi) bool {
	for _, n := range h.physical() {
		if !h.wireless(n) {
			continue
		}
		if backend == backendNM {
			if c, ok := h.connection(ctx, n); ok && c.uuid == nmUUID(w.ID) {
				return true
			}
			continue
		}
		text, _ := h.out(ctx, networkctlTool, "--no-pager", "status", "--", n)
		if strings.Contains(text, "access point: "+w.Name+" (") {
			return true
		}
	}
	return false
}

func (h networkHost) wifiForget(ctx context.Context, id string) string {
	backend := h.backend(ctx)
	if backend == "" {
		return refusalNetworkUnsupported
	}
	saved := h.savedWifi(backend)
	i := slices.IndexFunc(saved, func(w savedWifi) bool { return w.ID == id })
	if i < 0 {
		return refusalWifiUnknown
	}
	if h.inUse(ctx, backend, saved[i]) {
		return refusalWifiActive
	}
	if !h.remove(wifiFile(backend, id)) {
		return refusalNetworkFailed
	}
	if backend == backendNM && !h.ok(ctx, nmcliTool, "connection", "reload") {
		return refusalNetworkFailed
	}
	return refusalNone
}
