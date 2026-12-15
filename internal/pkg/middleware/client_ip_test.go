package middleware

import (
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"testing"

	"github.com/gofiber/fiber/v2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func prefixes(t *testing.T, cidrs ...string) []netip.Prefix {
	t.Helper()
	out := make([]netip.Prefix, 0, len(cidrs))
	for _, c := range cidrs {
		out = append(out, netip.MustParsePrefix(c))
	}
	return out
}

func TestResolveClientIP(t *testing.T) {
	trusted := prefixes(t, "10.0.0.0/8", "192.0.2.7/32")
	proxy := net.ParseIP("10.0.0.5")

	tests := []struct {
		name   string
		peer   net.IP
		header string
		want   string
	}{
		{"no header uses peer", proxy, "", "10.0.0.5"},
		{"untrusted peer ignores header", net.ParseIP("203.0.113.9"), "1.1.1.1", "203.0.113.9"},
		{"single hop", proxy, "198.51.100.4", "198.51.100.4"},
		{"client spoof on the left is ignored", proxy, "6.6.6.6, 198.51.100.4", "198.51.100.4"},
		{"skips our own proxy hops", proxy, "6.6.6.6, 198.51.100.4, 192.0.2.7, 10.1.2.3", "198.51.100.4"},
		{"hop with port", proxy, "6.6.6.6, 198.51.100.4:51234", "198.51.100.4"},
		{"ipv6 hop with port", proxy, "[2001:db8::1]:443", "2001:db8::1"},
		{"garbage where our proxy wrote falls back to peer", proxy, "198.51.100.4, not-an-ip", "10.0.0.5"},
		{"only proxies", proxy, "10.9.9.9, 192.0.2.7", "10.0.0.5"},
		{"ipv4-mapped peer", net.ParseIP("::ffff:10.0.0.5"), "198.51.100.4", "198.51.100.4"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, resolveClientIP(tc.peer, tc.header, trusted))
		})
	}
}

// Regression: only the first header line was read. A proxy that adds its own line
// (HAProxy `option forwardfor`) left the client's spoofed line as the whole list.
func TestClientIP_ReadsEveryHeaderLine(t *testing.T) {
	key := ClientIP(fiber.HeaderXForwardedFor, prefixes(t, "0.0.0.0/32"))
	app := fiber.New()
	app.Get("/", func(c *fiber.Ctx) error { return c.SendString(key(c)) })

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Add(fiber.HeaderXForwardedFor, "6.6.6.6")      // from the client
	req.Header.Add(fiber.HeaderXForwardedFor, "198.51.100.4") // added by the proxy
	resp, err := app.Test(req)
	require.NoError(t, err)
	body, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	_ = resp.Body.Close()

	assert.Equal(t, "198.51.100.4", string(body))
}

// Regression: with a proxy header configured, the limiter was keyed on c.IP(), the
// raw (client-controlled) header, so a new spoofed value per request was a new bucket.
func TestLimiter_SpoofedForwardedForDoesNotResetTheBudget(t *testing.T) {
	// app.Test connections come from 0.0.0.0: treat that as our load balancer.
	key := ClientIP(fiber.HeaderXForwardedFor, prefixes(t, "0.0.0.0/32"))

	// Same proxy settings as rest.Fiber, so c.IP() behaves as in production.
	app := fiber.New(fiber.Config{
		ProxyHeader:             fiber.HeaderXForwardedFor,
		EnableTrustedProxyCheck: true,
		TrustedProxies:          []string{"0.0.0.0"},
		EnableIPValidation:      true,
		ErrorHandler: func(c *fiber.Ctx, _ error) error {
			return c.SendStatus(fiber.StatusUnauthorized)
		},
	})
	app.Use("/auth", LimiterConfig(key), ResolveErrors)
	app.Post("/auth/login", func(*fiber.Ctx) error { return errors.New("bad password") })

	send := func(i int) int {
		req := httptest.NewRequest(http.MethodPost, "/auth/login", nil)
		// The client rotates its own value; the load balancer appends the real address.
		req.Header.Set(fiber.HeaderXForwardedFor, fmt.Sprintf("10.0.%d.%d, 198.51.100.4", i/250, i%250))
		resp, err := app.Test(req)
		require.NoError(t, err)
		_ = resp.Body.Close()
		return resp.StatusCode
	}

	for i := range limiterMax {
		require.Equal(t, fiber.StatusUnauthorized, send(i), "attempt %d", i+1)
	}
	assert.Equal(t, fiber.StatusTooManyRequests, send(limiterMax))
}
