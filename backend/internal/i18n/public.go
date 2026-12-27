package i18n

var public = MustCatalog()

// Public returns the catalog of public core strings. It is empty until call
// sites declare their IDs; tr and the override store read it.
func Public() *Catalog { return public }
