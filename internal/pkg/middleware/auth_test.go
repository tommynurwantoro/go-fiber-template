package middleware

import (
	"app/config"
	"app/internal/application/service/mocks"
	"app/internal/domain"
	"app/internal/domain/myerrors"
	"app/internal/pkg/token"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

const authTestSecret = "test-secret-key-for-unit-testing"

// statusOnlyErrorHandler mirrors the status mapping of rest.ErrorHandler for the
// errors JWTAuth returns (rest cannot be imported here: it imports this package).
func statusOnlyErrorHandler(c *fiber.Ctx, err error) error {
	var fe *fiber.Error
	switch {
	case errors.As(err, &fe):
		return c.SendStatus(fe.Code)
	case errors.Is(err, myerrors.ErrInvalidToken):
		return c.SendStatus(fiber.StatusUnauthorized)
	default:
		return c.SendStatus(fiber.StatusInternalServerError)
	}
}

func newAuthApp(t *testing.T, users *mocks.MockUserService, rights ...string) *fiber.App {
	t.Helper()
	mw := &AuthImpl{
		Conf:        &config.Config{JWT: config.JWTConfig{Secret: authTestSecret}},
		UserService: users,
	}
	app := fiber.New(fiber.Config{ErrorHandler: statusOnlyErrorHandler})
	app.Get("/users/:userId", mw.JWTAuth(rights...), func(c *fiber.Ctx) error {
		u, ok := c.Locals("user").(*domain.User)
		if !ok || u == nil {
			return c.SendStatus(fiber.StatusTeapot)
		}
		return c.SendString(u.ID.String())
	})
	return app
}

func signAccess(t *testing.T, userID uuid.UUID, tokenType domain.TokenType, expires time.Time) string {
	t.Helper()
	tok, err := token.Sign(userID.String(), tokenType.String(), expires, authTestSecret)
	require.NoError(t, err)
	return tok
}

func doGet(t *testing.T, app *fiber.App, path, authHeader string) int {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, path, nil)
	if authHeader != "" {
		req.Header.Set(fiber.HeaderAuthorization, authHeader)
	}
	resp, err := app.Test(req)
	require.NoError(t, err)
	defer resp.Body.Close()
	return resp.StatusCode
}

func TestJWTAuth_RejectsBadCredentials(t *testing.T) {
	ctrl := gomock.NewController(t)
	app := newAuthApp(t, mocks.NewMockUserService(ctrl)) // no DB lookup expected
	id := uuid.New()

	cases := map[string]string{
		"missing header": "",
		"not bearer":     "Basic abc",
		"empty bearer":   "Bearer ",
		"garbage":        "Bearer not-a-jwt",
		"expired":        "Bearer " + signAccess(t, id, domain.TokenTypeAccess, time.Now().Add(-time.Minute)),
		"refresh token":  "Bearer " + signAccess(t, id, domain.TokenTypeRefresh, time.Now().Add(time.Hour)),
	}
	for name, header := range cases {
		assert.Equal(t, fiber.StatusUnauthorized, doGet(t, app, "/users/"+uuid.NewString(), header), name)
	}
}

// Regression: a valid token for a deleted user used to dereference a nil user and panic.
func TestJWTAuth_DeletedUserIsUnauthorized(t *testing.T) {
	ctrl := gomock.NewController(t)
	users := mocks.NewMockUserService(ctrl)
	id := uuid.New()
	users.EXPECT().GetUserByID(gomock.Any(), id.String()).Return(nil, myerrors.ErrUserNotFound)

	app := newAuthApp(t, users, "getUsers")
	got := doGet(t, app, "/users/"+uuid.NewString(), "Bearer "+signAccess(t, id, domain.TokenTypeAccess, time.Now().Add(time.Hour)))
	assert.Equal(t, fiber.StatusUnauthorized, got)
}

func TestJWTAuth_Rights(t *testing.T) {
	id := uuid.New()
	header := "Bearer " + signAccess(t, id, domain.TokenTypeAccess, time.Now().Add(time.Hour))

	tests := []struct {
		name   string
		role   string
		path   string
		status int
	}{
		{"admin has right", "admin", "/users/" + uuid.NewString(), fiber.StatusOK},
		{"user lacks right", "user", "/users/" + uuid.NewString(), fiber.StatusForbidden},
		{"user on own record", "user", "/users/" + id.String(), fiber.StatusOK},
		{"unknown role", "ghost", "/users/" + uuid.NewString(), fiber.StatusForbidden},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			ctrl := gomock.NewController(t)
			users := mocks.NewMockUserService(ctrl)
			users.EXPECT().GetUserByID(gomock.Any(), id.String()).Return(&domain.User{ID: id, Role: tc.role}, nil)

			app := newAuthApp(t, users, "getUsers")
			assert.Equal(t, tc.status, doGet(t, app, tc.path, header))
		})
	}
}

func TestJWTAuth_CaseInsensitiveScheme(t *testing.T) {
	ctrl := gomock.NewController(t)
	users := mocks.NewMockUserService(ctrl)
	id := uuid.New()
	users.EXPECT().GetUserByID(gomock.Any(), id.String()).Return(&domain.User{ID: id, Role: "user"}, nil)

	app := newAuthApp(t, users)
	got := doGet(t, app, "/users/x", "bearer "+signAccess(t, id, domain.TokenTypeAccess, time.Now().Add(time.Hour)))
	assert.Equal(t, fiber.StatusOK, got)
}

// Regression: a password reset or account takeover deleted refresh tokens but left
// already-issued access tokens working until they expired.
func TestJWTAuth_RejectsTokensFromAnOlderTokenVersion(t *testing.T) {
	id := uuid.New()
	sign := func(version int) string {
		tok, err := token.SignWith(id.String(), domain.TokenTypeAccess.String(), time.Now().Add(time.Hour),
			authTestSecret, token.Extra{Version: version})
		require.NoError(t, err)
		return "Bearer " + tok
	}

	for name, tc := range map[string]struct {
		tokenVersion, userVersion, status int
	}{
		"current version": {2, 2, fiber.StatusOK},
		"older version":   {1, 2, fiber.StatusUnauthorized},
		"pre-upgrade":     {0, 1, fiber.StatusUnauthorized},
	} {
		t.Run(name, func(t *testing.T) {
			ctrl := gomock.NewController(t)
			users := mocks.NewMockUserService(ctrl)
			users.EXPECT().GetUserByID(gomock.Any(), id.String()).
				Return(&domain.User{ID: id, Role: "user", TokenVersion: tc.userVersion}, nil)

			app := newAuthApp(t, users)
			assert.Equal(t, tc.status, doGet(t, app, "/users/"+id.String(), sign(tc.tokenVersion)))
		})
	}
}
