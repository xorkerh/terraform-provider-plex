// SPDX-License-Identifier: MPL-2.0

package plexapi

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strings"
)

// filterSyntax are the filter keys that aren't library fields: sorting,
// limiting and the push/or/pop grouping the web app writes for "match any".
var filterSyntax = map[string]bool{"sort": true, "limit": true, "push": true, "pop": true, "or": true, "and": true}

// CheckFilter returns an error if a smart filter names a field the library
// doesn't have. Plex itself silently ignores unknown fields, so a typo like
// "unwatchd=1" would match the whole library instead of failing.
func (c *Client) CheckFilter(ctx context.Context, section, typ, filter string) error {
	q := url.Values{"type": {typ}, "includeMeta": {"1"}, "X-Plex-Container-Size": {"0"}, "X-Plex-Container-Start": {"0"}}
	var r struct {
		MediaContainer struct {
			Meta struct {
				Type []struct {
					Field []struct {
						Key string `json:"key"`
					} `json:"Field"`
				} `json:"Type"`
			} `json:"Meta"`
		} `json:"MediaContainer"`
	}
	if err := c.do(ctx, http.MethodGet, "/library/sections/"+section+"/all", q, nil, &r); err != nil {
		return err
	}
	known := map[string]bool{}
	for _, t := range r.MediaContainer.Meta.Type {
		for _, f := range t.Field {
			known[f.Key] = true
			// Show and music libraries prefix fields ("show.genre"); the bare
			// name works for the library's own item type too.
			if _, bare, ok := strings.Cut(f.Key, "."); ok {
				known[bare] = true
			}
		}
	}
	if len(known) == 0 {
		return nil // nothing to check against; don't block on an old server
	}
	var bad []string
	for _, part := range strings.Split(filter, "&") {
		if part == "" {
			continue
		}
		k, _, _ := strings.Cut(part, "=")
		k = strings.TrimRight(k, "!<>") // operators: !=, >>=, <<=, ...
		if k, err := url.QueryUnescape(k); err == nil && !known[k] && !filterSyntax[k] && !contains(bad, k) {
			bad = append(bad, k)
		}
	}
	if len(bad) == 0 {
		return nil
	}
	names := make([]string, 0, len(known))
	for k := range known {
		if !strings.Contains(k, ".") {
			names = append(names, k)
		}
	}
	sort.Strings(names)
	return fmt.Errorf("unknown filter field %s (Plex would silently ignore it and match everything). This library's fields: %s",
		"\""+strings.Join(bad, "\", \"")+"\"", strings.Join(names, ", "))
}
