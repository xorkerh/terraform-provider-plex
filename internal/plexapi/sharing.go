// SPDX-License-Identifier: MPL-2.0

package plexapi

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
)

// plex.tv's list of shares (people's access to our servers). It needs the
// server OWNER's account token, the same one the server calls use.
const sharedServersURL = "https://clients.plex.tv/api/v2/shared_servers/owned/accepted"

// SharedLibrary is one library inside a share. ID is plex.tv's own number;
// Key is the server's local section key (the "1", "2"... plex_library uses).
type SharedLibrary struct {
	ID    int    `json:"id"`
	Key   int    `json:"key"`
	Title string `json:"title"`
}

// Share is one person's access to one server.
type Share struct {
	ID                int             `json:"id"`
	Name              string          `json:"name"`
	MachineIdentifier string          `json:"machineIdentifier"`
	InvitedID         int             `json:"invitedId"`
	InvitedEmail      string          `json:"invitedEmail"`
	AllLibraries      bool            `json:"allLibraries"`
	Libraries         []SharedLibrary `json:"libraries"`
	Accepted          bool            `json:"accepted"`
	Invited           struct {
		Username string `json:"username"`
	} `json:"invited"`
	SharingSettings SharingSettings `json:"sharingSettings"`
}

// IsManaged says the share is with a managed user of the owner's Plex
// Home: those have a plex.tv id but no username or email.
func (s Share) IsManaged() bool {
	return s.InvitedID != 0 && s.Invited.Username == "" && s.InvitedEmail == ""
}

// SharingSettings are the person's restrictions. plex.tv keeps ONE set per
// person, not per server: every server the account shares with them gets
// the same ones. Filters look like "contentRating=G,PG|label!=scary";
// empty (or null, which decodes to "") means no restriction.
type SharingSettings struct {
	AllowSync         bool   `json:"allowSync"`
	AllowCameraUpload bool   `json:"allowCameraUpload"`
	FilterMovies      string `json:"filterMovies"`
	FilterTelevision  string `json:"filterTelevision"`
	FilterMusic       string `json:"filterMusic"`
}

// Accepted shares and not-yet-accepted invites live on separate lists.
const pendingSharesURL = "https://clients.plex.tv/api/v2/shared_servers/owned/pending"

// ListShares returns every share of ONE server, by machine ID: accepted
// ones first, then invites still waiting. plex.tv answers with every server
// the account owns, so we filter: a provider pointed at blue never even
// sees production's shares.
func (c *Client) ListShares(ctx context.Context, machineID string) ([]Share, error) {
	all, err := c.ListAllShares(ctx)
	if err != nil {
		return nil, err
	}
	var mine []Share
	for _, s := range all {
		if s.MachineIdentifier == machineID {
			mine = append(mine, s)
		}
	}
	return mine, nil
}

// ListAllShares returns the shares of EVERY server the account owns,
// accepted then pending. Only for spotting restrictions that reach other
// servers; everything else should use ListShares.
func (c *Client) ListAllShares(ctx context.Context) ([]Share, error) {
	var out []Share
	for _, u := range []string{sharedServersURL, pendingSharesURL} {
		var page []Share
		if err := c.get(ctx, u, &page); err != nil {
			return nil, err
		}
		out = append(out, page...)
	}
	return out, nil
}

// GetShare finds one share by id, accepted or still pending. ErrNotFound
// means it's gone: removed by hand, or the person declined.
func (c *Client) GetShare(ctx context.Context, machineID string, id int) (*Share, error) {
	shares, err := c.ListShares(ctx, machineID)
	if err != nil {
		return nil, err
	}
	for _, s := range shares {
		if s.ID != id {
			continue
		}
		if s.IsManaged() {
			if err := c.managedSettings(ctx, &s); err != nil {
				return nil, err
			}
		}
		return &s, nil
	}
	return nil, ErrNotFound
}

// plex.tv's older user list, which (unlike the share list) has a managed
// user's real restrictions. XML only.
const usersURL = "https://plex.tv/api/users"

// managedSettings fills in a managed user's restrictions. The share list
// reports them as unset even when they're not (probed 2026-12-09).
func (c *Client) managedSettings(ctx context.Context, s *Share) error {
	var r struct {
		Users []struct {
			ID                int    `xml:"id,attr"`
			AllowSync         string `xml:"allowSync,attr"`
			AllowCameraUpload string `xml:"allowCameraUpload,attr"`
			FilterMovies      string `xml:"filterMovies,attr"`
			FilterTelevision  string `xml:"filterTelevision,attr"`
			FilterMusic       string `xml:"filterMusic,attr"`
		} `xml:"User"`
	}
	if err := c.get(ctx, usersURL, &r); err != nil {
		return err
	}
	for _, u := range r.Users {
		if u.ID == s.InvitedID {
			s.SharingSettings = SharingSettings{
				AllowSync:         u.AllowSync == "1",
				AllowCameraUpload: u.AllowCameraUpload == "1",
				FilterMovies:      u.FilterMovies,
				FilterTelevision:  u.FilterTelevision,
				FilterMusic:       u.FilterMusic,
			}
			return nil
		}
	}
	return fmt.Errorf("managed user %d is shared with but missing from plex.tv's user list", s.InvitedID)
}

// plex.tv's view of one of our servers. Answers XML only.
const plexTVServerURL = "https://plex.tv/api/servers/"

// libraryIDs maps each local section key (1, 16...) to plex.tv's own
// library id, which is what the share calls take.
func (c *Client) libraryIDs(ctx context.Context, machineID string) (map[int]int, error) {
	var r struct {
		Server struct {
			Sections []struct {
				ID  int `xml:"id,attr"`
				Key int `xml:"key,attr"`
			} `xml:"Section"`
		} `xml:"Server"`
	}
	if err := c.get(ctx, plexTVServerURL+machineID, &r); err != nil {
		return nil, err
	}
	ids := make(map[int]int)
	for _, s := range r.Server.Sections {
		ids[s.Key] = s.ID
	}
	return ids, nil
}

// ShareInput is what an invite sends: who, and which libraries. Libraries
// are local section keys, the same numbers plex_library uses.
type ShareInput struct {
	// Username (or email) invites a friend. ManagedUserID shares with one
	// of your Plex Home's managed users instead: no invite, it's accepted
	// at once. Set one of them.
	Username      string
	ManagedUserID int
	AllLibraries  bool
	LibraryKeys   []int
	// Settings are restrictions to set with the invite, by plex.tv's names
	// (allowSync, filterMovies...). Only the ones listed are sent.
	Settings map[string]string
}

// shareURL is one server's share list on plex.tv: POST invites,
// and .../{id} is a single share (PUT changes it, DELETE removes it).
func shareURL(machineID string) string {
	return plexTVServerURL + machineID + "/shared_servers"
}

// plexIDs turns local section keys into plex.tv's library ids, and fails
// on a key this server doesn't have rather than silently sharing less.
func (c *Client) plexIDs(ctx context.Context, machineID string, keys []int) ([]int, error) {
	ids, err := c.libraryIDs(ctx, machineID)
	if err != nil {
		return nil, err
	}
	out := make([]int, 0, len(keys))
	for _, k := range keys {
		id, ok := ids[k]
		if !ok {
			return nil, fmt.Errorf("library %d is not on this server", k)
		}
		out = append(out, id)
	}
	return out, nil
}

// sectionIDs is what goes in library_section_ids: plex.tv's ids for the
// chosen libraries, or an empty list, which plex.tv should read as "all
// libraries, including ones added later" (the live test checks this).
func (c *Client) sectionIDs(ctx context.Context, machineID string, in ShareInput) ([]int, error) {
	if in.AllLibraries {
		return []int{}, nil
	}
	if len(in.LibraryKeys) == 0 {
		return nil, fmt.Errorf("no libraries chosen: set AllLibraries or LibraryKeys")
	}
	return c.plexIDs(ctx, machineID, in.LibraryKeys)
}

// CreateShare invites a user to this server and returns the new share's
// id. The reply also carries an accessToken, so it is never logged.
func (c *Client) CreateShare(ctx context.Context, machineID string, in ShareInput) (int, error) {
	libIDs, err := c.sectionIDs(ctx, machineID, in)
	if err != nil {
		return 0, err
	}
	who := map[string]any{"library_section_ids": libIDs}
	if in.ManagedUserID != 0 {
		who["invited_id"] = in.ManagedUserID
	} else {
		who["invited_email"] = in.Username
	}
	body := map[string]any{
		"server_id":        machineID,
		"shared_server":    who,
		"sharing_settings": sharingSettings(in.Settings),
	}
	var r struct {
		SharedServer struct {
			ID int `xml:"id,attr"`
		}
	}
	if err := c.do(ctx, http.MethodPost, shareURL(machineID), nil, body, &r); err != nil {
		return 0, err
	}
	if r.SharedServer.ID == 0 {
		return 0, fmt.Errorf("invite sent, but plex.tv's reply had no share id")
	}
	return r.SharedServer.ID, nil
}

// sharingSettings is the invite's sharing_settings: only what was asked
// for, so inviting someone doesn't reset restrictions they already have
// from another server's share.
func sharingSettings(in map[string]string) map[string]any {
	out := make(map[string]any, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}

// plex.tv's per-person settings: PUT .../{their user id}?filterMovies=...
const friendURL = "https://plex.tv/api/friends/"

// SetRestrictions changes a person's restrictions (see SharingSettings: they
// apply to every server shared with them). Only the names given change.
// userID is the share's InvitedID.
func (c *Client) SetRestrictions(ctx context.Context, userID int, settings map[string]string) error {
	if userID == 0 {
		return fmt.Errorf("plex.tv has no account id for this person yet, so their restrictions can't be changed; " +
			"this happens with an email invite to someone without a Plex account")
	}
	if len(settings) == 0 {
		return nil
	}
	q := url.Values{}
	for k, v := range settings {
		q.Set(k, v)
	}
	return c.do(ctx, http.MethodPut, fmt.Sprintf("%s%d", friendURL, userID), q, nil, nil)
}

// UpdateShare changes which libraries an existing share includes.
func (c *Client) UpdateShare(ctx context.Context, machineID string, id int, in ShareInput) error {
	libIDs, err := c.sectionIDs(ctx, machineID, in)
	if err != nil {
		return err
	}
	body := map[string]any{
		"server_id": machineID,
		"shared_server": map[string]any{
			"library_section_ids": libIDs,
		},
	}
	return c.do(ctx, http.MethodPut, fmt.Sprintf("%s/%d", shareURL(machineID), id), nil, body, nil)
}

// DeleteShare removes this ONE server's share. It deliberately doesn't use
// plex.tv's "remove friend" call, which would cut the person off every
// server the account owns. Already gone counts as success.
func (c *Client) DeleteShare(ctx context.Context, machineID string, id int) error {
	err := c.do(ctx, http.MethodDelete, fmt.Sprintf("%s/%d", shareURL(machineID), id), nil, nil, nil)
	if errors.Is(err, ErrNotFound) {
		return nil
	}
	return err
}
