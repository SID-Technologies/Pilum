package path

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestFindProjectRootRespectsBound(t *testing.T) {
	t.Parallel()

	// home/package.json is a stray marker; home/projects/site has none.
	home := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(home, "package.json"), []byte("{}"), 0o600))
	site := filepath.Join(home, "projects", "site")
	require.NoError(t, os.MkdirAll(site, 0o755))

	bound := belowDir(site, home)
	require.Equal(t, filepath.Join(home, "projects"), bound)

	_, err := findProjectRoot(site, bound)
	require.ErrorIs(t, err, ErrNoProjectRoot)

	// Unbounded, the stray marker would have been picked up.
	root, err := findProjectRoot(site, "")
	require.NoError(t, err)
	require.Equal(t, home, root)
}

func TestBelowDir(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name, dir, ancestor, want string
	}{
		{"deep", "/home/u/a/b/c", "/home/u", "/home/u/a"},
		{"direct child", "/home/u/a", "/home/u", "/home/u/a"},
		{"same dir", "/home/u", "/home/u", ""},
		{"not beneath", "/srv/app", "/home/u", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			require.Equal(t, tt.want, belowDir(filepath.FromSlash(tt.dir), filepath.FromSlash(tt.ancestor)))
		})
	}
}
