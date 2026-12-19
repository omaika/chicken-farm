package cli

import (
	"cmp"
	"context"

	"github.com/sting8k/piggery/internal/core"
)

// harnessProfile is everything the adapter layer knows about one harness: setup, hook, piggery mcp
// and doctor read it from harnesses and never branch on a harness name. A new harness is one file
// defining its profile plus one line below.
type harnessProfile struct {
	setupTarget
	// profilePath is its worker profile (~/.piggery/harness/<name>.json), which may name another
	// cmd and the versions piggery was tested with.
	profilePath func(dir string) string
	// hookEvent maps a hook to a standard event (false: not reported) and hookOutput is what the
	// harness reads back from it; nil for a harness without hooks (pi: its extension talks to the
	// daemon itself). A harness with hooks is a session host: its process owns its session.
	hookEvent  func(hook string, in claudeHookInput) (core.HarnessEventArgs, bool)
	hookOutput func(hook string, r core.HarnessEventResult) any
	// wake is how piggery mcp wakes an idle session of this harness for new mail (ref: the wake's
	// ref; nil: it cannot), and channel the mail-channel part of its instructions ("" without
	// piggery mcp).
	wake    func(s *mcpServer, ref string)
	channel string
	// toolPrefix is how the harness names piggery mcp's tools for its model ("" = mcpPrefix, how
	// Claude and Codex name them); toolMeta is the _meta piggery mcp puts on each tool.
	toolPrefix string
	toolMeta   map[string]any
	// cardByHook: the harness shows its model no MCP server instructions, so piggery mcp leaves the
	// role card due and the session's hooks give it.
	cardByHook bool
	// turnKeys: the harness's hooks name no turn; the hook keeps the key of the turn it started
	// (keyTurn).
	turnKeys bool
	// turnsByHooks: the harness starts piggery mcp with a session's first prompt, along with that
	// turn's hooks: the server's identify leaves the turn to the hooks, and the SessionStart hook
	// identifies the session itself.
	turnsByHooks bool
	// endOnExit: the harness has no hook for the end of a session; piggery mcp reports it when the
	// harness closes it.
	endOnExit bool
	// workerMailByDriver: the runtime driver gives this harness's workers their mail (core.CapDeliver)
	// and its hooks, which the Human's setup also runs in a worker, do nothing there.
	workerMailByDriver bool
}

// prefix is how h's model names piggery mcp's tools.
func (h harnessProfile) prefix() string { return cmp.Or(h.toolPrefix, mcpPrefix) }

// setupTarget is one place `piggery setup` adds piggery to: a harness, or a host that only shows
// piggery (Paseo). install, remove and status: `piggery setup <name>`, `setup remove <name>`,
// `setup` alone; cmd is the command it needs on PATH, and version (nil: local.HarnessVersion, which
// reads x.y.z) how to read its version, for one whose versions have a suffix (dsh 0.2.0-rc.1).
type setupTarget struct {
	name, cmd string
	install   func(o setupOpts) (string, error)
	remove    func(o setupOpts) (string, error)
	status    func(o setupOpts) harnessState
	version   func(ctx context.Context, cmd string) (string, error)
}

// setupOpts: dir is piggery's (~/.piggery), self this executable, ext --ext (a checkout's pi
// extension, "" for the binary's own) and paseoHome --paseo-home ("" for Paseo's default).
type setupOpts struct{ dir, self, ext, paseoHome string }

// harnesses is the registry, in the order setup reports them.
var harnesses = []harnessProfile{piHarness, claudeHarness, codexHarness, ompHarness, dshHarness, opencodeHarness, agyHarness}

// setupTargets are the harnesses and the other places setup installs to, in the order it reports them.
var setupTargets = []setupTarget{piHarness.setupTarget, claudeHarness.setupTarget, codexHarness.setupTarget, ompHarness.setupTarget, dshHarness.setupTarget, opencodeHarness.setupTarget, agyHarness.setupTarget, paseoTarget}

// targetNamed is the setup target called name.
func targetNamed(name string) (setupTarget, bool) {
	for _, t := range setupTargets {
		if t.name == name {
			return t, true
		}
	}
	return setupTarget{}, false
}

// harnessNamed is the registered harness called name.
func harnessNamed(name string) (harnessProfile, bool) {
	for _, h := range harnesses {
		if h.name == name {
			return h, true
		}
	}
	return harnessProfile{}, false
}

// hostHarnesses are the names of the harnesses whose process hosts a session (those with hooks).
func hostHarnesses() []string {
	var names []string
	for _, h := range harnesses {
		if h.hookEvent != nil {
			names = append(names, h.name)
		}
	}
	return names
}
