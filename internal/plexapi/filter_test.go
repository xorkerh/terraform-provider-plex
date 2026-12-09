// SPDX-License-Identifier: MPL-2.0

package plexapi

import (
	"reflect"
	"testing"
)

func TestFilterRoundTrip(t *testing.T) {
	cases := map[string]Filter{
		"":                                  {},
		"contentRating=G,PG|label!=scary":   {AllowedRatings: []string{"G", "PG"}, ExcludedLabels: []string{"scary"}},
		"contentRating!=R,NC-17|label=kids": {ExcludedRatings: []string{"R", "NC-17"}, AllowedLabels: []string{"kids"}},
		"label!=explicit":                   {ExcludedLabels: []string{"explicit"}},
	}
	for s, want := range cases {
		got, err := ParseFilter(s)
		if err != nil {
			t.Fatalf("ParseFilter(%q): %v", s, err)
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("ParseFilter(%q) = %+v, want %+v", s, got, want)
		}
		if got.String() != s {
			t.Errorf("round trip %q -> %q", s, got.String())
		}
	}
	if _, err := ParseFilter("year=1999"); err == nil {
		t.Error("ParseFilter accepted an unknown part")
	}
}
