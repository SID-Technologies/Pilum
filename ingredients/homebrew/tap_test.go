package homebrew_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/sid-technologies/pilum/ingredients/homebrew"
	serviceinfo "github.com/sid-technologies/pilum/lib/service_info"

	"github.com/stretchr/testify/require"
)

func TestGenerateTapPushCommand(t *testing.T) {
	t.Parallel()

	service := serviceinfo.ServiceInfo{
		Name: "myapp",
		Config: map[string]any{
			"homebrew": map[string]any{
				"tap_url":   "https://github.com/org/homebrew-tap",
				"token_env": "GITHUB_TOKEN",
			},
		},
	}

	result := homebrew.GenerateTapPushCommand(service, "v1.0.0", "dist/myapp.rb")

	require.NotEmpty(t, result)

	// Should check for token
	require.Contains(t, result, `if [ -z "$GITHUB_TOKEN" ]`)
	require.Contains(t, result, "Error: GITHUB_TOKEN environment variable is not set")

	// Should create temp directory
	require.Contains(t, result, "TAP_DIR=$(mktemp -d)")

	// Should clone with authentication
	require.Contains(t, result, "git clone")
	require.Contains(t, result, "$GITHUB_TOKEN@github.com")

	// Should create Formula directory
	require.Contains(t, result, "mkdir -p \"$TAP_DIR/Formula\"")

	// Should copy formula (formula path is shell-quoted)
	require.Contains(t, result, "cp 'dist/myapp.rb' \"$TAP_DIR/Formula/myapp.rb\"")

	// Should configure git
	require.Contains(t, result, "git config user.name")
	require.Contains(t, result, "git config user.email")

	// Should add and commit (name and tag are shell-quoted in commit message)
	require.Contains(t, result, "git add Formula/myapp.rb")
	require.Contains(t, result, "git commit -m")
	require.Contains(t, result, "Update 'myapp' to 'v1.0.0'")

	// Should push
	require.Contains(t, result, "git push")

	// Should cleanup
	require.Contains(t, result, "rm -rf \"$TAP_DIR\"")
}

func TestGenerateTapPushCommandDifferentToken(t *testing.T) {
	t.Parallel()

	service := serviceinfo.ServiceInfo{
		Name: "cli",
		Config: map[string]any{
			"homebrew": map[string]any{
				"tap_url":   "https://github.com/org/homebrew-cli",
				"token_env": "GH_PAT",
			},
		},
	}

	result := homebrew.GenerateTapPushCommand(service, "v2.0.0", "build/cli.rb")

	// Should use correct token env var
	require.Contains(t, result, `if [ -z "$GH_PAT" ]`)
	require.Contains(t, result, "$GH_PAT@github.com")
}

func TestGenerateTapPushCommandDifferentTapURL(t *testing.T) {
	t.Parallel()

	service := serviceinfo.ServiceInfo{
		Name: "tool",
		Config: map[string]any{
			"homebrew": map[string]any{
				"tap_url":   "https://github.com/myorg/homebrew-tools",
				"token_env": "TOKEN",
			},
		},
	}

	result := homebrew.GenerateTapPushCommand(service, "v1.0.0", "dist/tool.rb")

	// Should use correct tap URL
	require.Contains(t, result, "$TOKEN@github.com/myorg/homebrew-tools")
}

func TestBuildAuthenticatedURLHTTPS(t *testing.T) {
	t.Parallel()

	// Test with standard HTTPS URL
	service := serviceinfo.ServiceInfo{
		Name: "app",
		Config: map[string]any{
			"homebrew": map[string]any{
				"tap_url":   "https://github.com/org/tap",
				"token_env": "MY_TOKEN",
			},
		},
	}

	result := homebrew.GenerateTapPushCommand(service, "v1.0.0", "dist/app.rb")

	// Should have token inserted after https://
	require.Contains(t, result, "https://$MY_TOKEN@github.com")
}

func TestGenerateTapPushCommandCommitMessage(t *testing.T) {
	t.Parallel()

	service := serviceinfo.ServiceInfo{
		Name: "myapp",
		Config: map[string]any{
			"homebrew": map[string]any{
				"tap_url":   "https://github.com/org/tap",
				"token_env": "TOKEN",
			},
		},
	}

	result := homebrew.GenerateTapPushCommand(service, "v3.2.1", "dist/myapp.rb")

	// Should have correct commit message with tag (shell-quoted)
	require.Contains(t, result, "Update 'myapp' to 'v3.2.1'")
}

func TestGenerateTapPushCommandFormulaPath(t *testing.T) {
	t.Parallel()

	service := serviceinfo.ServiceInfo{
		Name: "cli",
		Config: map[string]any{
			"homebrew": map[string]any{
				"tap_url":   "https://github.com/org/tap",
				"token_env": "TOKEN",
			},
		},
	}

	result := homebrew.GenerateTapPushCommand(service, "v1.0.0", "/custom/path/cli.rb")

	// Should copy from custom path (shell-quoted)
	require.Contains(t, result, "cp '/custom/path/cli.rb'")
}

// tapScript returns the push script for a tap at tapURL, and the folder to
// run it in, which holds the formula.
func tapScript(t *testing.T, tapURL string) (string, string) {
	t.Helper()

	dir := t.TempDir()
	err := os.WriteFile(filepath.Join(dir, "myapp.rb"), []byte("class Myapp < Formula\nend\n"), 0o600)
	require.NoError(t, err)

	service := serviceinfo.ServiceInfo{
		Name: "myapp",
		Config: map[string]any{
			"homebrew": map[string]any{"tap_url": tapURL, "token_env": "TAP_TOKEN"},
		},
	}
	return homebrew.GenerateTapPushCommand(service, "v1.0.0", "myapp.rb"), dir
}

func runTapScript(t *testing.T, script string, dir string) (string, error) {
	t.Helper()

	cmd := exec.Command("/bin/sh", "-c", script)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "TAP_TOKEN=x", "GIT_CONFIG_GLOBAL=/dev/null")
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func newBareTap(t *testing.T) string {
	t.Helper()

	tap := filepath.Join(t.TempDir(), "tap.git")
	out, err := exec.Command("git", "init", "--quiet", "--bare", tap).CombinedOutput()
	require.NoError(t, err, string(out))
	return tap
}

func TestTapPushScriptPushesOnce(t *testing.T) {
	t.Parallel()

	tap := newBareTap(t)
	script, dir := tapScript(t, tap)

	out, err := runTapScript(t, script, dir)
	require.NoError(t, err, out)
	require.Contains(t, out, "Successfully pushed formula to tap")

	pushed, err := exec.Command("git", "-C", tap, "show", "HEAD:Formula/myapp.rb").CombinedOutput()
	require.NoError(t, err, string(pushed))
	require.Contains(t, string(pushed), "class Myapp")

	// Running a release again changes nothing and isn't a failure.
	out, err = runTapScript(t, script, dir)
	require.NoError(t, err, out)
	require.Contains(t, out, "already has this formula")
}

func TestTapPushScriptFailsWhenCloneFails(t *testing.T) {
	t.Parallel()

	script, dir := tapScript(t, filepath.Join(t.TempDir(), "missing.git"))

	out, err := runTapScript(t, script, dir)
	require.Error(t, err)
	require.NotContains(t, out, "Successfully")
}

func TestTapPushScriptFailsWhenPushIsRejected(t *testing.T) {
	t.Parallel()

	tap := newBareTap(t)
	hook := filepath.Join(tap, "hooks", "pre-receive")
	err := os.MkdirAll(filepath.Dir(hook), 0o750)
	require.NoError(t, err)
	err = os.WriteFile(hook, []byte("#!/bin/sh\nexit 1\n"), 0o700) //nolint:gosec // git only runs an executable hook
	require.NoError(t, err)
	script, dir := tapScript(t, tap)

	out, err := runTapScript(t, script, dir)
	require.Error(t, err)
	require.NotContains(t, out, "Successfully")
}
