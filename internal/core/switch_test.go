package core

import (
	"testing"
)

func TestRequireJSONObjectRejectsArraysAndMultipleValues(t *testing.T) {
	if err := requireJSONObject([]byte("{}\n")); err != nil {
		t.Fatal(err)
	}
	if err := requireJSONObject([]byte("[]")); err == nil {
		t.Fatal("array was accepted")
	}
	if err := requireJSONObject([]byte("{}{}")); err == nil {
		t.Fatal("two values were accepted")
	}
}
