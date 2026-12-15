package repository

import (
	"app/internal/domain"
	"context"
)

//go:generate mockgen -source=user_repository.go -destination=../../adapter/database/repository/mocks/user_repository.go -package=mocks
type UserRepository interface {
	GetAll(ctx context.Context, limit, offset int, search string) ([]domain.User, int64, error)
	GetByID(ctx context.Context, id string) (*domain.User, error)
	GetByEmail(ctx context.Context, email string) (*domain.User, error)
	Create(ctx context.Context, user *domain.User) (*domain.User, error)
	Update(ctx context.Context, user *domain.User) (*domain.User, error)
	UpdatePassOrVerify(ctx context.Context, user *domain.User, id string) error
	// TakeOverUnverified marks an unverified account verified and clears its password,
	// for when the email's owner has proven it elsewhere (e.g. Google sign-in).
	// Returns ErrUserNotFound if the account is missing or already verified.
	TakeOverUnverified(ctx context.Context, id string) error
	// MarkEmailVerified verifies the account only while its email is still email.
	// Returns ErrUserNotFound if the account is missing or its email has changed.
	MarkEmailVerified(ctx context.Context, id, email string) error
	Delete(ctx context.Context, id string) error
}
