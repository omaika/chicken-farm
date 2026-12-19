# Changelog

## v0.16.0 - 2026-12-19

Upgrade: run `piggery restart` (the schema is unchanged). To use Antigravity CLI sessions, run
`piggery setup agy` (integration agy 1). Restart open Codex sessions started from a Claude Code
session's shell, so their piggery MCP server is the new one. Machine slots are off until `slots` is
set in `config.yaml`.

- New (this fork): Antigravity CLI sessions join piggery. `piggery setup agy` adds piggery's MCP
  server, the permission rule `mcp(piggery/*)` and a hooks plugin to agy (integration agy 1); a
  session you open gets its role card and mail as system messages at the start of a turn, after
  tool calls and before it stops, and its mail is acked at the end of the turn that got it. A
  session that waits for you is woken for new mail through agy's local API (an agent message, as
  agy's subagents reach their parent).
- New (this fork): agy workers. piggery runs `agy acp` (the Agent Client Protocol) with the role card
  added to agy's system prompt; each batch of mail is one prompt, acked when agy ends its turn, and
  `piggery abort`, `model` (an agy model id such as `gemini-helium-low`) and thinking levels work on
  a live worker. A worker's piggery tools are `mcp_piggery_worker_*`; what `setup agy` installs for
  sessions does nothing in a worker. `~/.piggery/harness/agy.json` gains `args`, `env`, `model` and
  `thinking`. An agy turn lasts as long as the background commands and timers the worker started:
  mail that comes meanwhile is read at once and acked when they end.
- New (this fork): `top`, `ps` and `tail` show an agy session's context, turns and tail from its
  conversation's transcript, and `piggery audit` checks that an agy session got its role card
  (`card_missing`) and counts the skills it read.
- Fix (this fork): an agy session now gets how piggery's mail reaches it (it was only in the MCP
  server's instructions, which agy does not show its model), with the role card at each
  conversation's start. It also says that piggery's tools come only after the first turn of a new
  agy process, so the model asks you to send your next message instead of trying another way.
- Fix: `piggery mcp` under a Codex session started from a Claude Code session's shell no longer
  takes that Claude session's id (`CLAUDE_CODE_SESSION_ID`) as its own; two such sessions became one
  participant.
- Built with Go 1.26.12, which fixes vulnerabilities in `net/http` (GO-2026-7049, GO-2026-7051,
  GO-2026-7052) that affect Go 1.26.11.
- New (this fork): machine slots keep several teams from overloading the machine at once. `slots:
  {android: 3, ios: 3, e2e: 4}` in `config.yaml` and `piggery slot run <slot> -- <command>` run up
  to that many commands at a time, as the machine's load allows: a slot always runs one, a further
  one only while the CPU load per core and the memory in use are at most `load.cpu` and
  `load.memory` (0.7) and `load.settle` (90s) after the last start; the others wait in line, and `piggery slot ls`, `ps` and `top` show who
  holds and who waits. Every role card names the slots. The `android` and `ios` slots also count the
  emulators and simulators running (a `host` notice when more run than allowed) and shut down the
  ones a command booted when it ends. An emulator is the command's only when its environment has
  the command's `PIGGERY_SLOT_PID`, so one you start is never touched; a simulator booted while a
  command holds `ios` counts as that command's. Ctrl-C ends the command, and a daemon restart leaves
  it and its devices running.

## v0.15.0 - 2026-12-01

Upgrade: run `piggery restart` (the database moves from schema 23 to 31 at the first start, after a
backup in `~/.piggery/backups/`), then `piggery setup --outdated`: the integrations are now pi 12,
omp 12, dsh 13, opencode 9, paseo 4 and claude 2. Then restart open pi, omp, dsh, opencode and Claude Code sessions (or
`/reload` pi): their extension, or for Claude their piggery MCP server, is the old one until then.

- Fix (Codex): a mail that came while a Codex worker was still busy after its Stop hook now wakes
  it also when that turn then fails, and when Codex refuses the turn/start that was in flight; the
  worker stayed idle with the mail unread. A failed turn the daemon still counts does not wake
  itself, as before.
- Fix (omp): a run that fails with steered mail no model turn read ends failed with the harness's
  error text, so its lead is told; it ended interrupted and nobody heard of the failure.
- Fix (Claude, Codex): when the piggery MCP server reconnects to the daemon, a role changed while
  it was away keeps its card due, and the session's next hook gives it; the reconnect counted the
  card as shown.
- New (this fork): `piggery audit [--team T]` checks the open teams for known ways a team goes
  wrong, from what the farm recorded, with the evidence: a session that never got its role card, a
  member gone with its task lost (or never delivered), an ask left hanging, a role's skill that is
  not installed or that no member of the role ever read. It calls no model and changes nothing;
  exit 1 on a problem.
- New (this fork): the daemon runs the problem checks on the open teams every 30 minutes (first two
  minutes after it starts; it does not count skill reads, which only `piggery audit` reports) and tells you each problem once, as a notice of kind `audit` in `top`,
  `ps` and your notify hooks; a problem still there is not told again, also after a restart.
  `audit.every` in `config.yaml` sets how often (`2h`), or `off` to audit only by hand.
- Fix (Claude, Codex): a session that founds, reopens or closes a team mid-session now gets its
  new role card (its role's instructions and skills) with the answer. The MCP server identified
  again for its tools, which counted the card as shown, so no hook gave it: a Supervisor that
  founded its team worked without its instructions or skills until the session was resumed (seen
  in 6 of 6 Supervisor transcripts; none read a Supervisor skill before its card arrived). A role
  changed under a session (admit) now keeps its card due, and the session's next hook gives it.
  The same in sting8k/piggery.
- New (this fork): `piggery setup claude` links each of piggery's skills into Claude's skills
  directory (`~/.claude/skills/<name>`), so Claude Code (a session you open, a Claude or opencode
  worker) lists the same copy role cards name, kept up to date by piggery, instead of a copy of its
  own. A symlink on macOS and Linux, a directory junction on Windows (no admin rights or Developer
  Mode); where neither can be made, a marked copy that the next setup refreshes. A skill directory
  there that is yours is kept; one identical to piggery's becomes a link. `setup remove claude`
  takes out only piggery's links and copies.
- New template `lead-peer`, the default when a session founds a team without naming one (it was
  `supervisor-executor`): a Lead holds the plan on the board, gives every scope to a Peer and
  judges each result; Peers solve their piece their own way and raise a better way early. It is
  `slp` without the Supervisor, with the same board, skills, timers, merges and accept/drop.
  `piggery template new` copies it by default, and a solo session takes its limits.
- Removed: the `p2p` and `supervisor-executor` templates. Teams already founded from them keep
  their manifest; a copy in `~/.piggery/templates` stays until you delete it. Move a team with
  `piggery team migrate <team> lead-peer --map supervisor=lead --map executor=peer`.
- Change (`slp`): the Supervisor opens a lane for each part of the goal with its own outcome and
  check, and runs side by side the lanes that do not wait on each other (it kept to one lane
  unless parts were clearly apart). What several lanes build on is its own lane; a lane that builds
  on it starts once what it needs is written down and its owner says it will hold. A brief says
  what the lane owns and must not change; Leads do not hear each other, so the Supervisor carries
  what one lane finds that another depends on. The Supervisor talks only to Leads: the
  supervisor-to-peer route is gone. A Lead gives every scope to a Peer, also when the lane is one
  scope, ends its turn after sending work out, and writes to Peers (as the Supervisor to Leads) in
  plain words as the one who wants the work, never granting what the Human has not approved (push,
  deploy, deleting, spending). The board, skills, timers, merges and accept/drop stay. Unchanged
  prompt files in `~/.piggery/templates/slp` are updated at the daemon's start; a manifest you
  edited is kept (remove its `{from: supervisor, to: peer}` route by hand). Teams already open keep
  the manifest they started with. From sting8k/piggery v0.9 to v0.14.
- New (this fork): a harness profile's `env` can take a value from the OS keyring instead of
  holding it: `"CLAUDE_CODE_OAUTH_TOKEN=keyring:claude-oauth"`. `piggery secret set <name>` stores
  it (macOS Keychain, Windows Credential Manager, Linux Secret Service; typed without echo or piped),
  `piggery secret rm <name>` removes it. The daemon reads it when a worker starts and puts it only
  in that worker's environment; a missing secret fails the start with the command that fixes it.
- New: `piggery retry <worker>` (and `r` in `top`) tells a worker whose turn stopped on an error
  its harness gave up on (a network or provider outage) to go on: it gets one engine mail,
  `Continue.`, kind `retry`, in the same session. A stopped worker is resumed first, under the
  limits of `piggery resume`; a worker in a turn is refused. Until now an idle worker could only be
  told to go on by a member's mail. From sting8k/piggery v0.14.0.
- `gc` (and the daemon's own gc) now cuts the run logs of workers gone over 7 days in teams that are
  still open, and of gone solos: older runs are deleted, the last keeps its final 1000 records (at
  most 5 MB) and 64 KB of stderr. What the dropped records said about context and turns stays in
  one record at the head of the file, so `top` shows the same numbers. A team kept open for weeks
  kept every log of every worker that left it (here 3.9 GB of 4.4 GB). A worker with a log written
  in the last hour (resumed after gc chose it) is left alone. From sting8k/piggery v0.11.0.
- `top`, `ps --json` and `ps --view` no longer read the logs of gone members and sessions (they no
  longer grow), and reading the others skips the records that cannot count without parsing them and
  builds no tail line for them. On a machine with 4.4 GB of logs a read with no cache took 50 s, now
  under 1 s. A gone member keeps the context and turns read while it was live; one never read shows
  `-`. From sting8k/piggery v0.14.0.
- A member whose turn failed now tells its lead (#44). A worker whose turn ended on an error (an
  overloaded model API after its harness's retries, say) went idle and nobody was told; it was found
  by `tail` much later. The member it reports to now gets one mail from the engine with its name,
  its task and the error text, and is woken, to mail it on or tail it. A gate keeps its `failed`
  notice for your hooks and sends no second mail. Every harness passes the error text: Codex its
  failed turn's, pi and omp the failed reply's `errorMessage` (a JSON API error as `type: message`),
  dsh the turn's error message, opencode the session error's first line, and Claude Code the
  `StopFailure` hook's error type and details (tested with Claude Code 2.1.332). From
  sting8k/piggery v0.13.0.
- Fix (pi): two piggery tools called at once on a fresh session left it unable to join: each
  started the connection again, and the daemon refused the second join of the same session. A tool
  call made while the session joins now waits for that join. From sting8k/piggery v0.11.0.
- Fix: a pi, omp, dsh or opencode session that founded a team, reopened one, or closed its own team
  (and so became solo) in the middle of a run showed the new participant idle in `top` and `ps`,
  with `last turn -`, until its next run. The run now goes on as the new participant: the daemon
  sees its turn start, its tool boundaries and its end. From sting8k/piggery v0.11.2.
- Fix: a worker's tail no longer goes blank after a resume. Each run writes its own log, and
  `piggery tail`, the Tail in `top` and in `web` read only the current one: a worker just restarted
  showed nothing. Its tail now goes back into earlier runs (after a `-- run <id>` line, as
  `tail -f` writes) while the current run has fewer lines than asked. From sting8k/piggery v0.14.0.
- Fix: Claude Code's session identity. `/branch` turned the session into a new solo, and its
  participant went gone with its mail (#25). A session forked outside its process (Paseo's Rewind)
  became a new solo with an empty inbox (#13). After `/clear`, a reconnect of piggery's MCP server
  (a daemon restart is enough) put the old session id back, so a wake named the conversation from
  before `/clear` (#24). After the session's gate closed its own team, its piggery tools stayed
  bound to the old row and the close was reported `refused (host.unknown)` although it succeeded
  (#16). A `SessionEnd` from a process the daemon no longer knows no longer brings its participant
  back only to end it. From sting8k/piggery v0.10.1.
- Fix: a Claude Code turn interrupted with Esc, at a permission prompt or by an SDK client (Paseo)
  held back wakes and mail until the next prompt, and a permission prompt left with Esc kept the
  session shown as awaiting permission. Claude sends no hook for an interrupt; piggery now reads
  Claude's own session status and ends such a turn as interrupted. As after any interrupt, nothing
  starts on its own: the next mail, or your next prompt, brings the waiting mail. Tested with Claude
  Code 2.1.296. From sting8k/piggery v0.10.1 (#13, #14).
- Fix: in omp and dsh, mail that arrived at the very last step of a reply was taken as read before
  the model saw it. If the next step or run was stopped (Esc, `piggery abort`, a failure), that mail
  was lost. It is now taken as read only once a model turn that shows it ends, and comes again
  otherwise. From sting8k/piggery v0.10.1 (#15).
- Fix: in opencode, a run that failed before the model answered (for example, a model that does not
  resolve) with piggery mail in it was nudged again and again and never ended. It now ends failed:
  the mail is not taken as read and comes again with the next mail. From sting8k/piggery v0.10.1 (#27).
- Fix: a worker whose first start failed before its harness made a session (a model or provider
  that did not resolve) could never be brought back: `agent resume` asked the harness for a session
  that did not exist, although the error said to fix the cause and resume. It now starts a fresh
  session under the same id. This was true of every harness but pi. From sting8k/piggery v0.10.1.
- Fix: `agent stop` and `agent resume` treated a session admitted into a team as a headless worker.
  A member could stop a session a person runs (it went `gone` under them), and once the session
  was closed, resume ran that conversation a second time in the background. Both now refuse a
  session, as `piggery kill` and `piggery resume` already did. From sting8k/piggery v0.10.1 (#19).
- **A template with a typo inside a role, its `spawn` block or a routing rule no longer founds a
  team.** An unknown key there (`can_spwan`, `spawn: {modle: …}`), a role name the template does
  not have in `can_spawn` or routing `from`/`to`, or a limit below 1 is refused with the reason
  (`none` still switches a limit off); before, the typo became a default and `piggery check` said
  "No problems". An unknown top-level key loads with a warning. Teams already founded keep their
  manifest. Run `piggery check` to see what a template of yours would hit. From sting8k/piggery
  v0.10.1 (#20).
- Fix: a pi, omp, dsh or opencode session whose process ended right after it joined (before it
  identified, for example one started and stopped at once by another app) stayed `idle` forever in
  `ps` and `top`: `gc` never removed it and the same session could not join again ("participant is
  live"). It now goes `gone` when its connection closes; solos left over from before go `gone` at
  the next `piggery restart`. From sting8k/piggery v0.14.0.
- An idle daemon stays idle: each second it read the timers of every open team, a transaction
  per rule, also of teams whose members are all gone (where no timer can fire). Those teams are no
  longer read. After sting8k/piggery v0.11.0, which skips teams where nobody works; this fork's
  `idle_with_task_for` and `unanswered_for` fire while members are idle, so it skips only teams
  with no member left.
- The database follows sting8k/piggery's schema: it moves to schema 31 at the first start (a copy
  of the old one is kept in `~/.piggery/backups/`), so fixes and features from upstream that need
  its columns can be ported. A database at this fork's old v23 takes upstream's v23 again (backed
  up as `pre-v22-31-…`). The board and the rework index are kept. To go back to v0.9.0, stop the
  daemon and put that backup in place of `piggery.db`, deleting `piggery.db-wal` and
  `piggery.db-shm`; what happened after the upgrade is lost.
- Fix: `cc` copies, timer notices and escalations sent to a role still went to a member that had
  left the team (by founding another), where nobody reads them; a timer also watched such a row.
  From sting8k/piggery v0.10.1 (#23).
- Fix: cleanup (`piggery gc`, and the daemon's own) deleted unread mail that a closed team or gone
  solo had sent to someone outside it, and once that person had been given such mail, cleanup of
  the team or solo failed on every run. Mail sent out now stays with its recipient until it is
  read; the team or solo is kept until then. From sting8k/piggery v0.10.1 (#17).
- Fix: the `settled` notice ("nobody is working and no mail waits") left out mail waiting for a
  member that had gone, so it could tell you a team was done while mail sat unread until someone
  resumed that member. From sting8k/piggery v0.10.1 (#21).
- Fix: a Codex worker could stay idle with unread mail. A mail that came in the moment between
  the end of its turn and Codex reporting that turn over did not wake it; the mail waited for a
  newer one. The worker is now woken once the turn is over. From sting8k/piggery v0.10.2 (#26).
- Fix: cleanup never removed a closed team in which a member had been given mail on an earlier
  run of its process (`piggery gc` reported that the team had changed since the archive was
  written, every time). Such teams are now removed. From sting8k/piggery v0.10.2.
- Fix: `piggery top` read the log cache but never wrote it, so each start read every log again
  from where `ps --json` last stopped. top now writes the cache after its first read and then
  once a minute. From sting8k/piggery v0.14.0.

## v0.9.0 - 2026-11-11

After upgrading, run `piggery restart`, then `piggery setup --outdated`: the pi and omp
integrations are now 6 and dsh 7; restart open pi sessions or `/reload` them.

- Built with Go 1.26.11, which fixes vulnerabilities in `net/http`, `crypto/tls`, `crypto/x509`
  and `net/textproto` that affect Go 1.26.8.
- Docs: build from source now starts from a clone of this repo (`go install ./cmd/piggery`); the old
  `go install github.com/sting8k/piggery/cmd/piggery@latest` installed upstream piggery instead. The
  template diagrams in manifests/README.md now show every mail and spawn relation their yaml allows.
- Windows: an opencode session finds the daemon. Its plugin looked for `~/.piggery/piggery.sock`,
  which the daemon does not make there (it listens on a named pipe). Run `piggery setup opencode`.
- opencode 1.x (tested with 1.18.34), from sting8k/piggery v0.8.0: an opencode session you open
  joins piggery through a plugin, and a team can start opencode workers (`opencode serve`, one per
  worker). Mail wakes an idle session and reaches a busy one at its next step; `abort`, `stop`,
  `resume` and `model` work on its workers. `setup opencode` adds one `plugin` entry to your
  `opencode.json` and refuses an `opencode.jsonc` (it prints the line to add by hand). Workers keep
  your opencode setup, except the `question` and `task` tools (`disabled_tools` in
  `harness/opencode.json`; a role gets one back with `spawn.allow_tools`). Run `piggery restart`,
  then `piggery setup opencode`.
- Template `amp-like`, after [Amp](https://ampcode.com)'s oracle and code review: a lead does the
  work and calls an oracle (hard reasoning) or a reviewer (one diff), each answering once. It pays
  off when they run another model family than the lead.
- Template `gastown-like`, after [Gas Town](https://github.com/gastownhall/gastown): a mayor splits
  the work, polecats do each task on their own branch and worktree, and a refinery merges the
  branches one at a time into an integration branch. Your own branch moves only when you say.
- `slp`: a peer on its own branch merges the lane's current head into it before handing back, and
  runs the task's check and the tests of every package it changed on that merge. A conflict outside
  its scope goes back to the lead, who names the lane's branch in the task.
- `council`: the chair stops at the verdict and starts agents for other work, such as carrying out
  the decision, only when you ask.
- [manifests/README.md](manifests/README.md) draws every built-in template, with when to pick it,
  and `AGENTS.md` gives the rules that keep the design intact, for people and coding agents.
- `setup <harness>` keeps one copy of each of your config files it is about to change for the first
  time, in `~/.piggery/backups/setup/<harness>/`. `setup remove` still takes out only piggery's part
  and never restores the copy.
- Fix: `setup pi --ext` then `setup remove pi` left a `settings.json` of `{}` where there was none,
  and could re-indent other values in it (such as `packages`).
- Fix: mail that reached a pi session at the very end of a reply was shown to the model, and pi
  went on working with it, but piggery took the turn as finished; mail sent after that waited,
  unannounced. The turn now stays open while pi works on that mail. The pi and omp integrations
  are now 6 and dsh 7: run `piggery setup --outdated`, then restart open pi sessions or `/reload`
  them. From sting8k/piggery v0.9.1.
- Fix: a stopped worker no longer leaves an empty directory under `~/.piggery/run/`.
- Fix: Codex Desktop, and TUIs started with `--remote`, run every thread in one `codex app-server`,
  so piggery made them one participant and a wake could reach the wrong thread. Under a shared
  app-server each thread is now its own participant (its host names the thread's session id); a
  tool call there without a session id is refused. From sting8k/piggery v0.7.1.
- `supervisor-executor`: the supervisor may pin (`can_pin: true`) and its prompt says to keep on
  the board what no task holds (the goal, decisions and why, approaches dropped), replacing the pin
  as they change, and to read the board first when it comes back without the team's history. An
  installed `manifest.yaml` you edited (Settings edits it too) is not updated: set the supervisor's
  `can_pin: true` yourself, or it is refused when it pins.
- Filter the list by status: `ps --status working,waiting` (`working`, `idle`, `waiting`, `gone`);
  in `top`, `f` lists only one status in turn (working, waiting, idle, gone, then every row; kept
  for the next `top`); in `web`, a click on a count in the header (working, idle, waiting) lists only
  that status, several at once, `f` clears it (kept in the browser). A team keeps its line while a
  member matches.
- A `thinking` column after `model` in `top`, `ps` and `web`: a member's thinking level as its
  session reports it, else as it was spawned or last set (`-` when unknown, e.g. inherit). A
  `display.columns` you wrote lists it only once you add it.
- `web` has Settings (`s`, or ⚙ in the header): the model and thinking workers start with, per
  harness profile (`~/.piggery/harness/<h>.json`) and per template role (`spawn.harness`,
  `spawn.model`, `spawn.thinking` in `~/.piggery/templates/<t>/manifest.yaml`), and each template's
  `limits` (`depth`, `concurrency`: live workers at once per team, the message and respawn rates).
  A save writes that value in place and keeps the rest of the file (comments, order, layout); a
  template's change is checked as `team up` loads it (a role that can spawn with
  `concurrency: none` is refused), and its warnings (a model pinned with harness `inherit`) are
  shown. Nothing restarts: teams founded from then on use it, a team already up
  keeps its own.

## v0.8.1 - 2026-10-05

After upgrading, run `piggery setup --outdated`: the pi and omp integrations are now 5 and dsh 6
(the `agent` tool has the `merge` action; `send` has `op: accept|drop`).

- `send` with `op: accept` or `op: drop` and `reply_to` a mail of the member's task (its handback,
  usually), from its `reports_to`, closes that task: `top` shows it accepted or dropped,
  `idle_with_task_for` stops waiting on it, an accept or drop wants no answer for `unanswered_for`,
  and the events `task_accepted`/`task_dropped` let `piggery log` count them. The supervisor and
  slp prompts close each task this way.
- Timers have more conditions than `silent_for`, one per rule: `idle_with_task_for` (a member idle
  while its task waits on it), `unanswered_for` (a teammate's mail left without anything back) and
  `max_rework` (more `rework` mails than that on one task). `notify: self` reminds the member
  itself, and `escalate_to` (a role, `reports_to`, `self` or `notify`, the Human) is told once when
  the incident still holds `escalate_after` later (default: the condition's duration; `max_rework`:
  at the next rework). An escalation to `notify` is a notice of kind `watch`. The built-in
  templates use them.
- Timers: `piggery watch rm <id>` stops one of yours. A timer whose target left its team is
  turned off instead of firing into a mailbox nobody reads, and a repeating one skips a target
  that is gone (stopped) until it is back; a one-off still fires. Each turn-off is a `timer_off`
  event. `piggery skills` and the Lead's prompt say how to use timers, and that they are not for
  polling.
- `piggery tasks` and a Tasks tab (`a`) in `web` list the tasks given in a team, or in every team
  of a project directory (a directory's line in `web` is selectable for it), newest first, with
  what became of each: open, handed back, accepted, dropped, or replaced by a next task before
  anyone closed it, and the reworks it took. A task accepted without ever being handed back says
  so.
- `web` has a Board tab (`b`): the live pins of the selected row's team, whole, oldest first, so
  a lane's plan is read where the Overview only lists its first line. `piggery mail --team T
  --pins` prints the same.
- A board pin is replaced or removed only by its author, a member above the author in the
  `reports_to` chain, or the team's gate (`board.not_yours` otherwise); a pin whose author is gone
  is anyone's who can pin. One Lead can no longer overwrite another lane's plan, nor a `p2p` peer
  another's pin. The `slp` supervisor removes a lane's pins once the lane is merged or dropped.
- Timer condition `max_rework_across: N`: more than N `rework` mails sent by a member over two
  or more tasks, so reworks spread thin (two here, one there) that no task's `max_rework` counts
  still reach someone, as a question whether they share one cause. Told once per member, escalated
  at the next rework. `slp` watches its Leads with it, `supervisor-executor` its supervisor.
  The DB moves to schema v23 for it (an index on rework mails; the old DB is backed up first).
- The built-in role prompts guard against more agent-team anti-patterns: an executor or Peer names
  a missing mechanism instead of building a stand-in, changes the thing rather than wrapping it,
  checks before giving in to a doubt, and does not reshape the product to make a check pass; a
  supervisor or Lead gives outcomes rather than implementation steps, says where the undone part
  of an accepted handback goes, and fixes a shared cause instead of its symptoms.
- `found` without a template founds `supervisor-executor`, not `p2p`.
- Templates have `when_to_use` and `when_not_to_use` lines; `agent action=templates` lists them so
  an agent picks a template by criteria, not by its summary alone. The built-ins have them.
- `piggery team migrate <team> <template> [--map old=new]` moves an open team to another template,
  keeping its members, mail, board and workers; each live member gets its new role card by mail.
- `agent action=merge` (`piggery agent merge`) records a merge: `merged`, `conflict`, `resolved`
  or `aborted`, with the branch, what it went into and a note. Each is an event; `ps`/`top` show a
  team's merges in its Overview, and a team with an open conflict is flagged until it is recorded
  resolved or aborted. The `slp` prompts ask the Lead and the Supervisor to record theirs.
- `top` and `web` list a team's live board pins in its Overview (`#N`, first line, who pinned it,
  when, and how many lines), so the Human sees a lane's plan; `ps --json` has them as `pins`.
- `piggery mail`: a team's or a participant's messages, newest first, with kind and state; it acks
  nothing. `log --team` takes a team's name too.
- Eleven skills for templates' roles, in `manifests/skills/`, adapted from seatworks: `test-first`,
  `diagnosing-bugs`, `security-check`, `test-proof-debt-audit` for workers; `planning-lanes`,
  `council`, `repo-refresh` for a Lead; `grilling`, `pre-mortem`, `architecture-premise-audit`,
  `retrospective` for a supervisor. They use piggery's mail and board, and keep the team's records at
  the repository's root (`CONTEXT.md`, `NOTEBOOK.md`, `notes/`). They are unpacked into
  `~/.piggery/skills/` like the templates (an edited file is kept), and `supervisor-executor` and
  `slp` list them for their roles.
- `roles.<r>.skills` in a template: piggery's skills the role uses (`inherit`, the default, and
  `[]`: none). The role's card names each with when to use it and the `SKILL.md` to read, found in
  the template's `skills/` or in `~/.piggery/skills/`; nothing is loaded into the harness, so it
  works the same in every harness and in the session you opened, and costs a line per skill until
  one is read. The harness's own skills are left as they are. `top` shows them in the Overview,
  and the templates list names them.
- `spawn.refused_commands` in `config.yaml` (default `[paseo]`): commands a worker's shell must not
  start. Each is a failing command first on every worker's `PATH` (`~/.piggery/bin`), and a Claude
  worker's settings deny it too. `paseo` is refused because it starts agents outside piggery's
  limits, routing and view. `[]` turns it off.
- `piggery web` shows `top` in the browser at http://127.0.0.1:4125 (loopback only): the same
  rows, tabs, Overview, Tail, events and notices, live, with kill and the model picker, and a Mail
  tab: a participant's or a team's messages and where each stands. Reading acks nothing.
- A Claude or Codex session whose locale writes dates in another language (e.g. `LANG=pt_BR.UTF-8`)
  is found again: piggery reads `ps` in the C locale. Before, its MCP server listed no tools and its
  hooks did nothing.
- Windows: pi and omp workers start without Developer Mode. A worker's agent dir links to your
  own entries with symlinks, which Windows only allows with Developer Mode on or elevated; without
  that, a folder is now linked as a junction and a file as a hard link.

## v0.8.0 - 2026-10-03

piggery runs on Windows (amd64 and arm64): `irm https://raw.githubusercontent.com/sting8k/piggery/main/install.ps1 | iex`.

After upgrading, run `piggery setup --outdated`: the pi and omp integrations are now 4 and dsh 5
(they find the daemon's named pipe on Windows; nothing changes on macOS and Linux).

- On Windows the daemon listens on a named pipe (`\\.\pipe\piggery-<hash of ~/.piggery>`, this
  user only) instead of `~/.piggery/piggery.sock`; peer checks, the singleton lock and the process
  table use the Windows APIs instead of `ps` and `flock`.
- Windows has no SIGTERM: stopping a worker closes its stdin, waits, then ends its whole process
  tree.
- Notify hooks on Windows are the `.exe`, `.com`, `.cmd`, `.bat` and `.ps1` files of
  `hooks/notify.d/`; `setup notify add` (sh scripts) is not available there.
- `piggery update` on Windows moves the running `piggery.exe` aside to `piggery.exe.old` and removes
  it on a later update.
- Releases carry `piggery-windows-amd64.exe` and `piggery-windows-arm64.exe`.

## v0.7.0 - 2026-10-03

piggery now tells you, by itself, when a team's mail flow needs you, and `piggery check` tests your
files before a restart.

After upgrading, run `piggery setup --outdated`: the pi and omp integrations are now 3 and dsh 4
(Paseo, Claude and Codex are unchanged). Then restart the pi, omp and dsh sessions that were open.

Breaking: only piggery writes to `notify` now. An agent's send to `notify` is refused, and a
`to: notify` routing line or a `notify: notify` timer in a template is ignored with a warning
(`piggery check` lists them). Notify hooks run from `~/.piggery/hooks/notify.d/`; a single
`~/.piggery/hooks/notify` is no longer run, so move it into that directory.

- Notices, decided by the engine at the end of a gate's turn, from the team's mail alone: `reply`
  (a turn on team mail ended and the gate sent nothing), `settled` (the gate sent its last message
  and nobody works or has mail waiting), `failed` (a turn on team mail failed, so that mail waits)
  and `gate_lost`. Your chat with the gate, a gate that is still dispatching work, a headless gate
  and a member that is not the gate never notify. The hook's JSON line adds `gate` and `dir`,
  and `kind` is the notice's kind. The respawn-limit notice goes to the worker's lead only.
- `piggery setup notify add desktop|herdr|ntfy:<topic>` writes a ready hook into `notify.d/`
  (`remove` takes it out; alone, it lists the hooks and what each needs). Every file there runs in
  parallel, each with its own 10-second limit.
- `piggery check`: reads `config.yaml`, the harness profiles, every template and your prompts with
  the daemon's own loaders and prints what they would refuse or ignore; it changes nothing.
- The daemon checks once a day for a newer release; `top`, `setup` and `update --check` say `vX
  available: piggery update`. Nothing is installed on its own; `update.check: false` turns it off.
- `top` shows the latest notices at the bottom left, beside the events; `n` opens or closes them,
  like `e` for the events. `ps --view` carries them as `notices`, and the update notice as
  `daemon.update`.
- The template list an agent reads now also shows a template that `team up` would refuse.
- Fix: a build stamped `dev-<sha>` is treated as a build from source: `piggery update` no longer
  replaces it with an older release unless `--force`.

## v0.6.0 - 2026-10-01

The Paseo plugin is rebuilt on what `piggery top` shows, and a project no longer jumps around the
list when its sessions reconnect.

After upgrading, run `piggery setup --outdated`: the pi and omp integrations are now 2, dsh 3 and
Paseo 3. Then restart the pi, omp and dsh sessions that were open, and reload the Paseo app.

- Paseo plugin, rebuilt: the Overview has `top`'s rows, order, state words, folds and since, one
  line per worker with a ctx column, a header with working/idle/waiting counts, events as short
  lines, and a dialog with a worker's details and tail. A new Board tab gives one band per project
  and a column per status (working, idle, waiting, gone), filtered by team; projects with nothing
  live start folded, and gone workers show on request.
- `piggery ps --view` and `piggery tail --view` print what `top` shows as versioned JSON (rows with
  their actions, header counts, events, Overview; tail lines with their kind). The Paseo plugin reads
  them from the installed binary, so `top`, `ps` and the plugin always agree.
- Projects are listed live first, then sleeping (nothing working and no real turn for over a day),
  all gone, closed. A live project sorts by its latest real turn; a reconnect or a daemon restart
  moves nothing.
- An idle worker's or solo's since counts from its last real turn, not from a reconnect. `ps --json`
  gives a solo's `last_turn_end` too.
- `piggery top`: in a live headless worker's Overview, a click on the model (blue, `▾`) or `M` opens a
  picker of the models its harness offers, with the thinking level; `enter` or a double-click
  applies (a dsh worker lists its models once the dsh integration is updated). The footer always
  lists `M model`, dim where it does nothing.
- Fix: in pi, omp and dsh sessions, a wake or reconnect that finds no mail is not a turn any more (no
  empty turn, last turn kept); needs the updated integration.
- Fix: in `top`'s Overview, the last turn no longer runs into the joined/spawned value.

## v0.5.3 - 2026-09-30

Big teams stay readable in `piggery top`, and a worker's piggery tool call survives a daemon restart.

After upgrading, reload the Paseo app if you use its plugin (its integration is now 2; `piggery setup
--outdated` updates it).

- `piggery top`: Enter opens or closes everywhere: a team (live ones too), the gone line, a member's
  details; `t` only switches Overview/Tail. A collapsed team is one line with its working/idle/gone
  counts and held mail, and top remembers which teams you opened or closed (`<dir>/cache/top.json`).
- Gone members with no live worker under them fold into one dim row at the bottom of their team
  (`▸ N members  ✗ gone  <since>`, on the columns), in `top`, `piggery ps` and the Paseo plugin;
  Enter expands it. A team's members are indented under the team's title, and the list no longer
  has an unacked column (the header, details and a folded team still show it).
- `piggery top` and the Paseo plugin: all-gone and closed teams are rows on the columns
  (`▸ team old  ✗ gone  15h`), a solo row has a team row's shape, and the state column keeps one
  width whatever the states, so the layout depends only on the window.
- `piggery top` and the Paseo plugin: the gate is tagged on its member (`summer-hamster (gate)`)
  instead of on the team line; a requested worker shows as `◌ queued` (ps keeps `requested`); the
  cwd column shows only when someone works outside their group's directory.
- `piggery top` scrolls a long list under a column header that stays put, with `↑ N` / `↓ N` on the
  border for rows out of view; PgUp/PgDn and Home/End (`? all keys`). Opening, closing or scrolling
  never moves a column, and a collapsed team line drops whole parts to fit instead of being cut.
- `piggery top`: the footer says whether the mouse is captured (`m mouse on` / `m mouse off`), and
  events show their time (`14:12:05` today, `09-29 14:12` before) instead of how long ago. Events
  start folded; `e` opens them and top remembers it.
- Paseo plugin, like top: Events fold (folded by default), event times, a folded team shows its
  counts, and folds are remembered on the Paseo host.
- `prompts` in config.yaml takes `*` (every role, every template, and solo sessions) and
  `<template>/*` (every role of that template); a file several entries name is added once.
- `team up` warns when a role pins `spawn.model` or `spawn.thinking` but leaves `harness: inherit`:
  a model name belongs to one harness.
- Fix: a Claude Code or Codex worker's piggery tool call made while the daemon restarts waits up to
  10 seconds for the connection and then runs, instead of failing. A call already sent when the
  connection dropped still fails, so nothing runs twice.
- Fix: a tool call right after the first connect could fail with "piggery is not reachable right
  now".
- Fix: `piggery x <name>` (and abort, model, resume, tail) no longer refuses a name when the other
  matches are gone members of closed teams; the live participant wins.

## v0.5.2 - 2026-09-30

Fix: `x` and `kill` now stop the command a worker is running, not only the worker.

- `x` / `kill` left a worker's running shell command alive when the harness ran it in a process group of
  its own (pi's bash tool does). Kill now asks first (SIGTERM, so the harness and its extensions clean
  up), waits up to 2 seconds, then SIGKILLs the worker and everything left in its process tree; stop
  ends the tree the same way. Something detached before the kill that no tool tracks may survive.

## v0.5.1 - 2026-09-30

An emergency stop in `piggery top` (`x` kills the selected worker) and a tidier bottom of the screen.

- Emergency stop: `x` in `piggery top` kills the selected headless worker (it asks `kill <name>? y/n`
  once; a session you opened gets a reason and nothing else), and `piggery x <worker>` is the short
  form of `piggery kill`.
- `piggery top`: events in a box that `e` folds to one line (`● Events · <latest>`; it starts folded
  under 30 rows), and the keys on two aligned lines under a rule.

## v0.5.0 - 2026-09-30

`piggery setup --outdated` brings what piggery installed for your harnesses up to date, and user docs
are public: `docs/guide.md` and `docs/reference.md`.

After upgrading, run `piggery setup --outdated`; reload the Paseo app if you use its plugin. Each
thing piggery installs for a harness now has an integration version, and whether it is outdated is
decided by that number, not by the build.

- One integer for each of pi, omp, dsh, claude, codex and paseo, bumped only when what is installed
  changes; an install carries it as `PIGGERY_INTEGRATION_VERSION=N`. A rebuild that leaves the
  installed part as it was no longer reads as outdated or rewrites anything. Installs from before
  this read as outdated once. pi, omp and dsh are brought up by the daemon at its start; for claude,
  codex and paseo the daemon logs one warning, `ps` and `top` show `outdated: claude (v1 < v2):
  piggery setup --outdated` (`ps --json` has the list as `outdated`, which the Paseo plugin reads
  instead of running a command), and `setup` and `doctor` show `vN < vM` (a Codex hook missing from
  `hooks.json` counts).
- `piggery setup --outdated` updates every installed integration that is outdated (`setup <harness>`
  for each, one line per update and what to do after); not installed ones are untouched, and it says
  so when all is current. `install.sh` no longer runs anything after an install: it prints
  `piggery setup <harness>` for a new machine and `piggery setup --outdated` for an upgrade.
- Docs: `docs/guide.md` (by task, including how to customize `~/.piggery`) and `docs/reference.md`
  (every command, every key of `config.yaml`, the harness profiles and the template manifest, and
  what each harness can do), linked from the README. The adapters' "piggery binary is not on PATH"
  error links the guide.
- `top` shows the daemon's version at the end of its key footer; when the `piggery` you run is
  another build, it is amber with `(cli <version>: piggery restart)`. `ps --json` has `version`.
- Paseo plugin: a session you opened has a Tail and ctx/turns (from its transcript), a member's
  Overview shows its current task (handed back, newer mail), and the list starts with top's status
  line: daemon age, teams, working and idle, held, unacked, version, and the outdated notice.

## v0.4.0 - 2026-09-29

Shared prompts: your own rules (code style, how you organise a project) go into the role card of
the roles you pick, in every template and harness.

- `config.yaml` `prompts: [{file, roles}]`: a role is `<role>` (every template), `<template>/<role>`
  or `solo`. The file is read each time a card is built, so an edit reaches the next session with no
  restart. A mistake (an unreadable file, an unknown template, a role in no template) is a warning
  in `~/.piggery/serve.log` and that part is skipped; it never stops the daemon or a spawn.
- A template's name key is `template:` (was `model:`, easy to read as the AI model). Your templates
  are rewritten in place at `setup` or daemon start (only that key); teams already made keep
  working, and a file with `model:` is still read.
- Mail headers name the sender's real role and the relation: `ana (supervisor, you report to
  them)`, `bo (executor, reports to you)`; before, any superior read "your lead" and a same-role
  member "your peer". Codex workers are told to ask the member they report to, not "your lead".

## v0.3.0 - 2026-09-29

Two new harnesses, omp (oh-my-pi) and dsh (DeepSeek Harness 0.2), and each member's current task
in `piggery top`.

Breaking: mail threads, `expects_reply` and the limits `max_hops` and `messages_per_thread` are
removed, and a team template that sets either limit to a number is refused; delete the key. Nothing
in piggery acted on them: `reply_to` stays, and `messages_per_participant_per_minute` is the flood
guard. Mail held by a removed limit is released when the daemon upgrades its database. Teams
already up keep working. Run `piggery setup pi` again so pi sessions stop showing `thread=`.

- omp: `piggery setup omp` adds piggery to omp sessions (mail is steered in and shows in the
  session); a role can run omp workers (`harness: omp`), resumed with their context after a stop.
- dsh 0.2.0-rc.1: `piggery setup dsh` adds piggery to `dsh web` sessions; a role can run dsh
  workers (`harness: dsh`). Workers turn off dsh's upload of session logs to DeepSeek.
- `send --op assign` marks a mail as the member's current task (a spawn or resume task is one);
  `top`'s Overview shows it, whether it was handed back, and a newer unmarked mail.
- `reply_to` takes a bare `N` as well as `#N`.
- The daemon backs up its database before a schema upgrade (`~/.piggery/backups/`, the 3 newest
  kept).
- `~/.piggery` is laid out as `plugins/`, `run/` (per-run scratch), `sessions/` (session data
  piggery keeps); gc removes a removed participant's entries there and in `logs/`, and now also
  removes a solo session gone longer than `gc.closed_after` (archived first, like a closed team).
- `send` answers `sent #N`; a mail's header has no `thread=`; `send --expects-reply` is gone.
- `top`: an open team whose members are all gone is one line; a model switched by `piggery model`
  shows at once. The Paseo plugin starts such a team collapsed (every Paseo app needs 0.9.1+).
- The built-in templates allow 10 live workers at once (`limits.concurrency`, was 4 or 5).
- An installed built-in template file you edited to exactly the new built-in is updated again by
  later versions.
- The gate roles' prompts and the solo card point to `piggery skills` for the rest of piggery.
- One-line install for Linux and macOS:
  `curl -fsSL https://raw.githubusercontent.com/sting8k/piggery/main/install.sh | sh` picks the
  build for your OS and CPU, checks it against the release's `checksums.txt`, and installs it in
  `~/.local/bin` (`PIGGERY_INSTALL_DIR`, `PIGGERY_VERSION` to change).
- A release's notes on GitHub are its section of this changelog.
- Tests that wait for the daemon to start allow 10 seconds, so a slow CI runner no longer fails them.

## v0.2.0 - 2026-09-29

Breaking: a team template with a `tools:` section is now refused. Give its roles `send` and say in
their prompt what to send to whom, then delete the section. An installed built-in template you
edited is not updated for you; edit it the same way.

- Every role of the built-in templates talks with `send` (no `done`/`ask`/`answer` tools).
- Declarative tools are removed: a template with a `tools:` section is refused; use `send`.
- A new session's default name is one word.
- Interactive sessions (pi, Claude, Codex; solos too) show ctx, turns and a tail in `top`, `ps --json` and `piggery tail`, read from the harness's own transcript.

## v0.1.0 - 2026-09-28

First release.

- One Go binary with a local daemon (SQLite, unix socket). Nothing runs in the cloud.
- Mail that waits for an agent to be back, and counts as delivered only when the agent's turn
  that read it has finished.
- Team layouts as YAML: roles, who may talk to whom, who may spawn whom. The daemon checks every
  send and spawn. Built-in: `supervisor-executor`, `slp`, `council`, `p2p`; make your own with
  `piggery template new`.
- Harnesses: pi, Claude Code and Codex (`piggery setup`). Headless workers run in their own
  sessions and can be stopped, resumed and switched to another model.
- Watch and step in: `top`, `ps`, `log`, `tail`, `why`, `abort`, `kill`, `resume`, `model`,
  `release`.
- Paseo plugin: `piggery setup paseo` adds a Piggery view (the same as `piggery top`) to Paseo.
- Upkeep: `gc` archives closed teams, `doctor` checks the daemon's state, `update` installs a
  newer release.
