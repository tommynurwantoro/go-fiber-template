package repository

import (
	"app/internal/adapter/database"
	"app/internal/domain"
	"app/internal/domain/myerrors"
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/tommynurwantoro/golog"
	"gorm.io/gorm"
)

type UserRepositoryImpl struct {
	DB database.DatabaseAdapter `inject:"database"`
}

func (r *UserRepositoryImpl) GetAll(
	ctx context.Context,
	limit, offset int,
	search string,
) ([]domain.User, int64, error) {
	if limit < 1 || offset < 0 {
		return nil, 0, myerrors.ErrInvalidRequest
	}

	users := make([]domain.User, 0, limit)
	var totalResults int64

	base := r.DB.GetDB().WithContext(ctx).Model(&domain.User{})
	if search != "" {
		pattern := "%" + search + "%"
		base = base.Where("name LIKE ? OR email LIKE ? OR role LIKE ?", pattern, pattern, pattern)
	}

	// Separate sessions so the count and the page query do not share statement state.
	if err := base.Session(&gorm.Session{}).Count(&totalResults).Error; err != nil {
		golog.Error("Error counting users", err)
		return nil, 0, myerrors.ErrGetUserFailed
	}

	err := base.Session(&gorm.Session{}).
		Order("created_at asc").
		Limit(limit).
		Offset(offset).
		Find(&users).Error
	if err != nil {
		golog.Error("Error getting users", err)
		return nil, 0, myerrors.ErrGetUserFailed
	}

	return users, totalResults, nil
}

func (r *UserRepositoryImpl) GetByID(ctx context.Context, id string) (*domain.User, error) {
	var user domain.User

	result := r.DB.GetDB().WithContext(ctx).First(&user, "id = ?", id)
	if result.Error != nil {
		if errors.Is(result.Error, gorm.ErrRecordNotFound) {
			return nil, myerrors.ErrUserNotFound
		}
		golog.Error("Error getting user by id", result.Error)
		return nil, myerrors.ErrGetUserFailed
	}

	return &user, nil
}

func (r *UserRepositoryImpl) GetByEmail(ctx context.Context, email string) (*domain.User, error) {
	var user domain.User

	result := r.DB.GetDB().WithContext(ctx).First(&user, "email = ?", email)
	if result.Error != nil {
		if errors.Is(result.Error, gorm.ErrRecordNotFound) {
			return nil, myerrors.ErrUserNotFound
		}
		golog.Error("Error getting user by email", result.Error)
		return nil, myerrors.ErrGetUserFailed
	}
	return &user, nil
}

func (r *UserRepositoryImpl) Create(ctx context.Context, user *domain.User) (*domain.User, error) {
	user.ID = uuid.Must(uuid.NewV7())
	result := r.DB.GetDB().WithContext(ctx).Create(user)
	if result.Error != nil {
		if errors.Is(result.Error, gorm.ErrDuplicatedKey) {
			return nil, myerrors.ErrEmailAlreadyInUse
		}

		golog.Error("Error creating user", result.Error)
		return nil, myerrors.ErrCreateUserFailed
	}
	return user, nil
}

func (r *UserRepositoryImpl) Update(ctx context.Context, user *domain.User) (*domain.User, error) {
	if user.ID == uuid.Nil {
		return nil, myerrors.ErrUserNotFound
	}

	fields := map[string]any{}
	if user.Name != "" {
		fields["name"] = user.Name
	}
	if user.Password != "" {
		fields["password"] = user.Password
		// A new password ends every session, as in UpdatePassOrVerify.
		fields["token_version"] = gorm.Expr("token_version + 1")
	}
	if user.Email != "" {
		fields["email"] = user.Email
		// A new address is unproven. SET expressions see the old row, so this only
		// resets verification when the email actually changes.
		fields["verified_email"] = gorm.Expr("CASE WHEN email = ? THEN verified_email ELSE ? END", user.Email, false)
	}
	if len(fields) == 0 {
		return nil, myerrors.ErrInvalidRequest
	}

	result := r.DB.GetDB().WithContext(ctx).Model(&domain.User{}).Where("id = ?", user.ID).Updates(fields)
	if result.Error != nil {
		if errors.Is(result.Error, gorm.ErrDuplicatedKey) {
			return nil, myerrors.ErrEmailAlreadyInUse
		}

		golog.Error("Error updating user", result.Error)
		return nil, myerrors.ErrUpdateUserFailed
	}

	if result.RowsAffected == 0 {
		return nil, myerrors.ErrUserNotFound
	}

	return r.GetByID(ctx, user.ID.String())
}

func (r *UserRepositoryImpl) UpdatePassOrVerify(ctx context.Context, user *domain.User, id string) error {
	fields := map[string]any{}
	if user.Password != "" {
		fields["password"] = user.Password
		// A new password ends every session, including stateless access tokens.
		fields["token_version"] = gorm.Expr("token_version + 1")
	}
	if user.VerifiedEmail {
		fields["verified_email"] = true
	}
	if len(fields) == 0 {
		return myerrors.ErrInvalidRequest
	}

	result := r.DB.GetDB().WithContext(ctx).Model(&domain.User{}).Where("id = ?", id).Updates(fields)
	if result.Error != nil {
		golog.Error("Error updating user password or verified email", result.Error)
		return myerrors.ErrUpdatePassOrVerifyFailed
	}

	if result.RowsAffected == 0 {
		return myerrors.ErrUserNotFound
	}

	return nil
}

func (r *UserRepositoryImpl) TakeOverUnverified(ctx context.Context, id string) error {
	result := r.DB.GetDB().WithContext(ctx).
		Model(&domain.User{}).
		Where("id = ? AND verified_email = ?", id, false).
		Updates(map[string]any{
			"password":       "",
			"verified_email": true,
			"token_version":  gorm.Expr("token_version + 1"),
		})
	if result.Error != nil {
		golog.Error("Error taking over unverified user", result.Error)
		return myerrors.ErrUpdatePassOrVerifyFailed
	}

	if result.RowsAffected == 0 {
		return myerrors.ErrUserNotFound
	}

	return nil
}

func (r *UserRepositoryImpl) MarkEmailVerified(ctx context.Context, id, email string) error {
	result := r.DB.GetDB().WithContext(ctx).
		Model(&domain.User{}).
		Where("id = ? AND email = ?", id, email).
		Update("verified_email", true)
	if result.Error != nil {
		golog.Error("Error marking email verified", result.Error)
		return myerrors.ErrUpdatePassOrVerifyFailed
	}

	if result.RowsAffected == 0 {
		return myerrors.ErrUserNotFound
	}

	return nil
}

func (r *UserRepositoryImpl) Delete(ctx context.Context, id string) error {
	result := r.DB.GetDB().WithContext(ctx).Delete(&domain.User{}, "id = ?", id)
	if result.Error != nil {
		golog.Error("Error deleting user", result.Error)
		return myerrors.ErrDeleteUserFailed
	}

	if result.RowsAffected == 0 {
		return myerrors.ErrUserNotFound
	}

	return nil
}
