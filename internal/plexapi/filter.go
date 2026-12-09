// SPDX-License-Identifier: MPL-2.0

package plexapi

import (
	"fmt"
	"strings"
)

// Filter is one library type's restriction (filterMovies and friends), in
// plex.tv's text form "contentRating=G,PG|label!=scary":
//
//	contentRating=  only these ratings      contentRating!=  never these
//	label=          only these labels       label!=          never these
//
// Parts are joined by "|" and values by ",", so neither may appear in a value.
type Filter struct {
	AllowedRatings  []string
	ExcludedRatings []string
	AllowedLabels   []string
	ExcludedLabels  []string
}

// filterParts is the order parts are written in, and their keys.
var filterParts = []struct {
	key   string
	field func(*Filter) *[]string
}{
	{"contentRating=", func(f *Filter) *[]string { return &f.AllowedRatings }},
	{"contentRating!=", func(f *Filter) *[]string { return &f.ExcludedRatings }},
	{"label=", func(f *Filter) *[]string { return &f.AllowedLabels }},
	{"label!=", func(f *Filter) *[]string { return &f.ExcludedLabels }},
}

// String is the form plex.tv stores. A Filter with nothing in it is "",
// which plex.tv reads as "no restriction".
func (f Filter) String() string {
	var parts []string
	for _, p := range filterParts {
		if vals := *p.field(&f); len(vals) > 0 {
			parts = append(parts, p.key+strings.Join(vals, ","))
		}
	}
	return strings.Join(parts, "|")
}

// ParseFilter reads plex.tv's text form back. It fails on anything it
// doesn't recognise, rather than silently dropping a restriction.
func ParseFilter(s string) (Filter, error) {
	var f Filter
	if s == "" {
		return f, nil
	}
	for _, part := range strings.Split(s, "|") {
		matched := false
		// "!=" keys first would also work, but "contentRating=" can't
		// match "contentRating!=..." anyway, so order doesn't matter.
		for _, p := range filterParts {
			if v, ok := strings.CutPrefix(part, p.key); ok {
				*p.field(&f) = append(*p.field(&f), strings.Split(v, ",")...)
				matched = true
				break
			}
		}
		if !matched {
			return Filter{}, fmt.Errorf("unrecognised restriction %q in %q", part, s)
		}
	}
	return f, nil
}

// CheckFilterValue says what's wrong with one rating or label, or "".
func CheckFilterValue(v string) string {
	switch {
	case strings.TrimSpace(v) == "":
		return "empty value"
	case strings.ContainsAny(v, ",|"):
		return fmt.Sprintf("%q contains \",\" or \"|\", which plex.tv uses as separators", v)
	}
	return ""
}
