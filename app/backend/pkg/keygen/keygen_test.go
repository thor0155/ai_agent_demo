package keygen

import (
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestGenerateKeepsExistingSecrets(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "secrets")
	require.NoError(t, Generate(dir, io.Discard))
	first, err := os.ReadFile(filepath.Join(dir, "internal.token"))
	require.NoError(t, err)
	assert.NotEmpty(t, first)

	require.NoError(t, Generate(dir, io.Discard))
	again, err := os.ReadFile(filepath.Join(dir, "internal.token"))
	require.NoError(t, err)
	assert.Equal(t, first, again)
}
