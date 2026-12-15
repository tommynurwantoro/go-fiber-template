package service

import (
	"app/config"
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

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"github.com/stretchr/testify/suite"
	"go.uber.org/mock/gomock"
)

type authServiceTestSuite struct {
	suite.Suite
	mockCtrl      *gomock.Controller
	mockTokenSvc  *mocks.MockTokenService
	mockUserSvc   *mocks.MockUserService
	mockValidator *mockValidator.MockValidator
	authService   *AuthServiceImpl
	ctx           context.Context
	testUUID      uuid.UUID
	hashedPass    string
}

func TestAuthService(t *testing.T) {
	suite.Run(t, new(authServiceTestSuite))
}

func (s *authServiceTestSuite) SetupTest() {
	s.mockCtrl = gomock.NewController(s.T())
	s.mockTokenSvc = mocks.NewMockTokenService(s.mockCtrl)
	s.mockUserSvc = mocks.NewMockUserService(s.mockCtrl)
	s.mockValidator = mockValidator.NewMockValidator(s.mockCtrl)

	s.authService = &AuthServiceImpl{
		Conf: &config.Config{
			JWT: config.JWTConfig{
				Secret: "test-secret-key-for-unit-testing",
			},
		},
		TokenService: s.mockTokenSvc,
		UserService:  s.mockUserSvc,
		Validate:     s.mockValidator,
	}

	s.ctx = context.Background()
	s.testUUID = uuid.Must(uuid.NewV7())

	var err error
	s.hashedPass, err = crypto.HashPassword("password123")
	s.Require().NoError(err)
}

func (s *authServiceTestSuite) TearDownTest() {
	s.mockCtrl.Finish()
}

// Helper to create test user
func (s *authServiceTestSuite) createTestUser() *domain.User {
	return &domain.User{
		ID:            s.testUUID,
		Name:          "Test User",
		Email:         "test@example.com",
		Password:      s.hashedPass,
		Role:          "user",
		VerifiedEmail: false,
		CreatedAt:     time.Now(),
		UpdatedAt:     time.Now(),
	}
}

// Helper to create test token
func (s *authServiceTestSuite) createTestToken(tokenType domain.TokenType) *domain.Token {
	return &domain.Token{
		ID:        uuid.Must(uuid.NewV7()),
		Token:     "test-token-string",
		UserID:    s.testUUID,
		Type:      tokenType,
		Expires:   time.Now().Add(1 * time.Hour),
		CreatedAt: time.Now(),
		UpdatedAt: time.Now(),
	}
}

// ==================== Register Tests ====================

func (s *authServiceTestSuite) TestRegister_Success() {
	req := &model.RegisterRequest{
		Name:     "Test User",
		Email:    "test@example.com",
		Password: "password123",
	}

	expectedUser := s.createTestUser()

	s.mockValidator.EXPECT().
		Validate(s.ctx, req).
		Return(nil)

	s.mockUserSvc.EXPECT().
		CreateUser(s.ctx, &model.CreateUserRequest{
			Name:     req.Name,
			Email:    req.Email,
			Password: req.Password,
			Role:     "user",
		}).
		Return(expectedUser, nil)

	result, err := s.authService.Register(s.ctx, req)

	s.NoError(err)
	s.Equal(expectedUser, result)
	s.Equal("Test User", result.Name)
	s.Equal("test@example.com", result.Email)
}

func (s *authServiceTestSuite) TestRegister_ValidationError() {
	req := &model.RegisterRequest{
		Name:     "",
		Email:    "invalid-email",
		Password: "short",
	}

	validationErr := errors.New("validation failed")

	s.mockValidator.EXPECT().
		Validate(s.ctx, req).
		Return(validationErr)

	result, err := s.authService.Register(s.ctx, req)

	s.Error(err)
	s.Equal(validationErr, err)
	s.Nil(result)
}

func (s *authServiceTestSuite) TestRegister_CreateUserError() {
	req := &model.RegisterRequest{
		Name:     "Test User",
		Email:    "test@example.com",
		Password: "password123",
	}

	createErr := myerrors.ErrEmailAlreadyInUse

	s.mockValidator.EXPECT().
		Validate(s.ctx, req).
		Return(nil)

	s.mockUserSvc.EXPECT().
		CreateUser(s.ctx, gomock.Any()).
		Return(nil, createErr)

	result, err := s.authService.Register(s.ctx, req)

	s.Error(err)
	s.Equal(createErr, err)
	s.Nil(result)
}

// ==================== Login Tests ====================

func (s *authServiceTestSuite) TestLogin_Success() {
	req := &model.LoginRequest{
		Email:    "test@example.com",
		Password: "password123",
	}

	testUser := s.createTestUser()

	s.mockValidator.EXPECT().
		Validate(s.ctx, req).
		Return(nil)

	s.mockUserSvc.EXPECT().
		GetUserByEmail(s.ctx, req.Email).
		Return(testUser, nil)

	result, err := s.authService.Login(s.ctx, req)

	s.NoError(err)
	s.Equal(testUser, result)
	s.Equal("test@example.com", result.Email)
}

func (s *authServiceTestSuite) TestLogin_ValidationError() {
	req := &model.LoginRequest{
		Email:    "",
		Password: "",
	}

	validationErr := errors.New("validation failed")

	s.mockValidator.EXPECT().
		Validate(s.ctx, req).
		Return(validationErr)

	result, err := s.authService.Login(s.ctx, req)

	s.Error(err)
	s.Equal(validationErr, err)
	s.Nil(result)
}

func (s *authServiceTestSuite) TestLogin_UserNotFound() {
	req := &model.LoginRequest{
		Email:    "nonexistent@example.com",
		Password: "password123",
	}

	s.mockValidator.EXPECT().
		Validate(s.ctx, req).
		Return(nil)

	s.mockUserSvc.EXPECT().
		GetUserByEmail(s.ctx, req.Email).
		Return(nil, myerrors.ErrUserNotFound)

	result, err := s.authService.Login(s.ctx, req)

	s.Error(err)
	s.Equal(myerrors.ErrInvalidEmailOrPassword, err)
	s.Nil(result)
}

func (s *authServiceTestSuite) TestLogin_InvalidPassword() {
	req := &model.LoginRequest{
		Email:    "test@example.com",
		Password: "wrongpassword",
	}

	testUser := s.createTestUser()

	s.mockValidator.EXPECT().
		Validate(s.ctx, req).
		Return(nil)

	s.mockUserSvc.EXPECT().
		GetUserByEmail(s.ctx, req.Email).
		Return(testUser, nil)

	result, err := s.authService.Login(s.ctx, req)

	s.Error(err)
	s.Equal(myerrors.ErrInvalidEmailOrPassword, err)
	s.Nil(result)
}

// ==================== Logout Tests ====================

func (s *authServiceTestSuite) TestLogout_Success() {
	req := &model.LogoutRequest{
		RefreshToken: "valid-refresh-token",
	}

	testToken := s.createTestToken(domain.TokenTypeRefresh)

	s.mockValidator.EXPECT().
		Validate(s.ctx, req).
		Return(nil)

	s.mockTokenSvc.EXPECT().
		GetTokenByRefreshToken(s.ctx, req.RefreshToken).
		Return(testToken, nil)

	s.mockTokenSvc.EXPECT().
		DeleteToken(s.ctx, domain.TokenTypeRefresh, testToken.UserID.String()).
		Return(nil)

	err := s.authService.Logout(s.ctx, req)

	s.NoError(err)
}

func (s *authServiceTestSuite) TestLogout_ValidationError() {
	req := &model.LogoutRequest{
		RefreshToken: "",
	}

	validationErr := errors.New("validation failed")

	s.mockValidator.EXPECT().
		Validate(s.ctx, req).
		Return(validationErr)

	err := s.authService.Logout(s.ctx, req)

	s.Error(err)
	s.Equal(validationErr, err)
}

func (s *authServiceTestSuite) TestLogout_TokenNotFound() {
	req := &model.LogoutRequest{
		RefreshToken: "invalid-refresh-token",
	}

	s.mockValidator.EXPECT().
		Validate(s.ctx, req).
		Return(nil)

	s.mockTokenSvc.EXPECT().
		GetTokenByRefreshToken(s.ctx, req.RefreshToken).
		Return(nil, myerrors.ErrTokenNotFound)

	err := s.authService.Logout(s.ctx, req)

	s.Error(err)
	s.Equal(myerrors.ErrTokenNotFound, err)
}

func (s *authServiceTestSuite) TestLogout_DeleteTokenError() {
	req := &model.LogoutRequest{
		RefreshToken: "valid-refresh-token",
	}

	testToken := s.createTestToken(domain.TokenTypeRefresh)
	deleteErr := myerrors.ErrDeleteTokenFailed

	s.mockValidator.EXPECT().
		Validate(s.ctx, req).
		Return(nil)

	s.mockTokenSvc.EXPECT().
		GetTokenByRefreshToken(s.ctx, req.RefreshToken).
		Return(testToken, nil)

	s.mockTokenSvc.EXPECT().
		DeleteToken(s.ctx, domain.TokenTypeRefresh, testToken.UserID.String()).
		Return(deleteErr)

	err := s.authService.Logout(s.ctx, req)

	s.Error(err)
	s.Equal(deleteErr, err)
}

// ==================== RefreshAuth Tests ====================

func (s *authServiceTestSuite) TestRefreshAuth_Success() {
	req := &model.RefreshTokenRequest{
		RefreshToken: "valid-refresh-token",
	}

	testToken := s.createTestToken(domain.TokenTypeRefresh)
	testUser := s.createTestUser()
	newAccessToken := s.createTestToken(domain.TokenTypeAccess)

	s.mockValidator.EXPECT().
		Validate(s.ctx, req).
		Return(nil)

	s.mockTokenSvc.EXPECT().
		GetTokenByRefreshToken(s.ctx, req.RefreshToken).
		Return(testToken, nil)

	s.mockUserSvc.EXPECT().
		GetUserByID(s.ctx, testToken.UserID.String()).
		Return(testUser, nil)

	s.mockTokenSvc.EXPECT().
		GenerateAccessToken(s.ctx, testUser).
		Return(newAccessToken, nil)

	result, err := s.authService.RefreshAuth(s.ctx, req)

	s.NoError(err)
	s.Equal(newAccessToken, result)
}

// Regression: revoking refresh sessions relied only on deleting stored tokens, so a
// failed delete after a reset or takeover left the old refresh token working.
func (s *authServiceTestSuite) TestRefreshAuth_RejectsTokenFromAnOlderTokenVersion() {
	req := &model.RefreshTokenRequest{RefreshToken: "pre-reset-refresh-token"}
	testToken := s.createTestToken(domain.TokenTypeRefresh) // Version 0
	testUser := s.createTestUser()
	testUser.TokenVersion = 1

	s.mockValidator.EXPECT().Validate(s.ctx, req).Return(nil)
	s.mockTokenSvc.EXPECT().GetTokenByRefreshToken(s.ctx, req.RefreshToken).Return(testToken, nil)
	s.mockUserSvc.EXPECT().GetUserByID(s.ctx, testToken.UserID.String()).Return(testUser, nil)

	result, err := s.authService.RefreshAuth(s.ctx, req)

	s.ErrorIs(err, myerrors.ErrInvalidToken)
	s.Nil(result)
}

func (s *authServiceTestSuite) TestRefreshAuth_ValidationError() {
	req := &model.RefreshTokenRequest{
		RefreshToken: "",
	}

	validationErr := errors.New("validation failed")

	s.mockValidator.EXPECT().
		Validate(s.ctx, req).
		Return(validationErr)

	result, err := s.authService.RefreshAuth(s.ctx, req)

	s.Error(err)
	s.Equal(validationErr, err)
	s.Nil(result)
}

func (s *authServiceTestSuite) TestRefreshAuth_TokenNotFound() {
	req := &model.RefreshTokenRequest{
		RefreshToken: "invalid-refresh-token",
	}

	s.mockValidator.EXPECT().
		Validate(s.ctx, req).
		Return(nil)

	s.mockTokenSvc.EXPECT().
		GetTokenByRefreshToken(s.ctx, req.RefreshToken).
		Return(nil, myerrors.ErrTokenNotFound)

	result, err := s.authService.RefreshAuth(s.ctx, req)

	s.Error(err)
	s.Equal(myerrors.ErrTokenNotFound, err)
	s.Nil(result)
}

func (s *authServiceTestSuite) TestRefreshAuth_UserNotFound() {
	req := &model.RefreshTokenRequest{
		RefreshToken: "valid-refresh-token",
	}

	testToken := s.createTestToken(domain.TokenTypeRefresh)

	s.mockValidator.EXPECT().
		Validate(s.ctx, req).
		Return(nil)

	s.mockTokenSvc.EXPECT().
		GetTokenByRefreshToken(s.ctx, req.RefreshToken).
		Return(testToken, nil)

	s.mockUserSvc.EXPECT().
		GetUserByID(s.ctx, testToken.UserID.String()).
		Return(nil, myerrors.ErrUserNotFound)

	result, err := s.authService.RefreshAuth(s.ctx, req)

	s.Error(err)
	s.Equal(myerrors.ErrUserNotFound, err)
	s.Nil(result)
}

func (s *authServiceTestSuite) TestRefreshAuth_GenerateAccessTokenError() {
	req := &model.RefreshTokenRequest{
		RefreshToken: "valid-refresh-token",
	}

	testToken := s.createTestToken(domain.TokenTypeRefresh)
	testUser := s.createTestUser()

	s.mockValidator.EXPECT().
		Validate(s.ctx, req).
		Return(nil)

	s.mockTokenSvc.EXPECT().
		GetTokenByRefreshToken(s.ctx, req.RefreshToken).
		Return(testToken, nil)

	s.mockUserSvc.EXPECT().
		GetUserByID(s.ctx, testToken.UserID.String()).
		Return(testUser, nil)

	s.mockTokenSvc.EXPECT().
		GenerateAccessToken(s.ctx, testUser).
		Return(nil, myerrors.ErrGenerateTokenFailed)

	result, err := s.authService.RefreshAuth(s.ctx, req)

	s.Error(err)
	s.Equal(myerrors.ErrGenerateTokenFailed, err)
	s.Nil(result)
}

// ==================== ResetPassword Tests ====================

func (s *authServiceTestSuite) TestResetPassword_Success() {
	req := &model.ResetPasswordRequest{Token: "reset-token", Password: "NewPassw0rd!"}
	userID := s.testUUID.String()

	gomock.InOrder(
		s.mockValidator.EXPECT().Validate(s.ctx, req).Return(nil),
		s.mockTokenSvc.EXPECT().ConsumeToken(s.ctx, req.Token, domain.TokenTypeResetPassword).
			Return(claimsFor(userID, "a@example.com"), nil),
		s.mockUserSvc.EXPECT().GetUserByID(s.ctx, userID).Return(&domain.User{ID: s.testUUID, Email: "a@example.com"}, nil),
		s.mockUserSvc.EXPECT().
			UpdatePassOrVerify(s.ctx, &model.UpdatePassOrVerifyRequest{Password: req.Password}, userID).
			Return(nil),
		// Every session ends after a password reset.
		s.mockTokenSvc.EXPECT().DeleteAllToken(s.ctx, userID).Return(nil),
	)

	s.NoError(s.authService.ResetPassword(s.ctx, req))
}

func (s *authServiceTestSuite) TestResetPassword_ValidationError() {
	req := &model.ResetPasswordRequest{Token: "", Password: ""}
	validationErr := errors.New("validation failed")
	s.mockValidator.EXPECT().Validate(s.ctx, req).Return(validationErr)

	s.ErrorIs(s.authService.ResetPassword(s.ctx, req), validationErr)
}

func (s *authServiceTestSuite) TestResetPassword_InvalidOrUsedToken() {
	req := &model.ResetPasswordRequest{Token: "used-token", Password: "NewPassw0rd!"}
	s.mockValidator.EXPECT().Validate(s.ctx, req).Return(nil)
	s.mockTokenSvc.EXPECT().ConsumeToken(s.ctx, req.Token, domain.TokenTypeResetPassword).
		Return(nil, myerrors.ErrInvalidToken)

	s.ErrorIs(s.authService.ResetPassword(s.ctx, req), myerrors.ErrInvalidToken)
}

func (s *authServiceTestSuite) TestResetPassword_UpdatePassError() {
	req := &model.ResetPasswordRequest{Token: "reset-token", Password: "NewPassw0rd!"}
	userID := s.testUUID.String()
	s.mockValidator.EXPECT().Validate(s.ctx, req).Return(nil)
	s.mockTokenSvc.EXPECT().ConsumeToken(s.ctx, req.Token, domain.TokenTypeResetPassword).
		Return(claimsFor(userID, "a@example.com"), nil)
	s.mockUserSvc.EXPECT().GetUserByID(s.ctx, userID).Return(&domain.User{ID: s.testUUID, Email: "a@example.com"}, nil)
	s.mockUserSvc.EXPECT().UpdatePassOrVerify(s.ctx, gomock.Any(), userID).Return(myerrors.ErrUserNotFound)

	s.ErrorIs(s.authService.ResetPassword(s.ctx, req), myerrors.ErrUserNotFound)
}

// Regression: a failed token cleanup turned a reset that had worked (password
// saved, link used up) into a 500, and the link could not be retried.
func (s *authServiceTestSuite) TestResetPassword_TokenCleanupFailureIsNotFatal() {
	req := &model.ResetPasswordRequest{Token: "reset-token", Password: "NewPassw0rd!"}
	userID := s.testUUID.String()
	s.mockValidator.EXPECT().Validate(s.ctx, req).Return(nil)
	s.mockTokenSvc.EXPECT().ConsumeToken(s.ctx, req.Token, domain.TokenTypeResetPassword).
		Return(claimsFor(userID, "a@example.com"), nil)
	s.mockUserSvc.EXPECT().GetUserByID(s.ctx, userID).Return(&domain.User{ID: s.testUUID, Email: "a@example.com"}, nil)
	s.mockUserSvc.EXPECT().UpdatePassOrVerify(s.ctx, gomock.Any(), userID).Return(nil)
	s.mockTokenSvc.EXPECT().DeleteAllToken(s.ctx, userID).Return(myerrors.ErrDeleteAllTokenFailed)

	s.NoError(s.authService.ResetPassword(s.ctx, req))
}

// Regression: a reset link sent to the old address still worked after the account
// moved to a new email, so whoever held the old mailbox could take the account.
func (s *authServiceTestSuite) TestResetPassword_RejectsLinkSentToAnOldEmail() {
	userID := s.testUUID.String()
	for name, linkEmail := range map[string]string{"email changed": "old@example.com", "unbound legacy link": ""} {
		s.Run(name, func() {
			req := &model.ResetPasswordRequest{Token: "reset-token", Password: "NewPassw0rd!"}
			s.mockValidator.EXPECT().Validate(s.ctx, req).Return(nil)
			s.mockTokenSvc.EXPECT().ConsumeToken(s.ctx, req.Token, domain.TokenTypeResetPassword).
				Return(claimsFor(userID, linkEmail), nil)
			s.mockUserSvc.EXPECT().GetUserByID(s.ctx, userID).
				Return(&domain.User{ID: s.testUUID, Email: "new@example.com"}, nil)
			// No UpdatePassOrVerify: the password must not change.

			s.ErrorIs(s.authService.ResetPassword(s.ctx, req), myerrors.ErrInvalidToken)
		})
	}
}

// ==================== VerifyEmail Tests ====================

// Regression: VerifyEmail used to delete the token without marking the user verified.
func (s *authServiceTestSuite) TestVerifyEmail_MarksUserVerified() {
	req := &model.VerifyEmailRequest{Token: "verify-token"}
	userID := s.testUUID.String()

	gomock.InOrder(
		s.mockValidator.EXPECT().Validate(s.ctx, req).Return(nil),
		s.mockTokenSvc.EXPECT().ConsumeToken(s.ctx, req.Token, domain.TokenTypeVerifyEmail).
			Return(claimsFor(userID, "a@example.com"), nil),
		// Only the address the link was sent to may be marked verified.
		s.mockUserSvc.EXPECT().MarkEmailVerified(s.ctx, userID, "a@example.com").Return(nil),
	)

	s.NoError(s.authService.VerifyEmail(s.ctx, req))
}

func (s *authServiceTestSuite) TestVerifyEmail_ValidationError() {
	req := &model.VerifyEmailRequest{Token: ""}
	validationErr := errors.New("validation failed")
	s.mockValidator.EXPECT().Validate(s.ctx, req).Return(validationErr)

	s.ErrorIs(s.authService.VerifyEmail(s.ctx, req), validationErr)
}

func (s *authServiceTestSuite) TestVerifyEmail_InvalidOrUsedToken() {
	req := &model.VerifyEmailRequest{Token: "used-token"}
	s.mockValidator.EXPECT().Validate(s.ctx, req).Return(nil)
	s.mockTokenSvc.EXPECT().ConsumeToken(s.ctx, req.Token, domain.TokenTypeVerifyEmail).
		Return(nil, myerrors.ErrInvalidToken)

	s.ErrorIs(s.authService.VerifyEmail(s.ctx, req), myerrors.ErrInvalidToken)
}

// Regression: a link sent before an email change used to verify the new address.
func (s *authServiceTestSuite) TestVerifyEmail_EmailChangedSinceLinkWasSent() {
	req := &model.VerifyEmailRequest{Token: "verify-token"}
	userID := s.testUUID.String()
	s.mockValidator.EXPECT().Validate(s.ctx, req).Return(nil)
	s.mockTokenSvc.EXPECT().ConsumeToken(s.ctx, req.Token, domain.TokenTypeVerifyEmail).
		Return(claimsFor(userID, "old@example.com"), nil)
	s.mockUserSvc.EXPECT().MarkEmailVerified(s.ctx, userID, "old@example.com").Return(myerrors.ErrInvalidToken)

	s.ErrorIs(s.authService.VerifyEmail(s.ctx, req), myerrors.ErrInvalidToken)
}

func claimsFor(userID, email string) *token.Claims {
	return &token.Claims{Email: email, RegisteredClaims: jwt.RegisteredClaims{Subject: userID}}
}
