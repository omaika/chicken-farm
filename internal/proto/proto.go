// Package proto is the socket wire format shared by server and CLI: JSON lines over a unix socket,
// one Request -> one Response, matched by ID. Args/Result are the core.*Args / core result types
// marshaled as-is.
package proto

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/sting8k/piggery/internal/core"
)

// Verbs. Admin verbs require AdminToken; the rest require Auth (participant token).
// A request never falls back from a bad participant token to admin.
const (
	VerbTeamUp       = "team.up"       // admin, args core.TeamUpArgs -> core.Team
	VerbJoin         = "join"          // admin, args core.JoinArgs -> core.JoinResult
	VerbLog          = "log"           // admin, args core.LogArgs -> []core.Event
	VerbRelease      = "release"       // admin, args core.ReleaseArgs -> null; delivers a held message
	VerbSend         = "send"          // args core.SendArgs -> core.SendResult
	VerbInbox        = "inbox"         // args core.InboxArgs -> []core.Delivered
	VerbCompletion   = "completion"    // args core.CompletionArgs -> core.CompletionResult
	VerbWho          = "who"           // no args -> []core.Presence
	VerbBoard        = "board"         // no args -> []core.Message (live pins)
	VerbWatchAdd     = "watch.add"     // args core.TimerArgs -> core.Timer
	VerbWatchList    = "watch.list"    // no args -> []core.Timer
	VerbWatchRemove  = "watch.rm"      // args core.TimerRemoveArgs -> core.Timer (now inactive)
	VerbAgent        = "agent"         // args core.AgentArgs -> core.AgentResult
	VerbJoinAuto     = "join.auto"     // no auth (socket 0600 is the boundary), args core.JoinAutoArgs -> core.JoinResult
	VerbIdentify     = "identify"      // args IdentifyArgs -> core.IdentifyResult; binds the connection unless unbound
	VerbPresence     = "presence"      // args core.PresenceArgs -> {}
	VerbHarnessEvent = "harness.event" // args core.HarnessEventArgs -> core.HarnessEventResult (adapter events)
	VerbWhy          = "why"           // admin, args core.WhyArgs -> core.WhyResult (read-only)
	VerbDoctor       = "doctor"        // admin, no args -> core.DoctorResult (read-only)
	VerbLabels       = "labels"        // admin, args core.LabelsArgs -> map id -> name or #seq (read-only)
	VerbTeamDown     = "team.down"     // admin, args core.TeamDownArgs -> core.TeamDownResult
	VerbTeamMigrate  = "team.migrate"  // admin, args core.TeamMigrateArgs -> core.TeamMigrateResult
	VerbPs           = "ps"            // admin, args core.StateArgs -> PsResult (read-only)
	VerbTail         = "tail"          // admin, args core.WorkerLogArgs -> TailResult (read-only): a worker's log or a session's transcript
	VerbShutdown     = "shutdown"      // admin, no args -> {}; the daemon shuts down after answering
	VerbAbort        = "abort"         // admin, args core.AdminTarget -> core.AbortResult
	VerbKill         = "kill"          // admin, args core.AdminTarget -> core.AgentResult (exit)
	VerbResume       = "resume"        // admin, args core.AdminTarget -> core.AgentResult (new run)
	VerbRetry        = "retry"         // admin, args core.AdminTarget -> core.AgentResult (a new run when it was stopped)
	VerbModel        = "model"         // admin, args core.ModelArgs -> core.ModelResult
	VerbModels       = "models"        // admin, args core.AdminTarget -> core.ModelsResult (read-only): what `model` accepts for the worker
	VerbMail         = "mail"          // admin, args core.MailArgs -> core.MailResult (read-only; acks nothing)
	VerbTasks        = "tasks"         // admin, args core.TasksArgs -> core.TasksResult (read-only)
	VerbGC           = "gc"            // admin, args core.GCArgs -> core.GCResult (archives under <dir>/archive)
	// VerbSlotAcquire takes a place in a machine slot (config.yaml slots) for as long as the
	// connection stays open: no auth (the socket's 0600 is the boundary), args SlotAcquireArgs ->
	// SlotAcquireResult. Not granted: the connection waits in line, and EventSlot comes when it is.
	VerbSlotAcquire = "slot.acquire"
	VerbSlots       = "slots" // no auth, no args -> SlotsResult (read-only)
)

// IdentifyArgs is identify's: core's, and whether the connection becomes the session's.
type IdentifyArgs struct {
	core.IdentifyArgs
	// Unbound: a short-lived caller (a session's hook) says what the session can do. Its
	// connection does not become the session's: closing it does not end the session, and the
	// session's current run, which wakes and pushes go to, stays as it was.
	Unbound bool `json:"unbound,omitempty"`
}

// SlotAcquireArgs names the slot and who asks, as top and the other waiters see them.
type SlotAcquireArgs struct {
	Name        string `json:"name"`
	Participant string `json:"participant,omitempty"` // PIGGERY_ID of a worker's shell: shown by its name
	PID         int    `json:"pid"`
	Cwd         string `json:"cwd,omitempty"`
}

// SlotAcquireResult says whether the place is the caller's now, and else how many wait before it.
type SlotAcquireResult struct {
	Granted bool   `json:"granted"`
	Ahead   int    `json:"ahead"`
	Why     string `json:"why,omitempty"` // not granted: why the first in line waits
	Slot    Slot   `json:"slot"`
}

// SlotsResult is every slot, by name, and the machine's load with its limits (none: no limits, or
// a machine whose load piggery cannot read).
type SlotsResult struct {
	Slots []Slot       `json:"slots"`
	Load  *MachineLoad `json:"load,omitempty"`
}

// MachineLoad is the machine's 1-minute load average per core and the share of memory in use, with
// the limits over which a slot gives no more than its first place (0: not checked).
type MachineLoad struct {
	CPU       float64 `json:"cpu"`
	Memory    float64 `json:"memory"`
	MaxCPU    float64 `json:"max_cpu"`
	MaxMemory float64 `json:"max_memory"`
}

func (l MachineLoad) String() string {
	return fmt.Sprintf("cpu %.2f/core, memory %.0f%%", l.CPU, 100*l.Memory)
}

// Slot is one machine slot: its places, who holds one and who waits, oldest first. Devices is how
// many of its kind run now (an android or ios slot; -1 for a slot that watches no device).
type Slot struct {
	Name    string       `json:"name"`
	Max     int          `json:"max"`
	Holders []SlotHolder `json:"holders"`
	Waiting []SlotHolder `json:"waiting"`
	Devices int          `json:"devices"`
}

// SlotHolder is one command in a slot: its participant's name or its pid and directory.
type SlotHolder struct {
	Who   string `json:"who"`
	PID   int    `json:"pid"`
	Since int64  `json:"since"` // unix ms: when it got its place, or began to wait
}

// SlotsNotice is `slots: android 1/1 (1 waiting), ios 0/1 · cpu 0.62/core, memory 40%`, or "" when
// no slot is held or waited for. It is a header line of ps and top.
func SlotsNotice(slots []Slot, load *MachineLoad) string {
	var parts []string
	for _, s := range slots {
		if len(s.Holders) == 0 && len(s.Waiting) == 0 {
			continue
		}
		p := fmt.Sprintf("%s %d/%d", s.Name, len(s.Holders), s.Max)
		if len(s.Waiting) > 0 {
			p += fmt.Sprintf(" (%d waiting)", len(s.Waiting))
		}
		parts = append(parts, p)
	}
	if len(parts) == 0 {
		return ""
	}
	n := "slots: " + strings.Join(parts, ", ")
	if load != nil {
		n += " · " + load.String()
	}
	return n
}

// PsResult is the operator snapshot with the daemon's own pid and start time.
type PsResult struct {
	PID       int    `json:"pid"`
	StartedAt int64  `json:"started_at"`        // unix ms
	Version   string `json:"version,omitempty"` // the daemon's build version (report only; "" when the binary does not set it)
	// Outdated are the installs only `piggery setup --outdated` brings up (claude, codex, paseo),
	// read from files on each call; absent when there are none.
	Outdated []Outdated `json:"outdated,omitempty"`
	// Update is the newest release tag when it is newer than the daemon's build (the daily check,
	// cache/update.json); empty when none, when update.check is off, or on a dev build.
	Update string `json:"update,omitempty"`
	// Notices are the latest few messages to notify, newest first (what the notify hooks received).
	Notices []core.NotifyMail `json:"notices,omitempty"`
	// Slots are the machine slots of config.yaml, in name order; absent when there are none.
	Slots []Slot       `json:"slots,omitempty"`
	Load  *MachineLoad `json:"load,omitempty"` // with Slots: the machine's load and its limits
	core.State
}

// Outdated is one installed integration older than this binary's (or, for Codex, missing a hook).
type Outdated struct {
	Name  string `json:"name"`
	Have  int    `json:"have"`            // the integer installed (0: from before the integers)
	Want  int    `json:"want"`            // the integer this binary writes
	Drift string `json:"drift,omitempty"` // same integer, other entries: what differs
}

// UpdateNotice is `v0.7.0 available: piggery update`, or "" when latest is "" (no newer release).
// It is what top, ps --view and setup say of the daily update check.
func UpdateNotice(latest string) string {
	if latest == "" {
		return ""
	}
	return latest + " available: piggery update"
}

// Detail is `v1 < v2`, or `v2: <drift>` when the integer is the binary's but the entries differ.
func (o Outdated) Detail() string {
	if o.Have < o.Want {
		return fmt.Sprintf("v%d < v%d", o.Have, o.Want)
	}
	return fmt.Sprintf("v%d: %s", o.Have, o.Drift)
}

func (o Outdated) String() string { return o.Name + " (" + o.Detail() + ")" }

// Notice is `outdated: claude (v1 < v2), codex (v0 < v1): piggery setup --outdated`, or "" for none.
// It is the header line of ps and top and the status line of the Paseo plugin.
func Notice(list []Outdated) string {
	if len(list) == 0 {
		return ""
	}
	what := make([]string, len(list))
	for i, o := range list {
		what[i] = o.String()
	}
	return "outdated: " + strings.Join(what, ", ") + ": piggery setup --outdated"
}

// TailResult is a worker's latest run and the path of its driver log (local to the daemon), or a
// session's transcript (Path "").
type TailResult struct {
	core.WorkerLog
	Path string `json:"path"`
}

// EventWake is pushed to every connection identified as a message's recipient. It carries
// no mail: the driver pulls with a batch, so the ack contract stays in inbox/completion.
const EventWake = "wake"

// EventRole is pushed to a session whose role changed under it (admit): the harness identifies
// again with the same run to get its tools, role card and tool specs.
const EventRole = "role"

// EventRetire is pushed to every identified connection of a team that was just closed (team
// down): the harness stops driving its participant now instead of at its next verb.
const EventRetire = "retire"

// EventAbort is pushed to a session an admin aborts (piggery -a abort): its harness cancels
// the current turn (as Esc); the aborted batch is not acked.
const EventAbort = "abort"

// EventSlot is pushed to a connection waiting in slot.acquire when its place is free: Ref is the
// slot's name. The place is held until the connection closes.
const EventSlot = "slot"

// Push is a server-initiated frame (no ID), interleaved with responses on an identified connection.
type Push struct {
	Event  string `json:"event"`
	Reason string `json:"reason,omitempty"` // retire: the rule, e.g. team.closed
	// Ref (wake): the session id the participant runs now, for an adapter that must name it to
	// wake its harness (Codex: codex queue --thread).
	Ref string `json:"ref,omitempty"`
}

// Auth is a participant's id and token, or (a session a person opened, e.g. Claude's hooks and
// MCP server) its host process alone (core.AuthenticateHost).
type Auth struct {
	ID    string `json:"id"`
	Token string `json:"token"`
	Host  string `json:"host,omitempty"`
}

type Request struct {
	ID         string          `json:"id"`
	Verb       string          `json:"verb"`
	Auth       *Auth           `json:"auth,omitempty"`
	AdminToken string          `json:"admin_token,omitempty"`
	Args       json.RawMessage `json:"args,omitempty"`
}

type Response struct {
	ID     string          `json:"id"`
	OK     bool            `json:"ok"`
	Result json.RawMessage `json:"result,omitempty"`
	Error  *core.Error     `json:"error,omitempty"`
}
