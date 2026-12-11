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

func publicAPIPathSegment(segment string) bool {
	switch segment {
	case "", "v1", "v1beta", "v2", "api", "openai", "anthropic", "gemini",
		"chat", "completions", "messages", "models", "responses":
		return true
	default:
		return false
	}
}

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
		urls := urlInOutput.FindAllString(value, -1)
		if len(urls) == 0 {
			// Strings inside objects and arrays may be arbitrary tokens,
			// positional header values, or command arguments.
			return "[redacted]"
		}
		return RedactURLs(strings.Join(urls, " "))
	case []any:
		for i, child := range value {
			value[i] = redactJSONValues(child)
		}
	case map[string]any:
		if name, ok := value["name"].(string); ok && secretAccountKey(strings.ReplaceAll(name, "-", "_")) {
			return "[redacted]"
		}
		public := make(map[string]any, len(value))
		keys := sortedKeys(value)
		labels := make(map[string]string, len(value))
		reserved := make(map[string]bool, len(value))
		for _, key := range keys {
			label := RedactURLs(key)
			labels[key], reserved[label] = label, true
			if label == key {
				public[label] = previewJSONMember(key, value[key])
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
			public[label] = previewJSONMember(key, value[key])
		}
		return public
	}
	return value
}

func previewJSONMember(key string, value any) any {
	folded := strings.ReplaceAll(strings.ToLower(key), "-", "_")
	if !strings.Contains(key, "://") && (secretAccountKey(folded) || folded == "headers" || strings.HasSuffix(folded, "_headers")) {
		return "[redacted]"
	}
	return redactJSONValues(value)
}

func redactURL(text string) string {
	u, err := url.Parse(text)
	if err != nil || u.Host == "" {
		return "[redacted URL]"
	}
	segments := strings.Split(u.EscapedPath(), "/")
	credential := false
	for i, escaped := range segments {
		segment, _ := url.PathUnescape(escaped)
		name, _, hasParams := strings.Cut(segment, ";")
		switch {
		case credential && name != "":
			segments[i] = "[redacted]"
		case !publicAPIPathSegment(name):
			segments[i] = "[redacted]"
		case hasParams:
			segments[i] = name + ";[redacted]"
		default:
			segments[i] = name
		}
		if name != "" {
			switch strings.ReplaceAll(strings.ToLower(name), "-", "_") {
			case "key", "api_key", "apikey", "token", "access_token", "auth", "authorization", "bearer", "secret", "password", "credential", "credentials":
				credential = !credential
			default:
				credential = false
			}
		}
	}
	public := (&url.URL{Scheme: u.Scheme, Host: u.Host}).String() + strings.Join(segments, "/")
	if u.User != nil || u.ForceQuery || u.RawQuery != "" || strings.Contains(text, "#") {
		public += "?[redacted]"
	}
	return public
}

func displayEndpoint(endpoint string) string {
	if strings.Contains(endpoint, "://") {
		return redactURL(endpoint)
	}
	if strings.ContainsAny(endpoint, "@?#/") {
		return strings.TrimPrefix(redactURL("//"+endpoint), "//")
	}
	return endpoint
}
