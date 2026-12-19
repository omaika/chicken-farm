# Antigravity CLI 1.6.1 captures (sessions and workers)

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

## Workers: `agy acp`

`acp-*.jsonl` are runs of `agy acp` (the Agent Client Protocol, JSON-RPC 2.0 over stdio) driven by a
script in the same kind of workspace. A line is `{"dir", "t", "msg"}`: `dir` `out` what the script
wrote, `in` what agy wrote, `err` agy's stderr; `t` seconds from the start. Only these differ from the
raw capture: the home directory is `/Users/u` (and the user name `u`), the workspace is under
`/tmp/w`, and the account's plan (`_meta.antigravity.tier`) is dropped. `acp-hooks.jsonl` is what
the capture plugin's hooks logged during one of these runs (`{"hook", "parent", "in"}`).

- `initialize` offers `_meta.antigravity.systemPrompt.append`: `session/new` with
  `_meta: {"antigravity": {"systemPrompt": {"append": …}}}` adds to agy's system prompt
  (`acp-queue-cancel.jsonl`: the model answers with the codename it was given there). It holds
  across `session/resume` in a new process, and a resume's own `append` replaces it
  (`acp-resume.jsonl`).
- `session/new` lists the models (`gemini-helium-low`, …); `session/set_model` takes one of them and
  refuses another (`Unknown model ID`, `acp-model.jsonl`); an id names a thinking level too.
  `session/set_config_option` `thought_level` refuses a level the model does not offer
  (`acp-background.jsonl`).
- A `session/prompt` answers with its `stopReason` when its turn ends. A prompt sent while a turn runs
  joins that turn: agy answers the earlier prompt `end_turn` that moment, while its tool still runs,
  and the turn goes on (`acp-queue-cancel.jsonl`, ids 6 and 7). `session/cancel` ends the turn: its
  tool `failed`, its prompt `cancelled`, and the process takes the next prompt.
- A turn waits for the background commands it started: their end is in the same turn, before the
  prompt's answer (`acp-background.jsonl`), also after 10 minutes (`acp-background-long.jsonl`), and
  so does a timer of the `schedule` tool (`acp-schedule.jsonl`); agy starts no turn of its own. A
  prompt sent while the turn waits is answered at once and answers the earlier prompt `end_turn`;
  its own answer comes when the command ends (`acp-background-mail.jsonl`).
- Each model call ends with a `usage_update` whose `_meta.antigravity.turnUsage` sums the turn so far
  and whose `used` is the context then; one before the first call has no `turnUsage`.
- With `--dangerously-skip-permissions` no tool asks; without it every tool, an MCP one too, sends a
  `session/request_permission` with an allow and a reject option (`acp-queue-cancel.jsonl`).
- An MCP server given in `session/new` is agy's child with agy's environment plus its `env`
  (`acp-mcp.jsonl`: `mcp_piggery_ping`). The first turn has its tools, even when it is slow to list
  them; a server of agy's config files (global or `.agents/mcp_config.json`) starts with the first
  prompt too, but that turn does not wait for it (`acp-mcp-config-late.jsonl`: no tool). Two servers
  of one name get their tools renamed `mcp_<name>_<hash>_<tool>` (`acp-mcp-clash.jsonl`); a session
  server named `piggery_worker` next to a config server `piggery` keeps `mcp_piggery_worker_ping`
  (`acp-mcp-worker.jsonl`).
- The hooks of agy's plugins run in `agy acp` as in a session (`acp-hooks.jsonl`).

`tui-first-turn.txt` is the TUI's first turn in a new process, with a stub MCP server: the turn has no
MCP tool, whether the server is in `.agents/mcp_config.json` or a plugin, answers at once or after
2 s, a `SessionStart` hook waits 5 s, or a shell command runs first in the turn; `call_mcp_tool` is
missing too. The server starts with the prompt (and with `SessionStart`). After `/clear`, the new
conversation's first turn has the tool.
- `agy acp` exits soon after its stdin closes (about 1.4 s). `--include-default-customizations=false`
  still loads the config's MCP servers and plugins.

`agy -p --input-format stream-json` was tried first and left: it runs one turn per stdin message
(`{"event":"user","message":{"role":"user","content":…}}`), a message sent during a turn waits for
the next one, SIGINT ends the process (`result` `interrupted`), and `/model` there ends it with exit 2.

| file | read by |
|---|---|
| `hooks-session.jsonl` | `internal/cli/hook_agy_test.go`: the session over turns, Esc and `/clear` |
| `hooks-subagent.jsonl` | `internal/cli/hook_agy_test.go`: a subagent's hooks are not the session's |
| `hooks-wake.jsonl` | `internal/cli/hook_agy_test.go`: a woken session's turn starts with `PreInvocation` 0 |
| `transcript.jsonl`, `transcript-esc.jsonl` | `internal/cli/transcript_session_test.go`: context, turns and tail of a session (`transcript-esc.jsonl` has a reply cancelled by Esc) |
| `acp-queue-cancel.jsonl`, `acp-background.jsonl`, `acp-background-mail.jsonl` | `internal/driver/local/agy_test.go`: batch ends and standard records of a worker |
| `acp-model.jsonl`, `acp-queue-cancel.jsonl` | `internal/driver/local/agy_test.go`: the fake `agy acp` answers with them |
| `acp-hooks.jsonl` | `internal/cli/hook_agy_test.go`: piggery's hooks do nothing in a worker |
| the other `acp-*.jsonl` | the record behind the agy codec's session server (`internal/driver/local/agy.go`) |
| the others | the record behind `agyHookOutput`, `agyHarness` and `piggery mcp`'s `endOnExit` |
