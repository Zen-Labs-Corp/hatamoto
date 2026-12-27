package ui

// Dropzone is the hm/dropzone partial.
type Dropzone struct {
	ID      string
	Name    string
	Accept  string
	Help    string
	MaxMB   int
	Compact bool
	// Optional drops required from the input.
	Optional bool
	// Single allows one file only.
	Single bool
	// KeepSubmit stops the script from relabelling the submit button.
	KeepSubmit bool
	// LabelledBy is the id of a visible heading that names the input.
	LabelledBy string
}
