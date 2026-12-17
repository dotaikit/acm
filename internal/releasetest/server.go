package releasetest

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TarGzip(t testing.TB, path string, binary []byte) []byte {
	t.Helper()
	var buffer bytes.Buffer
	gzipWriter := gzip.NewWriter(&buffer)
	tarWriter := tar.NewWriter(gzipWriter)
	if err := tarWriter.WriteHeader(&tar.Header{
		Name: path,
		Mode: 0o755,
		Size: int64(len(binary)),
	}); err != nil {
		t.Fatalf("write tar header: %v", err)
	}
	if _, err := tarWriter.Write(binary); err != nil {
		t.Fatalf("write tar body: %v", err)
	}
	if err := tarWriter.Close(); err != nil {
		t.Fatalf("close tar: %v", err)
	}
	if err := gzipWriter.Close(); err != nil {
		t.Fatalf("close gzip: %v", err)
	}
	return buffer.Bytes()
}

type Asset struct {
	Name string
	Data []byte
}

// NewServer signs a Linux release. An empty checksum uses the actual archive digest.
func NewServer(version string, archive []byte, checksum string, extra ...Asset) *httptest.Server {
	name := fmt.Sprintf("acm_%s_linux_amd64.tar.gz", version)
	if checksum == "" {
		checksum = fmt.Sprintf("%x", sha256.Sum256(archive))
	}
	manifest := Manifest(version, checksum, name)
	assets := append([]Asset{{name, archive}}, extra...)
	assets = append(assets, Asset{"checksums.txt", manifest}, Asset{"checksums.txt.sig", Sign(manifest)})
	return httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		const assetsPath = "/repos/dotaikit/acm/releases/assets/"
		switch r.URL.Path {
		case "/repos/dotaikit/acm/releases/latest":
			fmt.Fprintf(w, `{"draft":false,"tag_name":%q,"prerelease":false,"assets":[`, "v"+version)
			for i, asset := range assets {
				fmt.Fprintf(w, `{"name":%q,"url":"https://%s%s%d"},`, asset.Name, r.Host, assetsPath, i+1)
			}
			fmt.Fprintf(w, `{"name":"checksums.txt.sshsig","url":"https://%s%s%d"}]}`, r.Host, assetsPath, len(assets)+1)
		case "/repos/dotaikit/acm/releases":
			fmt.Fprintf(w, `[{"draft":false,"tag_name":%q,"prerelease":false}]`, "v"+version)
		default:
			if r.Header.Get("Accept") != "application/octet-stream" {
				http.Error(w, "expected an asset download", http.StatusNotAcceptable)
				return
			}
			for i, asset := range assets {
				if r.URL.Path == fmt.Sprintf("%s%d", assetsPath, i+1) {
					_, _ = w.Write(asset.Data)
					return
				}
			}
			http.NotFound(w, r)
		}
	}))
}
