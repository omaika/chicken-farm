package cli

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/sting8k/piggery/internal/core"
	"github.com/sting8k/piggery/internal/driver/local"
	"github.com/sting8k/piggery/internal/proto"
	"github.com/sting8k/piggery/internal/store"
)

type agyHookRec struct {
	Event   string          `json:"event"`
	Parents []string        `json:"parents"`
	Input   json.RawMessage `json:"input"`
}

func readAgyHooks(t *testing.T, name string) []agyHookRec {
	t.Helper()
	f, err := os.Open("../../testdata/fixtures/agy-1.6.1/" + name)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	var recs []agyHookRec
	sc := bufio.NewScanner(f)
	sc.Buffer(nil, 1<<20)
	for sc.Scan() {
		var r agyHookRec
		if err := json.Unmarshal(sc.Bytes(), &r); err != nil {
			t.Fatal(err)
		}
		recs = append(recs, r)
	}
	return recs
}

func agyInput(t *testing.T, r agyHookRec) claudeHookInput {
	t.Helper()
	var in claudeHookInput
	if err := json.Unmarshal(r.Input, &in); err != nil {
		t.Fatal(err)
	}
	in.normalize()
	return in
}

// The interactive agy path end to end over captured hooks of agy 1.6.1
// (testdata/fixtures/agy-1.6.1/hooks-session.jsonl), mapped by the real agyHookEvent and turn keys
// and applied to core as `piggery hook agy` does: SessionStart identifies the session and joins it by
// host, every other hook authenticates by host. piggery mcp identifies only after the first turn
// opened (agy starts it with the first prompt).
//   - one participant throughout, /clear included; the role card at each conversation's start.
//   - mail is given at a turn's start and acked by its Stop; a turn's key is kept between them.
//   - Esc leaves no hook: the turn that got mail stays open, the next one closes it unacked and gives
//     the mail again, and its Stop acks it.
func TestAgySessionHookContract(t *testing.T) {
	ctx := context.Background()
	recs := readAgyHooks(t, "hooks-session.jsonl")
	db, err := store.OpenMemory()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	e := core.New(db)
	cwd, keys := t.TempDir(), t.TempDir()
	other, err := e.JoinAuto(ctx, core.JoinAutoArgs{Cwd: cwd, Harness: "pi", Mode: "rpc", HarnessRef: "sender"})
	if err != nil {
		t.Fatal(err)
	}
	sender, _ := e.Authenticate(ctx, other.ID, other.Token)
	host := "agy:" + strings.TrimSuffix(recs[0].Parents[0], ":agy") + ":1"
	live := func() []string {
		var ids []string
		rows, _ := db.Query(`SELECT id FROM participants WHERE harness='agy' AND state<>'gone' AND left_at IS NULL`)
		defer rows.Close()
		for rows.Next() {
			var id string
			rows.Scan(&id)
			ids = append(ids, id)
		}
		return ids
	}
	pending := func(id string) int {
		var n int
		db.QueryRow(`SELECT COUNT(*) FROM messages WHERE to_id=? AND acked_at IS NULL`, id).Scan(&n)
		return n
	}
	h := agyHarness
	mcpIdentified := false
	hook := func(r agyHookRec) string {
		t.Helper()
		in := agyInput(t, r)
		a, ok := agyHookEvent(r.Event, in)
		if !ok {
			return ""
		}
		h.keyTurn(keys, in.SessionID, &a)
		if r.Event == "SessionStart" {
			if _, err := e.JoinAuto(ctx, core.JoinAutoArgs{Cwd: cwd, Harness: "agy", Mode: "interactive",
				HarnessRef: in.SessionID, Source: a.Source, Host: host}); err != nil {
				t.Fatalf("join: %v", err)
			}
		}
		c, err := e.AuthenticateHost(ctx, host)
		if err != nil {
			t.Fatalf("%s: %v", r.Event, err)
		}
		if r.Event == "SessionStart" {
			if _, err := e.Identify(ctx, c, sessionIdentify(h, in.SessionID, true)); err != nil {
				t.Fatal(err)
			}
		}
		res, err := e.HarnessEvent(ctx, c, a)
		if err != nil {
			t.Fatalf("%s: %v", r.Event, err)
		}
		h.forgetTurn(keys, in.SessionID, a, res)
		if a.Event == core.HarnessTurnStart && !mcpIdentified {
			mcpIdentified = true // piggery mcp, started with this prompt, identifies now
			if _, err := e.Identify(ctx, c, sessionIdentify(h, "", true)); err != nil {
				t.Fatal(err)
			}
		}
		return res.Text
	}

	var me string
	starts, escaped := 0, false
	for i, r := range recs {
		in := agyInput(t, r)
		if r.Event == "PreInvocation" && in.InvocationNum == 0 && i+1 < len(recs) && recs[i+1].Event == "SessionStart" {
			escaped = true // the last turn before /clear: Esc, no Stop
			mustSend(t, e, sender, me, "mail-two-KIWI")
		}
		txt := hook(r)
		switch {
		case r.Event == "SessionStart":
			starts++
			if ids := live(); len(ids) != 1 || (me != "" && ids[0] != me) {
				t.Fatalf("SessionStart %d: agy participants %v; want the one session throughout", starts, ids)
			}
			me = live()[0]
			if !strings.Contains(txt, "[piggery] you are in piggery:") {
				t.Fatalf("SessionStart %d: %q; want the role card", starts, txt)
			}
			if starts == 1 {
				mustSend(t, e, sender, me, "mail-one-APPLE")
			}
		case r.Event == "PreInvocation" && in.InvocationNum == 0 && starts == 1 && i == 1 && !strings.Contains(txt, "mail-one-APPLE"):
			t.Fatalf("first turn: %q; want the mail", txt)
		case r.Event == "PreInvocation" && in.InvocationNum == 0 && escaped && starts == 2 && !strings.Contains(txt, "mail-two-KIWI"):
			t.Fatalf("turn after Esc: %q; want the mail the escaped turn had", txt)
		case r.Event == "Stop" && pending(me) != 0:
			t.Fatalf("after Stop %d: %d unacked; want 0", i, pending(me))
		}
		if r.Event == "PreInvocation" && escaped && starts == 1 && pending(me) != 1 {
			t.Fatalf("escaped turn: %d unacked; want its mail kept", pending(me))
		}
	}
	if starts != 2 || !escaped || pending(me) != 0 {
		t.Fatalf("starts %d, escaped %v, unacked %d", starts, escaped, pending(me))
	}
}

// A subagent's hooks run in the session's process with a conversation of their own
// (testdata/fixtures/agy-1.6.1/hooks-subagent.jsonl): none of them is the session's event, and
// every hook of the session itself still is.
func TestAgySubagentHooksAreNotTheSession(t *testing.T) {
	var root, sub int
	for _, r := range readAgyHooks(t, "hooks-subagent.jsonl") {
		in := agyInput(t, r)
		_, ok := agyHookEvent(r.Event, in)
		mapped := r.Event == "SessionStart" || r.Event == "PreInvocation" || r.Event == "Stop"
		switch {
		case in.ConversationID != in.RootConversationID:
			sub++
			if ok {
				t.Fatalf("subagent %s mapped", r.Event)
			}
		case ok != mapped:
			t.Fatalf("session %s: mapped %v", r.Event, ok)
		default:
			root++
		}
	}
	if root == 0 || sub == 0 {
		t.Fatalf("capture has %d session and %d subagent hooks", root, sub)
	}
}

// agy shows its model no MCP server instructions, so a conversation's SessionStart gives how mail
// comes after the role card, also when no card is due (after /clear), with what to do when piggery's
// tools are not loaded yet (tui-first-turn.txt). A turn's other hooks give only their text.
func TestAgyHookOutput(t *testing.T) {
	steps := func(out any) []string {
		var o struct {
			InjectSteps []struct {
				SystemMessage struct {
					SystemMessage string `json:"systemMessage"`
				} `json:"systemMessage"`
			} `json:"injectSteps"`
		}
		b, _ := json.Marshal(out)
		json.Unmarshal(b, &o)
		var s []string
		for _, st := range o.InjectSteps {
			s = append(s, st.SystemMessage.SystemMessage)
		}
		return s
	}
	channel := func(s string) bool {
		return strings.HasPrefix(s, "How piggery reaches you") && strings.Contains(s, "mcp_piggery_inbox") &&
			strings.Contains(s, "mcp_piggery_send") && strings.Contains(s, "first turn") && !strings.Contains(s, "%!")
	}
	if s := steps(agyHookOutput("SessionStart", core.HarnessEventResult{Text: "You are fox."})); len(s) != 2 || s[0] != "You are fox." || !channel(s[1]) {
		t.Fatalf("SessionStart with the card: %q", s)
	}
	if s := steps(agyHookOutput("SessionStart", core.HarnessEventResult{})); len(s) != 1 || !channel(s[0]) {
		t.Fatalf("SessionStart without a card: %q", s)
	}
	if s := steps(agyHookOutput("PreInvocation", core.HarnessEventResult{Text: "[piggery] 1 new message"})); !slices.Equal(s, []string{"[piggery] 1 new message"}) {
		t.Fatalf("PreInvocation: %q", s)
	}
	if b, _ := json.Marshal(agyHookOutput("PreInvocation", core.HarnessEventResult{})); string(b) != "{}" {
		t.Fatalf("PreInvocation with nothing: %s", b)
	}
	if b, _ := json.Marshal(agyHookOutput("Stop", core.HarnessEventResult{Text: "m", Block: true})); string(b) != `{"decision":"continue","reason":"m"}` {
		t.Fatalf("Stop: %s", b)
	}
}

// agy runs the hooks of the Human's plugins in `agy acp` too (capture acp-hooks.jsonl), so piggery's
// run in an agy worker. Its driver gives it its mail: the hooks there tell the daemon nothing and
// give nothing, or a turn they opened would give the mail a second time.
func TestAgyWorkerHooksDoNothing(t *testing.T) {
	dir, err := os.MkdirTemp("", "pghook")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	d := startFakeDaemon(t, dir, func(string, json.RawMessage) any {
		return core.HarnessEventResult{Text: "[piggery] 1 new message", Block: true}
	})
	t.Setenv("PIGGERY_ID", "P")
	t.Setenv("PIGGERY_TOKEN", "T")
	var out strings.Builder
	e := &env{dir: dir, stdout: &out}
	f, err := os.ReadFile("../../testdata/fixtures/agy-1.6.1/acp-hooks.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	var hooks []string
	for _, l := range strings.Split(strings.TrimSpace(string(f)), "\n") {
		var r struct {
			Hook string          `json:"hook"`
			In   json.RawMessage `json:"in"`
		}
		json.Unmarshal([]byte(l), &r)
		hooks = append(hooks, r.Hook)
		e.runHook("agy", r.Hook, strings.NewReader(string(r.In)), io.Discard)
	}
	if !slices.Equal(hooks, []string{"SessionStart", "PreInvocation", "PreInvocation", "Stop"}) || len(d.calls) != 0 || out.Len() != 0 {
		t.Fatalf("hooks %v: %d daemon calls, output %q; want none", hooks, len(d.calls), out.String())
	}
}

// piggery mcp under agy: it leaves the card and the turns to the hooks, and when agy closes its
// stdin it reports the session's end (agy has no hook for it; it kills its MCP servers right after,
// capture mcp-exit.jsonl).
func TestMCPAgyReportsEnd(t *testing.T) {
	dir, err := os.MkdirTemp("", "pgmcpa")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	d := startFakeDaemon(t, dir, func(verb string, _ json.RawMessage) any {
		if verb == proto.VerbIdentify {
			return core.IdentifyResult{ParticipantID: "P", RunID: "R", Tools: []string{"send"}}
		}
		return map[string]any{}
	})
	old := sessionHost
	sessionHost = func(...string) string { return "agy:9:1" }
	t.Cleanup(func() { sessionHost = old })
	stdin := os.Stdin
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	os.Stdin = r
	t.Cleanup(func() { os.Stdin = stdin })
	done := make(chan error, 1)
	go func() { done <- (&env{dir: dir, stdout: io.Discard}).mcp(nil) }()
	calls := func() []proto.Request {
		d.mu.Lock()
		defer d.mu.Unlock()
		return slices.Clone(d.calls)
	}
	for deadline := time.Now().Add(5 * time.Second); !slices.ContainsFunc(calls(), func(c proto.Request) bool { return c.Verb == proto.VerbIdentify }); {
		if time.Now().After(deadline) {
			t.Fatal("never identified")
		}
		time.Sleep(20 * time.Millisecond)
	}
	w.Close()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	var ended bool
	for _, c := range calls() {
		switch c.Verb {
		case proto.VerbIdentify:
			var a core.IdentifyArgs
			json.Unmarshal(c.Args, &a)
			if a.HarnessRef != "" || a.Harness != "agy" || a.ToolPrefix != agyToolPrefix || !a.TurnsByHooks || !a.CardUnseen {
				t.Fatalf("identify %+v", a)
			}
		case proto.VerbHarnessEvent:
			var a core.HarnessEventArgs
			json.Unmarshal(c.Args, &a)
			ended = a.Event == core.HarnessSessionEnd && c.Auth != nil && c.Auth.Host == "agy:9:1"
		}
	}
	if !ended {
		t.Fatalf("no session end reported: %+v", calls())
	}
}

// In an agy worker, the "piggery" server of agy's global config (`piggery setup agy`, for sessions)
// starts too, late (capture acp-mcp-config-late.jsonl), next to the one the driver gave the worker:
// it lists no tools and never identifies. The driver's names its tools as the driver says (the
// prefix of its server's name) and tells the daemon that prefix.
func TestMCPAgyWorkerServers(t *testing.T) {
	dir, err := os.MkdirTemp("", "pgmcpw")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	d := startFakeDaemon(t, dir, func(verb string, _ json.RawMessage) any {
		if verb == proto.VerbIdentify {
			return core.IdentifyResult{ParticipantID: "P", RunID: "R", Tools: []string{"send"}}
		}
		return map[string]any{}
	})
	old := sessionHost
	sessionHost = func(...string) string { return "agy:9:1" }
	t.Cleanup(func() { sessionHost = old })
	t.Setenv("PIGGERY_ID", "P")
	t.Setenv("PIGGERY_TOKEN", "T")
	t.Setenv("PIGGERY_RUN_ID", "R")
	stdin := os.Stdin
	t.Cleanup(func() { os.Stdin = stdin })
	list := func() string { // the server's answer to tools/list, after initialize
		r, w, err := os.Pipe()
		if err != nil {
			t.Fatal(err)
		}
		os.Stdin = r
		var out strings.Builder
		w.WriteString(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}` + "\n" +
			`{"jsonrpc":"2.0","id":2,"method":"tools/list","params":{}}` + "\n")
		w.Close()
		if err := (&env{dir: dir, stdout: &out}).mcp(nil); err != nil {
			t.Fatal(err)
		}
		lines := strings.Split(strings.TrimSpace(out.String()), "\n")
		return lines[len(lines)-1]
	}

	t.Setenv(local.ToolPrefixEnv, "")
	if got := list(); !strings.Contains(got, `"tools":[]`) || len(d.calls) != 0 {
		t.Fatalf("agy's own server in a worker: tools/list %s, %d daemon calls; want no tools, no identify", got, len(d.calls))
	}

	t.Setenv(local.ToolPrefixEnv, local.AgyToolPrefix)
	if got := list(); !strings.Contains(got, `"name":"send"`) || !strings.Contains(got, "mcp_piggery_worker_") ||
		!strings.Contains(got, `"antigravity/alwaysLoad":true`) {
		t.Fatalf("the driver's server: tools/list %s", got)
	}
	var a core.IdentifyArgs
	json.Unmarshal(d.calls[0].Args, &a)
	if d.calls[0].Verb != proto.VerbIdentify || a.ToolPrefix != local.AgyToolPrefix || a.TurnsByHooks || a.RunID != "R" {
		t.Fatalf("identify %s %+v", d.calls[0].Verb, a)
	}
}

// An idle agy session is woken through the local API of its own agy process (found by the pid in
// its host, among every agy process's daemon file): an agent message to its conversation, with the
// process's CSRF token. agy runs a turn for it whose first hook is PreInvocation 0, so the mail goes
// with that turn (capture testdata/fixtures/agy-1.6.1/hooks-wake.jsonl).
func TestAgyWake(t *testing.T) {
	type got struct {
		path, token string
		body        map[string]string
	}
	calls := make(chan got, 2)
	ls := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var b map[string]string
		json.NewDecoder(r.Body).Decode(&b)
		calls <- got{r.URL.Path, r.Header.Get("x-codeium-csrf-token"), b}
		io.WriteString(w, "{}")
	}))
	defer ls.Close()
	_, port, _ := strings.Cut(strings.TrimPrefix(ls.URL, "http://"), ":")
	dir := t.TempDir()
	old := agyDaemonDir
	agyDaemonDir = func() string { return dir }
	t.Cleanup(func() { agyDaemonDir = old })
	for name, body := range map[string]string{
		"cli_1.json": `{"pid":77,"httpPort":1,"csrfToken":"another process's"}`,
		"cli_2.json": `{"pid":4242,"httpPort":` + port + `,"csrfToken":"tok"}`,
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	s := &mcpServer{host: "agy:4242:1", harness: "agy"}
	s.agyWake("conv-1")
	select {
	case c := <-calls:
		if c.path != "/exa.language_server_pb.LanguageServerService/SendAgentMessage" || c.token != "tok" ||
			c.body["recipient"] != "conv-1" || c.body["senderId"] != "piggery" || !strings.HasPrefix(c.body["content"], "[piggery] wake #1:") {
			t.Fatalf("wake sent %+v", c)
		}
	default:
		t.Fatal("no wake sent")
	}

	woke := false
	for _, r := range readAgyHooks(t, "hooks-wake.jsonl") {
		switch {
		case r.Event == "" && !woke:
			woke = true
		case woke && r.Event != "":
			in := agyInput(t, r)
			if a, ok := agyHookEvent(r.Event, in); !ok || a.Event != core.HarnessTurnStart {
				t.Fatalf("after a wake of an idle session: %s %d maps to %+v", r.Event, in.InvocationNum, a)
			}
			return
		}
	}
	t.Fatal("capture has no woken turn")
}
