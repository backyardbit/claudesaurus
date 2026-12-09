import { z } from "zod";

const optionalString = z.string().optional().catch(undefined);
const optionalNumber = z.number().optional().catch(undefined);

const PatchHunkSchema = z.object({
  oldStart: z.number(),
  newStart: z.number(),
  lines: z.array(z.string()),
});

export type PatchHunk = z.infer<typeof PatchHunkSchema>;

const ToolResponseSchema = z.object({
  stdout: optionalString,
  stderr: optionalString,
  numFiles: optionalNumber,
  numLines: optionalNumber,
  structuredPatch: z.array(PatchHunkSchema).optional().catch(undefined),
});

export type ToolResponse = z.infer<typeof ToolResponseSchema>;

export const ToolInputSchema = z
  .object({
    file_path: optionalString,
    notebook_path: optionalString,
    content: optionalString,
    command: optionalString,
    CommandLine: optionalString,
    command_line: optionalString,
    description: optionalString,
    pattern: optionalString,
    url: optionalString,
    query: optionalString,
    subagent_type: optionalString,
    skill: optionalString,
    todos: z
      .array(z.object({ status: optionalString }))
      .optional()
      .catch(undefined),
  })
  .transform(({ CommandLine, command_line, ...input }) => {
    const command = input.command ?? CommandLine ?? command_line;
    return command === undefined ? input : { ...input, command };
  })
  .catch({});

export type ToolInput = z.infer<typeof ToolInputSchema>;

const ContentTextArraySchema = z
  .array(z.object({ type: z.literal("text"), text: z.string() }))
  .transform((parts) => parts.map((part) => part.text).join("\n"));

const McpResultSchema = z
  .object({
    result: z.object({ content: ContentTextArraySchema }),
  })
  .transform(({ result }) => result.content);

const DirectContentSchema = z
  .object({ content: ContentTextArraySchema })
  .transform(({ content }) => content);

const StringResultSchema = z.object({ result: z.string() }).transform(({ result }) => result);

const StringOutputSchema = z.object({ output: z.string() }).transform(({ output }) => output);

const CommandOutputSchema = z
  .object({ formatted_output: z.string() })
  .transform((result) => result.formatted_output);

export const ToolOutputSchema = z
  .union([
    z.string(),
    McpResultSchema,
    DirectContentSchema,
    CommandOutputSchema,
    StringResultSchema,
    StringOutputSchema,
  ])
  .nullable()
  .catch(null);

export const TerminalMetaSchema = z
  .object({
    terminal_info: z.object({}).optional().catch(undefined),
    terminal_output: z.object({ data: z.string() }).optional().catch(undefined),
    terminal_output_delta: z.object({ data: z.string() }).optional().catch(undefined),
    terminal_exit: z.object({ exit_code: z.number().nullish() }).optional().catch(undefined),
  })
  .catch({});

export const ClaudeCodeMetaSchema = z
  .object({
    claudeCode: z
      .object({
        toolName: optionalString,
        parentToolUseId: optionalString,
        toolResponse: ToolResponseSchema.optional().catch(undefined),
      })
      .catch({}),
  })
  .transform(({ claudeCode }) => claudeCode)
  .catch({});
