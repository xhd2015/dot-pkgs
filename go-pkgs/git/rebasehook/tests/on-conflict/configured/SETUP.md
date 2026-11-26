# Scenario

**Feature**: a repository that commits an on-conflict resolver

```
# parent: diverged worktree; each leaf picks a resolver form
Worktree(feature) + main moved -> leaf sets Fixture -> Run installs it, rebases
```

## Steps

1. Parent builds the diverged pair (linked worktree on `feature`, `main` moved).
2. Leaves set `req.Fixture`.
3. The harness's `Run` commits that form under
   `script/git/hooks/rebase/on-conflict`, then rebases the worktree onto `main`.

## Context

- The resolver is installed by `Run`, after the leaf's own setup: the resolver is
  committed on the feature branch, so it is present in the checkout being
  rebased — the primary configuration.
- Installing inside `Run` rather than in this `Setup` matters because a leaf may
  add commits first (`multi-commit`) and because `req.Fixture` is only known to
  the leaf.
