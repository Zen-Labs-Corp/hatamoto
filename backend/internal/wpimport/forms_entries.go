package wpimport

import (
	"context"
	"fmt"
	"strings"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/form"
)

// maxFormEntries is the most entries copied per form.
const maxFormEntries = 5000

// importEntries copies the entries of one form when the owner asked for them.
// done is the entry id map of the run. Entry values never reach the report,
// the errors or the logs: only counts do. An entry copied by an earlier run is
// skipped.
func (r *Runner) importEntries(ctx context.Context, fm *form.Form, sf SourceForm, done map[string]uuid.UUID, res *FormResult) error {
	if sf.LoadEntries == nil {
		return nil
	}
	switch {
	case fm.Status != form.StatusActive:
		res.Note = joinNote(res.Note, "entries not copied: the form is not active")
		return nil
	case fm.Settings.StoreOff:
		res.Note = joinNote(res.Note, "entries not copied: the form does not keep submissions")
		return nil
	}
	entries, err := sf.LoadEntries(ctx)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		res.Note = joinNote(res.Note, "entries could not be read from the site")
		return nil
	}
	if len(entries) > maxFormEntries {
		entries = entries[:maxFormEntries]
		res.Note = joinNote(res.Note, fmt.Sprintf("only the first %d entries were copied", maxFormEntries))
	}
	prefix := formKey(sf.Plugin, sf.ID) + ":"
	files := 0
	for _, e := range entries {
		key := prefix + e.SourceID
		if _, ok := done[key]; ok || e.SourceID == "" || e.Status == "trash" {
			continue
		}
		data, dropped := mapEntryData(e, sf.Mapped.FieldNames, fm.Fields)
		files += dropped
		if len(data) == 0 {
			continue
		}
		status := form.SubmissionStatusRead
		if e.Status == "spam" {
			status = form.SubmissionStatusSpam
		}
		sub, err := r.d.Forms.CreateSubmission(ctx, fm.ID, &form.CreateSubmissionInput{Data: data, Status: status, CreatedAt: e.CreatedAt})
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			res.Note = joinNote(res.Note, "some entries could not be copied")
			continue
		}
		done[key] = sub.ID
		if err := r.putID(ctx, KindFormEntry, key, sub.ID, ""); err != nil {
			r.res.Warnings = append(r.res.Warnings, "id map: "+err.Error())
		}
		res.Entries++
		r.res.Forms.EntriesCreated++
	}
	if files > 0 {
		res.Note = joinNote(res.Note, fmt.Sprintf("%d uploaded files in entries not copied", files))
	}
	return nil
}

// mapEntryData renames the source field ids of an entry to the field names of
// the form, keeps only fields the form has and leaves file values out. The
// second result counts the file values left out.
func mapEntryData(e MappedEntry, names map[string]string, fields []form.FormField) (map[string]any, int) {
	byName := make(map[string]form.FormField, len(fields))
	for _, f := range fields {
		byName[f.Name] = f
	}
	out := map[string]any{}
	files := 0
	for id, v := range e.Data {
		name, ok := names[id]
		if !ok {
			continue
		}
		f, ok := byName[name]
		if !ok {
			continue
		}
		if f.Type == form.FieldTypeFile {
			files++
			continue
		}
		out[name] = v
	}
	return out, files
}

// joinNote appends a note to a report note.
func joinNote(note, add string) string {
	if note == "" {
		return add
	}
	return note + "; " + add
}

// entryNotes adds one note per plugin whose entries cannot be copied.
func (r *Runner) entryNotes(forms []SourceForm) {
	for _, sf := range forms {
		if sf.LoadEntries != nil {
			continue
		}
		note := "Entries are only copied from Gravity Forms and Ninja Forms; " + pluginName(sf.Plugin) + " entries were not imported"
		switch {
		case sf.Plugin == PluginGF && sf.Via == ViaExport:
			note = "Gravity Forms entries are only copied when the forms are read with the application password, not from an export file"
		case sf.Plugin == PluginGF:
			note = "Gravity Forms entries were not copied: they are only available with the application password"
		case sf.Plugin == PluginNinja && sf.Via == ViaExport && (sf.NoID || !numericIDRe().MatchString(sf.ID)):
			note = "Ninja Forms entries were not copied: the export file has no form id to match them to"
		case sf.Plugin == PluginNinja:
			note = "Ninja Forms entries are only copied when the import reads the site's address with an application password and the form's export file is added"
		}
		if !hasString(r.res.Forms.Notes, note) {
			r.res.Forms.Notes = append(r.res.Forms.Notes, note)
		}
	}
}

// importedFormPlugins are the plugin names whose forms the import can create.
var importedFormPlugins = map[string]bool{
	"Contact Form 7": true, "Gravity Forms": true, "WPForms": true, "Ninja Forms": true, "Divi": true, "Elementor": true,
}

// otherEntriesNote says, when the owner asked for past entries, that the
// entries of forms the import does not convert (Fluent Forms, Formidable and
// the like) stay behind, so nobody takes the silence for a copy.
func (r *Runner) otherEntriesNote() string {
	if !r.opts.FormEntries || r.res == nil || r.res.Report == nil {
		return ""
	}
	var other []string
	for _, name := range r.res.Report.Forms {
		if !importedFormPlugins[name] {
			other = append(other, name)
		}
	}
	if len(other) == 0 {
		return ""
	}
	return "Past entries of " + joinAnd(other) + " forms were not copied: these forms are not imported. Keep a copy of the entries from WordPress before you switch"
}

// joinAnd joins names as "a", "a and b" or "a, b and c".
func joinAnd(names []string) string {
	switch len(names) {
	case 0:
		return ""
	case 1:
		return names[0]
	}
	return strings.Join(names[:len(names)-1], ", ") + " and " + names[len(names)-1]
}
