package wpimport

import (
	"context"
	"time"

	"hatamoto.dev/core/internal/form"
)

// Form plugins the import reads.
const (
	PluginCF7     = "cf7"
	PluginGF      = "gf"
	PluginWPForms = "wpforms"
	PluginNinja   = "ninja"
)

// How a form definition was read.
const (
	ViaREST   = "rest"
	ViaExport = "export"
	ViaWXR    = "wxr"
	ViaPage   = "page"
)

// MappedForm is one WordPress form converted to Hatamoto fields and settings.
type MappedForm struct {
	// Fields are the converted form fields.
	Fields []form.FormField
	// Submit is the label of the submit button, "" when the source had none.
	Submit string
	// Settings carries notification, confirmation and redirect settings.
	Settings form.FormSettings
	// Dropped lists what was not carried over, as "payment field" or "type name".
	Dropped []string
	// Notes are report notes, e.g. "2 more notifications not carried".
	Notes []string
	// Conditional is true when the source had show/hide logic and none was carried.
	Conditional bool
	// Rules counts the conditional rules that were converted.
	Rules int
	// FieldNames maps a source field id to the Hatamoto field name. Memory only.
	FieldNames map[string]string `json:"-"`
	// RedirectPage is the source id of the page a confirmation shows (WPForms
	// "Show Page"). The run turns it into that page's address.
	RedirectPage string `json:"-"`
}

// MappedEntry is one stored form entry of the source site.
type MappedEntry struct {
	// SourceID is the entry id on the source site.
	SourceID string
	// CreatedAt is when the entry was submitted (UTC).
	CreatedAt time.Time
	// Status is the source status, e.g. "active", "spam" or "trash".
	Status string
	// Data holds the answers keyed by source field id.
	Data map[string]any
}

// SourceForm is a form of the source site with where and how it was read.
type SourceForm struct {
	// Plugin is one of the Plugin constants.
	Plugin string
	// Via is one of the Via constants.
	Via string
	// ID is the form id on the source site.
	ID string
	// NoID is set when the export file carries no form id (Ninja Forms
	// exports), so ID is only a stable hash of the fields.
	NoID bool
	// Hash is the short CF7 hash shortcodes may use, "" for other plugins.
	Hash  string
	Title string
	Slug  string
	// Mapped is the converted form.
	Mapped MappedForm
	// EntryCount is how many entries the source reports, 0 when unknown.
	EntryCount int
	// LoadEntries fetches the entries at run time. Memory only, so entry data
	// is never stored in the Dump.
	LoadEntries func(ctx context.Context) ([]MappedEntry, error) `json:"-"`
}

// formKey is the id-map key of a form: "cf7:7", "gf:3", "wpforms:12", "ninja:5".
func formKey(plugin, id string) string { return plugin + ":" + id }

// pluginName is the display name of a form plugin.
func pluginName(p string) string {
	switch p {
	case PluginCF7:
		return "Contact Form 7"
	case PluginGF:
		return "Gravity Forms"
	case PluginWPForms:
		return "WPForms"
	case PluginNinja:
		return "Ninja Forms"
	case PluginDivi:
		return "Divi"
	case PluginElementor:
		return "Elementor"
	}
	return p
}
