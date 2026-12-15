package model_test

import (
	"app/internal/application/model"
	"app/internal/pkg/validator"
	"context"
	"fmt"
	"strings"
	"testing"
)

// Every request DTO must be validated with the real validator at least once.
// go-playground/validator panics on unknown tags (for example `password`),
// and service tests mock the validator, so this is the only place that catches it.
// Add new request DTOs to this list.
func TestRequestDTOs_UseOnlyRegisteredValidationTags(t *testing.T) {
	v := validator.NewGoValidator()

	dtos := []any{
		&model.RegisterRequest{},
		&model.LoginRequest{},
		&model.LogoutRequest{},
		&model.RefreshTokenRequest{},
		&model.ForgotPasswordRequest{},
		&model.ResetPasswordRequest{},
		&model.VerifyEmailRequest{},
		&model.GoogleLoginRequest{},
		&model.GetUserRequest{},
		&model.CreateUserRequest{},
		&model.UpdatePassOrVerifyRequest{Password: "Passw0rd!"},
		&model.UpdateUserRequest{Password: "Passw0rd!"},
		&model.CreateGoogleUserRequest{},
	}

	for _, dto := range dtos {
		t.Run(fmt.Sprintf("%T", dto), func(t *testing.T) {
			defer func() {
				if r := recover(); r != nil {
					t.Fatalf("validation panicked: %v", r)
				}
			}()
			_ = v.Validate(context.Background(), dto)
		})
	}
}

func TestStrongPassword_AppliedWherePasswordsAreSet(t *testing.T) {
	v := validator.NewGoValidator()
	ctx := context.Background()

	weak := "alllowercase1"
	cases := map[string]any{
		"register":       &model.RegisterRequest{Name: "n", Email: "a@b.co", Password: weak},
		"create user":    &model.CreateUserRequest{Name: "n", Email: "a@b.co", Password: weak, Role: "user"},
		"reset password": &model.ResetPasswordRequest{Token: "t", Password: weak},
		"update user":    &model.UpdateUserRequest{UserID: "123e4567-e89b-12d3-a456-426614174000", Password: weak},
	}
	for name, dto := range cases {
		if err := v.Validate(ctx, dto); err == nil {
			t.Errorf("%s: weak password accepted", name)
		}
	}

	// Login must not enforce the policy, or users with older passwords get locked out.
	if err := v.Validate(ctx, &model.LoginRequest{Email: "a@b.co", Password: weak}); err != nil {
		t.Errorf("login rejected a password on policy grounds: %v", err)
	}
}

// bcrypt refuses passwords over 72 bytes. A password that passes validation and
// then fails to hash is a 500, and on reset-password it also burns the token.
func TestPasswordsThatGetHashed_FitBcrypt(t *testing.T) {
	v := validator.NewGoValidator()
	ctx := context.Background()

	long := "Aa!" + strings.Repeat("ä", 35) // 38 characters, 73 bytes
	cases := map[string]any{
		"register":       &model.RegisterRequest{Name: "n", Email: "a@b.co", Password: long},
		"create user":    &model.CreateUserRequest{Name: "n", Email: "a@b.co", Password: long, Role: "user"},
		"reset password": &model.ResetPasswordRequest{Token: "t", Password: long},
		"update user":    &model.UpdateUserRequest{UserID: "123e4567-e89b-12d3-a456-426614174000", Password: long},
		"update pass":    &model.UpdatePassOrVerifyRequest{Password: long},
	}
	for name, dto := range cases {
		if err := v.Validate(ctx, dto); err == nil {
			t.Errorf("%s: %d-byte password accepted", name, len(long))
		}
	}
}

// Regression: Google sign-up accepted 255-character emails while every other
// endpoint capped them at 50, so such users could not use forgot-password (the
// only way for a Google-only account to get a password) or log in.
func TestEmailLimits_MatchAcrossEndpoints(t *testing.T) {
	v := validator.NewGoValidator()
	ctx := context.Background()

	email := strings.Repeat("a", 60) + "@" + strings.Repeat("b", 40) + ".example.com" // 113 characters
	uid := "123e4567-e89b-12d3-a456-426614174000"
	dtos := map[string]any{
		"register":        &model.RegisterRequest{Name: "n", Email: email, Password: "Passw0rd!"},
		"login":           &model.LoginRequest{Email: email, Password: "x"},
		"forgot password": &model.ForgotPasswordRequest{Email: email},
		"create user":     &model.CreateUserRequest{Name: "n", Email: email, Password: "Passw0rd!", Role: "user"},
		"update user":     &model.UpdateUserRequest{UserID: uid, Email: email},
		"google user":     &model.CreateGoogleUserRequest{Name: "n", Email: email},
	}
	for name, dto := range dtos {
		if err := v.Validate(ctx, dto); err != nil {
			t.Errorf("%s rejected a %d-character email: %v", name, len(email), err)
		}
	}
}

func TestGetUserRequest_RejectsNonPositivePaging(t *testing.T) {
	v := validator.NewGoValidator()
	for _, req := range []model.GetUserRequest{
		{Page: 0, Limit: 10},
		{Page: 1, Limit: 0},
		{Page: 1, Limit: -1},
		{Page: -1, Limit: 10},
		{Page: 1, Limit: 101},
	} {
		if err := v.Validate(context.Background(), &req); err == nil {
			t.Errorf("page=%d limit=%d accepted", req.Page, req.Limit)
		}
	}
}
