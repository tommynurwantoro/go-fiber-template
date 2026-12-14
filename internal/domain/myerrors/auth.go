package myerrors

import "errors"

var (
	ErrOAuthStateMismatch       = errors.New("oauth state mismatch")
	ErrOAuthFailed              = errors.New("oauth login failed")
	ErrProviderEmailNotVerified = errors.New("email is not verified by the identity provider")
)
