package server

import "time"

// previewBar is what the visitor bar of a shared preview site shows.
type previewBar struct {
	site    string
	expires time.Time
	loc     *time.Location
}
