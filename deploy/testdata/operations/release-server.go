package main

import (
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

func main() {
	root := os.Args[1]
	release := func(version string, draft, signed bool) map[string]any {
		archive := "acm_" + version + "_linux_amd64.tar.gz"
		base := "https://github.com/dotaikit/acm/releases/download/v" + version + "/"
		stat, _ := os.Stat(filepath.Join(root, version, archive))
		var size int64
		if stat != nil {
			size = stat.Size()
		}
		assets := []map[string]any{
			{"name": archive, "browser_download_url": base + archive, "size": size},
			{"name": "checksums.txt", "browser_download_url": base + "checksums.txt"},
		}
		if signed {
			for _, name := range []string{"checksums.txt.sig", "checksums.txt.sshsig"} {
				assets = append(assets, map[string]any{"name": name, "browser_download_url": base + name})
			}
		}
		return map[string]any{
			"tag_name": "v" + version, "draft": draft, "prerelease": strings.Contains(version, "-pre."), "assets": assets,
		}
	}
	http.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		mode, _ := os.ReadFile(filepath.Join(root, "mode"))
		log.Printf("fixture HTTPS %s %s", r.Method, r.URL.RequestURI())
		const prefix = "/dotaikit/acm/releases/download/"
		switch {
		case r.URL.Path == "/repos/dotaikit/acm/contents/deploy/withdrawn-versions.txt":
			switch string(mode) {
			case "policy-404":
				http.NotFound(w, r)
				return
			case "policy-500":
				http.Error(w, "fixture outage", http.StatusInternalServerError)
				return
			case "policy-redirect":
				http.Redirect(w, r, "/missing-policy", http.StatusFound)
				return
			case "policy-oversized":
				fmt.Fprint(w, strings.Repeat("#\n", 32769))
				return
			}
			if data, err := os.ReadFile(filepath.Join(root, "withdrawn")); err == nil {
				w.Write(data)
			} else {
				fmt.Fprintln(w, "# no withdrawals")
			}
		case r.URL.Path == "/repos/dotaikit/acm/releases/latest":
			if string(mode) == "no-formal" {
				http.NotFound(w, r)
				return
			}
			json.NewEncoder(w).Encode(release("0.2.0", false, string(mode) != "unsigned-latest"))
		case r.URL.Path == "/repos/dotaikit/acm/releases":
			if string(mode) == "list-outage" {
				http.Error(w, "fixture outage", http.StatusServiceUnavailable)
				return
			}
			onlyUnsigned := string(mode) == "unsigned-history"
			json.NewEncoder(w).Encode([]any{
				release("0.5.0-pre.1", false, false), release("0.4.0-pre.1", true, true),
				release("0.3.0-pre.1", false, !onlyUnsigned),
				release("0.2.0", false, string(mode) != "unsigned-latest"), release("0.1.0", false, !onlyUnsigned),
			})
		case r.URL.Path == "/dotaikit/acm/main/install.sh":
			http.ServeFile(w, r, filepath.Join(root, "install.sh"))
		case strings.HasPrefix(r.URL.Path, prefix):
			version, name, ok := strings.Cut(strings.TrimPrefix(r.URL.Path, prefix), "/")
			version = strings.TrimPrefix(version, "v")
			switch {
			case !ok || (version != "0.1.0" && version != "0.2.0" && version != "0.3.0-pre.1"):
				http.NotFound(w, r)
			case name == "install.sh":
				http.ServeFile(w, r, filepath.Join(root, "install.sh"))
			case name == "checksums.txt" || name == "checksums.txt.sig" || name == "checksums.txt.sshsig":
				switch string(mode) {
				case "missing-signature":
					if name != "checksums.txt" {
						http.NotFound(w, r)
						return
					}
				case "substituted":
					if name == "checksums.txt" {
						name = "substituted.txt"
					}
				case "other-key":
					name = "other-" + name
				case "wrong-version":
					name = strings.Replace(name, "checksums.txt", "wrong-version.txt", 1)
				}
				http.ServeFile(w, r, filepath.Join(root, version, name))
			case name == "acm_"+version+"_linux_amd64.tar.gz":
				switch string(mode) {
				case "withdraw-during-archive":
					if err := os.WriteFile(filepath.Join(root, "withdrawn"), []byte("v"+version+"\n"), 0o600); err != nil {
						http.Error(w, "fixture could not withdraw version", http.StatusInternalServerError)
						return
					}
				case "policy-error-during-archive":
					if err := os.WriteFile(filepath.Join(root, "mode"), []byte("policy-500"), 0o600); err != nil {
						http.Error(w, "fixture could not change policy response", http.StatusInternalServerError)
						return
					}
				}
				if string(mode) == "bad-checksum" || string(mode) == "substituted" {
					name = "substituted.tar.gz"
				}
				http.ServeFile(w, r, filepath.Join(root, version, name))
			default:
				http.NotFound(w, r)
			}
		default:
			http.NotFound(w, r)
		}
	})
	log.Fatal(http.ListenAndServeTLS("127.0.0.1:443", filepath.Join(root, "cert.pem"), filepath.Join(root, "key.pem"), nil))
}
