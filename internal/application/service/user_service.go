package service

import (
	"app/internal/application/model"
	"app/internal/domain"
	"app/internal/domain/myerrors"
	"app/internal/domain/repository"
	"app/internal/pkg/crypto"
	"app/internal/pkg/validator"
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/tommynurwantoro/golog"
)

//go:generate mockgen -source=user_service.go -destination=mocks/user_service.go -package=mocks
type UserService interface {
	GetUsers(ctx context.Context, params *model.GetUserRequest) ([]domain.User, int64, error)
	GetUserByID(ctx context.Context, id string) (*domain.User, error)
	GetUserByEmail(ctx context.Context, email string) (*domain.User, error)
	CreateUser(ctx context.Context, req *model.CreateUserRequest) (*domain.User, error)
	UpdatePassOrVerify(ctx context.Context, req *model.UpdatePassOrVerifyRequest, id string) error
	// MarkEmailVerified verifies the account only if its email is still email,
	// the address the verification link was sent to. Otherwise ErrInvalidToken.
	MarkEmailVerified(ctx context.Context, id, email string) error
	UpdateUser(ctx context.Context, req *model.UpdateUserRequest) (*domain.User, error)
	DeleteUser(ctx context.Context, id string) error
	CreateGoogleUser(ctx context.Context, req *model.CreateGoogleUserRequest) (*domain.User, error)
}

type UserServiceImpl struct {
	UserRepository  repository.UserRepository  `inject:"userRepository"`
	TokenRepository repository.TokenRepository `inject:"tokenRepository"`
	Validator       validator.Validator        `inject:"validator"`
}

func (u *UserServiceImpl) GetUsers(ctx context.Context, req *model.GetUserRequest) ([]domain.User, int64, error) {
	if err := u.Validator.Validate(ctx, req); err != nil {
		return nil, 0, err
	}

	offset := (req.Page - 1) * req.Limit
	users, totalResults, err := u.UserRepository.GetAll(ctx, req.Limit, offset, req.Search)
	if err != nil {
		return nil, 0, err
	}

	return users, totalResults, nil
}

func (u *UserServiceImpl) GetUserByID(ctx context.Context, id string) (*domain.User, error) {
	user, err := u.UserRepository.GetByID(ctx, id)
	if err != nil {
		return nil, err
	}

	return user, nil
}

func (u *UserServiceImpl) GetUserByEmail(ctx context.Context, email string) (*domain.User, error) {
	user, err := u.UserRepository.GetByEmail(ctx, email)
	if err != nil {
		return nil, err
	}

	return user, nil
}

func (u *UserServiceImpl) CreateUser(ctx context.Context, req *model.CreateUserRequest) (*domain.User, error) {
	if err := u.Validator.Validate(ctx, req); err != nil {
		return nil, err
	}

	hashedPassword, err := crypto.HashPassword(req.Password)
	if err != nil {
		golog.Error("Error hashing password", err)
		return nil, myerrors.ErrHashPassword
	}

	user := &domain.User{
		Name:     req.Name,
		Email:    req.Email,
		Password: hashedPassword,
		Role:     req.Role,
	}

	newUser, err := u.UserRepository.Create(ctx, user)
	if err != nil {
		return nil, err
	}

	return newUser, nil
}

func (u *UserServiceImpl) UpdateUser(ctx context.Context, req *model.UpdateUserRequest) (*domain.User, error) {
	if err := u.Validator.Validate(ctx, req); err != nil {
		return nil, err
	}

	if req.Email == "" && req.Name == "" && req.Password == "" {
		return nil, myerrors.ErrInvalidRequest
	}

	editingSomeoneElse := req.ActorID != "" && req.ActorID != req.UserID
	if (req.Email != "" || req.Password != "") && !editingSomeoneElse {
		if err := u.checkCurrentPassword(ctx, req.UserID, req.CurrentPassword); err != nil {
			return nil, err
		}
	}

	if req.Password != "" {
		hashedPassword, err := crypto.HashPassword(req.Password)
		if err != nil {
			golog.Error("Error hashing password", err)
			return nil, myerrors.ErrHashPassword
		}
		req.Password = hashedPassword
	}

	userID, err := uuid.Parse(req.UserID)
	if err != nil {
		return nil, myerrors.ErrInvalidRequest
	}

	updateBody := &domain.User{
		ID:       userID,
		Name:     req.Name,
		Password: req.Password,
		Email:    req.Email,
	}

	updatedUser, err := u.UserRepository.Update(ctx, updateBody)
	if err != nil {
		return nil, err
	}

	if req.Password != "" {
		// The repository bumped token_version, which already rejects every access
		// and refresh token. Deleting the stored tokens is cleanup, so a failure
		// here does not undo a password change that has already been saved.
		if errRevoke := u.TokenRepository.DeleteAll(ctx, userID.String()); errRevoke != nil {
			golog.Error("Error deleting tokens after password change", errRevoke)
		}
	}

	return updatedUser, nil
}

// checkCurrentPassword guards changes to a user's own email or password: an access
// token alone (which may be stolen) is not enough to take the account over.
func (u *UserServiceImpl) checkCurrentPassword(ctx context.Context, userID, currentPassword string) error {
	user, err := u.GetUserByID(ctx, userID)
	if err != nil {
		return err
	}
	if user.Password == "" {
		return myerrors.ErrPasswordNotSet
	}
	if currentPassword == "" {
		return myerrors.ErrCurrentPasswordRequired
	}
	if !crypto.CheckPasswordHash(currentPassword, user.Password) {
		return myerrors.ErrWrongCurrentPassword
	}
	return nil
}

func (u *UserServiceImpl) UpdatePassOrVerify(
	ctx context.Context,
	req *model.UpdatePassOrVerifyRequest,
	id string,
) error {
	if err := u.Validator.Validate(ctx, req); err != nil {
		return err
	}

	if req.Password == "" && !req.VerifiedEmail {
		return myerrors.ErrInvalidRequest
	}

	if req.Password != "" {
		hashedPassword, err := crypto.HashPassword(req.Password)
		if err != nil {
			golog.Error("Error hashing password", err)
			return myerrors.ErrHashPassword
		}
		req.Password = hashedPassword
	}

	updateBody := &domain.User{
		Password:      req.Password,
		VerifiedEmail: req.VerifiedEmail,
	}

	err := u.UserRepository.UpdatePassOrVerify(ctx, updateBody, id)
	if err != nil {
		return err
	}

	return nil
}

func (u *UserServiceImpl) MarkEmailVerified(ctx context.Context, id, email string) error {
	if email == "" {
		return myerrors.ErrInvalidToken
	}

	err := u.UserRepository.MarkEmailVerified(ctx, id, email)
	if errors.Is(err, myerrors.ErrUserNotFound) {
		// The email changed after the link was sent, or the account is gone.
		return myerrors.ErrInvalidToken
	}
	return err
}

func (u *UserServiceImpl) DeleteUser(ctx context.Context, id string) error {
	err := u.UserRepository.Delete(ctx, id)
	if err != nil {
		return err
	}

	return nil
}

func (u *UserServiceImpl) CreateGoogleUser(
	ctx context.Context,
	req *model.CreateGoogleUserRequest,
) (*domain.User, error) {
	if err := u.Validator.Validate(ctx, req); err != nil {
		return nil, err
	}

	// Never create or link an account from an email the provider has not verified:
	// otherwise anyone could claim an existing account by its address.
	if !req.VerifiedEmail {
		return nil, myerrors.ErrProviderEmailNotVerified
	}

	userFromDB, err := u.UserRepository.GetByEmail(ctx, req.Email)
	if err != nil {
		if errors.Is(err, myerrors.ErrUserNotFound) {
			return u.UserRepository.Create(ctx, &domain.User{
				Name:          req.Name,
				Email:         req.Email,
				Role:          "user",
				VerifiedEmail: true,
			})
		}

		golog.Error("Error getting user by email", err)
		return nil, myerrors.ErrGetUserFailed
	}

	if !userFromDB.VerifiedEmail {
		// Whoever registered this address never proved they own it, and Google just
		// proved the caller does. Hand the account to the caller: clear the password
		// and end every session, or a squatter who pre-registered it keeps access.
		id := userFromDB.ID.String()
		if errTakeOver := u.UserRepository.TakeOverUnverified(ctx, id); errTakeOver != nil {
			return nil, errTakeOver
		}
		// TakeOverUnverified bumped token_version, which already rejects every old
		// token; deleting the rows is cleanup and must not fail the sign-in.
		if errRevoke := u.TokenRepository.DeleteAll(ctx, id); errRevoke != nil {
			golog.Error("Error deleting tokens after account takeover", errRevoke)
		}
		userFromDB.VerifiedEmail = true
		userFromDB.Password = ""
		userFromDB.TokenVersion++ // matches the bump in TakeOverUnverified
	}

	return userFromDB, nil
}
