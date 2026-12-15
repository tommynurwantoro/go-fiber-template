package middleware

import (
	"app/config"
	"app/internal/application/service"
	"app/internal/domain"
	"app/internal/domain/myerrors"
	"app/internal/pkg/token"
	"errors"
	"strings"

	"github.com/gofiber/fiber/v2"
	"github.com/tommynurwantoro/golog"
)

type Auth interface {
	JWTAuth(requiredRights ...string) fiber.Handler
}

type AuthImpl struct {
	Conf        *config.Config      `inject:"config"`
	UserService service.UserService `inject:"userService"`
}

// JWTAuth requires a valid access token and stores the *domain.User in c.Locals("user").
// With requiredRights, the user's role must hold all of them, unless the route's
// :userId param is the caller's own ID (users may act on their own record).
func (a *AuthImpl) JWTAuth(requiredRights ...string) fiber.Handler {
	return func(c *fiber.Ctx) error {
		rawToken, ok := bearerToken(c.Get(fiber.HeaderAuthorization))
		if !ok {
			return myerrors.ErrInvalidToken
		}

		claims, err := token.Parse(rawToken, a.Conf.JWT.Secret, domain.TokenTypeAccess.String())
		if err != nil {
			return myerrors.ErrInvalidToken
		}
		userID := claims.Subject

		user, err := a.UserService.GetUserByID(c.UserContext(), userID)
		if err != nil {
			if errors.Is(err, myerrors.ErrUserNotFound) {
				// Token is valid but the account was deleted.
				return myerrors.ErrInvalidToken
			}
			golog.Error("Error getting user by id", err)
			return myerrors.ErrGetUserFailed
		}

		// Issued before a password reset or account takeover signed the user out.
		if claims.Version != user.TokenVersion {
			return myerrors.ErrInvalidToken
		}

		c.Locals("user", user)

		if len(requiredRights) > 0 &&
			!hasAllRights(config.RoleRights[user.Role], requiredRights) &&
			c.Params("userId") != userID {
			return fiber.NewError(fiber.StatusForbidden, "you don't have permission to access this resource")
		}

		return c.Next()
	}
}

func bearerToken(header string) (string, bool) {
	const prefix = "bearer "
	if len(header) <= len(prefix) || !strings.EqualFold(header[:len(prefix)], prefix) {
		return "", false
	}
	tok := strings.TrimSpace(header[len(prefix):])
	return tok, tok != ""
}

func hasAllRights(userRights, requiredRights []string) bool {
	rightSet := make(map[string]struct{}, len(userRights))
	for _, right := range userRights {
		rightSet[right] = struct{}{}
	}

	for _, right := range requiredRights {
		if _, exists := rightSet[right]; !exists {
			return false
		}
	}
	return true
}
