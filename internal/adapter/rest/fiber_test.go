package rest

import (
	"app/config"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Regression: without Immutable, strings from BodyParser (form bodies), Params,
// Query and headers point into fasthttp's reused buffer. The forgot-password and
// register emails are sent after the response, so they could go to whatever
// address the next request put in that memory.
func TestStartup_CopiesRequestValues(t *testing.T) {
	f := &Fiber{Conf: &config.Config{}}
	require.NoError(t, f.Startup())
	assert.True(t, f.Config().Immutable)
}
