package middleware

import (
	"time"

	"app/internal/pkg/formatter"

	"github.com/gofiber/fiber/v2"
	"github.com/gofiber/fiber/v2/middleware/limiter"
)

// LimiterConfig throttles failed requests (bad passwords, invalid tokens) per client,
// keyed by clientKey (see ClientIP).
func LimiterConfig(clientKey func(*fiber.Ctx) string) fiber.Handler {
	return limiter.New(limiter.Config{
		KeyGenerator:           clientKey,
		Max:                    20,
		Expiration:             15 * time.Minute,
		LimitReached:           tooManyRequests,
		SkipSuccessfulRequests: true,
	})
}

// EmailLimiterConfig throttles endpoints that send email, per client. It counts every
// request: these endpoints return 200 whether or not a mail went out, so
// LimiterConfig would never count them. Create it once and share the handler
// across routes so the budget is shared too.
func EmailLimiterConfig(clientKey func(*fiber.Ctx) string) fiber.Handler {
	return limiter.New(limiter.Config{
		KeyGenerator: clientKey,
		Max:          5,
		Expiration:   15 * time.Minute,
		LimitReached: tooManyRequests,
	})
}

func tooManyRequests(c *fiber.Ctx) error {
	traceID, _ := c.Locals("traceId").(string)
	return c.Status(fiber.StatusTooManyRequests).JSON(
		formatter.NewErrorResponse(
			formatter.TooManyRequest,
			"Too many requests, please try again later",
			traceID,
		),
	)
}

// ResolveErrors runs the app's ErrorHandler as soon as a downstream handler
// returns an error, so the response status is final when outer middleware reads it.
// Register it directly after LimiterConfig: the limiter's SkipSuccessfulRequests
// checks c.Response().StatusCode() right after c.Next(), and without this every
// returned error (failed login, ...) still looks like a 200 and is not counted.
func ResolveErrors(c *fiber.Ctx) error {
	if err := c.Next(); err != nil {
		return c.App().ErrorHandler(c, err)
	}
	return nil
}
