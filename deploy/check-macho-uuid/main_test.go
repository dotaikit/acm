package main

import (
	"debug/macho"
	"encoding/binary"
	"os"
	"path/filepath"
	"testing"
)

func TestCheckUUID(t *testing.T) {
	for _, test := range []struct {
		name    string
		command []uint32
		wantErr string
	}{
		{name: "present", command: []uint32{0x1b, 24, 1, 2, 3, 4}},
		{name: "missing", wantErr: "missing LC_UUID load command"},
		{name: "invalid size", command: []uint32{0x1b, 8}, wantErr: "invalid LC_UUID command size 8"},
	} {
		t.Run(test.name, func(t *testing.T) {
			commands := []uint32{0x2a, 16, 0, 0} // LC_SOURCE_VERSION precedes the optional LC_UUID.
			count := uint32(1)
			if len(test.command) != 0 {
				commands = append(commands, test.command...)
				count++
			}
			// A 64-bit Mach-O executable header followed by the fixture load commands.
			header := []uint32{
				macho.Magic64, uint32(macho.CpuAmd64), 3, uint32(macho.TypeExec),
				count, uint32(len(commands) * 4), 0, 0,
			}
			fixture, err := binary.Append(nil, binary.LittleEndian, append(header, commands...))
			if err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(t.TempDir(), "acm")
			if err := os.WriteFile(path, fixture, 0o600); err != nil {
				t.Fatal(err)
			}
			err = checkUUID(path)
			gotErr := ""
			if err != nil {
				gotErr = err.Error()
			}
			if gotErr != test.wantErr {
				t.Errorf("checkUUID error = %q, want %q", gotErr, test.wantErr)
			}
		})
	}
}
