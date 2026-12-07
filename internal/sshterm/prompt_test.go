package sshterm

import (
	"strings"
	"testing"
)

// A password asked by a terminal client is typed once, after its prompt.
func TestPromptAnswerer(t *testing.T) {
	var typed strings.Builder
	a := &promptAnswerer{r: strings.NewReader("SQL*Plus\nEnter pass" + "word: rest Enter password: "), w: &typed, prompt: "Enter password:", answer: "s3cret"}
	buf := make([]byte, 7) // the prompt arrives in pieces
	var out strings.Builder
	for {
		n, err := a.Read(buf)
		out.Write(buf[:n])
		if err != nil {
			break
		}
	}
	if typed.String() != "s3cret\r" || !strings.Contains(out.String(), "Enter password:") {
		t.Fatalf("typed %q, output %q", typed.String(), out.String())
	}
}
