package core_test

import (
	"testing"

	"github.com/sting8k/piggery/internal/core"
	"github.com/sting8k/piggery/internal/store"
)

// A Claude session's row carries the session its process runs now (#24): after /clear moved it to
// S2, piggery mcp dialling again with the id it read at its start (S1, source startup) leaves S2, so a
// wake names S2; and a solo made for that host after its team closed starts on S2 as well.
func TestSessionRefSurvivesARedialAfterClear(t *testing.T) {
	db, err := store.OpenMemory()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	const man = "template: m\nauto_join_role: lead\nroles:\n  lead: {tools: [send, inbox, who, agent]}\n"
	e := core.New(db, core.WithTemplates(func(string, string) (string, error) { return man, nil }))
	dir := t.TempDir()
	const host = "claude:4243:1"
	join := func(ref, source string) core.JoinResult {
		t.Helper()
		j, err := e.JoinAuto(ctx, core.JoinAutoArgs{Cwd: dir, Harness: "claude", Mode: "interactive", HarnessRef: ref, Source: source, Host: host})
		if err != nil {
			t.Fatal(err)
		}
		return j
	}
	sessionRef := func(id string) (ref string) {
		db.QueryRow(`SELECT session_ref FROM participants WHERE id=?`, id).Scan(&ref)
		return ref
	}
	a := join("S1", "startup")
	join("S2", "clear") // /clear: the SessionStart hook moves session_ref
	join("S1", "startup")
	if ref := e.SessionRef(ctx, a.ID); ref != "S2" {
		t.Fatalf("after a redial with the start id: SessionRef %q, want S2 (the session after /clear)", ref)
	}

	gate, err := e.AuthenticateHost(ctx, host)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.Agent(ctx, gate, core.AgentArgs{Action: core.AgentFound, Template: "m"}); err != nil {
		t.Fatal(err)
	}
	if gate, err = e.AuthenticateHost(ctx, host); err != nil {
		t.Fatal(err)
	}
	if _, err := e.Agent(ctx, gate, core.AgentArgs{Action: core.AgentClose}); err != nil {
		t.Fatal(err)
	}
	solo := join("S1", "resume") // what piggery mcp does after the close, with the id it read at start
	if ref := sessionRef(solo.ID); ref != "S2" {
		t.Fatalf("the solo after the close: session_ref %q, want S2", ref)
	}
}
