package core_test

import (
	"database/sql"
	"strings"
	"testing"

	"github.com/sting8k/piggery/internal/core"
	"github.com/sting8k/piggery/internal/store"
)

// The columns upstream's schema reads to tell whose session a row is and when it entered its team
// stay true: a session that joins is a person's (person=1), a spawned worker is not; a solo that
// moves into a team (found, admit) gets joined_at, a worker made in the team keeps it NULL.
func TestPersonAndJoinedAt(t *testing.T) {
	db, err := store.OpenMemory()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	const man = "template: m\nauto_join_role: lead\nroles:\n  lead: {tools: [send, inbox, who, agent], can_spawn: [peer]}\n" +
		"  peer: {tools: [send, inbox, who]}\nlimits: {depth: 2, concurrency: 2}\nrouting: [{from: lead, to: peer, allow: true}]\n"
	rt := &fakeRuntime{}
	e := core.New(db, core.WithTemplates(func(string, string) (string, error) { return man, nil }), core.WithRuntime(rt))
	root := t.TempDir()
	solo := func(ref string) core.Caller {
		t.Helper()
		j, err := e.JoinAuto(ctx, core.JoinAutoArgs{Cwd: root, Harness: "pi", Mode: "rpc", HarnessRef: ref})
		if err != nil {
			t.Fatal(err)
		}
		c, _ := e.Authenticate(ctx, j.ID, j.Token)
		return c
	}
	lead, b := solo("lead-1"), solo("bee-2")
	if _, err := e.Agent(ctx, lead, core.AgentArgs{Action: core.AgentFound, Template: "m"}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.Agent(ctx, lead, core.AgentArgs{Action: core.AgentSpawn, Role: "peer", Name: "w1", Task: "t"}); err != nil {
		t.Fatal(err)
	}
	var bee string
	if err := db.QueryRow(`SELECT name FROM participants WHERE id=?`, b.ParticipantID).Scan(&bee); err != nil {
		t.Fatal(err)
	}
	if _, err := e.Agent(ctx, lead, core.AgentArgs{Action: core.AgentAdmit, Target: bee, Role: "peer"}); err != nil {
		t.Fatal(err)
	}
	for id, want := range map[string]struct {
		person bool
		joined bool
	}{lead.ParticipantID: {true, true}, b.ParticipantID: {true, true}, rt.starts[0].ParticipantID: {false, false}} {
		var person bool
		var joined sql.NullInt64
		if err := db.QueryRow(`SELECT person, joined_at FROM participants WHERE id=?`, id).Scan(&person, &joined); err != nil {
			t.Fatal(err)
		}
		if person != want.person || joined.Valid != want.joined {
			t.Fatalf("%s: person=%v joined_at=%v; want person=%v, joined_at set=%v", id, person, joined, want.person, want.joined)
		}
	}
}

// An identify whose caller does not show the card (piggery mcp refreshing its tools after a role
// change pushed to it) leaves the card due: the session's next turn gives it. An identify that
// shows it (the answer to found) marks it seen, and no turn gives it again.
func TestCardStaysDueUntilShown(t *testing.T) {
	db, err := store.OpenMemory()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	const man = "template: m\nauto_join_role: lead\nroles:\n  lead: {tools: [send, inbox, who, agent], instructions: LEAD-CARD}\n"
	e := core.New(db, core.WithTemplates(func(string, string) (string, error) { return man, nil }))
	root := t.TempDir()
	session := func(ref string) core.Caller {
		t.Helper()
		j, err := e.JoinAuto(ctx, core.JoinAutoArgs{Cwd: root, Harness: "claude", Mode: "interactive", HarnessRef: ref})
		if err != nil {
			t.Fatal(err)
		}
		c, _ := e.Authenticate(ctx, j.ID, j.Token)
		if _, err := e.Identify(ctx, c, core.IdentifyArgs{RunID: c.RunID, Mode: "interactive",
			Capabilities: []string{core.CapWake, core.CapSteer}}); err != nil {
			t.Fatal(err)
		}
		if _, err := e.Agent(ctx, c, core.AgentArgs{Action: core.AgentFound, Template: "m", Name: "t-" + ref}); err != nil {
			t.Fatal(err)
		}
		return c
	}
	turn := func(c core.Caller, id string) string {
		t.Helper()
		r, err := e.HarnessEvent(ctx, c, core.HarnessEventArgs{Event: core.HarnessTurnStart, PromptID: id})
		if err != nil {
			t.Fatal(err)
		}
		return r.Text
	}
	for _, c := range []struct {
		ref    string
		unseen bool
	}{{"pushed", true}, {"answered", false}} {
		s := session(c.ref)
		if _, err := e.Identify(ctx, s, core.IdentifyArgs{RunID: s.RunID, Mode: "interactive",
			Capabilities: []string{core.CapWake, core.CapSteer}, CardUnseen: c.unseen}); err != nil {
			t.Fatal(err)
		}
		if got := strings.Contains(turn(s, "p1"), "LEAD-CARD"); got != c.unseen {
			t.Fatalf("%s: next turn gives the card = %v; want %v", c.ref, got, c.unseen)
		}
		if strings.Contains(turn(s, "p2"), "LEAD-CARD") {
			t.Fatalf("%s: the card again on a later turn", c.ref)
		}
	}
}
