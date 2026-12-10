package core

import (
	"net/url"
	"regexp"
	"strings"
)

var urlInOutput = regexp.MustCompile("[A-Za-z][A-Za-z0-9+.-]*://[^\\s\"<>\\\\`]+")

// RedactURLs removes URL credentials from public diagnostics and field values.
func RedactURLs(text string) string {
	return urlInOutput.ReplaceAllStringFunc(text, redactURL)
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
