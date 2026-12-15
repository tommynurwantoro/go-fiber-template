package handler

import (
	"app/config"
	"app/internal/adapter/email"
	"app/internal/adapter/oauth"
	"app/internal/application/model"
	"app/internal/application/service"
	"app/internal/domain"
	"app/internal/domain/myerrors"
	"app/internal/pkg/formatter"
	"app/internal/pkg/validator"
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/tommynurwantoro/golog"
)

const (
	oauthStateCookie = "oauth_state"
	oauthStateMaxAge = 300 // seconds the user has to finish the Google consent screen

	backgroundTaskTimeout = time.Minute
	revokeTimeout         = 10 * time.Second
)

func randomState() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

type AuthHandler interface {
	Register(c *fiber.Ctx) error
	Login(c *fiber.Ctx) error
	Logout(c *fiber.Ctx) error
	RefreshTokens(c *fiber.Ctx) error
	ForgotPassword(c *fiber.Ctx) error
	ResetPassword(c *fiber.Ctx) error
	SendVerificationEmail(c *fiber.Ctx) error
	VerifyEmail(c *fiber.Ctx) error
	GoogleLogin(c *fiber.Ctx) error
	GoogleCallback(c *fiber.Ctx) error
}

type AuthHandlerImpl struct {
	Conf          *config.Config       `inject:"config"`
	AuthService   service.AuthService  `inject:"authService"`
	EmailAdapter  email.EmailAdapter   `inject:"email"`
	GoogleAdapter oauth.GoogleAdapter  `inject:"oauth"`
	TokenService  service.TokenService `inject:"tokenService"`
	UserService   service.UserService  `inject:"userService"`
	Validator     validator.Validator  `inject:"validator"`

	// background runs work after the response; nil means a new goroutine.
	background func(task func())
	tasks      backgroundTasks
}

// WaitForBackgroundTasks lets emails queued by earlier requests finish, up to
// timeout. Call it on shutdown after HTTP has drained and before the database
// closes. Work scheduled after this call runs inline. Reports whether all finished.
func (a *AuthHandlerImpl) WaitForBackgroundTasks(timeout time.Duration) bool {
	return a.tasks.wait(timeout)
}

// @Tags         Auth
// @Summary      Register as user
// @Description  Create a new user account, then log in with POST /auth/login. The response is the same whether or not the email is already registered, so it cannot be used to discover accounts: a new address gets a verification email, an existing one gets an "account exists" email with a reset-password link.
// @Accept       json
// @Produce      json
// @Param        request  body  model.RegisterRequest  true  "Request body (name, email, password with strong-password validation)"
// @Router       /auth/register [post]
// @Success      202  {object}  model.SuccessMessageAPIResponse
// @Failure      400  {object}  model.ErrorInvalidRequest  "Invalid request body or validation failed"
// @Failure      429  {object}  model.ErrorTooManyRequests  "Too many requests from this client"
func (a *AuthHandlerImpl) Register(c *fiber.Ctx) error {
	req := new(model.RegisterRequest)

	if err := c.BodyParser(req); err != nil {
		golog.Error("Error parsing request body", err)
		return fiber.NewError(fiber.StatusBadRequest, "Invalid request body")
	}

	// Both outcomes hash the password and attempt the insert, so they take the same
	// time; the emails go out after the response.
	ctx := c.UserContext()
	user, err := a.AuthService.Register(ctx, req)
	alreadyRegistered := errors.Is(err, myerrors.ErrEmailAlreadyInUse)
	if err != nil && !alreadyRegistered {
		return err
	}

	email := req.Email
	a.runInBackground(func() {
		bgCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), backgroundTaskTimeout)
		defer cancel()
		if alreadyRegistered {
			a.sendAccountExistsEmail(bgCtx, email)
			return
		}
		a.sendVerificationEmail(bgCtx, user)
	})

	return c.Status(fiber.StatusAccepted).JSON(formatter.NewSuccessResponse(
		formatter.Success, "Check your email to finish signing up, then log in", nil,
	))
}

// sendAccountExistsEmail reuses the reset-password token, so it is throttled by
// the same per-account cooldown: registering someone else's address repeatedly
// cannot flood their inbox.
func (a *AuthHandlerImpl) sendAccountExistsEmail(ctx context.Context, email string) {
	a.sendResetLink(ctx, email, a.EmailAdapter.SendAccountExistsEmail, "account-exists email")
}

// sendResetLink issues a reset token for email and mails it with send. Unknown
// emails and requests within the cooldown send nothing. If the email cannot be
// sent, the token is revoked: otherwise it would hold the cooldown and block
// the retry with no link in anyone's inbox.
func (a *AuthHandlerImpl) sendResetLink(
	ctx context.Context, email string, send func(to, token string) error, what string,
) {
	resetToken, err := a.TokenService.GenerateResetPasswordToken(ctx, &model.ForgotPasswordRequest{Email: email})
	if err != nil {
		if !errors.Is(err, myerrors.ErrUserNotFound) && !errors.Is(err, myerrors.ErrResetPasswordCooldown) {
			golog.Error("Error generating reset password token for "+what, err)
		}
		return
	}

	sendErr := send(email, resetToken.Token)
	if sendErr == nil {
		return
	}
	golog.Error("Error sending "+what, sendErr)

	// Fresh deadline: the send may have used up ctx.
	revokeCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), revokeTimeout)
	defer cancel()
	if _, revokeErr := a.TokenService.ConsumeToken(
		revokeCtx, resetToken.Token, domain.TokenTypeResetPassword,
	); revokeErr != nil {
		golog.Error("Error revoking unsent reset password token", revokeErr)
	}
}

func (a *AuthHandlerImpl) sendVerificationEmail(ctx context.Context, user *domain.User) {
	verifyToken, err := a.TokenService.GenerateVerifyEmailToken(ctx, user)
	if err != nil {
		golog.Error("Error generating verify email token", err)
		return
	}
	if sendErr := a.EmailAdapter.SendVerificationEmail(user.Email, verifyToken.Token); sendErr != nil {
		golog.Error("Error sending verification email", sendErr)
	}
}

// @Tags         Auth
// @Summary      Login
// @Description  Authenticate with email and password. Returns access and refresh tokens on success.
// @Accept       json
// @Produce      json
// @Param        request  body  model.LoginRequest  true  "Request body (email, password)"
// @Router       /auth/login [post]
// @Success      200  {object}  model.LoginResponse
// @Failure      400  {object}  model.ErrorInvalidRequest  "Invalid request body or validation failed"
// @Failure      401  {object}  model.ErrorFailedLogin  "Invalid email or password"
// @Failure      404  {object}  model.ErrorNotFound  "User not found"
func (a *AuthHandlerImpl) Login(c *fiber.Ctx) error {
	req := new(model.LoginRequest)

	if err := c.BodyParser(req); err != nil {
		golog.Error("Error parsing request body", err)
		return fiber.NewError(fiber.StatusBadRequest, "Invalid request body")
	}

	user, err := a.AuthService.Login(c.UserContext(), req)
	if err != nil {
		return err
	}

	accessToken, refreshToken, err := a.TokenService.GenerateAuthTokens(c.UserContext(), user)
	if err != nil {
		return err
	}

	resp := &model.LoginResponse{
		AccessToken:           accessToken.Token,
		AccessTokenExpiresAt:  accessToken.Expires,
		RefreshToken:          refreshToken.Token,
		RefreshTokenExpiresAt: refreshToken.Expires,
	}

	return c.Status(fiber.StatusOK).
		JSON(formatter.NewSuccessResponse(formatter.Success, "Login successfully", resp))
}

// @Tags         Auth
// @Summary      Logout
// @Description  Invalidate the refresh token. Requires valid refresh token in request body.
// @Accept       json
// @Produce      json
// @Param        request  body  model.LogoutRequest  true  "Request body (refresh_token)"
// @Router       /auth/logout [post]
// @Success      200  {object}  model.SuccessMessageAPIResponse
// @Failure      400  {object}  model.ErrorInvalidRequest  "Invalid request body or validation failed"
// @Failure      401  {object}  model.ErrorUnauthorized  "Invalid or expired refresh token"
// @Failure      404  {object}  model.ErrorNotFound  "Token not found"
func (a *AuthHandlerImpl) Logout(c *fiber.Ctx) error {
	req := new(model.LogoutRequest)

	if err := c.BodyParser(req); err != nil {
		golog.Error("Error parsing request body", err)
		return fiber.NewError(fiber.StatusBadRequest, "Invalid request body")
	}

	if err := a.AuthService.Logout(c.UserContext(), req); err != nil {
		return err
	}

	return c.Status(fiber.StatusOK).
		JSON(formatter.NewSuccessResponse(formatter.Success, "Logout successfully", nil))
}

// @Tags         Auth
// @Summary      Refresh auth tokens
// @Description  Exchange a valid refresh token for a new access token.
// @Accept       json
// @Produce      json
// @Param        request  body  model.RefreshTokenRequest  true  "Request body (refresh_token)"
// @Router       /auth/refresh-tokens [post]
// @Success      200  {object}  model.RefreshTokenResponse
// @Failure      400  {object}  model.ErrorInvalidRequest  "Invalid request body or validation failed"
// @Failure      401  {object}  model.ErrorUnauthorized  "Invalid or expired refresh token"
// @Failure      404  {object}  model.ErrorNotFound  "Token not found"
func (a *AuthHandlerImpl) RefreshTokens(c *fiber.Ctx) error {
	req := new(model.RefreshTokenRequest)

	if err := c.BodyParser(req); err != nil {
		golog.Error("Error parsing request body", err)
		return fiber.NewError(fiber.StatusBadRequest, "Invalid request body")
	}

	accessToken, err := a.AuthService.RefreshAuth(c.UserContext(), req)
	if err != nil {
		return err
	}

	resp := &model.RefreshTokenResponse{
		AccessToken: accessToken.Token,
		ExpiresAt:   accessToken.Expires,
	}

	return c.Status(fiber.StatusOK).
		JSON(formatter.NewSuccessResponse(formatter.Success, "Refresh tokens successfully", resp))
}

// @Tags         Auth
// @Summary      Forgot password
// @Description  Send a reset password email. Always returns 200 whether or not the email is registered.
// @Accept       json
// @Produce      json
// @Param        request  body  model.ForgotPasswordRequest  true  "Request body (email)"
// @Router       /auth/forgot-password [post]
// @Success      200  {object}  model.SuccessMessageAPIResponse
// @Failure      400  {object}  model.ErrorInvalidRequest  "Invalid request body or validation failed"
func (a *AuthHandlerImpl) ForgotPassword(c *fiber.Ctx) error {
	req := new(model.ForgotPasswordRequest)

	if err := c.BodyParser(req); err != nil {
		golog.Error("Error parsing request body", err)
		return fiber.NewError(fiber.StatusBadRequest, "Invalid request body")
	}

	ctx := c.UserContext()
	if err := a.Validator.Validate(ctx, req); err != nil {
		return err
	}

	// The lookup, token and email happen after the response, so registered and
	// unknown emails get the same response in the same time, and an SMTP failure
	// cannot show up as a 500. Without this the endpoint reveals accounts.
	email := req.Email
	a.runInBackground(func() {
		bgCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), backgroundTaskTimeout)
		defer cancel()
		a.sendResetLink(bgCtx, email, a.EmailAdapter.SendResetPasswordEmail, "reset password email")
	})

	return c.Status(fiber.StatusOK).JSON(formatter.NewSuccessResponse(
		formatter.Success, "If the email is registered, a reset password link has been sent", nil,
	))
}

// runInBackground runs task after the response is sent. Tests replace a.background
// to capture it. A panic is logged rather than crashing the process, since the
// recover middleware only covers the request goroutine. The task must not keep
// a reference into the request after the handler returns; the app copies request
// values (fiber Immutable), but the fiber.Ctx itself is reused.
func (a *AuthHandlerImpl) runInBackground(task func()) {
	safe := func() {
		defer func() {
			if r := recover(); r != nil {
				golog.Error("Panic in background task", fmt.Errorf("%v", r))
			}
		}()
		task()
	}

	if !a.tasks.start() {
		// Shutting down: a goroutine might not finish before the database closes.
		safe()
		return
	}

	run := a.background
	if run == nil {
		run = func(f func()) { go f() }
	}
	run(func() {
		defer a.tasks.done()
		safe()
	})
}

// @Tags         Auth
// @Summary      Reset password
// @Description  Reset password using the token from the forgot-password email.
// @Accept       json
// @Produce      json
// @Param        request  body  model.ResetPasswordRequest  true  "Request body (token from email, new password)"
// @Router       /auth/reset-password [post]
// @Success      200  {object}  model.SuccessMessageAPIResponse
// @Failure      400  {object}  model.ErrorInvalidRequest  "Invalid request body or validation failed"
// @Failure      401  {object}  model.ErrorFailedResetPassword  "Invalid or expired reset token"
// @Failure      404  {object}  model.ErrorNotFound  "User not found"
func (a *AuthHandlerImpl) ResetPassword(c *fiber.Ctx) error {
	req := new(model.ResetPasswordRequest)

	if err := c.BodyParser(req); err != nil {
		golog.Error("Error parsing request body", err)
		return fiber.NewError(fiber.StatusBadRequest, "Invalid request body")
	}

	if err := a.AuthService.ResetPassword(c.UserContext(), req); err != nil {
		return err
	}

	return c.Status(fiber.StatusOK).
		JSON(formatter.NewSuccessResponse(formatter.Success, "Update password successfully", nil))
}

// @Tags         Auth
// @Summary      Send verification email
// @Description  Send a verification email to the authenticated user. Requires Bearer token.
// @Security     BearerAuth
// @Accept       json
// @Produce      json
// @Router       /auth/send-verification-email [post]
// @Success      200  {object}  model.SuccessMessageAPIResponse
// @Failure      401  {object}  model.ErrorUnauthorized  "Invalid or missing access token"
func (a *AuthHandlerImpl) SendVerificationEmail(c *fiber.Ctx) error {
	user, ok := c.Locals("user").(*domain.User)
	if !ok || user == nil {
		return myerrors.ErrInvalidToken
	}

	verifyEmailToken, err := a.TokenService.GenerateVerifyEmailToken(c.UserContext(), user)
	if err != nil {
		return err
	}

	if sendErr := a.EmailAdapter.SendVerificationEmail(user.Email, verifyEmailToken.Token); sendErr != nil {
		return sendErr
	}

	return c.Status(fiber.StatusOK).
		JSON(formatter.NewSuccessResponse(formatter.Success, "Verification email sent successfully", nil))
}

// @Tags         Auth
// @Summary      Verify email
// @Description  Verify email address using the token from the verification email.
// @Accept       json
// @Produce      json
// @Param        request  body  model.VerifyEmailRequest  true  "Request body (token from verification email)"
// @Router       /auth/verify-email [post]
// @Success      200  {object}  model.SuccessMessageAPIResponse
// @Failure      400  {object}  model.ErrorInvalidRequest  "Invalid request body or validation failed"
// @Failure      401  {object}  model.ErrorFailedVerifyEmail  "Invalid or expired verification token"
// @Failure      404  {object}  model.ErrorNotFound  "User not found"
func (a *AuthHandlerImpl) VerifyEmail(c *fiber.Ctx) error {
	req := new(model.VerifyEmailRequest)

	if err := c.BodyParser(req); err != nil {
		golog.Error("Error parsing request body", err)
		return fiber.NewError(fiber.StatusBadRequest, "Invalid request body")
	}

	if err := a.AuthService.VerifyEmail(c.UserContext(), req); err != nil {
		return err
	}

	return c.Status(fiber.StatusOK).
		JSON(formatter.NewSuccessResponse(formatter.Success, "Verify email successfully", nil))
}

// @Tags         Auth
// @Summary      Login with google
// @Description  Initiates the Google OAuth2 login flow. Redirects to Google consent page. Use in browser.
// @Produce      json
// @Router       /auth/google [get]
// @Success      303  "Redirects to Google OAuth consent page"
func (a *AuthHandlerImpl) GoogleLogin(c *fiber.Ctx) error {
	state, err := randomState()
	if err != nil {
		golog.Error("Error generating oauth state", err)
		return err
	}

	c.Cookie(a.stateCookie(state, oauthStateMaxAge))

	return c.Redirect(a.GoogleAdapter.AuthCodeURL(state), fiber.StatusSeeOther)
}

// stateCookie builds the OAuth state cookie. Clearing must use the same Path as
// setting, or the browser treats it as a different cookie and keeps the original.
// maxAge < 0 deletes it (sent as Max-Age=0).
func (a *AuthHandlerImpl) stateCookie(value string, maxAge int) *fiber.Cookie {
	return &fiber.Cookie{
		Name:     oauthStateCookie,
		Value:    value,
		Path:     "/",
		MaxAge:   maxAge,
		HTTPOnly: true,
		Secure:   a.Conf.Environment == "production",
		// Lax so the cookie is sent on the top-level redirect back from Google.
		SameSite: fiber.CookieSameSiteLaxMode,
	}
}

// @Tags         Auth
// @Summary      Google OAuth2 callback
// @Description  OAuth2 callback. Exchanges code for tokens and creates/updates user. Returns auth tokens.
// @Produce      json
// @Param        code   query  string  true   "Authorization code from Google"
// @Param        state  query  string  true   "State parameter for CSRF protection"
// @Router       /auth/google-callback [get]
// @Success      200  {object}  model.LoginResponse
// @Failure      401  {object}  model.ErrorUnauthorized  "Invalid state or authorization code"
func (a *AuthHandlerImpl) GoogleCallback(c *fiber.Ctx) error {
	state := c.Query("state")
	storedState := c.Cookies(oauthStateCookie)
	c.Cookie(a.stateCookie("", -1)) // one attempt per state

	if state == "" || storedState == "" ||
		subtle.ConstantTimeCompare([]byte(state), []byte(storedState)) != 1 {
		return myerrors.ErrOAuthStateMismatch
	}

	code := c.Query("code")
	if code == "" {
		return myerrors.ErrInvalidRequest
	}

	info, err := a.GoogleAdapter.GetUserInfo(c.UserContext(), code)
	if err != nil {
		golog.Error("Google OAuth failed", err)
		return myerrors.ErrOAuthFailed
	}

	user, err := a.UserService.CreateGoogleUser(c.UserContext(), &model.CreateGoogleUserRequest{
		Name:          info.Name,
		Email:         info.Email,
		VerifiedEmail: info.VerifiedEmail,
	})
	if err != nil {
		return err
	}

	accessToken, refreshToken, err := a.TokenService.GenerateAuthTokens(c.UserContext(), user)
	if err != nil {
		return err
	}

	callbackResp := &model.LoginResponse{
		AccessToken:           accessToken.Token,
		AccessTokenExpiresAt:  accessToken.Expires,
		RefreshToken:          refreshToken.Token,
		RefreshTokenExpiresAt: refreshToken.Expires,
	}

	return c.Status(fiber.StatusOK).
		JSON(formatter.NewSuccessResponse(formatter.Success, "Login successfully", callbackResp))

	// TODO: replace this url with the link to the oauth google success page of your front-end app
	// googleLoginURL := fmt.Sprintf("http://link-to-app/google/success?access_token=%s&refresh_token=%s",
	// 	tokens.Access.Token, tokens.Refresh.Token)

	// return c.Status(fiber.StatusSeeOther).Redirect(googleLoginURL)
}
