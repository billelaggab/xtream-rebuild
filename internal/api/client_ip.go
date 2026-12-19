package api

import (
	"net/http"
	"net/netip"
	"strings"
)

// ipMatcher holds the networks whose proxy headers (X-Forwarded-For /
// X-Real-IP) are trusted to describe the real client IP.
type ipMatcher struct {
	prefixes []netip.Prefix
}

func defaultTrustedProxies() []string {
	return []string{"127.0.0.0/8", "::1/128"}
}

func parseTrustedProxies(entries []string) ipMatcher {
	m := ipMatcher{}
	for _, entry := range entries {
		entry = strings.TrimSpace(entry)
		if entry == "" {
			continue
		}
		if strings.Contains(entry, "/") {
			if p, err := netip.ParsePrefix(entry); err == nil {
				m.prefixes = append(m.prefixes, p.Masked())
			}
			continue
		}
		if a, err := netip.ParseAddr(entry); err == nil {
			a = a.Unmap()
			if a.Is4() {
				m.prefixes = append(m.prefixes, netip.PrefixFrom(a, 32))
			} else {
				m.prefixes = append(m.prefixes, netip.PrefixFrom(a, 128))
			}
		}
	}
	return m
}

func (m ipMatcher) contains(addr netip.Addr) bool {
	addr = addr.Unmap()
	for _, p := range m.prefixes {
		if p.Contains(addr) {
			return true
		}
	}
	return false
}

// clientIP returns the address used for session isolation, anti-sharing,
// IP blocking and flood limiting. Proxy headers are honoured only when the
// TCP peer is a trusted proxy; the X-Forwarded-For chain is then walked from
// right to left skipping trusted hops, so client-supplied entries on the left
// cannot spoof the address.
func (s *Server) clientIP(r *http.Request) string {
	remote, ok := parseAddrPortOrAddr(r.RemoteAddr)
	if !ok {
		return r.RemoteAddr
	}
	if !s.trustedProxies.contains(remote) {
		return remote.String()
	}
	var chain []netip.Addr
	if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
		for _, part := range strings.Split(xff, ",") {
			if a, ok := parseHeaderAddr(part); ok {
				chain = append(chain, a)
			}
		}
	}
	if len(chain) == 0 {
		if xr := r.Header.Get("X-Real-IP"); xr != "" {
			if a, ok := parseHeaderAddr(xr); ok {
				return a.String()
			}
		}
		return remote.String()
	}
	for i := len(chain) - 1; i >= 0; i-- {
		if !s.trustedProxies.contains(chain[i]) {
			return chain[i].String()
		}
	}
	// Every hop is a trusted proxy; fall back to the earliest entry.
	return chain[0].String()
}

func parseAddrPortOrAddr(value string) (netip.Addr, bool) {
	value = strings.TrimSpace(value)
	if ap, err := netip.ParseAddrPort(value); err == nil {
		return ap.Addr().Unmap(), true
	}
	if a, err := netip.ParseAddr(strings.Trim(value, "[]")); err == nil {
		return a.Unmap(), true
	}
	return netip.Addr{}, false
}

func parseHeaderAddr(value string) (netip.Addr, bool) {
	value = strings.TrimSpace(value)
	if value == "" {
		return netip.Addr{}, false
	}
	// Tolerate "ip:port" or "[ipv6]:port" forms some proxies emit.
	if a, ok := parseAddrPortOrAddr(value); ok {
		return a, true
	}
	if host, _, found := strings.Cut(value, "%"); found {
		value = host
	}
	if a, err := netip.ParseAddr(strings.Trim(value, "[]")); err == nil {
		return a.Unmap(), true
	}
	return netip.Addr{}, false
}
