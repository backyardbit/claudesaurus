# Working on Claudesaurus

`pnpm check` must pass. `pnpm pane` runs a change in the real app, and `pnpm dogfood` restarts the
user's own pane on it.

Merge when the user says to, with `gh pr merge --rebase --delete-branch`.

## Worktrees

Change code only in a worktree of your own, never in the main checkout (the one where
`git rev-parse --git-dir` prints `.git`). If you were started in a worktree, it is yours: stay in
it. Otherwise take one from the pool, which hands out a free one before it makes another:

    treehouse get --lease -b <branch>

It prints the worktree's path. Work there (in Claude Code, `EnterWorktree` with that `path`), and
never make a worktree with `git worktree add`. Give a subagent that changes code
`isolation: "worktree"`.

In any worktree, run `pnpm install --frozen-lockfile` before the first build, and never commit a
changed `pnpm-lock.yaml`. Commit before you finish: a worktree with uncommitted changes cannot be
reused. Once a pool worktree's branch is merged or dropped, give it back with
`treehouse return <path>`; `treehouse status` lists the pool.
