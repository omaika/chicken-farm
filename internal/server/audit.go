package server

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/sting8k/piggery/internal/audit"
	"github.com/sting8k/piggery/internal/core"
)

// The daemon audits the open teams (internal/audit: what the farm recorded, no model) now and then,
// and tells the Human each problem it finds once, as a notice of kind audit: in top, ps and the
// notify hooks. Info findings stay for `piggery audit`.
// How often is audit.every in config.yaml (off: never; `piggery audit` still runs by hand).
const (
	auditFirst = 2 * time.Minute // after start: the sessions have reconnected
	auditMin   = time.Minute     // the shortest audit.every: a run reads every open team's mail and logs
)

// auditNotices runs the audit on eng's open teams and writes a notice for each problem not told
// before; it returns how many it wrote.
func auditNotices(ctx context.Context, eng *core.Engine, dir string, now time.Time) (int, error) {
	st, err := eng.State(ctx, core.StateArgs{})
	if err != nil {
		return 0, err
	}
	in, err := audit.Collect(dir, now, st.Teams, func(a core.MailArgs) (core.MailResult, error) { return eng.Mail(ctx, a) })
	if err != nil {
		return 0, err
	}
	n := 0
	for _, f := range audit.Problems(in) {
		if f.Level != audit.LevelProblem || f.TeamID == "" {
			continue
		}
		who := f.Who
		if f.Role != "" && who != "" {
			who += " (" + f.Role + ")"
		} else if who == "" {
			who = "role " + f.Role
		}
		body := fmt.Sprintf("audit %s: %s %s", f.Kind, who, f.Detail)
		if len(f.Evidence) > 0 {
			body += " [" + strings.Join(f.Evidence, " ") + "]"
		}
		told, err := eng.AuditNotice(ctx, f.TeamID, f.Key(), body)
		if err != nil {
			return n, err
		}
		if told {
			n++
		}
	}
	return n, nil
}

// autoAudit runs auditNotices auditFirst after start and every audit.every until ctx ends; a
// failure is logged and tried again next time.
func (s *server) autoAudit(ctx context.Context) {
	defer s.wg.Done()
	every := s.settings.AuditEvery
	if every == 0 {
		return
	}
	wait := auditFirst
	for {
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
		wait = every
		n, err := auditNotices(ctx, s.eng, s.dir, time.Now())
		switch {
		case err != nil:
			s.log.Error("audit", "err", err)
		case n > 0:
			s.log.Info("audit", "notices", n)
		}
	}
}
