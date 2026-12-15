package repository

import (
	"app/internal/adapter/database"
	"app/internal/domain"
	"app/internal/domain/myerrors"
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/tommynurwantoro/golog"
	"gorm.io/gorm"
)

type TokenRepositoryImpl struct {
	DB database.DatabaseAdapter `inject:"database"`
}

func (r *TokenRepositoryImpl) Create(ctx context.Context, token *domain.Token) (*domain.Token, error) {
	token.ID = uuid.Must(uuid.NewV7())
	result := r.DB.GetDB().WithContext(ctx).Create(token)
	if result.Error != nil {
		golog.Error("Error creating token", result.Error)
		return nil, myerrors.ErrSaveTokenFailed
	}
	return token, nil
}

func (r *TokenRepositoryImpl) Delete(ctx context.Context, tokenType domain.TokenType, userID string) error {
	result := r.DB.GetDB().WithContext(ctx).
		Delete(&domain.Token{}, "type = ? AND user_id = ?", tokenType.String(), userID)

	if result.Error != nil {
		golog.Error("Error deleting token", result.Error)
		return myerrors.ErrDeleteTokenFailed
	}

	return nil
}

func (r *TokenRepositoryImpl) DeleteAll(ctx context.Context, userID string) error {
	result := r.DB.GetDB().WithContext(ctx).Delete(&domain.Token{}, "user_id = ?", userID)

	if result.Error != nil {
		golog.Error("Error deleting all token", result.Error)
		return myerrors.ErrDeleteAllTokenFailed
	}

	return nil
}

func (r *TokenRepositoryImpl) DeleteByTokenAndUserID(
	ctx context.Context, tokenType domain.TokenType, tokenHash, userID string,
) error {
	result := r.DB.GetDB().WithContext(ctx).Delete(
		&domain.Token{},
		"token = ? AND user_id = ? AND type = ? AND expires > ?",
		tokenHash, userID, tokenType.String(), time.Now().UTC(),
	)
	if result.Error != nil {
		golog.Error("Error consuming token", result.Error)
		return myerrors.ErrDeleteTokenFailed
	}
	if result.RowsAffected == 0 {
		return myerrors.ErrTokenNotFound
	}
	return nil
}

func (r *TokenRepositoryImpl) ExistsExpiringAfter(
	ctx context.Context, tokenType domain.TokenType, userID string, t time.Time,
) (bool, error) {
	var count int64
	result := r.DB.GetDB().WithContext(ctx).Model(&domain.Token{}).
		Where("type = ? AND user_id = ? AND expires > ?", tokenType.String(), userID, t.UTC()).
		Count(&count)
	if result.Error != nil {
		golog.Error("Error checking for token", result.Error)
		return false, myerrors.ErrGetTokenByUserIDFailed
	}
	return count > 0, nil
}

func (r *TokenRepositoryImpl) GetByTokenAndUserID(
	ctx context.Context, tokenHash, userID string,
) (*domain.Token, error) {
	var tokenDoc domain.Token

	result := r.DB.GetDB().WithContext(ctx).
		First(&tokenDoc, "token = ? AND user_id = ? AND expires > ?", tokenHash, userID, time.Now().UTC())

	if result.Error != nil {
		if errors.Is(result.Error, gorm.ErrRecordNotFound) {
			return nil, myerrors.ErrTokenNotFound
		}
		golog.Error("Error getting token by token and user id", result.Error)
		return nil, myerrors.ErrGetTokenByUserIDFailed
	}

	return &tokenDoc, nil
}
