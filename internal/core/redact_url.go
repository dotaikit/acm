package core

import (
	"net/url"
	"regexp"
	"strconv"
	"strings"
)

const urlScheme = "[A-Za-z][A-Za-z0-9+.-]*://"

var urlInOutput = regexp.MustCompile(urlScheme + "[^\\s\"<>\\\\`]+")
var adjacentURL = regexp.MustCompile("[,;'()\\[\\]]" + urlScheme)
var urlCredentialPrefix = regexp.MustCompile(`^(?:(?i:sk[-_]|key[-_]|token[-_=:]|gh[opusr]_|github_pat_|xox[baprs]-|bot[0-9]+:)|(?i:token)[A-Z0-9]).`)

// RedactURLs removes URL credentials from public diagnostics and field values.
func RedactURLs(text string) string {
	if !strings.Contains(text, "://") {
		return text
	}
	return urlInOutput.ReplaceAllStringFunc(text, func(token string) string {
		var public strings.Builder
		start := 0
		for _, split := range adjacentURL.FindAllStringIndex(token, -1) {
			public.WriteString(redactURL(token[start:split[0]]))
			public.WriteByte(token[split[0]])
			start = split[0] + 1
		}
		token = token[start:]
		trimmed := strings.TrimRight(token, ",;')")
		if !strings.Contains(trimmed, "[") {
			trimmed = strings.TrimRight(trimmed, "]")
		}
		public.WriteString(redactURL(trimmed))
		public.WriteString(token[len(trimmed):])
		return public.String()
	})
}

func redactJSONValues(value any) any {
	switch value := value.(type) {
	case string:
		return RedactURLs(value)
	case []any:
		for i, child := range value {
			value[i] = redactJSONValues(child)
		}
	case map[string]any:
		public := make(map[string]any, len(value))
		keys := sortedKeys(value)
		labels := make(map[string]string, len(value))
		reserved := make(map[string]bool, len(value))
		for _, key := range keys {
			label := RedactURLs(key)
			labels[key], reserved[label] = label, true
			if label == key {
				public[label] = redactJSONValues(value[key])
			}
		}
		nextSuffix := map[string]int{}
		for _, key := range keys {
			label := labels[key]
			if label == key {
				continue
			}
			if _, taken := public[label]; taken {
				for suffix := max(2, nextSuffix[label]); ; suffix++ {
					candidate := label + " (" + strconv.Itoa(suffix) + ")"
					if !reserved[candidate] {
						nextSuffix[label] = suffix + 1
						label = candidate
						break
					}
				}
			}
			public[label] = redactJSONValues(value[key])
		}
		return public
	}
	return value
}

func redactURL(text string) string {
	u, err := url.Parse(text)
	if err != nil || u.Host == "" {
		return "[redacted URL]"
	}
	segments := strings.Split(u.EscapedPath(), "/")
	credentialSlot := false
	for i, escaped := range segments {
		segment, _ := url.PathUnescape(escaped)
		name, _, hasParams := strings.Cut(segment, ";")
		redact := name == "[redacted]" || looksLikeURLCredential(name)
		// An escaped slash can also separate a credential slot from its value.
		for _, part := range strings.Split(name, "/") {
			redact = redact || credentialSlot
			switch strings.ToLower(part) {
			case "token", "key", "api-key", "apikey", "secret", "auth", "password":
				credentialSlot = true
			default:
				if part != "" {
					credentialSlot = false
				}
			}
		}
		if redact && name != "" {
			segments[i] = "[redacted]"
		} else if hasParams {
			segments[i] = url.PathEscape(name) + ";[redacted]"
		}
	}
	public := (&url.URL{Scheme: u.Scheme, Host: u.Host}).String() + strings.Join(segments, "/")
	if u.User != nil || u.ForceQuery || u.RawQuery != "" || strings.Contains(text, "#") {
		public += "?[redacted]"
	}
	return public
}

func looksLikeURLCredential(segment string) bool {
	// A router can interpret an escaped slash as another path separator.
	for _, part := range strings.Split(segment, "/") {
		if urlCredentialPrefix.MatchString(part) {
			return true
		}
		if len(part) < 20 {
			continue
		}
		letter, digit := false, false
		for _, ch := range part {
			letter = letter || (ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z')
			digit = digit || (ch >= '0' && ch <= '9')
		}
		if letter && digit {
			return true
		}
	}
	return false
}

func displayEndpoint(endpoint string) string {
	if strings.Contains(endpoint, "://") {
		return RedactURLs(endpoint)
	}
	if strings.ContainsAny(endpoint, "@?#/") {
		return strings.TrimPrefix(redactURL("//"+endpoint), "//")
	}
	return endpoint
}
