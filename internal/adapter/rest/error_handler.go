package rest

import (
	"errors"
	"strings"

	"app/internal/pkg/formatter"
	"app/internal/pkg/validator"

	"github.com/gofiber/fiber/v2"
	"github.com/tommynurwantoro/golog"
)

func ErrorHandler(codeMap map[error]formatter.Status, statusMap map[error]int) fiber.ErrorHandler {
	return func(c *fiber.Ctx, err error) error {
		message := err.Error()
		errList := make(map[string]any, 0)

		// if error is a validator.MapValidationError
		var validationErr *validator.MapValidationError
		if errors.As(err, &validationErr) {
			message, errList = makeErrorMap(validationErr.Error())
			err = fiber.ErrBadRequest
		}

		// Retrieve the custom status code if it's a *fiber.Error
		var httpStatus int
		var e *fiber.Error
		if errors.As(err, &e) {
			httpStatus = e.Code
		} else {
			httpStatus = gethttpstatus(err, statusMap)
		}

		c.Set(fiber.HeaderContentType, fiber.MIMEApplicationJSON)
		c.Status(httpStatus)

		code := getcode(err, codeMap)
		traceID, ok := c.Locals("traceId").(string)
		if !ok {
			traceID = ""
		}

		// Unexpected errors can carry driver, network or library details: log them,
		// return a generic message. Mapped domain errors are safe to show.
		if httpStatus >= fiber.StatusInternalServerError && code == formatter.InternalServerError {
			golog.Error("Unhandled error", err)
			message = "Internal server error"
		}

		if len(errList) > 0 {
			return c.JSON(formatter.NewErrorResponseList(code, message, traceID, errList))
		}

		return c.JSON(formatter.NewErrorResponse(code, message, traceID))
	}
}

func makeErrorMap(er string) (string, map[string]any) {
	err := make(map[string]any, 0)
	message := ""
	errorMsg := strings.Split(er, ";")
	for _, msg := range errorMsg {
		errorList := strings.Split(msg, ":")

		message = strings.Join(errorList[1:], ":")
		if len(errorList) > 2 {
			err[errorList[0]] = strings.Join(errorList[1:], ":")
		} else {
			err[errorList[0]] = errorList[1]
		}
	}

	return message, err
}

func getcode(err error, codeMap map[error]formatter.Status) formatter.Status {
	var validationErr *validator.MapValidationError
	if errors.As(err, &validationErr) {
		return formatter.InvalidRequest
	}
	for key, val := range codeMap {
		if errors.Is(err, key) {
			return val
		}
	}
	var fiberErr *fiber.Error
	if errors.As(err, &fiberErr) {
		return formatter.StatusFromHTTP(fiberErr.Code)
	}

	return formatter.InternalServerError
}

func gethttpstatus(err error, statusMap map[error]int) int {
	var validationErr *validator.MapValidationError
	if errors.As(err, &validationErr) {
		return fiber.StatusBadRequest
	}
	var errFiber *fiber.Error
	if errors.As(err, &errFiber) {
		return errFiber.Code
	}
	for key, val := range statusMap {
		if errors.Is(err, key) {
			return val
		}
	}

	return fiber.StatusInternalServerError
}
