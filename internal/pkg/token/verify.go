package token

import (
	"app/internal/domain/myerrors"
	"errors"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
)

// Claims are the JWT claims issued by this service. The registered claims carry
// the user ID (sub), expiry (exp), issued-at (iat) and a unique token ID (jti);
// TokenType distinguishes access, refresh, reset-password and verify-email tokens.
type Claims struct {
	TokenType string `json:"token_type"`
	jwt.RegisteredClaims
}

// Sign issues an HS256 token for userID that expires at expires.
func Sign(userID, tokenType string, expires time.Time, secret string) (string, error) {
	if secret == "" {
		return "", errors.New("jwt secret is empty")
	}

	claims := Claims{
		TokenType: tokenType,
		RegisteredClaims: jwt.RegisteredClaims{
			Subject:   userID,
			IssuedAt:  jwt.NewNumericDate(time.Now()),
			ExpiresAt: jwt.NewNumericDate(expires),
			ID:        uuid.NewString(),
		},
	}

	return jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString([]byte(secret))
}

// VerifyToken checks signature, algorithm, expiry and token type, and returns the user ID.
func VerifyToken(tokenStr, secret, tokenType string) (string, error) {
	if secret == "" {
		return "", myerrors.ErrInvalidToken
	}

	claims := &Claims{}
	token, err := jwt.ParseWithClaims(
		tokenStr,
		claims,
		func(_ *jwt.Token) (any, error) { return []byte(secret), nil },
		jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}),
		jwt.WithExpirationRequired(),
		jwt.WithIssuedAt(),
	)
	if err != nil || !token.Valid {
		return "", myerrors.ErrInvalidToken
	}

	if claims.TokenType != tokenType {
		return "", myerrors.ErrInvalidTokenType
	}

	if _, errParse := uuid.Parse(claims.Subject); errParse != nil {
		return "", myerrors.ErrInvalidTokenUserID
	}

	return claims.Subject, nil
}
