// SPDX-License-Identifier: MPL-2.0

package plexapi

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestEscapeAll(t *testing.T) {
	if got, want := escapeAll("kids ok, 100%&more"), "kids%20ok%2C%20100%25%26more"; got != want {
		t.Errorf("escapeAll = %q, want %q", got, want)
	}
}

// The label edits go to the item's library with its type number, and the
// removal list arrives (after Go's own decoding) still escaped once per name.
func TestLabelRequests(t *testing.T) {
	var got []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		got = append(got, r.Method+" "+r.URL.Path+" type="+q.Get("type")+" id="+q.Get("id")+
			" add="+q.Get("label[0].tag.tag")+","+q.Get("label[1].tag.tag")+" locked="+q.Get("label.locked")+
			" rm="+q.Get("label[].tag.tag-"))
	}))
	defer srv.Close()
	c := New(srv.URL, "t", "test")
	it := &ItemDetail{RatingKey: "7", Type: "show", SectionID: "3"}
	ctx := context.Background()
	if err := c.AddLabels(ctx, it, []string{"kids ok", "a,b"}); err != nil {
		t.Fatal(err)
	}
	if err := c.RemoveLabels(ctx, it, []string{"kids ok", "a,b"}); err != nil {
		t.Fatal(err)
	}
	if err := c.AddLabels(ctx, &ItemDetail{RatingKey: "8", Type: "clip", SectionID: "3"}, []string{"x"}); err == nil {
		t.Error("an unknown item type should be refused")
	}
	want := []string{
		"PUT /library/sections/3/all type=2 id=7 add=kids ok,a,b locked=1 rm=",
		"PUT /library/sections/3/all type=2 id=7 add=, locked= rm=kids%20ok,a%2Cb",
	}
	if len(got) != len(want) {
		t.Fatalf("got %d requests: %q", len(got), got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("request %d:\n got %s\nwant %s", i, got[i], want[i])
		}
	}
}
