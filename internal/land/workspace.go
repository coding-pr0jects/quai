package land

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/coding-pr0jects/quai/internal/forge"
	"github.com/coding-pr0jects/quai/internal/repo"
)

// TempWorktreePrefix starts the name of the temporary worktree in which quai land
// rebases and verifies a PR whose branch the caller does not have checked out.
const TempWorktreePrefix = "land-worktree-"

// TempWorktreeRoot returns the per-user folder that holds this repository's temporary
// land worktrees. It sits outside the checkout and outside every .git directory, because
// a worktree under .git is hidden from tools that serve the checkout: Vite's default
// server.fs.deny refuses every file under **/.git/** (https://vite.dev/config/server-options#server-fs-deny),
// so the stories project could not verify a rebased PR.
func TempWorktreeRoot(commonDir string) (string, error) {
	cacheDir, err := os.UserCacheDir()
	if err != nil {
		return "", fmt.Errorf("locate the user cache directory for temporary land worktrees: %w", err)
	}
	resolved := commonDir
	if p, err := filepath.EvalSymlinks(commonDir); err == nil {
		resolved = p
	}
	sum := sha256.Sum256([]byte(filepath.Clean(resolved)))
	return filepath.Join(cacheDir, "quai", "land-worktrees", hex.EncodeToString(sum[:8])), nil
}

const tempWorktreeRemoveTimeout = 30 * time.Second

type workspace struct {
	caller     repo.Git
	onPRBranch bool
	commonDir  string
	prNumber   int
	tempPath   string
	temp       repo.Git
}

func newWorkspace(g repo.Git, commonDir, branch string, prNumber int, prHead string) *workspace {
	return &workspace{
		caller:     g,
		onPRBranch: branch == prHead,
		commonDir:  commonDir,
		prNumber:   prNumber,
	}
}

func (w *workspace) prHead(ctx context.Context, pr forge.PullRequest) (bool, string, error) {
	if w.onPRBranch {
		clean, _, err := w.caller.IsClean(ctx)
		if err != nil {
			return false, "", err
		}
		headSHA, err := w.caller.HeadSHA(ctx)
		return clean, headSHA, err
	}
	remoteRef := "refs/remotes/origin/" + pr.HeadRefName
	if err := w.caller.Fetch(ctx, "origin", "+refs/heads/"+pr.HeadRefName+":"+remoteRef); err != nil {
		return false, "", err
	}
	headSHA, err := w.caller.RevParse(ctx, remoteRef)
	return true, headSHA, err
}

func (w *workspace) open(ctx context.Context, headSHA string) (repo.Git, error) {
	if w.onPRBranch {
		return w.caller, nil
	}
	if w.temp != nil {
		return w.temp, w.temp.ResetHard(ctx, headSHA)
	}
	if w.tempPath == "" {
		root, err := TempWorktreeRoot(w.commonDir)
		if err != nil {
			return nil, err
		}
		w.tempPath = filepath.Join(root, fmt.Sprintf("%s%d-%d", TempWorktreePrefix, w.prNumber, os.Getpid()))
	}
	w.temp = repo.NewExecGit(w.tempPath)
	if err := os.MkdirAll(filepath.Dir(w.tempPath), 0o700); err != nil {
		return nil, fmt.Errorf("create temporary land worktree folder: %w", err)
	}
	if err := w.caller.AddDetachedWorktree(ctx, w.tempPath, headSHA); err != nil {
		return nil, fmt.Errorf("create temporary land worktree: %w", err)
	}
	return w.temp, nil
}

func (w *workspace) close(ctx context.Context, stderr io.Writer) {
	if w.temp == nil {
		return
	}
	cleanupCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), tempWorktreeRemoveTimeout)
	defer cancel()
	if err := w.caller.RemoveWorktree(cleanupCtx, w.tempPath); err != nil && stderr != nil {
		fmt.Fprintf(stderr, "quai land: remove temporary worktree %s: %v; run git worktree remove --force %s\n", w.tempPath, err, w.tempPath)
	}
	w.temp = nil
}
