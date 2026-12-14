package middleware

import (
	"time"

	"app/internal/pkg/formatter"

	"github.com/gofiber/fiber/v2"
	"github.com/gofiber/fiber/v2/middleware/limiter"
)

func LimiterConfig() fiber.Handler {
	return limiter.New(limiter.Config{
		Max:        20,
		Expiration: 15 * time.Minute,
		LimitReached: func(c *fiber.Ctx) error {
			traceID, _ := c.Locals("traceId").(string)
			return c.Status(fiber.StatusTooManyRequests).JSON(
				formatter.NewErrorResponse(
					formatter.TooManyRequest,
					"Too many requests, please try again later",
					traceID,
				),
			)
		},
		SkipSuccessfulRequests: true,
	})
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
