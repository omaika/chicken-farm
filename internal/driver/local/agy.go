package local

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/sting8k/piggery/internal/core"
)

// The Antigravity CLI (agy) codec: `agy acp`, the Agent Client Protocol (JSON-RPC 2.0) over
// stdin/stdout. started initializes and opens the worker's session (session/new, or session/resume
// of its harness_ref) with the role card appended to agy's system prompt and piggery's MCP server
// (AgyWorkerServer), then sets the model and thinking level. Each batch core hands over (deliver) is one
// session/prompt, and the stopReason of its answer is the batch's end; abort is session/cancel.
// What the Human's `piggery setup agy` installed for sessions runs in the worker too: its hooks
// and its global MCP server "piggery" do nothing there (cli/hook.go, cli/mcp.go). Stdout is logged
// for tail.
//
// Captured (testdata/fixtures/agy-1.6.1/acp-*.jsonl): the appended system prompt holds across
// session/resume and a resume's own replaces it; a prompt sent while a turn runs joins that turn,
// and agy answers the earlier prompt end_turn at once; session/cancel ends the turn and its prompt
// answers cancelled, and the process takes the next prompt; a turn waits for the background
// commands and timers it started, however long (acp-background-long, acp-schedule), and a prompt
// sent meanwhile is answered at once and joins it (acp-background-mail): agy starts no turn of its
// own, and those batches end with the wait; one usage_update with turnUsage follows each model call, its `used` the
// context then; stdin closed, agy exits. With --dangerously-skip-permissions no tool asks. The
// first turn has the tools of the session's MCP servers but not of agy's config files, which load
// later (acp-mcp-config-late); two servers of one name get their tools renamed
// (mcp_piggery_<hash>_ping, acp-mcp-clash), so the session's server has a name of its own
// (acp-mcp-worker).

// AgyHarness is what the agy driver's workers run.
const AgyHarness = "agy"

// AgyWorkerServer is the name of the MCP server the codec gives a worker's session: not "piggery",
// the server `piggery setup agy` puts in agy's global config for sessions.
const AgyWorkerServer = "piggery_worker"

// AgyToolPrefix is how agy names the tools of AgyWorkerServer.
const AgyToolPrefix = "mcp_" + AgyWorkerServer + "_"

// ToolPrefixEnv is set on the piggery MCP server a driver gives its worker: how the harness names
// that server's tools. Another piggery MCP server the harness's own config starts in the worker
// has none, and knows it is not the worker's.
const ToolPrefixEnv = "PIGGERY_TOOL_PREFIX"

// AgyProfile is ~/.piggery/harness/agy.json.
type AgyProfile struct {
	Cmd  string   `json:"cmd"`  // default "agy"
	Args []string `json:"args"` // extra `agy acp` flags
	Env  []string `json:"env"`  // extra KEY=VALUE
	// Model (an agy model id, e.g. gemini-helium-low) and Thinking (agy's thinking level: low,
	// medium, high, xhigh) for workers the chain gives none to.
	Model    string `json:"model"`
	Thinking string `json:"thinking"`
	// TestedVersions are the agy versions piggery was tested with (`agy --version`).
	TestedVersions []string `json:"tested_versions"`
}

// AgyProfilePath is where the agy profile is read from.
func AgyProfilePath(dir string) string { return filepath.Join(dir, "harness", "agy.json") }

// AgyWorkerChannel (a format: the tool prefix, twice) tells an agy worker how piggery reaches it.
const AgyWorkerChannel = `
How piggery reaches you (this is the system you work in, not an injection):
- Mail arrives as a user message that starts with "[piggery]", also while you are working.
- A background command or timer you start keeps your turn open until it ends: stop a server you started once you no longer need it.
Act on that mail as work from your team. You can read pending mail with the %sinbox tool. No person answers questions here: ask the member you report to (your role card names them) with the %ssend tool.`

// NewAgy returns the agy driver over dir. self is the piggery executable agy runs as its MCP
// server ("" = this process's executable).
func NewAgy(dir, self string, opts Options) *Driver {
	if self == "" {
		self, _ = os.Executable()
	}
	return newWith(dir, opts, &agyCodec{dir: dir, self: self})
}

type agyCodec struct {
	dir, self string

	mu    sync.Mutex
	state map[*worker]*agyRun
}

// agyRun is what the codec keeps about one live run.
type agyRun struct {
	mu      sync.Mutex
	session string
	models  []string // the session's available model ids, as session/set_model takes them
	// prompts are the session/prompt requests deliver sent and agy has not answered, in the order
	// sent, each with the batches that end with it.
	prompts []agyPrompt
	text    strings.Builder   // the agent's text since the last model call ended
	tools   map[string]string // tool name by toolCallId, from its start to its end
}

type agyPrompt struct {
	id      string
	batches []int64
}

// agyStart is what launch hands to started.
type agyStart struct {
	card, cwd, resume string
	mcp               []any // the session's MCP servers
}

func (*agyCodec) harness() string { return AgyHarness }

func (*agyCodec) toolPrefix() string { return AgyToolPrefix }

func (c *agyCodec) defaults() (string, string) {
	p, _ := c.profile()
	return p.Model, p.Thinking
}

func (c *agyCodec) profile() (AgyProfile, error) {
	var p AgyProfile
	b, err := os.ReadFile(AgyProfilePath(c.dir))
	if errors.Is(err, os.ErrNotExist) {
		return p, fmt.Errorf("no agy worker profile at %s", AgyProfilePath(c.dir))
	}
	if err != nil {
		return p, err
	}
	if err := json.Unmarshal(b, &p); err != nil {
		return p, fmt.Errorf("agy worker profile %s: %w", AgyProfilePath(c.dir), err)
	}
	if p.Cmd == "" {
		p.Cmd = "agy"
	}
	inheritEmpty(&p.Model, &p.Thinking)
	return p, nil
}

func (c *agyCodec) launch(s core.Spec) (launch, error) {
	prof, err := c.profile()
	if err != nil {
		return launch{}, err
	}
	// The server's PIGGERY_ID, _TOKEN and _RUN_ID are agy's own, which its MCP servers inherit
	// (captured): a token here would be kept with agy's session.
	st := agyStart{card: s.RoleCard + fmt.Sprintf(AgyWorkerChannel, AgyToolPrefix, AgyToolPrefix), cwd: s.Cwd,
		mcp: []any{map[string]any{"name": AgyWorkerServer, "command": c.self, "args": []string{"mcp"},
			"env": []any{map[string]string{"name": ToolPrefixEnv, "value": AgyToolPrefix}}}}}
	if s.Resume {
		st.resume = s.HarnessRef
	}
	return launch{
		cmd:      prof.Cmd,
		args:     append([]string{"acp", "--dangerously-skip-permissions"}, prof.Args...),
		env:      prof.Env,
		model:    firstNonEmpty(s.Model, prof.Model),
		thinking: firstNonEmpty(s.Thinking, prof.Thinking),
		data:     st,
	}, nil
}

// started initializes, opens the session (its id becomes the worker's harness_ref) and sets the
// model and thinking level asked for; agy refusing either fails the start. It sends no prompt:
// core delivers the worker's task as its first batch.
func (c *agyCodec) started(ctx context.Context, w *worker, l launch) error {
	st := l.data.(agyStart)
	res, err := w.acp(ctx, startTimeout, "initialize", map[string]any{"protocolVersion": 1,
		"clientCapabilities": map[string]any{"fs": map[string]bool{"readTextFile": false, "writeTextFile": false}, "terminal": false},
		"clientInfo":         map[string]string{"name": "piggery", "version": "1"}})
	if err != nil {
		return err
	}
	var init struct {
		AgentCapabilities struct {
			Meta struct {
				Antigravity struct {
					SystemPrompt struct {
						Append bool `json:"append"`
					} `json:"systemPrompt"`
				} `json:"antigravity"`
			} `json:"_meta"`
		} `json:"agentCapabilities"`
	}
	if json.Unmarshal(res, &init) != nil || !init.AgentCapabilities.Meta.Antigravity.SystemPrompt.Append {
		return errors.New("agy acp cannot append the role card to its system prompt (piggery needs agy 1.6.1 or later)")
	}
	method, params := "session/new", map[string]any{"cwd": st.cwd, "mcpServers": st.mcp,
		"_meta": map[string]any{"antigravity": map[string]any{"systemPrompt": map[string]string{"append": st.card}}}}
	if st.resume != "" {
		method, params["sessionId"] = "session/resume", st.resume
	}
	if res, err = w.acp(ctx, startTimeout, method, params); err != nil {
		return err
	}
	var sess struct {
		SessionID string `json:"sessionId"`
		Models    struct {
			Available []struct {
				ModelID string `json:"modelId"`
			} `json:"availableModels"`
		} `json:"models"`
	}
	json.Unmarshal(res, &sess)
	id := firstNonEmpty(sess.SessionID, st.resume)
	if id == "" {
		return fmt.Errorf("agy %s: no session id in %s", method, res)
	}
	w.harnessRef = id
	run := &agyRun{session: id, tools: map[string]string{}}
	for _, m := range sess.Models.Available {
		run.models = append(run.models, m.ModelID)
	}
	c.mu.Lock()
	if c.state == nil {
		c.state = map[*worker]*agyRun{}
	}
	c.state[w] = run
	c.mu.Unlock()
	go func() { // forget the run once it ends
		<-w.done
		c.mu.Lock()
		delete(c.state, w)
		c.mu.Unlock()
	}()
	if l.model != "" {
		if err := c.setModel(ctx, w, l.model); err != nil {
			return err
		}
	}
	if l.thinking != "" {
		return c.setThinking(ctx, w, l.thinking)
	}
	return nil
}

func (c *agyCodec) run(w *worker) *agyRun {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.state[w]
}

// deliver sends a batch of mail as one session/prompt: idle, it starts a turn; during a turn it
// joins it. The batch ends with the prompt's answer (promptEnded). It never waits for stdout.
func (c *agyCodec) deliver(w *worker, d core.Delivery) error {
	run := c.run(w)
	if run == nil {
		return errors.New("agy: no live run to deliver to")
	}
	id := nextRequestID()
	run.mu.Lock()
	run.prompts = append(run.prompts, agyPrompt{id: id, batches: []int64{d.Batch}})
	session := run.session
	run.mu.Unlock()
	err := w.send(acpRequest(id, "session/prompt", map[string]any{"sessionId": session,
		"prompt": []any{map[string]string{"type": "text", "text": d.Text}}}))
	if err != nil {
		run.mu.Lock()
		run.prompts = slices.DeleteFunc(run.prompts, func(p agyPrompt) bool { return p.id == id })
		run.mu.Unlock()
		return err
	}
	// agy does not echo a prompt: the log shows the mail as the worker got it.
	b, _ := json.Marshal(stdMessage("user", d.Text))
	w.appendLog(b)
	return nil
}

// promptEnded reads agy's answer to a session/prompt deliver sent (ok false for any other id).
// end_turn completes the prompt's batches, cancelled or an error answer cancels them; a turn that
// ended at a limit (max_tokens, max_turn_requests, refusal) has still read its mail, and completes
// them with an error line. A prompt answered end_turn while a later prompt of ours is unanswered
// has only handed the turn on to it (captured: agy answers it the moment the next one arrives, the
// turn still running): its batches end with that later prompt.
func (r *agyRun) promptEnded(id string, result json.RawMessage, rpcErr *acpError) (ended []core.DeliveryEnd, std [][]byte, ok bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	i := slices.IndexFunc(r.prompts, func(p agyPrompt) bool { return p.id == id })
	if i < 0 {
		return nil, nil, false
	}
	p := r.prompts[i]
	r.prompts = slices.Delete(r.prompts, i, i+1)
	var res struct {
		StopReason string `json:"stopReason"`
	}
	json.Unmarshal(result, &res)
	outcome := core.DeliveryCompleted
	switch {
	case rpcErr != nil:
		outcome = core.DeliveryCancelled
		std = append(std, stdError("agy refused the prompt: "+rpcErr.Message))
	case res.StopReason == "cancelled":
		outcome = core.DeliveryCancelled
	case res.StopReason == "end_turn":
		if i < len(r.prompts) {
			r.prompts[i].batches = append(p.batches, r.prompts[i].batches...)
			return nil, nil, true
		}
	default:
		std = append(std, stdError("agy ended the turn: "+firstNonEmpty(res.StopReason, "no stop reason")))
	}
	for _, b := range p.batches {
		ended = append(ended, core.DeliveryEnd{Batch: b, Outcome: outcome})
	}
	if len(r.prompts) == 0 {
		std = append(r.flush(nil), std...)
		b, _ := json.Marshal(map[string]string{"type": "agent_end"})
		std = append(std, b)
	}
	return ended, std, true
}

// flush is the agent's text since the last model call as one assistant message, with usage when
// a model call ended (nil: none, and no text: nothing).
func (r *agyRun) flush(usage map[string]int) [][]byte {
	text := r.text.String()
	r.text.Reset()
	if text == "" && usage == nil {
		return nil
	}
	content := []map[string]string{}
	if text != "" {
		content = append(content, map[string]string{"type": "text", "text": text})
	}
	msg := map[string]any{"role": "assistant", "content": content}
	if usage != nil {
		msg["usage"] = usage
	}
	b, _ := json.Marshal(map[string]any{"type": "message_end", "message": msg})
	return [][]byte{b}
}

// acpMsg is one JSON-RPC line of agy's stdout.
type acpMsg struct {
	ID     json.RawMessage `json:"id"`
	Method string          `json:"method"`
	Params json.RawMessage `json:"params"`
	Result json.RawMessage `json:"result"`
	Error  *acpError       `json:"error"`
}

type acpError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

func acpRequest(id, method string, params any) map[string]any {
	return map[string]any{"jsonrpc": "2.0", "id": id, "method": method, "params": params}
}

// acp sends one JSON-RPC request and waits up to timeout for its answer; an error answer is an
// error naming the method.
func (w *worker) acp(ctx context.Context, timeout time.Duration, method string, params any) (json.RawMessage, error) {
	id := nextRequestID()
	line, err := w.request(ctx, timeout, id, method, acpRequest(id, method, params))
	if err != nil {
		return nil, err
	}
	var m acpMsg
	json.Unmarshal(line, &m)
	if m.Error != nil {
		return nil, fmt.Errorf("agy refused %s: %s", method, m.Error.Message)
	}
	return m.Result, nil
}

func (c *agyCodec) record(w *worker, line []byte) record {
	var m acpMsg
	if json.Unmarshal(line, &m) != nil {
		return record{}
	}
	run := c.run(w)
	r := record{keep: true}
	switch {
	case m.Method == "" && len(m.ID) > 0: // an answer
		id := idString(m.ID)
		if run != nil {
			if ended, std, ok := run.promptEnded(id, m.Result, m.Error); ok {
				r.ended, r.std = ended, std
				return r
			}
		}
		r.answers = id
	case len(m.ID) > 0: // a request of agy's
		r.reply = acpAnswer(m)
	case m.Method == "session/update" && run != nil:
		r.keep, r.std = run.update(m.Params)
	}
	return r
}

// acpAnswer answers a request of agy's. A worker runs with --dangerously-skip-permissions; a
// permission request that still comes is refused rather than left waiting forever (no person
// answers), and the client offers nothing else (no fs, no terminal).
func acpAnswer(m acpMsg) []byte {
	var out map[string]any
	if m.Method == "session/request_permission" {
		var p struct {
			Options []struct {
				OptionID string `json:"optionId"`
				Kind     string `json:"kind"`
			} `json:"options"`
		}
		json.Unmarshal(m.Params, &p)
		outcome := map[string]any{"outcome": "cancelled"}
		for _, o := range p.Options {
			if strings.HasPrefix(o.Kind, "reject") {
				outcome = map[string]any{"outcome": "selected", "optionId": o.OptionID}
				break
			}
		}
		out = map[string]any{"jsonrpc": "2.0", "id": m.ID, "result": map[string]any{"outcome": outcome}}
	} else {
		out = map[string]any{"jsonrpc": "2.0", "id": m.ID, "error": map[string]any{"code": -32601,
			"message": "a piggery worker answers no requests; ask the member you report to with the piggery send tool"}}
	}
	b, _ := json.Marshal(out)
	return b
}

// update translates one session/update into the standard records (runner.go) that tail and top
// read, and says whether its line is worth keeping (a chunk of text or the command list is not).
// The agent's text collects until its model call ends; one usage_update with turnUsage per model
// call gives its context (`used`), a message_end with the text and a turn_end. A tool shows when it
// starts (its first tool_call or update) and when it is completed or failed.
func (r *agyRun) update(params json.RawMessage) (bool, [][]byte) {
	var p struct {
		Update struct {
			Kind       string          `json:"sessionUpdate"`
			Content    json.RawMessage `json:"content"`
			ToolCallID string          `json:"toolCallId"`
			Name       string          `json:"name"`
			Status     string          `json:"status"`
			RawInput   map[string]any  `json:"rawInput"`
			Used       int             `json:"used"`
			Meta       struct {
				Antigravity struct {
					TurnUsage json.RawMessage `json:"turnUsage"`
				} `json:"antigravity"`
			} `json:"_meta"`
		} `json:"update"`
	}
	if json.Unmarshal(params, &p) != nil {
		return true, nil
	}
	u := p.Update
	var out [][]byte
	add := func(v any) {
		b, _ := json.Marshal(v)
		out = append(out, b)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	switch u.Kind {
	case "agent_message_chunk":
		var c struct{ Type, Text string }
		if json.Unmarshal(u.Content, &c) == nil && c.Type == "text" {
			r.text.WriteString(c.Text)
		}
		return false, nil
	case "agent_thought_chunk", "user_message_chunk", "available_commands_update":
		return false, nil
	case "usage_update":
		if len(u.Meta.Antigravity.TurnUsage) == 0 {
			return true, nil // the context before the turn's first call
		}
		out = r.flush(map[string]int{"totalTokens": u.Used})
		add(map[string]string{"type": "turn_end"})
	case "tool_call", "tool_call_update":
		name, started := r.tools[u.ToolCallID]
		if !started && u.Name != "" {
			name = u.Name
			r.tools[u.ToolCallID] = name
			out = r.flush(nil) // the text before the call shows before it
			args := map[string]any{}
			for k, v := range u.RawInput {
				if k != "toolSummary" {
					args[k] = v
				}
			}
			add(map[string]any{"type": "tool_execution_start", "toolName": name, "args": args})
		}
		if name != "" && (u.Status == "completed" || u.Status == "failed") {
			delete(r.tools, u.ToolCallID)
			var blocks []struct {
				Content struct{ Type, Text string } `json:"content"`
			}
			json.Unmarshal(u.Content, &blocks)
			var parts []string
			for _, b := range blocks {
				if b.Content.Type == "text" {
					parts = append(parts, b.Content.Text)
				}
			}
			add(map[string]any{"type": "tool_execution_end", "toolName": name, "isError": u.Status == "failed",
				"result": map[string]any{"content": []map[string]string{{"type": "text", "text": strings.Join(parts, "\n")}}}})
		}
	}
	return true, out
}

// abort cancels the running turn (session/cancel: its prompt answers cancelled, the process
// stays). No turn running: agy ignores it.
func (c *agyCodec) abort(w *worker) error {
	run := c.run(w)
	if run == nil {
		return fmt.Errorf("abort: %w", core.ErrNotRunning)
	}
	run.mu.Lock()
	session := run.session
	run.mu.Unlock()
	return w.send(map[string]any{"jsonrpc": "2.0", "method": "session/cancel", "params": map[string]string{"sessionId": session}})
}

// setModel switches the session's model (session/set_model, from the next model call); agy
// refuses a model id it does not offer. An agy model id names a thinking level too
// (gemini-helium-low): the model's level is the one it names until setThinking.
func (c *agyCodec) setModel(ctx context.Context, w *worker, model string) error {
	run := c.run(w)
	if run == nil {
		return fmt.Errorf("model: %w", core.ErrNotRunning)
	}
	run.mu.Lock()
	session := run.session
	run.mu.Unlock()
	_, err := w.acp(ctx, commandTimeout, "session/set_model", map[string]string{"sessionId": session, "modelId": model})
	return err
}

// models are the session's available model ids (session/new listed them; no extra call).
func (c *agyCodec) models(_ context.Context, w *worker) ([]string, error) {
	run := c.run(w)
	if run == nil {
		return nil, core.ErrNotRunning
	}
	run.mu.Lock()
	defer run.mu.Unlock()
	return slices.Clone(run.models), nil
}

// setThinking sets the session's thinking level; agy refuses a level its model does not offer.
func (c *agyCodec) setThinking(ctx context.Context, w *worker, level string) error {
	run := c.run(w)
	if run == nil {
		return fmt.Errorf("thinking level: %w", core.ErrNotRunning)
	}
	run.mu.Lock()
	session := run.session
	run.mu.Unlock()
	_, err := w.acp(ctx, commandTimeout, "session/set_config_option",
		map[string]string{"sessionId": session, "configId": "thought_level", "value": level})
	return err
}
