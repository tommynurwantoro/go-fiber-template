package token

import (
	"app/internal/domain/myerrors"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"github.com/stretchr/testify/suite"
)

const testUserID = "123e4567-e89b-12d3-a456-426614174000"

type verifyTestSuite struct {
	suite.Suite
	testSecret string
}

func TestVerify(t *testing.T) {
	suite.Run(t, new(verifyTestSuite))
}

func (s *verifyTestSuite) SetupTest() {
	s.testSecret = "test-secret-key-for-unit-testing"
}

func (s *verifyTestSuite) signMap(method jwt.SigningMethod, claims jwt.MapClaims) string {
	tok, err := jwt.NewWithClaims(method, claims).SignedString([]byte(s.testSecret))
	s.Require().NoError(err)
	return tok
}

// ==================== Sign + VerifyToken round trip ====================

func (s *verifyTestSuite) TestSignAndVerify_AllTokenTypes() {
	for _, tokenType := range []string{"access", "refresh", "resetPassword", "verifyEmail"} {
		tok, err := Sign(testUserID, tokenType, time.Now().Add(time.Hour), s.testSecret)
		s.Require().NoError(err)

		userID, err := VerifyToken(tok, s.testSecret, tokenType)
		s.NoError(err, tokenType)
		s.Equal(testUserID, userID, tokenType)
	}
}

func (s *verifyTestSuite) TestSign_UsesRegisteredClaims() {
	expires := time.Now().Add(time.Hour)
	tok, err := Sign(testUserID, "access", expires, s.testSecret)
	s.Require().NoError(err)

	claims := &Claims{}
	_, _, err = jwt.NewParser().ParseUnverified(tok, claims)
	s.Require().NoError(err)
	s.Equal(testUserID, claims.Subject)
	s.Equal("access", claims.TokenType)
	s.Equal(expires.Unix(), claims.ExpiresAt.Unix())
	s.NotEmpty(claims.ID, "jti must be set so tokens are unique")
}

func (s *verifyTestSuite) TestSign_TokensAreUnique() {
	expires := time.Now().Add(time.Hour)
	a, err := Sign(testUserID, "refresh", expires, s.testSecret)
	s.Require().NoError(err)
	b, err := Sign(testUserID, "refresh", expires, s.testSecret)
	s.Require().NoError(err)
	s.NotEqual(a, b)
}

func (s *verifyTestSuite) TestSign_EmptySecretRejected() {
	_, err := Sign(testUserID, "access", time.Now().Add(time.Hour), "")
	s.Error(err)
}

// ==================== Expiry ====================

func (s *verifyTestSuite) TestVerifyToken_ExpiredToken() {
	tok, err := Sign(testUserID, "access", time.Now().Add(-ClockSkewLeeway-time.Second), s.testSecret)
	s.Require().NoError(err)

	_, err = VerifyToken(tok, s.testSecret, "access")
	s.ErrorIs(err, myerrors.ErrInvalidToken)
}

// Regression: with no leeway, a replica whose clock is a second behind the signer
// saw iat in the future and rejected a token that had just been issued.
func (s *verifyTestSuite) TestVerifyToken_ToleratesSmallClockSkewOnIssuedAt() {
	signIssuedAt := func(iat time.Time) string {
		return s.signMap(jwt.SigningMethodHS256, jwt.MapClaims{
			"sub":        testUserID,
			"token_type": "access",
			"iat":        iat.Unix(),
			"exp":        time.Now().Add(time.Hour).Unix(),
		})
	}

	_, err := VerifyToken(signIssuedAt(time.Now().Add(2*time.Second)), s.testSecret, "access")
	s.NoError(err, "a couple of seconds of skew is accepted")

	_, err = VerifyToken(signIssuedAt(time.Now().Add(time.Minute)), s.testSecret, "access")
	s.ErrorIs(err, myerrors.ErrInvalidToken, "a token from the future is still rejected")
}

// Regression: tokens used to carry "expires_at", which the JWT library ignores,
// so expired tokens were accepted forever.
func (s *verifyTestSuite) TestVerifyToken_LegacyExpiresAtClaimRejected() {
	tok := s.signMap(jwt.SigningMethodHS256, jwt.MapClaims{
		"sub":        testUserID,
		"token_type": "access",
		"expires_at": time.Now().Add(-24 * time.Hour).Unix(),
	})

	_, err := VerifyToken(tok, s.testSecret, "access")
	s.ErrorIs(err, myerrors.ErrInvalidToken)
}

func (s *verifyTestSuite) TestVerifyToken_MissingExpRejected() {
	tok := s.signMap(jwt.SigningMethodHS256, jwt.MapClaims{"sub": testUserID, "token_type": "access"})

	_, err := VerifyToken(tok, s.testSecret, "access")
	s.ErrorIs(err, myerrors.ErrInvalidToken)
}

// ==================== Signature and algorithm ====================

func (s *verifyTestSuite) TestVerifyToken_WrongSecret() {
	tok, err := Sign(testUserID, "access", time.Now().Add(time.Hour), "another-secret")
	s.Require().NoError(err)

	_, err = VerifyToken(tok, s.testSecret, "access")
	s.ErrorIs(err, myerrors.ErrInvalidToken)
}

func (s *verifyTestSuite) TestVerifyToken_OtherHMACAlgorithmRejected() {
	tok := s.signMap(jwt.SigningMethodHS512, jwt.MapClaims{
		"sub": testUserID, "token_type": "access", "exp": time.Now().Add(time.Hour).Unix(),
	})

	_, err := VerifyToken(tok, s.testSecret, "access")
	s.ErrorIs(err, myerrors.ErrInvalidToken)
}

func (s *verifyTestSuite) TestVerifyToken_AlgNoneRejected() {
	tok, err := jwt.NewWithClaims(jwt.SigningMethodNone, jwt.MapClaims{
		"sub": testUserID, "token_type": "access", "exp": time.Now().Add(time.Hour).Unix(),
	}).SignedString(jwt.UnsafeAllowNoneSignatureType)
	s.Require().NoError(err)

	_, err = VerifyToken(tok, s.testSecret, "access")
	s.ErrorIs(err, myerrors.ErrInvalidToken)
}

func (s *verifyTestSuite) TestVerifyToken_EmptySecretRejected() {
	tok, err := Sign(testUserID, "access", time.Now().Add(time.Hour), s.testSecret)
	s.Require().NoError(err)

	_, err = VerifyToken(tok, "", "access")
	s.ErrorIs(err, myerrors.ErrInvalidToken)
}

func (s *verifyTestSuite) TestVerifyToken_Malformed() {
	for _, tok := range []string{"", "not-a-jwt", "a.b.c"} {
		_, err := VerifyToken(tok, s.testSecret, "access")
		s.ErrorIs(err, myerrors.ErrInvalidToken, tok)
	}
}

// ==================== Claims content ====================

func (s *verifyTestSuite) TestVerifyToken_WrongTokenType() {
	tok, err := Sign(testUserID, "refresh", time.Now().Add(time.Hour), s.testSecret)
	s.Require().NoError(err)

	_, err = VerifyToken(tok, s.testSecret, "access")
	s.ErrorIs(err, myerrors.ErrInvalidTokenType)
}

func (s *verifyTestSuite) TestVerifyToken_MissingTokenType() {
	tok := s.signMap(jwt.SigningMethodHS256, jwt.MapClaims{
		"sub": testUserID, "exp": time.Now().Add(time.Hour).Unix(),
	})

	_, err := VerifyToken(tok, s.testSecret, "access")
	s.ErrorIs(err, myerrors.ErrInvalidTokenType)
}

func (s *verifyTestSuite) TestVerifyToken_SubjectNotUUID() {
	tok, err := Sign("not-a-uuid", "access", time.Now().Add(time.Hour), s.testSecret)
	s.Require().NoError(err)

	_, err = VerifyToken(tok, s.testSecret, "access")
	s.ErrorIs(err, myerrors.ErrInvalidTokenUserID)
}

func (s *verifyTestSuite) TestVerifyToken_MissingSubject() {
	tok := s.signMap(jwt.SigningMethodHS256, jwt.MapClaims{
		"token_type": "access", "exp": time.Now().Add(time.Hour).Unix(),
	})

	_, err := VerifyToken(tok, s.testSecret, "access")
	s.ErrorIs(err, myerrors.ErrInvalidTokenUserID)
}

func (s *verifyTestSuite) TestSignWith_ExtraClaimsRoundTrip() {
	userID := uuid.NewString()
	tok, err := SignWith(userID, "access", time.Now().Add(time.Hour), s.testSecret, Extra{Version: 3, Email: "a@example.com"})
	s.Require().NoError(err)

	claims, err := Parse(tok, s.testSecret, "access")
	s.Require().NoError(err)
	s.Equal(userID, claims.Subject)
	s.Equal(3, claims.Version)
	s.Equal("a@example.com", claims.Email)
}

func (s *verifyTestSuite) TestSign_DefaultsToVersionZeroAndNoEmail() {
	tok, err := Sign(uuid.NewString(), "access", time.Now().Add(time.Hour), s.testSecret)
	s.Require().NoError(err)

	claims, err := Parse(tok, s.testSecret, "access")
	s.Require().NoError(err)
	s.Zero(claims.Version)
	s.Empty(claims.Email)
}
