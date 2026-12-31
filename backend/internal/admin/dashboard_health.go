package admin

import (
	"context"
	"log/slog"
	"slices"
	"strconv"
	"time"

	"hatamoto.dev/core/internal/admin/ui"
	"hatamoto.dev/core/internal/agents"
	"hatamoto.dev/core/internal/i18n"
)

// Words of the Health tab. A label's English text is its key (see healthLabelText).
var (
	msgDashInbox  = i18n.AM("admin.dashboard.inbox", "Inbox")
	msgDashHealth = i18n.AM("admin.dashboard.health", "Health")

	msgHealthGroupData     = i18n.AM("admin.health.group_data", "Data")
	msgHealthGroupDelivery = i18n.AM("admin.health.group_delivery", "Delivery")
	msgHealthGroupCrawlers = i18n.AM("admin.health.group_crawlers", "AI crawlers")
	msgHealthGroupSite     = i18n.AM("admin.health.group_site", "Site")

	msgHealthLastBackup   = i18n.AM("admin.health.last_backup", "Last backup")
	msgHealthOffsite      = i18n.AM("admin.health.offsite", "Off-site backup")
	msgHealthFreeDisk     = i18n.AM("admin.health.free_disk", "Free disk")
	msgHealthMediaStorage = i18n.AM("admin.health.media_storage", "Media storage")
	msgHealthWebhooks     = i18n.AM("admin.health.webhooks", "Webhooks")
	msgHealthSpam         = i18n.AM("admin.health.spam", "Spam filter")
	msgHealthVerified     = i18n.AM("admin.health.verified", "Verified fetches")
	msgHealthErrorsServed = i18n.AM("admin.health.errors_served", "Errors served")
	msgHealthPlugins      = i18n.AM("admin.health.plugins", "Plugins")
	msgHealthPublished    = i18n.AM("admin.health.published", "Published URLs")
	msgHealthUpdateCheck  = i18n.AM("admin.health.update_check", "Update check")

	msgHealthNoBackups       = i18n.AM("admin.health.no_backups", "No backups yet")
	msgHealthFailed          = i18n.AM("admin.health.failed", "Failed")
	msgHealthNothingUploaded = i18n.AM("admin.health.nothing_uploaded", "Nothing uploaded yet")
	msgHealthDiskFree        = i18n.AM("admin.health.disk_free", "{size} free")
	msgHealthStorageDown     = i18n.AM("admin.health.storage_unreachable", "Object storage: bucket unreachable")
	msgHealthStorageOK       = i18n.AM("admin.health.storage_ok", "Object storage, reachable")
	msgHealthWebhooksFailed  = i18n.AP("admin.health.webhooks_failed", "{n} failed this week", "one", "{n} failed this week")
	msgHealthDeliveryOff     = i18n.AM("admin.health.delivery_off", "Delivery is off")
	msgHealthNoneFailed      = i18n.AM("admin.health.none_failed", "None failed this week")
	msgHealthSpamCaught      = i18n.AP("admin.health.spam_caught", "{n} caught this week", "one", "{n} caught this week")
	msgHealthSpamCaughtMore  = i18n.AP("admin.health.spam_caught_more", "{n}+ caught this week", "one", "{n}+ caught this week")
	msgHealthRobotsOK        = i18n.AM("admin.health.robots_ok", "Blocks are honoured")
	msgHealthRobotsIgnored   = i18n.AP("admin.health.robots_ignored", "{n} agents ignore it", "one", "{n} agent ignores it")
	msgHealthPluginsActive   = i18n.AP("admin.health.plugins_active", "{n} active", "one", "{n} active")
	msgHealthPluginsBroken   = i18n.AM("admin.health.plugins_broken", "{active} active, {broken} in error")
)

// Site health thresholds (approved by the owner of the product): a backup is
// fine up to two days old, worth a look up to a week, and a problem beyond
// that or when the latest one failed; free disk below 1 GiB is a problem, below
// 5 GiB worth a look.
const (
	healthBackupOK    = 2 * 24 * time.Hour
	healthBackupAmber = 7 * 24 * time.Hour
	healthDiskRed     = 1 << 30
	healthDiskAmber   = 5 << 30
)

// healthTimeout bounds the whole card a little under dashTimeout, so a slow
// check is left out of the card instead of failing it.
const healthTimeout = dashTimeout - 500*time.Millisecond

// Health levels of one check.
const (
	healthOK   = "ok"
	healthWarn = "warn"
	healthBad  = "bad"
)

// Health groups, in display order.
const (
	healthData     = "Data"
	healthDelivery = "Delivery"
	healthCrawlers = "AI crawlers"
	healthSite     = "Site"
)

var healthGroupOrder = []string{healthData, healthDelivery, healthCrawlers, healthSite}

// healthCheck is one line of the card. Href is where to fix it; the card only
// links a check that is not ok.
type healthCheck struct {
	Group, Label, Value, Level, Href string
	// say is Value in a given admin language; nil when Value is data (a date,
	// a size, a percentage) and is shown as it is. Value is always the English
	// text: the item fingerprint reads it.
	say func(l i18n.Localizer) string
}

// set grades the check and words its value: English into Value, say kept for display.
func (c *healthCheck) set(level string, say func(l i18n.Localizer) string) {
	c.Level, c.say, c.Value = level, say, say(adminEnglish())
}

// shown is the value in l's language.
func (c *healthCheck) shown(l i18n.Localizer) string {
	if c.say == nil {
		return c.Value
	}
	return c.say(l)
}

// says is a value that is one fixed text.
func says(id string) func(l i18n.Localizer) string {
	return func(l i18n.Localizer) string { return l.T(id) }
}

// saysN is a value that is a count: id is a plural.
func saysN(id string, n int) func(l i18n.Localizer) string {
	return func(l i18n.Localizer) string { return l.Plural(id, n) }
}

// The group and label names are the English keys of the checks (identity); these map them to
// the words drawn on the page. robots.txt is a file name and has none.
var healthGroupText = map[string]string{healthData: msgHealthGroupData, healthDelivery: msgHealthGroupDelivery, healthCrawlers: msgHealthGroupCrawlers, healthSite: msgHealthGroupSite}

var healthLabelText = map[string]string{
	"Last backup": msgHealthLastBackup, "Off-site backup": msgHealthOffsite, "Free disk": msgHealthFreeDisk,
	"Media storage": msgHealthMediaStorage, "Webhooks": msgHealthWebhooks, "Spam filter": msgHealthSpam,
	"Verified fetches": msgHealthVerified, "Errors served": msgHealthErrorsServed, "Plugins": msgHealthPlugins,
	"Published URLs": msgHealthPublished, "Update check": msgHealthUpdateCheck,
}

// healthWord is key's text in l from table, or key itself when it has none.
func healthWord(l i18n.Localizer, table map[string]string, key string) string {
	if id, ok := table[key]; ok {
		return l.T(id)
	}
	return key
}

// healthItem is a check as the template draws it.
type healthItem struct {
	Label string
	Href  string // set for a check that is not ok
	Badge ui.Badge
}

// healthGroup is one named block of checks.
type healthGroup struct {
	Name  string
	Items []healthItem
}

var healthKinds = map[string]string{healthOK: "success", healthWarn: "warning", healthBad: "danger"}

// healthCheckFn is one check. It returns nil when there is nothing to report
// (no data yet) and an error when its store failed; both leave it out.
type healthCheckFn func(ctx context.Context) (*healthCheck, error)

// healthChecks are the checks whose store is wired. Each is independent.
func (a *Admin) healthChecks() []healthCheckFn {
	var fns []healthCheckFn
	if a.deps.Backups != nil {
		fns = append(fns, a.healthBackup)
		if a.deps.Offsite != nil {
			fns = append(fns, a.healthOffsite)
		}
		fns = append(fns, a.healthDisk)
	}
	if a.deps.MediaStorage != nil {
		fns = append(fns, a.healthMediaStorage)
	}
	if a.deps.Webhooks != nil {
		fns = append(fns, a.healthWebhooks)
	}
	if a.deps.Growth.Forms != nil {
		fns = append(fns, a.healthSpam)
	}
	if a.deps.Growth.Agents != nil {
		fns = append(fns, a.healthVerified, a.healthErrors, a.healthRobots)
	}
	if a.deps.Growth.Plugins != nil {
		fns = append(fns, a.healthPlugins)
	}
	if a.deps.Growth.Agents != nil {
		fns = append(fns, a.healthPublished)
	}
	if a.deps.Updates != nil {
		fns = append(fns, a.healthUpdates)
	}
	return fns
}

// healthRange is the last 7 days, the window of every crawler check.
func healthRange() agents.Range {
	end := today()
	return agents.Range{From: end.AddDate(0, 0, -(dashWindowDays - 1)), To: end}
}

// latestBackup is the newest backup that is not still running; ok is false
// when there is none.
func latestBackup(st BackupsState) (BackupInfo, bool) {
	for _, b := range st.Rows {
		if b.State != BackupRunning {
			return b, true
		}
	}
	return BackupInfo{}, false
}

func (a *Admin) healthBackup(ctx context.Context) (*healthCheck, error) {
	st, err := a.dashBackups(ctx)
	if err != nil {
		return nil, err
	}
	c := &healthCheck{Group: healthData, Label: "Last backup", Href: a.adminPath + "/settings/backups"}
	b, ok := latestBackup(st)
	if !ok {
		c.set(healthWarn, says(msgHealthNoBackups))
		return c, nil
	}
	return backupCheck(c, b, analyticsNow().Sub(b.Created)), nil
}

// backupCheck grades the latest backup: a failed one or one older than a week
// is bad, older than two days warn.
func backupCheck(c *healthCheck, b BackupInfo, age time.Duration) *healthCheck {
	switch {
	case b.State == BackupFailed:
		c.set(healthBad, says(msgHealthFailed))
	case age > healthBackupAmber:
		c.Value, c.Level = agoText(age), healthBad
	case age > healthBackupOK:
		c.Value, c.Level = agoText(age), healthWarn
	default:
		c.Value, c.Level = agoText(age), healthOK
	}
	return c
}

// Off-site uploads are late after one and a half schedule periods.
const (
	healthOffsiteDaily  = 36 * time.Hour
	healthOffsiteWeekly = 10 * 24 * time.Hour
)

func (a *Admin) healthOffsite(ctx context.Context) (*healthCheck, error) {
	v, err := a.dashOffsite(ctx)
	if err != nil {
		return nil, err
	}
	c := &healthCheck{Group: healthData, Label: "Off-site backup", Href: a.adminPath + "/settings/backups#offsite"}
	return offsiteCheck(c, v, analyticsNow()), nil
}

// offsiteCheck grades the off-site copy: nil when it is not switched on, bad
// when the last upload failed, warn when none has happened yet or the last
// one is older than one and a half schedule periods.
func offsiteCheck(c *healthCheck, v OffsiteView, now time.Time) *healthCheck {
	if !v.Enabled {
		return nil
	}
	if v.LastAt.IsZero() {
		c.set(healthWarn, says(msgHealthNothingUploaded))
		return c
	}
	age := now.Sub(v.LastAt)
	late := map[string]time.Duration{OffsiteDaily: healthOffsiteDaily, OffsiteWeekly: healthOffsiteWeekly}[v.Schedule]
	switch {
	case !v.LastOK:
		c.set(healthBad, says(msgHealthFailed))
	case late > 0 && age > late:
		c.Value, c.Level = agoText(age), healthWarn
	default:
		c.Value, c.Level = agoText(age), healthOK
	}
	return c
}

func (a *Admin) healthDisk(ctx context.Context) (*healthCheck, error) {
	st, err := a.dashBackups(ctx)
	if err != nil || st.FreeBytes == 0 { // 0: unknown
		return nil, err
	}
	c := &healthCheck{Group: healthData, Label: "Free disk", Href: a.adminPath + "/settings/backups"}
	size := backupSize(int64(st.FreeBytes))
	c.set(healthOK, func(l i18n.Localizer) string { return l.T(msgHealthDiskFree, i18n.A("size", size)) })
	switch {
	case st.FreeBytes < healthDiskRed:
		c.Level = healthBad
	case st.FreeBytes < healthDiskAmber:
		c.Level = healthWarn
	}
	return c, nil
}

// MediaStorageProbe checks that the media object storage answers with the
// configured credentials.
type MediaStorageProbe interface {
	Test(ctx context.Context) error
}

// healthMediaStorageTimeout bounds the probe so a hung endpoint cannot stall
// the card.
const healthMediaStorageTimeout = 2 * time.Second

// healthMediaStorage is never an error: an unreachable bucket is a bad row.
// The failure is logged with its error text, which may name the endpoint and
// bucket (a transport error carries the request URL) but never credentials,
// and is not shown on the card.
func (a *Admin) healthMediaStorage(ctx context.Context) (*healthCheck, error) {
	ctx, cancel := context.WithTimeout(ctx, healthMediaStorageTimeout)
	defer cancel()
	c := &healthCheck{Group: healthData, Label: "Media storage"}
	if err := a.deps.MediaStorage.Test(ctx); err != nil {
		a.logger().Warn("admin: media object storage is not reachable", slog.Any("error", err))
		c.set(healthBad, says(msgHealthStorageDown))
		return c, nil
	}
	c.set(healthOK, says(msgHealthStorageOK))
	return c, nil
}

func (a *Admin) healthWebhooks(ctx context.Context) (*healthCheck, error) {
	n, err := a.deps.Webhooks.CountFailedSince(ctx, analyticsNow().AddDate(0, 0, -dashWindowDays))
	if err != nil {
		return nil, err
	}
	c := &healthCheck{Group: healthDelivery, Label: "Webhooks", Level: healthOK, Href: a.adminPath + "/settings/webhooks"}
	switch {
	case n > 0:
		c.set(healthWarn, saysN(msgHealthWebhooksFailed, n))
		c.Href = a.adminPath + "/settings/webhooks/deliveries"
	case !a.deps.WebhookDeliveryOn:
		c.set(healthWarn, says(msgHealthDeliveryOff))
	default:
		c.set(healthOK, says(msgHealthNoneFailed))
	}
	return c, nil
}

func (a *Admin) healthSpam(ctx context.Context) (*healthCheck, error) {
	sc, err := a.scanSubmissions(ctx)
	if err != nil {
		return nil, err
	}
	c := &healthCheck{Group: healthDelivery, Label: "Spam filter", Href: a.adminPath + spamPath}
	if sc.partial {
		c.set(healthOK, saysN(msgHealthSpamCaughtMore, len(sc.spam)))
	} else {
		c.set(healthOK, saysN(msgHealthSpamCaught, len(sc.spam)))
	}
	return c, nil
}

func (a *Admin) healthVerified(ctx context.Context) (*healthCheck, error) {
	t, err := a.deps.Growth.Agents.Overview(ctx, healthRange())
	if err != nil || t.Verified+t.Spoofed+t.Unverifiable == 0 {
		return nil, err
	}
	return &healthCheck{Group: healthCrawlers, Label: "Verified fetches", Value: pct(t.Verified, t.Spoofed, t.Unverifiable), Level: healthOK, Href: a.adminPath + "/analytics/health#w-h-ver"}, nil
}

func (a *Admin) healthErrors(ctx context.Context) (*healthCheck, error) {
	days, err := a.deps.Growth.Agents.HealthSeries(ctx, healthRange())
	if err != nil {
		return nil, err
	}
	var failed, total int64
	for _, d := range days {
		failed += d.S4xx + d.S5xx
		total += d.Hits
	}
	if total == 0 {
		return nil, nil
	}
	c := &healthCheck{Group: healthCrawlers, Label: "Errors served", Value: fixed(ratio(failed, total), 1), Href: a.adminPath + "/analytics/health#w-h-fail"}
	switch trackerKind(failed, total) {
	case "danger":
		c.Level = healthBad
	case "warning":
		c.Level = healthWarn
	default:
		c.Level = healthOK
	}
	return c, nil
}

func (a *Admin) healthRobots(ctx context.Context) (*healthCheck, error) {
	rows, err := a.deps.Growth.Agents.Agents(ctx, healthRange())
	if err != nil {
		return nil, err
	}
	// Only an agent that fetched while robots.txt blocks its purpose needs the owner: one
	// that ignores robots.txt on a purpose the site allows breaks no rule.
	denied, err := a.deps.Growth.Agents.DeniedPurposes(ctx)
	if err != nil {
		return nil, err
	}
	reg := a.registry()
	fetched, ignoring := 0, 0
	for _, r := range rows {
		if r.Hits == 0 {
			continue
		}
		fetched++
		if ag := reg.ByID(r.AgentID); ag != nil && ag.IgnoresRobots && slices.Contains(denied, ag.Purpose) {
			ignoring++
		}
	}
	if fetched == 0 {
		return nil, nil
	}
	c := &healthCheck{Group: healthCrawlers, Label: "robots.txt", Href: a.adminPath + "/analytics/crawlers#w-cr-list"}
	if ignoring > 0 {
		c.set(healthWarn, saysN(msgHealthRobotsIgnored, ignoring))
	} else {
		c.set(healthOK, says(msgHealthRobotsOK))
	}
	return c, nil
}

func (a *Admin) healthPlugins(context.Context) (*healthCheck, error) {
	list := a.deps.Growth.Plugins.Plugins()
	if len(list) == 0 {
		return nil, nil
	}
	active, broken := 0, 0
	for _, p := range list {
		if p.Error != "" || p.DataError != "" {
			broken++
		} else if p.Loaded {
			active++
		}
	}
	c := &healthCheck{Group: healthSite, Label: "Plugins", Href: a.adminPath + "/plugins"}
	if broken > 0 {
		c.set(healthWarn, func(l i18n.Localizer) string {
			return l.T(msgHealthPluginsBroken, i18n.A("active", strconv.Itoa(active)), i18n.A("broken", strconv.Itoa(broken)))
		})
	} else {
		c.set(healthOK, saysN(msgHealthPluginsActive, active))
	}
	return c, nil
}

// healthPublished is the count of published URLs: a stand-in for the sitemap
// size (it ignores excludes and plugin URLs), so it is labelled as what it is.
func (a *Admin) healthPublished(ctx context.Context) (*healthCheck, error) {
	n, err := a.deps.Growth.Agents.PublishedPages(ctx)
	if err != nil {
		return nil, err
	}
	return &healthCheck{Group: healthSite, Label: "Published URLs", Value: fmtNum(int64(n)), Level: healthOK, Href: a.adminPath + "/entities?status=published"}, nil
}

func (a *Admin) healthUpdates(ctx context.Context) (*healthCheck, error) {
	g, err := a.deps.Updates.Glance(ctx)
	if err != nil || g.Dev {
		return nil, err
	}
	st := UpdatesState{Running: g.Running, Mode: g.Mode, Status: g.Status}.Current()
	if st.Decision == updNoCheck { // nothing has run yet: nothing to report
		return nil, nil
	}
	b := updatesStatusBadge(st, false)
	c := &healthCheck{Group: healthSite, Label: "Update check", Value: b.Label, Level: healthOK, Href: a.adminPath + updatesPath}
	switch b.Kind {
	case "danger":
		c.Level = healthBad
	case "warning":
		c.Level = healthWarn
	}
	return c, nil
}

// runHealthChecks runs every wired check concurrently under healthTimeout. A
// check that fails or has no data is left out (a failure is logged).
func (a *Admin) runHealthChecks(ctx context.Context) []*healthCheck {
	done, _ := a.runHealthChecksCounted(ctx)
	return done
}

// runHealthChecksCounted is runHealthChecks plus how many checks were left
// out because they failed or timed out (a check with nothing to report is not
// left out).
func (a *Admin) runHealthChecksCounted(ctx context.Context) (done []*healthCheck, leftOut int) {
	ctx, cancel := context.WithTimeout(ctx, healthTimeout)
	defer cancel()
	fns := a.healthChecks()
	checks := make([]*healthCheck, len(fns))
	wrapped := make([]func(context.Context) error, len(fns))
	for i, fn := range fns {
		wrapped[i] = func(ctx context.Context) (err error) {
			checks[i], err = fn(ctx)
			return err
		}
	}
	errs := a.runDash(ctx, wrapped)
	for i, err := range errs {
		switch {
		case err != nil:
			leftOut++
			a.logger().Warn("admin: site health check left out", "check", i, "err", err)
		case checks[i] != nil:
			done = append(done, checks[i])
		}
	}
	return done, leftOut
}

// healthGroupsOf arranges checks into the display groups and counts the ones
// that pass. A check that is not ok carries its fix link.
func healthGroupsOf(l i18n.Localizer, done []*healthCheck) (groups []healthGroup, ok int) {
	for _, g := range healthGroupOrder {
		grp := healthGroup{Name: healthWord(l, healthGroupText, g)}
		for _, c := range done {
			if c.Group != g {
				continue
			}
			it := healthItem{Label: healthWord(l, healthLabelText, c.Label), Badge: ui.Badge{Label: c.shown(l), Kind: healthKinds[c.Level]}}
			if c.Level == healthOK {
				ok++
			} else {
				it.Href = c.Href
			}
			grp.Items = append(grp.Items, it)
		}
		if len(grp.Items) > 0 {
			groups = append(groups, grp)
		}
	}
	return groups, ok
}
