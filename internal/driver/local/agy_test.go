package local

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/sting8k/piggery/internal/core"
)

const agyFixtures = "../../../testdata/fixtures/agy-1.6.1/"

// agyLine is one line of an ACP capture: dir "out" what piggery's side wrote, "in" what agy wrote.
type agyLine struct {
	Dir string          `json:"dir"`
	Msg json.RawMessage `json:"msg"`
}

func agyCapture(t testing.TB, name string) []agyLine {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(os.Getenv("PGDRV_FIXTURES"), name))
	if os.Getenv("PGDRV_FIXTURES") == "" {
		b, err = os.ReadFile(filepath.Join(agyFixtures, name))
	}
	if err != nil {
		t.Fatal(err)
	}
	var out []agyLine
	for _, l := range strings.Split(strings.TrimSpace(string(b)), "\n") {
		var a agyLine
		if err := json.Unmarshal([]byte(l), &a); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		out = append(out, a)
	}
	return out
}

// agyAnswerOf is the captured answer to request id (agy's own JSON).
func agyAnswerOf(t testing.TB, lines []agyLine, id int) map[string]any {
	for _, l := range lines {
		var m map[string]any
		json.Unmarshal(l.Msg, &m)
		if l.Dir == "in" && m["method"] == nil && m["id"] == float64(id) {
			return m
		}
	}
	t.Fatalf("no captured answer to %d", id)
	return nil
}

// TestAgyHelperProcess is the fake `agy acp` (not a test). initialize, session/new and set_model
// answer as captured (acp-model), set_config_option and the prompts too (acp-queue-cancel); a
// prompt that says "hold" runs until the next prompt (which answers it end_turn and runs on, as
// agy does) or a session/cancel (cancelled); any other prompt ends at once. argv and every stdin
// line are reported as probe records.
func TestAgyHelperProcess(t *testing.T) {
	if os.Getenv("PGDRV_AGY") == "" {
		return
	}
	model, queue := agyCapture(t, "acp-model.jsonl"), agyCapture(t, "acp-queue-cancel.jsonl")
	emit := func(v any) {
		b, _ := json.Marshal(v)
		fmt.Println(string(b))
	}
	answer := func(m map[string]any, id any) {
		m["id"] = id
		emit(m)
	}
	emit(map[string]any{"type": "probe_env", "args": os.Args, "id": os.Getenv("PIGGERY_ID")})
	in := bufio.NewScanner(os.Stdin)
	in.Buffer(nil, 1<<20)
	var held any // the id of the prompt whose turn runs
	for in.Scan() {
		emit(map[string]any{"type": "probe_in", "line": in.Text()})
		var msg struct {
			ID     any    `json:"id"`
			Method string `json:"method"`
			Params struct {
				SessionID string `json:"sessionId"`
				ModelID   string `json:"modelId"`
				Prompt    []struct{ Text string }
			} `json:"params"`
		}
		json.Unmarshal(in.Bytes(), &msg)
		switch msg.Method {
		case "initialize":
			answer(agyAnswerOf(t, model, 1), msg.ID)
		case "session/new":
			answer(agyAnswerOf(t, model, 2), msg.ID)
		case "session/resume":
			m := agyAnswerOf(t, model, 2)
			m["result"].(map[string]any)["sessionId"] = msg.Params.SessionID
			answer(m, msg.ID)
		case "session/set_model":
			if msg.Params.ModelID == "no-such-model" {
				answer(agyAnswerOf(t, model, 3), msg.ID)
			} else {
				answer(agyAnswerOf(t, model, 4), msg.ID)
			}
		case "session/set_config_option":
			answer(agyAnswerOf(t, queue, 4), msg.ID)
		case "session/prompt":
			if held != nil { // the new prompt joins the turn: the earlier one is answered at once
				answer(agyAnswerOf(t, queue, 6), held)
				held = msg.ID
				continue
			}
			if strings.Contains(msg.Params.Prompt[0].Text, "hold") {
				held = msg.ID
				continue
			}
			emit(map[string]any{"jsonrpc": "2.0", "method": "session/update", "params": map[string]any{"sessionId": msg.Params.SessionID,
				"update": map[string]any{"sessionUpdate": "agent_message_chunk", "content": map[string]string{"type": "text", "text": "done"}}}})
			answer(agyAnswerOf(t, queue, 8), msg.ID)
		case "session/cancel":
			if held != nil {
				answer(agyAnswerOf(t, queue, 7), held)
				held = nil
			}
		}
	}
	os.Exit(0)
}

func newAgyDriver(t *testing.T, opts Options) (*Driver, string) {
	skipOnWindows(t, "fakes a program with a sh script")
	t.Helper()
	dir := t.TempDir()
	wrapper := filepath.Join(dir, "agy")
	script := fmt.Sprintf("#!/bin/sh\nexec %q -test.run='^TestAgyHelperProcess$' -- \"$@\"\n", os.Args[0])
	if err := os.WriteFile(wrapper, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(AgyProfile{Cmd: wrapper})
	os.MkdirAll(filepath.Dir(AgyProfilePath(dir)), 0o700)
	if err := os.WriteFile(AgyProfilePath(dir), b, 0o600); err != nil {
		t.Fatal(err)
	}
	abs, _ := filepath.Abs(agyFixtures)
	t.Setenv("PGDRV_AGY", "1")
	t.Setenv("PGDRV_FIXTURES", abs)
	return NewAgy(dir, "/opt/piggery", opts), dir
}

// A spawn runs `agy acp` without permission prompts, opens a session in the worker's cwd with the
// role card and the channel note appended to agy's system prompt and piggery's MCP server under a
// name of its own (the tool prefix it gets with it), and sets the model and thinking level; it
// sends no prompt. Each batch is one session/prompt: a batch
// whose prompt agy answers end_turn only because a later one joined the turn ends with that later
// one, so an abort cancels both and neither is acked; the next completes. A respawn resumes the
// session with the same server.
func TestAgyStartDeliverAbort(t *testing.T) {
	ended := make(chan string, 8)
	d, dir := newAgyDriver(t, Options{OnDelivery: func(pid, run string, batch int64, outcome string) {
		ended <- fmt.Sprintf("%d %s", batch, outcome)
	}})
	ctx := context.Background()
	spec := core.Spec{ParticipantID: "p1", RunID: "r1", Token: "tok", Cwd: dir, Model: "gemini-helium-low",
		Thinking: "low", RoleCard: "You are w1."}
	proc, err := d.Start(ctx, spec)
	if err != nil {
		t.Fatal(err)
	}
	if proc.HarnessRef != "9bfdb02b-2833-44b3-9929-3b6cecdb5752" {
		t.Fatalf("harness ref %q; want the captured session id", proc.HarnessRef)
	}
	env, _ := waitRecord(t, d, "p1", "probe_env")
	var args []string
	for _, a := range env["args"].([]any) {
		args = append(args, a.(string))
	}
	if args = args[slices.Index(args, "--")+1:]; !slices.Equal(args, []string{"acp", "--dangerously-skip-permissions"}) {
		t.Fatalf("args %q", args)
	}
	ms, in := methodsIn(t, d, "p1")
	if !slices.Equal(ms, []string{"initialize", "session/new", "session/set_model", "session/set_config_option"}) {
		t.Fatalf("stdin methods %v; want no prompt before core delivers", ms)
	}
	params := in[1]["params"].(map[string]any)
	card := params["_meta"].(map[string]any)["antigravity"].(map[string]any)["systemPrompt"].(map[string]any)["append"].(string)
	srv, _ := json.Marshal(params["mcpServers"])
	if params["cwd"] != dir || !strings.HasPrefix(card, "You are w1.") || !strings.Contains(card, "mcp_piggery_worker_inbox") ||
		string(srv) != `[{"args":["mcp"],"command":"/opt/piggery","env":[{"name":"PIGGERY_TOOL_PREFIX","value":"mcp_piggery_worker_"}],"name":"piggery_worker"}]` {
		t.Fatalf("session/new %v", params)
	}
	if p := in[2]["params"].(map[string]any); p["modelId"] != "gemini-helium-low" {
		t.Fatalf("set_model %v", p)
	}
	if p := in[3]["params"].(map[string]any); p["configId"] != "thought_level" || p["value"] != "low" {
		t.Fatalf("set_config_option %v", p)
	}

	if err := d.Deliver("p1", core.Delivery{RunID: "r1", Batch: 1, Text: "[piggery] hold on"}); err != nil {
		t.Fatal(err)
	}
	if err := d.Deliver("p1", core.Delivery{RunID: "r1", Batch: 2, Text: "[piggery] more"}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the second prompt", func() bool { ms, _ := methodsIn(t, d, "p1"); return len(ms) == 6 })
	time.Sleep(100 * time.Millisecond) // batch 1's early end_turn has been read by now
	select {
	case e := <-ended:
		t.Fatalf("%s: a batch ended while its turn runs", e)
	default:
	}
	if err := d.Abort("p1"); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"1 cancelled", "2 cancelled"} {
		if got := <-ended; got != want {
			t.Fatalf("ended %q; want %q", got, want)
		}
	}
	if err := d.Deliver("p1", core.Delivery{RunID: "r1", Batch: 3, Text: "[piggery] quick"}); err != nil {
		t.Fatal(err)
	}
	if got := <-ended; got != "3 completed" {
		t.Fatalf("ended %q; want 3 completed", got)
	}
	if ms, in = methodsIn(t, d, "p1"); ms[6] != "session/cancel" || in[6]["params"].(map[string]any)["sessionId"] != proc.HarnessRef {
		t.Fatalf("stdin %v", in)
	}
	recs, _ := d.Tail("p1", 0)
	var lines []string
	for _, r := range recs {
		lines = append(lines, string(r))
	}
	all := strings.Join(lines, "\n")
	if !strings.Contains(all, `"text":"[piggery] hold on"`) || !strings.Contains(all, `"text":"done"`) ||
		strings.Count(all, `"type":"agent_end"`) != 2 {
		t.Fatalf("tail has not the mail, the answer and one agent_end per turn:\n%s", all)
	}

	if got, err := d.Models(ctx, "p1"); err != nil || len(got) != 8 || got[0] != "gemini-helium-high" {
		t.Fatalf("models = %v, %v", got, err)
	}
	if err := d.SetModel(ctx, "p1", "no-such-model"); err == nil || !strings.Contains(err.Error(), "Unknown model ID") {
		t.Fatalf("set model: %v; want agy's refusal", err)
	}
	d.Stop(ctx, "p1")

	spec.RunID, spec.Resume, spec.HarnessRef, spec.Model, spec.Thinking = "r2", true, "s-9", "", ""
	if proc, err = d.Start(ctx, spec); err != nil || proc.HarnessRef != "s-9" {
		t.Fatalf("resume: %v %v", proc.HarnessRef, err)
	}
	ms, in = methodsIn(t, d, "p1")
	if p := in[1]["params"].(map[string]any); ms[1] != "session/resume" || p["sessionId"] != "s-9" || len(p["mcpServers"].([]any)) != 1 {
		t.Fatalf("respawn stdin %v %v", ms, in[1])
	}
	d.Stop(ctx, "p1")
}

// Replayed captures: one batch per prompt as piggery sent them. The first prompt completes; the
// one agy answered end_turn when the next joined its turn ends with that next one, which the
// cancel ended (acp-queue-cancel); the last completes. The standard records show the agent's
// text with the context of its model call, the tools with their arguments and results, one
// turn_end per model call and one agent_end per turn; a permission prompt is refused.
func TestAgyStandardRecords(t *testing.T) {
	count := func(std []map[string]any, typ string) int {
		n := 0
		for _, m := range std {
			if m["type"] == typ {
				n++
			}
		}
		return n
	}
	// replay also gives, for each batch end, how many tools had ended by then.
	replay := func(name string) (ended []string, std []map[string]any, replies []string, toolsBefore []int) {
		w := &worker{}
		run := &agyRun{tools: map[string]string{}}
		c := &agyCodec{state: map[*worker]*agyRun{w: run}}
		batch := int64(0)
		for _, l := range agyCapture(t, name) {
			var m map[string]any
			json.Unmarshal(l.Msg, &m)
			if l.Dir == "out" && m["method"] == "session/prompt" {
				batch++
				run.prompts = append(run.prompts, agyPrompt{id: fmt.Sprint(m["id"]), batches: []int64{batch}})
			}
			if l.Dir != "in" || m == nil {
				continue
			}
			r := c.record(w, l.Msg)
			for _, s := range r.std {
				var v map[string]any
				json.Unmarshal(s, &v)
				std = append(std, v)
			}
			for _, e := range r.ended {
				ended = append(ended, fmt.Sprintf("%d %s", e.Batch, e.Outcome))
				toolsBefore = append(toolsBefore, count(std, "tool_execution_end"))
			}
			if r.reply != nil {
				replies = append(replies, string(r.reply))
			}
		}
		return ended, std, replies, toolsBefore
	}
	find := func(std []map[string]any, f func(m map[string]any) bool) map[string]any {
		for _, m := range std {
			if f(m) {
				return m
			}
		}
		return nil
	}
	msg := func(m map[string]any) map[string]any { r, _ := m["message"].(map[string]any); return r }

	ended, std, replies, _ := replay("acp-queue-cancel.jsonl")
	if !slices.Equal(ended, []string{"1 completed", "2 cancelled", "3 cancelled", "4 completed"}) {
		t.Fatalf("ended %v", ended)
	}
	if count(std, "agent_end") != 3 {
		t.Fatalf("agent_end %d; want 3 turns", count(std, "agent_end"))
	}
	if a := find(std, func(m map[string]any) bool { return msg(m)["usage"] != nil }); a == nil ||
		!strings.Contains(string(must(json.Marshal(msg(a)["content"]))), "PINEAPPLE-42") ||
		msg(a)["usage"].(map[string]any)["totalTokens"] != float64(11601) {
		t.Fatalf("first model call %v; want its text and context", a)
	}
	if s := find(std, func(m map[string]any) bool { return m["type"] == "tool_execution_start" }); s == nil ||
		s["toolName"] != "run_command" || s["args"].(map[string]any)["CommandLine"] != "sleep 20" || s["args"].(map[string]any)["toolSummary"] != nil {
		t.Fatalf("tool start %v", s)
	}
	if e := find(std, func(m map[string]any) bool { return m["type"] == "tool_execution_end" }); e == nil || e["isError"] != true ||
		!strings.Contains(string(must(json.Marshal(e["result"]))), "canceled") {
		t.Fatalf("cancelled tool end %v", e)
	}
	if len(replies) != 1 || !strings.Contains(replies[0], `"optionId":"deny"`) {
		t.Fatalf("permission replies %v; want the reject option", replies)
	}

	ended, std, _, _ = replay("acp-background.jsonl")
	if !slices.Equal(ended, []string{"1 completed"}) || count(std, "turn_end") != 3 || count(std, "agent_end") != 1 {
		t.Fatalf("ended %v, turn_end %d, agent_end %d; want one turn of 3 model calls (it waits for its background command)",
			ended, count(std, "turn_end"), count(std, "agent_end"))
	}
	if e := find(std, func(m map[string]any) bool { return m["type"] == "tool_execution_end" }); e == nil || e["isError"] != false ||
		!strings.Contains(string(must(json.Marshal(e["result"]))), "BGDONE") {
		t.Fatalf("background command end %v", e)
	}

	// A turn waits for the background command it started (10 minutes in acp-background-long) and
	// for a timer (acp-schedule); mail that comes meanwhile is read at once, and both batches end
	// when the command does, not when agy answers the first prompt (acp-background-mail).
	ended, std, _, toolsBefore := replay("acp-background-mail.jsonl")
	if !slices.Equal(ended, []string{"1 completed", "2 completed"}) || !slices.Equal(toolsBefore, []int{1, 1}) ||
		count(std, "agent_end") != 1 {
		t.Fatalf("ended %v after %v tool ends, agent_end %d; want both batches with the background command's end, one turn",
			ended, toolsBefore, count(std, "agent_end"))
	}
	answer := slices.IndexFunc(std, func(m map[string]any) bool {
		return strings.Contains(string(must(json.Marshal(msg(m)["content"]))), "PROMPT2")
	})
	if answer < 0 || count(std[:answer], "tool_execution_end") != 0 {
		t.Fatalf("the second mail's answer at %d; want it before the background command ends", answer)
	}
}
