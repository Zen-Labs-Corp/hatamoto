package render

import "reflect"

// SectionDotFields lists the names a section template can read on its dot
// (fields of preparedSection, the embedded Section's included, and its
// exported methods), in declaration order. theme check uses it.
func SectionDotFields() []string { return exportedNames(reflect.TypeOf(preparedSection{})) }

// SectionPageFields lists the names a section template can read under .Page.
func SectionPageFields() []string { return exportedNames(reflect.TypeOf(sectionPage{})) }

func exportedNames(t reflect.Type) []string {
	var out []string
	for _, f := range reflect.VisibleFields(t) {
		if f.IsExported() {
			out = append(out, f.Name)
		}
	}
	for i := range t.NumMethod() {
		out = append(out, t.Method(i).Name)
	}
	return out
}
