package service

import (
	"app/config"
	"app/internal/application/model"
	"app/internal/domain"
	"app/internal/domain/myerrors"
	"app/internal/pkg/crypto"
	"app/internal/pkg/validator"
	"context"
	"errors"

	"github.com/tommynurwantoro/golog"
)

//go:generate mockgen -source=auth_service.go -destination=mocks/auth_service.go -package=mocks
type AuthService interface {
	Register(ctx context.Context, req *model.RegisterRequest) (*domain.User, error)
	Login(ctx context.Context, req *model.LoginRequest) (*domain.User, error)
	Logout(ctx context.Context, req *model.LogoutRequest) error
	RefreshAuth(ctx context.Context, req *model.RefreshTokenRequest) (*domain.Token, error)
	ResetPassword(ctx context.Context, req *model.ResetPasswordRequest) error
	VerifyEmail(ctx context.Context, query *model.VerifyEmailRequest) error
}

type AuthServiceImpl struct {
	Conf         *config.Config      `inject:"config"`
	TokenService TokenService        `inject:"tokenService"`
	UserService  UserService         `inject:"userService"`
	Validate     validator.Validator `inject:"validator"`
}

func (s *AuthServiceImpl) Register(ctx context.Context, req *model.RegisterRequest) (*domain.User, error) {
	if err := s.Validate.Validate(ctx, req); err != nil {
		return nil, err
	}

	newUser, err := s.UserService.CreateUser(ctx, &model.CreateUserRequest{
		Name:     req.Name,
		Email:    req.Email,
		Password: req.Password,
		Role:     "user",
	})
	if err != nil {
		return nil, err
	}

	return newUser, nil
}

func (s *AuthServiceImpl) Login(ctx context.Context, req *model.LoginRequest) (*domain.User, error) {
	if err := s.Validate.Validate(ctx, req); err != nil {
		return nil, err
	}

	user, err := s.UserService.GetUserByEmail(ctx, req.Email)
	if err != nil {
		if errors.Is(err, myerrors.ErrUserNotFound) {
			// Same error and same bcrypt cost as a wrong password, so callers
			// cannot tell which emails are registered.
			crypto.CompareDummyPassword(req.Password)
			return nil, myerrors.ErrInvalidEmailOrPassword
		}
		return nil, err
	}

	// Accounts created through Google have no password and cannot log in this way.
	// Spend the bcrypt time anyway, so timing does not reveal Google-only accounts.
	if user.Password == "" {
		crypto.CompareDummyPassword(req.Password)
		return nil, myerrors.ErrInvalidEmailOrPassword
	}
	if !crypto.CheckPasswordHash(req.Password, user.Password) {
		return nil, myerrors.ErrInvalidEmailOrPassword
	}

	return user, nil
}

func (s *AuthServiceImpl) Logout(ctx context.Context, req *model.LogoutRequest) error {
	if err := s.Validate.Validate(ctx, req); err != nil {
		return err
	}

	token, err := s.TokenService.GetTokenByRefreshToken(ctx, req.RefreshToken)
	if err != nil {
		return err
	}

	return s.TokenService.DeleteToken(ctx, domain.TokenTypeRefresh, token.UserID.String())
}

func (s *AuthServiceImpl) RefreshAuth(ctx context.Context, req *model.RefreshTokenRequest) (*domain.Token, error) {
	if err := s.Validate.Validate(ctx, req); err != nil {
		return nil, err
	}

	token, err := s.TokenService.GetTokenByRefreshToken(ctx, req.RefreshToken)
	if err != nil {
		return nil, err
	}

	user, err := s.UserService.GetUserByID(ctx, token.UserID.String())
	if err != nil {
		return nil, err
	}

	// Signed before a password reset or account takeover. Checked here, not only by
	// deleting stored tokens, so a failed delete cannot leave the session alive.
	if token.Version != user.TokenVersion {
		return nil, myerrors.ErrInvalidToken
	}

	accessToken, err := s.TokenService.GenerateAccessToken(ctx, user)
	if err != nil {
		return nil, err
	}

	return accessToken, nil
}

func (s *AuthServiceImpl) ResetPassword(ctx context.Context, req *model.ResetPasswordRequest) error {
	if err := s.Validate.Validate(ctx, req); err != nil {
		return err
	}

	claims, err := s.TokenService.ConsumeToken(ctx, req.Token, domain.TokenTypeResetPassword)
	if err != nil {
		return err
	}
	userID := claims.Subject

	// The link was sent to the account's email at the time. If the email has
	// changed since, the old mailbox no longer speaks for this account.
	user, err := s.UserService.GetUserByID(ctx, userID)
	if err != nil {
		if errors.Is(err, myerrors.ErrUserNotFound) {
			return myerrors.ErrInvalidToken
		}
		return err
	}
	if claims.Email == "" || claims.Email != user.Email {
		return myerrors.ErrInvalidToken
	}

	// Setting a password bumps the user's token version, which invalidates every
	// access and refresh token; deleting the stored tokens is cleanup.
	if errUpdate := s.UserService.UpdatePassOrVerify(ctx, &model.UpdatePassOrVerifyRequest{
		Password: req.Password,
	}, userID); errUpdate != nil {
		return errUpdate
	}

	// The password is saved and the link used up: failing here would tell the user
	// the reset failed while the new password is live, and the link cannot be retried.
	if errRevoke := s.TokenService.DeleteAllToken(ctx, userID); errRevoke != nil {
		golog.Error("Error deleting tokens after password reset", errRevoke)
	}
	return nil
}

func (s *AuthServiceImpl) VerifyEmail(ctx context.Context, req *model.VerifyEmailRequest) error {
	if err := s.Validate.Validate(ctx, req); err != nil {
		return err
	}

	claims, err := s.TokenService.ConsumeToken(ctx, req.Token, domain.TokenTypeVerifyEmail)
	if err != nil {
		return err
	}

	// Verifies the address the link was sent to, not whatever the account holds now.
	return s.UserService.MarkEmailVerified(ctx, claims.Subject, claims.Email)
}
