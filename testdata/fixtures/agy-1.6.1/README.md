# Antigravity CLI 1.6.1 captures (interactive sessions)

Real runs of `agy` 1.6.1 (darwin-arm64) with the model `gemini-helium-low`, in a throwaway git
workspace whose `.agents/plugins/<name>/` held a capture plugin: every hook logged its stdin and its
parent process and answered `{}` (or, for `hooks-continue.jsonl`, an `injectSteps` system message and
one Stop `continue`), and a stub stdio MCP server logged what it was sent. Only these things differ
from the raw capture: the home directory is `/Users/u`, and a record's `parents` keeps the pid and
name of the hook's or server's parent process (its command line is dropped). A hook record is
`{"t", "event", "parents", "input"}`; a `.stream.jsonl` file is what `agy -p --output-format
stream-json` printed.

What they show:

- Hooks and MCP servers are `agy`'s own children (`parents`), in the TUI and in `-p`.
- `SessionStart` runs at the first prompt of a conversation, also after `/clear` (a new
  `conversationId`, same process), never on `--conversation` (resume). It has no `source`.
- `PreInvocation` runs before every model call: `invocationNum` 0 starts a turn; a background command
  that finishes starts a turn of its own (0 again, no new prompt). `Stop` ends a turn; Esc runs neither
  `PostInvocation` nor `Stop` (the last turn of `hooks-session.jsonl`), and quitting runs no hook.
  No hook carries a turn id.
- An `injectSteps` system message from `PreInvocation` reaches the model, and so does the reason of a
  Stop `continue` (`continue-turn*.stream.jsonl`: MANGO and KIWI); after a `continue` the next
  `PreInvocation` goes on counting and `Stop` has `continuationActive` true.
- The MCP server starts with the first prompt and lives as long as the process (`/clear` only sends
  `notifications/roots/list_changed`). agy first sends `server/discover`, then `initialize`; the
  server's `instructions` are not shown to the model (it saved them as `instructions.md`).
- When `agy -p` ends it closes the MCP server's stdin after the last hook and kills it soon after,
  before it exits itself (`mcp-exit.jsonl`: the stub never saw its parent exit).
- A tool marked `_meta: {"antigravity/alwaysLoad": true}` is given to the model as
  `mcp_<server>_<tool>` for a server in the global `mcp_config.json`, `mcp_<plugin>_<server>_<tool>`
  for a plugin's; otherwise the model reaches it through `call_mcp_tool`. agy adds a `toolSummary`
  argument it does not pass to the server.
- In `-p`, an MCP tool is refused unless a permission rule allows it: a `PreToolUse` hook answering
  `{"decision":"allow"}` does not (`permission-hook-allow-denied.stream.jsonl`), the rule
  `mcp(piggery/*)` does (`permission-rule-allowed.stream.jsonl`); `mcp(piggery)` does not.
- A conversation's transcript (`transcriptPath`, `transcript*.jsonl` here, copied from
  `~/.gemini/antigravity-cli/brain/<conversation>/.system_generated/logs/transcript_full.jsonl`) is
  one step per line, appended as each step ends: `USER_INPUT`, `PLANNER_RESPONSE` (one model call,
  with its token counts and `tool_calls`; `CANCELED` after Esc), `GENERIC` (a tool's result: `DONE`,
  `ERROR`, `RUNNING` in the background), `SYSTEM_MESSAGE` (text agy or a hook added).
- Every agy process writes `~/.gemini/antigravity-cli/daemon/cli_<port>.json` (its `pid`,
  `httpPort` and a `csrfToken`) and removes it when it exits. A POST of `{"recipient":
  <conversationId>, "senderId", "content"}` to
  `/exa.language_server_pb.LanguageServerService/SendAgentMessage` on that port, with the token as
  `x-codeium-csrf-token`, answers `{}`; a session that waits for its user then runs a turn for it
  (`PreInvocation` 0 … `Stop`), and one running a turn gets it in that turn (`hooks-wake.jsonl`, the
  two calls without the token). The message shows in the transcript as a `SYSTEM_MESSAGE`
  `[Message] … sender=piggery …`.
- A subagent's hooks run in the same process with a `conversationId` of its own and the parent's as
  `rootConversationId`, interleaved with the parent's (`hooks-subagent.jsonl`).

| file | read by |
|---|---|
| `hooks-session.jsonl` | `internal/cli/hook_agy_test.go`: the session over turns, Esc and `/clear` |
| `hooks-subagent.jsonl` | `internal/cli/hook_agy_test.go`: a subagent's hooks are not the session's |
| `hooks-wake.jsonl` | `internal/cli/hook_agy_test.go`: a woken session's turn starts with `PreInvocation` 0 |
| `transcript.jsonl`, `transcript-esc.jsonl` | `internal/cli/transcript_session_test.go`: context, turns and tail of a session (`transcript-esc.jsonl` has a reply cancelled by Esc) |
| the others | the record behind `agyHookOutput`, `agyHarness` and `piggery mcp`'s `endOnExit` |
