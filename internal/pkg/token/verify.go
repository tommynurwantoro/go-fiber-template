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
	// Version is the user's token_version when the token was issued. Bumping the
	// user's version (password reset, account takeover) invalidates older tokens.
	Version int `json:"ver,omitempty"`
	// Email binds a verify-email or reset-password token to the address it was sent to.
	Email string `json:"email,omitempty"`
	jwt.RegisteredClaims
}

// ClockSkewLeeway is how far iat may be in the future, and exp in the past, when
// a token is checked. It also means a token works up to this long after it expires.
const ClockSkewLeeway = 5 * time.Second

// Extra holds optional claims for SignWith.
type Extra struct {
	Version int
	Email   string
}

// Sign issues an HS256 token for userID that expires at expires.
func Sign(userID, tokenType string, expires time.Time, secret string) (string, error) {
	return SignWith(userID, tokenType, expires, secret, Extra{})
}

// SignWith is Sign with the optional claims in extra.
func SignWith(userID, tokenType string, expires time.Time, secret string, extra Extra) (string, error) {
	if secret == "" {
		return "", errors.New("jwt secret is empty")
	}

	claims := Claims{
		TokenType: tokenType,
		Version:   extra.Version,
		Email:     extra.Email,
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
	claims, err := Parse(tokenStr, secret, tokenType)
	if err != nil {
		return "", err
	}
	return claims.Subject, nil
}

// Parse is VerifyToken returning all claims. Subject is a valid UUID when err is nil.
func Parse(tokenStr, secret, tokenType string) (*Claims, error) {
	if secret == "" {
		return nil, myerrors.ErrInvalidToken
	}

	claims := &Claims{}
	parsed, err := jwt.ParseWithClaims(
		tokenStr,
		claims,
		func(_ *jwt.Token) (any, error) { return []byte(secret), nil },
		jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}),
		jwt.WithExpirationRequired(),
		jwt.WithIssuedAt(),
		// Replicas' clocks drift a little. Without leeway a token signed by a
		// replica that is ahead has an iat in the future elsewhere and is rejected.
		jwt.WithLeeway(ClockSkewLeeway),
	)
	if err != nil || !parsed.Valid {
		return nil, myerrors.ErrInvalidToken
	}

	if claims.TokenType != tokenType {
		return nil, myerrors.ErrInvalidTokenType
	}

	if _, errParse := uuid.Parse(claims.Subject); errParse != nil {
		return nil, myerrors.ErrInvalidTokenUserID
	}

	return claims, nil
}
