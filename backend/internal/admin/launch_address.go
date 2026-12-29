package admin

import (
	"context"
	"net"
	"net/http"
	"net/url"
	"strings"

	"hatamoto.dev/core/internal/middleware"
	"hatamoto.dev/core/internal/siteaccess"
)

type adminHostKey struct{}

// withAdminHost records the host the admin was opened on, for the Site address
// row of the launch checklist. An address nobody could use as a site address
// (localhost, an IP, a bare name behind a proxy) is not recorded.
func withAdminHost(ctx context.Context, r *http.Request) context.Context {
	host := r.Host
	if fwd := r.Header.Get("X-Forwarded-Host"); fwd != "" && middleware.IsTrustedProxy(r.RemoteAddr) {
		host = fwd
	}
	host = bareHost(host)
	if !strings.Contains(host, ".") || strings.HasSuffix(host, ".localhost") || net.ParseIP(host) != nil {
		return ctx
	}
	return context.WithValue(ctx, adminHostKey{}, host)
}

// bareHost is a host in lower case without its port.
func bareHost(h string) string {
	h = strings.ToLower(strings.TrimSpace(h))
	if name, _, err := net.SplitHostPort(h); err == nil {
		h = name
	}
	return strings.TrimSuffix(h, ".")
}

// launchAddress is the Site address row. The saved address goes into canonical
// tags, the sitemap, feeds and emails, so a site opened on its real domain with
// the address of its test copy still saved tells search engines about the copy.
// The www form of a domain counts as the same address.
func launchAddress(adminPath string, s launchState) launchItem {
	it := launchItem{Group: launchGroupRun, Title: "Site address"}
	saved := ""
	if u, err := url.Parse(s.Address); err == nil {
		saved = bareHost(u.Host)
	}
	noWWW := func(h string) string { return strings.TrimPrefix(h, "www.") }
	switch {
	case s.Address == "":
		it.State, it.Detail = launchTodo, "Not set. Emails cannot link to your site, and search engines may see more than one address."
	case s.AdminHost != "" && noWWW(saved) != noWWW(s.AdminHost):
		it.State = launchWarn
		it.Detail = "Search engines and emails are given " + s.Address + ", but you opened this site on " + s.AdminHost + ". If " + s.AdminHost + " is the real address, change it."
	default:
		it.State, it.Detail = launchDone, "Set to "+s.Address+"."
		return it
	}
	if s.AddressPinned {
		it.Detail += " It is set by PUBLIC_BASE_URL on the server."
		return it
	}
	it.Action = launchButton(it.State, "Set address", adminPath+"/settings/general")
	return it
}

// launchAccess says what visitors get while the site is held back; "" when open.
func launchAccess(m siteaccess.Mode) string {
	switch m {
	case siteaccess.ModeComingSoon:
		return "Kept out: visitors and search engines get a coming soon page."
	case siteaccess.ModeMaintenance:
		return "Kept out: visitors and search engines get a maintenance page."
	case siteaccess.ModePassword:
		return "Kept out: visitors and search engines are asked for a password."
	}
	return ""
}
