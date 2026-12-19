package core

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
)

// The reserved address `notify` is the engine's notification channel: only the engine writes to it
// (agents cannot send there, and manifest lines naming it are ignored: notifyWarnings; a watch
// rule's escalate_to: notify is the engine's own escalation, watch.go). A message to
// notify is stored already acked (limits, dedupe and hops still see it), never delivered, and a
// post-commit sink (the server runs the hooks in ~/.piggery/hooks/notify.d) is told about it. There is no inbox,
// ack, or reply path for it.

// WithNotifySink sets the callback run after commit for each new message to `notify`. It must not block: the server runs its hook asynchronously.
func WithNotifySink(f func(messageID string)) Option { return func(e *Engine) { e.notifySink = f } }

func (e *Engine) notifyHookAfterCommit(messageID string) {
	if e.notifySink != nil {
		e.notifySink(messageID)
	}
}

// The kinds of notice, set by core only (the message's kind): what the operator is told.
const (
	noticeReply    = "reply"     // the gate answered a turn on team mail in its session, sending nothing
	noticeSettled  = "settled"   // the gate sent its last message and the team has nothing left to do
	noticeFailed   = "failed"    // the gate's turn on team mail failed: the mail is stuck
	noticeGateLost = "gate_lost" // the team has no live member (leave.go)
	noticeWatch    = "watch"     // a watch rule escalated to notify (watch.go)
	noticeAudit    = "audit"     // the daemon's audit found a problem in a team (AuditNotice)
	noticeHost     = "host"      // the daemon saw the machine over a limit of its settings (HostNotice)
)

// HostNotice tells the Human what the daemon saw on the machine itself, outside any team (more
// devices running than a slot of config.yaml allows): a notice of kind host with body, no team.
// The caller decides when to tell; each call writes one.
func (e *Engine) HostNotice(ctx context.Context, body string) error {
	id := ""
	err := e.inTx(ctx, func(t *txn) error {
		id = newID(t.now)
		if _, err := t.insertMessage(id, "", "", AddrEngine, AddrNotify, noticeHost, "", "", "", body); err != nil {
			return err
		}
		return t.event(evt{typ: "notice", ref: id, payload: map[string]any{"kind": noticeHost, "to": AddrNotify}})
	})
	if err != nil {
		return err
	}
	e.notifyHookAfterCommit(id)
	return nil
}

// AuditNotice tells the Human one problem the daemon's audit found in team (its id): a notice of
// kind audit with body, written once per key. The audit runs again and again, so a key already
// told writes nothing (false). The key is kept as the notice's client_msg_id, so it holds across
// restarts and goes with the team's messages.
func (e *Engine) AuditNotice(ctx context.Context, team, key, body string) (bool, error) {
	var id string
	err := e.inTx(ctx, func(t *txn) error {
		var n int
		if err := t.QueryRowContext(t.ctx, `SELECT COUNT(*) FROM messages WHERE from_id=? AND client_msg_id=?`,
			AddrEngine, "audit:"+key).Scan(&n); err != nil {
			return internal(err)
		}
		if n > 0 {
			return nil
		}
		gate, ok, err := t.teamGate(team)
		if err != nil {
			return err
		}
		id = newID(t.now)
		if _, err := t.insertMessage(id, "audit:"+key, team, AddrEngine, AddrNotify, noticeAudit, "", "", "", body); err != nil {
			return err
		}
		ev := evt{typ: "notice", team: team, ref: id, payload: map[string]any{"kind": noticeAudit, "to": AddrNotify}}
		if ok {
			ev.participant, ev.run = gate.id, gate.run
		}
		return t.event(ev)
	})
	if err != nil || id == "" {
		return false, err
	}
	e.notifyHookAfterCommit(id)
	return true, nil
}

// NotifyMail is what the notify sink hook receives (one JSON line on stdin). Kind is one of the
// notice kinds above; Gate is the gate's name and Dir the team's root (a solo: its cwd). A gate_lost
// notice has no gate.
type NotifyMail struct {
	ID        string `json:"id"`
	FromLabel string `json:"from_label"`
	Team      string `json:"team"`
	Gate      string `json:"gate"`
	Dir       string `json:"dir"`
	Kind      string `json:"kind"`
	Body      string `json:"body"`
	CreatedAt int64  `json:"created_at"`
}

// NotifyMail loads one message to notify for the sink.
func (e *Engine) NotifyMail(ctx context.Context, id string) (NotifyMail, error) {
	var out NotifyMail
	err := e.inTx(ctx, func(t *txn) (err error) {
		out, err = t.notifyMail(id)
		return err
	})
	return out, err
}

func (t *txn) notifyMail(id string) (NotifyMail, error) {
	var out NotifyMail
	msgs, err := t.readMessages(participant{id: AddrNotify}, `id=? AND to_id=?`, id, AddrNotify)
	if err != nil {
		return out, err
	}
	if len(msgs) == 0 {
		return out, errf(CodeNotFound, "no message %q to notify", id)
	}
	m := msgs[0]
	out = NotifyMail{ID: m.ID, FromLabel: m.FromLabel, Kind: m.Kind, Body: m.Body, CreatedAt: m.CreatedAt}
	if err := t.QueryRowContext(t.ctx, `SELECT COALESCE(t.name,''), COALESCE(t.root_cwd,'') FROM messages m
		LEFT JOIN teams t ON t.id=m.team_id WHERE m.id=?`, id).Scan(&out.Team, &out.Dir); err != nil {
		return out, internal(err)
	}
	// the gate that caused the notice (its notice event); a solo's directory is its cwd
	var gate, cwd sql.NullString
	err = t.QueryRowContext(t.ctx, `SELECT p.name, p.cwd FROM events e JOIN participants p ON p.id=e.participant
		WHERE e.type='notice' AND e.ref_id=?`, id).Scan(&gate, &cwd)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return out, internal(err)
	}
	out.Gate = gate.String
	if out.Dir == "" {
		out.Dir = cwd.String
	}
	return out, nil
}

// gateNotice decides, at the end of p's turn (p is idle now, the batch n is the turn's), whether the
// operator is told, from state only and once: p must be the gate of its team, a
// session (not headless), or a solo. left is p's mail still pending after the turn. An ok turn:
// pending mail -> nothing (the engine wakes p again); no mail was given in the turn (the Human
// chatted) -> nothing; mail given and p sent nothing in the turn -> reply; p sent, the team is
// settled -> settled; else nothing (p is coordinating). Anything p writes into piggery counts as sent,
// a board pin too: it is for the team, and only chat text is for the Human. A failed turn given mail -> failed; an
// interrupted one -> nothing. It writes the notice and returns its id ("" = none) for the hook.
func (t *txn) gateNotice(p participant, n int64, outcome string, left int) (string, error) {
	if outcome == HarnessOutcomeIntr || (outcome == HarnessOutcomeOK && left > 0) {
		return "", nil
	}
	var mode, cwd sql.NullString
	if err := t.QueryRowContext(t.ctx, `SELECT mode, cwd FROM participants WHERE id=?`, p.id).Scan(&mode, &cwd); err != nil {
		return "", internal(err)
	}
	if mode.String == modeHeadless {
		return "", nil
	}
	who := p.name
	if p.team != "" {
		gate, ok, err := t.teamGate(p.team)
		if err != nil || !ok || gate.id != p.id {
			return "", err
		}
		var team string
		if err := t.QueryRowContext(t.ctx, `SELECT name FROM teams WHERE id=?`, p.team).Scan(&team); err != nil {
			return "", internal(err)
		}
		who += " (gate of " + team + ")"
	}
	var given int
	if err := t.QueryRowContext(t.ctx, `SELECT COUNT(*) FROM deliveries WHERE run_id=? AND batch_seq=?`, p.run, n).Scan(&given); err != nil {
		return "", internal(err)
	}
	if given == 0 {
		return "", nil
	}
	kind, body := noticeFailed, who+" failed a turn on mail: the mail stays unacked until new mail arrives."
	if outcome == HarnessOutcomeOK {
		var sent int
		if err := t.QueryRowContext(t.ctx, `SELECT COUNT(*) FROM messages WHERE from_id=? AND created_at >=
			(SELECT opened_at FROM batches WHERE run_id=? AND batch_seq=?)`, p.id, p.run, n).Scan(&sent); err != nil {
			return "", internal(err)
		}
		switch {
		case sent == 0:
			kind, body = noticeReply, who+" finished a turn on mail and sent nothing: its answer is in its session."
		case p.team == "":
			return "", nil // a solo has no team to settle
		default:
			settled, err := t.teamSettled(p.team)
			if err != nil || !settled {
				return "", err
			}
			kind, body = noticeSettled, who+" sent its last message and the team is settled: nobody is working and no mail waits."
		}
	}
	id := newID(t.now)
	if _, err := t.insertMessage(id, "", p.team, AddrEngine, AddrNotify, kind, "", "", "", body); err != nil {
		return "", err
	}
	return id, t.event(evt{typ: "notice", participant: p.id, team: p.team, run: p.run, ref: id,
		payload: map[string]any{"kind": kind, "to": AddrNotify}})
}

// teamSettled: no member of the team is requested, starting, working or awaiting a permission, and
// no mail waits (unacked, not held) for any member that has not left, gone ones included: a gone
// member's mail waits until it is resumed, so the team is not done. The mail count is ps's
// (pendingMail).
func (t *txn) teamSettled(team string) (bool, error) {
	var busy int
	if err := t.QueryRowContext(t.ctx, `SELECT COUNT(*) FROM participants WHERE team_id=?
		AND state IN ('requested','starting','working','awaiting_permission')`, team).Scan(&busy); err != nil || busy > 0 {
		return false, internal(err)
	}
	members := map[string]bool{}
	rows, err := t.QueryContext(t.ctx, `SELECT id FROM participants WHERE team_id=? AND left_at IS NULL`, team)
	if err != nil {
		return false, internal(err)
	}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return false, internal(err)
		}
		members[id] = true
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return false, internal(err)
	}
	mail, err := t.QueryContext(t.ctx, pendingMail)
	if err != nil {
		return false, internal(err)
	}
	defer mail.Close()
	for mail.Next() {
		var to string
		var unacked, held int
		if err := mail.Scan(&to, &unacked, &held); err != nil {
			return false, internal(err)
		}
		if members[to] && unacked > 0 {
			return false, nil
		}
	}
	return true, internal(mail.Err())
}

// maxErrorText is the longest error text a lead is told, in runes.
const maxErrorText = 300

// tellLead is what a failed turn does when gateNotice told the operator nothing (a headless worker, a
// member that is not its team's gate, a gate whose turn read no mail): one engine mail to the member
// p reports to, saying p is idle, its task and the harness's error, so the lead can mail it to go on.
// A failed turn does not wake itself, so without this nobody would know. A member that reports to
// nobody, or to a member that has left, has no one to tell. It returns the lead to wake ("" = none
// told); p is never woken. errText is shown as given, cut to one line (the harness's words: core
// never reads them).
func (t *txn) tellLead(p participant, errText string) (string, error) {
	if p.reportsTo == "" {
		return "", nil
	}
	var live int
	if err := t.QueryRowContext(t.ctx, `SELECT COUNT(*) FROM participants WHERE id=? AND left_at IS NULL`, p.reportsTo).Scan(&live); err != nil || live == 0 {
		return "", internal(err) // a lead that left reads nothing
	}
	title := "none"
	var task string
	err := t.QueryRowContext(t.ctx, `SELECT body FROM messages WHERE to_id=? AND op=? AND held_reason IS NULL ORDER BY seq DESC LIMIT 1`,
		p.id, OpAssign).Scan(&task)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return "", internal(err)
	}
	if at := assignmentTitle(task); at != "" {
		title = at
	}
	text := strings.Join(strings.Fields(errText), " ")
	if r := []rune(text); len(r) > maxErrorText {
		text = string(r[:maxErrorText]) + "…"
	}
	if text == "" {
		text = "the harness gave no error text"
	}
	body := fmt.Sprintf("%s (%s) ended a turn on an error and is idle. Its task: %s.\nError: %s. Mail it to go on, or tail it.", p.name, p.role, title, text)
	if _, err := t.insertMessage(newID(t.now), "", p.team, AddrEngine, p.reportsTo, noticeFailed, "", "", "", body); err != nil {
		return "", err
	}
	return p.reportsTo, nil
}
