// Package audit checks what the farm recorded (the daemon's state and mail, run logs and session
// transcripts) for known ways a team goes wrong. It calls no model and changes nothing.
package audit

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/sting8k/piggery/internal/core"
	"github.com/sting8k/piggery/internal/driver/local"
	"github.com/sting8k/piggery/manifests"
)

// A problem is something to fix; info is a pattern worth a look.

const (
	LevelProblem = "problem"
	LevelInfo    = "info"
	// askWait is how long an ask may wait for its answer before it counts as left hanging.
	askWait = 30 * time.Minute
)

type Finding struct {
	Level    string   `json:"level"`
	Kind     string   `json:"kind"`
	Team     string   `json:"team"`
	TeamID   string   `json:"team_id,omitempty"`
	Who      string   `json:"who,omitempty"` // the member it is about
	Role     string   `json:"role,omitempty"`
	Skill    string   `json:"skill,omitempty"`
	Detail   string   `json:"detail"`
	Evidence []string `json:"evidence,omitempty"` // #N of mail, files read
}

// Input is what the checks read.
type Input struct {
	Dir   string // the piggery dir: skills library, run logs
	Now   time.Time
	Teams []core.TeamState
	Mail  map[string][]core.MailRow // by team id, any order
}

// Run runs every check on in.
func Run(in Input) []Finding {
	return append(Problems(in), skillUnread(in.Dir, in.Teams)...)
}

// Problems runs only the checks that find problems (what the daemon tells teams). It does not
// count skill reads, which scans every member's run logs and transcript for an info finding.
func Problems(in Input) []Finding {
	var out []Finding
	for _, t := range in.Teams {
		out = append(out, cardChecks(t)...)
		out = append(out, mailChecks(t, in.Mail[t.ID], in.Now)...)
	}
	return append(out, skillMissing(in.Dir, in.Teams)...)
}

// cardByText are the harnesses whose session gets its role card only as text in the conversation
// (the MCP server's instructions, a tool answer, a hook); a worker's is in its system prompt, and
// pi, omp, dsh and opencode put it there on every turn.
var cardByText = map[string]bool{"claude": true, "codex": true, "agy": true}

// cardChecks: a session in the team whose card comes as text (cardByText) and whose transcript
// never had it.
func cardChecks(t core.TeamState) []Finding {
	var out []Finding
	for _, m := range t.Members {
		if m.Headless || m.State == "gone" || !cardByText[m.Harness] || m.Transcript == nil {
			continue
		}
		mark := core.CardMark(m.Role, t.Name)
		quoted, _ := json.Marshal(mark)
		has, err := fileHas(m.Transcript.Path, []byte(mark), quoted[1:len(quoted)-1])
		if err != nil || has {
			continue
		}
		out = append(out, Finding{Level: LevelProblem, Kind: "card_missing", Team: t.Name, TeamID: t.ID, Who: m.Name, Role: m.Role,
			Detail:   "its transcript never had its role card: it works without its role's instructions and skills; resume or restart the session",
			Evidence: []string{m.Transcript.Path}})
	}
	return out
}

// fileHas reports whether the file at path holds any of subs, read in blocks (transcripts run to
// hundreds of MB).
func fileHas(path string, subs ...[]byte) (bool, error) {
	f, err := os.Open(path)
	if err != nil {
		return false, err
	}
	defer f.Close()
	keep := 0
	for _, s := range subs {
		keep = max(keep, len(s))
	}
	buf := make([]byte, 0, 1<<20+keep)
	chunk := make([]byte, 1<<20)
	for {
		n, err := f.Read(chunk)
		buf = append(buf, chunk[:n]...)
		for _, s := range subs {
			if bytes.Contains(buf, s) {
				return true, nil
			}
		}
		if len(buf) > keep { // keep a tail so a match across two blocks is seen
			buf = append(buf[:0], buf[len(buf)-keep:]...)
		}
		if err == io.EOF {
			return false, nil
		}
		if err != nil {
			return false, err
		}
	}
}

// mailChecks: a member gone with its latest task open, and an ask left hanging.
func mailChecks(t core.TeamState, mail []core.MailRow, now time.Time) []Finding {
	mail = append([]core.MailRow(nil), mail...)
	sort.Slice(mail, func(i, j int) bool { return mail[i].Seq < mail[j].Seq })
	names := map[string]core.MemberState{}
	for _, m := range t.Members {
		names[m.ID] = m
	}
	var out []Finding
	for _, m := range t.Members {
		if m.State != "gone" {
			continue
		}
		task := -1
		for i, r := range mail {
			if r.ToID == m.ID && r.Op == "assign" {
				task = i
			}
		}
		if task < 0 {
			continue
		}
		closed := false
		for _, r := range mail[task+1:] {
			if (r.ToID == m.ID && (r.Op == "accept" || r.Op == "drop")) || (r.FromID == m.ID && r.Kind == "handback") {
				closed = true
				break
			}
		}
		if !closed {
			how := "gone with its task open (no handback, accept or drop)"
			if mail[task].State == "pending" || mail[task].State == "held" {
				how = "gone, its task never delivered (" + mail[task].State + ")"
			}
			out = append(out, Finding{Level: LevelProblem, Kind: "task_lost", Team: t.Name, TeamID: t.ID, Who: m.Name, Role: m.Role,
				Detail:   fmt.Sprintf("%s: %q; resume it or give the task again", how, firstLine(mail[task].Body)),
				Evidence: []string{fmt.Sprintf("#%d", mail[task].Seq)}})
		}
	}
	bySeq := map[int64]core.MailRow{}
	for _, r := range mail {
		bySeq[r.Seq] = r
	}
	for i, r := range mail {
		if r.Kind != "ask" || now.Sub(time.UnixMilli(r.CreatedAt)) < askWait {
			continue
		}
		answered := false
		for _, x := range mail[i+1:] {
			// an answer: mail back with reply_to this ask or a later mail of the asker (the ask was
			// seen; a question asked again counts), or with none that is no question of its own
			if x.FromID == r.ToID && x.ToID == r.FromID &&
				(x.ReplyTo == 0 && x.Kind != "ask" || x.ReplyTo >= r.Seq && bySeq[x.ReplyTo].FromID == r.FromID) {
				answered = true
				break
			}
		}
		if answered {
			continue
		}
		to, from := names[r.ToID], names[r.FromID]
		out = append(out, Finding{Level: LevelProblem, Kind: "ask_unanswered", Team: t.Name, TeamID: t.ID, Who: firstNonEmpty(to.Name, r.To), Role: to.Role,
			Detail: fmt.Sprintf("has not answered %s's ask for %s: %q", firstNonEmpty(from.Name, r.From),
				now.Sub(time.UnixMilli(r.CreatedAt)).Round(time.Minute), firstLine(r.Body)),
			Evidence: []string{fmt.Sprintf("#%d", r.Seq)}})
	}
	return out
}

// skillMissing: a skill a role lists that has no SKILL.md, once per team and role.
func skillMissing(dir string, teams []core.TeamState) []Finding {
	var out []Finding
	told := map[string]bool{}
	for _, t := range teams {
		for _, m := range t.Members {
			if m.Skills == nil {
				continue
			}
			for _, s := range *m.Skills {
				if k := t.Name + "/" + m.Role + "/" + s; !told[k] && !skillInstalled(dir, s) {
					told[k] = true
					out = append(out, Finding{Level: LevelProblem, Kind: "skill_missing", Team: t.Name, TeamID: t.ID, Role: m.Role, Skill: s,
						Detail: fmt.Sprintf("role %s lists skill %s, which has no SKILL.md in %s", m.Role, s, manifests.SkillsDir(dir))})
				}
			}
		}
	}
	return out
}

// skillUnread: an installed skill a role lists that no member of that role ever read (info),
// counted by role over every team.
func skillUnread(dir string, teams []core.TeamState) []Finding {
	type roleUse struct {
		members int
		teams   map[string]bool
		listed  map[string]bool
		used    map[string]int
	}
	byRole := map[string]*roleUse{}
	for _, t := range teams {
		for _, m := range t.Members {
			if m.Skills == nil || len(*m.Skills) == 0 {
				continue
			}
			u := byRole[m.Role]
			if u == nil {
				u = &roleUse{teams: map[string]bool{}, listed: map[string]bool{}, used: map[string]int{}}
				byRole[m.Role] = u
			}
			u.members++
			u.teams[t.Name] = true
			for _, s := range *m.Skills {
				u.listed[s] = true
			}
			for s, n := range skillUses(memberFiles(dir, m), *m.Skills) {
				u.used[s] += n
			}
		}
	}
	roles := make([]string, 0, len(byRole))
	for r := range byRole {
		roles = append(roles, r)
	}
	sort.Strings(roles)
	var out []Finding
	for _, r := range roles {
		u := byRole[r]
		var skills []string
		for s := range u.listed {
			skills = append(skills, s)
		}
		sort.Strings(skills)
		for _, s := range skills {
			if u.used[s] > 0 || !skillInstalled(dir, s) { // a missing one is a problem of its own
				continue
			}
			out = append(out, Finding{Level: LevelInfo, Kind: "skill_unread", Role: r, Skill: s,
				Detail: fmt.Sprintf("no %s read skill %s (%d members in %d teams): it may not fit the work, or the card does not reach them",
					r, s, u.members, len(u.teams))})
		}
	}
	return out
}

func skillInstalled(dir, name string) bool {
	if _, _, ok := manifests.FindSkill(dir, "", name); ok {
		return true
	}
	own, _ := filepath.Glob(filepath.Join(manifests.Dir(dir), "*", "skills", name, manifests.SkillFile))
	return len(own) > 0
}

// memberFiles are the files that record m's tool calls: its run logs, and its session transcript.
func memberFiles(dir string, m core.MemberState) []string {
	files, _ := filepath.Glob(filepath.Join(filepath.Dir(local.LogPath(dir, m.ID, "run")), "*.jsonl"))
	if m.Transcript != nil && m.Transcript.Path != "" {
		files = append(files, m.Transcript.Path)
	}
	return files
}

// skillUses counts, per skill of names, the tool calls in files that read it: one whose input
// names a path in the skill's directory, or a harness's own skill tool called with its name. Text
// that only mentions the path (the role card) is not a use.
func skillUses(files, names []string) map[string]int {
	out := map[string]int{}
	for _, p := range files {
		f, err := os.Open(p)
		if err != nil {
			continue
		}
		r := bufio.NewReaderSize(f, 1<<16)
		for {
			line, err := r.ReadBytes('\n')
			if bytes.Contains(line, []byte("skill")) {
				for _, call := range toolCalls(line) {
					for _, n := range names {
						// call holds the input as JSON: a Windows path's backslashes are escaped there.
						if strings.Contains(call, "/skills/"+n+"/") || strings.Contains(call, `\\skills\\`+n+`\\`) ||
							strings.HasPrefix(call, "Skill ") && strings.Contains(call, `"`+n+`"`) {
							out[n]++
						}
					}
				}
			}
			if err != nil {
				break
			}
		}
		f.Close()
	}
	return out
}

// toolCalls are the tool calls in one record, each as "<tool name> <input JSON>": a run log's
// tool_execution_start (args), a Claude tool_use (input), a pi toolCall (arguments), an agy step's
// tool_calls (args), wherever they sit in the record.
func toolCalls(line []byte) []string {
	var v any
	if json.Unmarshal(line, &v) != nil {
		return nil
	}
	var out []string
	var walk func(any)
	walk = func(x any) {
		switch o := x.(type) {
		case map[string]any:
			typ, _ := o["type"].(string)
			var in any
			var name string
			switch typ {
			case "tool_execution_start":
				in, name = o["args"], str(o["toolName"])
			case "tool_use":
				in, name = o["input"], str(o["name"])
			case "toolCall":
				in, name = o["arguments"], str(o["name"])
			}
			if in != nil {
				b, _ := json.Marshal(in)
				out = append(out, name+" "+string(b))
			}
			if calls, ok := o["tool_calls"].([]any); ok {
				for _, c := range calls {
					if c, ok := c.(map[string]any); ok && c["args"] != nil {
						b, _ := json.Marshal(c["args"])
						out = append(out, str(c["name"])+" "+string(b))
					}
				}
			}
			for _, y := range o {
				walk(y)
			}
		case []any:
			for _, y := range o {
				walk(y)
			}
		}
	}
	walk(v)
	return out
}

func str(x any) string { s, _ := x.(string); return s }

// Key names a finding for its notice: the same finding is told once.
func (f Finding) Key() string {
	return strings.Join([]string{f.Kind, f.TeamID, f.Who, f.Role, f.Skill, strings.Join(f.Evidence, " ")}, "|")
}

// Collect gathers the input for teams: each one's mail, page by page through mail (the operator's
// mail verb, newest first).
func Collect(dir string, now time.Time, teams []core.TeamState,
	mail func(core.MailArgs) (core.MailResult, error)) (Input, error) {
	in := Input{Dir: dir, Now: now, Teams: teams, Mail: map[string][]core.MailRow{}}
	for _, t := range teams {
		for before := int64(0); ; {
			r, err := mail(core.MailArgs{Team: t.ID, Before: before, Limit: 200})
			if err != nil {
				return in, err
			}
			in.Mail[t.ID] = append(in.Mail[t.ID], r.Messages...)
			if !r.More || len(r.Messages) == 0 {
				break
			}
			before = r.Messages[len(r.Messages)-1].Seq
		}
	}
	return in, nil
}

// firstLine is s's first non-empty line, at most 120 runes.
func firstLine(s string) string {
	for _, l := range strings.Split(s, "\n") {
		if l = strings.TrimSpace(l); l != "" {
			if r := []rune(l); len(r) > 120 {
				return string(r[:119]) + "…"
			}
			return l
		}
	}
	return ""
}

func firstNonEmpty(s ...string) string {
	for _, x := range s {
		if x != "" {
			return x
		}
	}
	return ""
}
