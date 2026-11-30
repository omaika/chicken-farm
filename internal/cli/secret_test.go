package cli

import (
	"io"
	"os"
	"testing"
)

// A secret piped in (printf or echo) is stored without the newline that ends it: a token with a
// newline in it fails at the provider, far from here.
func TestPipedSecretLosesItsNewline(t *testing.T) {
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	go func() { w.WriteString("sk-ant-oat01-abc\r\n"); w.Close() }()
	got, err := readSecret(r, io.Discard, "x")
	if err != nil || got != "sk-ant-oat01-abc" {
		t.Fatalf("readSecret = %q, %v", got, err)
	}
}
