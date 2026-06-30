package main

import "strings"

// formatAddress builds a clean, postal-style address string from Nominatim's
// constituents instead of using its `display_name`, which simply concatenates
// every administrative level and so repeats overlapping ones — e.g.
//
//	"2, Macquarie Street, Quay Quarter, Sydney, Sydney CBD, Sydney, New South Wales, 2000"
//
// We pick one value per tier (street → locality detail → settlement → state →
// postcode) and drop case-insensitive duplicates, yielding:
//
//	"2, Macquarie Street, Quay Quarter, Sydney, New South Wales, 2000"
//
// Notes:
//   - `borough`/`city_district` (e.g. "Sydney CBD") is intentionally excluded:
//     it's an administrative subdivision, not part of a postal address.
//   - `country` is omitted from the string by design; it remains available in
//     the structured `address` object (Country / CountryCode).
func formatAddress(a Address) string {
	// Ordered from most to least specific. The settlement tier collapses the
	// town/city synonyms to a single value so we don't print both.
	ordered := []string{
		a.HouseNumber,
		a.Road,
		a.Neighbourhood,
		a.Suburb,
		firstNonEmpty(a.City, a.Town, a.Village, a.Municipality),
		a.State,
		a.Postcode,
	}

	parts := make([]string, 0, len(ordered))
	seen := make(map[string]struct{}, len(ordered))
	for _, p := range ordered {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		key := strings.ToLower(p)
		if _, dup := seen[key]; dup {
			continue
		}
		seen[key] = struct{}{}
		parts = append(parts, p)
	}
	return strings.Join(parts, ", ")
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}
