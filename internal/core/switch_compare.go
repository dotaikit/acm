package core

import (
	"fmt"
	"reflect"
	"strings"
)

type ConfigComparison struct {
	Client        string          `json:"client"`
	A             string          `json:"a"`
	B             string          `json:"b"`
	AccountFields []ComparedField `json:"account_fields"`
	OtherFields   []ComparedField `json:"other_fields"`
	Aligned       bool            `json:"aligned"`
}

type ComparedField struct {
	File   string `json:"file"`
	Key    string `json:"key"`
	A      string `json:"a"`
	B      string `json:"b"`
	Secret bool   `json:"secret"`
	Same   bool   `json:"same"`
}

func CompareSavedConfigs(home, client, a, b string, keep []string) (ConfigComparison, error) {
	spec, unlock, err := beginInspection(home, client, a, b)
	if err != nil {
		return ConfigComparison{}, err
	}
	defer unlock()
	custom, err := inspectionCustomFields(home, client)
	if err != nil {
		return ConfigComparison{}, err
	}
	left, err := savedInspectionFields(home, spec, a, custom)
	if err != nil {
		return ConfigComparison{}, err
	}
	right, err := savedInspectionFields(home, spec, b, custom)
	if err != nil {
		return ConfigComparison{}, err
	}
	var leftProvider, rightProvider string
	if client == "codex" {
		left, leftProvider = byProviderRole(left)
		right, rightProvider = byProviderRole(right)
	}
	ids, known := map[string]bool{}, map[string]bool{}
	for _, fields := range []map[string]string{left, right} {
		for id := range fields {
			ids[id] = true
			known[keyOf(id)] = true
		}
	}
	extra := map[string]bool{}
	for _, path := range keep {
		if !known[path] || path == stackWholeKey || path == "" {
			return ConfigComparison{}, fail(2, fmt.Sprintf("unknown or invalid --keep path %q", RedactURLs(path)), nothingChanged,
				"Give an exact field path from either config; run 'acm config diff -h' for examples")
		}
		extra[path] = true
	}
	out := ConfigComparison{Client: client, A: a, B: b, AccountFields: []ComparedField{}, OtherFields: []ComparedField{}, Aligned: true}
	for _, id := range sortedKeys(ids) {
		file, key := fileOf(id), keyOf(id)
		from, hasA := left[id]
		to, hasB := right[id]
		if !hasA {
			from = deletedAccountKey
		}
		if !hasB {
			to = deletedAccountKey
		}
		account, secret := inspectionClass(client, file, key)
		// A generated label just repeats the selector. Ignore it only when
		// both labels do so, without substituting a value for either one.
		if key == selectedPrefix+"name" && generatedName(from, leftProvider) && generatedName(to, rightProvider) {
			continue
		}
		same := sameInspectionValue(file, from, to)
		if same && !secret {
			continue
		}
		row := ComparedField{File: file, Key: RedactURLs(key), Secret: secret, Same: same}
		row.A = comparisonValue(file, key, from, secret, leftProvider)
		row.B = comparisonValue(file, key, to, secret, rightProvider)
		if account || extra[key] {
			out.AccountFields = append(out.AccountFields, row)
		} else {
			out.OtherFields = append(out.OtherFields, row)
			out.Aligned = out.Aligned && same
		}
	}
	return out, nil
}

const selectedPrefix = "model_providers.<selected>."

func generatedName(raw, provider string) bool {
	name, ok := tomlEntryValue(raw)
	return ok && name == provider
}

func providerRole(key, provider string) string {
	if provider != "" && strings.HasPrefix(key, "model_providers.") {
		parts := tomlKeySegments(key)
		if len(parts) >= 3 && parts[1] == provider {
			return selectedPrefix + tomlPathText(parts[2:])
		}
	}
	return key
}

func comparisonValue(file, key, raw string, secret bool, provider string) string {
	// The opposite config may carry this side's selected table as an
	// extra. Its own values already participate in the by-role comparison.
	if raw == deletedAccountKey && providerRole(key, provider) != key {
		return "(by role)"
	}
	return inspectionValue(file, key, raw, secret)
}

func byProviderRole(fields map[string]string) (map[string]string, string) {
	value, _ := tomlEntryValue(fields[accountKeyID("config.toml", "model_provider")])
	provider, _ := value.(string)
	if provider == "" {
		return fields, ""
	}
	normalized := make(map[string]string, len(fields))
	var selected string
	for id, raw := range fields {
		key := providerRole(keyOf(id), provider)
		if key != keyOf(id) {
			selected = provider
		}
		normalized[accountKeyID(fileOf(id), key)] = raw
	}
	return normalized, selected
}

// Compare before truncation or redaction. TOML key spelling, quotes and
// whitespace do not make a setting different.
func sameInspectionValue(file, a, b string) bool {
	if a == b {
		return true
	}
	if a == deletedAccountKey || b == deletedAccountKey {
		return false
	}
	switch file {
	case "config.toml":
		if !tomlArrayRaw(a) && !tomlArrayRaw(b) {
			x, okX := tomlEntryValue(a)
			y, okY := tomlEntryValue(b)
			return okX && okY && reflect.DeepEqual(x, y)
		}
	case ".env":
		_, x, okX := envAssignment(a)
		_, y, okY := envAssignment(b)
		return okX && okY && unquoteDisplay(x) == unquoteDisplay(y)
	default:
		if strings.HasSuffix(file, ".json") {
			var x, y any
			return decodeJSONNumbers([]byte(a), &x) == nil && decodeJSONNumbers([]byte(b), &y) == nil && reflect.DeepEqual(x, y)
		}
	}
	return false
}
