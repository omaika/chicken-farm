package cli

import (
	"encoding/json"
	"strings"
)

// Antigravity CLI's transcript (~/.gemini/antigravity-cli/brain/<conversation>/.system_generated/
// logs/transcript_full.jsonl, the hooks' transcriptPath; /clear starts another): one step per line,
// appended as each step ends (captures testdata/fixtures/agy-1.6.1/transcript*.jsonl). A
// PLANNER_RESPONSE is one model call, so a turn (one cancelled by Esc too, like a worker's
// turn_end), with its usage: input, cached input and output are the context now. The GENERIC steps
// after it are its tool calls' results, in order. SYSTEM_MESSAGE steps are text agy and hooks add
// (piggery's card and mail among them, subagents' messages, background task notices): not in the
// tail, like Claude's isMeta lines.

func init() {
	formats["agy"] = func() transcriptReader { return &agyReader{} }
}

type agyReader struct {
	pending []string // the tool calls of the latest model call not yet answered, oldest first
}

func (a *agyReader) read(rec []byte) record {
	var r struct {
		Type      string `json:"type"`
		Status    string `json:"status"`
		Content   string `json:"content"`
		Error     string `json:"error"`
		Input     *int   `json:"input_tokens"`
		CacheRead int    `json:"cache_read_tokens"`
		Output    int    `json:"output_tokens"`
		ToolCalls []struct {
			Name string                     `json:"name"`
			Args map[string]json.RawMessage `json:"args"`
		} `json:"tool_calls"`
	}
	var out record
	if json.Unmarshal(rec, &r) != nil {
		return out
	}
	switch r.Type {
	case "USER_INPUT":
		if t := agyUserText(r.Content); t != "" {
			out.line = "user: " + clip(t)
		}
	case "PLANNER_RESPONSE":
		out.turnEnd = true
		if r.Input != nil {
			out.ctx, out.hasCtx = *r.Input+r.CacheRead+r.Output, true
		}
		a.pending = a.pending[:0]
		for _, c := range r.ToolCalls {
			a.pending = append(a.pending, c.Name)
		}
		// A step has the reply's text or its tool calls (as captured); the text wins if both.
		switch {
		case strings.TrimSpace(r.Content) != "":
			out.line = "assistant: " + clip(r.Content)
		case len(r.ToolCalls) > 0:
			c := r.ToolCalls[0]
			out.line = strings.TrimSpace("> " + c.Name + " " + clip(agyToolArgs(c.Name, c.Args)))
		}
	case "GENERIC":
		name := ""
		if len(a.pending) > 0 {
			name, a.pending = a.pending[0], a.pending[1:]
		}
		status, body := strings.ToLower(r.Status), agyToolOutput(r.Content)
		switch r.Status {
		case "DONE":
			status = "ok"
		case "ERROR":
			status = "error"
			if r.Error != "" {
				body = r.Error
			}
		}
		out.line = "< " + prefixed(name, status) + ": " + clip(body)
	}
	return out
}

// agyUserText is what the user typed: the <USER_REQUEST> part of the step agy writes around it
// (metadata, settings changes), or all of it when there is none.
func agyUserText(content string) string {
	if _, rest, ok := strings.Cut(content, "<USER_REQUEST>"); ok {
		req, _, _ := strings.Cut(rest, "</USER_REQUEST>")
		return strings.TrimSpace(req)
	}
	return strings.TrimSpace(content)
}

// agyToolArgs is a tool call's arguments as a person reads them: a command line as it is, else
// toolArgs of the rest. toolSummary is agy's own note, added to every call.
func agyToolArgs(name string, args map[string]json.RawMessage) string {
	var cmd string
	if json.Unmarshal(args["CommandLine"], &cmd) == nil && cmd != "" {
		return cmd
	}
	delete(args, "toolSummary")
	b, _ := json.Marshal(args)
	return toolArgs(strings.ToLower(name), b)
}

// agyToolOutput is a tool result's text without the Created At / Completed At lines agy starts it with.
func agyToolOutput(content string) string {
	lines := strings.Split(content, "\n")
	for len(lines) > 0 && (strings.HasPrefix(lines[0], "Created At:") || strings.HasPrefix(lines[0], "Completed At:")) {
		lines = lines[1:]
	}
	return strings.Join(lines, "\n")
}
