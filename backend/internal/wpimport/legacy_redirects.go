package wpimport

// The site setting legacy_wp_redirects forwards the address shapes every
// WordPress site has but no import can list one by one: feeds, page numbers,
// date archives and dated post addresses. The first run of an import into an
// empty site turns it on, as it copies the permalink structure; a later run
// leaves it as the owner set it, and a site with content of its own keeps its
// setting and is told where the switch is.
const (
	legacyWPOnLine = "Old WordPress addresses forwarded: feeds, page numbers and dated addresses (/feed/, /page/2/, /2025/03/a-post/) " +
		"answer with a 301 to the matching page here. Turn it off in Settings > General > URLs."
	legacyWPExistingLine = "Old WordPress feeds, page numbers and dated addresses (/feed/, /page/2/, /2025/03/a-post/) answer 404 here: " +
		"this site has content, so its settings were not changed. Turn on Forward old WordPress addresses in Settings > General > URLs to forward them."
)

// legacyWPDecision says whether this run turns the setting on and the report
// line about it. firstRun is false for a re-sync, which never changes it back
// after the owner turned it off.
func legacyWPDecision(mode SiteMode, firstRun, on bool) (turnOn bool, line string) {
	switch {
	case on:
		return false, ""
	case mode == ModeExisting:
		return false, legacyWPExistingLine
	case !firstRun:
		return false, ""
	}
	return true, legacyWPOnLine
}
