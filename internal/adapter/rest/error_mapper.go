package rest

import (
	"app/internal/domain/myerrors"
	"app/internal/pkg/formatter"

	"github.com/gofiber/fiber/v2"
)

var CodeMap = map[error]formatter.Status{
	// Fiber errors
	myerrors.ErrInvalidRequest: formatter.InvalidRequest,

	// Token errors
	myerrors.ErrInvalidToken:       formatter.Unauthorized,
	myerrors.ErrInvalidTokenClaims: formatter.Unauthorized,
	myerrors.ErrInvalidTokenType:   formatter.Unauthorized,
	myerrors.ErrInvalidTokenUserID: formatter.Unauthorized,
	myerrors.ErrTokenNotFound:      formatter.DataNotFound,

	// User errors
	myerrors.ErrUserNotFound:            formatter.DataNotFound,
	myerrors.ErrEmailAlreadyInUse:       formatter.DataConflict,
	myerrors.ErrInvalidEmailOrPassword:  formatter.Unauthorized,
	myerrors.ErrInvalidPassword:         formatter.Unauthorized,
	myerrors.ErrCurrentPasswordRequired: formatter.InvalidRequest,
	myerrors.ErrWrongCurrentPassword:    formatter.Unauthorized,
	myerrors.ErrPasswordNotSet:          formatter.Unauthorized,

	// Auth / OAuth errors
	myerrors.ErrOAuthStateMismatch:       formatter.Unauthorized,
	myerrors.ErrOAuthFailed:              formatter.Unauthorized,
	myerrors.ErrProviderEmailNotVerified: formatter.Unauthorized,
	myerrors.ErrResetPasswordCooldown:    formatter.TooManyRequest,
}

var StatusMap = map[error]int{
	// Fiber errors
	myerrors.ErrInvalidRequest: fiber.StatusBadRequest,

	// Token errors
	myerrors.ErrInvalidToken:       fiber.StatusUnauthorized,
	myerrors.ErrInvalidTokenClaims: fiber.StatusUnauthorized,
	myerrors.ErrInvalidTokenType:   fiber.StatusUnauthorized,
	myerrors.ErrInvalidTokenUserID: fiber.StatusUnauthorized,
	myerrors.ErrTokenNotFound:      fiber.StatusNotFound,

	// User errors
	myerrors.ErrUserNotFound:           fiber.StatusNotFound,
	myerrors.ErrEmailAlreadyInUse:      fiber.StatusConflict,
	myerrors.ErrInvalidEmailOrPassword: fiber.StatusUnauthorized,
	myerrors.ErrInvalidPassword:        fiber.StatusUnauthorized,
	// A wrong current password is 403, not 401: the access token itself is fine,
	// and clients usually treat 401 as "log out".
	myerrors.ErrCurrentPasswordRequired: fiber.StatusBadRequest,
	myerrors.ErrWrongCurrentPassword:    fiber.StatusForbidden,
	myerrors.ErrPasswordNotSet:          fiber.StatusForbidden,

	// Auth / OAuth errors
	myerrors.ErrOAuthStateMismatch:       fiber.StatusUnauthorized,
	myerrors.ErrOAuthFailed:              fiber.StatusUnauthorized,
	myerrors.ErrProviderEmailNotVerified: fiber.StatusForbidden,
	// Never returned to clients (forgot-password always answers 200), mapped for safety.
	myerrors.ErrResetPasswordCooldown: fiber.StatusTooManyRequests,
}
