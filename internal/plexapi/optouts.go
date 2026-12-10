// SPDX-License-Identifier: MPL-2.0

package plexapi

import (
	"context"
	"net/http"
	"net/url"
)

// Online media sources (Plex's Movies & Shows, Live TV, Discover...) are
// per account, on plex.tv. The account keeps a map of key -> opt_in,
// opt_out or opt_out_managed holding only what was ever changed; anything
// missing is at the web app's default. Entries can't be deleted. plex.tv
// takes any key, so callers check them. See contributing/plex-api.md.
const (
	accountURL = "https://plex.tv/api/v2/user"
	OptIn      = "opt_in"
	OptOut     = "opt_out"
	// OptOutManaged: on for the account itself, off for its managed users.
	OptOutManaged = "opt_out_managed"
)

func (c *Client) optOutsURL(ctx context.Context) (string, error) {
	var u struct {
		UUID string `json:"uuid"`
	}
	if err := c.get(ctx, accountURL, &u); err != nil {
		return "", err
	}
	return accountURL + "/" + u.UUID + "/settings/opt_outs", nil
}

// OptOuts returns the account's stored online media source settings.
func (c *Client) OptOuts(ctx context.Context) (map[string]string, error) {
	u, err := c.optOutsURL(ctx)
	if err != nil {
		return nil, err
	}
	out := map[string]string{}
	if err := c.get(ctx, u, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// SetOptOut sets one online media source setting.
func (c *Client) SetOptOut(ctx context.Context, key, value string) error {
	u, err := c.optOutsURL(ctx)
	if err != nil {
		return err
	}
	return c.do(ctx, http.MethodPost, u, url.Values{"key": {key}, "value": {value}}, nil, nil)
}
