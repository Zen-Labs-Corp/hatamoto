package admin

import (
	"errors"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"hatamoto.dev/core/internal/form"
	"hatamoto.dev/core/internal/i18n"
	"hatamoto.dev/core/internal/jsonx"
)

// formDefinitionMaxBody bounds a definition save: 60 fields with options and rules.
const formDefinitionMaxBody = 1 << 20

// formDefinitionRequest is the whole definition the form designer saves.
// Version is the version the designer loaded (form.Form.Version).
type formDefinitionRequest struct {
	Version     string            `json:"version"`
	Name        string            `json:"name"`
	Description *string           `json:"description,omitempty"`
	Status      string            `json:"status"`
	Fields      []form.FormField  `json:"fields"`
	Settings    form.FormSettings `json:"settings"`
}

// formDefinitionReply answers a definition save. Errors are keyed by field
// id; problems with the form itself use "name" and "settings.<key>".
type formDefinitionReply struct {
	OK       bool                  `json:"ok"`
	Version  string                `json:"version,omitempty"`
	SavedAt  string                `json:"saved_at,omitempty"`
	Conflict bool                  `json:"conflict,omitzero"`
	Error    string                `json:"error,omitempty"`
	Errors   form.DefinitionErrors `json:"errors,omitempty"`
}

// Admin text of the form definition save replies.
var (
	msgFormsDefNotFound        = i18n.AM("admin.forms.def_not_found", "This form does not exist.")
	msgFormsDefTooLarge        = i18n.AM("admin.forms.def_too_large", "This form is too large to save.")
	msgFormsDefBadBody         = i18n.AM("admin.forms.def_bad_body", "Invalid request body.")
	msgFormsDefBadVersion      = i18n.AM("admin.forms.def_bad_version", "Invalid form version.")
	msgFormsDefEmailsInvalid   = i18n.AM("admin.forms.def_emails_invalid", "Enter email addresses separated by commas")
	msgFormsDefRedirectInvalid = i18n.AM("admin.forms.def_redirect_invalid", "Enter a path like /thank-you or a full address starting with https://")
	msgFormsDefAttention       = i18n.AM("admin.forms.def_attention", "Some things need attention.")
	msgFormsDefFieldsAttention = i18n.AM("admin.forms.def_fields_attention", "Some fields need attention.")
	msgFormsDefStatusInvalid   = i18n.AM("admin.forms.def_status_invalid", "Choose active, paused or archived")
	msgFormsDefConflict        = i18n.AM("admin.forms.def_conflict", "This form was changed by someone else. Reload it to see their changes.")
	msgFormsDefSaveFail        = i18n.AM("admin.forms.def_save_fail", "The form could not be saved.")
)

// handleFormDefinition saves a complete form definition as JSON. The version
// the designer holds must still be the stored one (409 otherwise); a bad
// definition is refused with a message per field (422).
func (a *Admin) handleFormDefinition(w http.ResponseWriter, r *http.Request) {
	fs, ok := a.formStore(w, r)
	if !ok {
		return
	}
	l := a.requestLocalizer(r)
	reply := func(status int, v formDefinitionReply) { a.writeJSON(w, status, v) }
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		reply(http.StatusNotFound, formDefinitionReply{Error: l.T(msgFormsDefNotFound)})
		return
	}
	var req formDefinitionRequest
	if status, _ := jsonx.DecodeRequest(w, r, &req, formDefinitionMaxBody); status == http.StatusRequestEntityTooLarge {
		reply(status, formDefinitionReply{Error: l.T(msgFormsDefTooLarge)})
		return
	} else if status != 0 {
		reply(status, formDefinitionReply{Error: l.T(msgFormsDefBadBody)})
		return
	}
	base, err := form.ParseVersion(req.Version)
	if err != nil {
		reply(http.StatusBadRequest, formDefinitionReply{Error: l.T(msgFormsDefBadVersion)})
		return
	}

	req.Name = strings.TrimSpace(req.Name)
	var problems form.DefinitionErrors
	problem := func(key, msg string) { problems = append(problems, form.DefinitionError{FieldID: key, Message: msg}) }
	switch {
	case req.Name == "":
		problem("name", l.T(msgFormsNameEmpty))
	case utf8.RuneCountInString(req.Name) > 120:
		problem("name", l.T(msgFormsNameTooLong))
	}
	if n := req.Settings.NotifyEmail; n != nil && !validEmailList(*n) {
		problem("settings.notify_email", l.T(msgFormsDefEmailsInvalid))
	}
	if !validEmailList(req.Settings.NotifyBcc) {
		problem("settings.notify_bcc", l.T(msgFormsDefEmailsInvalid))
	}
	if !form.ValidRedirectTarget(req.Settings.SuccessRedirectURL) {
		problem("settings.success_redirect_url", l.T(msgFormsDefRedirectInvalid))
	}
	if len(problems) > 0 {
		reply(http.StatusUnprocessableEntity, formDefinitionReply{Error: l.T(msgFormsDefAttention), Errors: problems})
		return
	}

	saved, err := fs.SaveDefinition(r.Context(), id, base, &form.SaveDefinitionInput{
		Name: req.Name, Description: req.Description, Status: req.Status, Fields: req.Fields, Settings: req.Settings,
	})
	var defErrs form.DefinitionErrors
	switch {
	case err == nil:
	case errors.As(err, &defErrs):
		reply(http.StatusUnprocessableEntity, formDefinitionReply{Error: l.T(msgFormsDefFieldsAttention), Errors: defErrs})
		return
	case errors.Is(err, form.ErrInvalidStatus):
		reply(http.StatusUnprocessableEntity, formDefinitionReply{Error: l.T(msgFormsDefAttention),
			Errors: form.DefinitionErrors{{FieldID: "status", Message: l.T(msgFormsDefStatusInvalid)}}})
		return
	case errors.Is(err, form.ErrFormNotFound):
		reply(http.StatusNotFound, formDefinitionReply{Error: l.T(msgFormsDefNotFound)})
		return
	case errors.Is(err, form.ErrVersionConflict):
		out := formDefinitionReply{Conflict: true, Error: l.T(msgFormsDefConflict)}
		if cur, gerr := fs.GetForm(r.Context(), id); gerr == nil {
			out.Version = cur.Version()
		}
		reply(http.StatusConflict, out)
		return
	default:
		a.logger().Error("save form definition failed", "err", err)
		reply(http.StatusInternalServerError, formDefinitionReply{Error: l.T(msgFormsDefSaveFail)})
		return
	}
	a.invalidate(r.Context())
	reply(http.StatusOK, formDefinitionReply{OK: true, Version: saved.Version(), SavedAt: saved.UpdatedAt.UTC().Format(time.RFC3339)})
}
