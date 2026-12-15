package domain

import (
	"time"

	"github.com/google/uuid"
)

type Token struct {
	ID        uuid.UUID `gorm:"primaryKey;not null" json:"id"`
	Token     string    `gorm:"not null" json:"token"`
	UserID    uuid.UUID `gorm:"not null"`
	Type      TokenType `gorm:"not null" json:"type"`
	Expires   time.Time `gorm:"not null" json:"expires"`
	CreatedAt time.Time `gorm:"autoCreateTime:milli"`
	UpdatedAt time.Time `gorm:"autoCreateTime:milli;autoUpdateTime:milli"`
	User      *User     `gorm:"foreignKey:user_id;references:id"`
	// Version is the user's token_version the token was signed with, read from the
	// signed token. Not stored: comparing it with the user's current version is
	// what revokes a token, even when deleting its row failed.
	Version int `gorm:"-" json:"-"`
}

type TokenType string

const (
	TokenTypeAccess        TokenType = "access"
	TokenTypeRefresh       TokenType = "refresh"
	TokenTypeResetPassword TokenType = "resetPassword"
	TokenTypeVerifyEmail   TokenType = "verifyEmail"
)

func (t TokenType) String() string {
	return string(t)
}
