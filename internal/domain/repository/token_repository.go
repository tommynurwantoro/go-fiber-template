package repository

import (
	"app/internal/domain"
	"context"
	"time"
)

//go:generate mockgen -source=token_repository.go -destination=../../adapter/database/repository/mocks/token_repository.go -package=mocks
type TokenRepository interface {
	Create(ctx context.Context, token *domain.Token) (*domain.Token, error)
	Delete(ctx context.Context, tokenType domain.TokenType, userID string) error
	DeleteAll(ctx context.Context, userID string) error
	// DeleteByTokenAndUserID removes one unexpired token and returns ErrTokenNotFound when
	// no row matched. Use it to consume single-use tokens atomically.
	DeleteByTokenAndUserID(ctx context.Context, tokenType domain.TokenType, tokenHash, userID string) error
	GetByTokenAndUserID(ctx context.Context, tokenHash, userID string) (*domain.Token, error)
	// ExistsExpiringAfter reports whether userID has a token of tokenType that
	// expires after t.
	ExistsExpiringAfter(ctx context.Context, tokenType domain.TokenType, userID string, t time.Time) (bool, error)
}
