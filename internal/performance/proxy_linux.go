package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"strings"
	"sync"
)

type fixtureProxy struct {
	server *httptest.Server
	mu     sync.Mutex
	routes map[string]string
	err    error
	guard  *networkGuard
}

func newFixtureProxy() *fixtureProxy {
	proxy := &fixtureProxy{routes: make(map[string]string)}
	proxy.server = httptest.NewServer(http.HandlerFunc(proxy.serve))
	return proxy
}

func (p *fixtureProxy) start(cmd *exec.Cmd) error {
	if p.guard == nil {
		return cmd.Start()
	}
	return p.guard.start(cmd)
}

func (p *fixtureProxy) reject(reason string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.err == nil {
		p.err = fmt.Errorf("measured child network guard: %s", reason)
	}
}

func (p *fixtureProxy) serve(w http.ResponseWriter, r *http.Request) {
	p.mu.Lock()
	target := p.routes[r.Host]
	p.mu.Unlock()
	if r.Method != http.MethodConnect || target == "" {
		p.reject("a request reached the proxy outside the active network fixtures")
		http.Error(w, "unexpected fixture request", http.StatusBadRequest)
		return
	}
	tunnelFixture(w, target)
}

func (p *fixtureProxy) register(hostname, target string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.routes[hostname+":443"] = target
}

func (p *fixtureProxy) unregister(hostname string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	delete(p.routes, hostname+":443")
}

func (p *fixtureProxy) check() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.err
}

func (p *fixtureProxy) environment(env []string) []string {
	var filtered []string
	for _, entry := range env {
		key, _, _ := strings.Cut(entry, "=")
		switch upper := strings.ToUpper(key); {
		case upper == "NO_PROXY":
			filtered = append(filtered, key+"=")
		case strings.HasSuffix(upper, "_PROXY"):
			filtered = append(filtered, key+"="+p.server.URL)
		default:
			filtered = append(filtered, entry)
		}
	}
	for _, name := range []string{"HTTP_PROXY", "HTTPS_PROXY", "ALL_PROXY", "FTP_PROXY", "http_proxy", "https_proxy", "all_proxy", "ftp_proxy"} {
		filtered = append(filtered, name+"="+p.server.URL)
	}
	return append(filtered, "NO_PROXY=", "no_proxy=")
}
