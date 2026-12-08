package core

var (
	Version   = "0.1.0-dev"
	Commit    = "unknown"
	BuildDate = "unknown"
)

func VersionText() string {
	text := "acm " + Version
	if Commit != "unknown" || BuildDate != "unknown" {
		text += " ("
		if Commit != "unknown" {
			text += "commit " + Commit
		}
		if Commit != "unknown" && BuildDate != "unknown" {
			text += ", "
		}
		if BuildDate != "unknown" {
			text += "built " + BuildDate
		}
		text += ")"
	}
	return text
}
