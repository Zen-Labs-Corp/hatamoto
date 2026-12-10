package entity

import (
	"fmt"
	"strings"
)

// siteOrgKey is a schema root annotation listing schema.org properties that
// point at the site's organisation node ({"@id": "<base>#organization"}).
const siteOrgKey = "x-schema-org-site-org"

// maxSiteOrgProps caps the number of properties the annotation may list.
const maxSiteOrgProps = 8

// siteOrgAllowedList is the fixed list of properties that may point at the
// site's organisation. The order is only used in error messages.
var siteOrgAllowedList = []string{
	"hiringOrganization", "organizer", "provider", "publisher", "author",
	"sponsor", "funder", "seller", "brand", "producer", "copyrightHolder",
}

var siteOrgAllowed = func() map[string]bool {
	m := make(map[string]bool, len(siteOrgAllowedList))
	for _, n := range siteOrgAllowedList {
		m[n] = true
	}
	return m
}()

// validateSiteOrg checks the root annotation on save. Absent or [] is fine.
func validateSiteOrg(root map[string]any) error {
	v, ok := root[siteOrgKey]
	if !ok {
		return nil
	}
	list, ok := v.([]any)
	if !ok {
		return fmt.Errorf("%w: %s must be an array of property names", ErrInvalidSchema, siteOrgKey)
	}
	if len(list) > maxSiteOrgProps {
		return fmt.Errorf("%w: %s lists %d properties (at most %d)", ErrInvalidSchema, siteOrgKey, len(list), maxSiteOrgProps)
	}
	seen := make(map[string]bool, len(list))
	for _, item := range list {
		name, ok := item.(string)
		if !ok {
			return fmt.Errorf("%w: %s entries must be strings", ErrInvalidSchema, siteOrgKey)
		}
		if !siteOrgAllowed[name] {
			return fmt.Errorf("%w: %s: %q is not one of %s", ErrInvalidSchema, siteOrgKey, name, strings.Join(siteOrgAllowedList, ", "))
		}
		if seen[name] {
			return fmt.Errorf("%w: %s: %q is listed twice", ErrInvalidSchema, siteOrgKey, name)
		}
		seen[name] = true
	}
	return nil
}

// siteOrgProps reads a stored value leniently for printing: allowlisted
// strings only, no duplicates, at most maxSiteOrgProps. Anything malformed
// yields nil, so a bad annotation never breaks the page.
func siteOrgProps(v any) []string {
	list, ok := v.([]any)
	if !ok {
		return nil
	}
	var out []string
	seen := map[string]bool{}
	for _, item := range list {
		name, ok := item.(string)
		if !ok || !siteOrgAllowed[name] || seen[name] {
			continue
		}
		seen[name] = true
		out = append(out, name)
		if len(out) == maxSiteOrgProps {
			break
		}
	}
	return out
}

// applySiteOrgRefs adds the organisation reference for each property the
// document does not already have; a value already in the document wins.
func applySiteOrgRefs(doc map[string]any, props []string, baseURL string) {
	for _, p := range props {
		if _, ok := doc[p]; !ok {
			doc[p] = map[string]any{"@id": baseURL + "#organization"}
		}
	}
}
