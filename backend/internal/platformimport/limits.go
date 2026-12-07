package platformimport

// MaxFileBytes caps an uploaded file. It equals importjob.MaxWXRBytes (a test
// there asserts it; importjob imports this package, not the reverse).
const MaxFileBytes = 256 << 20

// Limits bound what an untrusted export may cost.
type Limits struct {
	Entries     int   // zip entries
	File        int64 // bytes of one unpacked file
	Total       int64 // bytes of all unpacked files
	Ratio       int64 // unpacked:packed ratio of one file
	Path        int   // bytes of an entry name
	XMLDepth    int   // element nesting
	XMLElements int   // elements of one XML file
	Items       int   // posts, tags or authors of one export
}

// DefaultLimits are the limits of uploads and the CLI.
func DefaultLimits() Limits {
	return Limits{Entries: 20000, File: 64 << 20, Total: 512 << 20, Ratio: 200, Path: 255,
		XMLDepth: 64, XMLElements: 5_000_000, Items: 50000}
}
