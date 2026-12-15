package validator

import (
	"unicode"

	ut "github.com/go-playground/universal-translator"
	"github.com/go-playground/validator/v10"
)

const (
	StrongPassword string = "strong-password"
	// BcryptMax limits a password to the 72 bytes bcrypt accepts. Use it on every
	// password that gets hashed: `max` counts characters, so a password of 30
	// emoji passes max=72 and then fails to hash.
	BcryptMax string = "bcrypt-max"

	bcryptMaxBytes = 72
)

func RegisterCustomValidator(validate *validator.Validate, trans ut.Translator) {
	_ = validate.RegisterValidation(StrongPassword, validateStrongPassword)
	_ = validate.RegisterTranslation(StrongPassword, trans, validateStrongPasswordMessage, validateStrongPasswordField)
	_ = validate.RegisterValidation(BcryptMax, validateBcryptMax)
	_ = validate.RegisterTranslation(BcryptMax, trans, validateBcryptMaxMessage, validateBcryptMaxField)
}

func validateBcryptMax(fl validator.FieldLevel) bool {
	return len(fl.Field().String()) <= bcryptMaxBytes
}

func validateBcryptMaxMessage(ut ut.Translator) error {
	return ut.Add(
		BcryptMax,
		"{0} must be at most 72 bytes (accented letters and emoji take 2 to 4 bytes each)",
		true,
	)
}

func validateBcryptMaxField(ut ut.Translator, fe validator.FieldError) string {
	t, _ := ut.T(BcryptMax, fe.Field())
	return t
}

func validateStrongPassword(fl validator.FieldLevel) bool {
	input := fl.Field().String()
	var (
		hasUpper   = false
		hasLower   = false
		hasSpecial = false
	)

	for _, char := range input {
		switch {
		case unicode.IsUpper(char):
			hasUpper = true
		case unicode.IsLower(char):
			hasLower = true
		case unicode.IsPunct(char) || unicode.IsSymbol(char):
			hasSpecial = true
		}
	}

	return hasUpper && hasLower && hasSpecial
}

func validateStrongPasswordMessage(ut ut.Translator) error {
	return ut.Add(
		StrongPassword,
		"{0} must contain at least one uppercase letter, one lowercase letter and one special character",
		true,
	)
}

func validateStrongPasswordField(ut ut.Translator, fe validator.FieldError) string {
	t, _ := ut.T(StrongPassword, fe.Field())
	return t
}
