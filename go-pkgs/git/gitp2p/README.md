# gitp2p

Compare — and align — two checkouts of the same repository that live on
different machines, without any git credential.

The local side is read with plain git. The remote side answers over the agent's
own authenticated HTTP endpoint: it reports its state as JSON and accepts a git
bundle to apply. Commits travel through the same endpoint, so no port is opened
and nothing dials back to the local machine.

```
mac                                   work.dev
gitp2p --local DIR --remote PATH      ai-critic server :23712
  POST /api/gitp2p/{repo}/facts  ───►  computes its snapshot, merges both sides'
  ◄── state + effective_ignored         ignore rules, answers JSON
  compact the differences, build a bundle
  POST /api/gitp2p/{repo}/sync   ───►  fetch bundle, reset --hard, read-tree,
  ◄── what changed + backup info        record refs/gitp2p/last-sync
```

## Two layers

| layer | what | how |
|---|---|---|
| history | `local HEAD` vs `remote HEAD` | ancestry (`identical` / `ahead` / `behind` / `diverged`), never raw sha equality |
| files | working tree snapshot | a tree id computed from `HEAD` **plus uncommitted files**, so two *dirty* checkouts can still be identical |

A snapshot is computed with a throwaway `GIT_INDEX_FILE`, so the checkout's own
index, refs and working tree are never touched:

```
read-tree HEAD → add -A [--force] → drop excluded staged paths → write-tree
```

## Which files take part

A sync never carries **git-ignored** files. Which ignore rules apply depends on
the flag:

| call | effective set |
|---|---|
| `sync` | union of both sides' ignore sets, plus the built-in list and `--exclude` |
| `sync --force-match-local` | only this machine's rules; the server's ignore rules have no say |

`ignored(S)` comes from `git ls-files --others --ignored --exclude-standard
--directory`, so a fully ignored directory is one entry (`node_modules/`) rather
than thousands.

Both sides must use the *same* set or their snapshots can never match — a server
that ignores `dist/` while the client does not used to fail every post-apply
check. The server therefore merges the sets and answers `effective_ignored`.

Tracked files are never dropped by an ignore rule, even inside an excluded
directory: exclusions only remove staged paths that are absent from `HEAD`'s tree.

## First sync: creating the checkout (init)

A `--force-match-local` sync into a path that **does not exist yet** (or is an
empty directory) creates it. The target is always a **worktree**, never an
independent clone, and the objects come from a cache so a second checkout of the
same repository costs nothing:

```
1  lookup    find the cache for remote.origin.url under the cache root
             (default /work/repos); none -> create a bare one named after the
             repository, with -1, -2 ... when the name is taken
2  ensure    the cache must hold the commit the local HEAD points at:
             if it does not, a bundle with only the missing history is imported
             (prerequisites = the cache's existing refs); if it does, no bytes move
3  worktree  git -C <cache> worktree add -B <local branch> <target> <commit>
             a branch already checked out in the cache is not stolen: the worktree
             is created detached and a warning is printed
4  dirty     the ordinary sync runs on top, so uncommitted changes are copied as
             usual (ignore rules included)
```

Remote paths are matched by **normalised origin** (`git@github.com:a/b.git`,
`ssh://git@github.com/a/b` and `https://github.com/a/b` are one repository), so a
cache built once is reused by every destination.

A path that exists with content and is *not* a checkout is never touched, and
without `--force-match-local` a missing path is a refusal with a hint.

## Refusing vs forcing

Without `--force-match-local` a sync refuses (`exit 2`) when it would discard
work that exists only on the server:

- the server's history is not an ancestor (`behind` / `diverged`)
- the server has uncommitted paths this machine never pushed
- the server's working tree is neither untouched nor the snapshot the previous
  sync applied (`refs/gitp2p/last-sync`)

The refusal names the paths and why (`both-edited` / `remote-only-change`).

`--force-match-local` replaces them. Before touching anything the server writes a
recovery point and verifies it:

```
gitp2p-backup-<ts>          branch: tree = the whole previous working tree,
                            parent = the commit that was discarded
/tmp/gitp2p-backup-<ts>     worktree materialising that branch
```

If the backup cannot be created or does not reproduce the working tree, the sync
aborts and the server is left untouched.

### Recovering after a forced sync

```bash
ls /tmp/gitp2p-backup-*/                                  # 1. read the files
git -C REPO diff gitp2p-backup-<ts>^ gitp2p-backup-<ts>   # 2. the dropped diff
git -C REPO worktree add ~/restore-<ts> gitp2p-backup-<ts> # 3. a usable checkout
git -C REPO branch recover-<ts> gitp2p-backup-<ts>^       # 4. the dropped commits
git -C REPO worktree remove /tmp/gitp2p-backup-<ts>       # 5. clean up
git -C REPO branch -D gitp2p-backup-<ts>
```

## CLI

```
remote-agent gitp2p status --local DIR --remote PATH [--json]
remote-agent gitp2p sync   --local DIR --remote PATH
                           [--force-match-local] [--dry-run] [--json]
                           [--exclude PAT]... [--max-mb N] [--user NAME]
```

`--remote` is a path on the server; `~/...` expands against `--user`'s home.
Exit codes: `0` in sync / done, `2` conflict (nothing changed), `1` error.

## Guarantees

- local checkout: no ref, index or working-tree change (only dangling objects and
  one transient `refs/gitp2p/snap` that is removed again)
- server: reads are read-only; writes only inside the requested checkout, plus
  `refs/gitp2p/last-sync` and the backup refs
- one sync per checkout at a time (a second one gets `409`)
- every git command the apply runs has a timeout, and the client's fetch gives up
  on a stalled connection (`http.lowSpeed*`)
- the payload is bounded (`--max-mb`, default 64 MiB) and reported before sending
  (`--dry-run`)
