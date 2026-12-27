package brokerclient

import (
	"context"
	"slices"
)

// Network settings at the broker (ADR 0028 W3, W5).

// NetworkAction is the part of the operation name after "network.".
type NetworkAction string

const (
	NetworkState   NetworkAction = "state"
	NetworkDNSSet  NetworkAction = "dns_set"
	NetworkConfirm NetworkAction = "confirm"
	NetworkRevert  NetworkAction = "revert"
	NetworkIPv4Set NetworkAction = "ipv4_set"
	NetworkCable   NetworkAction = "cable_only_set"
	NetworkWifiAdd NetworkAction = "wifi_add"
	NetworkForget  NetworkAction = "wifi_forget"
)

// Op is the name of the operation in the catalogue.
func (a NetworkAction) Op() string { return "network." + string(a) }

// NetworkActions are all operations; a component set has all of them or none.
var NetworkActions = []NetworkAction{NetworkState, NetworkDNSSet, NetworkConfirm, NetworkRevert, NetworkIPv4Set, NetworkCable, NetworkWifiAdd, NetworkForget}

// NetworkRequest is one request. Interface and Servers are those of dns_set
// and ipv4_set; no servers: the ones the network names. Address and Router are
// empty for DHCP. On is the choice "Wi-Fi off with cable".
type NetworkRequest struct {
	Action    NetworkAction
	Interface string
	Servers   []string
	Address   string
	Router    string
	On        bool
	Name      string // of a Wi-Fi network
	Password  string // never logged
	ID        string // of a Wi-Fi network added here
}

// Network is what the hardware says about its network settings.
type Network struct {
	Backend    string          `json:"backend"` // networkmanager, networkd or ""
	Links      []NetworkLink   `json:"links"`
	Wifi       []SavedWifi     `json:"wifi"`
	HasWifi    bool            `json:"has_wifi"`
	CableReady bool            `json:"cable_ready"`
	CableOnly  bool            `json:"cable_only"`
	Pending    *NetworkPending `json:"pending,omitempty"`
	Expired    bool            `json:"expired,omitempty"`
}

// NetworkLink is one interface. Own: its DNS servers were chosen here. Fixed:
// its address was; Locked: fixed by something else.
type NetworkLink struct {
	Name    string   `json:"name"`
	Wifi    bool     `json:"wifi"`
	Own     bool     `json:"own"`
	DNS     []string `json:"dns"`
	Address string   `json:"address,omitempty"`
	Router  string   `json:"router,omitempty"`
	Fixed   bool     `json:"fixed,omitempty"`
	Locked  bool     `json:"locked,omitempty"`
}

// SavedWifi is a further Wi-Fi network added here.
type SavedWifi struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// NetworkPending is the change that waits for its confirmation.
type NetworkPending struct {
	Kind             string   `json:"kind"` // dns, ipv4 or cable
	Interface        string   `json:"interface,omitempty"`
	Servers          []string `json:"servers"`
	Address          string   `json:"address,omitempty"`
	RemainingSeconds int      `json:"remaining_seconds"`
}

// NetworkAPI is what the service needs of the broker for network settings.
type NetworkAPI interface {
	Available() bool
	Status(ctx context.Context, cid string) (Status, Code)
	Network(ctx context.Context, q NetworkRequest, grant, cid string) (n *Network, code Code, retryAfterS int)
}

var _ NetworkAPI = (*Client)(nil)

// NetworkCodes are the codes an operation on network settings may end with.
var NetworkCodes = []Code{CodeSuccess, CodeAdminRequired, CodeBadRequest, CodeBusy, CodeRateLimited, CodeInternal,
	"already_in_state", "timeout", "ended_without_result", "result_invalid", "job_failed",
	"network_unsupported", "network_interface_unknown", "network_address_unusable", "network_dns_overridden", "network_failed", "network_change_pending", "network_change_expired",
	"network_config_foreign", "network_dns_needed", "network_no_wifi", "network_no_cable", "network_wifi_exists", "network_wifi_full", "network_wifi_unknown", "network_wifi_active"}

var networkCodeSet = setOf(NetworkCodes)

// Network runs one operation. state needs no grant and carries the facts.
func (c *Client) Network(ctx context.Context, q NetworkRequest, grant, cid string) (*Network, Code, int) {
	if !validCorrelationID(cid) || !slices.Contains(NetworkActions, q.Action) || q.Action != NetworkState && !ValidGrant(grant) {
		return nil, CodeBadRequest, 0
	}
	m := map[string]any{"v": protocolVersion, "op": q.Action.Op(), "correlation_id": cid}
	if q.Action != NetworkState {
		m["grant"] = grant
	}
	switch q.Action {
	case NetworkDNSSet, NetworkIPv4Set:
		m["interface"] = q.Interface
		m["servers"] = append([]string{}, q.Servers...)
		if q.Action == NetworkIPv4Set {
			m["address"], m["router"] = q.Address, q.Router
		}
	case NetworkCable:
		m["network_state"] = "off"
		if q.On {
			m["network_state"] = "on"
		}
	case NetworkWifiAdd:
		if q.Name == "" || q.Password == "" {
			return nil, CodeBadRequest, 0
		}
		m["wifi_name"], m["wifi_password"] = q.Name, q.Password
	case NetworkForget:
		m["wifi_id"] = q.ID
	}
	b, ok := line(m)
	if !ok {
		return nil, CodeBadRequest, 0
	}
	raw, code := c.exchangeUpTo(ctx, StorageDeadline, b, maxStorageAnswer)
	if code != "" {
		return nil, code, 0
	}
	r, ok := strictMembers(raw, []string{"v", "code", "retry_after_s", "network"})
	if !ok || string(r["v"]) != "1" {
		return nil, CodeInternal, 0
	}
	code, ok = codeIn(r, networkCodeSet)
	if !ok || (r["retry_after_s"] != nil) != (code == CodeRateLimited) {
		return nil, CodeInternal, 0
	}
	if code == CodeRateLimited {
		retry, ok := wholeNumber(r["retry_after_s"])
		if !ok || retry < 1 {
			return nil, CodeInternal, 0
		}
		return nil, code, retry
	}
	if code != CodeSuccess || q.Action != NetworkState {
		return nil, code, 0
	}
	out := &Network{}
	if r["network"] == nil || !decodeStrict(r["network"], out) || out.Links == nil || out.Wifi == nil {
		return nil, CodeInternal, 0
	}
	return out, code, 0
}
