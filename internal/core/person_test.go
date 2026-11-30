package core_test

import (
	"database/sql"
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
