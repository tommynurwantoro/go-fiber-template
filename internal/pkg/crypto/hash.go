package crypto

import (
	"crypto/sha256"
	"encoding/hex"
	"sync"

	"golang.org/x/crypto/bcrypt"
)

// HashToken returns the hex SHA-256 of a token. Tokens are stored hashed so a
// database leak does not expose usable refresh, reset or verification tokens.
func HashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

var dummyHash = sync.OnceValue(func() string {
	h, err := bcrypt.GenerateFromPassword([]byte("timing-equalizer-not-a-real-password"), bcrypt.DefaultCost)
	if err != nil {
		panic(err)
	}
	return string(h)
})

// CompareDummyPassword spends the same time as CheckPasswordHash on a real
// account. Call it when the account does not exist so response timing does
// not reveal which emails are registered.
func CompareDummyPassword(password string) {
	_ = CheckPasswordHash(password, dummyHash())
}
