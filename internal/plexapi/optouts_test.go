// SPDX-License-Identifier: MPL-2.0

package plexapi

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
)

// fakeOptOuts answers like plex.tv (probed 2026-12-11): any key is taken,
// a bad value is 400, and the list holds only what was ever set.
func TestOptOuts(t *testing.T) {
	stored := map[string]string{}
	c := fakeClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch p := r.URL.Path; {
		case p == "/api/v2/user":
			_, _ = w.Write([]byte(`{"uuid":"abc"}`))
		case p == "/api/v2/user/abc/settings/opt_outs" && r.Method == "GET":
			_ = json.NewEncoder(w).Encode(stored)
		case p == "/api/v2/user/abc/settings/opt_outs" && r.Method == "POST":
			v := r.URL.Query().Get("value")
			if v != OptIn && v != OptOut && v != OptOutManaged {
				w.WriteHeader(400)
				return
			}
			stored[r.URL.Query().Get("key")] = v
			w.WriteHeader(201)
		default:
			w.WriteHeader(404)
		}
	}))
	ctx := context.Background()
	if got, err := c.OptOuts(ctx); err != nil || len(got) != 0 {
		t.Fatalf("fresh account: %v %v", got, err)
	}
	if err := c.SetOptOut(ctx, "tv.plex.provider.epg", OptOutManaged); err != nil {
		t.Fatal(err)
	}
	if err := c.SetOptOut(ctx, "tv.plex.provider.epg", "banana"); err == nil {
		t.Fatal("a bad value should fail")
	}
	got, err := c.OptOuts(ctx)
	if err != nil || got["tv.plex.provider.epg"] != OptOutManaged || len(got) != 1 {
		t.Fatalf("after set: %v %v", got, err)
	}
}
