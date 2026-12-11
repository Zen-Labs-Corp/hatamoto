package render

import (
	"fmt"
	"html/template"
	"io"
	"runtime"
	"sync"
	"weak"
)

// Age confirmation methods an AgeGateView can ask for.
const (
	AgeMethodDOB   = "dob"
	AgeMethodYesNo = "yesno"
)

// AgeOverride is a country whose minimum age differs from the default one.
type AgeOverride struct {
	Name string
	Age  int
}

// AgeCountry is one entry of the date-of-birth form's country list.
type AgeCountry struct {
	Code string
	Name string
}

// AgeGateView feeds the "age-gate" partial. Method is AgeMethodDOB or
// AgeMethodYesNo. Heading, Message and LeaveURL are the owner's text ("" lets
// the partial use its own words, or omit the link). Action and Next are the
// form target and return path; Error is shown after a refused attempt. MinAge
// and Overrides describe the yes/no sentence; Countries fill the DOB select.
// Error is the owner-facing text; when it is empty, ErrorKind ("young" or
// "date") picks the theme string instead, with ErrMin as the age in it.
type AgeGateView struct {
	Method           string
	Heading, Message string
	LeaveURL         string
	Action, Next     string
	MinAge           int
	Overrides        []AgeOverride
	Countries        []AgeCountry
	Error            string
	HasError         bool
	ErrorKind        string
	ErrMin           int
}

// ageGateTmpl is the age-gate partial's template set, cloned from a compiled
// chain's root once and then reused by every request.
type ageGateTmpl struct {
	once sync.Once
	t    *template.Template
	err  error
}

// ageGateSets holds one ageGateTmpl per compiled chain. Keys are weak, so a
// replaced chain (theme switch, plugin change) drops its entry once collected.
var ageGateSets sync.Map // weak.Pointer[compiled] -> *ageGateTmpl

func (c *compiled) ageGate() (*template.Template, error) {
	key := weak.Make(c)
	v, loaded := ageGateSets.LoadOrStore(key, &ageGateTmpl{})
	if !loaded {
		runtime.AddCleanup(c, func(k weak.Pointer[compiled]) { ageGateSets.Delete(k) }, key)
	}
	g := v.(*ageGateTmpl)
	g.once.Do(func() {
		clone, err := c.root.Clone()
		if err != nil {
			g.err = err
			return
		}
		if clone.Lookup("age-gate") == nil {
			g.err = fmt.Errorf("render: theme has no age-gate partial")
			return
		}
		g.t = clone
	})
	return g.t, g.err
}

// RenderAgeGate writes the age-gate partial (a fragment, not a page) for
// v.AgeGate, with the theme strings and the request's overrides applied.
func (e *Engine) RenderAgeGate(w io.Writer, v *PageView) error {
	if v == nil || v.AgeGate == nil {
		return fmt.Errorf("render: age gate view missing")
	}
	return e.renderAgeGateWith(e.current(), w, v)
}

func (e *Engine) renderAgeGateWith(c *compiled, w io.Writer, v *PageView) error {
	t, err := c.ageGate()
	if err != nil {
		return err
	}
	strs := resolveStrings(c.theme.Strings, v.StringOverrides)
	nv := *v
	nv.strs = strs
	d := &pageData{PageView: nv, Strings: strs}
	return safeExecute(w, t, "age-gate", d)
}
