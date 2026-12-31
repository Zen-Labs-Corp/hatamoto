package admin

import (
	"fmt"
	"strconv"

	"hatamoto.dev/core/internal/i18n"
)

// autoRollbackText words n for loc: the sentence the Plugins page and the
// flash of the request that caused the rollback print. A rollback that was
// refused says why the plugin stays as it is.
func autoRollbackText(loc i18n.Localizer, n PluginRollbackNotice) string {
	args := []i18n.Arg{i18n.A("plugin", n.Name), i18n.A("from", n.From), i18n.A("to", n.To)}
	if n.Refused != "" {
		return loc.T(msgPluginVersionsAutoRefused, append(args, i18n.A("reason", n.Refused))...)
	}
	var calls int
	if _, err := fmt.Sscanf(n.Reason, "failed %d calls", &calls); err == nil {
		return loc.T(msgPluginVersionsAutoCalls, append(args, i18n.A("n", strconv.Itoa(calls)))...)
	}
	return loc.T(msgPluginVersionsAutoNotice, args...)
}

// AutoRollbackText is the English sentence for an automatic rollback, for
// callers that have no request language (the install adapter).
func AutoRollbackText(n PluginRollbackNotice) string { return autoRollbackText(adminEnglish, n) }
