package host

import (
	"regexp"
	"slices"
	"strings"
)

// Software is one entry of the software table (ADR 0015 P10 H2): the unit
// names, package names, binaries, snaps and socket paths that identify a
// piece of software, and the domain of host.read:<domain> that covers it.
// An entry is data without commands. Paths are absolute, without "..".
type Software struct {
	Ref      string
	Domain   string
	Units    []string
	Packages []string
	Binaries []string
	Snaps    []string
	// Sockets are checked for existence only. The inventory never connects
	// to one (ORB-CNT-006).
	Sockets []string
}

// Domains of host.read:<domain> (H4 rule 7).
const (
	DomainNetwork    = "network"
	DomainContainers = "containers"
	DomainPackages   = "packages"
	DomainListeners  = "listeners"
)

// Domains is the closed set.
var Domains = []string{DomainNetwork, DomainContainers, DomainPackages, DomainListeners}

// Product is the software table of this build. G8.2 builds the mechanism
// only: the entry for Tailscale comes with G9, those of the engines with G10.
// Tests use a table of visibly fake refs.
var Product = []Software{}

// backendUnit is an entry of a small generic table: a ref, a unit and, for a
// network backend, the configuration whose presence is reported. These are
// not plugin products: they say which tools manage a domain of the host
// (H2: network_backend, firewall_backend, manager).
type backendUnit struct {
	Ref    string
	Unit   string // "" when the backend has no unit of its own (netplan)
	Config string // a path below the root, without the leading slash; "" for none
}

var networkBackends = []backendUnit{
	{Ref: "network_manager", Unit: "NetworkManager.service", Config: "etc/NetworkManager/NetworkManager.conf"},
	{Ref: "systemd_networkd", Unit: "systemd-networkd.service"},
	{Ref: "dhcpcd", Unit: "dhcpcd.service", Config: "etc/dhcpcd.conf"},
	{Ref: "ifupdown", Unit: "networking.service", Config: "etc/network/interfaces"},
	{Ref: "netplan", Config: "etc/netplan"},
}

var firewallBackends = []backendUnit{
	{Ref: "nftables", Unit: "nftables.service"},
	{Ref: "ufw", Unit: "ufw.service"},
	{Ref: "firewalld", Unit: "firewalld.service"},
	{Ref: "iptables_persistent", Unit: "netfilter-persistent.service"},
}

var managers = []backendUnit{
	{Ref: "cockpit", Unit: "cockpit.service"},
	{Ref: "webmin", Unit: "webmin.service"},
	{Ref: "packagekit", Unit: "packagekit.service"},
	{Ref: "unattended_upgrades", Unit: "unattended-upgrades.service"},
	{Ref: "snapd", Unit: "snapd.service"},
}

var (
	refPattern     = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,31}$`)
	unitPattern    = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]{0,250}\.service$`)
	packagePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9+.-]{0,63}$`)
	pathPattern    = regexp.MustCompile(`^(/[A-Za-z0-9_.+-]+){1,8}$`)
)

// validTable reports whether every entry of t has the forms above, a domain
// of the set and unique refs. The tests hold Product and the generic tables
// to it.
func validTable(t []Software) bool {
	seen := map[string]bool{}
	for _, s := range t {
		if !refPattern.MatchString(s.Ref) || seen[s.Ref] || !slices.Contains(Domains, s.Domain) {
			return false
		}
		seen[s.Ref] = true
		for _, u := range s.Units {
			if !unitPattern.MatchString(u) {
				return false
			}
		}
		for _, p := range s.Packages {
			if !packagePattern.MatchString(p) {
				return false
			}
		}
		for _, n := range s.Snaps {
			if !refPattern.MatchString(n) {
				return false
			}
		}
		for _, list := range [][]string{s.Binaries, s.Sockets} {
			for _, p := range list {
				if !pathPattern.MatchString(p) || strings.Contains(p, "..") {
					return false
				}
			}
		}
	}
	return true
}
