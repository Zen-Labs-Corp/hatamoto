// Package stdout exists so `go mod tidy` can resolve the import in
// github.com/extism/go-sdk's own tests. It declares nothing; those tests are
// never built from this repository.
package stdout
