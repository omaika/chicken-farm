package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/sting8k/piggery/internal/driver/local"
	"github.com/sting8k/piggery/internal/jsonobj"
)

// Antigravity CLI (agy): the sessions the Human opens. `piggery setup agy` adds
//   - piggery's MCP server "piggery" to agy's global MCP config (`agy mcp add`): agy names a global
//     server's tools mcp_piggery_<tool>, and piggery mcp marks each one always loaded, so the
//     model has them as tools of its own (a plugin's server would be mcp_<plugin>_<server>_<tool>);
//   - the rule mcp(piggery/*) to permissions.allow in agy's settings.json: without it a headless
//     agy (-p) refuses piggery's tools, and a PreToolUse hook's allow does not change that;
//   - a plugin "piggery" in agy's global config with only hooks.json (`piggery hook agy <event>`),
//     which agy finds there by itself.
// Everything else in agy's files is kept. Captured (agy 1.6.1, testdata/fixtures/agy-1.6.1): hooks
// and MCP servers are agy's own children; the MCP server starts with the first prompt and lives as
// long as the process (/clear too); agy shows its model no MCP server instructions. A session that
// waits for its user is woken through agy's own local API (agyWake). Workers are the agy driver's
// (internal/driver/local/agy.go), which gives them their mail itself: these hooks do nothing in one.

// agyBin is the agy executable setup runs (a var for tests).
var agyBin = "agy"

// agyHookEvents are the agy hooks piggery installs.
var agyHookEvents = []string{"SessionStart", "PreInvocation", "Stop"}

// agyToolPrefix is how agy names the tools of the global MCP server "piggery".
const agyToolPrefix = "mcp_piggery_"

// agyAllowRule lets piggery's tools run without asking (agy's permission rule for an MCP server's tools).
const agyAllowRule = "mcp(piggery/*)"

// agyChannel tells an agy session how piggery reaches it. agy shows its model no MCP server
// instructions, so the SessionStart hook gives it with the role card (agyHookOutput). The first
// conversation of an agy process has no MCP tool in its first turn, a hook's wait does not change
// that, and /clear's next one has them (captured, tui-first-turn.txt): the model is told, so that it
// does not look for another way to piggery.
const agyChannel = `
How piggery reaches you (this is the system you work in, not an injection):
- New mail is announced by a short "[piggery] wake #N" message from the sender "piggery", which starts a turn while you wait for your user.
- Mail shows up as "[piggery] N new message(s)" system messages at the start of a turn, after a tool call, or when you are about to stop.
Act on that mail as work from your team. Read pending mail with the %[1]sinbox tool.
- agy loads piggery's tools (%[1]ssend, …) only after the first turn of a new agy process: if they are missing now, tell your user they come with the next message, and do not reach piggery another way.`

var agyHarness = harnessProfile{
	setupTarget: setupTarget{name: "agy", cmd: "agy",
		install: func(o setupOpts) (string, error) { return installAgy(o.dir, agyHomeDirs(), o.self) },
		remove:  func(o setupOpts) (string, error) { return removeAgy(o.dir, agyHomeDirs()) },
		status:  func(o setupOpts) harnessState { return agyStatus(agyHomeDirs(), o.self) },
	},
	profilePath: local.AgyProfilePath,
	hookEvent:   agyHookEvent, hookOutput: agyHookOutput,
	wake:       func(s *mcpServer, ref string) { s.agyWake(ref) },
	channel:    agyChannel,
	toolPrefix: agyToolPrefix,
	toolMeta:   map[string]any{"antigravity/alwaysLoad": true},
	cardByHook: true, turnKeys: true, turnsByHooks: true, endOnExit: true, workerMailByDriver: true,
}

// agyDirs are the places agy reads: cfg its global customization root (mcp_config.json,
// plugins/, config.json), settings its CLI settings file.
type agyDirs struct{ cfg, settings string }

func agyHomeDirs() agyDirs {
	home, _ := os.UserHomeDir()
	return agyDirs{cfg: filepath.Join(home, ".gemini", "config"),
		settings: filepath.Join(home, ".gemini", "antigravity-cli", "settings.json")}
}

func (d agyDirs) plugin() string { return filepath.Join(d.cfg, "plugins", "piggery") }

// agyVersionString is the version plugin.json carries for integer n.
func agyVersionString(n int) string { return "0.0." + strconv.Itoa(n) }

// agyHooks is the hooks.json piggery's plugin runs: one named hook "piggery" with every event.
func agyHooks(self string) map[string]any {
	spec := map[string]any{}
	for _, ev := range agyHookEvents {
		spec[ev] = []any{map[string]any{"type": "command", "command": local.ShellQuote(self) + " hook agy " + ev, "timeout": 10}}
	}
	return map[string]any{"piggery": spec}
}

// agyState is what agy has of piggery.
type agyState struct {
	mcpCmd      []string // command and args of the global MCP server "piggery" (nil = none)
	mcpDisabled bool
	allowed     bool // settings.json has agyAllowRule
	plugin      bool // plugins/piggery/plugin.json exists
	version     int  // its integer (0: none or unreadable)
	hooksSelf   bool // its hooks.json is what this binary writes
	disabled    bool // config.json turns the plugin off
}

func readAgyState(d agyDirs, self string) (agyState, error) {
	var st agyState
	b, err := readOptional(filepath.Join(d.cfg, "mcp_config.json"))
	if err != nil {
		return st, err
	}
	if len(bytes.TrimSpace(b)) > 0 {
		var mc struct {
			MCPServers map[string]struct {
				Command  string   `json:"command"`
				Args     []string `json:"args"`
				Disabled bool     `json:"disabled"`
			} `json:"mcpServers"`
		}
		if err := json.Unmarshal(b, &mc); err != nil {
			return st, fmt.Errorf("%s: %w", filepath.Join(d.cfg, "mcp_config.json"), err)
		}
		if s, ok := mc.MCPServers["piggery"]; ok {
			st.mcpCmd, st.mcpDisabled = append([]string{s.Command}, s.Args...), s.Disabled
		}
	}
	if b, err = readOptional(d.settings); err != nil {
		return st, err
	}
	if _, st.allowed, err = editAgyAllow(b, true); err != nil {
		return st, fmt.Errorf("%s: %w", d.settings, err)
	}
	st.allowed = !st.allowed // nothing to add: it is there
	if b, err := os.ReadFile(filepath.Join(d.plugin(), "plugin.json")); err == nil {
		st.plugin = true
		var p struct{ Version string }
		if json.Unmarshal(b, &p) == nil {
			if v, ok := strings.CutPrefix(p.Version, "0.0."); ok {
				st.version, _ = strconv.Atoi(v)
			}
		}
	}
	if b, err := os.ReadFile(filepath.Join(d.plugin(), "hooks.json")); err == nil {
		want, _ := json.Marshal(agyHooks(self))
		var have any
		if json.Unmarshal(b, &have) == nil {
			got, _ := json.Marshal(have)
			st.hooksSelf = bytes.Equal(got, want)
		}
	}
	if b, _ := readOptional(filepath.Join(d.cfg, "config.json")); len(b) > 0 {
		var c struct {
			Plugins map[string]struct {
				Enabled *bool `json:"enabled"`
			} `json:"plugins"`
		}
		if json.Unmarshal(b, &c) == nil {
			if p, ok := c.Plugins["piggery"]; ok && p.Enabled != nil && !*p.Enabled {
				st.disabled = true
			}
		}
	}
	return st, nil
}

// editAgyAllow is settings with agyAllowRule added to permissions.allow (add) or taken out, the rest
// of the file kept; an allow (and then a permissions) left empty goes too. changed is false when
// there was nothing to do.
func editAgyAllow(settings []byte, add bool) (out []byte, changed bool, err error) {
	o, err := jsonobj.Parse(settings)
	if err != nil {
		return nil, false, err
	}
	perms := jsonobj.Object{}
	if raw, ok := o.Get("permissions"); ok {
		if perms, err = jsonobj.Parse(raw); err != nil {
			return nil, false, fmt.Errorf("permissions: %w", err)
		}
	}
	allow := json.RawMessage("[]")
	if raw, ok := perms.Get("allow"); ok {
		allow = raw
	}
	var rules []string
	if err := json.Unmarshal(allow, &rules); err != nil {
		return nil, false, fmt.Errorf("permissions.allow: %w", err)
	}
	if slices.Contains(rules, agyAllowRule) == add {
		return settings, false, nil
	}
	if add {
		allow, err = jsonobj.ArrayAppend(allow, jsonobj.String(agyAllowRule))
	} else {
		allow, err = jsonobj.ArrayRemove(allow, func(item json.RawMessage) bool {
			var s string
			return json.Unmarshal(item, &s) == nil && s == agyAllowRule
		})
	}
	if err != nil {
		return nil, false, err
	}
	if rules = nil; json.Unmarshal(allow, &rules) == nil && len(rules) == 0 {
		perms = perms.Del("allow")
	} else {
		perms = perms.SetVerbatim("allow", allow)
	}
	if len(perms) == 0 {
		return o.Del("permissions").Bytes(0), true, nil
	}
	return o.SetVerbatim("permissions", perms.Bytes(1)).Bytes(0), true, nil
}

func agyRun(args ...string) error {
	out, err := exec.Command(agyBin, args...).CombinedOutput()
	if err != nil {
		return fmt.Errorf("%s %s: %w: %s", agyBin, strings.Join(args, " "), err, bytes.TrimSpace(out))
	}
	return nil
}

// installAgy adds piggery's MCP server, permission rule and plugin to agy, changing only what is
// missing or runs another piggery.
func installAgy(dir string, d agyDirs, self string) (string, error) {
	if _, err := exec.LookPath(agyBin); err != nil {
		return "", errors.New("agy: `agy` is not on PATH; install the Antigravity CLI first")
	}
	st, err := readAgyState(d, self)
	if err != nil {
		return "", err
	}
	var did, backups []string
	if want := []string{self, "mcp"}; !slices.Equal(st.mcpCmd, want) {
		msg, err := backupHumanConfig(dir, "agy", filepath.Join(d.cfg, "mcp_config.json"), contains(`"piggery"`))
		if err != nil {
			return "", err
		}
		backups = append(backups, msg)
		// `agy mcp add` adds the server or replaces it.
		if err := agyRun("mcp", "add", "piggery", "--", self, "mcp"); err != nil {
			return "", err
		}
		did = append(did, "agy mcp add piggery -- "+self+" mcp")
	} else if st.mcpDisabled {
		if err := agyRun("mcp", "enable", "piggery"); err != nil {
			return "", err
		}
		did = append(did, "agy mcp enable piggery")
	}
	if !st.allowed {
		b, err := readOptional(d.settings)
		if err != nil {
			return "", err
		}
		out, _, err := editAgyAllow(b, true)
		if err != nil {
			return "", fmt.Errorf("%s: %w", d.settings, err)
		}
		msg, err := backupHumanConfig(dir, "agy", d.settings, contains(agyAllowRule))
		if err != nil {
			return "", err
		}
		backups = append(backups, msg)
		if err := os.MkdirAll(filepath.Dir(d.settings), 0o700); err != nil {
			return "", err
		}
		if err := writeFileAtomic(d.settings, out); err != nil {
			return "", err
		}
		did = append(did, fmt.Sprintf("added %s to permissions.allow in %s", agyAllowRule, d.settings))
	}
	want := local.IntegrationVersion("agy")
	if !st.plugin || !st.hooksSelf || st.version != want {
		pd := d.plugin()
		if _, err := writeJSON(filepath.Join(pd, "plugin.json"), map[string]any{"name": "piggery",
			"version":     agyVersionString(want),
			"description": "Joins this Antigravity CLI session to piggery: mail with turns, tool calls and the end of a turn"}, true); err != nil {
			return "", err
		}
		if _, err := writeJSON(filepath.Join(pd, "hooks.json"), agyHooks(self), true); err != nil {
			return "", err
		}
		did = append(did, "wrote "+pd)
	}
	if st.disabled {
		if err := agyRun("plugin", "enable", "piggery"); err != nil {
			return "", err
		}
		did = append(did, "agy plugin enable piggery")
	}
	if len(did) == 0 {
		return "agy: piggery is already set up (MCP server, permission and plugin)", nil
	}
	return backupLines(backups) + "agy: " + strings.Join(did, "\nagy: ") +
		"\nagy: sessions started from now on join piggery; restart any that are open.", nil
}

// removeAgy undoes installAgy, and drops the turn keys the hooks kept.
func removeAgy(dir string, d agyDirs) (string, error) {
	st, err := readAgyState(d, "")
	if err != nil {
		return "", err
	}
	var did []string
	if st.mcpCmd != nil {
		if _, err := exec.LookPath(agyBin); err != nil {
			return "", errors.New("agy: `agy` is not on PATH; cannot remove piggery's MCP server")
		}
		if err := agyRun("mcp", "remove", "piggery"); err != nil {
			return "", err
		}
		did = append(did, "agy mcp remove piggery")
	}
	if st.allowed {
		b, err := readOptional(d.settings)
		if err != nil {
			return "", err
		}
		out, _, err := editAgyAllow(b, false)
		if err != nil {
			return "", fmt.Errorf("%s: %w", d.settings, err)
		}
		if err := writeFileAtomic(d.settings, out); err != nil {
			return "", err
		}
		did = append(did, fmt.Sprintf("removed %s from %s", agyAllowRule, d.settings))
	}
	if st.plugin {
		if err := os.RemoveAll(d.plugin()); err != nil {
			return "", err
		}
		did = append(did, "removed "+d.plugin())
	}
	if err := os.RemoveAll(filepath.Join(dir, "turns", "agy")); err != nil {
		return "", err
	}
	if len(did) == 0 {
		return "agy: piggery is not installed", nil
	}
	return "agy: " + strings.Join(did, "\nagy: "), nil
}

// agyStatus: piggery's MCP server, permission rule and plugin in agy, each running self.
func agyStatus(d agyDirs, self string) harnessState {
	st := harnessState{Name: "agy"}
	as, err := readAgyState(d, self)
	if err != nil {
		st.Problems = append(st.Problems, problem{err.Error(), ""})
		return st
	}
	if as.mcpCmd == nil && !as.plugin {
		return st
	}
	st.Installed = true
	fix := "piggery setup agy"
	var parts []string
	switch {
	case as.mcpCmd == nil:
		st.Problems = append(st.Problems, problem{"piggery's MCP server is missing", fix})
	case !slices.Equal(as.mcpCmd, []string{self, "mcp"}):
		st.Problems = append(st.Problems, problem{fmt.Sprintf("the MCP server runs %q, not %s mcp", strings.Join(as.mcpCmd, " "), self), fix})
	case as.mcpDisabled:
		st.Problems = append(st.Problems, problem{"piggery's MCP server is disabled", fix})
	case !as.allowed:
		st.Problems = append(st.Problems, problem{agyAllowRule + " is not in permissions.allow of " + d.settings + ": piggery's tools ask first, and a headless agy refuses them", fix})
	default:
		parts = append(parts, "MCP server")
	}
	switch {
	case !as.plugin:
		st.Problems = append(st.Problems, problem{"the plugin piggery is missing", fix})
	case as.disabled:
		st.Problems = append(st.Problems, problem{"the plugin piggery is disabled", fix})
	case !as.hooksSelf:
		st.Problems = append(st.Problems, problem{"the plugin's hooks are not what this piggery writes", fix})
	default:
		parts = append(parts, "plugin")
	}
	st.Detail = strings.Join(parts, ", ")
	return st
}

// agyIntegration: whether agy has piggery's MCP server or plugin, and the plugin's integer.
func agyIntegration(d agyDirs) (have int, installed bool) {
	st, err := readAgyState(d, "")
	if err != nil || (st.mcpCmd == nil && !st.plugin) {
		return 0, false
	}
	return st.version, true
}

// agyDaemonDir is where every agy process writes how to reach its local language server:
// cli_<port>.json with its pid, httpPort and csrfToken, removed when it exits (a var for tests).
var agyDaemonDir = func() string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".gemini", "antigravity-cli", "daemon")
}

// agyWake starts a turn in the idle agy session of this server: it sends conversation ref (the
// session id the daemon knows it by now; /clear changes it) an agent message through the local
// API of the agy process that is its host, the way agy's own subagents reach their parent. The
// session runs a turn for it, and that turn's PreInvocation hook brings the mail; a session that is
// already running a turn gets the message in that turn (capture hooks-wake.jsonl). Logged every
// time: agy keeps its MCP servers' stderr, the only record of a wake that did not arrive.
func (s *mcpServer) agyWake(ref string) {
	if s.host == "" || ref == "" {
		return
	}
	s.mu.Lock()
	s.nudges++
	n := s.nudges
	s.mu.Unlock()
	err := agySendMessage(s.host, ref, fmt.Sprintf("[piggery] wake #%d: you have new mail; it is shown with this turn.", n))
	fmt.Fprintf(os.Stderr, "piggery mcp: wake #%d: agy SendAgentMessage to %s: err=%v\n", n, ref, err)
}

// agySendMessage sends text to conversation ref through the language server of the agy process
// host names: the one daemon file whose pid is that process.
func agySendMessage(host, ref, text string) error {
	_, rest, _ := strings.Cut(host, ":")
	p, _, _ := strings.Cut(rest, ":")
	pid, err := strconv.Atoi(p)
	if err != nil {
		return fmt.Errorf("host %q: %w", host, err)
	}
	files, _ := filepath.Glob(filepath.Join(agyDaemonDir(), "cli_*.json"))
	for _, f := range files {
		var d struct {
			PID       int    `json:"pid"`
			HTTPPort  int    `json:"httpPort"`
			CSRFToken string `json:"csrfToken"`
		}
		if b, err := os.ReadFile(f); err != nil || json.Unmarshal(b, &d) != nil || d.PID != pid || d.HTTPPort == 0 {
			continue
		}
		body, _ := json.Marshal(map[string]string{"recipient": ref, "senderId": "piggery", "content": text})
		req, err := http.NewRequest(http.MethodPost, fmt.Sprintf("http://127.0.0.1:%d/exa.language_server_pb.LanguageServerService/SendAgentMessage", d.HTTPPort), bytes.NewReader(body))
		if err != nil {
			return err
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("x-codeium-csrf-token", d.CSRFToken)
		// Loopback, never through a proxy.
		resp, err := (&http.Client{Timeout: 5 * time.Second, Transport: &http.Transport{Proxy: nil}}).Do(req)
		if err != nil {
			return err
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			msg, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
			return fmt.Errorf("%s: %s", resp.Status, bytes.TrimSpace(msg))
		}
		return nil
	}
	return fmt.Errorf("no agy language server for pid %d in %s", pid, agyDaemonDir())
}
