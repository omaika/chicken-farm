package local

import (
	"errors"
	"fmt"
	"strings"

	"github.com/zalando/go-keyring"
)

// A profile env value keyring:<name> is a secret kept in the OS keyring (macOS Keychain, Windows
// Credential Manager, the Secret Service on Linux) under service <name> and account
// SecretAccount, not in the profile file. It is read when a run starts and goes only into the
// worker's environment.
const (
	secretPrefix  = "keyring:"
	SecretAccount = "piggery"
)

// SetSecret stores value under name (piggery secret set), replacing what was there.
func SetSecret(name, value string) error {
	if name == "" {
		return errors.New("a secret needs a name")
	}
	return keyring.Set(name, SecretAccount, value)
}

// DeleteSecret removes the secret name (piggery secret rm); false when there was none.
func DeleteSecret(name string) (bool, error) {
	err := keyring.Delete(name, SecretAccount)
	if errors.Is(err, keyring.ErrNotFound) {
		return false, nil
	}
	return err == nil, err
}

// resolveEnv is env with every keyring:<name> value replaced by its secret. A secret that is
// missing or cannot be read fails the run: a worker started without its credentials would fail
// later and less clearly. Errors name the key and the secret, never a value.
func resolveEnv(env []string) ([]string, error) {
	out := make([]string, len(env))
	for i, kv := range env {
		k, v, _ := strings.Cut(kv, "=")
		name, ok := strings.CutPrefix(v, secretPrefix)
		if !ok {
			out[i] = kv
			continue
		}
		if name == "" {
			return nil, fmt.Errorf("profile env %s: keyring: needs a secret name (keyring:<name>)", k)
		}
		secret, err := keyring.Get(name, SecretAccount)
		if errors.Is(err, keyring.ErrNotFound) {
			return nil, fmt.Errorf("profile env %s: no secret %q in the OS keyring; store it with: piggery secret set %s", k, name, name)
		}
		if err != nil {
			return nil, fmt.Errorf("profile env %s: read secret %q from the OS keyring: %w", k, name, err)
		}
		out[i] = k + "=" + secret
	}
	return out, nil
}
