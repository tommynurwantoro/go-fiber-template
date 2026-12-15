package myerrors

import "errors"

var (
	ErrUserNotFound             = errors.New("user not found")
	ErrEmailAlreadyInUse        = errors.New("email already in use")
	ErrGetUserFailed            = errors.New("failed to get user")
	ErrCreateUserFailed         = errors.New("failed to create user")
	ErrUpdateUserFailed         = errors.New("failed to update user")
	ErrDeleteUserFailed         = errors.New("failed to delete user")
	ErrUpdatePassOrVerifyFailed = errors.New("failed to update user password or verifiedEmail")
	ErrInvalidEmailOrPassword   = errors.New("invalid email or password")
	ErrInvalidPassword          = errors.New("invalid password")

	// Changing your own email or password needs your current password, so a stolen
	// access token cannot be turned into a permanent account takeover.
	ErrCurrentPasswordRequired = errors.New("current_password is required to change your email or password")
	ErrWrongCurrentPassword    = errors.New("current password is incorrect")
	ErrPasswordNotSet          = errors.New("this account has no password yet: set one with forgot-password first")
)
