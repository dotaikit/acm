package core

import (
	"fmt"
	"path/filepath"
	"regexp"
	"strings"
)

// nothingChanged is the usual middle sentence of a failure: the command
// stopped before it wrote anything.
const nothingChanged = "Nothing was changed"

// fail builds a failure in the R12 shape: what failed, whether anything
// changed, and what to run next. The CLI adds the "acm: error: " prefix.
// Every SwitchFailure is built here; a test rejects any other literal.
func fail(code int, what, changed, next string) *SwitchFailure {
	return &SwitchFailure{Code: code, Text: JoinSentences(what, changed, next)}
}

// JoinSentences joins parts into sentences separated by ". ", without a
// final period (the CLI adds it).
func JoinSentences(parts ...string) string {
	var out []string
	for _, part := range parts {
		part = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(part), "."))
		if part != "" {
			out = append(out, part)
		}
	}
	return strings.Join(out, ". ")
}

// changedSentence matches the sentence that says whether anything changed.
var changedSentence = regexp.MustCompile(`^(Nothing was [a-z]+( for [^ ]+)?|Nothing else was changed|Current version kept|The live files (were|are) [a-z ]+|[A-Z][^.]* (was|were) not (changed|saved|written|installed|overwritten|replaced)|[A-Z][^.]* (was|were|is|are) kept( [^.]*)?)$`)

// HasErrorShape reports whether text (with or without "acm: error: " and a
// final period) has the R12 shape: what failed, then a sentence saying
// whether anything changed, then at least one sentence naming the next step.
func HasErrorShape(text string) bool {
	text = strings.TrimPrefix(strings.TrimSpace(text), "acm: error: ")
	text = strings.TrimSuffix(text, ".")
	sentences := strings.Split(text, ". ")
	if len(sentences) < 3 || strings.TrimSpace(sentences[0]) == "" {
		return false
	}
	for i := 1; i < len(sentences)-1; i++ {
		if changedSentence.MatchString(strings.TrimSpace(sentences[i])) {
			return strings.TrimSpace(sentences[len(sentences)-1]) != ""
		}
	}
	return false
}

// configNameRule is the next step of an invalid-name failure.
const configNameRule = "A name starts with a letter, number, or underscore and uses only letters, numbers, dot, underscore, and hyphen"

// missingConfig is the one failure whose text the plan fixes word for word
// (`no <client> config named "<name>". Run 'acm config list <client>'.`), so
// it has no middle sentence. Looking a name up changes nothing.
func missingConfig(client, name string) error {
	return &SwitchFailure{Code: 1, Text: fmt.Sprintf("no %s config named %q. Run 'acm config list %s'", client, name, client)}
}

// MissingConfigText is the text of missingConfig, for the shape test.
func MissingConfigText(client, name string) string {
	return missingConfig(client, name).Error()
}

func configExists(client, name string) error {
	return fail(1, fmt.Sprintf("a %s config named %q already exists", client, name), nothingChanged,
		fmt.Sprintf("Choose another name, or run 'acm config remove %s %s' first", client, name))
}

func savedFileMissing(path string) error {
	return fail(1, path+" was not found in the saved config", nothingChanged,
		"Put the file back, or import the config again with 'acm config import'")
}

func notCurrentConfig(client, name string) error {
	return fail(1, client+"/"+name+" is not the current config", nothingChanged,
		"Run 'acm config status "+client+"' to see the current config")
}

func invalidJournal(home, client, kind string) error {
	return fail(1, "the record of the last "+kind+" is invalid", nothingChanged,
		"Check "+filepath.Join(home, ".acm", "configs", client)+", then delete "+filepath.Join(switchAppliedDir(home, client), stackJournalDir+".json"))
}

func fieldTracked(client, file, key string) error {
	return fail(1, file+" "+key+" is already tracked for "+client, nothingChanged,
		"Run 'acm config field list "+client+"' to see the tracked fields")
}

func fieldOverlaps(client, file, key string) error {
	return fail(1, file+" "+key+" overlaps a field already tracked for "+client, nothingChanged,
		"Run 'acm config field list "+client+"' to see the tracked fields")
}
