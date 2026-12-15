package service

import (
	mockRepository "app/internal/adapter/database/repository/mocks"
	"app/internal/application/model"
	"app/internal/domain"
	"app/internal/domain/myerrors"
	"app/internal/pkg/crypto"
	mockValidator "app/internal/pkg/validator/mocks"
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/suite"
	"go.uber.org/mock/gomock"
)

type userServiceTestSuite struct {
	suite.Suite
	mockCtrl      *gomock.Controller
	mockUserRepo  *mockRepository.MockUserRepository
	mockTokenRepo *mockRepository.MockTokenRepository
	mockValidator *mockValidator.MockValidator
	userService   *UserServiceImpl
	ctx           context.Context
	testUUID      uuid.UUID
	testUUID2     uuid.UUID
	hashedPass    string
}

func TestUserService(t *testing.T) {
	suite.Run(t, new(userServiceTestSuite))
}

func (s *userServiceTestSuite) SetupTest() {
	s.mockCtrl = gomock.NewController(s.T())
	s.mockUserRepo = mockRepository.NewMockUserRepository(s.mockCtrl)
	s.mockTokenRepo = mockRepository.NewMockTokenRepository(s.mockCtrl)
	s.mockValidator = mockValidator.NewMockValidator(s.mockCtrl)

	s.userService = &UserServiceImpl{
		UserRepository:  s.mockUserRepo,
		TokenRepository: s.mockTokenRepo,
		Validator:       s.mockValidator,
	}

	s.ctx = context.Background()
	s.testUUID = uuid.Must(uuid.NewV7())
	s.testUUID2 = uuid.Must(uuid.NewV7())

	var err error
	s.hashedPass, err = crypto.HashPassword("password123")
	s.Require().NoError(err)
}

func (s *userServiceTestSuite) TearDownTest() {
	s.mockCtrl.Finish()
}

// Helper to create test user
func (s *userServiceTestSuite) createTestUser() *domain.User {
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

// Helper to create test user list
func (s *userServiceTestSuite) createTestUserList() []domain.User {
	return []domain.User{
		{
			ID:            s.testUUID,
			Name:          "User One",
			Email:         "user1@example.com",
			Password:      s.hashedPass,
			Role:          "user",
			VerifiedEmail: false,
			CreatedAt:     time.Now(),
			UpdatedAt:     time.Now(),
		},
		{
			ID:            s.testUUID2,
			Name:          "User Two",
			Email:         "user2@example.com",
			Password:      s.hashedPass,
			Role:          "admin",
			VerifiedEmail: true,
			CreatedAt:     time.Now(),
			UpdatedAt:     time.Now(),
		},
	}
}

// ==================== GetUsers Tests ====================

func (s *userServiceTestSuite) TestGetUsers_Success() {
	req := &model.GetUserRequest{
		Page:   1,
		Limit:  10,
		Search: "",
	}

	testUsers := s.createTestUserList()
	var totalResults int64 = 2

	s.mockValidator.EXPECT().
		Validate(s.ctx, req).
		Return(nil)

	s.mockUserRepo.EXPECT().
		GetAll(s.ctx, 10, 0, "").
		Return(testUsers, totalResults, nil)

	result, total, err := s.userService.GetUsers(s.ctx, req)

	s.NoError(err)
	s.Equal(totalResults, total)
	s.Len(result, 2)
	s.Equal("User One", result[0].Name)
	s.Equal("User Two", result[1].Name)
}

func (s *userServiceTestSuite) TestGetUsers_WithPagination() {
	req := &model.GetUserRequest{
		Page:   2,
		Limit:  5,
		Search: "test",
	}

	testUsers := s.createTestUserList()[:1]
	var totalResults int64 = 7

	s.mockValidator.EXPECT().
		Validate(s.ctx, req).
		Return(nil)

	// offset = (2-1) * 5 = 5
	s.mockUserRepo.EXPECT().
		GetAll(s.ctx, 5, 5, "test").
		Return(testUsers, totalResults, nil)

	result, total, err := s.userService.GetUsers(s.ctx, req)

	s.NoError(err)
	s.Equal(totalResults, total)
	s.Len(result, 1)
}

func (s *userServiceTestSuite) TestGetUsers_ValidationError() {
	req := &model.GetUserRequest{
		Page:  -1,
		Limit: -1,
	}

	validationErr := errors.New("validation failed")

	s.mockValidator.EXPECT().
		Validate(s.ctx, req).
		Return(validationErr)

	result, total, err := s.userService.GetUsers(s.ctx, req)

	s.Error(err)
	s.ErrorIs(err, validationErr)
	s.Nil(result)
	s.Equal(int64(0), total)
}

func (s *userServiceTestSuite) TestGetUsers_RepositoryError() {
	req := &model.GetUserRequest{
		Page:  1,
		Limit: 10,
	}

	repoErr := myerrors.ErrGetUserFailed

	s.mockValidator.EXPECT().
		Validate(s.ctx, req).
		Return(nil)

	s.mockUserRepo.EXPECT().
		GetAll(s.ctx, 10, 0, "").
		Return(nil, int64(0), repoErr)

	result, total, err := s.userService.GetUsers(s.ctx, req)

	s.Error(err)
	s.Equal(repoErr, err)
	s.Nil(result)
	s.Equal(int64(0), total)
}

// ==================== GetUserByID Tests ====================

func (s *userServiceTestSuite) TestGetUserByID_Success() {
	testUser := s.createTestUser()
	userID := s.testUUID.String()

	s.mockUserRepo.EXPECT().
		GetByID(s.ctx, userID).
		Return(testUser, nil)

	result, err := s.userService.GetUserByID(s.ctx, userID)

	s.NoError(err)
	s.Equal(testUser, result)
	s.Equal("Test User", result.Name)
	s.Equal("test@example.com", result.Email)
}

func (s *userServiceTestSuite) TestGetUserByID_UserNotFound() {
	userID := s.testUUID.String()

	s.mockUserRepo.EXPECT().
		GetByID(s.ctx, userID).
		Return(nil, myerrors.ErrUserNotFound)

	result, err := s.userService.GetUserByID(s.ctx, userID)

	s.Error(err)
	s.Equal(myerrors.ErrUserNotFound, err)
	s.Nil(result)
}

func (s *userServiceTestSuite) TestGetUserByID_RepositoryError() {
	userID := s.testUUID.String()
	repoErr := myerrors.ErrGetUserFailed

	s.mockUserRepo.EXPECT().
		GetByID(s.ctx, userID).
		Return(nil, repoErr)

	result, err := s.userService.GetUserByID(s.ctx, userID)

	s.Error(err)
	s.Equal(repoErr, err)
	s.Nil(result)
}

// ==================== GetUserByEmail Tests ====================

func (s *userServiceTestSuite) TestGetUserByEmail_Success() {
	testUser := s.createTestUser()
	email := "test@example.com"

	s.mockUserRepo.EXPECT().
		GetByEmail(s.ctx, email).
		Return(testUser, nil)

	result, err := s.userService.GetUserByEmail(s.ctx, email)

	s.NoError(err)
	s.Equal(testUser, result)
	s.Equal("test@example.com", result.Email)
}

func (s *userServiceTestSuite) TestGetUserByEmail_UserNotFound() {
	email := "nonexistent@example.com"

	s.mockUserRepo.EXPECT().
		GetByEmail(s.ctx, email).
		Return(nil, myerrors.ErrUserNotFound)

	result, err := s.userService.GetUserByEmail(s.ctx, email)

	s.Error(err)
	s.Equal(myerrors.ErrUserNotFound, err)
	s.Nil(result)
}

func (s *userServiceTestSuite) TestGetUserByEmail_RepositoryError() {
	email := "test@example.com"
	repoErr := myerrors.ErrGetUserFailed

	s.mockUserRepo.EXPECT().
		GetByEmail(s.ctx, email).
		Return(nil, repoErr)

	result, err := s.userService.GetUserByEmail(s.ctx, email)

	s.Error(err)
	s.Equal(repoErr, err)
	s.Nil(result)
}

// ==================== CreateUser Tests ====================

func (s *userServiceTestSuite) TestCreateUser_Success() {
	req := &model.CreateUserRequest{
		Name:     "New User",
		Email:    "newuser@example.com",
		Password: "password123",
		Role:     "user",
	}

	s.mockValidator.EXPECT().
		Validate(s.ctx, req).
		Return(nil)

	s.mockUserRepo.EXPECT().
		Create(s.ctx, gomock.Any()).
		DoAndReturn(func(_ context.Context, user *domain.User) (*domain.User, error) {
			user.ID = s.testUUID
			return user, nil
		})

	result, err := s.userService.CreateUser(s.ctx, req)

	s.NoError(err)
	s.Equal(req.Name, result.Name)
	s.Equal(req.Email, result.Email)
	s.Equal(req.Role, result.Role)
	s.NotEqual("password123", result.Password) // Should be hashed
}

func (s *userServiceTestSuite) TestCreateUser_ValidationError() {
	req := &model.CreateUserRequest{
		Name:     "",
		Email:    "invalid-email",
		Password: "short",
		Role:     "",
	}

	validationErr := errors.New("validation failed")

	s.mockValidator.EXPECT().
		Validate(s.ctx, req).
		Return(validationErr)

	result, err := s.userService.CreateUser(s.ctx, req)

	s.Error(err)
	s.ErrorIs(err, validationErr)
	s.Nil(result)
}

func (s *userServiceTestSuite) TestCreateUser_EmailAlreadyInUse() {
	req := &model.CreateUserRequest{
		Name:     "New User",
		Email:    "existing@example.com",
		Password: "password123",
		Role:     "user",
	}

	s.mockValidator.EXPECT().
		Validate(s.ctx, req).
		Return(nil)

	s.mockUserRepo.EXPECT().
		Create(s.ctx, gomock.Any()).
		Return(nil, myerrors.ErrEmailAlreadyInUse)

	result, err := s.userService.CreateUser(s.ctx, req)

	s.Error(err)
	s.Equal(myerrors.ErrEmailAlreadyInUse, err)
	s.Nil(result)
}

func (s *userServiceTestSuite) TestCreateUser_RepositoryError() {
	req := &model.CreateUserRequest{
		Name:     "New User",
		Email:    "newuser@example.com",
		Password: "password123",
		Role:     "user",
	}

	s.mockValidator.EXPECT().
		Validate(s.ctx, req).
		Return(nil)

	s.mockUserRepo.EXPECT().
		Create(s.ctx, gomock.Any()).
		Return(nil, myerrors.ErrCreateUserFailed)

	result, err := s.userService.CreateUser(s.ctx, req)

	s.Error(err)
	s.Equal(myerrors.ErrCreateUserFailed, err)
	s.Nil(result)
}

// ==================== UpdateUser Tests ====================

// adminActor is an admin editing someone else's record: no current password needed.
const adminActor = "0190a000-0000-7000-8000-000000000001"

// Regression: a user (or anyone holding their stolen access token) could change
// their own email or password with no proof of the current password.
func (s *userServiceTestSuite) TestUpdateUser_SelfChangeNeedsCurrentPassword() {
	self := s.testUUID.String()
	stored := &domain.User{ID: s.testUUID, Email: "test@example.com", Password: s.hashedPass}

	cases := map[string]struct {
		req  *model.UpdateUserRequest
		want error
	}{
		"missing":       {&model.UpdateUserRequest{UserID: self, ActorID: self, Password: "Passw0rd!"}, myerrors.ErrCurrentPasswordRequired},
		"wrong":         {&model.UpdateUserRequest{UserID: self, ActorID: self, Email: "x@example.com", CurrentPassword: "nope"}, myerrors.ErrWrongCurrentPassword},
		"unknown actor": {&model.UpdateUserRequest{UserID: self, Email: "x@example.com"}, myerrors.ErrCurrentPasswordRequired},
	}
	for name, tc := range cases {
		s.Run(name, func() {
			s.mockValidator.EXPECT().Validate(s.ctx, tc.req).Return(nil)
			s.mockUserRepo.EXPECT().GetByID(s.ctx, self).Return(stored, nil)
			// No Update call: the change must not happen.

			result, err := s.userService.UpdateUser(s.ctx, tc.req)
			s.ErrorIs(err, tc.want)
			s.Nil(result)
		})
	}
}

func (s *userServiceTestSuite) TestUpdateUser_SelfChangeWithCurrentPassword() {
	self := s.testUUID.String()
	req := &model.UpdateUserRequest{UserID: self, ActorID: self, Email: "new@example.com", CurrentPassword: "password123"}

	s.mockValidator.EXPECT().Validate(s.ctx, req).Return(nil)
	s.mockUserRepo.EXPECT().GetByID(s.ctx, self).Return(&domain.User{ID: s.testUUID, Password: s.hashedPass}, nil)
	s.mockUserRepo.EXPECT().Update(s.ctx, gomock.Any()).Return(&domain.User{ID: s.testUUID, Email: "new@example.com"}, nil)

	result, err := s.userService.UpdateUser(s.ctx, req)
	s.Require().NoError(err)
	s.Equal("new@example.com", result.Email)
}

// A Google-only account has no password to confirm; it sets one through
// forgot-password (which proves control of the mailbox) instead.
func (s *userServiceTestSuite) TestUpdateUser_SelfChangeWithoutAStoredPassword() {
	self := s.testUUID.String()
	req := &model.UpdateUserRequest{UserID: self, ActorID: self, Password: "Passw0rd!", CurrentPassword: "anything"}

	s.mockValidator.EXPECT().Validate(s.ctx, req).Return(nil)
	s.mockUserRepo.EXPECT().GetByID(s.ctx, self).Return(&domain.User{ID: s.testUUID}, nil)

	_, err := s.userService.UpdateUser(s.ctx, req)
	s.ErrorIs(err, myerrors.ErrPasswordNotSet)
}

func (s *userServiceTestSuite) TestUpdateUser_SelfNameChangeNeedsNoPassword() {
	self := s.testUUID.String()
	req := &model.UpdateUserRequest{UserID: self, ActorID: self, Name: "New Name"}

	s.mockValidator.EXPECT().Validate(s.ctx, req).Return(nil)
	s.mockUserRepo.EXPECT().Update(s.ctx, gomock.Any()).Return(&domain.User{ID: s.testUUID, Name: "New Name"}, nil)

	_, err := s.userService.UpdateUser(s.ctx, req)
	s.NoError(err)
}

func (s *userServiceTestSuite) TestUpdateUser_Success_NameOnly() {
	req := &model.UpdateUserRequest{
		UserID: s.testUUID.String(),
		Name:   "Updated Name",
	}

	updatedUser := &domain.User{
		ID:            s.testUUID,
		Name:          "Updated Name",
		Email:         "test@example.com",
		Password:      s.hashedPass,
		Role:          "user",
		VerifiedEmail: false,
	}

	s.mockValidator.EXPECT().
		Validate(s.ctx, req).
		Return(nil)

	s.mockUserRepo.EXPECT().
		Update(s.ctx, gomock.Any()).
		Return(updatedUser, nil)

	result, err := s.userService.UpdateUser(s.ctx, req)

	s.NoError(err)
	s.Equal("Updated Name", result.Name)
}

func (s *userServiceTestSuite) TestUpdateUser_Success_EmailOnly() {
	req := &model.UpdateUserRequest{
		UserID:  s.testUUID.String(),
		ActorID: adminActor,
		Email:   "newemail@example.com",
	}

	updatedUser := &domain.User{
		ID:            s.testUUID,
		Name:          "Test User",
		Email:         "newemail@example.com",
		Password:      s.hashedPass,
		Role:          "user",
		VerifiedEmail: false,
	}

	s.mockValidator.EXPECT().
		Validate(s.ctx, req).
		Return(nil)

	s.mockUserRepo.EXPECT().
		Update(s.ctx, gomock.Any()).
		Return(updatedUser, nil)

	result, err := s.userService.UpdateUser(s.ctx, req)

	s.NoError(err)
	s.Equal("newemail@example.com", result.Email)
}

func (s *userServiceTestSuite) TestUpdateUser_Success_WithPassword() {
	req := &model.UpdateUserRequest{
		UserID:   s.testUUID.String(),
		ActorID:  adminActor,
		Name:     "Updated Name",
		Password: "newpassword123",
	}

	updatedUser := &domain.User{
		ID:            s.testUUID,
		Name:          "Updated Name",
		Email:         "test@example.com",
		Password:      s.hashedPass,
		Role:          "user",
		VerifiedEmail: false,
	}

	s.mockValidator.EXPECT().
		Validate(s.ctx, req).
		Return(nil)

	s.mockUserRepo.EXPECT().
		Update(s.ctx, gomock.Any()).
		DoAndReturn(func(_ context.Context, user *domain.User) (*domain.User, error) {
			// Verify password was hashed
			s.NotEqual("newpassword123", user.Password)
			return updatedUser, nil
		})
	// A password change ends every session.
	s.mockTokenRepo.EXPECT().DeleteAll(s.ctx, s.testUUID.String()).Return(nil)

	result, err := s.userService.UpdateUser(s.ctx, req)

	s.NoError(err)
	s.Equal("Updated Name", result.Name)
}

// The password is already saved and token_version bumped, so a failed cleanup
// must not turn the change into an error.
func (s *userServiceTestSuite) TestUpdateUser_WithPassword_TokenCleanupFailureIsNotFatal() {
	req := &model.UpdateUserRequest{UserID: s.testUUID.String(), ActorID: adminActor, Password: "newpassword123"}

	s.mockValidator.EXPECT().Validate(s.ctx, req).Return(nil)
	s.mockUserRepo.EXPECT().Update(s.ctx, gomock.Any()).Return(&domain.User{ID: s.testUUID}, nil)
	s.mockTokenRepo.EXPECT().DeleteAll(s.ctx, s.testUUID.String()).Return(myerrors.ErrDeleteAllTokenFailed)

	result, err := s.userService.UpdateUser(s.ctx, req)

	s.NoError(err)
	s.Equal(s.testUUID, result.ID)
}

func (s *userServiceTestSuite) TestUpdateUser_Success_AllFields() {
	req := &model.UpdateUserRequest{
		UserID:   s.testUUID.String(),
		ActorID:  adminActor,
		Name:     "New Name",
		Email:    "newemail@example.com",
		Password: "newpassword123",
	}

	updatedUser := &domain.User{
		ID:            s.testUUID,
		Name:          "New Name",
		Email:         "newemail@example.com",
		Password:      s.hashedPass,
		Role:          "user",
		VerifiedEmail: false,
	}

	s.mockValidator.EXPECT().
		Validate(s.ctx, req).
		Return(nil)

	s.mockUserRepo.EXPECT().
		Update(s.ctx, gomock.Any()).
		Return(updatedUser, nil)
	s.mockTokenRepo.EXPECT().DeleteAll(s.ctx, s.testUUID.String()).Return(nil)

	result, err := s.userService.UpdateUser(s.ctx, req)

	s.NoError(err)
	s.Equal("New Name", result.Name)
	s.Equal("newemail@example.com", result.Email)
}

func (s *userServiceTestSuite) TestUpdateUser_ValidationError() {
	req := &model.UpdateUserRequest{
		UserID: "",
	}

	validationErr := errors.New("validation failed")

	s.mockValidator.EXPECT().
		Validate(s.ctx, req).
		Return(validationErr)

	result, err := s.userService.UpdateUser(s.ctx, req)

	s.Error(err)
	s.ErrorIs(err, validationErr)
	s.Nil(result)
}

func (s *userServiceTestSuite) TestUpdateUser_EmptyUpdateFields() {
	req := &model.UpdateUserRequest{
		UserID:   s.testUUID.String(),
		Name:     "",
		Email:    "",
		Password: "",
	}

	s.mockValidator.EXPECT().
		Validate(s.ctx, req).
		Return(nil)

	result, err := s.userService.UpdateUser(s.ctx, req)

	s.Error(err)
	s.Equal(myerrors.ErrInvalidRequest, err)
	s.Nil(result)
}

func (s *userServiceTestSuite) TestUpdateUser_EmailAlreadyInUse() {
	req := &model.UpdateUserRequest{
		UserID:  s.testUUID.String(),
		ActorID: adminActor,
		Email:   "existing@example.com",
	}

	s.mockValidator.EXPECT().
		Validate(s.ctx, req).
		Return(nil)

	s.mockUserRepo.EXPECT().
		Update(s.ctx, gomock.Any()).
		Return(nil, myerrors.ErrEmailAlreadyInUse)

	result, err := s.userService.UpdateUser(s.ctx, req)

	s.Error(err)
	s.Equal(myerrors.ErrEmailAlreadyInUse, err)
	s.Nil(result)
}

func (s *userServiceTestSuite) TestUpdateUser_UserNotFound() {
	req := &model.UpdateUserRequest{
		UserID: s.testUUID.String(),
		Name:   "Updated Name",
	}

	s.mockValidator.EXPECT().
		Validate(s.ctx, req).
		Return(nil)

	s.mockUserRepo.EXPECT().
		Update(s.ctx, gomock.Any()).
		Return(nil, myerrors.ErrUserNotFound)

	result, err := s.userService.UpdateUser(s.ctx, req)

	s.Error(err)
	s.Equal(myerrors.ErrUserNotFound, err)
	s.Nil(result)
}

// ==================== UpdatePassOrVerify Tests ====================

func (s *userServiceTestSuite) TestUpdatePassOrVerify_Success_PasswordOnly() {
	req := &model.UpdatePassOrVerifyRequest{
		Password: "newpassword123",
	}

	userID := s.testUUID.String()

	s.mockValidator.EXPECT().
		Validate(s.ctx, req).
		Return(nil)

	s.mockUserRepo.EXPECT().
		UpdatePassOrVerify(s.ctx, gomock.Any(), userID).
		DoAndReturn(func(_ context.Context, user *domain.User, _ string) error {
			// Verify password was hashed
			s.NotEqual("newpassword123", user.Password)
			return nil
		})

	err := s.userService.UpdatePassOrVerify(s.ctx, req, userID)

	s.NoError(err)
}

func (s *userServiceTestSuite) TestUpdatePassOrVerify_Success_VerifiedEmailOnly() {
	req := &model.UpdatePassOrVerifyRequest{
		VerifiedEmail: true,
	}

	userID := s.testUUID.String()

	s.mockValidator.EXPECT().
		Validate(s.ctx, req).
		Return(nil)

	s.mockUserRepo.EXPECT().
		UpdatePassOrVerify(s.ctx, gomock.Any(), userID).
		Return(nil)

	err := s.userService.UpdatePassOrVerify(s.ctx, req, userID)

	s.NoError(err)
}

func (s *userServiceTestSuite) TestUpdatePassOrVerify_Success_BothFields() {
	req := &model.UpdatePassOrVerifyRequest{
		Password:      "newpassword123",
		VerifiedEmail: true,
	}

	userID := s.testUUID.String()

	s.mockValidator.EXPECT().
		Validate(s.ctx, req).
		Return(nil)

	s.mockUserRepo.EXPECT().
		UpdatePassOrVerify(s.ctx, gomock.Any(), userID).
		Return(nil)

	err := s.userService.UpdatePassOrVerify(s.ctx, req, userID)

	s.NoError(err)
}

func (s *userServiceTestSuite) TestUpdatePassOrVerify_ValidationError() {
	req := &model.UpdatePassOrVerifyRequest{}

	validationErr := errors.New("validation failed")

	s.mockValidator.EXPECT().
		Validate(s.ctx, req).
		Return(validationErr)

	err := s.userService.UpdatePassOrVerify(s.ctx, req, s.testUUID.String())

	s.Error(err)
	s.ErrorIs(err, validationErr)
}

func (s *userServiceTestSuite) TestUpdatePassOrVerify_EmptyFields() {
	req := &model.UpdatePassOrVerifyRequest{
		Password:      "",
		VerifiedEmail: false,
	}

	s.mockValidator.EXPECT().
		Validate(s.ctx, req).
		Return(nil)

	err := s.userService.UpdatePassOrVerify(s.ctx, req, s.testUUID.String())

	s.Error(err)
	s.Equal(myerrors.ErrInvalidRequest, err)
}

func (s *userServiceTestSuite) TestUpdatePassOrVerify_RepositoryError() {
	req := &model.UpdatePassOrVerifyRequest{
		Password: "newpassword123",
	}

	userID := s.testUUID.String()

	s.mockValidator.EXPECT().
		Validate(s.ctx, req).
		Return(nil)

	s.mockUserRepo.EXPECT().
		UpdatePassOrVerify(s.ctx, gomock.Any(), userID).
		Return(myerrors.ErrUpdatePassOrVerifyFailed)

	err := s.userService.UpdatePassOrVerify(s.ctx, req, userID)

	s.Error(err)
	s.Equal(myerrors.ErrUpdatePassOrVerifyFailed, err)
}

// ==================== DeleteUser Tests ====================

func (s *userServiceTestSuite) TestDeleteUser_Success() {
	userID := s.testUUID.String()

	s.mockUserRepo.EXPECT().
		Delete(s.ctx, userID).
		Return(nil)

	err := s.userService.DeleteUser(s.ctx, userID)

	s.NoError(err)
}

func (s *userServiceTestSuite) TestDeleteUser_UserNotFound() {
	userID := s.testUUID.String()

	s.mockUserRepo.EXPECT().
		Delete(s.ctx, userID).
		Return(myerrors.ErrUserNotFound)

	err := s.userService.DeleteUser(s.ctx, userID)

	s.Error(err)
	s.Equal(myerrors.ErrUserNotFound, err)
}

func (s *userServiceTestSuite) TestDeleteUser_RepositoryError() {
	userID := s.testUUID.String()

	s.mockUserRepo.EXPECT().
		Delete(s.ctx, userID).
		Return(myerrors.ErrDeleteUserFailed)

	err := s.userService.DeleteUser(s.ctx, userID)

	s.Error(err)
	s.Equal(myerrors.ErrDeleteUserFailed, err)
}

// ==================== CreateGoogleUser Tests ====================

func (s *userServiceTestSuite) TestCreateGoogleUser_Success_NewUser() {
	req := &model.CreateGoogleUserRequest{
		Name:          "Google User",
		Email:         "google@example.com",
		VerifiedEmail: true,
	}

	s.mockValidator.EXPECT().
		Validate(s.ctx, req).
		Return(nil)

	s.mockUserRepo.EXPECT().
		GetByEmail(s.ctx, req.Email).
		Return(nil, myerrors.ErrUserNotFound)

	s.mockUserRepo.EXPECT().
		Create(s.ctx, gomock.Any()).
		DoAndReturn(func(_ context.Context, user *domain.User) (*domain.User, error) {
			user.ID = s.testUUID
			return user, nil
		})

	result, err := s.userService.CreateGoogleUser(s.ctx, req)

	s.NoError(err)
	s.Equal(req.Name, result.Name)
	s.Equal(req.Email, result.Email)
	s.Equal(req.VerifiedEmail, result.VerifiedEmail)
}

func (s *userServiceTestSuite) TestCreateGoogleUser_Success_ExistingUser() {
	req := &model.CreateGoogleUserRequest{
		Name:          "Google User",
		Email:         "existing@example.com",
		VerifiedEmail: true,
	}

	existingUser := &domain.User{
		ID:            s.testUUID,
		Name:          "Existing User",
		Email:         "existing@example.com",
		Password:      s.hashedPass,
		Role:          "user",
		VerifiedEmail: false,
		CreatedAt:     time.Now().Add(-24 * time.Hour),
		UpdatedAt:     time.Now().Add(-24 * time.Hour),
	}

	s.mockValidator.EXPECT().
		Validate(s.ctx, req).
		Return(nil)

	s.mockUserRepo.EXPECT().
		GetByEmail(s.ctx, req.Email).
		Return(existingUser, nil)

	gomock.InOrder(
		s.mockUserRepo.EXPECT().TakeOverUnverified(s.ctx, s.testUUID.String()).Return(nil),
		s.mockTokenRepo.EXPECT().DeleteAll(s.ctx, s.testUUID.String()).Return(nil),
	)

	result, err := s.userService.CreateGoogleUser(s.ctx, req)

	s.NoError(err)
	s.Equal(existingUser.Email, result.Email)
	s.Equal("Existing User", result.Name, "Google profile must not overwrite local fields")
	s.True(result.VerifiedEmail)
	s.Empty(result.Password, "a password set before the email was proven must not survive")
}

// Regression: an unverified Google email used to be linked to an existing account
// with the same address, which allowed account takeover.
func (s *userServiceTestSuite) TestCreateGoogleUser_UnverifiedEmailRejected() {
	req := &model.CreateGoogleUserRequest{
		Name:          "Attacker",
		Email:         "victim@example.com",
		VerifiedEmail: false,
	}

	s.mockValidator.EXPECT().Validate(s.ctx, req).Return(nil)

	result, err := s.userService.CreateGoogleUser(s.ctx, req)

	s.ErrorIs(err, myerrors.ErrProviderEmailNotVerified)
	s.Nil(result)
}

func (s *userServiceTestSuite) TestCreateGoogleUser_ValidationError() {
	req := &model.CreateGoogleUserRequest{
		Name:  "",
		Email: "invalid-email",
	}

	validationErr := errors.New("validation failed")

	s.mockValidator.EXPECT().
		Validate(s.ctx, req).
		Return(validationErr)

	result, err := s.userService.CreateGoogleUser(s.ctx, req)

	s.Error(err)
	s.ErrorIs(err, validationErr)
	s.Nil(result)
}

func (s *userServiceTestSuite) TestCreateGoogleUser_GetUserError() {
	req := &model.CreateGoogleUserRequest{
		Name:          "Google User",
		Email:         "google@example.com",
		VerifiedEmail: true,
	}

	s.mockValidator.EXPECT().
		Validate(s.ctx, req).
		Return(nil)

	s.mockUserRepo.EXPECT().
		GetByEmail(s.ctx, req.Email).
		Return(nil, myerrors.ErrGetUserFailed)

	result, err := s.userService.CreateGoogleUser(s.ctx, req)

	s.Error(err)
	s.Equal(myerrors.ErrGetUserFailed, err)
	s.Nil(result)
}

func (s *userServiceTestSuite) TestCreateGoogleUser_CreateError() {
	req := &model.CreateGoogleUserRequest{
		Name:          "Google User",
		Email:         "google@example.com",
		VerifiedEmail: true,
	}

	s.mockValidator.EXPECT().
		Validate(s.ctx, req).
		Return(nil)

	s.mockUserRepo.EXPECT().
		GetByEmail(s.ctx, req.Email).
		Return(nil, myerrors.ErrUserNotFound)

	s.mockUserRepo.EXPECT().
		Create(s.ctx, gomock.Any()).
		Return(nil, myerrors.ErrCreateUserFailed)

	result, err := s.userService.CreateGoogleUser(s.ctx, req)

	s.Error(err)
	s.Equal(myerrors.ErrCreateUserFailed, err)
	s.Nil(result)
}

func (s *userServiceTestSuite) TestCreateGoogleUser_UpdateError() {
	req := &model.CreateGoogleUserRequest{
		Name:          "Google User",
		Email:         "existing@example.com",
		VerifiedEmail: true,
	}

	existingUser := &domain.User{
		ID:            s.testUUID,
		Name:          "Existing User",
		Email:         "existing@example.com",
		Password:      s.hashedPass,
		Role:          "user",
		VerifiedEmail: false,
	}

	s.mockValidator.EXPECT().
		Validate(s.ctx, req).
		Return(nil)

	s.mockUserRepo.EXPECT().
		GetByEmail(s.ctx, req.Email).
		Return(existingUser, nil)

	s.mockUserRepo.EXPECT().
		TakeOverUnverified(s.ctx, s.testUUID.String()).
		Return(myerrors.ErrUpdatePassOrVerifyFailed)

	result, err := s.userService.CreateGoogleUser(s.ctx, req)

	s.ErrorIs(err, myerrors.ErrUpdatePassOrVerifyFailed)
	s.Nil(result)
}

func (s *userServiceTestSuite) TestCreateGoogleUser_VerifiedLocalAccountIsLinkedUntouched() {
	req := &model.CreateGoogleUserRequest{Name: "G", Email: "owner@example.com", VerifiedEmail: true}
	existing := &domain.User{ID: s.testUUID, Email: req.Email, Password: s.hashedPass, VerifiedEmail: true}

	s.mockValidator.EXPECT().Validate(s.ctx, req).Return(nil)
	s.mockUserRepo.EXPECT().GetByEmail(s.ctx, req.Email).Return(existing, nil)
	// No takeover and no session revocation: the local owner already proved the address.

	result, err := s.userService.CreateGoogleUser(s.ctx, req)

	s.Require().NoError(err)
	s.Equal(s.hashedPass, result.Password)
}

// The takeover already bumped token_version, so old sessions are dead; a failed
// row cleanup must not fail the rightful owner's sign-in.
func (s *userServiceTestSuite) TestCreateGoogleUser_TokenCleanupFailureIsNotFatal() {
	req := &model.CreateGoogleUserRequest{Name: "G", Email: "owner@example.com", VerifiedEmail: true}
	existing := &domain.User{ID: s.testUUID, Email: req.Email, Password: s.hashedPass}

	s.mockValidator.EXPECT().Validate(s.ctx, req).Return(nil)
	s.mockUserRepo.EXPECT().GetByEmail(s.ctx, req.Email).Return(existing, nil)
	s.mockUserRepo.EXPECT().TakeOverUnverified(s.ctx, s.testUUID.String()).Return(nil)
	s.mockTokenRepo.EXPECT().DeleteAll(s.ctx, s.testUUID.String()).Return(myerrors.ErrDeleteAllTokenFailed)

	result, err := s.userService.CreateGoogleUser(s.ctx, req)

	s.Require().NoError(err)
	s.True(result.VerifiedEmail)
	s.Empty(result.Password)
	s.Equal(1, result.TokenVersion, "the returned user matches the bumped version")
}

func (s *userServiceTestSuite) TestMarkEmailVerified_UsesBoundEmail() {
	s.mockUserRepo.EXPECT().MarkEmailVerified(s.ctx, s.testUUID.String(), "a@example.com").Return(nil)
	s.NoError(s.userService.MarkEmailVerified(s.ctx, s.testUUID.String(), "a@example.com"))
}

func (s *userServiceTestSuite) TestMarkEmailVerified_EmailChangedIsInvalidToken() {
	s.mockUserRepo.EXPECT().MarkEmailVerified(s.ctx, s.testUUID.String(), "old@example.com").
		Return(myerrors.ErrUserNotFound)
	s.ErrorIs(s.userService.MarkEmailVerified(s.ctx, s.testUUID.String(), "old@example.com"), myerrors.ErrInvalidToken)
}

// Tokens issued before this change carry no email: they cannot verify anything.
func (s *userServiceTestSuite) TestMarkEmailVerified_NoEmailClaimIsInvalidToken() {
	s.ErrorIs(s.userService.MarkEmailVerified(s.ctx, s.testUUID.String(), ""), myerrors.ErrInvalidToken)
}

func (s *userServiceTestSuite) TestCreateGoogleUser_TakeoverReturnsBumpedTokenVersion() {
	req := &model.CreateGoogleUserRequest{Name: "G", Email: "owner@example.com", VerifiedEmail: true}
	existing := &domain.User{ID: s.testUUID, Email: req.Email, Password: s.hashedPass, TokenVersion: 2}

	s.mockValidator.EXPECT().Validate(s.ctx, req).Return(nil)
	s.mockUserRepo.EXPECT().GetByEmail(s.ctx, req.Email).Return(existing, nil)
	s.mockUserRepo.EXPECT().TakeOverUnverified(s.ctx, s.testUUID.String()).Return(nil)
	s.mockTokenRepo.EXPECT().DeleteAll(s.ctx, s.testUUID.String()).Return(nil)

	result, err := s.userService.CreateGoogleUser(s.ctx, req)

	s.Require().NoError(err)
	s.Equal(3, result.TokenVersion, "tokens for the new owner must match the bumped version")
}
