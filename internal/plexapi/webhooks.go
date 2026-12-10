// SPDX-License-Identifier: MPL-2.0

package plexapi

import (
	"context"
	"errors"
	"net/http"
	"slices"
)

// Webhooks live on the plex.tv account (Plex Pass), not on a server. plex.tv
// only offers "get the list" and "replace the list", so adding or removing
// one URL is read, change, write, under a lock so parallel Terraform
// operations don't overwrite each other.
const webhooksURL = "https://plex.tv/api/v2/user/webhooks"

// ErrWebhookExists is returned by AddWebhook when the URL is already there.
var ErrWebhookExists = errors.New("webhook already exists")

// Webhooks returns the account's webhook URLs, in order.
func (c *Client) Webhooks(ctx context.Context) ([]string, error) {
	var r []struct {
		URL string `json:"url"`
	}
	if err := c.get(ctx, webhooksURL, &r); err != nil {
		return nil, err
	}
	urls := make([]string, 0, len(r))
	for _, w := range r {
		urls = append(urls, w.URL)
	}
	return urls, nil
}

func (c *Client) setWebhooks(ctx context.Context, urls []string) error {
	return c.do(ctx, http.MethodPost, webhooksURL, nil, map[string][]string{"urls": urls}, nil)
}

// AddWebhook adds one URL, leaving the others alone.
func (c *Client) AddWebhook(ctx context.Context, url string) error {
	c.webhookMu.Lock()
	defer c.webhookMu.Unlock()
	urls, err := c.Webhooks(ctx)
	if err != nil {
		return err
	}
	if slices.Contains(urls, url) {
		return ErrWebhookExists
	}
	return c.setWebhooks(ctx, append(urls, url))
}

// DeleteWebhook removes one URL, leaving the others alone. Already gone
// counts as success.
func (c *Client) DeleteWebhook(ctx context.Context, url string) error {
	c.webhookMu.Lock()
	defer c.webhookMu.Unlock()
	urls, err := c.Webhooks(ctx)
	if err != nil {
		return err
	}
	keep := slices.DeleteFunc(slices.Clone(urls), func(u string) bool { return u == url })
	if len(keep) == len(urls) {
		return nil
	}
	return c.setWebhooks(ctx, keep)
}
