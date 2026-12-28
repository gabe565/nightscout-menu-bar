//go:build !windows

package socket

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestOwnedByOther(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "file")
	assert.False(t, ownedByOther(path))
	require.NoError(t, os.WriteFile(path, nil, 0o600))
	assert.False(t, ownedByOther(path))

	if os.Getuid() == 0 {
		t.Skip("root owns the root directory")
	}
	assert.True(t, ownedByOther("/"))
}
