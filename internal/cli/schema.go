package cli

import (
	"context"
	"fmt"
	"io"
	"net/http"

	"acm/internal/core"
)

// schemaRuntime fetches schemas for 'acm schema update', the only command
// that fetches them. Both HTTP and command sources have deadlines and caps.
func schemaRuntime(options Options, stderr io.Writer) core.SchemaRuntime {
	if options.Schema.Get != nil || options.Schema.Command != nil {
		runtime := options.Schema
		if runtime.Command != nil {
			run := runtime.Command
			runtime.Command = func(line string) (string, error) {
				fmt.Fprintln(stderr, "acm: running schema command")
				return run(line)
			}
		}
		return runtime
	}
	client := options.schemaClient
	if client == nil {
		client = &http.Client{Timeout: core.MetadataTimeout, CheckRedirect: schemaRedirect}
	}
	return core.SchemaRuntime{
		Get: func(url string) ([]byte, string, error) {
			response, err := client.Get(url)
			if err != nil {
				return nil, "", err
			}
			defer response.Body.Close()
			if response.StatusCode != http.StatusOK {
				return nil, "", fmt.Errorf("schema request returned HTTP %d", response.StatusCode)
			}
			body, err := io.ReadAll(io.LimitReader(response.Body, core.SchemaSizeLimit+1))
			if err != nil {
				return nil, "", err
			}
			return body, response.Header.Get("ETag"), nil
		},
		Command: func(line string) (string, error) {
			fmt.Fprintln(stderr, "acm: running schema command")
			return core.RunSchemaCommand(context.Background(), line)
		},
	}
}

func schemaRedirect(request *http.Request, via []*http.Request) error {
	request.Header.Del("Referer")
	if len(via) >= 10 {
		return fmt.Errorf("stopped after 10 schema redirects")
	}
	if request.URL.Scheme == "http" && (via[0].URL.Scheme == "https" || via[len(via)-1].URL.Scheme == "https") {
		return fmt.Errorf("schema redirect from HTTPS to HTTP was refused")
	}
	return core.ValidateSchemaSourceURL(request.URL.String())
}
