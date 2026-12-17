package main

import (
	"encoding/json"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

func main() {
	root := os.Args[1]
	const assetsPath = "/repos/dotaikit/acm/releases/assets/"
	const prefix = "/dotaikit/acm/releases/download/"
	versions := []string{"0.1.0", "0.2.0", "0.3.0-pre.1", "0.4.0-pre.1", "0.5.0-pre.1"}
	paths := make(map[string]string)
	urls := make(map[string]string)
	for _, version := range versions {
		for _, name := range []string{"acm_" + version + "_linux_amd64.tar.gz", "checksums.txt", "checksums.txt.sig", "checksums.txt.sshsig"} {
			path := prefix + "v" + version + "/" + name
			api := assetsPath + strconv.Itoa(len(paths)+1)
			paths[api] = path
			urls[path] = "https://api.github.com" + api
		}
	}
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
		for _, asset := range assets {
			asset["url"] = urls[prefix+"v"+version+"/"+asset["name"].(string)]
		}
		return map[string]any{
			"tag_name": "v" + version, "draft": draft, "prerelease": strings.Contains(version, "-pre."), "assets": assets,
		}
	}
	http.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		mode, _ := os.ReadFile(filepath.Join(root, "mode"))
		log.Printf("fixture HTTPS %s %s", r.Method, r.URL.RequestURI())
		if path, ok := paths[r.URL.Path]; ok {
			if r.Host != "api.github.com" || r.Header.Get("Accept") != "application/octet-stream" {
				http.Error(w, "expected API asset request", http.StatusNotAcceptable)
				return
			}
			r.URL.Path = path
		}
		switch {
		case r.URL.Path == "/repos/dotaikit/acm/releases/latest":
			if string(mode) == "no-formal" {
				http.NotFound(w, r)
				return
			}
			json.NewEncoder(w).Encode(release("0.2.0", false, string(mode) != "unsigned-latest" && string(mode) != "unsigned-history"))
		case r.URL.Path == "/repos/dotaikit/acm/releases":
			if string(mode) == "list-outage" {
				http.Error(w, "fixture outage", http.StatusServiceUnavailable)
				return
			}
			onlyUnsigned := string(mode) == "unsigned-history"
			json.NewEncoder(w).Encode([]any{
				release("0.5.0-pre.1", false, false), release("0.4.0-pre.1", true, true),
				release("0.3.0-pre.1", false, !onlyUnsigned),
				release("0.2.0", false, string(mode) != "unsigned-latest" && !onlyUnsigned), release("0.1.0", false, !onlyUnsigned),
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
