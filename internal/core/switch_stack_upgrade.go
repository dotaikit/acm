package core

import (
	"path/filepath"
	"slices"
	"strings"
)

// Upgrade under the client lock, before refresh or any comparison. Copying a
// record during rename or rollback must preserve its original format markers.
func upgradeAppliedStack(home string, spec switchClientSpec, state *stackState) error {
	before := *state
	if err := upgradeStackTracking(home, spec, state, nil); err != nil {
		return err
	}
	if state.Name != "" && (state.TOMLArrays != before.TOMLArrays || state.JSONPaths != before.JSONPaths) {
		return saveStackState(home, spec.id, *state)
	}
	return nil
}

func upgradeStackTracking(home string, spec switchClientSpec, state *stackState, projected map[string]string) error {
	switch spec.id {
	case "claude", "gemini":
		if !state.JSONPaths {
			if err := checkLegacyJSONPaths(home, spec, *state, projected); err != nil {
				return err
			}
			state.JSONPaths = true
		}
	case "codex", "grok":
		if !state.TOMLArrays && state.Name != "" {
			if err := upgradeStackArrays(home, spec, state, projected); err != nil {
				return err
			}
			state.TOMLArrays = true
		}
	}
	return nil
}

// Pre.20 left array bodies live even if the saved config had a different
// array. Record what was actually live, without applying either copy to the
// other. A subsequent use can then cover that base with the saved array.
func upgradeStackArrays(home string, spec switchClientSpec, state *stackState, projected map[string]string) error {
	const file = "config.toml"
	read := func(dir string) (map[string]string, error) {
		path := filepath.Join(dir, file)
		if next, ok := projected[path]; ok {
			// validateJournalFiles already checked the projection.
			return parseTomlDoc([]byte(next)), nil
		}
		data, err := readAccountFile(path, false)
		if err != nil {
			return nil, err
		}
		if err := validateAccountFile(path, data); err != nil {
			return nil, err
		}
		return parseTomlDoc(data), nil
	}
	live, err := read(filepath.Join(home, spec.liveDir))
	if err != nil {
		return err
	}
	var saved map[string]string
	if config, ok := findSwitchConfig(home, spec, state.Name); ok {
		saved, err = read(config.Dir)
		if err != nil {
			return err
		}
	}
	// A switch journal can have an empty Next record until replay.
	if state.Seen == nil {
		state.Seen = map[string]string{}
	}
	if state.Covered == nil {
		state.Covered = map[string]string{}
	}
	custom := state.customSet()
	registrations := slices.Concat(state.Custom, state.Released, state.Extra)
	arrays := map[string]bool{}
	for key, raw := range live {
		if tomlArrayRaw(raw) && !clientStateKey(spec.id, file, key) {
			arrays[key] = true
		}
	}
	for key, raw := range saved {
		if tomlArrayRaw(raw) && stackListedKey(spec.id, file, key, custom) {
			arrays[key] = true
		}
	}
	for _, key := range sortedKeys(arrays) {
		id := accountKeyID(file, key)
		// Unmarked builds that already recorded arrays have a real
		// baseline. Never absorb an edit or a deletion of such an array.
		if tomlArrayRaw(state.Seen[id]) || tomlArrayRaw(state.Covered[id]) || state.Seen[id] == deletedAccountKey {
			continue
		}
		tracked := stackListedKey(spec.id, file, key, custom)
		raw, present := live[key]
		_, set := saved[key]
		if (present && !tomlArrayRaw(raw)) || (tracked && set && !tomlArrayRaw(saved[key])) {
			return ambiguousLegacyArray(key)
		}
		path := tomlKeySegments(key)
		for _, other := range registrations {
			if other != id && overlapsLegacyArray(path, other) {
				return ambiguousLegacyArray(key)
			}
		}
		base, covered, err := legacyArrayBase(raw, path, state)
		if err != nil {
			return err
		}
		if present {
			state.Seen[id] = raw
		}
		if covered || (tracked && set && !slices.Contains(state.Released, id)) {
			if !present {
				base = deletedAccountKey
			}
			state.Covered[id] = base
		}
	}
	return nil
}

func ambiguousLegacyArray(key string) error {
	return fail(1, "ambiguous legacy TOML array "+key+" in config.toml", nothingChanged,
		"Back up the live and saved config.toml files, restore the last applied table structure with one matching value per recorded subtable key, then retry")
}

// Array paths use canonical quoting. Older subtable keys can use a different
// spelling for the same segment, including a single-quoted literal dot.
func overlapsLegacyArray(path []string, id string) bool {
	if fileOf(id) != "config.toml" {
		return false
	}
	other := tomlKeySegments(keyOf(id))
	return keyOf(id) == stackWholeKey || tomlPrefixOf(path, other) || tomlPrefixOf(other, path)
}

// Pre.20 resumed tracking at [array.subtable]. A nested assignment can
// therefore have its own preimage. Restore those values in a private copy
// of the array to recover the base, keeping the live copy as Seen.
func legacyArrayBase(raw string, path []string, state *stackState) (string, bool, error) {
	const file = "config.toml"
	nested := map[string]bool{}
	for _, values := range []map[string]string{state.Seen, state.Covered} {
		for id := range values {
			if overlapsLegacyArray(path, id) {
				nested[id] = false
			}
		}
	}
	if len(nested) == 0 {
		return raw, false, nil
	}
	var base strings.Builder
	offset := 0
	covered := false
	for _, table := range scanTomlKeyDocument(raw).tables {
		block := raw[table.headerStart:table.bodyEnd]
		if tomlArrayRaw(block) {
			continue
		}
		writes := map[string]string{}
		var deletes []string
		for name, value := range parseTomlDoc([]byte(block)) {
			id := accountKeyID(file, name)
			if _, ok := nested[id]; !ok {
				continue
			}
			// The old flat key cannot identify an element if repeated.
			if seen, ok := state.Seen[id]; nested[id] || (ok && seen != value) {
				return "", false, ambiguousLegacyArray(tomlPathText(path))
			}
			nested[id] = true
			if before, ok := state.Covered[id]; ok && !(state.Adopted && before == deletedAccountKey) {
				covered = true
				if before == deletedAccountKey {
					deletes = append(deletes, name)
				} else {
					writes[name] = before
				}
			}
		}
		if len(writes)+len(deletes) > 0 {
			out, err := renderTomlDoc([]byte(block), writes, deletes)
			if err != nil {
				return "", false, ambiguousLegacyArray(tomlPathText(path))
			}
			base.WriteString(raw[offset:table.headerStart])
			base.Write(out)
			offset = table.bodyEnd
		}
	}
	for id, found := range nested {
		if !found {
			return "", false, ambiguousLegacyArray(tomlPathText(path))
		}
		delete(state.Seen, id)
		delete(state.Covered, id)
	}
	base.WriteString(raw[offset:])
	return strings.TrimSpace(base.String()), covered, nil
}
