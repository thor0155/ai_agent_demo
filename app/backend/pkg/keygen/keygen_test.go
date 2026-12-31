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
	first := read(t, dir)
	for name, b := range first {
		assert.NotEmpty(t, b, name)
	}

	require.NoError(t, Generate(dir, io.Discard))
	assert.Equal(t, first, read(t, dir))
}

func read(t *testing.T, dir string) map[string]string {
	t.Helper()
	files := map[string]string{}
	for _, name := range []string{"internal.token", "agent-jwt.key", "agent-jwt.pub"} {
		b, err := os.ReadFile(filepath.Join(dir, name))
		require.NoError(t, err)
		files[name] = string(b)
	}
	return files
}
