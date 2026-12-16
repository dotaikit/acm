package core

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"sort"
	"strings"
	"time"

	"acm/internal/cliout"
)

var writeSwitchFile = writeFileAtomic

type switchFileSnapshot struct {
	path    string
	data    []byte
	existed bool
	mode    os.FileMode
	symlink string
}

func snapshotSwitchFiles(paths []string) ([]switchFileSnapshot, error) {
	files := make([]switchFileSnapshot, 0, len(paths))
	for _, path := range paths {
		info, err := os.Lstat(path)
		if errors.Is(err, os.ErrNotExist) {
			files = append(files, switchFileSnapshot{path: path})
			continue
		}
		if err != nil {
			return nil, err
		}
		if info.Mode()&os.ModeSymlink != 0 {
			target, err := os.Readlink(path)
			if err != nil {
				return nil, err
			}
			files = append(files, switchFileSnapshot{path: path, existed: true, symlink: target})
			continue
		}
		if !info.Mode().IsRegular() {
			return nil, invalidAccountFile(path)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return nil, accountAccessError(path)
		}
		files = append(files, switchFileSnapshot{path: path, data: data, existed: true, mode: info.Mode().Perm()})
	}
	return files, nil
}

func restoreSwitchFiles(files []switchFileSnapshot) error {
	var first error
	for _, file := range files {
		var err error
		if !file.existed {
			err = removeSwitchPath(file.path)
		} else if file.symlink != "" {
			if err = removeSwitchPath(file.path); err == nil {
				if err = os.Symlink(file.symlink, file.path); err == nil {
					err = syncSwitchParent(file.path)
				}
			}
		} else {
			mode := file.mode
			if mode == 0 || clientCredentialFile(file.path) {
				mode = 0o600
			}
			err = writeFileAtomic(file.path, file.data, mode)
		}
		if err != nil && first == nil {
			first = err
		}
	}
	return first
}

var syncSwitchDirectory = func(dir string) error {
	if runtime.GOOS == "windows" {
		return nil
	}
	return syncUpgradeDirectory(dir)
}

type switchSyncError struct{ error }

func syncSwitchParent(path string) error {
	dir := filepath.Dir(path)
	if err := syncSwitchDirectory(dir); err != nil && !errors.Is(err, os.ErrNotExist) {
		return switchSyncError{errors.New("could not sync " + dir + ": " + err.Error())}
	}
	return nil
}

// Sync the directory and each parent entry up to and including home.
// Replays do this even for existing directories: a previous process may
// have created an entry and stopped before its parent was synced.
func syncSwitchDirChain(home, dir string) error {
	home, dir = filepath.Clean(home), filepath.Clean(dir)
	rel, err := filepath.Rel(home, dir)
	if err != nil || !filepath.IsLocal(rel) {
		return fmt.Errorf("directory %q is outside %q", dir, home)
	}
	for {
		if err := syncSwitchDirectory(dir); err != nil && !errors.Is(err, os.ErrNotExist) {
			return switchSyncError{fmt.Errorf("could not sync %s: %w", dir, err)}
		}
		if dir == home {
			return nil
		}
		dir = filepath.Dir(dir)
	}
}

func removeSwitchPath(path string) error {
	if err := unlinkSwitchPath(path); err != nil {
		return err
	}
	// Replay must also sync a deletion that happened before an earlier
	// process could make it durable.
	return syncSwitchParent(path)
}

func unlinkSwitchPath(path string) error {
	err := os.Remove(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

func noteBackup(message, backup string) string {
	if backup == "" {
		return message
	}
	return "backed up: " + cliout.Text(backup) + "\n" + message
}

func backupLiveSwitchFiles(home, client string, files []string) (string, error) {
	dir := filepath.Join(home, ".acm", "backups", "switch", client, time.Now().UTC().Format("20060102T150405.000000000Z"))
	parent := filepath.Dir(dir)
	stage := ""
	defer func() {
		if stage != "" {
			_ = os.RemoveAll(stage)
		}
	}()
	for _, path := range files {
		_, err := os.Lstat(path)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return "", err
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return "", err
		}
		if stage == "" {
			if err := makeAcmDir(home, parent); err != nil {
				return "", err
			}
			stage, err = os.MkdirTemp(parent, ".backup-*")
			if err != nil {
				return "", err
			}
		}
		if err := replaceFileAtomic(filepath.Join(stage, filepath.Base(path)), data, 0o600); err != nil {
			return "", err
		}
	}
	if stage == "" {
		return "", nil
	}
	if err := syncSwitchDirChain(home, stage); err != nil {
		return "", err
	}
	if err := os.Rename(stage, dir); err != nil {
		return "", err
	}
	stage = ""
	if err := syncSwitchParent(dir); err != nil {
		return "", err
	}
	pruneSwitchBackups(parent)
	return dir, nil
}

// switchBackupsKept is how many switch backups acm keeps per client.
const switchBackupsKept = 20

// pruneSwitchBackups keeps the newest switchBackupsKept backups in a
// client's backups/switch directory. The names are UTC stamps, so they sort
// by time. Removed configs live elsewhere and are never pruned. A failure
// here leaves extra backups and is not reported.
func pruneSwitchBackups(dir string) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	var stamps []string
	for _, entry := range entries {
		if entry.IsDir() && !strings.HasPrefix(entry.Name(), ".") {
			stamps = append(stamps, entry.Name())
		}
	}
	sort.Strings(stamps)
	for len(stamps) > switchBackupsKept {
		if os.RemoveAll(filepath.Join(dir, stamps[0])) == nil {
			_ = syncSwitchParent(filepath.Join(dir, stamps[0]))
		}
		stamps = stamps[1:]
	}
}

// stackAbsorbRefresh takes in a whole credential file the client rewrote for
// the same account (a token refresh). The new file goes into the current
// config's draft, or stays as base when the config does not set the file, and
// becomes the recorded value. It is then neither an unsaved edit nor put back
// by restore. A file for another account is left for the user to review.
func stackAbsorbRefresh(home string, spec switchClientSpec) error {
	state, err := loadStackState(home, spec.id)
	if err != nil || state.Name == "" {
		return nil
	}
	changed := false
	for _, file := range spec.files {
		if !stackWholeFile(spec.id, file) {
			continue
		}
		id := accountKeyID(file, stackWholeKey)
		seen, had := state.Seen[id]
		if !had || slices.Contains(state.Released, id) {
			continue
		}
		live, err := readAccountFile(filepath.Join(home, spec.liveDir, file), false)
		if err != nil {
			return err
		}
		if len(live) == 0 || string(live) == seen || !sameCredentialAccount(spec.id, live, []byte(seen)) {
			continue
		}
		seenKeys, _ := jsonObject([]byte(seen))
		liveKeys, _ := jsonObject(live)
		if missingJSONKeys(seenKeys, liveKeys) {
			continue
		}
		config, ok := findSwitchConfig(home, spec, state.Name)
		if !ok {
			return nil
		}
		draftPath := filepath.Join(config.Dir, file)
		draft, err := readAccountFile(draftPath, false)
		if err != nil {
			return err
		}
		if len(draft) > 0 {
			if string(draft) != seen && !sameCredentialAccount(spec.id, live, draft) {
				continue
			}
			draftKeys, _ := jsonObject(draft)
			if missingJSONKeys(draftKeys, liveKeys) {
				continue
			}
		}
		// Back up only accepted refreshes. A skipped refresh will be
		// reconsidered on every read until the user resolves it.
		if _, err := backupLiveSwitchFiles(home, spec.id, []string{filepath.Join(home, spec.liveDir, file)}); err != nil {
			return err
		}
		if len(draft) > 0 && !bytes.Equal(draft, live) {
			if _, err := backupConfigFile(home, spec.id, config.Name, draftPath); err != nil {
				return err
			}
			if err := writeAcmFile(home, draftPath, live, 0o600); err != nil {
				return err
			}
		}
		state.Seen[id] = string(live)
		changed = true
	}
	if !changed {
		return nil
	}
	return saveStackState(home, spec.id, state)
}

func sameCredentialAccount(client string, live, saved []byte) bool {
	switch client {
	case "codex":
		return sameCodexIdentity(live, saved)
	case "gemini", "grok":
		return sameAccountIdentity(client, live, saved)
	default:
		return false
	}
}

// An account or email match cannot override a different user. Gemini
// credentials can identify the user in the ID token as well as at the root.
func sameAccountIdentity(client string, live, saved []byte) bool {
	left, okL := jsonObject(live)
	right, okR := jsonObject(saved)
	if !okL || !okR {
		return false
	}
	matched, conflict := credentialIDs(left, right, "account_id", "user_id", "sub", "email")
	if conflict || client != "gemini" {
		return matched && !conflict
	}
	claimsL := jwtClaims(jsonString(left, "id_token"))
	claimsR := jwtClaims(jsonString(right, "id_token"))
	tokenMatch, conflict := credentialIDs(claimsL, claimsR, "sub", "email", "user_id", "account_id")
	return !conflict && (matched || tokenMatch)
}

// Compare every identifier present in both copies before accepting a match.
// Number tokens retain their original text, even for IDs above 2^53.
func credentialIDs(left, right map[string]any, keys ...string) (matched, conflict bool) {
	for _, key := range keys {
		l, r := left[key], right[key]
		if l == nil || r == nil || l == "" || r == "" {
			continue
		}
		switch l.(type) {
		case string, json.Number:
			if l != r {
				return false, true
			}
			matched = true
		default:
			return false, true
		}
	}
	return matched, false
}

func jwtClaims(token string) map[string]any {
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return nil
	}
	payload, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(parts[1], "="))
	if err != nil {
		return nil
	}
	claims, _ := jsonObject(payload)
	return claims
}

// writeBackRefreshedAccount covers clients switched before the applied
// record existed; with a record, stackAbsorbRefresh does this on entry.
func writeBackRefreshedAccount(home string, spec switchClientSpec) error {
	if stackCurrentName(home, spec.id) != "" {
		return nil
	}
	name := readActiveName(home, spec.id)
	if name == "" {
		return nil
	}
	config, ok := findSwitchConfig(home, spec, name)
	if !ok {
		return nil
	}
	liveDir := filepath.Join(home, spec.liveDir)
	backup := func(path string) error {
		_, err := backupConfigFile(home, spec.id, config.Name, path)
		return err
	}
	for _, file := range spec.files {
		if stackWholeFile(spec.id, file) {
			return writeBackIfSameIdentity(home, filepath.Join(liveDir, file), filepath.Join(config.Dir, file), func(live, saved []byte) bool {
				return sameCredentialAccount(spec.id, live, saved)
			}, backup)
		}
	}
	return nil
}

// backupConfigFile copies a saved config's file to
// ~/.acm/backups/configs/<client>/<name>/<time>/ before acm rewrites it.
func backupConfigFile(home, client, name, path string) (string, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	dir := filepath.Join(home, ".acm", "backups", "configs", client, name, time.Now().UTC().Format("20060102T150405.000000000Z"))
	if err := makeAcmDir(home, dir); err != nil {
		return "", err
	}
	if err := replaceFileAtomic(filepath.Join(dir, filepath.Base(path)), data, 0o600); err != nil {
		return "", err
	}
	if err := syncSwitchDirChain(home, dir); err != nil {
		return "", err
	}
	return dir, nil
}

func writeBackIfSameIdentity(home, livePath, savedPath string, same func([]byte, []byte) bool, backup func(string) error) error {
	live, err := os.ReadFile(livePath)
	if err != nil {
		return nil
	}
	saved, err := os.ReadFile(savedPath)
	if err != nil {
		return nil
	}
	if bytes.Equal(live, saved) || !same(live, saved) {
		return nil
	}
	savedKeys, _ := jsonObject(saved)
	liveKeys, _ := jsonObject(live)
	if missingJSONKeys(savedKeys, liveKeys) {
		return nil
	}
	if err := backup(savedPath); err != nil {
		return err
	}
	return writeAcmFile(home, savedPath, live, 0o600)
}

// sameCodexIdentity decides whether a rewritten auth.json is the same
// account. A key only proves identity for a key-only login. If tokens are
// present, check the user as well as the shared workspace, even after an
// API key was added to the login.
func sameCodexIdentity(live, saved []byte) bool {
	left, okL := jsonObject(live)
	right, okR := jsonObject(saved)
	if !okL || !okR {
		return false
	}
	key := jsonString(left, "OPENAI_API_KEY")
	if key != jsonString(right, "OPENAI_API_KEY") {
		return false
	}
	if left["tokens"] == nil && right["tokens"] == nil {
		_, conflict := credentialIDs(left, right, "account_id", "user_id", "sub")
		return key != "" && !conflict
	}
	leftTokens, _ := left["tokens"].(map[string]any)
	rightTokens, _ := right["tokens"].(map[string]any)
	if leftTokens == nil || rightTokens == nil || !codexIDsAgree(left, right) || !codexIDsAgree(leftTokens, rightTokens) {
		return false
	}
	leftClaims := codexIDTokenClaims(leftTokens)
	rightClaims := codexIDTokenClaims(rightTokens)
	leftAuth, _ := leftClaims["https://api.openai.com/auth"].(map[string]any)
	rightAuth, _ := rightClaims["https://api.openai.com/auth"].(map[string]any)
	if !codexIDsAgree(leftClaims, rightClaims) || !codexIDsAgree(leftAuth, rightAuth) {
		return false
	}
	for _, key := range []string{"chatgpt_user_id", "sub", "email"} {
		l, r := codexClaim(leftClaims, key), codexClaim(rightClaims, key)
		if l == "" && r == "" {
			continue
		}
		return l != "" && l == r
	}
	return false
}

// An identifier present on only one side cannot confirm a token refresh.
// Compare numeric identifiers without rounding and reject non-scalar IDs.
func codexIDsAgree(left, right map[string]any) bool {
	for _, key := range []string{"account_id", "user_id", "sub", "chatgpt_account_id", "chatgpt_user_id"} {
		switch left[key].(type) {
		case nil, string, json.Number:
			if left[key] != right[key] {
				return false
			}
		default:
			return false
		}
	}
	return true
}

func codexIDTokenClaims(tokens map[string]any) map[string]any {
	if claims := jwtClaims(jsonString(tokens, "id_token")); claims != nil {
		return claims
	}
	// Older auth.json files kept the decoded token as an object.
	if object, ok := tokens["id_token"].(map[string]any); ok {
		return object
	}
	return nil
}

// codexClaim reads a claim from the top level of the id_token or from the
// OpenAI auth namespace, where Codex keeps chatgpt_user_id.
func codexClaim(claims map[string]any, key string) string {
	if value := jsonString(claims, key); value != "" {
		return value
	}
	auth, _ := claims["https://api.openai.com/auth"].(map[string]any)
	return jsonString(auth, key)
}

func jsonObject(data []byte) (map[string]any, bool) {
	var value map[string]any
	if decodeJSONNumbers(data, &value) != nil || value == nil {
		return nil, false
	}
	return value, true
}

func jsonString(value map[string]any, key string) string {
	text, _ := value[key].(string)
	return text
}

// atomicBeforeRename runs after the temporary file is complete and synced,
// just before it replaces path. Tests use it to stop a write at that point.
var atomicBeforeRename func(path string) error
var atomicAfterRename func(path string)

// writeFileAtomic writes data to a temporary file in the same directory,
// syncs it, and renames it over path, so a write stopped at any point leaves
// either the old file or the new one, never a truncated file.
func writeFileAtomic(path string, data []byte, mode os.FileMode) error {
	if err := replaceFileAtomic(path, data, mode); err != nil {
		return err
	}
	return syncSwitchParent(path)
}

// replaceFileAtomic syncs the file. Callers that write several entries in
// one directory can sync their parent together before publishing the result.
func replaceFileAtomic(path string, data []byte, mode os.FileMode) error {
	return replaceFileAtomicFrom(filepath.Dir(path), path, data, mode)
}

func replaceFileAtomicFrom(stageDir, path string, data []byte, mode os.FileMode) error {
	if err := os.MkdirAll(stageDir, 0o700); err != nil {
		return err
	}
	temp, err := os.CreateTemp(stageDir, ".acm-*")
	if err != nil {
		return err
	}
	tempName := temp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = temp.Close()
			_ = os.Remove(tempName)
		}
	}()
	// Restrict the temp file before the bytes are written, so a crash cannot
	// leave the contents world-readable when the target is tighter.
	if err := temp.Chmod(mode); err != nil {
		return err
	}
	if _, err := temp.Write(data); err != nil {
		return err
	}
	if err := temp.Sync(); err != nil {
		return err
	}
	if err := temp.Close(); err != nil {
		return err
	}
	if atomicBeforeRename != nil {
		if err := atomicBeforeRename(path); err != nil {
			return err
		}
	}
	if err := os.Rename(tempName, path); err != nil {
		return err
	}
	cleanup = false
	if atomicAfterRename != nil {
		atomicAfterRename(path)
	}
	return nil
}

// Client credential files and newly created files are private (0600).
func clientFileMode(path string) os.FileMode {
	if clientCredentialFile(path) {
		return 0o600
	}
	if info, err := os.Stat(path); err == nil && info.Mode().IsRegular() {
		return info.Mode().Perm()
	}
	return 0o600
}

func clientCredentialFile(path string) bool {
	switch filepath.Base(path) {
	case "auth.json", ".credentials.json", "credentials.json", ".env", "oauth_creds.json":
		return true
	case "settings.json":
		return filepath.Base(filepath.Dir(path)) == ".claude"
	case "config.toml":
		dir := filepath.Base(filepath.Dir(path))
		return dir == ".codex" || dir == ".grok"
	default:
		return false
	}
}

func clientFileNeedsModeRepair(path string) bool {
	// Windows reports synthetic POSIX mode bits. Its actual access rules
	// come from the file's ACL.
	if runtime.GOOS == "windows" || !clientCredentialFile(path) {
		return false
	}
	info, err := os.Lstat(path)
	return err == nil && info.Mode().IsRegular() && info.Mode() != 0o600
}

func writeClientFile(path string, data []byte) error {
	return writeSwitchFile(path, data, clientFileMode(path))
}
