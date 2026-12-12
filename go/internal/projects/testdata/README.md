# Test data from the TypeScript app

The `.jsonl` files here record what `src/main/projects` makes of a set of cases, one JSON case to
a line. `cases.gen.mjs` holds the cases: those of `src/main/projects/api.test.ts`,
`stream.test.ts` and `links.test.ts`, and others at the edges of what Claude's servers may send
(a number as a string, a list with an entry that is no object, a field of the wrong kind). It
bundles the TypeScript with esbuild, runs every case through it and writes down what came out.
`golden_test.go` puts the same cases through the Go package and expects the same.

| File             | What it records                                                                                                                        |
| ---------------- | -------------------------------------------------------------------------------------------------------------------------------------- |
| `api.jsonl`      | A call of the client: the method, its input, the servers' answers, and then every request it made and what it returned or refused with |
| `inputs.jsonl`   | Whether an input from the page is in a method's form (`inputs.ts`)                                                                     |
| `messages.jsonl` | A message as the servers send it and as the page gets it, or null for what is not a message                                            |
| `notices.jsonl`  | The body of a notice, the state of its decision or card, and what the page shows for it                                                |
| `frames.jsonl`   | A chunk of the event stream after what was left of the last, the events that are whole now, and what is left                           |
| `events.jsonl`   | An event of the stream and what it means for the page, or null                                                                         |
| `signin.jsonl`   | Claude Code's stored credentials and account file at a time, and the sign-in or the refusal                                            |
| `delays.jsonl`   | The wait before dialling again after a number of failures                                                                              |
| `links.jsonl`    | Whether a link opens in the terminal browser                                                                                           |

Write them again from the repository's root, after `pnpm install`, whenever `src/main/projects`
changes:

    node go/internal/projects/testdata/cases.gen.mjs

The Go tests do not need Node at run time. The watch on a project (dialling again, the silence
limit, the refusals) is tested in `stream_test.go` on a clock moved by hand, as `stream.test.ts`
tests it.
