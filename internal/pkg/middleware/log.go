package middleware

import (
	"strings"
	"time"

	"app/internal/pkg/formatter"

	"github.com/goccy/go-json"
	"github.com/gofiber/fiber/v2"
	"github.com/tommynurwantoro/golog"
)

const redacted = "[REDACTED]"

// Headers never written to logs.
var sensitiveHeaders = map[string]struct{}{
	"authorization":       {},
	"proxy-authorization": {},
	"cookie":              {},
	"set-cookie":          {},
	"x-api-key":           {},
}

// JSON keys (compared case-insensitively) whose values are never written to logs.
var sensitiveKeys = map[string]struct{}{
	"password":      {},
	"new_password":  {},
	"old_password":  {},
	"token":         {},
	"access_token":  {},
	"refresh_token": {},
	"id_token":      {},
	"code":          {},
	"secret":        {},
	"client_secret": {},
}

// isSensitiveKey also matches any key containing "password", so a new password
// field (current_password, confirm_password, ...) is redacted without being listed.
func isSensitiveKey(k string) bool {
	lower := strings.ToLower(k)
	if _, ok := sensitiveKeys[lower]; ok {
		return true
	}
	return strings.Contains(lower, "password")
}

func Log(codeMap map[error]formatter.Status, statusMap map[error]int) fiber.Handler {
	return func(c *fiber.Ctx) error {
		startTime := time.Now()
		correlationID := c.Get("X-Correlation-ID")
		if correlationID != "" {
			c.Locals("traceId", correlationID)
		}

		// Set context value
		c.Locals("srcIP", c.Get("x-forwarded-for"))
		c.Locals("port", c.Port())
		c.Locals("path", c.Path())

		err := c.Next()

		if err != nil && strings.HasPrefix(err.Error(), "Cannot ") {
			return nil
		}

		if strings.HasPrefix(c.Path(), "/health-check") {
			return err
		}

		statusCode := formatter.Success
		httpStatus := c.Response().StatusCode()
		if err != nil {
			httpStatus = gethttpstatus(err, statusMap)
			statusCode = getcode(err, codeMap)
		}
		if httpStatus < 0 {
			httpStatus = 0
		}

		golog.TDR(golog.LogModel{
			Method:       c.Method(),
			Path:         c.Path(),
			Header:       redactHeaders(c),
			Request:      redactBody(c.Body()),
			HttpStatus:   uint64(httpStatus),
			StatusCode:   statusCode.String(),
			Response:     redactBody(c.Response().Body()),
			ResponseTime: time.Since(startTime),
			Error:        err,
		})

		return err
	}
}

func redactHeaders(c *fiber.Ctx) map[string]string {
	headers := make(map[string]string)
	for key, value := range c.Request().Header.All() {
		k := string(key)
		if _, ok := sensitiveHeaders[strings.ToLower(k)]; ok {
			headers[k] = redacted
			continue
		}
		headers[k] = string(value)
	}
	return headers
}

// redactBody returns a JSON body with sensitive values masked. Non-JSON bodies
// are not logged, only their size, because they cannot be inspected safely.
func redactBody(body []byte) any {
	if len(body) == 0 {
		return nil
	}

	var parsed any
	if err := json.Unmarshal(body, &parsed); err != nil {
		return map[string]int{"non_json_body_bytes": len(body)}
	}

	return redactValue(parsed)
}

func redactValue(v any) any {
	switch val := v.(type) {
	case map[string]any:
		for k, inner := range val {
			if isSensitiveKey(k) {
				val[k] = redacted
				continue
			}
			val[k] = redactValue(inner)
		}
		return val
	case []any:
		for i := range val {
			val[i] = redactValue(val[i])
		}
		return val
	default:
		return v
	}
}
