package server

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/sting8k/piggery/internal/core"
	"github.com/sting8k/piggery/internal/driver/local"
)

// ConfigPath is the daemon's optional settings file.
func ConfigPath(dir string) string { return filepath.Join(dir, "config.yaml") }

// Settings are the daemon's settings. A duration of 0 means off.
type Settings struct {
	GCClosedAfter time.Duration // automatic gc of teams closed longer than this
	GCArchiveKeep time.Duration // gc archives are deleted after this
	AuditEvery    time.Duration // how often the daemon audits the open teams (auditNotices)
	Harness       string        // workers of no role or session harness; default pi
	UpdateCheck   bool          // the daily check for a newer release (a release build only)
	// Columns are the columns top and ps show after the name, in order, as written (the CLI
	// checks them: ColumnsOf). The CLI reads them on every run; the daemon does not use them.
	Columns []string
	// AllowedRoots are directories (absolute) outside a team's root where a worker may be spawned;
	// the team root and its git worktrees always are.
	AllowedRoots []string
	// RefusedCommands are commands a worker's shell must not start (local.Options.Refused).
	RefusedCommands []string
	// Prompts are the Human's shared prompt files by role (see PromptEntry), without the entries
	// that cannot work (CheckPrompts drops more at daemon start). Warnings say what was left out:
	// the daemon logs them; a mistake there never stops it.
	Prompts  []PromptEntry
	Warnings []string
	// Slots are the machine slots by name, each with its most places (slots.go).
	Slots map[string]int
	// LoadCPU (1-minute load average per core) and LoadMemory (share of RAM in use) are the limits
	// over which a slot gives no more than its first place; 0: not checked. LoadSettle is the least
	// time between two places given.
	LoadCPU, LoadMemory float64
	LoadSettle          time.Duration
}

// DisplayColumns are the columns top and ps can show after the name, in their default order. A
// column that does not apply to a row (role and ctx for a solo, cwd for a member) is skipped.
var DisplayColumns = []string{"role", "state", "harness", "model", "thinking", "ctx", "turns", "unacked", "age", "since", "cwd"}

// gcEvery is how often the daemon runs gc (and once at start, after reconcile).
const gcEvery = 24 * time.Hour

// defaultSettings are the settings with no config file, and the values setup writes.
func defaultSettings() Settings {
	return Settings{GCClosedAfter: 14 * 24 * time.Hour, GCArchiveKeep: 30 * 24 * time.Hour, AuditEvery: 30 * time.Minute, Harness: local.Harness, UpdateCheck: true,
		Columns: slices.Clone(DisplayColumns), AllowedRoots: []string{}, RefusedCommands: []string{"paseo"}, Prompts: []PromptEntry{}, Slots: map[string]int{},
		LoadCPU: 0.7, LoadMemory: 0.7, LoadSettle: 90 * time.Second}
}

// configFile is the settings file's keys (every key LoadSettings takes).
type configFile struct {
	Harness string `yaml:"harness"`
	GC      struct {
		ClosedAfter *string `yaml:"closed_after"`
		ArchiveKeep *string `yaml:"archive_keep"`
	} `yaml:"gc"`
	Audit struct {
		Every *string `yaml:"every"`
	} `yaml:"audit"`
	Display struct {
		Columns *[]string `yaml:"columns"`
	} `yaml:"display"`
	Spawn struct {
		AllowedRoots    *[]string `yaml:"allowed_roots"`
		RefusedCommands *[]string `yaml:"refused_commands"`
	} `yaml:"spawn"`
	Update struct {
		Check *bool `yaml:"check"`
	} `yaml:"update"`
	Prompts []PromptEntry  `yaml:"prompts"`
	Slots   map[string]int `yaml:"slots"`
	Load    struct {
		CPU    *string `yaml:"cpu"`
		Memory *string `yaml:"memory"`
		Settle *string `yaml:"settle"`
	} `yaml:"load"`
}

// LoadSettings reads ConfigPath(dir); a missing file gives the defaults. An unknown key or a
// value that is not a duration (`36h`, `14d`) or `off` is an error: the daemon does not start.
func LoadSettings(dir string) (Settings, error) {
	set := defaultSettings()
	b, err := os.ReadFile(ConfigPath(dir))
	if errors.Is(err, os.ErrNotExist) {
		return set, nil
	}
	if err != nil {
		return set, err
	}
	var raw configFile
	dec := yaml.NewDecoder(bytes.NewReader(b))
	dec.KnownFields(true)
	if err := dec.Decode(&raw); err != nil && !errors.Is(err, io.EOF) {
		return set, fmt.Errorf("%s: %w", ConfigPath(dir), err)
	}
	if raw.Harness != "" {
		if !slices.Contains(local.Harnesses(), raw.Harness) {
			return set, fmt.Errorf("%s: harness: %q: want one of %s", ConfigPath(dir), raw.Harness, strings.Join(local.Harnesses(), ", "))
		}
		set.Harness = raw.Harness
	}
	for _, f := range []struct {
		key string
		val *string
		dst *time.Duration
	}{{"gc.closed_after", raw.GC.ClosedAfter, &set.GCClosedAfter}, {"gc.archive_keep", raw.GC.ArchiveKeep, &set.GCArchiveKeep}} {
		if f.val == nil {
			continue
		}
		d, err := parseRetention(*f.val)
		if err != nil {
			return set, fmt.Errorf("%s: %s: %q: want a duration like 14d or 36h, or off", ConfigPath(dir), f.key, *f.val)
		}
		*f.dst = d
	}
	if v := raw.Audit.Every; v != nil {
		d, err := parseRetention(*v)
		if err != nil || (d != 0 && d < auditMin) {
			return set, fmt.Errorf("%s: audit.every: %q: want a duration of at least %s like 30m or 2h, or off", ConfigPath(dir), *v, formatRetention(auditMin))
		}
		set.AuditEvery = d
	}
	if roots := raw.Spawn.AllowedRoots; roots != nil {
		for _, r := range *roots {
			if !filepath.IsAbs(r) {
				return set, fmt.Errorf("%s: spawn.allowed_roots: %q: want an absolute path", ConfigPath(dir), r)
			}
		}
		set.AllowedRoots = *roots
	}
	if cmds := raw.Spawn.RefusedCommands; cmds != nil {
		for _, c := range *cmds {
			if c == "" || strings.ContainsAny(c, `/\ `) || strings.HasPrefix(c, ".") {
				return set, fmt.Errorf("%s: spawn.refused_commands: %q: want a command name", ConfigPath(dir), c)
			}
		}
		set.RefusedCommands = *cmds
	}
	if raw.Update.Check != nil {
		set.UpdateCheck = *raw.Update.Check
	}
	for name, n := range raw.Slots {
		if name == "" || strings.ContainsAny(name, " \t/\\") || strings.HasPrefix(name, "-") {
			return set, fmt.Errorf("%s: slots: %q: want a name without spaces or slashes", ConfigPath(dir), name)
		}
		if n < 1 {
			return set, fmt.Errorf("%s: slots.%s: %d: want how many at once, at least 1", ConfigPath(dir), name, n)
		}
		set.Slots[name] = n
	}
	for _, f := range []struct {
		key string
		val *string
		dst *float64
	}{{"load.cpu", raw.Load.CPU, &set.LoadCPU}, {"load.memory", raw.Load.Memory, &set.LoadMemory}} {
		if f.val == nil {
			continue
		}
		v, err := parseLimit(*f.val)
		if err != nil {
			return set, fmt.Errorf("%s: %s: %q: %v", ConfigPath(dir), f.key, *f.val, err)
		}
		*f.dst = v
	}
	if v := raw.Load.Settle; v != nil {
		d, err := parseRetention(*v)
		if err != nil {
			return set, fmt.Errorf("%s: load.settle: %q: want a duration like 90s or 2m, or off", ConfigPath(dir), *v)
		}
		set.LoadSettle = d
	}
	if raw.Prompts != nil {
		kept, warns := checkPromptShape(ConfigPath(dir), raw.Prompts)
		set.Prompts, set.Warnings = append([]PromptEntry{}, kept...), warns
	}
	if cols := raw.Display.Columns; cols != nil { // a display setting: never stops the daemon
		set.Columns = *cols
	}
	return set, nil
}

// ColumnsOf is the columns top and ps show: set.Columns, or the default ones with a warning
// (naming the valid columns) when it names a column that does not exist.
func ColumnsOf(set Settings, dir string) (cols []string, warning string) {
	for _, c := range set.Columns {
		if !slices.Contains(DisplayColumns, c) {
			return slices.Clone(DisplayColumns), fmt.Sprintf("%s: display.columns: %q is not a column (valid: %s); showing the default columns",
				ConfigPath(dir), c, strings.Join(DisplayColumns, ", "))
		}
	}
	return set.Columns, ""
}

// configKey is one key of the settings file as setup writes it: its default and a comment.
type configKey struct{ key, value, comment string }

// configKeys are the settings file's keys with their defaults, in the order setup writes them.
func configKeys() []configKey {
	d := defaultSettings()
	return []configKey{
		{"harness", d.Harness, "harness of a worker whose role and spawner name none: " + strings.Join(local.Harnesses(), ", ")},
		{"gc.closed_after", formatRetention(d.GCClosedAfter), "gc a team closed longer than this, with its run logs (14d, 36h, or off)"},
		{"gc.archive_keep", formatRetention(d.GCArchiveKeep), "delete gc archives older than this (30d, or off)"},
		{"audit.every", formatRetention(d.AuditEvery), "how often the daemon audits the open teams and tells each new problem as a notice (30m, 2h, or off: only `piggery audit` by hand)"},
		{"display.columns", "[" + strings.Join(d.Columns, ", ") + "]",
			"columns top and ps show, in order; remove one to hide it (name is always shown); read on every run, no restart"},
		{"spawn.allowed_roots", "[" + strings.Join(d.AllowedRoots, ", ") + "]",
			"absolute directories outside a team's root where a worker may be spawned with a cwd (the root and its repo's git worktrees always may)"},
		{"spawn.refused_commands", "[" + strings.Join(d.RefusedCommands, ", ") + "]",
			"commands a worker's shell must not start: each is a failing command first on its PATH, and a deny rule for a Claude worker (paseo: agents only piggery starts); a guard against mistakes, not a wall"},
		{"update.check", "true", "ask GitHub once a day whether a newer piggery release is out, and say so in top, setup and update --check; nothing is installed (a dev build never asks)"},
		{"slots", "{}", "machine slots for heavy work across every team: {android: 3, ios: 3, e2e: 4} lets up to that many commands run at once, as the load allows (load), each as `piggery slot run <slot> -- <cmd>`, the others wait; android and ios also count the emulators and simulators running, tell you when more run, and shut down the ones a command booted when it ends"},
		{"load.cpu", strconv.FormatFloat(d.LoadCPU, 'g', -1, 64), "a slot gives more than its first place only while the 1-minute load average per core is at most this, or off"},
		{"load.memory", strconv.FormatFloat(d.LoadMemory, 'g', -1, 64), "a slot gives more than its first place only while the share of memory in use is at most this, or off"},
		{"load.settle", formatRetention(d.LoadSettle), "a slot gives a further place only this long after the last place given in any slot: the time new work takes to show in the load (90s, 2m, or off)"},
		{"prompts", "[]", "your prompt files by role, added to those roles' cards: - {file: rules/code.md, roles: [peer, solo, slp/supervisor]} (file: relative to this directory or absolute; the file is read at each session start, the list needs a restart)"},
	}
}

// EnsureConfig writes ConfigPath(dir) with every key and its default when there is none;
// an existing file keeps every byte of the user's and gets only its missing keys (a comment line
// each). added names what it wrote; a key it cannot place (gc not written as an indented block)
// is left for the user, named in manual. A file LoadSettings refuses is not touched.
func EnsureConfig(dir string) (added, manual []string, err error) {
	path := ConfigPath(dir)
	cur, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		var b strings.Builder
		b.WriteString("# piggery daemon settings: every key with its default. Restart the daemon after an edit.\n")
		for _, k := range configKeys() {
			added = append(added, k.key)
			top, sub, nested := strings.Cut(k.key, ".")
			switch {
			case !nested:
				fmt.Fprintf(&b, "# %s\n%s: %s\n", k.comment, k.key, k.value)
			default:
				if !strings.Contains(b.String(), "\n"+top+":\n") {
					fmt.Fprintf(&b, "%s:\n", top)
				}
				fmt.Fprintf(&b, "  # %s\n  %s: %s\n", k.comment, sub, k.value)
			}
		}
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return nil, nil, err
		}
		return added, nil, os.WriteFile(path, []byte(b.String()), 0o600)
	}
	if err != nil {
		return nil, nil, err
	}
	if _, err := LoadSettings(dir); err != nil {
		return nil, nil, err
	}
	var doc yaml.Node
	if err := yaml.Unmarshal(cur, &doc); err != nil {
		return nil, nil, fmt.Errorf("%s: %w", path, err)
	}
	var root *yaml.Node
	if len(doc.Content) == 1 && doc.Content[0].Kind == yaml.MappingNode {
		root = doc.Content[0]
	}
	lines := strings.SplitAfter(string(cur), "\n")
	if len(lines) > 0 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	if len(lines) > 0 && !strings.HasSuffix(lines[len(lines)-1], "\n") {
		lines[len(lines)-1] += "\n"
	}
	var tail []string             // lines added at the end of the file
	inserts := map[int][]string{} // lines added after line n (1-based) of the file
	blocks := map[string]bool{}   // top-level blocks added at the end
	for _, k := range configKeys() {
		top, sub, nested := strings.Cut(k.key, ".")
		topNode := mapKey(root, top)
		switch {
		case !nested && topNode == nil:
			tail = append(tail, "# "+k.comment+"\n", k.key+": "+k.value+"\n")
		case !nested:
			continue
		case topNode == nil:
			if !blocks[top] {
				tail = append(tail, top+":\n")
				blocks[top] = true
			}
			tail = append(tail, "  # "+k.comment+"\n", "  "+sub+": "+k.value+"\n")
		case mapKey(topNode, sub) != nil:
			continue
		case topNode.Kind != yaml.MappingNode || topNode.Style&yaml.FlowStyle != 0 || len(topNode.Content) == 0:
			manual = append(manual, k.key)
			continue
		default: // after the block's last line, indented like its first key
			last := topNode.Content[len(topNode.Content)-1]
			indent := strings.Repeat(" ", topNode.Content[0].Column-1)
			inserts[last.Line] = append(inserts[last.Line], indent+"# "+k.comment+"\n", indent+sub+": "+k.value+"\n")
		}
		added = append(added, k.key)
	}
	if len(added) == 0 {
		return nil, manual, nil
	}
	var b strings.Builder
	for i, l := range lines {
		b.WriteString(l)
		for _, ins := range inserts[i+1] {
			b.WriteString(ins)
		}
	}
	for _, l := range tail {
		b.WriteString(l)
	}
	out := []byte(b.String())
	var check configFile // never write a file the daemon would refuse
	dec := yaml.NewDecoder(bytes.NewReader(out))
	dec.KnownFields(true)
	if err := dec.Decode(&check); err != nil && !errors.Is(err, io.EOF) {
		return nil, nil, fmt.Errorf("%s: cannot add %s: %w", path, strings.Join(added, ", "), err)
	}
	return added, manual, os.WriteFile(path, out, 0o600)
}

// mapKey is the value node of key in mapping n (nil: none, or n is not a mapping).
func mapKey(n *yaml.Node, key string) *yaml.Node {
	if n == nil || n.Kind != yaml.MappingNode {
		return nil
	}
	for i := 0; i+1 < len(n.Content); i += 2 {
		if n.Content[i].Value == key {
			return n.Content[i+1]
		}
	}
	return nil
}

// ConfigStatus is one line for setup: the settings file and the keys not at their default.
func ConfigStatus(dir string) string {
	set, err := LoadSettings(dir)
	if err != nil {
		return "config: " + err.Error()
	}
	d := defaultSettings()
	var diff []string
	if set.Harness != d.Harness {
		diff = append(diff, "harness "+set.Harness)
	}
	if set.GCClosedAfter != d.GCClosedAfter {
		diff = append(diff, "gc.closed_after "+formatRetention(set.GCClosedAfter))
	}
	if set.GCArchiveKeep != d.GCArchiveKeep {
		diff = append(diff, "gc.archive_keep "+formatRetention(set.GCArchiveKeep))
	}
	if set.AuditEvery != d.AuditEvery {
		diff = append(diff, "audit.every "+formatRetention(set.AuditEvery))
	}
	if set.UpdateCheck != d.UpdateCheck {
		diff = append(diff, "update.check false")
	}
	if len(set.AllowedRoots) > 0 {
		diff = append(diff, "spawn.allowed_roots ["+strings.Join(set.AllowedRoots, ", ")+"]")
	}
	if len(set.Prompts) > 0 {
		diff = append(diff, fmt.Sprintf("prompts (%d)", len(set.Prompts)))
	}
	if !slices.Equal(set.Columns, d.Columns) {
		diff = append(diff, "display.columns ["+strings.Join(set.Columns, ", ")+"]")
	}
	if len(diff) == 0 {
		return "config: " + ConfigPath(dir) + " (every key at its default)"
	}
	return "config: " + ConfigPath(dir) + " (" + strings.Join(diff, ", ") + "; the other keys default)"
}

// formatRetention writes d as parseRetention reads it.
func formatRetention(d time.Duration) string {
	switch {
	case d == 0:
		return "off"
	case d%(24*time.Hour) == 0:
		return strconv.Itoa(int(d/(24*time.Hour))) + "d"
	}
	s := d.String() // 36h0m0s, 30m0s: written without the zero units
	if strings.HasSuffix(s, "m0s") {
		s = strings.TrimSuffix(s, "0s")
	}
	if strings.HasSuffix(s, "h0m") {
		s = strings.TrimSuffix(s, "0m")
	}
	return s
}

// parseLimit is a load limit: a number above 0 (0.7; 1.5 for a load average over the core count),
// or `off` (0).
func parseLimit(s string) (float64, error) {
	if s == "off" {
		return 0, nil
	}
	v, err := strconv.ParseFloat(s, 64)
	if err != nil || v <= 0 {
		return 0, fmt.Errorf("want a number above 0 like 0.7, or off")
	}
	return v, nil
}

// parseRetention is `off` (0), `<n>d`, or a positive Go duration (`36h`).
func parseRetention(s string) (time.Duration, error) {
	if s == "off" {
		return 0, nil
	}
	if n, ok := strings.CutSuffix(s, "d"); ok {
		days, err := strconv.Atoi(n)
		if err != nil || days <= 0 {
			return 0, errors.New("bad days")
		}
		return time.Duration(days) * 24 * time.Hour, nil
	}
	d, err := time.ParseDuration(s)
	if err != nil || d <= 0 {
		return 0, errors.New("bad duration")
	}
	return d, nil
}

// gcPlace is where gc archives, what it removes with a participant (its entries in logs/, run/
// and sessions/: the local driver's layout, by its id, nothing else in the directory), and the
// run logs it cuts down for one gone for long (local.TrimLogs).
func gcPlace(dir string) core.GCPlace {
	return core.GCPlace{ArchiveDir: ArchiveDir(dir), Own: func(key string) []string { return local.OwnPaths(dir, key) },
		TrimLogs: func(key, run string, dry bool) (int64, error) { return local.TrimLogs(dir, key, run, dry) }}
}

// runGC is one automatic run: gc of teams closed longer than GCClosedAfter (with their run
// logs), then archives older than GCArchiveKeep. Off settings skip their part.
func runGC(ctx context.Context, eng *core.Engine, dir string, set Settings) (core.GCResult, error) {
	var res core.GCResult
	if set.GCClosedAfter > 0 {
		var err error
		if res, err = eng.GC(ctx, gcPlace(dir), core.GCArgs{ClosedBeforeMs: set.GCClosedAfter.Milliseconds()}); err != nil {
			return res, err
		}
	}
	expired, err := eng.ExpireArchives(ArchiveDir(dir), set.GCArchiveKeep)
	res.ExpiredArchives = expired
	return res, err
}

// autoGC runs gc at start and every gcEvery until ctx ends. It logs what it did (nothing when
// nothing was done) and its failures; neither stops the daemon.
func (s *server) autoGC(ctx context.Context) {
	defer s.wg.Done()
	for {
		res, err := runGC(ctx, s.eng, s.dir, s.settings)
		if err != nil {
			s.log.Error("auto gc", "err", err)
		}
		for _, g := range append(res.Teams, res.Solos...) {
			what := "team"
			if g.ParticipantID != "" {
				what = "solo"
			}
			switch {
			case g.Deleted:
				s.log.Info("auto gc", what, g.Name, "archive", g.Archive, "log_dirs", g.LogDirs, "log_bytes", g.LogBytes)
			case g.Skipped != "":
				s.log.Warn("auto gc skipped", what, g.Name, "why", g.Skipped)
			}
		}
		if len(res.ExpiredArchives) > 0 {
			s.log.Info("auto gc", "expired_archives", res.ExpiredArchives)
		}
		for _, f := range res.LogsFailed {
			s.log.Warn("auto gc: run logs not trimmed", "why", f)
		}
		if res.LogsTrimmed > 0 {
			s.log.Info("auto gc", "run_logs_trimmed", res.LogsTrimmed, "bytes_freed", res.LogsFreed)
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(gcEvery):
		}
	}
}
