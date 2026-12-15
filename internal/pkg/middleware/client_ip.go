package middleware

import (
	"net"
	"net/netip"
	"strings"

	"github.com/gofiber/fiber/v2"
)

// ClientIP returns a function that resolves the client's IP address, for keys such
// as rate limiting. Do not use c.IP() for that: with a proxy header it returns the
// left-most entry, which the client controls.
//
// With an empty proxyHeader, or when the TCP peer is not in trusted, the result is
// the peer address. Otherwise proxyHeader is read as a comma-separated hop list
// (X-Forwarded-For style, each proxy appending the address it saw) and the result
// is the right-most hop that is not a trusted proxy: the first address that one of
// your proxies recorded rather than the client.
func ClientIP(proxyHeader string, trusted []netip.Prefix) func(*fiber.Ctx) string {
	return func(c *fiber.Ctx) string {
		header := ""
		if proxyHeader != "" {
			header = c.Get(proxyHeader)
		}
		return resolveClientIP(c.Context().RemoteIP(), header, trusted)
	}
}

func resolveClientIP(peer net.IP, header string, trusted []netip.Prefix) string {
	peerAddr, ok := netip.AddrFromSlice(peer)
	if !ok {
		return peer.String()
	}
	peerAddr = peerAddr.Unmap()
	if header == "" || !isTrusted(peerAddr, trusted) {
		return peerAddr.String()
	}

	hops := strings.Split(header, ",")
	for i := len(hops) - 1; i >= 0; i-- {
		addr, parsed := parseHop(hops[i])
		if !parsed {
			// Unparsable entry where a trusted proxy should have written an address:
			// nothing further left can be attributed, so fall back to the peer.
			return peerAddr.String()
		}
		if !isTrusted(addr, trusted) {
			return addr.String()
		}
	}

	// Every hop is one of our proxies (internal traffic).
	return peerAddr.String()
}

// parseHop accepts "ip" and "ip:port" / "[ipv6]:port", as some proxies add a port.
func parseHop(hop string) (netip.Addr, bool) {
	hop = strings.TrimSpace(hop)
	if addr, err := netip.ParseAddr(hop); err == nil {
		return addr.Unmap(), true
	}
	if addrPort, err := netip.ParseAddrPort(hop); err == nil {
		return addrPort.Addr().Unmap(), true
	}
	return netip.Addr{}, false
}

func isTrusted(addr netip.Addr, trusted []netip.Prefix) bool {
	for _, prefix := range trusted {
		if prefix.Contains(addr) {
			return true
		}
	}
	return false
}
