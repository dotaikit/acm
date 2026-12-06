package core

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

const (
	updateNoticeFresh   = 24 * time.Hour
	updateNoticeRetry   = time.Hour
	updateNoticeTimeout = 3 * time.Second
	updatePinLimit      = 256
	updateNoticeLimit   = 4096
)

const prereleaseID = `(?:0|[1-9][0-9]*|[0-9]*[A-Za-z-][0-9A-Za-z-]*)`

var noticeVersionPattern = regexp.MustCompile(`^v?(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)` +
	`(?:-` + prereleaseID + `(?:\.` + prereleaseID + `)*)?(?:\+[0-9A-Za-z-]+(?:\.[0-9A-Za-z-]+)*)?$`)

func validNoticeVersion(version string) bool {
	return len(version) <= updatePinLimit && noticeVersionPattern.MatchString(version)
}

type updateNotice struct {
	Until   time.Time `json:"until"`
	Current string    `json:"current"`
	Latest  string    `json:"latest,omitempty"`
}

// ClientPrompt reads local state and tells the caller when to schedule a refresh.
func ClientPrompt(home, id string) (message string, refresh bool, err error) {
	current, err := unpinnedClientVersion(home, id)
	if err != nil || current == "" {
		return "", false, err
	}
	notice, fresh := readUpdateNotice(home, id, current)
	if !fresh {
		return "", true, nil
	}
	if notice.Latest != "" && versionLess(current, notice.Latest) {
		return fmt.Sprintf("acm: %s %s has a newer version %s. Run acm client update.", id, current, notice.Latest), false, nil
	}
	return "", false, nil
}

func unpinnedClientVersion(home, id string) (string, error) {
	if _, ok := knownManagedClient(id); !ok {
		return "", &SwitchFailure{Code: 2, Text: "usage: acm client prompt <codex|claude|gemini|grok>"}
	}
	pin := readNoticeFile(pinPath(home, id), updatePinLimit)
	if validNoticeVersion(strings.TrimSpace(string(pin))) {
		return "", nil
	}
	current, err := currentManagedVersion(home, id)
	if !validNoticeVersion(current) {
		return "", err
	}
	return current, err
}

func refreshLockedClientNotice(home, id string, client *http.Client, timeout time.Duration) {
	current, err := unpinnedClientVersion(home, id)
	if err != nil || current == "" {
		return
	}
	if _, fresh := readUpdateNotice(home, id, current); fresh {
		return
	}

	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	latest, err := latestManagedVersion(ctx, client, id)
	ttl := updateNoticeFresh
	if err != nil || !validNoticeVersion(latest) {
		latest = ""
		ttl = updateNoticeRetry
	}
	payload, err := json.Marshal(updateNotice{Until: time.Now().Add(ttl), Current: current, Latest: latest})
	if err == nil {
		_ = writeFileAtomic(updateNoticePath(home, id), append(payload, '\n'), 0o600)
	}
}

func readUpdateNotice(home, id, current string) (updateNotice, bool) {
	var notice updateNotice
	data := readNoticeFile(updateNoticePath(home, id), updateNoticeLimit)
	if json.Unmarshal(data, &notice) != nil || notice.Latest != "" && !validNoticeVersion(notice.Latest) {
		return notice, false
	}
	return notice, notice.Current == current && time.Now().Before(notice.Until)
}

func readNoticeFile(path string, limit int64) []byte {
	file := openNoticeFile(path)
	if file == nil {
		return nil
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() > limit {
		return nil
	}
	data, err := io.ReadAll(io.LimitReader(file, limit+1))
	if err != nil || int64(len(data)) > limit {
		return nil
	}
	return data
}

func updateNoticePath(home, id string) string {
	return filepath.Join(home, ".acm", "clients", id, "update-notice.json")
}
