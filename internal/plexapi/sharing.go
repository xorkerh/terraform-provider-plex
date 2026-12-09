// SPDX-License-Identifier: MPL-2.0

package plexapi

import (
	"context"
	"errors"
	"fmt"
	"net/http"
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
	MachineIdentifier string          `json:"machineIdentifier"`
	InvitedID         int             `json:"invitedId"`
	AllLibraries      bool            `json:"allLibraries"`
	Libraries         []SharedLibrary `json:"libraries"`
	Invited           struct {
		Username string `json:"username"`
	} `json:"invited"`
}

// ListShares returns the accepted shares of ONE server, by machine ID.
// plex.tv answers with every server the account owns, so we filter: a
// provider pointed at blue never even sees production's shares.
func (c *Client) ListShares(ctx context.Context, machineID string) ([]Share, error) {
	var all []Share
	if err := c.get(ctx, sharedServersURL, &all); err != nil {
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
	Username    string
	LibraryKeys []int
}

// sharedServersURL is one server's share list on plex.tv: POST invites,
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

// CreateShare invites a user to this server and returns the new share's
// id. The reply also carries an accessToken, so it is never logged.
func (c *Client) CreateShare(ctx context.Context, machineID string, in ShareInput) (int, error) {
	libIDs, err := c.plexIDs(ctx, machineID, in.LibraryKeys)
	if err != nil {
		return 0, err
	}
	body := map[string]any{
		"server_id": machineID,
		"shared_server": map[string]any{
			"library_section_ids": libIDs,
			"invited_email":       in.Username,
		},
		"sharing_settings": map[string]any{},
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

// UpdateShare changes which libraries an existing share includes.
func (c *Client) UpdateShare(ctx context.Context, machineID string, id int, libraryKeys []int) error {
	libIDs, err := c.plexIDs(ctx, machineID, libraryKeys)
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
