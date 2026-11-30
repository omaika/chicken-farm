package core

import (
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/sting8k/piggery/internal/yamlfill"
	"gopkg.in/yaml.v3"
)

// yamlKeys is the yaml keys of struct type t.
func yamlKeys(t reflect.Type) []string {
	var keys []string
	for i := range t.NumField() {
		if k, _, _ := strings.Cut(t.Field(i).Tag.Get("yaml"), ","); k != "" && k != "-" {
			keys = append(keys, k)
		}
	}
	return keys
}

// Every built-in template writes every field a manifest takes, defaults too: the keys come from the
// manifest's own types and knownLimits, so a field added without its template line fails here. And
// every role of a built-in has send.
func TestBuiltinTemplatesWriteEveryField(t *testing.T) {
	files, _ := filepath.Glob("../../manifests/*.yaml")
	if len(files) == 0 {
		t.Fatal("no built-in templates found")
	}
	team := append(yamlKeys(reflect.TypeOf(manifest{})), "timers") // timers: parseTimers
	role := yamlKeys(reflect.TypeOf(roleSpec{}))
	spawn := yamlKeys(reflect.TypeOf(roleSpec{}.Spawn))
	route := yamlKeys(reflect.TypeOf(routeRule{}))
	var limits []string
	for k := range knownLimits {
		limits = append(limits, k)
	}
	missing := func(file, where string, m map[string]any, want []string) {
		for _, k := range want {
			if _, ok := m[k]; !ok {
				t.Errorf("%s: %s has no %s", filepath.Base(file), where, k)
			}
		}
	}
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		var m map[string]any
		if err := yaml.Unmarshal(b, &m); err != nil {
			t.Fatal(err)
		}
		missing(f, "the team", m, team)
		lim, _ := m["limits"].(map[string]any)
		missing(f, "limits", lim, limits)
		for i, r := range m["routing"].([]any) {
			missing(f, "routing["+strconv.Itoa(i)+"]", r.(map[string]any), route)
		}
		for name, r := range m["roles"].(map[string]any) {
			rm := r.(map[string]any)
			want := slices.DeleteFunc(slices.Clone(role), func(k string) bool { return k == "instructions" || k == "instructions_file" })
			missing(f, "role "+name, rm, want)
			if _, a := rm["instructions"]; !a {
				if _, b := rm["instructions_file"]; !b {
					t.Errorf("%s: role %s has neither instructions nor instructions_file", filepath.Base(f), name)
				}
			}
			sp, _ := rm["spawn"].(map[string]any)
			missing(f, "role "+name+" spawn", sp, spawn)
			// Every role of a built-in talks with send; routing, not the tool list, fences it.
			if tools, _ := rm["tools"].([]any); !slices.Contains(tools, any("send")) {
				t.Errorf("%s: role %s has no send", filepath.Base(f), name)
			}
		}
	}
}

// inherit (spawn settings) and none (limits) read as if left out; another word is an error.
func TestInheritAndNone(t *testing.T) {
	m, err := parseManifest(`template: x
roles:
  r: {spawn: {harness: inherit, model: inherit, thinking: inherit}}
limits: {depth: 2, max_respawn_per_hour: none}
`)
	if err != nil {
		t.Fatal(err)
	}
	if s := m.Roles["r"].Spawn; s.Harness != "" || s.Model != "" || s.Thinking != "" {
		t.Fatalf("spawn %+v; want inherit read as empty", s)
	}
	if _, ok := m.Limits["max_respawn_per_hour"]; ok || m.Limits["depth"] != 2 {
		t.Fatalf("limits %v; want max_respawn_per_hour left out, depth kept", m.Limits)
	}
	for _, bad := range []string{"limits: {depth: lots}", "limits: {depthz: none}"} {
		if _, err := parseManifest("template: x\nroles: {r: {}}\n" + bad); err == nil {
			t.Fatalf("%s: accepted", bad)
		}
	}
}

// A template is refused at found for what would otherwise load and quietly mean something else
// (#20): a key a role, its spawn or a routing rule does not have, a role name the manifest does not
// have, a limit below 1. An unknown top-level key loads with a warning: a template written for a
// newer piggery may carry a block this one does not know. A stored legacy model: with an empty
// tools: loads as before.
func TestManifestTyposAreRefused(t *testing.T) {
	const lead = "template: x\nroles:\n  lead: {tools: [send, agent], can_spawn: [lead]}\nlimits: {depth: 1, concurrency: 1}\n"
	for name, text := range map[string]string{
		"unknown role key":        "template: x\nroles:\n  lead: {tools: [send], can_spwan: [lead]}\n",
		"unknown spawn key":       "template: x\nroles:\n  lead: {tools: [send], spawn: {modle: x}}\n",
		"routing to unknown role": lead + "routing:\n  - {from: lead, to: ghost, allow: true}\n",
		"can_spawn unknown role":  strings.Replace(lead, "can_spawn: [lead]", "can_spawn: [ghost]", 1),
		"limit below 1":           strings.Replace(lead, "concurrency: 1", "concurrency: 0", 1),
	} {
		if _, err := CheckManifest(text); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	if w, err := CheckManifest(lead + "limts: {concurrency: 2}\n"); err != nil || len(w) != 1 || !strings.Contains(w[0], "limts") {
		t.Errorf("unknown top-level key: %q, %v; want it loaded with a warning naming it", w, err)
	}
	if w, err := CheckManifest("model: x\ntools: {}\nroles:\n  lead: {tools: [send]}\n"); err != nil || len(w) != 0 {
		t.Errorf("legacy model: and empty tools: %q, %v; want loaded with no warning", w, err)
	}
}

// The keys filled into a template are exactly the keys the parser reads: a field added to the
// manifest types without its default fails here.
func TestManifestKeysMatchTheParser(t *testing.T) {
	names := func(ks []yamlfill.Key) []string {
		var out []string
		for _, k := range ks {
			out = append(out, k.Name)
		}
		slices.Sort(out)
		return out
	}
	sorted := func(s []string) []string { s = slices.Clone(s); slices.Sort(s); return s }
	field := func(ks []yamlfill.Key, name string) yamlfill.Key {
		return ks[slices.IndexFunc(ks, func(k yamlfill.Key) bool { return k.Name == name })]
	}
	role := slices.DeleteFunc(yamlKeys(reflect.TypeOf(roleSpec{})), func(k string) bool { return k == "instructions" || k == "instructions_file" })
	var limits []string
	for k := range knownLimits {
		limits = append(limits, k)
	}
	for _, c := range []struct {
		where     string
		got, want []string
	}{
		{"team", names(manifestKeys), sorted(append(yamlKeys(reflect.TypeOf(manifest{})), "timers"))},
		{"role", names(field(manifestKeys, "roles").Each), sorted(role)},
		{"spawn", names(field(field(manifestKeys, "roles").Each, "spawn").Fields), sorted(yamlKeys(reflect.TypeOf(roleSpec{}.Spawn)))},
		{"routing", names(field(manifestKeys, "routing").Items), sorted(yamlKeys(reflect.TypeOf(routeRule{})))},
		{"limits", names(field(manifestKeys, "limits").Fields), sorted(limits)},
	} {
		if !slices.Equal(c.got, c.want) {
			t.Errorf("%s: filled keys %v, parser's %v", c.where, c.got, c.want)
		}
	}
}

// A template the user edited, missing keys: the values and comments it has stay, the missing
// keys get their defaults, it means the same, and a second run changes nothing. A template the
// parser refuses is not touched.
func TestFillManifestFile(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "manifest.yaml")
	src := "# my workflow\ntemplate: mine\nroles:\n  lead:\n    instructions: \"Lead.\"   # short\n    tools: [send, agent]\n    spawn:\n      model: openai/gpt-x\n"
	os.WriteFile(p, []byte(src), 0o600)
	added, err := FillManifestFile(p)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(p)
	m, err := parseManifest(string(b))
	if err != nil || !strings.HasPrefix(string(b), src) || m.Roles["lead"].Spawn.Model != "openai/gpt-x" ||
		!strings.Contains(string(b), "      harness: inherit\n") || !slices.Contains(added, "limits") {
		t.Fatalf("added %v, err %v:\n%s", added, err, b)
	}
	if again, err := FillManifestFile(p); err != nil || len(again) != 0 {
		t.Fatalf("second run: %v %v", again, err)
	}
	bad := "template: x\nroles: {r: {}}\nlimits: {depth: lots}\n"
	os.WriteFile(p, []byte(bad), 0o600)
	if _, err := FillManifestFile(p); err == nil {
		t.Fatal("a refused template was filled")
	}
	if b, _ := os.ReadFile(p); string(b) != bad {
		t.Fatalf("a refused template changed:\n%s", b)
	}
}

// SetRoleSpawn writes one role's spawn keys in place, on a built-in as it ships (comments kept) and
// on a role with no spawn at all (added first); "" is inherit; an unknown role or key is refused.
func TestSetRoleSpawn(t *testing.T) {
	src, err := os.ReadFile("../../manifests/slp.yaml")
	if err != nil {
		t.Fatal(err)
	}
	out, err := SetRoleSpawn(src, "peer", map[string]string{"harness": "claude", "model": "claude-sonnet-5-5", "thinking": ""})
	if err != nil {
		t.Fatal(err)
	}
	m, err := parseManifest(string(out))
	if err != nil {
		t.Fatal(err)
	}
	if sp := m.Roles["peer"].Spawn; sp.Harness != "claude" || sp.Model != "claude-sonnet-5-5" || sp.Thinking != "" {
		t.Fatalf("peer spawn: %+v", sp)
	}
	if sp := m.Roles["lead"].Spawn; sp.Harness != "" || sp.Model != "" {
		t.Fatalf("lead changed: %+v", sp)
	}
	if !strings.Contains(string(out), "      model: claude-sonnet-5-5         # inherit: harness profile") {
		t.Fatalf("the comment after model is gone:\n%s", out)
	}
	if a, b := strings.Count(string(src), "\n"), strings.Count(string(out), "\n"); a != b {
		t.Fatalf("lines %d -> %d", a, b)
	}

	bare := "template: t\nroles:\n  w:\n    tools: [send] # mine\n"
	out, err = SetRoleSpawn([]byte(bare), "w", map[string]string{"model": "opus"})
	if err != nil {
		t.Fatal(err)
	}
	if m, _ := parseManifest(string(out)); m.Roles["w"].Spawn.Model != "opus" || !strings.Contains(string(out), "tools: [send] # mine") {
		t.Fatalf("bare role:\n%s", out)
	}
	if _, err := SetRoleSpawn([]byte(bare), "nobody", map[string]string{"model": "opus"}); err == nil {
		t.Fatal("unknown role: no error")
	}
	if _, err := SetRoleSpawn([]byte(bare), "w", map[string]string{"allow_tools": "x"}); err == nil {
		t.Fatal("unknown key: no error")
	}
}

// SetLimits writes numbers and none in place, keeps the comments, and refuses an unknown limit or a
// value that is not a positive number or none.
func TestSetLimits(t *testing.T) {
	src, err := os.ReadFile("../../manifests/slp.yaml")
	if err != nil {
		t.Fatal(err)
	}
	out, err := SetLimits(src, map[string]string{"concurrency": "20", "depth": "3", "max_respawn_per_hour": "5", "messages_per_participant_per_minute": ""})
	if err != nil {
		t.Fatal(err)
	}
	m, err := parseManifest(string(out))
	if err != nil {
		t.Fatal(err)
	}
	if m.Limits["concurrency"] != 20 || m.Limits["depth"] != 3 || m.Limits["max_respawn_per_hour"] != 5 {
		t.Fatalf("limits: %v", m.Limits)
	}
	if _, ok := m.Limits["messages_per_participant_per_minute"]; ok {
		t.Fatalf("\"\" is none: %v", m.Limits)
	}
	if !strings.Contains(string(out), "  concurrency: 20           # live workers at once") {
		t.Fatalf("the comment after concurrency is gone:\n%s", out)
	}
	for _, bad := range []map[string]string{{"concurrency": "0"}, {"concurrency": "-1"}, {"depth": "two"}, {"max_hops": "3"}} {
		if _, err := SetLimits(src, bad); err == nil {
			t.Fatalf("%v: no error", bad)
		}
	}
}
