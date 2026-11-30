package core_test

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/sting8k/piggery/internal/core"
	"github.com/sting8k/piggery/internal/store"
)

// Admit: a role that can spawn R takes a solo at the team root into R in the same session
// (same participant and run, reports_to the admitter, one admitted event, the harness told to
// identify again). Refused: a target that is not a solo, a solo elsewhere, a role that cannot
// spawn R, a headless worker as the admitter.
func TestAdmit(t *testing.T) {
	db, err := store.OpenMemory()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	const man = "template: m\nauto_join_role: lead\nroles:\n  lead: {tools: [send, inbox, who, agent], can_spawn: [peer, lead]}\n" +
		"  peer: {tools: [send, inbox, who]}\n  guest: {tools: [inbox]}\nlimits: {depth: 2, concurrency: 2}\nrouting: [{from: lead, to: lead, allow: true}]\n"
	var pushed []string
	rt := &fakeRuntime{}
	e := core.New(db, core.WithTemplates(func(string, string) (string, error) { return man, nil }), core.WithRuntime(rt),
		core.WithRoleChanged(func(id string) { pushed = append(pushed, id) }))
	root, elsewhere := t.TempDir(), t.TempDir()
	solo := func(ref, cwd string) core.Caller {
		t.Helper()
		j, err := e.JoinAuto(ctx, core.JoinAutoArgs{Cwd: cwd, Harness: "pi", Mode: "rpc", HarnessRef: ref})
		if err != nil {
			t.Fatal(err)
		}
		c, _ := e.Authenticate(ctx, j.ID, j.Token)
		return c
	}
	lead := solo("lead-1", root)
	if _, err := e.Agent(ctx, lead, core.AgentArgs{Action: core.AgentFound, Template: "m"}); err != nil {
		t.Fatal(err)
	}
	b, far := solo("bee-2", root), solo("far-3", elsewhere)
	admit := func(target, role string) error {
		_, err := e.Agent(ctx, lead, core.AgentArgs{Action: core.AgentAdmit, Target: target, Role: role})
		return err
	}
	name := func(c core.Caller) string {
		var n string
		if err := db.QueryRow(`SELECT name FROM participants WHERE id=?`, c.ParticipantID).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	if err := admit(name(far), "peer"); rule(err) != "target/admit.not_at_root" {
		t.Fatalf("solo elsewhere: %v", err)
	}
	if _, err := e.Agent(ctx, lead, core.AgentArgs{Action: core.AgentSpawn, Role: "lead", Name: "w1", Task: "t"}); err != nil {
		t.Fatal(err)
	}
	w1, _ := e.Authenticate(ctx, rt.starts[0].ParticipantID, rt.starts[0].Token)
	if _, err := e.Agent(ctx, w1, core.AgentArgs{Action: core.AgentAdmit, Target: name(b), Role: "peer"}); rule(err) != "permission/admit.headless" {
		t.Fatalf("admit by a headless worker: %v", err)
	}
	if err := admit(name(b), "guest"); rule(err) != "permission/can_spawn" {
		t.Fatalf("role the lead cannot spawn: %v", err)
	}
	if err := admit(name(b), "peer"); err != nil {
		t.Fatal(err)
	}
	if err := admit(name(b), "peer"); rule(err) != "target/admit.not_solo" {
		t.Fatalf("admit a member: %v", err)
	}
	id, err := e.Identify(ctx, b, core.IdentifyArgs{RunID: b.RunID})
	if err != nil || id.Role != "peer" || id.TeamID == "" || !slices.Equal(id.Tools, []string{"send", "inbox", "who"}) {
		t.Fatalf("identify after admit (same run) = %+v, %v", id, err)
	}
	var reportsTo string
	var admitted int
	if err := db.QueryRow(`SELECT reports_to FROM participants WHERE id=?`, b.ParticipantID).Scan(&reportsTo); err != nil ||
		reportsTo != lead.ParticipantID {
		t.Fatalf("reports_to = %q, %v", reportsTo, err)
	}
	if err := db.QueryRow(`SELECT COUNT(*) FROM events WHERE type='admitted'`).Scan(&admitted); err != nil || admitted != 1 {
		t.Fatalf("admitted events = %d, %v", admitted, err)
	}
	if !slices.Equal(pushed, []string{b.ParticipantID}) {
		t.Fatalf("role pushes = %v", pushed)
	}
}

// stopsOnlyStarted is a driver whose Stop knows only the workers it started, as the real one: a
// person's session has no process the daemon could stop.
type stopsOnlyStarted struct{ *fakeRuntime }

func (s stopsOnlyStarted) Stop(ctx context.Context, id string) (core.Exit, error) {
	for _, st := range s.starts {
		if st.ParticipantID == id {
			return s.fakeRuntime.Stop(ctx, id)
		}
	}
	return core.Exit{}, errors.New("no worker for participant " + id)
}

// An admitted session stays the person's (#19): its admitter's agent stop refuses it, so its own
// next turn is still its run's, and once the person closed it agent resume refuses it too, so the
// daemon never runs that conversation a second time as a headless worker.
func TestAgentStopAndResumeRefuseAnAdmittedSession(t *testing.T) {
	db, err := store.OpenMemory()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	const man = "template: m\nauto_join_role: head\nroles:\n  head: {tools: [send, inbox, who, agent], can_spawn: [member]}\n" +
		"  member: {tools: [send, inbox, who]}\nlimits: {depth: 2, concurrency: 2}\n" +
		"routing: [{from: head, to: member, allow: true}, {from: member, to: head, allow: true}]\n"
	rt := &fakeRuntime{}
	e := core.New(db, core.WithTemplates(func(string, string) (string, error) { return man, nil }), core.WithRuntime(stopsOnlyStarted{rt}))
	root := t.TempDir()
	session := func(ref string) core.Caller {
		t.Helper()
		j, err := e.JoinAuto(ctx, core.JoinAutoArgs{Cwd: root, Harness: "pi", Mode: "rpc", HarnessRef: ref})
		if err != nil {
			t.Fatal(err)
		}
		c, _ := e.Authenticate(ctx, j.ID, j.Token)
		return c
	}
	a := session("s1")
	if _, err := e.Agent(ctx, a, core.AgentArgs{Action: core.AgentFound, Template: "m"}); err != nil {
		t.Fatal(err)
	}
	b := session("s2")
	var name string
	db.QueryRow(`SELECT name FROM participants WHERE id=?`, b.ParticipantID).Scan(&name)
	if _, err := e.Agent(ctx, a, core.AgentArgs{Action: core.AgentAdmit, Target: name, Role: "member"}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.Agent(ctx, a, core.AgentArgs{Action: core.AgentStop, Target: name}); err == nil {
		var state string
		db.QueryRow(`SELECT state FROM participants WHERE id=?`, b.ParticipantID).Scan(&state)
		t.Errorf("agent stop of the admitted live session succeeded; it is now %s", state)
	}
	if _, err := e.HarnessEvent(ctx, b, core.HarnessEventArgs{Event: core.HarnessTurnStart, PromptID: "p1"}); err != nil {
		t.Errorf("the session's own next turn is refused: %v", err)
	}
	if err := e.Presence(ctx, b, core.PresenceArgs{Event: core.PresenceShutdown}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.Agent(ctx, a, core.AgentArgs{Action: core.AgentResume, Target: name}); err == nil || len(rt.starts) != 0 {
		t.Errorf("agent resume of the closed session: %v; %d headless starts", err, len(rt.starts))
	}
}
