package auth

import (
	"errors"
	"io"
	"os"
	"strings"
	"testing"
)

func TestTerminalRefusesNonTTY(t *testing.T) {
	input, output, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer input.Close()
	defer output.Close()
	var prompt strings.Builder
	terminal := OSTerminal{Input: input, Output: &prompt}
	if value, err := terminal.ReadSecret("fixture prompt"); !errors.Is(err, ErrHumanRequired) || value != "" || prompt.Len() != 0 {
		t.Fatal("non-TTY terminal prompted or accepted input")
	}
}

func TestRawTerminalSecretInput(t *testing.T) {
	for _, test := range []struct {
		name, input, want string
		wantErr           error
	}{
		{name: "unicode backspace", input: "firsté\x7f!\r", want: "first!"},
		{name: "clear input", input: "discard\x15valid\n", want: "valid"},
		{name: "interrupted input", input: "discard\x03", wantErr: errTerminalInterrupted},
		{name: "unfinished input", input: "discard", wantErr: io.EOF},
		{name: "oversized line", input: strings.Repeat("x", maximumSecretInputBytes+1) + "\n", wantErr: ErrInputInvalid},
		{name: "oversized EOF", input: strings.Repeat("x", maximumSecretInputBytes), wantErr: ErrInputInvalid},
		{name: "clear oversized line", input: strings.Repeat("x", maximumSecretInputBytes) + "\x15valid\n", want: "valid"},
	} {
		t.Run(test.name, func(t *testing.T) {
			value, err := readRawSecret(strings.NewReader(test.input))
			if !errors.Is(err, test.wantErr) || string(value) != test.want {
				t.Error("unexpected terminal input result")
			}
		})
	}
}
