package main

import (
	"debug/macho"
	"errors"
	"fmt"
	"os"
)

func main() {
	if len(os.Args) != 2 {
		fmt.Fprintln(os.Stderr, "usage: check-macho-uuid BINARY")
		os.Exit(2)
	}
	path := os.Args[1]
	if err := checkUUID(path); err != nil {
		fmt.Fprintf(os.Stderr, "%s: %v\n", path, err)
		os.Exit(1)
	}
	fmt.Printf("%s: LC_UUID present\n", path)
}

func checkUUID(path string) error {
	const (
		lcUUID          = 0x1b
		uuidCommandSize = 24 // Command ID, size, and the 16-byte UUID.
	)
	file, err := macho.Open(path)
	if err != nil {
		return err
	}
	defer file.Close()

	for _, load := range file.Loads {
		raw := load.Raw()
		if file.ByteOrder.Uint32(raw) == lcUUID {
			if len(raw) != uuidCommandSize {
				return fmt.Errorf("invalid LC_UUID command size %d", len(raw))
			}
			return nil
		}
	}
	return errors.New("missing LC_UUID load command")
}
