package service

import (
	"app/config"
	mockRepository "app/internal/adapter/database/repository/mocks"
	"app/internal/application/model"
	"app/internal/application/service/mocks"
	"app/internal/domain"
	"app/internal/domain/myerrors"
	"app/internal/pkg/crypto"
	"app/internal/pkg/token"
	mockValidator "app/internal/pkg/validator/mocks"
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/suite"
	"go.uber.org/mock/gomock"
)

type tokenServiceTestSuite struct {
	suite.Suite
	mockCtrl      *gomock.Controller
	mockTokenRepo *mockRepository.MockTokenRepository
	mockUserSvc   *mocks.MockUserService
	mockValidator *mockValidator.MockValidator
	tokenService  *TokenServiceImpl
	ctx           context.Context
	testUUID      uuid.UUID
	testSecret    string
}

func TestTokenService(t *testing.T) {
	suite.Run(t, new(tokenServiceTestSuite))
}

func (s *tokenServiceTestSuite) SetupTest() {
	s.mockCtrl = gomock.NewController(s.T())
	s.mockTokenRepo = mockRepository.NewMockTokenRepository(s.mockCtrl)
	s.mockUserSvc = mocks.NewMockUserService(s.mockCtrl)
	s.mockValidator = mockValidator.NewMockValidator(s.mockCtrl)

	s.testSecret = "test-secret-key-for-unit-testing"
	s.tokenService = &TokenServiceImpl{
		Conf: &config.Config{
			JWT: config.JWTConfig{
				Secret:              s.testSecret,
				Expire:              30 * time.Minute,
				RefreshExpire:       7,
				ResetPasswordExpire: 15 * time.Minute,
				VerifyEmailExpire:   24 * time.Hour,
			},
		},
		TokenRepository: s.mockTokenRepo,
		UserService:     s.mockUserSvc,
		Validator:       s.mockValidator,
	}

	s.ctx = context.Background()
	s.testUUID = uuid.Must(uuid.NewV7())
}

func (s *tokenServiceTestSuite) TearDownTest() {
	s.mockCtrl.Finish()
}

// user is the account the generators are called with.
func (s *tokenServiceTestSuite) user() *domain.User {
	return &domain.User{ID: s.testUUID, Email: "user@example.com", TokenVersion: 4}
}

func (s *tokenServiceTestSuite) sign(tokenType domain.TokenType, expires time.Time) string {
	tok, err := token.Sign(s.testUUID.String(), tokenType.String(), expires, s.testSecret)
	s.Require().NoError(err)
	return tok
}

// echoCreate makes the mocked repository return what it was given, plus an ID.
func echoCreate(_ context.Context, t *domain.Token) (*domain.Token, error) {
	saved := *t
	saved.ID = uuid.Must(uuid.NewV7())
	return &saved, nil
}

// ==================== DeleteToken / DeleteAllToken ====================

func (s *tokenServiceTestSuite) TestDeleteToken_PassesThrough() {
	userID := s.testUUID.String()
	s.mockTokenRepo.EXPECT().Delete(s.ctx, domain.TokenTypeRefresh, userID).Return(myerrors.ErrDeleteTokenFailed)

	s.ErrorIs(s.tokenService.DeleteToken(s.ctx, domain.TokenTypeRefresh, userID), myerrors.ErrDeleteTokenFailed)
}

func (s *tokenServiceTestSuite) TestDeleteAllToken_PassesThrough() {
	userID := s.testUUID.String()
	s.mockTokenRepo.EXPECT().DeleteAll(s.ctx, userID).Return(nil)

	s.NoError(s.tokenService.DeleteAllToken(s.ctx, userID))
}

// ==================== GetTokenByRefreshToken ====================

func (s *tokenServiceTestSuite) TestGetTokenByRefreshToken_LooksUpByHash() {
	raw := s.sign(domain.TokenTypeRefresh, time.Now().Add(time.Hour))
	stored := &domain.Token{UserID: s.testUUID, Type: domain.TokenTypeRefresh, Token: crypto.HashToken(raw)}

	s.mockTokenRepo.EXPECT().
		GetByTokenAndUserID(s.ctx, crypto.HashToken(raw), s.testUUID.String()).
		Return(stored, nil)

	got, err := s.tokenService.GetTokenByRefreshToken(s.ctx, raw)
	s.NoError(err)
	s.Equal(stored, got)
}

func (s *tokenServiceTestSuite) TestGetTokenByRefreshToken_ReturnsSignedVersion() {
	raw, err := token.SignWith(s.testUUID.String(), domain.TokenTypeRefresh.String(),
		time.Now().Add(time.Hour), s.testSecret, token.Extra{Version: 3})
	s.Require().NoError(err)
	s.mockTokenRepo.EXPECT().GetByTokenAndUserID(gomock.Any(), gomock.Any(), gomock.Any()).
		Return(&domain.Token{UserID: s.testUUID}, nil)

	got, err := s.tokenService.GetTokenByRefreshToken(s.ctx, raw)
	s.Require().NoError(err)
	s.Equal(3, got.Version)
}

func (s *tokenServiceTestSuite) TestGetTokenByRefreshToken_RevokedIsUnauthorized() {
	raw := s.sign(domain.TokenTypeRefresh, time.Now().Add(time.Hour))
	s.mockTokenRepo.EXPECT().GetByTokenAndUserID(gomock.Any(), gomock.Any(), gomock.Any()).
		Return(nil, myerrors.ErrTokenNotFound)

	_, err := s.tokenService.GetTokenByRefreshToken(s.ctx, raw)
	s.ErrorIs(err, myerrors.ErrInvalidToken)
}

func (s *tokenServiceTestSuite) TestGetTokenByRefreshToken_RepositoryError() {
	raw := s.sign(domain.TokenTypeRefresh, time.Now().Add(time.Hour))
	s.mockTokenRepo.EXPECT().GetByTokenAndUserID(gomock.Any(), gomock.Any(), gomock.Any()).
		Return(nil, myerrors.ErrGetTokenByUserIDFailed)

	_, err := s.tokenService.GetTokenByRefreshToken(s.ctx, raw)
	s.ErrorIs(err, myerrors.ErrGetTokenByUserIDFailed)
}

func (s *tokenServiceTestSuite) TestGetTokenByRefreshToken_RejectedBeforeDB() {
	cases := map[string]string{
		"garbage":     "not-a-token",
		"access type": s.sign(domain.TokenTypeAccess, time.Now().Add(time.Hour)),
		"expired":     s.sign(domain.TokenTypeRefresh, time.Now().Add(-time.Minute)),
	}
	for name, raw := range cases {
		_, err := s.tokenService.GetTokenByRefreshToken(s.ctx, raw)
		s.Error(err, name)
	}
}

// ==================== ConsumeToken ====================

func (s *tokenServiceTestSuite) TestConsumeToken_DeletesByHashAndReturnsUser() {
	raw := s.sign(domain.TokenTypeResetPassword, time.Now().Add(time.Hour))
	s.mockTokenRepo.EXPECT().
		DeleteByTokenAndUserID(s.ctx, domain.TokenTypeResetPassword, crypto.HashToken(raw), s.testUUID.String()).
		Return(nil)

	claims, err := s.tokenService.ConsumeToken(s.ctx, raw, domain.TokenTypeResetPassword)
	s.Require().NoError(err)
	s.Equal(s.testUUID.String(), claims.Subject)
}

func (s *tokenServiceTestSuite) TestConsumeToken_AlreadyUsedIsUnauthorized() {
	raw := s.sign(domain.TokenTypeVerifyEmail, time.Now().Add(time.Hour))
	s.mockTokenRepo.EXPECT().DeleteByTokenAndUserID(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
		Return(myerrors.ErrTokenNotFound)

	_, err := s.tokenService.ConsumeToken(s.ctx, raw, domain.TokenTypeVerifyEmail)
	s.ErrorIs(err, myerrors.ErrInvalidToken)
}

func (s *tokenServiceTestSuite) TestConsumeToken_RepositoryError() {
	raw := s.sign(domain.TokenTypeVerifyEmail, time.Now().Add(time.Hour))
	s.mockTokenRepo.EXPECT().DeleteByTokenAndUserID(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
		Return(myerrors.ErrDeleteTokenFailed)

	_, err := s.tokenService.ConsumeToken(s.ctx, raw, domain.TokenTypeVerifyEmail)
	s.ErrorIs(err, myerrors.ErrDeleteTokenFailed)
}

func (s *tokenServiceTestSuite) TestConsumeToken_WrongTypeOrExpiredNeverHitsDB() {
	refresh := s.sign(domain.TokenTypeRefresh, time.Now().Add(time.Hour))
	_, err := s.tokenService.ConsumeToken(s.ctx, refresh, domain.TokenTypeResetPassword)
	s.ErrorIs(err, myerrors.ErrInvalidTokenType)

	expired := s.sign(domain.TokenTypeResetPassword, time.Now().Add(-time.Minute))
	_, err = s.tokenService.ConsumeToken(s.ctx, expired, domain.TokenTypeResetPassword)
	s.ErrorIs(err, myerrors.ErrInvalidToken)
}

// ==================== GenerateAuthTokens ====================

func (s *tokenServiceTestSuite) TestGenerateAuthTokens_StoresHashReturnsRaw() {
	var stored *domain.Token
	s.mockTokenRepo.EXPECT().Delete(s.ctx, domain.TokenTypeRefresh, s.testUUID.String()).Return(nil)
	s.mockTokenRepo.EXPECT().Create(s.ctx, gomock.Any()).DoAndReturn(
		func(ctx context.Context, t *domain.Token) (*domain.Token, error) {
			stored = t
			return echoCreate(ctx, t)
		})

	access, refresh, err := s.tokenService.GenerateAuthTokens(s.ctx, s.user())
	s.Require().NoError(err)

	accessClaims, err := token.Parse(access.Token, s.testSecret, domain.TokenTypeAccess.String())
	s.Require().NoError(err)
	s.Equal(s.testUUID.String(), accessClaims.Subject)
	s.Equal(4, accessClaims.Version, "access token carries the user's token version")

	refreshClaims, err := token.Parse(refresh.Token, s.testSecret, domain.TokenTypeRefresh.String())
	s.Require().NoError(err)
	s.Equal(s.testUUID.String(), refreshClaims.Subject)
	s.Equal(4, refreshClaims.Version, "refresh token carries the user's token version")

	s.Equal(crypto.HashToken(refresh.Token), stored.Token, "only the hash is persisted")
	s.NotEqual(refresh.Token, stored.Token)
	s.WithinDuration(time.Now().Add(7*24*time.Hour), refresh.Expires, time.Minute)
	s.WithinDuration(time.Now().Add(30*time.Minute), access.Expires, time.Minute)
}

func (s *tokenServiceTestSuite) TestGenerateAuthTokens_DeleteOldTokenError() {
	s.mockTokenRepo.EXPECT().Delete(gomock.Any(), gomock.Any(), gomock.Any()).Return(errors.New("db down"))

	_, _, err := s.tokenService.GenerateAuthTokens(s.ctx, s.user())
	s.ErrorIs(err, myerrors.ErrDeleteTokenFailed)
}

func (s *tokenServiceTestSuite) TestGenerateAuthTokens_CreateTokenError() {
	s.mockTokenRepo.EXPECT().Delete(gomock.Any(), gomock.Any(), gomock.Any()).Return(nil)
	s.mockTokenRepo.EXPECT().Create(gomock.Any(), gomock.Any()).Return(nil, myerrors.ErrSaveTokenFailed)

	_, _, err := s.tokenService.GenerateAuthTokens(s.ctx, s.user())
	s.ErrorIs(err, myerrors.ErrSaveTokenFailed)
}

func (s *tokenServiceTestSuite) TestGenerateAccessToken_InvalidUserID() {
	_, err := s.tokenService.GenerateAccessToken(s.ctx, &domain.User{})
	s.ErrorIs(err, myerrors.ErrInvalidTokenUserID)

	_, err = s.tokenService.GenerateAccessToken(s.ctx, nil)
	s.ErrorIs(err, myerrors.ErrInvalidTokenUserID)
}

// ==================== GenerateResetPasswordToken ====================

func (s *tokenServiceTestSuite) TestGenerateResetPasswordToken_Success() {
	req := &model.ForgotPasswordRequest{Email: "test@example.com"}
	s.mockValidator.EXPECT().Validate(s.ctx, req).Return(nil)
	s.mockUserSvc.EXPECT().GetUserByEmail(s.ctx, req.Email).
		Return(&domain.User{ID: s.testUUID, Email: "test@example.com"}, nil)
	s.mockTokenRepo.EXPECT().
		ExistsExpiringAfter(s.ctx, domain.TokenTypeResetPassword, s.testUUID.String(), gomock.Any()).
		DoAndReturn(func(_ context.Context, _ domain.TokenType, _ string, after time.Time) (bool, error) {
			// expire (15m) minus cooldown (5m): a token newer than 5 minutes expires after this.
			s.WithinDuration(time.Now().Add(10*time.Minute), after, time.Minute)
			return false, nil
		})
	s.mockTokenRepo.EXPECT().Delete(s.ctx, domain.TokenTypeResetPassword, s.testUUID.String()).Return(nil)
	s.mockTokenRepo.EXPECT().Create(s.ctx, gomock.Any()).DoAndReturn(echoCreate)

	got, err := s.tokenService.GenerateResetPasswordToken(s.ctx, req)
	s.Require().NoError(err)
	s.Equal(domain.TokenTypeResetPassword, got.Type)

	claims, err := token.Parse(got.Token, s.testSecret, domain.TokenTypeResetPassword.String())
	s.Require().NoError(err)
	s.Equal(s.testUUID.String(), claims.Subject)
	s.Equal("test@example.com", claims.Email, "reset links are bound to the address they go to")
}

// Regression: every request replaced the previous reset token, so anyone could
// flood one inbox from many IPs and keep killing the link the owner just got.
func (s *tokenServiceTestSuite) TestGenerateResetPasswordToken_CooldownPerAccount() {
	req := &model.ForgotPasswordRequest{Email: "test@example.com"}
	s.mockValidator.EXPECT().Validate(s.ctx, req).Return(nil)
	s.mockUserSvc.EXPECT().GetUserByEmail(s.ctx, req.Email).Return(&domain.User{ID: s.testUUID, Email: req.Email}, nil)
	s.mockTokenRepo.EXPECT().ExistsExpiringAfter(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).Return(true, nil)
	// No Delete/Create: the link already sent stays valid.

	_, err := s.tokenService.GenerateResetPasswordToken(s.ctx, req)
	s.ErrorIs(err, myerrors.ErrResetPasswordCooldown)
}

func (s *tokenServiceTestSuite) TestGenerateResetPasswordToken_CooldownCheckError() {
	req := &model.ForgotPasswordRequest{Email: "test@example.com"}
	s.mockValidator.EXPECT().Validate(s.ctx, req).Return(nil)
	s.mockUserSvc.EXPECT().GetUserByEmail(s.ctx, req.Email).Return(&domain.User{ID: s.testUUID, Email: req.Email}, nil)
	s.mockTokenRepo.EXPECT().ExistsExpiringAfter(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
		Return(false, myerrors.ErrGetTokenByUserIDFailed)

	_, err := s.tokenService.GenerateResetPasswordToken(s.ctx, req)
	s.ErrorIs(err, myerrors.ErrGetTokenByUserIDFailed)
}

func (s *tokenServiceTestSuite) TestGenerateResetPasswordToken_ValidationErrorPassedThrough() {
	req := &model.ForgotPasswordRequest{Email: "bad"}
	validationErr := errors.New("email: must be a valid email")
	s.mockValidator.EXPECT().Validate(s.ctx, req).Return(validationErr)

	_, err := s.tokenService.GenerateResetPasswordToken(s.ctx, req)
	s.ErrorIs(err, validationErr)
}

func (s *tokenServiceTestSuite) TestGenerateResetPasswordToken_UserNotFound() {
	req := &model.ForgotPasswordRequest{Email: "nobody@example.com"}
	s.mockValidator.EXPECT().Validate(s.ctx, req).Return(nil)
	s.mockUserSvc.EXPECT().GetUserByEmail(s.ctx, req.Email).Return(nil, myerrors.ErrUserNotFound)

	_, err := s.tokenService.GenerateResetPasswordToken(s.ctx, req)
	s.ErrorIs(err, myerrors.ErrUserNotFound)
}

// ==================== GenerateVerifyEmailToken ====================

func (s *tokenServiceTestSuite) TestGenerateVerifyEmailToken_Success() {
	s.mockTokenRepo.EXPECT().Delete(s.ctx, domain.TokenTypeVerifyEmail, s.testUUID.String()).Return(nil)
	s.mockTokenRepo.EXPECT().Create(s.ctx, gomock.Any()).DoAndReturn(echoCreate)

	got, err := s.tokenService.GenerateVerifyEmailToken(s.ctx, s.user())
	s.Require().NoError(err)
	s.WithinDuration(time.Now().Add(24*time.Hour), got.Expires, time.Minute)

	claims, err := token.Parse(got.Token, s.testSecret, domain.TokenTypeVerifyEmail.String())
	s.Require().NoError(err)
	s.Equal("user@example.com", claims.Email, "token is bound to the address it is sent to")
}

func (s *tokenServiceTestSuite) TestGenerateVerifyEmailToken_RequiresEmail() {
	_, err := s.tokenService.GenerateVerifyEmailToken(s.ctx, &domain.User{ID: s.testUUID})
	s.ErrorIs(err, myerrors.ErrInvalidTokenUserID)
}

func (s *tokenServiceTestSuite) TestConsumeToken_ReturnsBoundEmail() {
	raw, err := token.SignWith(s.testUUID.String(), domain.TokenTypeVerifyEmail.String(),
		time.Now().Add(time.Hour), s.testSecret, token.Extra{Email: "a@example.com"})
	s.Require().NoError(err)
	s.mockTokenRepo.EXPECT().DeleteByTokenAndUserID(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).Return(nil)

	claims, err := s.tokenService.ConsumeToken(s.ctx, raw, domain.TokenTypeVerifyEmail)
	s.Require().NoError(err)
	s.Equal("a@example.com", claims.Email)
}
