package wpimport

// Id-map kinds of the ACF and Contact Form 7 import. They are free text in
// hatamoto_import_map, so they need no migration.
const (
	KindACFField = "acf_field"
	KindForm     = "form"
	// KindFormEntry maps a copied form entry; the key is "<formKey>:<entryID>".
	KindFormEntry = "form_entry"
)

// ACFGroup is an Advanced Custom Fields field group of the source site.
type ACFGroup struct {
	ID    string
	Key   string
	Title string
	// Types are the post types the group is shown on (a page template rule
	// counts as "page").
	Types []string
	// OtherLocations are rule parameters the import does not map, such as
	// options pages, taxonomies or users.
	OtherLocations []string
	Fields         []ACFField
	// Guessed is true when the group was inferred from meta values because the
	// export carried no field group definitions.
	Guessed bool
}

// ACFField is one field of a group, a sub field of a repeater or group, or a
// sub field of a flexible content layout.
type ACFField struct {
	ID    string
	Key   string // field_<13 hex>
	Name  string // meta key
	Label string
	Type  string
	Order int
	// Choices are the options of select, radio, checkbox and button group.
	Choices  []ACFChoice
	Multiple bool
	// PostTypes limits relationship and post object fields.
	PostTypes []string
	Sub       []ACFField
	Layouts   []ACFLayout
}

// ACFChoice is one option of a choice field.
type ACFChoice struct{ Value, Label string }

// ACFLayout is one layout of a flexible content field.
type ACFLayout struct {
	Key, Name, Label string
	Sub              []ACFField
}

// CF7Form is a Contact Form 7 form of the source site.
type CF7Form struct {
	ID       string
	Hash     string // first 7 characters of the CF7 hash, as shortcodes use it
	Slug     string
	Title    string
	Template string // the form markup with [tags]
	HasMail  bool   // mail settings were present
	// Mail holds the first mail template (_mail) when present.
	Mail CF7Mail `json:"mail,omitzero"`
	// Sent is the message the form shows once it has sent (the "mail_sent_ok"
	// message), "" when the source has none.
	Sent string `json:"sent,omitzero"`
	// Mail2 is true when the form's second mail (Mail (2), _mail_2) is on:
	// usually a receipt to the visitor.
	Mail2 bool `json:"mail2,omitzero"`
}

// CF7Mail is the notification mail template of a Contact Form 7 form.
type CF7Mail struct {
	// Recipient is the "to" address list, with [tags].
	Recipient string
	// Subject is the mail subject, with [tags].
	Subject string
	// Sender is the "from" header.
	Sender string
	// ReplyTo is the additional headers (Reply-To line).
	ReplyTo string
	// Body is the mail body template.
	Body string
	// Active is true when the mail is switched on.
	Active bool
}

// ACFResult is what the ACF schema and value steps did.
type ACFResult struct {
	Groups             int              `json:"groups"`
	FieldsAdded        int              `json:"fields_added,omitzero"`
	FieldsExisting     int              `json:"fields_existing,omitzero"`
	RelationsChanged   int              `json:"relations_changed,omitzero"`
	RelationsUnchanged int              `json:"relations_unchanged,omitzero"`
	TypesGuessed       bool             `json:"types_guessed,omitzero"`
	Fields             []ACFFieldResult `json:"fields,omitempty"`
}

// ACFFieldResult is the report line of one top-level ACF field.
type ACFFieldResult struct {
	Group  string `json:"group"`
	Label  string `json:"label"`
	Type   string `json:"type"`
	Target string `json:"target,omitempty"` // schema slug
	Status string `json:"status"`           // mapped, partly or skipped
	Note   string `json:"note,omitempty"`
	Items  int    `json:"items,omitzero"`
	Rows   int    `json:"rows,omitzero"`
	Links  int    `json:"links,omitzero"`
}

// FormsResult is what the forms step did.
type FormsResult struct {
	Found           int  `json:"found"`
	Created         int  `json:"created,omitzero"`
	AlreadyImported int  `json:"already_imported,omitzero"`
	MailNotImported bool `json:"mail_not_imported,omitzero"`
	// EntriesCreated counts the form entries copied.
	EntriesCreated int `json:"entries_created,omitzero"`
	// ShortcodesReplaced counts form shortcodes and wrappers replaced in bodies.
	ShortcodesReplaced int `json:"shortcodes_replaced,omitzero"`
	// PagesWithShortcodes counts the bodies that held at least one.
	PagesWithShortcodes int `json:"pages_with_shortcodes,omitzero"`
	// Notes are plugin-level report notes.
	Notes []string     `json:"notes,omitzero"`
	Forms []FormResult `json:"forms,omitempty"`
}

// NotifyRecipient is FormResult.Notify for a form with its own recipient.
const NotifyRecipient = "form recipient"

// FormResult is the report line of one Contact Form 7 form.
type FormResult struct {
	Title   string   `json:"title"`
	Slug    string   `json:"slug,omitempty"`
	Status  string   `json:"status"` // imported, partly, skipped or already
	Note    string   `json:"note,omitempty"`
	Fields  int      `json:"fields,omitzero"`
	Dropped []string `json:"dropped,omitempty"`
	// Plugin and Via say which plugin the form came from and how it was read.
	Plugin string `json:"plugin,omitzero"`
	Via    string `json:"via,omitzero"`
	// Notify is where notifications go: "site admin" or NotifyRecipient. It
	// never holds an address: reports are stored.
	Notify string `json:"notify,omitzero"`
	// Rules counts converted conditional rules; Entries counts copied entries.
	Rules   int `json:"rules,omitzero"`
	Entries int `json:"entries,omitzero"`
}
