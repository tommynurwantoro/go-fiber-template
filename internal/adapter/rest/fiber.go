package rest

import (
	"app/config"
	"app/internal/pkg/middleware"
	"sync"
	"time"

	"github.com/goccy/go-json"
	"github.com/gofiber/fiber/v2"
	"github.com/gofiber/fiber/v2/middleware/compress"
	"github.com/gofiber/fiber/v2/middleware/cors"
	"github.com/gofiber/fiber/v2/middleware/helmet"
	"github.com/gofiber/fiber/v2/middleware/requestid"
)

// AuthRoutePrefix is where the auth routes are mounted (see router.go). The rate
// limiter is attached to the same prefix, so the two must stay in sync.
const AuthRoutePrefix = "/auth"

const defaultShutdownTimeout = 15 * time.Second

type Fiber struct {
	*fiber.App
	Conf *config.Config `inject:"config"`

	// ClientIP resolves the client's IP for rate limiting, honouring http.proxy_header
	// only for requests from http.trusted_proxies. Set in Startup.
	ClientIP func(*fiber.Ctx) string

	shutdownOnce sync.Once
	shutdownErr  error
}

func (f *Fiber) Startup() error {
	trustedProxies, err := f.Conf.Http.TrustedProxyPrefixes()
	if err != nil {
		return err
	}
	f.ClientIP = middleware.ClientIP(f.Conf.Http.ProxyHeader, trustedProxies)

	f.App = fiber.New(fiber.Config{
		Prefork:       f.Conf.Http.Prefork,
		CaseSensitive: true,
		AppName:       f.Conf.AppName,
		// Copy request values instead of pointing into fasthttp's reused buffer, so a
		// string from BodyParser, Params, Query or a header stays valid after the
		// handler returns (background emails, caches, limiter keys).
		Immutable:    true,
		ErrorHandler: ErrorHandler(CodeMap, StatusMap),
		JSONEncoder:  json.Marshal,
		JSONDecoder:  json.Unmarshal,
		ReadTimeout:  f.Conf.Http.ReadTimeout,
		WriteTimeout: f.Conf.Http.WriteTimeout,
		ProxyHeader:  f.Conf.Http.ProxyHeader,
		// c.IP() (used in logs) only reads ProxyHeader for requests from our proxies.
		EnableTrustedProxyCheck: f.Conf.Http.ProxyHeader != "",
		TrustedProxies:          f.Conf.Http.TrustedProxies,
		EnableIPValidation:      true,
	})

	// Middleware setup. Recover goes first so a panic in any later middleware is caught.
	f.Use(middleware.RecoverConfig())
	f.Use(requestid.New(requestid.Config{
		ContextKey: "traceId",
	}))
	f.Use(AuthRoutePrefix, middleware.LimiterConfig(f.ClientIP), middleware.ResolveErrors)
	f.Use(helmet.New())
	f.Use(compress.New())
	f.Use(cors.New())
	f.Use(middleware.Log(CodeMap, StatusMap))

	return nil
}

// Shutdown stops accepting connections and waits for in-flight requests, up to
// http.shutdown_timeout. Safe to call more than once: bootstrap calls it before
// the container shuts down the database, and the container calls it again.
func (f *Fiber) Shutdown() error {
	f.shutdownOnce.Do(func() {
		f.shutdownErr = f.ShutdownWithTimeout(f.ShutdownTimeout())
	})
	return f.shutdownErr
}

// ShutdownTimeout is http.shutdown_timeout, or 15s when unset.
func (f *Fiber) ShutdownTimeout() time.Duration {
	if f.Conf.Http.ShutdownTimeout <= 0 {
		return defaultShutdownTimeout
	}
	return f.Conf.Http.ShutdownTimeout
}
