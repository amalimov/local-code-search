package files

import (
	"context"
	"fmt"
	"os/exec"
	"strings"
)

// ResolveGitRoot returns the canonical absolute path of the Git repository root
// that contains path. It invokes git with separate arguments — no shell expansion.
func ResolveGitRoot(ctx context.Context, path string) (string, error) {
	out, err := runGit(ctx, path, "rev-parse", "--show-toplevel")
	if err != nil {
		return "", fmt.Errorf("resolve git root for %q: not a git repository or git unavailable: %w", path, err)
	}
	return strings.TrimSpace(out), nil
}

// RepositoryID returns a stable identifier for the repository rooted at root.
//
// Precedence:
//  1. canonical git root + ":" + normalised remote.origin.url (when present)
//  2. canonical git root path (fallback)
func RepositoryID(ctx context.Context, root string) (string, error) {
	out, err := runGit(ctx, root, "remote", "get-url", "origin")
	if err == nil {
		remote := strings.TrimSpace(out)
		if remote != "" {
			return root + ":" + normalizeRemoteURL(remote), nil
		}
	}
	return root, nil
}

// normalizeRemoteURL converts SSH and HTTPS remote URLs to a canonical form
// for stable comparison: no scheme, no .git suffix.
func normalizeRemoteURL(u string) string {
	u = strings.TrimSuffix(u, ".git")
	// git@github.com:user/repo → github.com/user/repo
	if after, ok := strings.CutPrefix(u, "git@"); ok {
		u = strings.Replace(after, ":", "/", 1)
	}
	u = strings.TrimPrefix(u, "https://")
	u = strings.TrimPrefix(u, "http://")
	return u
}

func runGit(ctx context.Context, dir string, args ...string) (string, error) {
	// -C dir sets the working directory; args are passed as separate tokens.
	fullArgs := append([]string{"-C", dir}, args...)
	cmd := exec.CommandContext(ctx, "git", fullArgs...)
	out, err := cmd.Output()
	if err != nil {
		return "", err
	}
	return string(out), nil
}
