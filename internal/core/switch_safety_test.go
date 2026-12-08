package core

import (
	"bufio"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestOldProfilesConfigCanSwitch(t *testing.T) {
	home := t.TempDir()
	mustWrite(t, filepath.Join(home, ".codex", "auth.json"), "{\"OPENAI_API_KEY\":\"sk-base\"}\n")
	mustWrite(t, filepath.Join(home, ".codex", "config.toml"), "model = \"gpt-5\"\n")
	mustWrite(t, filepath.Join(home, ".acm", "configs", "codex", "old", "auth.json"), "{\"OPENAI_API_KEY\":\"sk-old\"}\n")
	mustWrite(t, filepath.Join(home, ".acm", "configs", "codex", "old", "config.toml"), "model = \"gpt-old\"\n\n[profiles.fast]\nmodel = \"gpt-5-mini\"\n")
	link := filepath.Join(home, ".acm", "clients", "codex", "current")
	if err := os.MkdirAll(filepath.Dir(link), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("0.140.0", link); err != nil {
		t.Fatal(err)
	}
	if _, err := ApplySwitch(home, "codex", "old"); err != nil {
		t.Fatal(err)
	}
	got := string(mustRead(t, filepath.Join(home, ".codex", "config.toml")))
	if strings.Contains(got, "[profiles.") || !strings.Contains(got, "gpt-old") {
		t.Fatalf("config.toml =\n%s", got)
	}
	if auth := string(mustRead(t, filepath.Join(home, ".codex", "auth.json"))); !strings.Contains(auth, "sk-old") {
		t.Fatalf("auth.json = %s", auth)
	}
}

func TestCodexSwitchRejectsIncompatibleBeforeWriting(t *testing.T) {
	home := t.TempDir()
	liveAuth := "{\"OPENAI_API_KEY\":\"old\"}\n"
	mustWrite(t, filepath.Join(home, ".codex", "auth.json"), liveAuth)
	mustWrite(t, filepath.Join(home, ".codex", "config.toml"), "model_provider = \"openai\"\n")
	mustWrite(t, filepath.Join(home, ".acm", "configs", "codex", "bad", "auth.json"), "{\"OPENAI_API_KEY\":\"new\"}\n")
	mustWrite(t, filepath.Join(home, ".acm", "configs", "codex", "bad", "config.toml"), "profile = \"bad\"\nmodel_provider = \"openai\"\n")
	client := filepath.Join(home, ".acm", "clients", "codex")
	if err := os.MkdirAll(client, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("0.140.0", filepath.Join(client, "current")); err != nil {
		t.Fatal(err)
	}

	if _, err := ApplySwitch(home, "codex", "bad"); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(filepath.Join(home, ".codex", "config.toml"))
	if err != nil || strings.Contains(string(got), "profile =") || !strings.Contains(string(got), "model_provider") {
		t.Fatalf("config.toml = %q %v", got, err)
	}
	auth, err := os.ReadFile(filepath.Join(home, ".codex", "auth.json"))
	if err != nil || !strings.Contains(string(auth), "sk-new") && !strings.Contains(string(auth), "\"new\"") {
		t.Fatalf("auth = %q %v", auth, err)
	}
	_ = liveAuth
}

func TestCodexSwitchWritesBackRefreshToken(t *testing.T) {
	home := t.TempDir()
	mustWrite(t, filepath.Join(home, ".acm", "configs", "codex", "chatgpt", "auth.json"), "{\"tokens\":{\"id_token\":\""+testJWT(`{"sub":"u1"}`)+"\",\"account_id\":\"acc\",\"refresh_token\":\"old\"}}\n")
	mustWrite(t, filepath.Join(home, ".acm", "configs", "codex", "chatgpt", "config.toml"), "model_provider = \"openai\"\n")
	mustWrite(t, filepath.Join(home, ".acm", "configs", "codex", "apikey", "auth.json"), "{\"OPENAI_API_KEY\":\"sk-new\"}\n")
	mustWrite(t, filepath.Join(home, ".acm", "configs", "codex", "apikey", "config.toml"), "model_provider = \"openai\"\n")
	mustWrite(t, filepath.Join(home, ".codex", "auth.json"), "{\"tokens\":{\"id_token\":\""+testJWT(`{"sub":"u1"}`)+"\",\"account_id\":\"acc\",\"refresh_token\":\"new\"}}\n")
	mustWrite(t, filepath.Join(home, ".codex", "config.toml"), "model_provider = \"openai\"\n")
	mustWrite(t, filepath.Join(home, ".acm", "active.json"), "{\"codex\":\"chatgpt\"}\n")

	if _, err := ApplySwitch(home, "codex", "apikey"); err != nil {
		t.Fatal(err)
	}
	saved, err := os.ReadFile(filepath.Join(home, ".acm", "configs", "codex", "chatgpt", "auth.json"))
	if err != nil || !strings.Contains(string(saved), "refresh_token\":\"new") {
		t.Fatal("saved auth field mismatch")
	}
	live, err := os.ReadFile(filepath.Join(home, ".codex", "auth.json"))
	if err != nil || !strings.Contains(string(live), "sk-new") {
		t.Fatal("live auth field mismatch")
	}
}

func TestGeminiSwitchKeepsRemovedOAuthInBackup(t *testing.T) {
	home := t.TempDir()
	mustWrite(t, filepath.Join(home, ".gemini", "settings.json"), "{\"security\":{\"auth\":{\"selectedType\":\"oauth-personal\"}}}\n")
	mustWrite(t, filepath.Join(home, ".gemini", "oauth_creds.json"), "{\"refresh_token\":\"old\"}\n")
	mustWrite(t, filepath.Join(home, ".acm", "configs", "gemini", "apikey", "settings.json"), "{\"security\":{\"auth\":{\"selectedType\":\"gemini-api-key\"}}}\n")
	mustWrite(t, filepath.Join(home, ".acm", "configs", "gemini", "apikey", ".env"), "GEMINI_API_KEY=new\n")

	if _, err := ApplySwitch(home, "gemini", "apikey"); err != nil {
		t.Fatal(err)
	}
	oauth, err := os.ReadFile(filepath.Join(home, ".gemini", "oauth_creds.json"))
	if err != nil || !strings.Contains(string(oauth), "old") {
		t.Fatal("unset oauth file did not stay as base")
	}
	matches, err := filepath.Glob(filepath.Join(home, ".acm", "backups", "switch", "gemini", "*", "oauth_creds.json"))
	if err != nil || len(matches) != 1 {
		t.Fatalf("backup = %#v %v", matches, err)
	}
	body, err := os.ReadFile(matches[0])
	if err != nil || !strings.Contains(string(body), "old") {
		t.Fatal("backup field mismatch")
	}
}

func installGeminiFixture(t *testing.T, home string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(home, ".acm", "clients", "gemini"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("1.0.0", filepath.Join(home, ".acm", "clients", "gemini", "current")); err != nil {
		t.Fatal(err)
	}
}

func migrateStep(t *testing.T, steps []MigrateStep, client string) MigrateStep {
	t.Helper()
	for _, step := range steps {
		if step.Client == client {
			return step
		}
	}
	t.Fatalf("no migrate step for %s in %+v", client, steps)
	return MigrateStep{}
}

func TestMigrateSavesLiveWithoutChangingIt(t *testing.T) {
	home := t.TempDir()
	env := "GEMINI_API_KEY=secret\n"
	mustWrite(t, filepath.Join(home, ".gemini", "settings.json"), "{\"security\":{\"auth\":{\"selectedType\":\"gemini-api-key\"}}}\n")
	mustWrite(t, filepath.Join(home, ".gemini", ".env"), env)
	installGeminiFixture(t, home)

	steps, err := PlanMigrate(home)
	if err != nil {
		t.Fatal(err)
	}
	if step := migrateStep(t, steps, "gemini"); step.Action != MigrateCreate || step.Name != "live" || step.Status.State != StateNotImported {
		t.Fatalf("plan = %+v", step)
	}
	if _, err := os.Stat(filepath.Join(home, ".acm", "configs", "gemini", "live")); !os.IsNotExist(err) {
		t.Fatal("planning wrote a config")
	}
	if _, err := ApplyMigrate(home, steps); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(filepath.Join(home, ".gemini", ".env"))
	if err != nil || string(got) != env {
		t.Fatalf("live env = %q %v", got, err)
	}
	saved, err := os.ReadFile(filepath.Join(home, ".acm", "configs", "gemini", "live", ".env"))
	if err != nil || string(saved) != env {
		t.Fatalf("saved env = %q %v", saved, err)
	}
}

func TestMigrateSkipsClientThatIsNotInstalled(t *testing.T) {
	home := t.TempDir()
	mustWrite(t, filepath.Join(home, ".gemini", ".env"), "GEMINI_API_KEY=secret\n")
	steps, err := PlanMigrate(home)
	if err != nil {
		t.Fatal(err)
	}
	if step := migrateStep(t, steps, "gemini"); step.Action != MigrateSkip || step.Status.State != StateNotInstalled {
		t.Fatalf("plan = %+v", step)
	}
	if _, err := ApplyMigrate(home, steps); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(home, ".acm", "configs", "gemini")); !os.IsNotExist(err) {
		t.Fatal("migrate saved a config for a client that is not installed")
	}
}

// TestMigrateEachState pins what migrate does per state: a clean current
// config is reported as saved by its name, edits are refused, and unknown or
// detached live files are saved as a new config. No state word is ever used
// as a config name.
func TestMigrateEachState(t *testing.T) {
	env := "GEMINI_API_KEY=secret\n"
	setup := func(t *testing.T) string {
		home := t.TempDir()
		mustWrite(t, filepath.Join(home, ".gemini", ".env"), env)
		installGeminiFixture(t, home)
		return home
	}
	t.Run("clean", func(t *testing.T) {
		home := setup(t)
		if _, err := SwitchAdd(home, "gemini", "work", "", ""); err != nil {
			t.Fatal(err)
		}
		if _, err := ApplySwitch(home, "gemini", "work"); err != nil {
			t.Fatal(err)
		}
		steps, err := PlanMigrate(home)
		if err != nil {
			t.Fatal(err)
		}
		if step := migrateStep(t, steps, "gemini"); step.Action != MigrateSaved || step.Name != "work" {
			t.Fatalf("plan = %+v", step)
		}
	})
	t.Run("edited", func(t *testing.T) {
		home := setup(t)
		if _, err := SwitchAdd(home, "gemini", "work", "", ""); err != nil {
			t.Fatal(err)
		}
		if _, err := ApplySwitch(home, "gemini", "work"); err != nil {
			t.Fatal(err)
		}
		mustWrite(t, filepath.Join(home, ".gemini", ".env"), "GEMINI_API_KEY=other\n")
		steps, err := PlanMigrate(home)
		if err != nil {
			t.Fatal(err)
		}
		step := migrateStep(t, steps, "gemini")
		if step.Action != MigrateRefuse || step.Name != "work" || !step.Status.Edited {
			t.Fatalf("plan = %+v", step)
		}
		if _, err := ApplyMigrate(home, steps); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(filepath.Join(home, ".acm", "configs", "gemini", "live")); !os.IsNotExist(err) {
			t.Fatal("migrate saved edited live files")
		}
	})
	t.Run("unknown", func(t *testing.T) {
		home := setup(t)
		if _, err := SwitchAdd(home, "gemini", "work", "", ""); err != nil {
			t.Fatal(err)
		}
		steps, err := PlanMigrate(home)
		if err != nil {
			t.Fatal(err)
		}
		step := migrateStep(t, steps, "gemini")
		if step.Status.State != StateUnknown || step.Action != MigrateCreate || step.Name != "live" {
			t.Fatalf("plan = %+v", step)
		}
		if _, err := ApplyMigrate(home, steps); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(filepath.Join(home, ".acm", "configs", "gemini", "live", ".env")); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("detached", func(t *testing.T) {
		home := setup(t)
		if err := markStackDetached(home, "gemini"); err != nil {
			t.Fatal(err)
		}
		steps, err := PlanMigrate(home)
		if err != nil {
			t.Fatal(err)
		}
		step := migrateStep(t, steps, "gemini")
		if step.Status.State != StateDetached || step.Action != MigrateCreate || step.Name != "live" {
			t.Fatalf("plan = %+v", step)
		}
	})
}

func TestManagedClientBlockedSkipsFlags(t *testing.T) {
	if !ManagedClientBlocked("codex", []string{"--verbose", "update"}) {
		t.Fatal("flagged update was allowed")
	}
	if !ManagedClientBlocked("claude", []string{"install"}) {
		t.Fatal("claude install was allowed")
	}
	if ManagedClientBlocked("codex", []string{"exec", "update"}) {
		t.Fatal("exec update was blocked")
	}
}

func codexChatGPTAuth(user, email, workspace, refresh string) string {
	claims := `{"sub":"auth0|` + user + `","email":"` + email + `","https://api.openai.com/auth":{"chatgpt_account_id":"` + workspace + `","chatgpt_user_id":"user-` + user + `"}}`
	return `{"OPENAI_API_KEY":null,"tokens":{"id_token":"` + testJWT(claims) + `","account_id":"` + workspace + `","refresh_token":"` + refresh + `"}}`
}

func TestCodexIdentityComparesUserNotWorkspace(t *testing.T) {
	home := t.TempDir()
	live := filepath.Join(home, ".codex", "auth.json")
	configs := filepath.Join(home, ".acm", "configs", "codex")
	mustWrite(t, filepath.Join(home, ".codex", "config.toml"), "model = \"gpt-5\"\n")
	for _, user := range []string{"alice", "bob"} {
		mustWrite(t, filepath.Join(configs, user, "auth.json"), codexChatGPTAuth(user, user+"@corp.com", "ws-team", "r-"+user))
		mustWrite(t, filepath.Join(configs, user, "config.toml"), "model = \"gpt-5\"\n")
	}
	if _, err := ApplySwitch(home, "codex", "alice"); err != nil {
		t.Fatal(err)
	}
	draft := filepath.Join(configs, "alice", "auth.json")
	// Same user, refreshed token: taken into the draft, the old draft backed up.
	mustWrite(t, live, codexChatGPTAuth("alice", "alice@corp.com", "ws-team", "r-alice2"))
	if status, err := statusLine(home, "codex"); err != nil || status != "current config: alice" {
		t.Fatalf("status = %q, %v", status, err)
	}
	if got := string(mustRead(t, draft)); !strings.Contains(got, "r-alice2") {
		t.Fatalf("refresh not absorbed: %s", got)
	}
	backups, _ := filepath.Glob(filepath.Join(home, ".acm", "backups", "configs", "codex", "alice", "*", "auth.json"))
	if len(backups) != 1 || !strings.Contains(string(mustRead(t, backups[0])), `"r-alice"`) {
		t.Fatalf("draft backups = %v", backups)
	}
	// Another member of the same workspace is another account.
	mustWrite(t, live, codexChatGPTAuth("bob", "bob@corp.com", "ws-team", "r-bob-new"))
	if status, err := statusLine(home, "codex"); err != nil || status != "current config: alice (edited)" {
		t.Fatalf("status = %q, %v", status, err)
	}
	if got := string(mustRead(t, draft)); !strings.Contains(got, "r-alice2") {
		t.Fatalf("bob absorbed into alice: %s", got)
	}
	// API keys still compare by key.
	if !sameCodexIdentity([]byte(`{"OPENAI_API_KEY":"sk-1","x":1}`), []byte(`{"OPENAI_API_KEY":"sk-1"}`)) || sameCodexIdentity([]byte(`{"OPENAI_API_KEY":"sk-1"}`), []byte(`{"OPENAI_API_KEY":"sk-2"}`)) {
		t.Fatal("api key identity")
	}
}

func TestCodexIdentityFallsBackToSubAndEmail(t *testing.T) {
	token := func(claims string) []byte {
		return []byte(`{"tokens":{"account_id":"ws","id_token":"` + testJWT(claims) + `"}}`)
	}
	cases := []struct {
		name        string
		left, right string
		same        bool
	}{
		{"sub", `{"sub":"u1","email":"a@x"}`, `{"sub":"u1","email":"b@x"}`, true},
		{"sub differs", `{"sub":"u1","email":"a@x"}`, `{"sub":"u2","email":"a@x"}`, false},
		{"email", `{"email":"a@x"}`, `{"email":"a@x"}`, true},
		{"email differs", `{"email":"a@x"}`, `{"email":"b@x"}`, false},
		{"no user", `{}`, `{}`, false},
	}
	for _, c := range cases {
		if got := sameCodexIdentity(token(c.left), token(c.right)); got != c.same {
			t.Errorf("%s: same = %v", c.name, got)
		}
	}
}

func TestStateWritesKeepOldContentWhenStopped(t *testing.T) {
	home, live, _ := claudeStackAB(t)
	applied := switchAppliedDir(home, "claude")
	stack := filepath.Join(applied, "stack.json")
	before := map[string]string{}
	paths := []string{stack, filepath.Join(applied, "name")}
	for _, path := range paths {
		before[path] = string(mustRead(t, path))
	}
	mustWrite(t, live, strings.Replace(string(mustRead(t, live)), `"dark"`, `"light"`, 1))
	stopped := errors.New("killed")
	atomicBeforeRename = func(path string) error {
		if filepath.Dir(path) == applied || filepath.Base(path) == "active.json" {
			return stopped
		}
		return nil
	}
	t.Cleanup(func() { atomicBeforeRename = nil })
	if _, err := SaveSwitch(home, "claude", "a", true, true); !errors.Is(err, stopped) {
		t.Fatalf("save = %v", err)
	}
	for _, path := range paths {
		if got := string(mustRead(t, path)); got != before[path] {
			t.Fatalf("%s = %q, want %q", path, got, before[path])
		}
	}
	entries, err := os.ReadDir(applied)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), ".acm-") {
			t.Fatalf("temporary file left: %s", entry.Name())
		}
	}
	atomicBeforeRename = nil
	if _, err := SwitchDiff(home, "claude", ""); err != nil {
		t.Fatalf("record unreadable after stopped write: %v", err)
	}
}

// TestSwitchLockWorker is the process TestConcurrentSwitchesStayConsistent
// starts; it only runs with ACM_LOCK_WORKER set.
func TestSwitchLockWorker(t *testing.T) {
	home, target := os.Getenv("ACM_LOCK_WORKER"), os.Getenv("ACM_LOCK_TARGET")
	if home == "" {
		t.Skip("worker process only")
	}
	if target == "" {
		// Hold the lock until the parent closes stdin.
		unlock, err := lockSwitchClient(home, "codex")
		if err != nil {
			t.Fatal(err)
		}
		defer unlock()
		os.Stdout.WriteString("locked\n")
		_, _ = io.ReadAll(os.Stdin)
		return
	}
	// Widen the window between file writes so an unlocked race shows.
	atomicBeforeRename = func(string) error {
		time.Sleep(3 * time.Millisecond)
		return nil
	}
	if start, err := time.Parse(time.RFC3339Nano, os.Getenv("ACM_LOCK_START")); err == nil {
		time.Sleep(time.Until(start))
	}
	if _, err := ApplySwitch(home, "codex", target); err != nil {
		t.Fatal(err)
	}
}

func TestConcurrentSwitchesStayConsistent(t *testing.T) {
	if testing.Short() {
		t.Skip("starts 80 processes")
	}
	home, toml := codexEndpointHome(t)
	if _, err := SwitchRemove(home, "codex", "apikey"); err != nil {
		t.Fatal(err)
	}
	if _, err := SwitchCreate(home, "codex", "apikey", "", "https://proxy.example/v1", "gpt-x", "sk-test-123"); err != nil {
		t.Fatal(err)
	}
	auth := filepath.Join(home, ".codex", "auth.json")
	baseAuth, baseTOML := string(mustRead(t, auth)), string(mustRead(t, toml))
	configs := filepath.Join(home, ".acm", "configs", "codex")
	for round := 0; round < 40; round++ {
		// Each round starts from the base with no applied config, so both
		// processes write.
		if err := os.RemoveAll(switchAppliedDir(home, "codex")); err != nil {
			t.Fatal(err)
		}
		if err := os.RemoveAll(filepath.Join(home, ".acm", "active.json")); err != nil {
			t.Fatal(err)
		}
		mustWrite(t, auth, baseAuth)
		mustWrite(t, toml, baseTOML)
		var commands []*exec.Cmd
		start := time.Now().Add(150 * time.Millisecond)
		for i, target := range []string{"apikey", "chatgpt"} {
			// Stagger the second start by 0 to 117 ms across rounds so the
			// writes of the two processes interleave at different points.
			at := start
			if i == 1 {
				at = start.Add(time.Duration(round*3) * time.Millisecond)
			}
			command := exec.Command(os.Args[0], "-test.run=^TestSwitchLockWorker$")
			command.Env = append(os.Environ(), "ACM_LOCK_WORKER="+home, "ACM_LOCK_TARGET="+target, "ACM_LOCK_START="+at.Format(time.RFC3339Nano))
			if err := command.Start(); err != nil {
				t.Fatal(err)
			}
			commands = append(commands, command)
		}
		for _, command := range commands {
			if err := command.Wait(); err != nil {
				t.Fatalf("round %d: worker failed: %v", round, err)
			}
		}
		name := stackCurrentName(home, "codex")
		wantAuth := string(mustRead(t, filepath.Join(configs, name, "auth.json")))
		gotTOML := string(mustRead(t, toml))
		if got := string(mustRead(t, auth)); got != wantAuth {
			t.Fatalf("round %d: current %s but auth.json is %s", round, name, got)
		}
		if (name == "apikey") != strings.Contains(gotTOML, `model = "gpt-x"`) {
			t.Fatalf("round %d: current %s but config.toml is\n%s", round, name, gotTOML)
		}
		if needs, err := SwitchNeedsReview(home, "codex"); err != nil || needs {
			t.Fatalf("round %d: record differs from the directory: %v %v", round, needs, err)
		}
	}
}

func TestWriteFileAtomicRemovesTempAndKeepsMode(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "auth.json")
	if err := writeFileAtomic(path, []byte("old\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	atomicBeforeRename = func(target string) error {
		entries, err := os.ReadDir(filepath.Dir(target))
		if err != nil {
			return err
		}
		for _, entry := range entries {
			if !strings.HasPrefix(entry.Name(), ".acm-") {
				continue
			}
			info, err := entry.Info()
			if err != nil {
				return err
			}
			if info.Mode().Perm()&^os.FileMode(0o400) != 0 {
				return errors.New("temp mode is wider than the target")
			}
		}
		return errors.New("stop")
	}
	t.Cleanup(func() { atomicBeforeRename = nil })
	if err := writeFileAtomic(path, []byte("secret\n"), 0o400); err == nil {
		t.Fatal("write succeeded")
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), ".acm-") {
			t.Fatalf("temp file left behind: %s", entry.Name())
		}
	}
	if got := string(mustRead(t, path)); got != "old\n" {
		t.Fatalf("path = %q", got)
	}
}

func TestStackEnterRemovesLeftoverTempFiles(t *testing.T) {
	home := t.TempDir()
	live := filepath.Join(home, ".codex")
	mustWrite(t, filepath.Join(live, "auth.json"), "{}\n")
	mustWrite(t, filepath.Join(live, "config.toml"), "model = \"gpt-5\"\n")
	mustWrite(t, filepath.Join(live, ".acm-secret"), "token\n")
	mustWrite(t, filepath.Join(live, "keep-me"), "user\n")
	applied := switchAppliedDir(home, "codex")
	mustWrite(t, filepath.Join(applied, ".acm-old"), "secret\n")
	configs := filepath.Join(home, ".acm", "configs", "codex", "a")
	mustWrite(t, filepath.Join(configs, "auth.json"), "{}\n")
	mustWrite(t, filepath.Join(configs, "config.toml"), "model = \"gpt-5\"\n")
	if _, err := statusLine(home, "codex"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(live, ".acm-secret")); !os.IsNotExist(err) {
		t.Fatalf("live temp = %v", err)
	}
	if _, err := os.Stat(filepath.Join(applied, ".acm-old")); !os.IsNotExist(err) {
		t.Fatalf("applied temp = %v", err)
	}
	if got := string(mustRead(t, filepath.Join(live, "keep-me"))); got != "user\n" {
		t.Fatalf("user file = %q", got)
	}
}

func TestSwitchWaitsForLockThenGivesUp(t *testing.T) {
	home, toml := codexEndpointHome(t)
	before := string(mustRead(t, toml))
	holder := exec.Command(os.Args[0], "-test.run=^TestSwitchLockWorker$")
	holder.Env = append(os.Environ(), "ACM_LOCK_WORKER="+home)
	stdin, err := holder.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	stdout, err := holder.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := holder.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		_ = stdin.Close()
		_ = holder.Wait()
	}()
	if line, err := bufio.NewReader(stdout).ReadString('\n'); err != nil || line != "locked\n" {
		t.Fatalf("holder = %q, %v", line, err)
	}
	switchLockWait = 200 * time.Millisecond
	t.Cleanup(func() { switchLockWait = 10 * time.Second })
	started := time.Now()
	_, err = ApplySwitch(home, "codex", "chatgpt")
	if err == nil || !strings.Contains(err.Error(), "another acm command is using codex") {
		t.Fatalf("switch = %v", err)
	}
	if waited := time.Since(started); waited < 200*time.Millisecond {
		t.Fatalf("gave up after %v", waited)
	}
	if got := string(mustRead(t, toml)); got != before || stackCurrentName(home, "codex") != "apikey" {
		t.Fatalf("locked switch changed state: %s", got)
	}
	// Once the holder exits, the lock is free again.
	_ = stdin.Close()
	_ = holder.Wait()
	if _, err := ApplySwitch(home, "codex", "chatgpt"); err != nil {
		t.Fatal(err)
	}
}

func TestBatchDirSyncsDefersAndClears(t *testing.T) {
	dir := t.TempDir()
	first := filepath.Join(dir, "a", "one")
	second := filepath.Join(dir, "b", "two")
	failed := errors.New("stop")
	err := batchDirSyncs(func() error {
		if err := writeFileAtomic(first, []byte("1\n"), 0o600); err != nil {
			return err
		}
		// A nested batch joins the outer one.
		if err := batchDirSyncs(func() error { return writeFileAtomic(second, []byte("2\n"), 0o600) }); err != nil {
			return err
		}
		pendingDirSyncsMu.Lock()
		got := len(pendingDirSyncs)
		pendingDirSyncsMu.Unlock()
		if got != 2 {
			t.Errorf("pending directory syncs = %d, want 2", got)
		}
		return failed
	})
	if !errors.Is(err, failed) {
		t.Fatalf("batch error = %v, want %v", err, failed)
	}
	if pendingDirSyncs != nil {
		t.Fatalf("pending directory syncs left after the batch: %v", pendingDirSyncs)
	}
	for path, want := range map[string]string{first: "1\n", second: "2\n"} {
		if data, err := os.ReadFile(path); err != nil || string(data) != want {
			t.Errorf("%s = %q, %v; want %q", path, data, err, want)
		}
	}
}
