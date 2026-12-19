# Piggery reference

Dry lists. How to use piggery, by task: [guide.md](guide.md). Files in `~/.piggery` that `piggery
setup` writes carry a comment on each key; where one does, this page gives one line.

## Commands

`piggery --help` lists them by task and `piggery <command> --help` shows one. These commands run as
you (admin, read from `~/.piggery/admin.token`) and start the daemon if it is not running.

| Command | What it does |
|---|---|
| `setup [pi\|claude\|codex\|omp\|dsh\|opencode\|agy\|paseo]` | Add piggery to a harness (alone: write missing profiles, templates and config keys, and show where each harness stands) |
| `setup --outdated` | Update every installed integration that is outdated (pi, omp, dsh, opencode, claude, codex, paseo): runs `setup <harness>` for each and says what to do after (reopen Codex sessions, reload the Paseo app); not installed ones are untouched; `piggery integrations are up to date` when nothing is; exit 1 if an update failed (the others still run) |
| `setup notify [add\|remove <desktop\|herdr\|ntfy:TOPIC>] [--force]` | The notify hooks in `hooks/notify.d/`: alone, lists them and what each target needs on PATH (`jq` for all; `osascript` or `terminal-notifier`, `notify-send`, `herdr`, `curl`); `add` writes one script (mode 0700, a `# written by piggery setup notify add <target>` marker on its second line; `ntfy:<topic>` is the file `ntfy-<topic>`); `remove` deletes only a file with that marker. A file you wrote is left alone (exit 1); `add --force` replaces it |
| `setup remove <harness>` | Take out exactly what `setup` added; `--ext PATH` (setup pi) uses a checkout's extension |
| `skills` | Print the guide for agents |
| `secret set <name>` / `secret rm <name>` | Store a secret in the OS keyring (macOS Keychain, Windows Credential Manager, Linux Secret Service), typed without echo or piped on stdin (surrounding whitespace dropped), or remove it. A harness profile names it in `env` as `KEY=keyring:<name>`. Local, no daemon |
| `team up <template\|path.yaml> [--cwd D] [--name N]` | Start a team from a template in `~/.piggery/templates`, or a manifest file |
| `team down <team>` | Close a team: workers stopped, nothing acked |
| `team migrate <team> <template\|path.yaml> [--map old=new]` | Move an open team to another template, keeping its members, mail, board and workers: the gate takes the new template's `auto_join_role`, every other member the role `--map` names for its role (repeat it, or comma-separate), else the role of the same name; a member left without a role refuses the whole move. Each live member gets a mail from `engine` with its new role card; routing the new template does not allow between a member and the one it reports to is a `warning:` line |
| `template new <name> [--from <built-in>]` | Copy a built-in (default `lead-peer`) to `~/.piggery/templates/<name>` |
| `ps [--json\|--view\|--status S]` | Daemon, teams, members, solo sessions and pending mail, once; `--status working,waiting` lists only the rows in those statuses (`working`, `idle`, `waiting`, `gone`; a team's line stays while a member matches); `--view` prints what `top` shows (rows, header counts, events, the latest notices as `notices`, the update notice as `daemon.update`, each row's actions and Overview) as one JSON document with a `version` field, for the Paseo plugin |
| `top` | The same, live, with context, turns and the latest events and notices (Notices at the bottom left once there is a notice, Events on the right, split where the list and the Overview are; stacked in a narrow window); its header says `vX available: piggery update` when a newer release is out; `↑/↓` select (`PgUp`/`PgDn`, `Home`/`End` in a long list, which scrolls under its header; `↑ N`/`↓ N` on the border count hidden lines), `enter` opens or closes (a member's details, a team's members, a team's gone-members line; kept for the next `top`), `t` switches Overview and Tail, `e` opens the events list (folded to the latest event by default; kept for the next `top`), `n` opens or closes the Notices box (the latest notices; folded to the newest one by default, kept for the next `top`, like `e`), `f` lists only one status, in turn working, waiting, idle, gone, then every row again (the header says `only working (f)`; kept for the next `top`), `x` kills the selected headless worker (asks once), `r` retries it (as `piggery retry`); a click on the model (blue, `▾`) in a live headless worker's Overview, or `M`, opens a picker for its model and thinking level (`enter` or a double-click applies, `esc` closes) |
| `web [--addr A] [--open]` | `top` in the browser: the same rows, tabs, Overview, Tail, events and notices, refreshed every second, with `x` (kill, asks once) and the model picker (`M`, or a click on the model). A Board tab (`b`) shows the live pins of the selected row's team, whole, oldest first. A Tasks tab (`a`) lists `tasks` for the selected team, or, on a directory's line (now selectable), for every team rooted there. A Mail tab (`m`) lists the selected participant's mail, sent and received (a team's line: the team's), newest first, with each message's state (pending, delivered, acked, held, board); it reads with the admin verb `mail`, which acks nothing, so the agents still get their mail. It listens on `127.0.0.1:4125` by default and refuses a non-loopback `--addr` (it acts as admin); the page carries a token made at each start, and a request whose `Host` is not that address is refused. Its first call starts the daemon like `top`; the page's calls never do. A click on a count in the header (working, idle, waiting) lists only the rows in that status (several at once; `f` clears it). Folds, tab, status filter and selection are kept in the browser. Settings (`s`, or ⚙) edits the model and thinking each harness profile and each template role's `spawn` start workers with, and each template's `limits`, writing only those values of the file (a template's change is checked as `team up` loads it, and refused when it would not load; its warnings are shown); teams founded from then on use it. `--open` opens the page |
| `tail <worker> [-n N] [-f] [--team T]` | A worker's log or a session's transcript, readable; `--json` raw; `--view` the readable lines with their kind, for the Paseo plugin |
| `log [--after SEQ] [--team T] [--limit N]` | Decisions and lifecycle events, oldest first; `--team` takes a team's id or name |
| `mail [--team T] [--participant X] [--before SEQ] [--limit N] [--pins]` | Messages, newest first (`--pins` with `--team`: only the team's live board pins, oldest first): `#N`, time, sender -> recipient, kind, op and what it answers, state (pending, delivered, acked, held, board) and the first line; `--team` and `--participant` take an id or a name; `--before` the last `#N` for the next page (default 50, at most 200). Reads with the admin verb `mail`, which acks nothing |
| `tasks [--team T \| --dir D]` | Tasks given (mails with `op: assign`), newest first, in a team or in every team rooted at a directory, open and closed (default: the current directory): `#N`, team/member, who gave it, and what became of it: `open`, `handed back` (the member's last mail to the giver is a handback), `accepted`, `dropped`, or `replaced` (the member was given another task before this one was closed); the reworks it took, and `never handed back` for one accepted without a handback. Read-only |
| `abort <x> [--team T]` | Cancel x's current turn; it stays alive |
| `kill <worker> [--team T]` (short: `x`) | Kill a worker: SIGTERM so its harness cleans up, then after up to 2s SIGKILL for it and every process left in its tree; `x` on the selected worker in `top` asks `kill <name>? y/n` and does the same |
| `resume <worker> [--team T]` | Start a stopped worker again in its session, with its model, thinking level and harness |
| `retry <worker> [--team T]` | Tell a worker whose turn stopped on an error its harness gave up on (a network or provider outage) to go on: it gets one engine mail, `Continue.`, kind `retry`, in the same session. A stopped worker is resumed first, under the limits of `resume`; a worker in a turn is refused |
| `model <worker> [<provider/model>] [--thinking L] [--team T]` | Change a worker's model or thinking level now, or at its resume |
| `release <msg_id>` | Deliver a message held by a limit |
| `slot run <slot> -- <command> [args]` | Run a command once a place in a machine slot (`slots` in `config.yaml`) is free, and give the place back when it ends. It waits in line, oldest first, saying on stderr how many are ahead, why (places held, the machine settling, CPU or memory over `load.*`) and who holds the places; it runs the command with this terminal and exits with the command's code (128+N for a signal N). A slot `config.yaml` does not have runs the command at once, with a warning. A place ends with the command's connection, so a `slot run` that is killed frees its place; while the daemon restarts, the command goes on with its devices. The command gets `PIGGERY_SLOT_PID`, the pid of `slot run`. No admin token: an agent's shell runs it as is |
| `slot ls` | The machine's load and its limits, then each slot: places held of the most, the devices of its kind running (android, ios), who holds a place and who waits, and since when |
| `why <from> <to> [--team T]` | Every gate check for a send; nothing is sent |
| `gc --closed-before D [--dry-run]` | Archive, verify and delete closed teams and gone solo sessions; one whose mail to someone outside it is still unread is kept until it is read. Also cuts the run logs of workers gone over 7 days in open teams (and gone solos) to their last run's final 1000 records / 5 MB (`run logs trimmed: N workers, X freed`); `top` shows the same context and turns for them after. A worker with a log written in the last hour runs again and is left alone |
| `archive show <file> [--table T]` | Print a gc archive (local, no daemon) |
| `check [--json]` | Local, no daemon, changes nothing: reads `config.yaml`, `harness/*.json`, every template and the `prompts` entries with the loaders the daemon and `team up` use. An error line for what they refuse, then `warning:` lines for what they skip or ignore (a prompt left out, a `to: notify` line, an old `hooks/notify`); exit 1 when any error. `--json`: `{"errors": [], "warnings": []}` |
| `audit [--team T]` | Known ways the open teams go wrong, from what the farm recorded, each with its evidence (`#N`, a file); no model, nothing changed; exit 1 on a problem. Problems: `card_missing` (a Claude, Codex or agy session in a team whose transcript never had its role card), `task_lost` (a member gone with its latest task neither handed back, accepted nor dropped, or never delivered), `ask_unanswered` (an `ask` older than 30 min that whom it asked never answered: no reply to it or to a later mail of the asker), `skill_missing` (a role lists a skill with no `SKILL.md`). Info: `skill_unread` (a skill no member of a role read, counted from tool calls in run logs and transcripts) |
| `doctor` | Findings about the daemon's state; exit 1 when any |
| `shutdown` / `restart` | Stop the daemon (workers stopped), or stop and start it again from this binary |
| `update [--check] [--force]` | Install the latest release in place; `--force` for a build from source (`dev`, `dev-<sha>`); `--check` prints the current and latest versions and `vX available` when a newer one is out |

`ps` and `top` show a line such as `outdated: codex (v0 < v1): piggery setup --outdated` in their header
when a claude, codex or paseo install is outdated (`ps --json` has the same list as `outdated`), and
`slots: android 1/3 (2 waiting) · cpu 0.62/core, memory 40%` while a machine slot is held or waited
for (`ps --json`: `slots`, `load`).

Flags on every command: `-a/--admin`, `--json` (raw JSON result), `--no-start` (fail instead of
starting the daemon), `-h/--help`; `-v/--version` on `piggery`. In a shell where `PIGGERY_ID` and
`PIGGERY_TOKEN` are set (an agent's), pass `--admin` to act as you. The agents' commands (`send`,
`inbox`, `who`, `board`, `watch`, `agent`, `join`) are hidden from help; `piggery skills` describes
them.

The model sees the tools with a `piggery_` prefix in pi, omp, dsh and opencode (`piggery_send`) and as
`mcp__piggery__send` in Claude Code and Codex; manifests and the CLI use the short names.

Environment: `PIGGERY_DISABLED=1` makes an adapter inert (a session that must not join);
`PIGGERY_INSTALL_DIR` and `PIGGERY_VERSION` steer `install.sh` and `install.ps1`.

## config.yaml

`~/.piggery/config.yaml`. An unknown key or a bad value stops the daemon; the reason is in
`serve.log`. Changes need `piggery restart` unless noted.

| Key | Default | Meaning |
|---|---|---|
| `harness` | `pi` | Harness of a worker whose role and founding session name none: `pi`, `claude`, `codex`, `omp`, `dsh`, `opencode`, `agy` |
| `gc.closed_after` | `14d` | Delete (after archiving) a team closed, or a solo session gone, longer than this: `14d`, `36h`, or `off`; the same run (at daemon start, then periodically) cuts the run logs of workers gone over 7 days, as `gc` does. `off` turns both off |
| `gc.archive_keep` | `30d` | Delete gc archives older than this, or `off`; also for a manual gc |
| `audit.every` | `30m` | How often the daemon runs the problem checks of `piggery audit` (not the count of skill reads) on the open teams (the first run 2 min after it starts) and tells each new problem as a notice of kind `audit`: a duration of at least `1m` (`30m`, `2h`), or `off`, which leaves `piggery audit` by hand |
| `display.columns` | `[role, state, harness, model, thinking, ctx, turns, unacked, age, since, cwd]` | Columns `top` and `ps` show after the name, in order (`top` has no `unacked` column: its header, team lines and details give it); **live**, read on every run. An unknown name warns and shows the defaults; `-` where a row has no value, `model` is the id without its provider, `thinking` a member's level as its session reports it, else as it was spawned or set (`-` unknown: inherit), `cwd` is blank in the project directory itself |
| `update.check` | `true` | Once a day the daemon asks GitHub `releases/latest` (the call `update --check` makes) and keeps the tag in `cache/update.json`; while a newer release exists `top`, `ps --view` (`daemon.update`), `setup` and `update --check` say `vX available: piggery update`. Nothing is installed. A build from source (`dev`, `dev-<sha>`) never asks, a failed call is silent and tried again the next day; `false` turns it off (the daemon reads it at its start) |
| `spawn.allowed_roots` | `[]` | Absolute directories outside a team's root where a worker may be placed with a `cwd` (the root and its repo's git worktrees always may) |
| `spawn.refused_commands` | `[paseo]` | Commands a worker's shell must not start. Each is a command in `~/.piggery/bin`, first on every worker's `PATH`, that says why and fails; a Claude worker's settings also deny it (`Bash(<cmd>)`, `Bash(<cmd> *)`, and through `npx`/`bunx`), which holds even when your shell profile puts the real one first again. `paseo` is refused because it starts agents outside piggery's limits and routing. A guard against mistakes, not a wall: an absolute path still runs it. `[]` refuses nothing |
| `slots` | `{}` | Machine slots, by name, each with the most commands that may hold a place at once: `{android: 3, ios: 3, e2e: 4}`. A command takes a place with `slot run`; the others wait. The first place of a slot is always given; a further one only as `load.*` allows. Every role card (and a solo's) names the slots and says to run heavy work inside one. A slot named `android` or `ios` also watches the Android emulators (`qemu-system-*` processes, where `ps` runs) or iOS simulators booted or booting (`xcrun simctl`, macOS) every 30 s: more running than its places is one notice of kind `host` (again only after the count went back within it). An emulator whose environment has the `PIGGERY_SLOT_PID` of a `slot run` (read with `ps -E` on macOS, `/proc` on Linux) is shut down (SIGTERM) when that command ends; any other emulator is never touched. A simulator has no such mark: one first seen while the slot was held is shut down (`simctl shutdown`) when the last command that held a place since it appeared ends, and one that ran before, or was booted while nobody held the slot, is never touched |
| `load.cpu` | `0.7` | A slot gives more than its first place only while the 1-minute load average divided by the core count is at most this (`vm.loadavg` on macOS, `/proc/loadavg` on Linux; not read on Windows, where a slot gives all its places); `off`: not checked |
| `load.memory` | `0.7` | The same for the share of memory in use (macOS: `kern.memorystatus_level`, the free share `memory_pressure` prints; Linux: `1 - MemAvailable/MemTotal`) |
| `load.settle` | `90s` | A slot gives a further place only this long after the last place given in any slot, so the load shows the work just started (an emulator's boot, the 1-minute average) before more starts; `off`: no wait. A command in line is checked again every 5 s; a place held is never taken back |
| `prompts` | `[]` | Your files by role: a list of `{file, roles}`; `file` is relative to `~/.piggery` or absolute; `roles` are `<role>`, `<template>/<role>`, `<template>/*` (every role of that template), `*` (every role of every template, and solo) or `solo`; a file several entries name is added once. The list needs a restart; a file is read at each session start. A bad entry is skipped with a line in `serve.log` |

## harness/<harness>.json

One file per harness in `~/.piggery/harness/`, written by `piggery setup`, read at each spawn or
resume. Missing keys are added with their defaults; `setup --force` writes the defaults again.

| Key | In | Default | Meaning |
|---|---|---|---|
| `cmd`, `args` | all | the harness's command (`pi --mode rpc -e <extension>`, `claude`, `codex`, `omp --mode rpc`, `dsh`, `opencode`, `agy`) | What runs; dsh can be `npx` with `["-y", "@deepseek-ai/dsh@<version>"]`; agy's `args` go after `acp` |
| `env` | claude, codex, dsh, opencode, agy | `[]` | Extra `KEY=VALUE` for the worker. `KEY=keyring:<name>` takes the value from the OS keyring (service `<name>`, account `piggery`; store it with `piggery secret set <name>`) when the worker starts; a missing or unreadable secret fails the start |
| `model`, `thinking` | all | `inherit` | The worker's model and thinking level, in the harness's own names and levels, passed as written; `inherit` goes on down the chain (role `spawn.model`, this file, the founding session's model, the harness default) |
| `blacklist` | all | `[]` | What a worker must not load from your own setup: packages, extensions and MCP servers (pi, omp, claude, codex), rows of your dsh setup, or MCP servers (keys of `mcp`) of your opencode config. piggery's own copies and `pi-peer` are always left out |
| `disallowed_tools` | claude | Claude's own tools that reach you or start agents outside piggery | A role gets one back with `spawn.allow_tools` |
| `disabled_tools` | codex | `agents`, `apps`, `goals` (name to `-c` setting) | Same, by name |
| `disabled_tools` | dsh | dsh's subagent, messaging, plan and goal tools | Same, a list of tool names |
| `disabled_tools` | opencode | `question` (asks you), `task` (starts agents) | Same, a list of tool names; every other permission is allowed (an `ask` would hang a headless worker) |
| `disable_claude_code` | opencode | `false` | `true` keeps the skills and `CLAUDE.md` of your `~/.claude` out of an opencode worker (`OPENCODE_DISABLE_CLAUDE_CODE`); by default a worker runs with your opencode setup |
| `tested_versions` | all | the version piggery was tested with | `setup` and `doctor` warn about another one |

## Manifest

`~/.piggery/templates/<name>/manifest.yaml`. Frozen into a team when it is brought up: a change
applies to the next team only, or to an open team moved to it with `team migrate`. A manifest
with a key this list does not have, or a wrong value, is refused with the reason when the team is
brought up.

| Key | Default | Meaning |
|---|---|---|
| `template` | required | The template's name; also the default team name |
| `summary` | `""` | One line, what it is (shown when an agent lists templates) |
| `when_to_use` | `[]` | Short lines, when the template fits; an agent listing templates checks a goal against them |
| `when_not_to_use` | `[]` | Short lines, when another template fits better (and which) |
| `auto_join_role` | `""` | The role the founding session takes; needed when there are several roles |
| `roles.<r>.description` | `""` | One line, what the role does |
| `roles.<r>.instructions` / `instructions_file` | none | The role's prompt, inline or a file next to the manifest |
| `roles.<r>.tools` | `[]` | Model tools the role has: `send` (also board pins and `watch`), `inbox`, `who`, `agent` |
| `roles.<r>.can_spawn` | `[]` | Roles this role may spawn |
| `roles.<r>.can_pin` | `false` | May pin to the team board. A pin is replaced or removed (`op: replace\|remove`) by its author, a member above the author in the `reports_to` chain, or the team's gate; a pin whose author is gone, by anyone who can pin |
| `roles.<r>.can_set_cwd` | `false` | May spawn a worker in another directory (see `spawn.allowed_roots`) |
| `roles.<r>.skills` | `inherit` | piggery's skills the role uses: a list of names, or `inherit`/`[]` (none). The role's card names each, with when to use it (its `description` from `Use when`) and its `SKILL.md` to read: nothing is loaded into the harness, whose own skills stay as they are (`setup claude` also links them into Claude's skills, so a Claude session lists the same copy). A name is looked up in the template's `skills/<name>/`, then in `~/.piggery/skills/<name>/` (the built-ins are unpacked there, kept like templates: an edited file is left alone); a name with neither is shown as not installed. Shown in `top`'s Overview and the templates list |
| `roles.<r>.spawn.harness` | `inherit` | Harness of this role's workers; `inherit`: the founding session's, else `config.yaml` |
| `roles.<r>.spawn.model`, `.thinking` | `inherit` | This role's worker model and thinking level |
| `roles.<r>.spawn.allow_tools` | `[]` | Tools the harness profile turns off that this role keeps |
| `routing[]` | none = all denied | `{from, to, allow, cc}`; the first rule matching a sender and receiver decides; `cc` roles get a copy; a `to: notify` line is ignored with a warning (`piggery check` shows it), since only piggery writes to `notify` |
| `timers[]` | `[]` | `{on: <role>, <condition>, notify: <role\|reports_to\|self>, escalate_to: <role\|reports_to\|self\|notify>, escalate_after: <duration>}`: one notice from `engine` per incident, to `notify` (`self`: the member itself; `notify: notify` is ignored). One condition per rule: `silent_for: D` (working with no turn end for D), `idle_with_task_for: D` (idle for D while its task, its latest mail with `op: assign`, waits on it: since the task, the last mail between it and the task's sender is the sender's, and no `op: accept`/`drop` closed it), `unanswered_for: D` (a live teammate's mail to it has had nothing back to that teammate for D; an accept or drop wants no answer), `max_rework: N` (more than N mails of kind `rework` to it since its task), `max_rework_across: N` (more than N mails of kind `rework` sent by it, over two or more tasks, a rework's task being its receiver's latest `op: assign` mail before it; told once per member). `escalate_to` (optional) is told once when the same incident still holds `escalate_after` after the notice (default: the condition's D; `max_rework` and `max_rework_across`: at the next rework, no `escalate_after`); `escalate_to: notify` is a notice of kind `watch` to the Human's notify hooks |
| `limits.depth` | none | How deep spawn chains may go |
| `limits.concurrency` | none | Live workers at once (the built-ins set 10) |
| `limits.messages_per_participant_per_minute` | none | Flood guard; a mail over it is held until you `release` it |
| `limits.max_respawn_per_hour` | none | A worker resumed that often in an hour is parked and its lead is told |

`none` means no limit; a number is at least 1. Roles that can spawn need `depth` and `concurrency`.
There are no declared tools beyond the four: give a role `send` and say in its prompt what to send.

A template is refused (by `found`, `team up` and `piggery check`) for a key a role, its `spawn` or
a routing rule does not have, and for a role name in `can_spawn`, `routing` `from`/`to` or `cc`
that the template does not have. An unknown top-level key loads with a warning and is ignored.
A team already founded keeps the manifest it started with.

## Harness capabilities

| | Worker (any harness) | pi, omp, dsh session | Claude Code session | Codex session | agy session |
|---|---|---|---|---|---|
| Wake when idle | yes | yes | yes | yes | yes (an agent message through agy's local API) |
| Mail into a running turn | yes | yes (steered in) | after a tool call or at turn end | after a tool call or at turn end | after a tool call or at turn end |
| `piggery abort` | yes | yes | no (only its own Esc) | no (only its own Esc) | no (only its own Esc) |
| `piggery model` | yes (Codex: from its next turn) | no: choose in the session | no | no | no |
| `kill`, `resume` | yes | no | no | no | no |
| Role card | system prompt (Codex: developer instructions) | system prompt | MCP instructions | MCP instructions | a hook, at each conversation's start |
| Context, turns and tail in `top` | yes | yes (its session file) | yes (its transcript) | yes (its rollout; none for an ephemeral thread) | yes (its conversation's transcript) |

`top`, `ps --json` and `ps --view` read context and turns from these logs, only what each gained since
the last read (kept in `cache/logs.json`). The logs of a member or session that is `gone` are not
read: it keeps the context and turns read while it was live, and one never read shows `-`.

Mail is held while a session waits on a permission prompt (Claude, Codex, pi) and goes out after it;
omp does not report one. Claude sends no hook after an Esc (at a prompt or a permission prompt) or an
SDK interrupt: piggery's MCP server reads Claude's own session file (`~/.claude/sessions/<pid>.json`)
and, once it has said idle for 3 s, ends the turn as interrupted, unacked. Nothing starts on its own;
the next mail or your next prompt brings the waiting mail. If that file is missing or not as
expected, the turn closes at your next prompt instead.

## What `setup` changes

`setup <harness>` changes that harness's own files, keeping the rest; run again it changes nothing
(after you move the binary it points them at the new place). `setup remove <harness>` takes out
exactly that. Copies piggery unpacks start with a `managed by piggery` line: do not edit them, and a directory
there that is not piggery's is left alone. Each installed thing has an integration version, raised
only when what is installed changes, so a new build alone never makes an install outdated. pi, omp
and dsh copies with a lower version are updated by the daemon at its start; claude, codex and paseo
are never changed on their own, only reported: `piggery setup --outdated` updates them. `piggery setup` alone (and `doctor`) shows each
harness's version and problems, each with its fix, and `vN < vM` for an outdated install.

| Harness | Changed |
|---|---|
| pi | the extension unpacked into `~/.pi/agent/extensions/piggery/` (or under `$PI_CODING_AGENT_DIR`); `--ext PATH` points settings at a checkout instead |
| claude | `~/.piggery/claude/` (a local plugin marketplace with hooks); Claude's own commands `claude mcp add --scope user piggery`, `claude plugin marketplace add` and `claude plugin install piggery@piggery`; and a link in `~/.claude/skills/` (or `$CLAUDE_CONFIG_DIR/skills/`) to each skill of `~/.piggery/skills`, so Claude lists the copy role cards name (a symlink; on Windows a directory junction, which needs no admin rights; a marked copy where neither can be made). An entry there that is yours (a different copy, a link elsewhere) is kept and named; one identical to piggery's becomes a link. Nothing else in `~/.claude` is written by piggery |
| codex | piggery's hooks in `hooks.json`, after yours, and a block between `# >>> piggery` and `# <<< piggery` in `config.toml`, in `$CODEX_HOME` (default `~/.codex`) |
| omp | the extension unpacked into omp's agent dir (`~/.omp/agent/extensions/piggery/`; `$PI_CODING_AGENT_DIR` or a profile in `OMP_PROFILE`/`PI_PROFILE` moves it) |
| opencode | the plugin in `~/.piggery/plugins/opencode/`, and one entry for it in `plugin` of `opencode.json` in opencode's config dir (`$XDG_CONFIG_HOME/opencode`, default `~/.config/opencode`); your other entries and keys stay as they are. A config that is not plain JSON (`opencode.jsonc`, comments) is not touched: setup writes nothing and prints the line to add |
| dsh | the plugin in `~/.piggery/plugins/dsh/`, and one block between `# BEGIN piggery` and `# END piggery` in dsh's home patch (`$DSH_HOME/cordis.patch.yml`, default `~/.dsh`); your rows stay |
| paseo | the plugin in `~/.piggery/paseo/`, installed with `paseo plugin install`; the Paseo daemon must run and every app showing it must be Paseo 0.9.1 or newer |

Before `setup` writes a config file of yours (codex `config.toml` and `hooks.json`, dsh's home patch,
opencode's `opencode.json`, pi's `settings.json`) it copies it to `~/.piggery/backups/setup/<harness>/<file name>` (mode 0600, since
it may hold keys) and says so. For Claude it copies `~/.claude/settings.json` (or `$CLAUDE_CONFIG_DIR/`),
which the `claude` commands change; piggery itself writes nothing there. There is one backup per file:
a file that already has piggery's part (a second run, an upgrade) keeps the backup it has, so the backup is
the file as it was before piggery came in. `setup remove` takes out piggery's part and leaves the rest as
it is now; it neither makes nor restores a backup. To go back to the state before piggery, copy the backup over the
file by hand. `setup remove claude` leaves empty `enabledPlugins` / `extraKnownMarketplaces` keys, an empty
plugins file and a reordered `settings.json`, since Claude's own commands write them. A pi
`settings.json` left as `{}` by `setup remove pi` is deleted.

## Notify hooks

piggery tells your hooks what only it knows about a team's mail. Every regular executable file in
`~/.piggery/hooks/notify.d/` (on Windows: every `.exe`, `.com`, `.cmd`, `.bat` or `.ps1` file) runs, in parallel, for each notice, with one JSON line on stdin: `id,
from_label, team, gate, dir, kind, body, created_at`. `gate` is the team's gate (for a solo, the
session itself), `dir` the team's root (a solo's directory), `body` one short sentence. A hook that
runs over 10 seconds is killed with its child processes; a failure is a line in `serve.log` with
the file's name and never the body. Without a hook nothing runs. `hooks/notify` (the old single
file) is not run; `piggery check` warns about it. `setup notify` writes and lists hooks.

| `kind` | A notice when |
|---|---|
| `reply` | the gate finished a turn on team mail and sent nothing: its answer is in its session |
| `settled` | the gate sent its last message and no member is working or has mail waiting |
| `failed` | the gate's turn on team mail failed: that mail waits for new mail to be given again |
| `gate_lost` | a team has no live member left (its mail and workers wait for the next gate) |
| `watch` | a timer escalated to `notify`: a member's incident (idle with a task, unanswered mail, too many reworks…) outlasted the notice to its team |
| `host` | more Android emulators or iOS simulators run than the `android` or `ios` slot allows (`slots` in `config.yaml`); no team, no gate; once until the count is back within the slot |
| `audit` | the daemon's audit (every `audit.every`, 30 min by default, first 2 min after start; the problem checks of `piggery audit`) found a problem in an open team; each problem once, also across restarts |

Only the engine writes to `notify`: an agent's send to it is refused, and a `to: notify` routing
line or `notify: notify` timer is ignored with a warning; `escalate_to: notify` is the engine's own.

A member that is not the gate and whose turn fails (or a gate whose failed turn read no mail) gets no
notice; instead the member it reports to gets one engine mail of kind `failed` with its name, its task
and the harness's error text (cut to one line; a JSON API error as `type: message`), and is woken.

## Notes per harness

- **pi**: workers run with your pi setup minus the blacklist, plus piggery's extension, in a fresh agent
  dir per run; their sessions appear in your `/resume`; a project's `.pi/settings.json` still applies
  and can add back a blacklisted package. Turn off `pi-peer` while using piggery.
- **Claude Code**: workers run with your login, user settings, user MCP servers (minus the blacklist)
  and never a repo's project settings; your own hooks run in them too (make a hook that must not exit
  when `PIGGERY_ID` is set); their sessions are in `~/.claude/projects`. `/clear` and `/branch` keep a session's
  participant, with its mail; an in-process `/resume` of a session another participant has goes on
  as that participant. A session forked outside its process (Paseo's Rewind, the SDK's
  `forkSession`) goes on as the participant it was forked from when that one is gone, else it is a
  solo of its own. Restart Claude sessions that were open during setup.
- **Codex**: run `piggery setup codex` before using Codex workers or sessions: Codex runs a hook only
  once trusted. Workers use the Codex home of the daemon (`$CODEX_HOME`, else `$HOME/.codex`): a daemon
  started with another `HOME` has no login there and the first turn fails with 401. A worker's
  `request_user_input` goes unanswered and ends the turn.
- **Antigravity CLI (`agy`)**: workers run `agy acp` (the Agent Client Protocol) with your agy login
  and setup, without permission prompts (`--dangerously-skip-permissions`). The role card is added to
  agy's system prompt, and each batch of mail is one prompt; one that comes during a turn joins it.
  A turn lasts as long as the background commands and timers the worker started in it: mail that
  comes meanwhile is read at once but acked when they end, the worker shows `working` until then, and
  a `silent_for` timer may fire for it (a server left running keeps it there until stopped).
  piggery's MCP server is the worker session's own, named `piggery_worker`: a worker's tools are
  `mcp_piggery_worker_send`, `mcp_piggery_worker_inbox`, …, and the `piggery` server and hooks that
  `setup agy` installs for sessions do nothing in a worker. `model` is an agy model id (`agy models`:
  `gemini-helium-low`, …; an id names a thinking level too), `thinking` one of `low`, `medium`,
  `high`, `xhigh`. Sessions: `piggery setup agy` adds piggery's MCP server to agy's
  global MCP config (`agy mcp add piggery`), the rule `mcp(piggery/*)` to `permissions.allow` in
  `~/.gemini/antigravity-cli/settings.json` (without it a headless `agy -p` refuses piggery's tools)
  and a hooks-only plugin in `~/.gemini/config/plugins/piggery`. The model sees piggery's tools as
  `mcp_piggery_send`, `mcp_piggery_inbox`, … and gets its role card, how mail reaches it, and its mail as system messages at
  the start of a turn, after a round of tool calls and when it is about to stop. A session that
  waits for you is woken by a short `[piggery] wake #N` message from the sender `piggery`, which
  piggery's MCP server sends through the local API of its agy process (the one in
  `~/.gemini/antigravity-cli/daemon/` with that process's pid); agy runs a turn for it and the mail
  comes with that turn. With agy's Shared Server setting on (`attach`, `auto-start`) there is no such
  file for the session's process and the mail waits for your next prompt. `/clear` keeps the session's participant (the card comes again); quitting ends it; `agy
  --conversation <id>` goes on as the participant that conversation had. The first turn of a new agy
  process in the TUI has none of piggery's tools (agy has not loaded its MCP servers yet; a plugin's
  server or a wait in a hook does not change that, and after `/clear` they are there): the model is
  told so and asks you to send your next message. A subagent's turns are not
  the session's and get no mail. Shared Server mode (one server, many conversations) is not tested
  otherwise. Restart agy sessions that were open during setup.
- **omp**: mail that arrives as a run ends is steered in and shows in the TUI as a user message; Esc or
  `piggery abort` closes the turn unacked and the mail comes again. piggery does not see a permission
  approval, and `piggery model` cannot switch an omp session.
- **opencode**: one `opencode serve` per worker, on a loopback port with a password only in its
  environment; the worker's own config is `OPENCODE_CONFIG_CONTENT` and your opencode config file is
  never written by a worker. Its model names are opencode's `provider/model` (`piggery models` lists
  them), its thinking levels the model's variants. `piggery model` is accepted at once and lands at
  the worker's next idle, so a turn that is running finishes on the old model. A worker takes your skills and
  `instructions` with it unless `disable_claude_code` or a blacklist says otherwise. `piggery stop` aborts the session first: a tool's
  shell survives its server, only an abort ends it. Restart opencode sessions that were open during setup.
- **dsh**: restart a `dsh web` that was open during setup; a session's records are kept under
  `~/.piggery/sessions/dsh/`; a worker takes several seconds to start (dsh loads its plugins); model
  names are dsh's routes (`provider/model`); a custom provider is declared in your own dsh setup.

## Harness versions

Tested with pi 0.87.1, Claude Code 2.1.283, Codex 0.157.1, omp 18.4.2, dsh 0.2.0-rc.1, opencode 1.18.34 and
Antigravity CLI 1.6.1; `piggery
setup` and `doctor` warn about another version.
