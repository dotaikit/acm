package core

import (
	"net/url"
	"regexp"
	"strings"
)

var urlInOutput = regexp.MustCompile("[A-Za-z][A-Za-z0-9+.-]*://[^\\s\"<>\\\\`]+")

// RedactURLs removes URL credentials from public diagnostics and field values.
func RedactURLs(text string) string {
	if !strings.Contains(text, "://") {
		return text
	}
	return urlInOutput.ReplaceAllStringFunc(text, redactURL)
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
		for key, child := range value {
			publicKey := RedactURLs(key)
			if publicKey != key {
				delete(value, key)
			}
			value[publicKey] = redactJSONValues(child)
		}
	}
	return value
}

func redactURL(text string) string {
	u, err := url.Parse(text)
	if err != nil {
		return "[redacted URL]"
	}
	hadQuery := u.RawQuery != "" || u.ForceQuery
	u.User = nil
	u.RawQuery, u.ForceQuery = "", false
	if hadQuery {
		u.Fragment, u.RawFragment = "", ""
		return u.String() + "?[redacted]"
	}
	return u.String()
}

func displayEndpoint(endpoint string) string {
	if strings.Contains(endpoint, "://") {
		return redactURL(endpoint)
	}
	if strings.ContainsAny(endpoint, "@?") {
		return strings.TrimPrefix(redactURL("//"+endpoint), "//")
	}
	return endpoint
}
