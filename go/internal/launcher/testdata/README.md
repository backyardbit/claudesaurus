# Test data from the TypeScript app

`parseargs.jsonl` records how Node reads a set of command lines, one JSON case to a line: what
`util.parseArgs` gives with the chat's options (`src/main/main.ts`) and with the pull request
viewer's (`src/main/prViewer.ts`), and the flags the chat's schema makes of them.
`TestFlagsAreReadAsNodesParseArgsReadsThem` checks that the Go launcher reads each command line
the same way.

Write it again from the repository's root, after `pnpm install`:

    node go/internal/launcher/testdata/parseargs.mjs > go/internal/launcher/testdata/parseargs.jsonl

The Go tests do not need Node at run time.
