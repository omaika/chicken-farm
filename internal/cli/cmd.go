package cli

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"

	"charm.land/fang/v2"
	"github.com/spf13/cobra"

	"github.com/sting8k/piggery/internal/core"
	"github.com/sting8k/piggery/internal/proto"
)

// The CLI is for humans first: `piggery --help` lists the human commands grouped
// by task; the participant (agent) commands are hidden but run. Every command hands its raw
// arguments to its handler, which parses its own flags (-a/--admin and --json anywhere).

// Help groups.
const (
	grpStart    = "start"
	grpTeams    = "teams"
	grpWatch    = "watch"
	grpStepIn   = "stepin"
	grpMaintain = "maintain"
)

// How a command authenticates.
type auth int

const (
	authLocal       auth = iota // no daemon verb (setup, template, archive, secret)
	authAdmin                   // an admin verb
	authParticipant             // a participant verb (hidden from help)
)

// Main runs one CLI command against the daemon in dir and returns the exit code.
func Main(dir string, args []string, stdout, stderr io.Writer) int {
	e := &env{dir: dir, stdout: stdout, stderr: stderr}
	root := e.root()
	root.SetArgs(args)
	root.SetOut(stdout)
	root.SetErr(stderr)
	err := fang.Execute(context.Background(), root,
		fang.WithoutCompletions(), fang.WithoutManpage(), fang.WithVersion(Version),
		fang.WithErrorHandler(e.printError))
	switch {
	case err == nil:
		return 0
	case errors.Is(err, errFindings):
		return 1
	case errors.As(err, new(exitCode)):
		var code exitCode
		errors.As(err, &code)
		return int(code)
	case errors.As(err, new(*core.Error)):
		return 1
	case errors.Is(err, errUsage) || e.cur == nil:
		return 2 // a usage mistake, or one cobra found (unknown command or flag)
	default:
		return 1
	}
}

// printError prints err styled (plain when not a terminal or NO_COLOR); a usage mistake is
// followed by the usage of that command only.
func (e *env) printError(w io.Writer, st fang.Styles, err error) {
	var ce *core.Error
	switch {
	case errors.Is(err, errFindings), errors.As(err, new(exitCode)):
		return
	case errors.As(err, &ce) && e.json:
		b, _ := json.Marshal(ce)
		fmt.Fprintln(w, string(b))
		return
	case errors.As(err, &ce):
		msg := formatErr(ce)
		if s := e.suggestion(ce); s != "" {
			msg += "\n" + s
		}
		err = errors.New(msg)
	}
	msg := err.Error()
	if errors.Is(err, errUsage) && e.cur != nil {
		// A handler's "usage: <its usage line>" says no more than the usage printed below.
		msg = strings.TrimPrefix(msg, errUsage.Error()+": ")
		if strings.Contains(e.cur.UseLine(), msg) {
			msg = "missing or wrong arguments"
		}
	}
	fmt.Fprintln(w, st.ErrorHeader.String())
	fmt.Fprintln(w, st.ErrorText.UnsetWidth().UnsetTransform().Render(msg))
	fmt.Fprintln(w)
	if errors.Is(err, errUsage) && e.cur != nil {
		fmt.Fprintln(w, usageOf(e.cur))
	}
}

// usageOf is a command's usage line and examples.
func usageOf(c *cobra.Command) string {
	s := "usage: " + c.UseLine()
	if c.Example != "" {
		s += "\n\nexamples:\n" + c.Example
	}
	return s
}

func (e *env) root() *cobra.Command {
	root := &cobra.Command{
		Use:   "piggery",
		Short: "🐷 The farm where your agents meet, team up, and get things done.",
		Long: "🐷 The farm where your agents meet, team up, and get things done.\n" +
			"Agents use it through their harness; these commands are for you.",
		SilenceUsage:  true,
		SilenceErrors: true,
		Args:          nil, // cobra's default: an unknown command gets "did you mean"
		RunE: func(c *cobra.Command, args []string) error {
			e.welcome()
			return nil
		},
	}
	// Declared for help and so cobra can find the command after them; each handler parses them.
	root.PersistentFlags().BoolP("admin", "a", false, "run as admin (admin.token)")
	root.PersistentFlags().Bool("json", false, "print the raw JSON result")
	root.PersistentFlags().Bool("no-start", false, "fail if the daemon is not running instead of starting it")
	root.AddGroup(
		&cobra.Group{ID: grpStart, Title: "Get started"},
		&cobra.Group{ID: grpTeams, Title: "Teams and templates"},
		&cobra.Group{ID: grpWatch, Title: "Watch"},
		&cobra.Group{ID: grpStepIn, Title: "Step in"},
		&cobra.Group{ID: grpMaintain, Title: "Maintain"},
	)

	root.SetHelpCommandGroupID(grpStart)
	team := &cobra.Command{Use: "team", Short: "Bring a team up or down, or move it to another template", GroupID: grpTeams}
	team.AddCommand(
		e.cmd("up <template|path.yaml> [--cwd D] [--name N]", "Start a team from a template in ~/.piggery/templates", "",
			"piggery team up lead-peer --cwd .\npiggery team up ./team.yaml --cwd . --name demo", authAdmin, e.teamUp),
		e.cmd("down <team>", "Close a team: stop its workers; nothing is acked", "",
			"piggery team down demo", authAdmin, e.teamDown),
		e.cmd("migrate <team> <template|path.yaml> [--map old=new]", "Move an open team to another template, keeping its members and mail", "",
			"piggery team migrate demo slp\npiggery team migrate demo lead-peer --map supervisor=lead", authAdmin, e.teamMigrate),
	)
	template := &cobra.Command{Use: "template", Short: "Make your own team template", GroupID: grpTeams}
	template.AddCommand(e.cmd("new <name> [--from <built-in>]", "Copy a built-in (default lead-peer) to ~/.piggery/templates/<name>", "",
		"piggery template new review --from slp", authLocal,
		func(args []string) error { return e.template(append([]string{"new"}, args...)) }))
	secret := &cobra.Command{Use: "secret", Short: "Keep a credential for a harness profile in the OS keyring", GroupID: grpStart}
	secret.AddCommand(
		e.cmd("set <name>", "Store a secret (typed without echo, or piped on stdin); a profile env names it as KEY=keyring:<name>", "",
			"piggery secret set claude-oauth\nprintf %s \"$TOKEN\" | piggery secret set claude-oauth", authLocal, e.secretSet),
		e.cmd("rm <name>", "Remove a secret from the OS keyring", "",
			"piggery secret rm claude-oauth", authLocal, e.secretRm))
	slot := &cobra.Command{Use: "slot", Short: "Machine slots: heavy work (emulators, simulators, e2e runs) a few at a time across every team", GroupID: grpWatch}
	slot.AddCommand(
		e.cmd("run <slot> -- <command> [args]", "Run a command once a place in the slot is free (it waits its turn); the place is given back when it ends", "",
			"piggery slot run android -- flutter test integration_test\npiggery slot run e2e -- npm run test:e2e", authLocal, e.slotRun),
		e.cmd("ls", "Each slot: its places, who holds one and who waits, and the devices running", "",
			"piggery slot ls", authLocal, e.slotList))
	archive := &cobra.Command{Use: "archive", Short: "Read a gc archive", GroupID: grpMaintain}
	archive.AddCommand(e.cmd("show <file> [--table T]", "Print a gc archive (local, no daemon)", "",
		"piggery archive show ~/.piggery/archive/demo-1790000000.jsonl --table messages", authLocal, e.archiveShow))

	root.AddCommand(
		e.cmd("setup [--outdated] | setup <pi|claude|codex|omp|dsh|opencode|agy|paseo> | setup remove <harness> | setup notify [add|remove <desktop|herdr|ntfy:TOPIC>] [--ext PATH] [--force]", "Add piggery to a harness or take it out; alone: profiles, templates, and where each harness stands; --outdated: update every installed integration that is outdated", grpStart,
			"piggery setup", authLocal, e.setup),
		e.cmd("skills", "Print the guide for agents (a SKILL.md)", grpStart,
			"piggery skills", authLocal, func(args []string) error {
				if len(args) != 0 {
					return fmt.Errorf("%w: skills takes no arguments", errUsage)
				}
				fmt.Fprint(e.stdout, skillsMD)
				return nil
			}),
		team, template, secret, slot,
		e.cmd("ps [--json|--view|--status working,waiting]", "Daemon, teams, members, solos and pending mail, once", grpWatch,
			"piggery ps\npiggery ps --status working,waiting", authAdmin, e.ps),
		e.cmd("top", "The same, live, with the latest events and a worker's tail", grpWatch,
			"piggery top", authAdmin, e.top),
		e.cmd("web [--addr 127.0.0.1:4125] [--open]", "The same as top, in the browser (loopback only)", grpWatch,
			"piggery web --open", authAdmin, e.web),
		e.cmd("tail <worker> [-n N] [-f|--view] [--team T]", "A worker's rpc log, readable (--json raw)", grpWatch,
			"piggery tail w1 -n 50 -f", authAdmin, e.tail),
		e.cmd("mail [--team T] [--participant X] [--before SEQ] [--limit N] [--pins]", "Messages, newest first, with kind and state; nothing is acked", grpWatch,
			"piggery mail --team demo\npiggery mail --participant w1 --limit 100\npiggery mail --team demo --pins", authAdmin, e.mailCmd),
		e.cmd("tasks [--team T | --dir D]", "Tasks given, newest first, and what became of each (default: this directory's teams)", grpWatch,
			"piggery tasks\npiggery tasks --team demo", authAdmin, e.tasksCmd),
		e.cmd("log [--after SEQ] [--team T] [--limit N]", "Decisions and lifecycle events", grpWatch,
			"piggery log --after 100 --limit 50", authAdmin, e.logCmd),
		e.cmd("abort <x> [--team T]", "Cancel x's current turn; it stays alive", grpStepIn,
			"piggery abort w1", authAdmin, e.abort),
		alias(e.cmd("kill <worker> [--team T]", "Kill a headless worker's process group now (SIGKILL); x is the short form", grpStepIn,
			"piggery kill w1\npiggery x w1", authAdmin, e.killCmd), "x"),
		e.cmd("resume <worker> [--team T]", "Start a stopped worker again in its session (its model, thinking, harness)", grpStepIn,
			"piggery resume w1", authAdmin, e.resumeCmd),
		e.cmd("retry <worker> [--team T]", "Tell a worker whose turn stopped on an error to go on: it gets the mail \"Continue.\" (a stopped worker is resumed first)", grpStepIn,
			"piggery retry w1", authAdmin, e.retryCmd),
		e.cmd("model <worker> [<provider/model>] [--thinking L] [--team T]", "Switch a worker's model or thinking level now, or at its resume", grpStepIn,
			"piggery model w1 HP/kimi-k3 --thinking high", authAdmin, e.model),
		e.cmd("release <msg_id>", "Deliver a message held by a limit", grpStepIn,
			"piggery release 01M3FQZWT33PEDH9Z3TVX0YGV6", authAdmin, e.release),
		e.cmd("why <from> <to> [--team T]", "Every gate check for a send, nothing sent", grpStepIn,
			"piggery why w1 lead --team demo", authAdmin, e.why),
		e.cmd("shutdown", "Stop the daemon: workers stopped, exits recorded", grpMaintain,
			"piggery shutdown", authAdmin, e.shutdown),
		e.cmd("restart", "Shutdown, then start the daemon again from this binary", grpMaintain,
			"piggery restart", authAdmin, e.restart),
		e.cmd("gc --closed-before D [--dry-run]", "Archive, verify and delete closed teams", grpMaintain,
			"piggery gc --closed-before 168h --dry-run", authAdmin, e.gc),
		archive,
		e.cmd("audit [--team T]", "Known ways teams go wrong, from what the farm recorded (cards, tasks, asks, skills); no model, changes nothing; exit 1 on a problem", grpMaintain,
			"piggery audit\npiggery audit --team api --json", authAdmin, e.auditCmd),
		e.cmd("doctor", "Findings about the daemon's state (exit 1 when any)", grpMaintain,
			"piggery doctor", authAdmin, e.doctor),
		e.cmd("check", "Errors and ignored lines in config.yaml, harness profiles, templates and prompts (local; exit 1 when any error)", grpMaintain,
			"piggery check", authLocal, e.check),
		e.cmd("update [--check] [--force]", "Install the latest release (a running daemon restarts on next use)", grpMaintain,
			"piggery update --check\npiggery update", authLocal, e.update),
		e.cmd("stop", "", "", "", authLocal, func([]string) error {
			return fmt.Errorf("%w: no admin stop: abort a turn, kill a worker, shutdown the daemon", errUsage)
		}),

		// Participant (agent) commands and join: hidden, still run.
		e.cmd("join --team T --role R --name N [--cwd D]", "", "", "", authAdmin, e.join),
		e.cmd("send <to> [body] [--kind K] [--reply-to ID] [--client-msg-id ID] [--op assign|accept|drop|replace|remove] [--target ID]",
			"", "", "", authParticipant, e.send),
		e.cmd("inbox [--batch N] [--view V]", "", "", "", authParticipant, e.inbox),
		e.cmd("completion --batch N", "", "", "", authParticipant, e.completion),
		e.cmd("who", "", "", "", authParticipant, func(a []string) error { return simple(e, "who", a, proto.VerbWho, printWho) }),
		e.cmd("board", "", "", "", authParticipant, func(a []string) error { return simple(e, "board", a, proto.VerbBoard, printBoard) }),
		e.cmd("watch add|list|rm", "", "", "", authParticipant, e.watch),
		e.cmd("agent spawn|stop|resume|tail|templates|close|reopen|merge", "", "", "", authParticipant, e.agent),
		// The Claude Code adapter: Claude runs these, never a person.
		e.cmd("mcp", "", "", "", authLocal, e.mcp),
		e.cmd("hook claude <HookEvent>", "", "", "", authLocal, e.hook),
	)
	return root
}

//go:embed skills.md
var skillsMD string

// welcome is `piggery` with no command: whether the daemon runs (never starting it), how many
// teams are open, and where to go next.
func (e *env) welcome() {
	state := "the farm is asleep (it wakes with the first command that needs it)"
	if c, err := Dial(e.dir, false); err == nil {
		c.Close()
		state = "the farm is up"
		e.admin = true
		if c, err := e.dial(false); err == nil {
			var r proto.PsResult
			if _, err := c.CallInto(proto.VerbPs, core.StateArgs{}, &r); err == nil {
				state = fmt.Sprintf("the farm is up (pid %d): %d open team(s), %d solo session(s)", r.PID, len(r.Teams), len(r.Solos))
			}
			c.Close()
		}
	}
	fmt.Fprintf(e.stdout, `🐷 The farm where your agents meet, team up, and get things done.

%s

  piggery setup      first time: worker profile and templates
  piggery ps         what is running now
  piggery top        watch it live

piggery --help lists every command.
`, state)
}

// cmd is one command whose handler parses its own arguments. A command with no summary is
// hidden from help.
func (e *env) cmd(use, short, group, example string, a auth, run func([]string) error) *cobra.Command {
	return &cobra.Command{
		Use:                   use,
		Short:                 short,
		GroupID:               group,
		Example:               example,
		Hidden:                short == "",
		DisableFlagParsing:    true,
		DisableFlagsInUseLine: true,
		RunE: func(c *cobra.Command, args []string) error {
			flagArgs := args // after "--" are a command's own (slot run)
			if i := slices.Index(args, "--"); i >= 0 {
				flagArgs = args[:i]
			}
			if slices.Contains(flagArgs, "-h") || slices.Contains(flagArgs, "--help") {
				return c.Help()
			}
			e.cur = c
			if a == authAdmin && !adminFlag(args) {
				// An admin-only verb needs no -a, but a participant's shell is never
				// turned into admin silently.
				if os.Getenv("PIGGERY_ID") != "" || os.Getenv("PIGGERY_TOKEN") != "" {
					return fmt.Errorf("%w: %s is an admin command and PIGGERY_ID/PIGGERY_TOKEN are set "+
						"(a participant's shell): add -a to run it as admin", errUsage, c.CommandPath())
				}
				e.admin = true
			}
			return run(args)
		},
	}
}

// adminFlag reports whether args ask for admin explicitly (-a or --admin, before any "--").
func adminFlag(args []string) bool {
	for _, a := range args {
		switch a {
		case "--":
			return false
		case "-a", "--admin", "-a=true", "--admin=true":
			return true
		}
	}
	return false
}

func (e *env) watch(args []string) error {
	if len(args) > 0 && args[0] == "add" {
		return e.watchAdd(args[1:])
	}
	if len(args) > 0 && args[0] == "list" {
		return simple(e, "watch list", args[1:], proto.VerbWatchList, printTimers)
	}
	if len(args) == 2 && args[0] == "rm" {
		return do(e, proto.VerbWatchRemove, core.TimerRemoveArgs{ID: args[1]}, func(w io.Writer, t core.Timer) {
			printTimers(w, []core.Timer{t})
		})
	}
	return fmt.Errorf("%w: watch add|list|rm <id>", errUsage)
}

// alias gives c another name.
func alias(c *cobra.Command, names ...string) *cobra.Command {
	c.Aliases = names
	return c
}
