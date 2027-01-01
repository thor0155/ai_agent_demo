package llm

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestNameFitsTheDatabase(t *testing.T) {
	c := Config{Name: strings.Repeat("m", 64), Effort: EffortDefault, MaxTokens: 1}
	require.NoError(t, c.Validate())
	c.Name += "m"
	assert.ErrorContains(t, c.Validate(), "longer than 64")
}
