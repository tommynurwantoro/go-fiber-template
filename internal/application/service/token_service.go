package service

import (
	"app/config"
	"app/internal/application/model"
	"app/internal/domain"
	"app/internal/domain/myerrors"
	"app/internal/domain/repository"
	"app/internal/pkg/crypto"
	"app/internal/pkg/token"
	"app/internal/pkg/validator"
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/tommynurwantoro/golog"
)

//go:generate mockgen -source=token_service.go -destination=mocks/token_service.go -package=mocks
type TokenService interface {
	DeleteToken(ctx context.Context, tokenType domain.TokenType, userID string) error
	DeleteAllToken(ctx context.Context, userID string) error
	// GetTokenByRefreshToken returns the stored token with Version set from the signed
	// token. Callers must reject it when Version differs from the user's TokenVersion.
	GetTokenByRefreshToken(ctx context.Context, refreshToken string) (*domain.Token, error)
	// ConsumeToken verifies a single-use token (reset password, verify email) and deletes it
	// from storage in the same step, so it cannot be used twice. Returns its claims;
	// Subject is the user ID.
	ConsumeToken(ctx context.Context, rawToken string, tokenType domain.TokenType) (*token.Claims, error)
	// GenerateAuthTokens and GenerateAccessToken embed user.TokenVersion in the tokens.
	GenerateAuthTokens(ctx context.Context, user *domain.User) (*domain.Token, *domain.Token, error)
	GenerateAccessToken(ctx context.Context, user *domain.User) (*domain.Token, error)
	GenerateResetPasswordToken(ctx context.Context, req *model.ForgotPasswordRequest) (*domain.Token, error)
	// GenerateVerifyEmailToken binds the token to user.Email.
	GenerateVerifyEmailToken(ctx context.Context, user *domain.User) (*domain.Token, error)
}

type TokenServiceImpl struct {
	Conf            *config.Config             `inject:"config"`
	TokenRepository repository.TokenRepository `inject:"tokenRepository"`
	UserService     UserService                `inject:"userService"`
	Validator       validator.Validator        `inject:"validator"`
}

func (s *TokenServiceImpl) DeleteToken(ctx context.Context, tokenType domain.TokenType, userID string) error {
	return s.TokenRepository.Delete(ctx, tokenType, userID)
}

func (s *TokenServiceImpl) DeleteAllToken(ctx context.Context, userID string) error {
	return s.TokenRepository.DeleteAll(ctx, userID)
}

func (s *TokenServiceImpl) GetTokenByRefreshToken(ctx context.Context, refreshToken string) (*domain.Token, error) {
	claims, err := token.Parse(refreshToken, s.Conf.JWT.Secret, domain.TokenTypeRefresh.String())
	if err != nil {
		return nil, err
	}

	tokenDoc, err := s.TokenRepository.GetByTokenAndUserID(ctx, crypto.HashToken(refreshToken), claims.Subject)
	if err != nil {
		if errors.Is(err, myerrors.ErrTokenNotFound) {
			// Revoked (logout, new login, password reset) or never issued.
			return nil, myerrors.ErrInvalidToken
		}
		return nil, err
	}

	tokenDoc.Version = claims.Version
	return tokenDoc, nil
}

func (s *TokenServiceImpl) ConsumeToken(
	ctx context.Context, rawToken string, tokenType domain.TokenType,
) (*token.Claims, error) {
	claims, err := token.Parse(rawToken, s.Conf.JWT.Secret, tokenType.String())
	if err != nil {
		return nil, err
	}

	errDel := s.TokenRepository.DeleteByTokenAndUserID(ctx, tokenType, crypto.HashToken(rawToken), claims.Subject)
	if errDel != nil {
		if errors.Is(errDel, myerrors.ErrTokenNotFound) {
			// Already used, superseded by a newer token, or revoked.
			return nil, myerrors.ErrInvalidToken
		}
		return nil, errDel
	}

	return claims, nil
}

func (s *TokenServiceImpl) GenerateAuthTokens(
	ctx context.Context,
	user *domain.User,
) (*domain.Token, *domain.Token, error) {
	accessToken, err := s.GenerateAccessToken(ctx, user)
	if err != nil {
		return nil, nil, err
	}

	refreshTokenExpires := time.Now().UTC().Add(time.Hour * 24 * time.Duration(s.Conf.JWT.RefreshExpire))
	refreshTokenDomain, err := s.issueAndSave(
		ctx, user.ID.String(), domain.TokenTypeRefresh, refreshTokenExpires, token.Extra{Version: user.TokenVersion},
	)
	if err != nil {
		return nil, nil, err
	}

	return accessToken, refreshTokenDomain, nil
}

func (s *TokenServiceImpl) GenerateAccessToken(_ context.Context, user *domain.User) (*domain.Token, error) {
	if user == nil || user.ID == uuid.Nil {
		return nil, myerrors.ErrInvalidTokenUserID
	}

	expires := time.Now().UTC().Add(s.Conf.JWT.Expire)
	accessToken, err := token.SignWith(
		user.ID.String(), domain.TokenTypeAccess.String(), expires, s.Conf.JWT.Secret,
		token.Extra{Version: user.TokenVersion},
	)
	if err != nil {
		golog.Error("Error generating access token", err)
		return nil, myerrors.ErrGenerateTokenFailed
	}

	return &domain.Token{
		Token:   accessToken,
		UserID:  user.ID,
		Type:    domain.TokenTypeAccess,
		Expires: expires,
	}, nil
}

// ResetPasswordCooldown is the shortest gap between two reset emails to one account,
// whichever IP asks. It caps how hard one inbox can be flooded, and since a new
// reset token replaces the old one, it is also how long a sent link is safe from
// being killed by someone else's request.
const ResetPasswordCooldown = 5 * time.Minute

// GenerateResetPasswordToken returns myerrors.ErrUserNotFound for unknown emails and
// myerrors.ErrResetPasswordCooldown when a link was sent within ResetPasswordCooldown.
// Callers facing the public must not reveal either to the client. The token is
// bound to the account's current email.
func (s *TokenServiceImpl) GenerateResetPasswordToken(
	ctx context.Context, req *model.ForgotPasswordRequest,
) (*domain.Token, error) {
	if err := s.Validator.Validate(ctx, req); err != nil {
		return nil, err
	}

	user, err := s.UserService.GetUserByEmail(ctx, req.Email)
	if err != nil {
		return nil, err
	}

	// A token issued less than the cooldown ago expires later than now+expire-cooldown.
	// Comparing expiry (always written in UTC) avoids trusting created_at's time zone.
	now := time.Now().UTC()
	expire := s.Conf.JWT.ResetPasswordExpire
	recent, err := s.TokenRepository.ExistsExpiringAfter(
		ctx, domain.TokenTypeResetPassword, user.ID.String(), now.Add(max(expire-ResetPasswordCooldown, 0)),
	)
	if err != nil {
		return nil, err
	}
	if recent {
		return nil, myerrors.ErrResetPasswordCooldown
	}

	return s.issueAndSave(
		ctx, user.ID.String(), domain.TokenTypeResetPassword, now.Add(expire), token.Extra{Email: user.Email},
	)
}

func (s *TokenServiceImpl) GenerateVerifyEmailToken(ctx context.Context, user *domain.User) (*domain.Token, error) {
	if user == nil || user.Email == "" {
		return nil, myerrors.ErrInvalidTokenUserID
	}

	expires := time.Now().UTC().Add(s.Conf.JWT.VerifyEmailExpire)
	return s.issueAndSave(
		ctx, user.ID.String(), domain.TokenTypeVerifyEmail, expires, token.Extra{Email: user.Email},
	)
}

// issueAndSave signs a token, replaces any previous token of the same type for the user,
// and stores only its SHA-256 hash. The returned Token carries the raw value for the caller.
func (s *TokenServiceImpl) issueAndSave(
	ctx context.Context, userID string, tokenType domain.TokenType, expires time.Time, extra token.Extra,
) (*domain.Token, error) {
	userUUID, err := uuid.Parse(userID)
	if err != nil {
		return nil, myerrors.ErrInvalidTokenUserID
	}

	rawToken, err := token.SignWith(userID, tokenType.String(), expires, s.Conf.JWT.Secret, extra)
	if err != nil {
		golog.Error("Error signing token", err)
		return nil, myerrors.ErrGenerateTokenFailed
	}

	if errDel := s.TokenRepository.Delete(ctx, tokenType, userID); errDel != nil {
		golog.Error("Error deleting token", errDel)
		return nil, myerrors.ErrDeleteTokenFailed
	}

	saved, err := s.TokenRepository.Create(ctx, &domain.Token{
		Token:   crypto.HashToken(rawToken),
		UserID:  userUUID,
		Type:    tokenType,
		Expires: expires,
	})
	if err != nil {
		return nil, err
	}

	result := *saved
	result.Token = rawToken
	return &result, nil
}
