package cli

import (
	"fmt"
	"io"
	"net/http"
	"os/exec"

	"acm/internal/core"
)

// schemaRuntime fetches schemas for 'acm schema update', the only command
// that fetches them. HTTP requests time out after core.MetadataTimeout. A
// command source is printed on stderr before it runs.
func schemaRuntime(options Options, stderr io.Writer) core.SchemaRuntime {
	if options.Schema.Get != nil || options.Schema.Command != nil {
		runtime := options.Schema
		if runtime.Command != nil {
			run := runtime.Command
			runtime.Command = func(line string) (string, error) {
				fmt.Fprintln(stderr, "acm: running schema command: "+line)
				return run(line)
			}
		}
		return runtime
	}
	client := &http.Client{Timeout: core.MetadataTimeout}
	return core.SchemaRuntime{
		Get: func(url string) ([]byte, string, error) {
			response, err := client.Get(url)
			if err != nil {
				return nil, "", err
			}
			defer response.Body.Close()
			body, err := io.ReadAll(io.LimitReader(response.Body, 16<<20))
			if err != nil {
				return nil, "", err
			}
			if response.StatusCode != http.StatusOK {
				return nil, "", fmt.Errorf("GET %s returned %s", url, response.Status)
			}
			return body, response.Header.Get("ETag"), nil
		},
		Command: func(line string) (string, error) {
			fmt.Fprintln(stderr, "acm: running schema command: "+line)
			command := exec.Command("sh", "-c", line)
			out, err := command.Output()
			return string(out), err
		},
	}
}
