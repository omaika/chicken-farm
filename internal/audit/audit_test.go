package audit

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/sting8k/piggery/internal/core"
	"github.com/sting8k/piggery/internal/driver/local"
)

func writeLines(t *testing.T, path string, recs ...any) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	var b strings.Builder
	for _, r := range recs {
		j, _ := json.Marshal(r)
		b.Write(j)
		b.WriteByte('\n')
	}
	if err := os.WriteFile(path, []byte(b.String()), 0o600); err != nil {
		t.Fatal(err)
	}
}

func writeSkill(t *testing.T, dir, name, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(dir, name), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, name, "SKILL.md"), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

func findingKeys(fs []Finding) map[string]bool {
	out := map[string]bool{}
	for _, f := range fs {
		out[f.Kind+" "+f.Who] = true
	}
	return out
}

// A session in a team whose transcript never had its role card is a problem (an agy session too:
// its card comes from a hook, as text); one that had it (the card's words inside a JSON record) is
// not. A worker's card is in its system prompt: not checked.
func TestAuditCardMissing(t *testing.T) {
	dir := t.TempDir()
	without, with := filepath.Join(dir, "a.jsonl"), filepath.Join(dir, "b.jsonl")
	writeLines(t, without, map[string]any{"type": "user", "message": map[string]any{"content": "founded team api; you are sup (supervisor)"}})
	writeLines(t, with, map[string]any{"type": "attachment", "text": "You are sup2, " + core.CardMark("supervisor", "api") + " (template slp)."})
	team := core.TeamState{Name: "api", Members: []core.MemberState{
		{ID: "s1", Name: "sup", Role: "supervisor", State: "idle", Harness: "claude", Transcript: &core.Transcript{Path: without, Format: "claude"}},
		{ID: "s2", Name: "sup2", Role: "supervisor", State: "idle", Harness: "claude", Transcript: &core.Transcript{Path: with, Format: "claude"}},
		{ID: "w1", Name: "w1", Role: "peer", State: "idle", Harness: "claude", Headless: true},
		{ID: "s3", Name: "sup3", Role: "supervisor", State: "idle", Harness: "agy", Transcript: &core.Transcript{Path: without, Format: "agy"}},
	}}
	got := findingKeys(Run(Input{Dir: dir, Now: time.Now(), Teams: []core.TeamState{team}}))
	if !got["card_missing sup"] || !got["card_missing sup3"] || got["card_missing sup2"] || got["card_missing w1"] {
		t.Fatalf("findings %v; want card_missing for sup and sup3 only", got)
	}
}

// A skill counts as read only from a tool call's input (a worker's tool_execution_start, a Claude
// tool_use, a Skill call): its path in the role card does not. A listed skill with no file is a
// problem; one nobody of the role read is told as info.
func TestAuditSkills(t *testing.T) {
	dir := t.TempDir()
	for _, n := range []string{"read", "unread", "native", "win", "agyread"} {
		writeSkill(t, filepath.Join(dir, "skills"), n, "x")
	}
	skill := func(n string) string { return filepath.Join(dir, "skills", n, "SKILL.md") }
	writeLines(t, local.LogPath(dir, "l1", "r1"),
		map[string]any{"type": "system", "text": "Skills of your role:\n- read (" + skill("read") + ")\n- unread (" + skill("unread") + ")"},
		map[string]any{"type": "tool_execution_start", "toolName": "bash", "args": map[string]any{"command": "cat " + skill("read")}},
		map[string]any{"type": "tool_execution_start", "toolName": "bash", "args": map[string]any{"command": `type C:\Users\u\.piggery\skills\win\SKILL.md`}},
		map[string]any{"type": "message", "message": map[string]any{"content": []any{
			map[string]any{"type": "tool_use", "name": "Skill", "input": map[string]any{"skill": "native"}}}}})
	// An agy session reads a skill with a tool call of its step (capture agy-1.6.1/transcript.jsonl).
	agy := filepath.Join(dir, "agy.jsonl")
	writeLines(t, agy,
		map[string]any{"type": "SYSTEM_MESSAGE", "content": "You are a1, " + core.CardMark("lead", "api")},
		map[string]any{"type": "PLANNER_RESPONSE", "tool_calls": []any{
			map[string]any{"name": "view_file", "args": map[string]any{"AbsolutePath": skill("agyread"), "toolSummary": "read the skill"}}}})
	skills := []string{"read", "unread", "native", "win", "agyread", "gone-skill"}
	team := core.TeamState{Name: "api", Members: []core.MemberState{
		{ID: "l1", Name: "l1", Role: "lead", State: "idle", Headless: true, RunID: "r1", Skills: &skills},
		{ID: "a1", Name: "a1", Role: "lead", State: "idle", Harness: "agy", Skills: &skills, Transcript: &core.Transcript{Path: agy, Format: "agy"}}}}
	fs := Run(Input{Dir: dir, Now: time.Now(), Teams: []core.TeamState{team}})
	got := map[string]string{}
	for _, f := range fs {
		got[f.Kind+" "+f.Skill] = f.Level
	}
	if got["skill_unread unread"] != LevelInfo || got["skill_missing gone-skill"] != LevelProblem ||
		got["skill_unread read"] != "" || got["skill_unread native"] != "" || got["skill_unread win"] != "" || got["skill_unread agyread"] != "" {
		t.Fatalf("findings %v; want unread as info, gone-skill missing, read, native, win (a Windows path) and agyread used", got)
	}
	// The daemon's audit runs often: it finds the problem without counting reads.
	ps := Problems(Input{Dir: dir, Now: time.Now(), Teams: []core.TeamState{team}})
	if len(ps) != 1 || ps[0].Kind != "skill_missing" || ps[0].Skill != "gone-skill" {
		t.Fatalf("problems %v; want only gone-skill missing", ps)
	}
}

// A member gone with its latest task neither handed back nor accepted or dropped lost that task (one
// never delivered says so); an ask with no answer from whom it asked, past askWait, is left hanging.
// A fresh ask is not yet, and one is answered once whom it asked replies to it, or to a later mail
// of the asker (seen live: a question asked again, and the second one answered).
func TestAuditTasksAndAsks(t *testing.T) {
	now := time.Now()
	ago := func(d time.Duration) int64 { return now.Add(-d).UnixMilli() }
	team := core.TeamState{ID: "T", Name: "api", Members: []core.MemberState{
		{ID: "L", Name: "lead", Role: "lead", State: "idle"},
		{ID: "S", Name: "sup", Role: "supervisor", State: "idle"},
		{ID: "A", Name: "lost", Role: "peer", State: "gone"},
		{ID: "B", Name: "handed", Role: "peer", State: "gone"},
		{ID: "C", Name: "dropped", Role: "peer", State: "gone"},
		{ID: "R", Name: "reviewer", Role: "peer", State: "idle"},
	}}
	mail := []core.MailRow{
		{Seq: 10, FromID: "L", ToID: "A", Op: "assign", Body: "fix the parser\nmore", State: "pending", CreatedAt: ago(3 * time.Hour)},
		{Seq: 11, FromID: "L", ToID: "B", Op: "assign", Body: "t2", CreatedAt: ago(3 * time.Hour)},
		{Seq: 12, FromID: "B", ToID: "L", Kind: "handback", ReplyTo: 11, Body: "done", CreatedAt: ago(2 * time.Hour)},
		{Seq: 13, FromID: "L", ToID: "C", Op: "assign", Body: "t3", CreatedAt: ago(3 * time.Hour)},
		{Seq: 14, FromID: "L", ToID: "C", Op: "drop", ReplyTo: 13, Body: "not needed", CreatedAt: ago(2 * time.Hour)},
		{Seq: 20, FromID: "L", ToID: "S", Kind: "ask", Body: "may I change the schema?", CreatedAt: ago(2 * time.Hour)},
		{Seq: 21, FromID: "S", ToID: "L", Kind: "ask", Body: "which branch?", CreatedAt: ago(2 * time.Hour)}, // an ask is no answer to #20
		{Seq: 22, FromID: "L", ToID: "S", ReplyTo: 21, Body: "main", CreatedAt: ago(time.Hour)},
		{Seq: 23, FromID: "L", ToID: "S", Kind: "ask", Body: "and now?", CreatedAt: ago(5 * time.Minute)},
		{Seq: 30, FromID: "L", ToID: "R", Kind: "ask", Body: "is chrome logged in?", CreatedAt: ago(2 * time.Hour)},
		{Seq: 31, FromID: "L", ToID: "R", Kind: "ask", Body: "still no login, pause?", CreatedAt: ago(90 * time.Minute)},
		{Seq: 32, FromID: "R", ToID: "L", ReplyTo: 31, Body: "pause; logging in now", CreatedAt: ago(80 * time.Minute)},
	}
	got := map[string]bool{}
	for _, f := range Run(Input{Dir: t.TempDir(), Now: now, Teams: []core.TeamState{team}, Mail: map[string][]core.MailRow{"T": mail}}) {
		got[f.Kind+" "+f.Who+" "+strings.Join(f.Evidence, ",")] = true
		if f.Kind == "task_lost" && !strings.Contains(f.Detail, "never delivered") {
			t.Fatalf("lost task: %q; want it to say the task was never delivered", f.Detail)
		}
	}
	if len(got) != 2 || !got["task_lost lost #10"] || !got["ask_unanswered sup #20"] {
		t.Fatalf("findings %v; want the lost task #10 and the unanswered ask #20 only", got)
	}
}
