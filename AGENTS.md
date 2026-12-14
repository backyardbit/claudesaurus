# Working on Claudesaurus

`pnpm check` must pass. `pnpm pane` runs a change in the real app, and `pnpm dogfood` restarts the
user's own pane on it.

After verifying that a change works and `pnpm check` passes, open a PR and merge it with
`gh pr merge --rebase --delete-branch` without waiting for another user prompt, unless the user
explicitly asks you to hold off. If a PR already exists for the change, use it.
Include the next version in the PR. After merging, publish a release from the merged commit
and update the Homebrew tap as described in the README, unless the user asks you to hold off.

## Worktrees

Change code only in a worktree of your own, never in the main checkout (the one where
`git rev-parse --git-dir` prints `.git`). If you were started in a worktree, it is yours: stay in
it. Otherwise take one from the pool, which hands out a free one before it makes another:

    treehouse get --lease -b <branch>

It prints the worktree's path. Work there (in Claude Code, `EnterWorktree` with that `path`), and
never make a worktree with `git worktree add`. Give a subagent that changes code
`isolation: "worktree"`.

In any worktree, run `pnpm install --frozen-lockfile` before the first build.
Commit before you finish. A worktree with uncommitted changes cannot be reused. Once a pool
worktree's branch is merged or dropped, give it back with
`treehouse return <path>`; `treehouse status` lists the pool.
