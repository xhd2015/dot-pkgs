# Scenario

**Feature**: a fetch that never answers is bounded

```
main + a remote that blackholes packets
  -> soft (default)  : warning, land proceeds
  -> required --fetch: fatal error naming --fetch-timeout
```

`git://10.255.255.1/…` is a non-routable address: the connect hangs instead of
being refused, which is exactly the shape a dead proxy or a broken VPN takes.
Both leaves run with a one-second budget so the suite stays fast.

```go
import (
	"os"
	"path/filepath"

	"github.com/xhd2015/doctest/session"
)

func setupBlackholeRemote(t *testing.T, req *Request) error {
	mainRepo := filepath.Join(req.WorkRoot, "main")
	if err := os.MkdirAll(mainRepo, 0755); err != nil {
		return err
	}
	initRepo(t, mainRepo, "master")
	// Non-routable: the connect hangs. No ref will ever arrive.
	runGit(t, mainRepo, "remote", "add", "origin", "git://10.255.255.1/repo.git")
	runGit(t, mainRepo, "config", "branch.master.remote", "origin")
	runGit(t, mainRepo, "config", "branch.master.merge", "refs/heads/master")

	featureWT := filepath.Join(req.WorkRoot, "feature")
	addWorktree(t, mainRepo, featureWT, "feature")
	if err := os.WriteFile(filepath.Join(featureWT, "feature.txt"), []byte("f\n"), 0644); err != nil {
		return err
	}
	runGit(t, featureWT, "add", "feature.txt")
	runGit(t, featureWT, "commit", "-m", "feature")

	req.MainRepo = mainRepo
	req.SourcePath = featureWT
	return nil
}

func Setup(t *testing.T, d *session.Doctest, req *Request) error {
	return setupBlackholeRemote(t, req)
}
```
