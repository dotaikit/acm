//go:build linux

package main

import (
	"io"
	"os"
	"testing"
)

func TestLaunchTerminalReplies(t *testing.T) {
	const da1 = "\x1b[?1;2c"
	for _, fixture := range []struct {
		name    string
		replies terminalReplies
		want    string
	}{
		{"silent", terminalSilent, ""},
		{"DA1 only", terminalDA1Only, da1 + da1},
		{"mode replies and DA1", terminalModeAware, "\x1b[?0u" + da1 + "\x1b[?1049;2$y" + da1},
	} {
		t.Run(fixture.name, func(t *testing.T) {
			reader, writer, err := os.Pipe()
			if err != nil {
				t.Fatal(err)
			}
			defer reader.Close()
			defer writer.Close()
			pending := ""
			for _, chunk := range []string{"\x1b[?u\x1b[", "cfixture\r\n\x1b[?1049$", "p\x1b[c"} {
				pending += chunk
				pending = pending[replyToTerminalQueries(writer, pending, fixture.replies):]
			}
			if pending != "" {
				t.Fatalf("unconsumed request bytes %q", pending)
			}
			if err := writer.Close(); err != nil {
				t.Fatal(err)
			}
			got, err := io.ReadAll(reader)
			if err != nil || string(got) != fixture.want {
				t.Fatalf("replies = %q, %v, want %q", got, err, fixture.want)
			}
		})
	}
}
