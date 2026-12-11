package cli

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"strings"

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
	client := http.Client{Timeout: core.MetadataTimeout}
	if options.schemaClient != nil {
		client = *options.schemaClient
	}
	https := client.Transport
	if https == nil {
		https = http.DefaultTransport
	}
	direct := &http.Transport{DialContext: dialSchemaLoopback, DisableKeepAlives: true}
	client.Transport = schemaTransport{https: https, http: direct}
	client.CheckRedirect = schemaRedirect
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

type schemaTransport struct {
	http, https http.RoundTripper
}

func (transport schemaTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	if err := core.ValidateSchemaSourceURL(request.URL.String()); err != nil {
		return nil, err
	}
	if request.URL.Scheme == "http" {
		return transport.http.RoundTrip(request)
	}
	return transport.https.RoundTrip(request)
}

func dialSchemaLoopback(ctx context.Context, network, address string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(address)
	if err != nil {
		return nil, err
	}
	dialer := net.Dialer{}
	if strings.EqualFold(host, "localhost") {
		connection, err := dialer.DialContext(ctx, network, net.JoinHostPort("127.0.0.1", port))
		if err == nil {
			return connection, nil
		}
		host = "::1"
	}
	ip, err := netip.ParseAddr(host)
	if err != nil || !ip.Unmap().IsLoopback() {
		return nil, fmt.Errorf("schema HTTP connection requires a loopback address")
	}
	return dialer.DialContext(ctx, network, net.JoinHostPort(host, port))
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
