package core

import "strings"

// statusLine is the human status line, as 'acm config status <client>' prints it.
func statusLine(home, client string) (string, error) {
	status, err := SwitchStatusOf(home, client)
	if err != nil {
		return "", err
	}
	return "current config: " + status.Word(), nil
}

// overviewText is one "<client>\t<word>" line per client.
func overviewText(home string) (string, error) {
	var lines []string
	for _, status := range SwitchStatuses(home) {
		lines = append(lines, status.Client+"\t"+status.Word())
	}
	return strings.Join(lines, "\n"), nil
}
