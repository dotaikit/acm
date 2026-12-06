package core

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSchemaUpdateKeepsLastGoodCopyWhenFetchFails(t *testing.T) {
	home := t.TempDir()
	text, err := SchemaImport(home, "claude", "v1", []byte(`{"version":"v1","properties":{"model":{}}}`))
	if err != nil {
		t.Fatal(err)
	}
	if text != "imported claude v1" {
		t.Fatalf("text = %q", text)
	}
	if err := SchemaSetSource(home, "claude", "url", "https://schema.example/claude"); err != nil {
		t.Fatal(err)
	}
	_, err = SchemaUpdate(home, "claude", SchemaRuntime{
		Get: func(url string) ([]byte, string, error) {
			return nil, "", os.ErrPermission
		},
	})
	if err == nil {
		t.Fatal("expected fetch failure")
	}
	data, err := os.ReadFile(filepath.Join(home, ".acm", "schema", "claude", "v1.json"))
	if err != nil || !strings.Contains(string(data), `"version": "v1"`) && !strings.Contains(string(data), `"version":"v1"`) {
		t.Fatalf("previous schema lost: %q %v", data, err)
	}
}

func TestSchemaManualImportDoesNotTouchLiveConfig(t *testing.T) {
	home := t.TempDir()
	mustWrite(t, filepath.Join(home, ".claude", "settings.json"), "{\"permissions\":{\"allow\":[\"Bash(dotai:*)\"]}}\n")
	before, err := os.ReadFile(filepath.Join(home, ".claude", "settings.json"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := SchemaImport(home, "grok", "", []byte(`{"type":"object"}`)); err != nil {
		t.Fatal(err)
	}
	after, err := os.ReadFile(filepath.Join(home, ".claude", "settings.json"))
	if err != nil || string(before) != string(after) {
		t.Fatal("live config changed")
	}
	list, err := SchemaList(home)
	if err != nil || !strings.Contains(list, "grok\tfile\t") {
		t.Fatalf("list = %q %v", list, err)
	}
}
