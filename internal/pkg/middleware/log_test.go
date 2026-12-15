package middleware

import (
	"testing"

	"github.com/goccy/go-json"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRedactBody_MasksSecretsAtAnyDepth(t *testing.T) {
	body := []byte(`{
		"email": "a@b.co",
		"password": "Passw0rd!",
		"data": {"access_token": "eyJ.a", "Refresh_Token": "eyJ.b", "name": "n"},
		"items": [{"token": "t"}]
	}`)

	out, err := json.Marshal(redactBody(body))
	require.NoError(t, err)
	s := string(out)

	for _, secret := range []string{"Passw0rd!", "eyJ.a", "eyJ.b", `"t"`} {
		assert.NotContains(t, s, secret)
	}
	assert.Contains(t, s, "a@b.co")
	assert.Contains(t, s, `"name":"n"`)
}

// Regression: PATCH /v1/users/:id gained current_password, which was not on the
// list, so the plaintext password reached the logs.
func TestRedactBody_AnyPasswordField(t *testing.T) {
	body := []byte(`{"current_password": "Old1!", "Confirm_Password": "New1!", "password_hint": "Hint1!", "name": "n"}`)

	out, err := json.Marshal(redactBody(body))
	require.NoError(t, err)
	s := string(out)

	for _, secret := range []string{"Old1!", "New1!", "Hint1!"} {
		assert.NotContains(t, s, secret)
	}
	assert.Contains(t, s, `"name":"n"`)
}

func TestRedactBody_NonJSONIsNotLogged(t *testing.T) {
	got := redactBody([]byte("password=Passw0rd!"))
	assert.Equal(t, map[string]int{"non_json_body_bytes": 18}, got)
}

func TestRedactBody_Empty(t *testing.T) {
	assert.Nil(t, redactBody(nil))
}
