package config

import (
	"errors"
	"fmt"
	"net/netip"
	"strings"
	"time"

	"github.com/spf13/viper"
)

type Config struct {
	AppName     string         `mapstructure:"app_name"`
	AppVersion  string         `mapstructure:"app_version"`
	Environment string         `mapstructure:"environment"`
	Http        HttpConfig     `mapstructure:"http"`
	Log         LogConfig      `mapstructure:"log"`
	Database    DatabaseConfig `mapstructure:"database"`
	JWT         JWTConfig      `mapstructure:"jwt"`
	SMTP        SMTPConfig     `mapstructure:"smtp"`
	OAuth2      OAuth2Config   `mapstructure:"oauth2"`
}

type HttpConfig struct {
	Host         string        `mapstructure:"host"`
	Port         int           `mapstructure:"port"`
	WriteTimeout time.Duration `mapstructure:"write_timeout"`
	ReadTimeout  time.Duration `mapstructure:"read_timeout"`
	// ShutdownTimeout bounds how long in-flight requests may run after SIGTERM.
	ShutdownTimeout time.Duration `mapstructure:"shutdown_timeout"`
	// Prefork runs one process per CPU. Each child opens its own DB pool and keeps
	// its own in-memory rate limiter, so leave it off unless you account for that.
	Prefork bool `mapstructure:"prefork"`
	// ProxyHeader is the header holding the client IP chain (e.g. X-Forwarded-For)
	// when running behind a load balancer. Empty means use the TCP peer address.
	ProxyHeader string `mapstructure:"proxy_header"`
	// TrustedProxies lists the IPs or CIDRs of your own proxies; required with
	// ProxyHeader. The header is only read when the TCP peer is one of them, and the
	// client IP is the right-most address in it that is not (entries further left
	// are client-supplied). Env: HTTP_TRUSTED_PROXIES=10.0.0.0/8,192.168.1.10
	TrustedProxies []string `mapstructure:"trusted_proxies"`
}

// TrustedProxyPrefixes parses TrustedProxies. A bare IP becomes a single-address prefix.
func (h HttpConfig) TrustedProxyPrefixes() ([]netip.Prefix, error) {
	prefixes := make([]netip.Prefix, 0, len(h.TrustedProxies))
	for _, entry := range h.TrustedProxies {
		entry = strings.TrimSpace(entry)
		if entry == "" {
			continue
		}
		if strings.Contains(entry, "/") {
			prefix, err := netip.ParsePrefix(entry)
			if err != nil {
				return nil, fmt.Errorf("http.trusted_proxies: invalid CIDR %q", entry)
			}
			prefixes = append(prefixes, prefix.Masked())
			continue
		}
		addr, err := netip.ParseAddr(entry)
		if err != nil {
			return nil, fmt.Errorf("http.trusted_proxies: invalid IP %q", entry)
		}
		addr = addr.Unmap()
		prefixes = append(prefixes, netip.PrefixFrom(addr, addr.BitLen()))
	}
	return prefixes, nil
}

type LogConfig struct {
	FileLocation  string `mapstructure:"file_location"`
	FileMaxSize   int    `mapstructure:"file_max_size"`
	FileMaxBackup int    `mapstructure:"file_max_backup"`
	FileMaxAge    int    `mapstructure:"file_max_age"`
	Stdout        bool   `mapstructure:"stdout"`
}

type DatabaseConfig struct {
	Host            string        `mapstructure:"host"`
	Port            int           `mapstructure:"port"`
	Name            string        `mapstructure:"name"`
	User            string        `mapstructure:"user"`
	Password        string        `mapstructure:"password"`
	SSLMode         string        `mapstructure:"ssl_mode"`
	MaxIdleConn     int           `mapstructure:"max_idle_conn"`
	ConnMaxLifetime time.Duration `mapstructure:"conn_max_lifetime"`
	MaxOpenConn     int           `mapstructure:"max_open_conn"`
	// LogLevel for SQL logging: silent, error, warn or info. "error" logs failed
	// statements, "warn" also slow ones (over 200ms), "info" every statement.
	// Statements are logged with placeholders, never with their values.
	LogLevel string `mapstructure:"log_level"`
}

type JWTConfig struct {
	Secret              string        `mapstructure:"secret"`
	Expire              time.Duration `mapstructure:"expire"`
	RefreshExpire       int           `mapstructure:"refresh_expire"`
	ResetPasswordExpire time.Duration `mapstructure:"reset_password_expire"`
	VerifyEmailExpire   time.Duration `mapstructure:"verify_email_expire"`
}

type SMTPConfig struct {
	Host     string `mapstructure:"host"`
	Port     int    `mapstructure:"port"`
	Username string `mapstructure:"username"`
	Password string `mapstructure:"password"`
	From     string `mapstructure:"from"`
}

type OAuth2Config struct {
	GoogleClientID     string `mapstructure:"google_client_id"`
	GoogleClientSecret string `mapstructure:"google_client_secret"`
	RedirectURL        string `mapstructure:"redirect_url"`
}

func (c *Config) Load() {
	viper.AddConfigPath(".")
	viper.SetConfigName("config")
	viper.SetConfigType("yaml")

	err := viper.ReadInConfig()
	if err != nil {
		panic(fmt.Errorf("failed to read config file: %w", err))
	}

	// Setup environment variable mapping usinf struct tags
	viper.AutomaticEnv()

	viper.SetEnvKeyReplacer(strings.NewReplacer(".", "_"))

	err = viper.Unmarshal(c)
	if err != nil {
		panic(fmt.Errorf("failed to unmarshal config: %w", err))
	}

	if errValidate := c.Validate(); errValidate != nil {
		panic(fmt.Errorf("invalid config: %w", errValidate))
	}
}

const minProductionSecretLen = 32

// Validate fails fast on settings that would make the service insecure or broken.
func (c *Config) Validate() error {
	var errs []error

	if c.JWT.Secret == "" {
		errs = append(errs, errors.New("jwt.secret (JWT_SECRET) is required"))
	} else if c.Environment == "production" && len(c.JWT.Secret) < minProductionSecretLen {
		errs = append(errs, fmt.Errorf("jwt.secret must be at least %d characters in production", minProductionSecretLen))
	}
	if c.JWT.Expire <= 0 {
		errs = append(errs, errors.New("jwt.expire must be positive"))
	}
	if c.JWT.RefreshExpire <= 0 {
		errs = append(errs, errors.New("jwt.refresh_expire (days) must be positive"))
	}
	if c.Database.Host == "" || c.Database.Name == "" || c.Database.User == "" {
		errs = append(errs, errors.New("database.host, database.name and database.user are required"))
	}
	if c.Http.Port <= 0 {
		errs = append(errs, errors.New("http.port must be positive"))
	}
	if prefixes, err := c.Http.TrustedProxyPrefixes(); err != nil {
		errs = append(errs, err)
	} else if c.Http.ProxyHeader != "" && len(prefixes) == 0 {
		// Without it any client could set the header and pick its own rate-limit key.
		errs = append(errs, errors.New("http.trusted_proxies is required when http.proxy_header is set"))
	}

	return errors.Join(errs...)
}
