package cli

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/sting8k/piggery/internal/audit"
	"github.com/sting8k/piggery/internal/core"
	"github.com/sting8k/piggery/internal/proto"
)

// auditCmd is `piggery audit [--team T]`: the farm's open teams (or one), checked.
func (e *env) auditCmd(args []string) error {
	fs := e.flags("audit")
	only := fs.String("team", "", "audit this team only (name or id)")
	pos, err := parse(fs, args)
	if err != nil {
		return err
	}
	if len(pos) != 0 {
		return fmt.Errorf("%w: audit [--team T]", errUsage)
	}
	c, err := e.connect()
	if err != nil {
		return err
	}
	defer c.Close()
	var ps proto.PsResult
	if _, err := c.CallInto(proto.VerbPs, core.StateArgs{}, &ps); err != nil {
		return err
	}
	var teams []core.TeamState
	for _, t := range ps.Teams {
		if *only == "" || t.Name == *only || t.ID == *only {
			teams = append(teams, t)
		}
	}
	if *only != "" && len(teams) == 0 {
		return fmt.Errorf("audit: no open team %q", *only)
	}
	in, err := audit.Collect(e.dir, time.Now(), teams, func(a core.MailArgs) (r core.MailResult, err error) {
		_, err = c.CallInto(proto.VerbMail, a, &r)
		return r, err
	})
	if err != nil {
		return err
	}
	found := audit.Run(in)
	if e.json {
		b, _ := json.Marshal(found)
		fmt.Fprintln(e.stdout, string(b))
	} else {
		if len(found) == 0 {
			fmt.Fprintf(e.stdout, "no findings in %d open teams\n", len(teams))
		}
		for _, f := range found {
			where := f.Team
			if f.Who != "" {
				where += "/" + f.Who
			} else if f.Role != "" && where == "" {
				where = "role " + f.Role
			}
			fmt.Fprintf(e.stdout, "%-7s %-14s %s: %s", f.Level, f.Kind, where, f.Detail)
			if len(f.Evidence) > 0 {
				fmt.Fprintf(e.stdout, "  [%s]", strings.Join(f.Evidence, " "))
			}
			fmt.Fprintln(e.stdout)
		}
	}
	for _, f := range found {
		if f.Level == audit.LevelProblem {
			return errFindings
		}
	}
	return nil
}
