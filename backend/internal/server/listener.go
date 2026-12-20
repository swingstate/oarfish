package server

import (
	"context"
	"net"
	"net/http"
	"net/netip"
	"strings"
)

// A request arrives on one of two kinds of listener (ADR 0012 N1): the plain
// HTTP listener on loopback, or an HTTPS listener bound to one LAN address. The
// rules of ADR 0009 E3 differ between them (ADR 0012 N5, N7), so the handler
// asks which one it is serving. A handler without a wrapper is the loopback one.

// LANListener says what a LAN listener is bound to.
type LANListener struct {
	// Addr is the address this listener is bound to: the literal address a
	// connection arrived at.
	Addr netip.Addr
	// Port is the port of the HTTPS listeners ("8484").
	Port string
	// Hostname returns the first label of the host name, or "" when the device
	// has no usable name. It is read for every request, so a change of the name
	// needs no restart.
	Hostname func() string
	// Tailnet says that the address is a tailnet address (ADR 0012 A6 T-2).
	Tailnet bool
}

type listenerKey struct{}

// OnLAN wraps h for the HTTPS listener of one LAN address.
func OnLAN(h http.Handler, l LANListener) http.Handler {
	return &listenerHandler{inner: h, l: &l}
}

type listenerHandler struct {
	inner http.Handler
	l     *LANListener
}

func (h *listenerHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	h.inner.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), listenerKey{}, h.l)))
}

// CloseStreams forwards to the wrapped handler, so that NewWithTimeouts can
// register it as the shutdown hook of the server.
func (h *listenerHandler) CloseStreams() {
	if c, ok := h.inner.(interface{ CloseStreams() }); ok {
		c.CloseStreams()
	}
}

// lanOf is the LAN listener of a request, or nil on loopback. A tailnet
// listener is one too: whatever holds for the LAN path holds for it (ADR 0012
// A6 T-4).
func lanOf(r *http.Request) *LANListener {
	l, _ := r.Context().Value(listenerKey{}).(*LANListener)
	return l
}

// fromTailnet says that the request arrived over a tailnet listener.
func fromTailnet(r *http.Request) bool {
	l := lanOf(r)
	return l != nil && l.Tailnet
}

// names are the two names that work on a LAN listener (ADR 0012 N5).
func (l *LANListener) names() (dns, addr string) {
	if l.Hostname != nil {
		if h := l.Hostname(); h != "" {
			dns = h + ".local"
		}
	}
	return dns, l.Addr.String()
}

// hostAllowed is the Host check of a LAN listener: the host name of the device
// with ".local", or the literal address this connection arrived at, and the
// port of the listener. A loopback name is refused here (ADR 0012 N5).
func (l *LANListener) hostAllowed(hostport string) bool {
	host, port, err := net.SplitHostPort(hostport)
	if err != nil || port != l.Port {
		return false
	}
	host = strings.ToLower(strings.TrimSuffix(strings.TrimPrefix(host, "["), "]"))
	if dns, _ := l.names(); dns != "" && host == dns {
		return true
	}
	a, err := netip.ParseAddr(host)
	return err == nil && a.Zone() == "" && a.Unmap() == l.Addr.Unmap()
}

// hostPort is the form in which a person types an address: IPv6 in brackets.
func hostPort(host, port string) string { return net.JoinHostPort(host, port) }
