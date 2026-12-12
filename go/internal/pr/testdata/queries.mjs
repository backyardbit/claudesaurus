import * as queries from "../../../../src/main/pr/queries.ts";

process.stdout.write(
  `${Object.entries(queries)
    .map(([name, text]) => JSON.stringify({ name, text }))
    .join("\n")}\n`,
);
