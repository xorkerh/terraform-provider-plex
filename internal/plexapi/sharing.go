// SPDX-License-Identifier: MPL-2.0

package plexapi

import (
	"context"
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
