// SPDX-License-Identifier: MPL-2.0

package plexapi

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestCheckFilter(t *testing.T) {
	c := fakeClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("includeMeta") != "1" {
			w.WriteHeader(400)
			return
		}
		_, _ = io.WriteString(w, `{"MediaContainer":{"Meta":{"Type":[
			{"Field":[{"key":"show.title"},{"key":"show.genre"}]},
			{"Field":[{"key":"episode.unwatched"},{"key":"episode.year"}]}]}}}`)
	}))
	ctx := context.Background()
	for _, ok := range []string{
		"", "genre=Drama", "show.genre!=Drama&unwatched=1",
		"year>>=2000&year<<=2009&sort=titleSort:desc&limit=10",
		"push=1&title=A&or=1&title=B&pop=1",
	} {
		if err := c.CheckFilter(ctx, "1", "2", ok); err != nil {
			t.Errorf("%q: %v", ok, err)
		}
	}
	err := c.CheckFilter(ctx, "1", "2", "unwatchd=1&genre=x&yeer>>=2000")
	if err == nil || !strings.Contains(err.Error(), `"unwatchd", "yeer"`) || !strings.Contains(err.Error(), "genre, title, unwatched, year") {
		t.Fatalf("got %v", err)
	}
}
