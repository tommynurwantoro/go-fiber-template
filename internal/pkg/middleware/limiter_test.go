package middleware

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gofiber/fiber/v2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const limiterMax = 20

func newLimitedApp() *fiber.App {
	app := fiber.New(fiber.Config{ErrorHandler: func(c *fiber.Ctx, err error) error {
		return c.SendStatus(fiber.StatusUnauthorized)
	}})
	app.Use("/auth", LimiterConfig(), ResolveErrors)
	app.Post("/auth/login", func(c *fiber.Ctx) error {
		if c.Query("ok") == "1" {
			return c.SendStatus(fiber.StatusOK)
		}
		return errors.New("invalid email or password") // returned, not written
	})
	return app
}

func post(t *testing.T, app *fiber.App, path string) int {
	t.Helper()
	resp, err := app.Test(httptest.NewRequest(http.MethodPost, path, nil))
	require.NoError(t, err)
	_ = resp.Body.Close()
	return resp.StatusCode
}

// Regression: returned errors used to look like 200s to SkipSuccessfulRequests, so
// failed logins were never counted and the limiter never fired.
func TestLimiter_CountsReturnedErrors(t *testing.T) {
	app := newLimitedApp()
	for i := range limiterMax {
		require.Equal(t, fiber.StatusUnauthorized, post(t, app, "/auth/login"), "attempt %d", i+1)
	}
	assert.Equal(t, fiber.StatusTooManyRequests, post(t, app, "/auth/login"))
}

func TestLimiter_SkipsSuccessfulRequests(t *testing.T) {
	app := newLimitedApp()
	for range limiterMax + 5 {
		require.Equal(t, fiber.StatusOK, post(t, app, "/auth/login?ok=1"))
	}
	assert.Equal(t, fiber.StatusUnauthorized, post(t, app, "/auth/login"))
}
