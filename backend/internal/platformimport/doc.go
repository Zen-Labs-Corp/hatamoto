// Package platformimport imports content exports of other publishing
// platforms: an export zip, a content JSON export and RSS/Atom feeds. Readers
// turn a file into a source-neutral Export, Scan summarises it without
// touching the database or the network, and the Runner writes it through
// entity.Service.Import with redirects, rehosted images and a URL audit.
package platformimport
