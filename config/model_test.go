package config

import (
	"net/netip"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func validConfig() Config {
	return Config{
		Http:     HttpConfig{Port: 8888},
		Database: DatabaseConfig{Host: "db", Name: "app", User: "app"},
		JWT:      JWTConfig{Secret: "secret", Expire: time.Minute, RefreshExpire: 1},
	}
}

func TestValidate_ProxyHeaderRequiresTrustedProxies(t *testing.T) {
	c := validConfig()
	require.NoError(t, c.Validate())

	c.Http.ProxyHeader = "X-Forwarded-For"
	assert.ErrorContains(t, c.Validate(), "http.trusted_proxies is required")

	c.Http.TrustedProxies = []string{"10.0.0.0/8"}
	assert.NoError(t, c.Validate())

	c.Http.TrustedProxies = []string{"10.0.0.0/33"}
	assert.ErrorContains(t, c.Validate(), "invalid CIDR")
}

func TestTrustedProxyPrefixes(t *testing.T) {
	h := HttpConfig{TrustedProxies: []string{" 10.0.0.0/8 ", "192.0.2.7", "2001:db8::/32", "::ffff:198.51.100.1", ""}}

	got, err := h.TrustedProxyPrefixes()

	require.NoError(t, err)
	assert.Equal(t, []netip.Prefix{
		netip.MustParsePrefix("10.0.0.0/8"),
		netip.MustParsePrefix("192.0.2.7/32"),
		netip.MustParsePrefix("2001:db8::/32"),
		netip.MustParsePrefix("198.51.100.1/32"),
	}, got)

	_, err = HttpConfig{TrustedProxies: []string{"proxy.internal"}}.TrustedProxyPrefixes()
	assert.ErrorContains(t, err, "invalid IP")
}
