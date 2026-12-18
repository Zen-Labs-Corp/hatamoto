package wpimport

import (
	"regexp"
	"strings"
	"sync"
)

// formRef points at a form of the source site from a page body.
type formRef struct {
	// Plugin is one of the Plugin constants.
	Plugin string
	// ID is the form id on the source site; for Contact Form 7 it may be the
	// short hash a shortcode uses instead.
	ID string
}

// Key is the id-map key of the form, as formKey.
func (r formRef) Key() string { return formKey(r.Plugin, r.ID) }

var (
	// shortcodeIDRe reads id=3, id="3" or id='3' from shortcode attributes.
	shortcodeIDRe = sync.OnceValue(func() *regexp.Regexp {
		return regexp.MustCompile(`(?i)(?:^|\s)id\s*=\s*(?:"([^"]*)"|'([^']*)'|([^\s"'\]]+))`)
	})
	// wrapperIDRe reads the form id out of a wrapper id. The groups are
	// Contact Form 7, Gravity Forms, WPForms and Ninja Forms. Ninja Forms adds
	// _N to the id of a form it renders again in the same request
	// ("nf-form-2_1-cont"), as the REST API's edit context does.
	wrapperIDRe = sync.OnceValue(func() *regexp.Regexp {
		return regexp.MustCompile(`^(?:wpcf7-f(\d{1,9})-|gform_wrapper_(\d{1,9})$|wpforms-(?:container-|form-)?(\d{1,9})$|nf-form-(\d{1,9})(?:_\d{1,9})?-cont$)`)
	})
	// idAttrRe finds id="..." attributes in markup.
	idAttrRe = sync.OnceValue(func() *regexp.Regexp {
		return regexp.MustCompile(`(?i)\sid\s*=\s*(?:"([^"]{1,100})"|'([^']{1,100})')`)
	})
	// formBlockRe finds the block-editor embed of Gravity Forms, WPForms,
	// Ninja Forms, Formidable, Fluent Forms (whose block name is spelled
	// "fluentfom") or Everest Forms: <!-- wp:gravityforms/form {"formId":"3"} /-->.
	formBlockRe = sync.OnceValue(func() *regexp.Regexp {
		return regexp.MustCompile(`<!--\s*wp:(gravityforms/form|wpforms/form-selector|ninja-forms/form|formidable/simple-form|fluentfom/guten-block|everest-forms/form-selector)\s+(\{.*?\})\s*/?-->`)
	})
	// formBlockIDRe reads the form id out of the attributes of such a block.
	formBlockIDRe = sync.OnceValue(func() *regexp.Regexp {
		return regexp.MustCompile(`(?i)"form_?id"\s*:\s*"?(\d{1,9})"?\s*[,}]`)
	})
	// numericIDRe is a form id of Gravity Forms, WPForms and Ninja Forms.
	numericIDRe = sync.OnceValue(func() *regexp.Regexp { return regexp.MustCompile(`^\d{1,9}$`) })
)

// shortcodeFormRef reads [contact-form-7 id=7|hash], [gravityform id=3],
// [gravityforms id="3"], [wpforms id="12"] and [ninja_form id=5].
func shortcodeFormRef(name, attrs string) (formRef, bool) {
	switch strings.ToLower(name) {
	case "contact-form-7":
		id := strings.TrimSpace(cf7ShortcodeID(attrs))
		return formRef{PluginCF7, id}, id != "" && len(id) <= 40
	case "gravityform", "gravityforms":
		return numericShortcodeRef(PluginGF, attrs)
	case "wpforms":
		return numericShortcodeRef(PluginWPForms, attrs)
	case "ninja_form":
		return numericShortcodeRef(PluginNinja, attrs)
	}
	return formRef{}, false
}

// numericShortcodeRef reads a numeric id= attribute, quoted or not.
func numericShortcodeRef(plugin, attrs string) (formRef, bool) {
	m := shortcodeIDRe().FindStringSubmatch(attrs)
	if m == nil {
		return formRef{}, false
	}
	id := strings.TrimSpace(m[1] + m[2] + m[3])
	return formRef{plugin, id}, numericIDRe().MatchString(id)
}

// wrapperFormRef reads id="wpcf7-f7-p2-o1", "gform_wrapper_3",
// "wpforms-form-12", "wpforms-12", "nf-form-5-cont" and "nf-form-5_1-cont".
func wrapperFormRef(id string) (formRef, bool) {
	m := wrapperIDRe().FindStringSubmatch(id)
	if m == nil {
		return formRef{}, false
	}
	for i, p := range []string{PluginCF7, PluginGF, PluginWPForms, PluginNinja} {
		if m[i+1] != "" {
			return formRef{p, m[i+1]}, true
		}
	}
	return formRef{}, false
}

// formBlocksToShortcodes rewrites the block-editor embeds of the form plugins
// to their shortcodes, so one code path finds and replaces both. Formidable,
// Fluent Forms and Everest Forms are not imported: as shortcodes they are
// reported as removed forms instead of vanishing with the block comments. A block without a form
// id is left alone (the converter drops it as a comment).
func formBlocksToShortcodes(body string) string {
	if !strings.Contains(body, "<!--") {
		return body
	}
	return formBlockRe().ReplaceAllStringFunc(body, func(m string) string {
		p := formBlockRe().FindStringSubmatch(m)
		id := formBlockIDRe().FindStringSubmatch(p[2])
		if id == nil {
			return m
		}
		switch p[1] {
		case "gravityforms/form":
			return `[gravityforms id="` + id[1] + `"]`
		case "wpforms/form-selector":
			return `[wpforms id="` + id[1] + `"]`
		case "formidable/simple-form":
			return `[formidable id=` + id[1] + `]`
		case "fluentfom/guten-block":
			return `[fluentform id="` + id[1] + `"]`
		case "everest-forms/form-selector":
			return `[everest_form id="` + id[1] + `"]`
		}
		return `[ninja_form id=` + id[1] + `]`
	})
}

// scanFormRefs lists the distinct form references in a body: shortcodes
// first, then rendered wrappers, each in order of appearance.
func scanFormRefs(body string) []formRef {
	var out []formRef
	seen := map[string]bool{}
	add := func(r formRef, ok bool) {
		if ok && !seen[r.Key()] {
			seen[r.Key()] = true
			out = append(out, r)
		}
	}
	body = formBlocksToShortcodes(body)
	for _, m := range shortcodeRe().FindAllStringSubmatch(body, -1) {
		if m[1] != "/" {
			add(shortcodeFormRef(m[2], m[3]))
		}
	}
	for _, m := range idAttrRe().FindAllStringSubmatch(body, -1) {
		add(wrapperFormRef(m[1] + m[2]))
	}
	return out
}
