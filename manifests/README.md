# The built-in team templates

A template is a small YAML file that says who is on a team, who may start whom, and who may write
to whom. piggery enforces the last two; the role prompts ask for the rest. This page shows each
built-in template as a picture, with when it fits.

How to read the diagrams: a box is a role. A solid arrow is "may send mail to". A dotted arrow is
"may start (spawn)". You talk to the role at the top, usually the session you opened yourself.
Anyone not connected by an arrow cannot reach the other, and that is on purpose.

| Template | Pick it when |
| --- | --- |
| [`lead-peer`](#lead-peer) | You have a goal that needs one plan and several pieces of work, and you want to talk to the one who holds the plan |
| [`slp`](#slp) | The work is big enough for lanes, each with its own plan, and you want to steer from above |
| [`council`](#council) | You face one hard decision and want independent opinions before choosing |
| [`amp-like`](#amp-like) | You want to do the work in one session and call a second brain now and then |
| [`gastown-like`](#gastown-like) | Several coding tasks can run at once on separate branches and need merging |

Start one with `piggery --admin team up <template>`, or let your session found it. Copy one to
change it: `piggery template new mine --from <template>`.

## lead-peer

A lead and the people who do the pieces. You talk to the lead, who holds the plan (pinned on the
board), gives every piece of work to a peer, reads each result and puts them together; it does
none of the pieces itself. A peer solves its piece its own way and says early when it sees a better
way or a problem with the plan. A result that misses its check goes back with a note (`rework`).
The default when a session founds a team without naming a template.

```mermaid
flowchart TD
    H(["You"]) --> L["lead<br/>plan, judges each result, integrates"]
    L -. starts .-> P1["peer"]
    L -. starts .-> P2["peer"]
    L -- "task, rework" --> P1
    L -- "task, rework" --> P2
    P1 -- "handback, ask" --> L
    P2 -- "handback, ask" --> L
```

Peers cannot talk to each other: what they need from one another goes through the lead, which
keeps one view of the whole job. It is `slp` without the supervisor: one plan, no lanes.

## slp

Supervisor, Lead, Peer. Think of a project with lanes: one lane per part of the goal with its own
outcome and check (often one git worktree per lane), the lanes that do not wait on each other run
side by side. You settle the goal and the trade-offs with the supervisor. Each lane gets a lead,
who owns its plan and puts the pieces together but does none of the scopes itself. Peers each own
one scope inside the lane, and may push back on the plan with evidence.

```mermaid
flowchart TD
    H(["You"]) --> S["supervisor<br/>goal, trade-offs, what you must decide"]
    S -. starts .-> L["lead<br/>one per lane: plan, integration"]
    L -. starts .-> P1["peer<br/>one scope"]
    L -. starts .-> P2["peer<br/>one scope"]
    S <--> L
    L <--> P1
    L <--> P2
```

The supervisor talks only to leads, so each lane's plan stays in one place. What several lanes
build on is a lane of its own; a lane that builds on it starts once what it needs is written down
and its owner says it will hold. Leads do not hear each other: the supervisor carries what one lane
finds that another depends on. A goal that does not split is one lane.

## council

A panel for one hard question. The chair writes a neutral brief and starts one member per angle
(by default: one who reasons from first principles, one who challenges the question itself, and a
domain specialist only when a domain's rules decide it). Members never see each other's answers.
The chair compares them, asks one follow-up where they really disagree, and gives you a verdict
with the dissent and what would reopen it.

```mermaid
flowchart TD
    H(["You"]) --> C["chair<br/>brief, compare, verdict"]
    C -. starts .-> M1["member<br/>independent"]
    C -. starts .-> M2["member<br/>premise challenger"]
    C -. "starts, if needed" .-> M3["member<br/>specialist"]
    C -- "brief, follow-up" --> M1 & M2 & M3
    M1 & M2 & M3 -- "opinion, answer" --> C
```

The council ends at the verdict. If you then want it carried out, say so, or use another template
for the doing.

## amp-like

After [Amp](https://ampcode.com)'s main agent with its oracle and code reviewer. You work with the
lead, which does the job itself. When it needs a harder think (a plan, a bug it is stuck on) it
starts an oracle; when a change deserves a second look it starts a reviewer. Each specialist
answers once and is stopped. The next question gets a fresh one, with a brief that carries what
was said before.

```mermaid
flowchart TD
    H(["You"]) --> L["lead<br/>does the work"]
    L -. "starts, asks once" .-> O["oracle<br/>hard reasoning, reads only"]
    L -. "starts, asks once" .-> R["reviewer<br/>reviews one diff, reads only"]
    L -- brief --> O
    L -- brief --> R
    O -- advice --> L
    R -- review --> L
```

It pays off most when the specialists run a different model family from the lead, so they
actually think differently:

- the oracle: a strong reasoning model of another family (a `gpt-*` model when the lead runs
  `claude-*`, and the other way round), with a high thinking level;
- the reviewer: a third family if you have one (`gemini-*`).

Set them in `roles.oracle.spawn.model`, `roles.oracle.spawn.thinking` and
`roles.reviewer.spawn.model`, written the way that role's harness names models and levels.

## gastown-like

After [Gas Town](https://github.com/gastownhall/gastown)'s mayor, polecats and refinery. A small
coding factory: the mayor cuts your goal into tasks that touch different files, gives each its own
branch and worktree, and a polecat to do it. Finished branches queue up at the refinery, which
merges them one at a time into an integration branch and runs the tests after each. A branch that
conflicts or breaks the tests is undone and sent back to its polecat.

```mermaid
flowchart TD
    H(["You"]) --> M["mayor<br/>plans, hands out, cleans up"]
    M -. "starts, own worktree" .-> P1["polecat<br/>one task, one branch"]
    M -. "starts, own worktree" .-> P2["polecat<br/>one task, one branch"]
    M -. "starts once" .-> RF["refinery<br/>merge queue"]
    M <--> P1
    M <--> P2
    M <-- "merged" --> RF
    P1 & P2 <-- "mr (merge request) / rework<br/>(the mayor gets a copy)" --> RF
    RF -- "merges into" --- IB[("integration branch")]
```

The mayor gets a copy of every merge request and every rework, so it always knows where each task
stands. Your own branch never moves by itself: when everything has landed on the integration
branch, the mayor tells you, and you decide. Gas Town's watchdog agents are left out; piggery
already tells the mayor when a member goes quiet.

## Limits every template has

Each template also sets a few guard rails: how deep a chain of starts may go (`depth`), how many
workers may run at once (`concurrency`), how much mail one member may send per minute, and timers
that tell a member's boss when it has been silent too long. Every key is in the
[reference](../docs/reference.md#manifest).
