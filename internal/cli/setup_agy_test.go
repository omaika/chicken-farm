package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// setup agy adds its three parts (MCP server through agy, permission rule, hooks plugin), keeps
// what the Human has in agy's settings, changes nothing when run again, and remove takes out
// exactly its parts.
func TestSetupAgy(t *testing.T) {
	skipOnWindows(t, "fakes agy with a sh script")
	root := t.TempDir()
	d := agyDirs{cfg: filepath.Join(root, "config"), settings: filepath.Join(root, "cli", "settings.json")}
	// A fake agy: `mcp add piggery -- <cmd> <arg>` and `mcp remove piggery`, writing mcp_config.json.
	fake := filepath.Join(root, "agy")
	script := `#!/bin/sh
f="$AGY_TEST_CFG/mcp_config.json"
case "$1 $2" in
"mcp add") printf '{"mcpServers":{"piggery":{"command":"%s","args":["%s"],"disabled":false}}}' "$5" "$6" > "$f" ;;
"mcp remove") printf '{"mcpServers":{}}' > "$f" ;;
*) exit 2 ;;
esac
`
	if err := os.WriteFile(fake, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	old := agyBin
	agyBin = fake
	t.Cleanup(func() { agyBin = old })
	t.Setenv("AGY_TEST_CFG", d.cfg)
	if err := os.MkdirAll(d.cfg, 0o700); err != nil {
		t.Fatal(err)
	}
	human := `{"trustedWorkspaces": ["/w"], "permissions": {"allow": ["command(ls)"], "deny": ["command(rm)"]}}`
	if err := os.MkdirAll(filepath.Dir(d.settings), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(d.settings, []byte(human), 0o600); err != nil {
		t.Fatal(err)
	}
	self := "/opt/piggery"
	piggeryDir := filepath.Join(root, "piggery")

	if _, err := installAgy(piggeryDir, d, self); err != nil {
		t.Fatal(err)
	}
	var settings struct {
		Trusted     []string `json:"trustedWorkspaces"`
		Permissions struct{ Allow, Deny []string }
	}
	b, _ := os.ReadFile(d.settings)
	if err := json.Unmarshal(b, &settings); err != nil {
		t.Fatalf("settings %s: %v", b, err)
	}
	if !reflect.DeepEqual(settings.Permissions.Allow, []string{"command(ls)", agyAllowRule}) ||
		!reflect.DeepEqual(settings.Permissions.Deny, []string{"command(rm)"}) || !reflect.DeepEqual(settings.Trusted, []string{"/w"}) {
		t.Fatalf("settings after setup: %s", b)
	}
	if st := agyStatus(d, self); !st.Installed || len(st.Problems) != 0 || st.Detail != "MCP server, plugin" {
		t.Fatalf("status %+v", st)
	}
	if out, err := installAgy(piggeryDir, d, self); err != nil || !strings.Contains(out, "already set up") {
		t.Fatalf("again: %q %v", out, err)
	}

	if _, err := removeAgy(piggeryDir, d); err != nil {
		t.Fatal(err)
	}
	b, _ = os.ReadFile(d.settings)
	var got, want any
	json.Unmarshal(b, &got)
	json.Unmarshal([]byte(human), &want)
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("settings after remove: %s", b)
	}
	if st := agyStatus(d, self); st.Installed {
		t.Fatalf("status after remove %+v", st)
	}
	if _, err := os.Stat(d.plugin()); !os.IsNotExist(err) {
		t.Fatalf("plugin left: %v", err)
	}
	// Settings with no permissions of their own get none back (agy writes an allow on lines of its own).
	added := []byte("{\n  \"theme\": \"dark\",\n  \"permissions\": {\n    \"allow\": [\n      \"" + agyAllowRule + "\"\n    ]\n  }\n}\n")
	if back, _, err := editAgyAllow(added, false); err != nil || string(back) != "{\n  \"theme\": \"dark\"\n}\n" {
		t.Fatalf("remove from agy's own layout: %q %v", back, err)
	}
}
