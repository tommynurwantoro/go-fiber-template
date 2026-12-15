package handler

import (
	"app/config"
	emailMocks "app/internal/adapter/email/mocks"
	"app/internal/adapter/oauth"
	oauthMocks "app/internal/adapter/oauth/mocks"
	"app/internal/adapter/rest"
	"app/internal/application/model"
	"app/internal/application/service/mocks"
	"app/internal/domain"
	"app/internal/domain/myerrors"
	"app/internal/pkg/validator"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

type handlerDeps struct {
	auth   *mocks.MockAuthService
	tokens *mocks.MockTokenService
	users  *mocks.MockUserService
	email  *emailMocks.MockEmailAdapter
	google *oauthMocks.MockGoogleAdapter

	// pending holds background work the handler scheduled; flush runs it.
	pending []func()
}

func (d *handlerDeps) runBackground(task func()) { d.pending = append(d.pending, task) }

func (d *handlerDeps) flush() {
	for _, task := range d.pending {
		task()
	}
	d.pending = nil
}

func newDeps(t *testing.T) *handlerDeps {
	ctrl := gomock.NewController(t)
	return &handlerDeps{
		auth:   mocks.NewMockAuthService(ctrl),
		tokens: mocks.NewMockTokenService(ctrl),
		users:  mocks.NewMockUserService(ctrl),
		email:  emailMocks.NewMockEmailAdapter(ctrl),
		google: oauthMocks.NewMockGoogleAdapter(ctrl),
	}
}

// newApp wires handlers onto a Fiber app with the real error handler. currentUser,
// when set, is placed in Locals the way JWTAuth does.
func newApp(d *handlerDeps, currentUser *domain.User) *fiber.App {
	authH := &AuthHandlerImpl{
		Conf:          &config.Config{Environment: "production"},
		AuthService:   d.auth,
		EmailAdapter:  d.email,
		GoogleAdapter: d.google,
		TokenService:  d.tokens,
		UserService:   d.users,
		Validator:     validator.NewGoValidator(),
		background:    d.runBackground,
	}
	userH := &UserHandlerImpl{UserService: d.users, TokenService: d.tokens}

	app := fiber.New(fiber.Config{ErrorHandler: rest.ErrorHandler(rest.CodeMap, rest.StatusMap)})
	withUser := func(c *fiber.Ctx) error {
		if currentUser != nil {
			c.Locals("user", currentUser)
		}
		return c.Next()
	}
	app.Get("/auth/google", authH.GoogleLogin)
	app.Get("/auth/google-callback", authH.GoogleCallback)
	app.Post("/auth/register", authH.Register)
	app.Post("/auth/forgot-password", authH.ForgotPassword)
	app.Post("/auth/send-verification-email", withUser, authH.SendVerificationEmail)
	app.Patch("/v1/users/:userId", withUser, userH.UpdateUser)
	return app
}

type apiResponse struct {
	Status  string `json:"status"`
	Message string `json:"message"`
}

func do(t *testing.T, app *fiber.App, req *http.Request) (*http.Response, apiResponse) {
	t.Helper()
	resp, err := app.Test(req)
	require.NoError(t, err)
	body, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	_ = resp.Body.Close()
	var parsed apiResponse
	_ = json.Unmarshal(body, &parsed)
	return resp, parsed
}

func jsonReq(method, path, body string) *http.Request {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set(fiber.HeaderContentType, fiber.MIMEApplicationJSON)
	return req
}

// ==================== Google OAuth ====================

func TestGoogleLogin_SetsHardenedStateCookie(t *testing.T) {
	d := newDeps(t)
	d.google.EXPECT().AuthCodeURL(gomock.Any()).Return("https://accounts.google.com/o/oauth2/auth?x=y")

	resp, _ := do(t, newApp(d, nil), httptest.NewRequest(http.MethodGet, "/auth/google", nil))

	assert.Equal(t, fiber.StatusSeeOther, resp.StatusCode)
	cookie := resp.Header.Get(fiber.HeaderSetCookie)
	assert.Contains(t, cookie, "oauth_state=")
	assert.Contains(t, strings.ToLower(cookie), "httponly")
	assert.Contains(t, strings.ToLower(cookie), "secure")
	assert.Contains(t, strings.ToLower(cookie), "samesite=lax")
}

// Regression: an empty state with no cookie used to pass the CSRF check ("" == "").
func TestGoogleCallback_RejectsMissingOrMismatchedState(t *testing.T) {
	cases := map[string]struct{ query, cookie string }{
		"no state, no cookie": {"/auth/google-callback?code=c", ""},
		"state, no cookie":    {"/auth/google-callback?code=c&state=abc", ""},
		"cookie, no state":    {"/auth/google-callback?code=c", "abc"},
		"mismatch":            {"/auth/google-callback?code=c&state=abc", "xyz"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			d := newDeps(t) // no adapter or service calls expected
			req := httptest.NewRequest(http.MethodGet, tc.query, nil)
			if tc.cookie != "" {
				req.AddCookie(&http.Cookie{Name: "oauth_state", Value: tc.cookie})
			}
			resp, body := do(t, newApp(d, nil), req)
			assert.Equal(t, fiber.StatusUnauthorized, resp.StatusCode)
			assert.Equal(t, "APP07", body.Status)
		})
	}
}

func TestGoogleCallback_ProviderFailureIsGeneric(t *testing.T) {
	d := newDeps(t)
	d.google.EXPECT().GetUserInfo(gomock.Any(), "c").Return(nil, errors.New("oauth2: invalid_grant secret detail"))

	req := httptest.NewRequest(http.MethodGet, "/auth/google-callback?code=c&state=s1", nil)
	req.AddCookie(&http.Cookie{Name: "oauth_state", Value: "s1"})
	resp, body := do(t, newApp(d, nil), req)

	assert.Equal(t, fiber.StatusUnauthorized, resp.StatusCode)
	assert.NotContains(t, body.Message, "secret detail")
}

func TestGoogleCallback_Success(t *testing.T) {
	d := newDeps(t)
	googleUser := &domain.User{ID: uuid.New(), TokenVersion: 3}
	d.google.EXPECT().GetUserInfo(gomock.Any(), "c").
		Return(&oauth.GoogleUserInfo{Email: "g@example.com", Name: "G", VerifiedEmail: true}, nil)
	d.users.EXPECT().CreateGoogleUser(gomock.Any(), &model.CreateGoogleUserRequest{
		Name: "G", Email: "g@example.com", VerifiedEmail: true,
	}).Return(googleUser, nil)
	// Tokens are issued for the user CreateGoogleUser returned (it carries the token version).
	d.tokens.EXPECT().GenerateAuthTokens(gomock.Any(), googleUser).Return(
		&domain.Token{Token: "a", Expires: time.Now()}, &domain.Token{Token: "r", Expires: time.Now()}, nil,
	)

	req := httptest.NewRequest(http.MethodGet, "/auth/google-callback?code=c&state=s1", nil)
	req.AddCookie(&http.Cookie{Name: "oauth_state", Value: "s1"})
	resp, _ := do(t, newApp(d, nil), req)

	assert.Equal(t, fiber.StatusOK, resp.StatusCode)
}

// Regression: ClearCookie sent no Path, so the browser kept the Path=/ state cookie
// and the same state could be replayed for its whole lifetime.
func TestGoogleCallback_DeletesStateCookieOnTheSamePath(t *testing.T) {
	for name, query := range map[string]string{
		"rejected": "/auth/google-callback?code=c&state=wrong",
		"accepted": "/auth/google-callback?code=c&state=s1",
	} {
		t.Run(name, func(t *testing.T) {
			d := newDeps(t)
			if name == "accepted" {
				d.google.EXPECT().GetUserInfo(gomock.Any(), "c").Return(nil, errors.New("stop here"))
			}
			req := httptest.NewRequest(http.MethodGet, query, nil)
			req.AddCookie(&http.Cookie{Name: "oauth_state", Value: "s1"})
			resp, _ := do(t, newApp(d, nil), req)

			cookie := strings.ToLower(resp.Header.Get(fiber.HeaderSetCookie))
			assert.Contains(t, cookie, "oauth_state=;")
			assert.Contains(t, cookie, "max-age=0")
			assert.Contains(t, cookie, "path=/;")
		})
	}
}

// ==================== Register ====================

const registerBody = `{"name":"A","email":"a@example.com","password":"Passw0rd!"}`

// Regression: register answered 409 for a taken email, so it revealed which
// addresses have accounts even though login and forgot-password hide it.
func TestRegister_SameResponseForNewAndExistingEmail(t *testing.T) {
	fresh := newDeps(t)
	user := &domain.User{ID: uuid.New(), Email: "a@example.com"}
	fresh.auth.EXPECT().Register(gomock.Any(), gomock.Any()).Return(user, nil)
	freshResp, freshBody := do(t, newApp(fresh, nil), jsonReq(http.MethodPost, "/auth/register", registerBody))

	taken := newDeps(t)
	taken.auth.EXPECT().Register(gomock.Any(), gomock.Any()).Return(nil, myerrors.ErrEmailAlreadyInUse)
	takenResp, takenBody := do(t, newApp(taken, nil), jsonReq(http.MethodPost, "/auth/register", registerBody))

	assert.Equal(t, fiber.StatusAccepted, freshResp.StatusCode)
	assert.Equal(t, freshResp.StatusCode, takenResp.StatusCode)
	assert.Equal(t, freshBody, takenBody)

	// After the response: the new account gets a verification email...
	fresh.tokens.EXPECT().GenerateVerifyEmailToken(gomock.Any(), user).Return(&domain.Token{Token: "v"}, nil)
	fresh.email.EXPECT().SendVerificationEmail("a@example.com", "v").Return(nil)
	fresh.flush()

	// ...and the existing owner is told, with a reset link.
	taken.tokens.EXPECT().GenerateResetPasswordToken(gomock.Any(), &model.ForgotPasswordRequest{Email: "a@example.com"}).
		Return(&domain.Token{Token: "r"}, nil)
	taken.email.EXPECT().SendAccountExistsEmail("a@example.com", "r").Return(nil)
	taken.flush()
}

// The account-exists email shares the reset cooldown, so registering someone
// else's address over and over cannot flood their inbox.
func TestRegister_ExistingEmailWithinCooldownSendsNothing(t *testing.T) {
	d := newDeps(t)
	d.auth.EXPECT().Register(gomock.Any(), gomock.Any()).Return(nil, myerrors.ErrEmailAlreadyInUse)
	resp, _ := do(t, newApp(d, nil), jsonReq(http.MethodPost, "/auth/register", registerBody))
	assert.Equal(t, fiber.StatusAccepted, resp.StatusCode)

	d.tokens.EXPECT().GenerateResetPasswordToken(gomock.Any(), gomock.Any()).Return(nil, myerrors.ErrResetPasswordCooldown)
	d.flush() // no SendAccountExistsEmail expected
}

func TestRegister_OtherErrorsAreReturned(t *testing.T) {
	d := newDeps(t)
	d.auth.EXPECT().Register(gomock.Any(), gomock.Any()).Return(nil, myerrors.ErrInvalidRequest)
	resp, _ := do(t, newApp(d, nil), jsonReq(http.MethodPost, "/auth/register", registerBody))
	assert.Equal(t, fiber.StatusBadRequest, resp.StatusCode)
	assert.Empty(t, d.pending)
}

// ==================== Forgot password ====================

func TestForgotPassword_SameResponseForUnknownEmail(t *testing.T) {
	known := newDeps(t)
	known.tokens.EXPECT().GenerateResetPasswordToken(gomock.Any(), gomock.Any()).
		Return(&domain.Token{Token: "reset"}, nil)
	known.email.EXPECT().SendResetPasswordEmail("a@example.com", "reset").Return(nil)
	knownResp, knownBody := do(t, newApp(known, nil),
		jsonReq(http.MethodPost, "/auth/forgot-password", `{"email":"a@example.com"}`))
	known.flush()

	unknown := newDeps(t) // no email may be sent
	unknown.tokens.EXPECT().GenerateResetPasswordToken(gomock.Any(), gomock.Any()).
		Return(nil, myerrors.ErrUserNotFound)
	unknownResp, unknownBody := do(t, newApp(unknown, nil),
		jsonReq(http.MethodPost, "/auth/forgot-password", `{"email":"nobody@example.com"}`))
	unknown.flush()

	assert.Equal(t, fiber.StatusOK, knownResp.StatusCode)
	assert.Equal(t, knownResp.StatusCode, unknownResp.StatusCode)
	assert.Equal(t, knownBody, unknownBody)
}

// Regression: the lookup and the SMTP send ran before the response, so registered
// emails answered slower than unknown ones (and with a 500 when SMTP failed).
func TestForgotPassword_RespondsBeforeLookingUpTheEmail(t *testing.T) {
	d := newDeps(t) // no mock calls are expected until flush
	resp, _ := do(t, newApp(d, nil),
		jsonReq(http.MethodPost, "/auth/forgot-password", `{"email":"a@example.com"}`))
	assert.Equal(t, fiber.StatusOK, resp.StatusCode)
	require.Len(t, d.pending, 1)

	d.tokens.EXPECT().GenerateResetPasswordToken(gomock.Any(), &model.ForgotPasswordRequest{Email: "a@example.com"}).
		Return(&domain.Token{Token: "reset"}, nil)
	d.email.EXPECT().SendResetPasswordEmail("a@example.com", "reset").Return(errors.New("smtp down"))
	d.tokens.EXPECT().ConsumeToken(gomock.Any(), "reset", domain.TokenTypeResetPassword).Return(nil, nil)
	d.flush() // a send failure is logged, never surfaced
}

// Regression: an unsent reset token still held the 5-minute cooldown, so after an
// SMTP hiccup every retry answered "sent" and sent nothing.
func TestResetLinks_UnsentTokenIsRevoked(t *testing.T) {
	cases := map[string]func(d *handlerDeps) *http.Request{
		"forgot-password": func(d *handlerDeps) *http.Request {
			d.email.EXPECT().SendResetPasswordEmail("a@example.com", "r").Return(errors.New("smtp down"))
			return jsonReq(http.MethodPost, "/auth/forgot-password", `{"email":"a@example.com"}`)
		},
		"register, account exists": func(d *handlerDeps) *http.Request {
			d.auth.EXPECT().Register(gomock.Any(), gomock.Any()).Return(nil, myerrors.ErrEmailAlreadyInUse)
			d.email.EXPECT().SendAccountExistsEmail("a@example.com", "r").Return(errors.New("smtp down"))
			return jsonReq(http.MethodPost, "/auth/register", registerBody)
		},
	}
	for name, setup := range cases {
		t.Run(name, func(t *testing.T) {
			d := newDeps(t)
			req := setup(d)
			d.tokens.EXPECT().GenerateResetPasswordToken(gomock.Any(), gomock.Any()).Return(&domain.Token{Token: "r"}, nil)
			d.tokens.EXPECT().ConsumeToken(gomock.Any(), "r", domain.TokenTypeResetPassword).Return(nil, nil)
			do(t, newApp(d, nil), req)
			d.flush()
		})
	}
}

// Regression: shutdown closed the database without waiting for emails that
// finished requests had queued, so they were lost during every deploy.
func TestWaitForBackgroundTasks_WaitsForQueuedWork(t *testing.T) {
	h := &AuthHandlerImpl{}
	release := make(chan struct{})
	var finished atomic.Bool
	h.runInBackground(func() {
		<-release
		finished.Store(true)
	})

	assert.False(t, h.WaitForBackgroundTasks(20*time.Millisecond), "reports work still running")
	close(release)
	assert.True(t, h.WaitForBackgroundTasks(time.Second))
	assert.True(t, finished.Load())

	// After shutdown starts, new work runs before runInBackground returns.
	ranInline := false
	h.runInBackground(func() { ranInline = true })
	assert.True(t, ranInline)
}

func TestForgotPassword_InvalidEmailIsRejectedUpFront(t *testing.T) {
	d := newDeps(t)
	resp, _ := do(t, newApp(d, nil),
		jsonReq(http.MethodPost, "/auth/forgot-password", `{"email":"not-an-email"}`))
	assert.Equal(t, fiber.StatusBadRequest, resp.StatusCode)
	assert.Empty(t, d.pending)
}

func TestRunInBackground_RecoversPanics(t *testing.T) {
	h := &AuthHandlerImpl{background: func(task func()) { task() }}
	assert.NotPanics(t, func() { h.runInBackground(func() { panic("boom") }) })
}

// ==================== Send verification email ====================

// Regression: the email used to be addressed to the user ID.
func TestSendVerificationEmail_UsesUserEmail(t *testing.T) {
	d := newDeps(t)
	user := &domain.User{ID: uuid.New(), Email: "me@example.com"}
	d.tokens.EXPECT().GenerateVerifyEmailToken(gomock.Any(), user).Return(&domain.Token{Token: "v"}, nil)
	d.email.EXPECT().SendVerificationEmail("me@example.com", "v").Return(nil)

	resp, _ := do(t, newApp(d, user), httptest.NewRequest(http.MethodPost, "/auth/send-verification-email", nil))
	assert.Equal(t, fiber.StatusOK, resp.StatusCode)
}

func TestSendVerificationEmail_NoUserIsUnauthorized(t *testing.T) {
	resp, _ := do(t, newApp(newDeps(t), nil), httptest.NewRequest(http.MethodPost, "/auth/send-verification-email", nil))
	assert.Equal(t, fiber.StatusUnauthorized, resp.StatusCode)
}

// ==================== Update user ====================

// Regression: the body could overwrite the user ID taken from the path.
func TestUpdateUser_PathIDWinsOverBody(t *testing.T) {
	d := newDeps(t)
	pathID := uuid.New()
	d.users.EXPECT().UpdateUser(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ any, req *model.UpdateUserRequest) (*domain.User, error) {
			assert.Equal(t, pathID.String(), req.UserID)
			return &domain.User{ID: pathID, Name: req.Name}, nil
		})

	body := `{"user_id":"` + uuid.NewString() + `","name":"New"}`
	resp, _ := do(t, newApp(d, nil), jsonReq(http.MethodPatch, "/v1/users/"+pathID.String(), body))
	assert.Equal(t, fiber.StatusOK, resp.StatusCode)
}

// The actor decides whether current_password is required, so it must come from
// the access token, never from the body.
func TestUpdateUser_ActorComesFromTheToken(t *testing.T) {
	d := newDeps(t)
	me := &domain.User{ID: uuid.New()}
	d.users.EXPECT().UpdateUser(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ any, req *model.UpdateUserRequest) (*domain.User, error) {
			assert.Equal(t, me.ID.String(), req.ActorID)
			assert.Equal(t, "old", req.CurrentPassword)
			return &domain.User{ID: me.ID}, nil
		})

	body := `{"actor_id":"` + uuid.NewString() + `","ActorID":"` + uuid.NewString() +
		`","email":"new@example.com","current_password":"old"}`
	resp, _ := do(t, newApp(d, me), jsonReq(http.MethodPatch, "/v1/users/"+me.ID.String(), body))
	assert.Equal(t, fiber.StatusOK, resp.StatusCode)
}
