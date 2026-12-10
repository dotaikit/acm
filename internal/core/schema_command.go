package core

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"time"
)

func RunSchemaCommand(ctx context.Context, script string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, MetadataTimeout)
	defer cancel()
	command := exec.CommandContext(ctx, "sh", "-s")
	command.Stdin = strings.NewReader(script)
	setChildProcessGroup(command)
	command.WaitDelay = time.Second
	output := schemaCommandOutput{cancel: cancel}
	command.Stdout = &output
	err := command.Run()
	if err != nil && command.Process != nil {
		// WaitDelay can fire after the shell exits with children still in its group.
		_ = command.Cancel()
	}
	switch {
	case output.oversize:
		return "", fmt.Errorf("schema command output exceeds the %d byte limit", SchemaSizeLimit)
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		return "", errors.New("schema command exceeded its deadline")
	case err != nil:
		return "", fmt.Errorf("schema command failed: %w", err)
	}
	return output.buffer.String(), nil
}

type schemaCommandOutput struct {
	buffer   bytes.Buffer
	cancel   context.CancelFunc
	oversize bool
}

func (output *schemaCommandOutput) Write(data []byte) (int, error) {
	if len(data) > SchemaSizeLimit-output.buffer.Len() {
		output.oversize = true
		output.cancel()
		return 0, errors.New("schema command output limit exceeded")
	}
	return output.buffer.Write(data)
}
