package model

type GetUserRequest struct {
	Page   int    `json:"page" validate:"min=1" example:"1"`
	Limit  int    `json:"limit" validate:"min=1,max=100" example:"10"`
	Search string `json:"search" validate:"omitempty,max=50" example:"example"`
}

type CreateUserRequest struct {
	Name     string `json:"name" validate:"required,max=50" example:"fake name"`
	Email    string `json:"email" validate:"required,email,max=255" example:"fake@example.com"`
	Password string `json:"password" validate:"required,min=8,max=72,bcrypt-max,strong-password" example:"Passw0rd!"`
	Role     string `json:"role" validate:"required,oneof=user admin,max=50" example:"user"`
}

type CreateUserResponse struct {
	ID              string `json:"id" example:"123e4567-e89b-12d3-a456-426614174000"`
	Name            string `json:"name" example:"fake name"`
	Email           string `json:"email" example:"fake@example.com"`
	Role            string `json:"role" example:"user"`
	IsEmailVerified bool   `json:"is_email_verified" example:"false"`
}

type UpdatePassOrVerifyRequest struct {
	Password      string `json:"password" validate:"omitempty,min=8,max=72,bcrypt-max,strong-password" example:"Passw0rd!"`
	VerifiedEmail bool   `json:"verified_email" validate:"omitempty,boolean" example:"false"`
}

type UpdateUserRequest struct {
	UserID string `json:"-" validate:"required,uuid"`
	// ActorID is the authenticated caller, set by the handler. Unless it is set and
	// differs from UserID (an admin editing someone else), changing email or
	// password requires CurrentPassword.
	ActorID         string `json:"-" validate:"omitempty,uuid"`
	Name            string `json:"name" validate:"omitempty,max=50" example:"fake name"`
	Email           string `json:"email" validate:"omitempty,email,max=255" example:"fake@example.com"`
	Password        string `json:"password" validate:"omitempty,min=8,max=72,bcrypt-max,strong-password" example:"Passw0rd!"`
	CurrentPassword string `json:"current_password" validate:"omitempty,max=72" example:"OldPassw0rd!"`
}

type UpdateUserResponse struct {
	ID              string `json:"id" example:"123e4567-e89b-12d3-a456-426614174000"`
	Name            string `json:"name" example:"fake name"`
	Email           string `json:"email" example:"fake@example.com"`
	Role            string `json:"role" example:"user"`
	IsEmailVerified bool   `json:"is_email_verified" example:"false"`
}

type CreateGoogleUserRequest struct {
	Name          string `json:"name" validate:"required,max=255" example:"fake name"`
	Email         string `json:"email" validate:"required,email,max=255" example:"fake@example.com"`
	VerifiedEmail bool   `json:"verified_email" validate:"omitempty,boolean" example:"false"`
}

type GetUserResponse struct {
	ID              string `json:"id" example:"123e4567-e89b-12d3-a456-426614174000"`
	Name            string `json:"name" example:"fake name"`
	Email           string `json:"email" example:"fake@example.com"`
	Role            string `json:"role" example:"user"`
	IsEmailVerified bool   `json:"is_email_verified" example:"false"`
}
