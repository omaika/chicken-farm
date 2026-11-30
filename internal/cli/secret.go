package cli

import (
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/charmbracelet/x/term"

	"github.com/sting8k/piggery/internal/driver/local"
)

// secretSet stores a secret in the OS keyring under name, read from the terminal without echo or
// from piped stdin, so it is never an argument (shell history, ps). A harness profile then names
// it in env as KEY=keyring:<name>.
func (e *env) secretSet(args []string) error {
	pos, err := parse(e.flags("secret set"), args)
	if err != nil {
		return err
	}
	if len(pos) != 1 {
		return fmt.Errorf("%w: secret set <name> (the value is read from the terminal or stdin)", errUsage)
	}
	value, err := readSecret(os.Stdin, os.Stderr, pos[0])
	if err != nil {
		return err
	}
	if value == "" {
		return fmt.Errorf("empty secret: nothing stored")
	}
	if err := local.SetSecret(pos[0], value); err != nil {
		return fmt.Errorf("store %s in the OS keyring: %w", pos[0], err)
	}
	fmt.Fprintf(e.stdout, "stored %s in the OS keyring; in a harness profile: \"env\": [\"KEY=keyring:%s\"]\n", pos[0], pos[0])
	return nil
}

func (e *env) secretRm(args []string) error {
	pos, err := parse(e.flags("secret rm"), args)
	if err != nil {
		return err
	}
	if len(pos) != 1 {
		return fmt.Errorf("%w: secret rm <name>", errUsage)
	}
	found, err := local.DeleteSecret(pos[0])
	if err != nil {
		return fmt.Errorf("remove %s from the OS keyring: %w", pos[0], err)
	}
	if !found {
		fmt.Fprintf(e.stdout, "no secret %s\n", pos[0])
		return nil
	}
	fmt.Fprintf(e.stdout, "removed %s\n", pos[0])
	return nil
}

// readSecret reads one secret: typed at a terminal (prompt on w, nothing echoed), else all of in.
// Surrounding whitespace goes: a piped value usually ends in a newline that is not part of it.
func readSecret(in *os.File, w io.Writer, name string) (string, error) {
	if term.IsTerminal(in.Fd()) {
		fmt.Fprintf(w, "secret for %s (not shown): ", name)
		b, err := term.ReadPassword(in.Fd())
		fmt.Fprintln(w)
		return strings.TrimSpace(string(b)), err
	}
	b, err := io.ReadAll(in)
	return strings.TrimSpace(string(b)), err
}
