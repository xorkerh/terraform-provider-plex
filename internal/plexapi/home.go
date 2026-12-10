// SPDX-License-Identifier: MPL-2.0

package plexapi

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
)

// Plex Home lives on plex.tv. A managed user is a profile inside the
// account's Home with no login of its own (typically a child). Creating the
// first one turns Home on for the account; plex.tv removes the Home again
// once the last other member is gone. See contributing/plex-api.md.
const (
	homeUsersURL      = "https://plex.tv/api/v2/home/users"
	managedUsersURL   = "https://plex.tv/api/v2/home/users/restricted"
	managedProfileURL = "https://plex.tv/api/v2/home/users/restricted/profile"
	homeUserV1URL     = "https://plex.tv/api/home/users/" // + id: DELETE
)

// RestrictionProfiles are the age presets plex.tv accepts. No profile at
// all means unrestricted.
var RestrictionProfiles = []string{"little_kid", "older_kid", "teen"}

// HomeUser is one member of the account's Plex Home.
type HomeUser struct {
	ID                 int    `json:"id"`
	UUID               string `json:"uuid"`
	Title              string `json:"title"`
	Admin              bool   `json:"admin"`
	Restricted         bool   `json:"restricted"` // true = managed user
	Protected          bool   `json:"protected"`  // has a PIN
	RestrictionProfile string `json:"restrictionProfile"`
}

// HomeUsers lists the account's Home, admin included. No Home means just
// the admin.
func (c *Client) HomeUsers(ctx context.Context) ([]HomeUser, error) {
	var r struct {
		Users []HomeUser `json:"users"`
	}
	if err := c.get(ctx, homeUsersURL, &r); err != nil {
		return nil, err
	}
	return r.Users, nil
}

// ManagedUser finds one managed user by id, or returns ErrNotFound.
func (c *Client) ManagedUser(ctx context.Context, id int) (*HomeUser, error) {
	users, err := c.HomeUsers(ctx)
	if err != nil {
		return nil, err
	}
	for _, u := range users {
		if u.ID == id && u.Restricted {
			return &u, nil
		}
	}
	return nil, ErrNotFound
}

// CreateManagedUser adds a managed user. plex.tv allows duplicate names.
func (c *Client) CreateManagedUser(ctx context.Context, name string) (*HomeUser, error) {
	var u HomeUser
	err := c.do(ctx, http.MethodPost, managedUsersURL, url.Values{"friendlyName": {name}}, nil, &u)
	if err != nil {
		return nil, err
	}
	return &u, nil
}

// RenameManagedUser changes the name shown in the profile picker.
func (c *Client) RenameManagedUser(ctx context.Context, id int, name string) error {
	return c.do(ctx, http.MethodPost, managedUserURL(id), url.Values{"friendlyName": {name}}, nil, nil)
}

// SetManagedUserPin sets a 4-digit PIN, or removes it when pin is "".
func (c *Client) SetManagedUserPin(ctx context.Context, id int, pin string) error {
	q := url.Values{"pin": {pin}}
	if pin == "" {
		q = url.Values{"removePin": {"1"}}
	}
	return c.do(ctx, http.MethodPost, managedUserURL(id), q, nil, nil)
}

// SetRestrictionProfile sets one of RestrictionProfiles, or "" for
// unrestricted.
func (c *Client) SetRestrictionProfile(ctx context.Context, id int, profile string) error {
	body := map[string]any{"userId": id}
	if profile != "" {
		body["restrictionProfile"] = profile
	}
	return c.do(ctx, http.MethodPost, managedProfileURL, nil, body, nil)
}

// DeleteManagedUser removes a managed user from the Home. Already gone
// counts as success.
func (c *Client) DeleteManagedUser(ctx context.Context, id int) error {
	err := c.do(ctx, http.MethodDelete, homeUserV1URL+strconv.Itoa(id), nil, nil, nil)
	if errors.Is(err, ErrNotFound) {
		return nil
	}
	return err
}

func managedUserURL(id int) string { return fmt.Sprintf("%s/%d", managedUsersURL, id) }

// resourcesURL lists the servers an account can reach, each with the
// token that account uses on it.
const resourcesURL = "https://clients.plex.tv/api/v2/resources"

// ErrNoAccess means a managed user can't reach this server: nothing has
// been shared with them yet.
var ErrNoAccess = errors.New("this managed user has no access to the server")

// AsManagedUser returns a client for the same server that acts as one of
// the Home's managed users, for things a user owns, such as playlists. The
// owner can switch to a managed user without its PIN. The user's own
// plex.tv token lists the servers they can use and the token for each, so
// the user needs a share on this server first. Returns ErrNotFound if
// there's no such managed user and ErrNoAccess if nothing is shared.
//
// The owner's token can read and edit a managed user's playlist, but a
// DELETE answers 200 and leaves it in place, so writes go through this.
func (c *Client) AsManagedUser(ctx context.Context, id int) (*Client, error) {
	c.asUserMu.Lock()
	defer c.asUserMu.Unlock()
	if uc := c.asUser[id]; uc != nil {
		return uc, nil
	}
	u, err := c.ManagedUser(ctx, id)
	if err != nil {
		return nil, err
	}
	var sw struct {
		AuthToken string `json:"authToken"`
	}
	if err := c.do(ctx, http.MethodPost, homeUsersURL+"/"+u.UUID+"/switch", nil, nil, &sw); err != nil {
		return nil, fmt.Errorf("switching to managed user %d: %w", id, err)
	}
	if sw.AuthToken == "" {
		return nil, fmt.Errorf("switching to managed user %d: plex.tv sent no token", id)
	}
	srv, err := c.GetServer(ctx)
	if err != nil {
		return nil, err
	}
	var res []struct {
		ClientIdentifier string `json:"clientIdentifier"`
		AccessToken      string `json:"accessToken"`
	}
	as := New(c.BaseURL, sw.AuthToken, "")
	as.HTTPClient, as.UserAgent, as.retryDelay = c.HTTPClient, c.UserAgent, c.retryDelay
	if err := as.do(ctx, http.MethodGet, resourcesURL, nil, nil, &res); err != nil {
		return nil, fmt.Errorf("listing managed user %d's servers: %w", id, err)
	}
	for _, r := range res {
		if r.ClientIdentifier == srv.MachineIdentifier && r.AccessToken != "" {
			as.Token = r.AccessToken
			if c.asUser == nil {
				c.asUser = map[int]*Client{}
			}
			c.asUser[id] = as
			return as, nil
		}
	}
	return nil, fmt.Errorf("managed user %d: %w", id, ErrNoAccess)
}
