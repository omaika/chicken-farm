package server

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/sting8k/piggery/internal/core"
	"github.com/sting8k/piggery/internal/store"
)

// The daemon's audit tells the Human a problem in an open team as one notice, and the next audit
// (the finding still there) tells nothing more: here a member gone with its task open.
func TestAuditNoticesTellAProblemOnce(t *testing.T) {
	ctx := context.Background()
	db, err := store.OpenMemory()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	eng := core.New(db)
	man, err := os.ReadFile("../../testdata/p2p.yaml")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	team, err := eng.TeamUp(ctx, core.TeamUpArgs{Manifest: string(man), Cwd: dir})
	if err != nil {
		t.Fatal(err)
	}
	join := func(name string) core.Caller {
		j, err := eng.Join(ctx, core.JoinArgs{Team: team.ID, Role: "peer", Name: name, Cwd: dir})
		if err != nil {
			t.Fatal(err)
		}
		c, _ := eng.Authenticate(ctx, j.ID, j.Token)
		return c
	}
	alice, bob := join("alice"), join("bob")
	if _, err := db.Exec(`UPDATE participants SET reports_to=? WHERE id=?`, alice.ParticipantID, bob.ParticipantID); err != nil {
		t.Fatal(err)
	}
	if _, err := eng.Send(ctx, alice, core.SendArgs{To: "bob", Body: "port the parser", Op: "assign"}); err != nil {
		t.Fatal(err)
	}
	if err := eng.Presence(ctx, bob, core.PresenceArgs{Event: core.PresenceShutdown}); err != nil {
		t.Fatal(err)
	}
	for i, want := range []int{1, 0} {
		n, err := auditNotices(ctx, eng, dir, time.Now())
		if err != nil || n != want {
			t.Fatalf("audit %d wrote %d notices, %v; want %d", i+1, n, err, want)
		}
	}
	notices, err := eng.Notices(ctx, 5)
	if err != nil || len(notices) != 1 || notices[0].Kind != "audit" {
		t.Fatalf("notices %+v, %v; want the one audit notice", notices, err)
	}
}

// audit.every: off is the Human's choice to audit only by hand: the daemon's audit loop ends at
// once instead of waiting to run.
func TestAuditOffNeverRuns(t *testing.T) {
	s := &server{settings: Settings{AuditEvery: 0}}
	s.wg.Add(1)
	done := make(chan struct{})
	go func() { s.autoAudit(context.Background()); close(done) }()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("audit loop still waiting to run with audit.every off")
	}
}
