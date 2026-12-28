package main

import (
	"context"
	"os"
	"strconv"
	"strings"
	"time"
)

// Wi-Fi off while the cable is connected (ADR 0028 W5, ORB-NET-009). The Wi-Fi
// interface is disconnected, not switched off as a radio: the systems keep the
// radio state over a restart, a disconnection they do not. A timer of systemd
// runs the class network-radio every few seconds. It connects Wi-Fi again as
// soon as the cable is gone or the service of Oarfish does not run.

const (
	refusalNetworkNoWifi  = "network_no_wifi"
	refusalNetworkNoCable = "network_no_cable"

	oarfishService = "oarfish.service"
)

func (h networkHost) wireless(name string) bool {
	return h.there("/sys/class/net/" + name + "/wireless")
}

// cableReady: a wired interface has a link, a private address and the way out.
func (h networkHost) cableReady() bool {
	for _, n := range h.physical() {
		if h.wireless(n) {
			continue
		}
		data, err := os.ReadFile(h.path("/sys/class/net/" + n + "/carrier"))
		if err != nil || strings.TrimSpace(string(data)) != "1" {
			continue
		}
		if _, ok := h.address(n); ok && h.router(n) != "" {
			return true
		}
	}
	return false
}

// wifiDown: the interface was disconnected.
func (h networkHost) wifiDown(ctx context.Context, backend, name string) bool {
	if backend == backendNM {
		state, _ := h.out(ctx, nmcliTool, "-g", "GENERAL.STATE", "device", "show", name)
		return strings.HasPrefix(state, "30 ")
	}
	data, err := os.ReadFile(h.path("/sys/class/net/" + name + "/flags"))
	if err != nil {
		return false
	}
	flags, err := strconv.ParseUint(strings.TrimPrefix(strings.TrimSpace(string(data)), "0x"), 16, 32)
	return err == nil && flags&1 == 0 // IFF_UP
}

// setWifi disconnects (off) or connects every wireless interface.
func (h networkHost) setWifi(ctx context.Context, off bool) string {
	backend := h.backend(ctx)
	if backend == "" {
		return refusalNetworkUnsupported
	}
	refusal, found := refusalNone, false
	for _, n := range h.physical() {
		if !h.wireless(n) {
			continue
		}
		found = true
		if h.wifiDown(ctx, backend, n) == off {
			continue
		}
		var ok bool
		switch {
		case backend == backendNM && off:
			ok = h.ok(ctx, nmcliTool, "device", "disconnect", n)
		case backend == backendNM:
			ok = h.ok(ctx, nmcliTool, "device", "connect", n)
		case off:
			ok = h.ok(ctx, networkctlTool, "down", "--", n)
		default:
			ok = h.ok(ctx, networkctlTool, "up", "--", n)
		}
		if !ok {
			refusal = refusalNetworkFailed
		}
	}
	if !found {
		return refusalNetworkNoWifi
	}
	return refusal
}

// cableSet starts (on) or ends the choice. It starts only with a cable to
// reach the hardware by.
func (h networkHost) cableSet(ctx context.Context, on bool) string {
	if on && !h.cableReady() {
		return refusalNetworkNoCable
	}
	refusal := h.setWifi(ctx, on)
	if on && refusal == refusalNetworkFailed {
		h.setWifi(ctx, false)
	}
	return refusal
}

// cableSync is one run of the repeated timer.
func (h networkHost) cableSync() string {
	ctx, cancel := context.WithTimeout(context.Background(), 18*time.Second)
	defer cancel()
	return h.setWifi(ctx, h.cableReady() && h.ok(ctx, systemctl, "is-active", "--quiet", oarfishService))
}
