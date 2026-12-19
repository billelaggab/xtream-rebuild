package api

import (
	"net/http/httptest"
	"testing"

	"xtream-rebuild/internal/platform/config"
)

func TestClientIPTrustedProxyHandling(t *testing.T) {
	newServer := func(trusted []string) *Server {
		return New(nil, config.Config{TrustedProxies: trusted})
	}

	t.Run("untrusted peer ignores spoofed headers", func(t *testing.T) {
		s := newServer([]string{"172.16.0.0/12"})
		req := httptest.NewRequest("GET", "/player_api.php", nil)
		req.RemoteAddr = "203.0.113.10:5555"
		req.Header.Set("X-Forwarded-For", "198.51.100.7")
		req.Header.Set("X-Real-IP", "198.51.100.8")
		if got := s.clientIP(req); got != "203.0.113.10" {
			t.Fatalf("untrusted peer spoofed client IP: got %q", got)
		}
	})

	t.Run("trusted proxy uses rightmost untrusted hop", func(t *testing.T) {
		s := newServer([]string{"172.16.0.0/12"})
		req := httptest.NewRequest("GET", "/player_api.php", nil)
		req.RemoteAddr = "172.18.0.2:44444"
		// The client injected 8.8.8.8; nginx appended the real client address.
		req.Header.Set("X-Forwarded-For", "8.8.8.8, 198.51.100.7")
		if got := s.clientIP(req); got != "198.51.100.7" {
			t.Fatalf("expected real client behind trusted proxy, got %q", got)
		}
	})

	t.Run("trusted proxy chain skips trusted hops", func(t *testing.T) {
		s := newServer([]string{"172.16.0.0/12"})
		req := httptest.NewRequest("GET", "/player_api.php", nil)
		req.RemoteAddr = "172.18.0.2:44444"
		req.Header.Set("X-Forwarded-For", "203.0.113.99, 198.51.100.7, 172.18.0.3")
		if got := s.clientIP(req); got != "198.51.100.7" {
			t.Fatalf("expected 198.51.100.7, got %q", got)
		}
	})

	t.Run("trusted proxy falls back to X-Real-IP", func(t *testing.T) {
		s := newServer([]string{"172.16.0.0/12"})
		req := httptest.NewRequest("GET", "/player_api.php", nil)
		req.RemoteAddr = "172.18.0.2:44444"
		req.Header.Set("X-Real-IP", "198.51.100.9")
		if got := s.clientIP(req); got != "198.51.100.9" {
			t.Fatalf("expected X-Real-IP fallback, got %q", got)
		}
	})

	t.Run("none disables proxy headers and loopback default trusts them", func(t *testing.T) {
		none := newServer([]string{"none"})
		req := httptest.NewRequest("GET", "/player_api.php", nil)
		req.RemoteAddr = "127.0.0.1:1234"
		req.Header.Set("X-Forwarded-For", "198.51.100.7")
		if got := none.clientIP(req); got != "127.0.0.1" {
			t.Fatalf("expected no trusted proxies to ignore headers, got %q", got)
		}
		def := New(nil, config.Config{})
		if got := def.clientIP(req); got != "198.51.100.7" {
			t.Fatalf("expected default loopback trust to honour XFF, got %q", got)
		}
	})

	t.Run("ipv6 peers and headers", func(t *testing.T) {
		s := newServer([]string{"::1/128"})
		req := httptest.NewRequest("GET", "/player_api.php", nil)
		req.RemoteAddr = "[::1]:1234"
		req.Header.Set("X-Forwarded-For", "2001:db8::2")
		if got := s.clientIP(req); got != "2001:db8::2" {
			t.Fatalf("expected ipv6 client, got %q", got)
		}
		req.RemoteAddr = "[2001:db8::1]:443"
		if got := s.clientIP(req); got != "2001:db8::1" {
			t.Fatalf("expected bare ipv6 peer, got %q", got)
		}
	})

	t.Run("invalid header entries are ignored", func(t *testing.T) {
		s := newServer([]string{"172.16.0.0/12"})
		req := httptest.NewRequest("GET", "/player_api.php", nil)
		req.RemoteAddr = "172.18.0.2:44444"
		req.Header.Set("X-Forwarded-For", "not-an-ip, , 198.51.100.11:8452")
		if got := s.clientIP(req); got != "198.51.100.11" {
			t.Fatalf("expected sanitized client address, got %q", got)
		}
	})
}
