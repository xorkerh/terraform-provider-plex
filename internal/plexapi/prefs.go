// SPDX-License-Identifier: MPL-2.0

package plexapi

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

// Pref is one server setting from /:/prefs (Settings → General, Network,
// Transcoder... in the Plex web app all live here).
type Pref struct {
	ID         string `json:"id"`
	Label      string `json:"label"`
	Summary    string `json:"summary"`
	Type       string `json:"type"` // bool, int, double or text
	Value      any    `json:"value"`
	Default    any    `json:"default"`
	Hidden     bool   `json:"hidden"`
	Advanced   bool   `json:"advanced"`
	Group      string `json:"group"`
	EnumValues string `json:"enumValues"` // "0:Automatic|1:Prefer speed", or ""
}

// ValueString is the value as Terraform will hold it: true/false for
// bools, plain digits for numbers, the text as-is for text.
func (p Pref) ValueString() string { return prefString(p.Value) }

// DefaultString is Plex's default, in the same form as ValueString.
func (p Pref) DefaultString() string { return prefString(p.Default) }

func prefString(v any) string {
	switch x := v.(type) {
	case bool:
		return strconv.FormatBool(x)
	case float64: // encoding/json turns every JSON number into float64
		return strconv.FormatFloat(x, 'f', -1, 64)
	case string:
		return x
	case nil:
		return ""
	}
	return ""
}

// Choices returns the allowed values of a pick-one setting, or nil if
// the setting takes anything. Plex itself does NOT enforce these: it
// happily stores ButlerStartHour=99, so the provider has to check.
func (p Pref) Choices() []string {
	if p.EnumValues == "" {
		return nil
	}
	var out []string
	for _, pair := range strings.Split(p.EnumValues, "|") {
		value, _, _ := strings.Cut(pair, ":")
		out = append(out, value)
	}
	return out
}

// ChoiceLabels maps each allowed value of a pick-one setting to the label
// Plex shows for it. It's empty, not nil, for other settings.
func (p Pref) ChoiceLabels() map[string]string {
	out := map[string]string{}
	if p.EnumValues == "" {
		return out
	}
	for _, pair := range strings.Split(p.EnumValues, "|") {
		value, label, _ := strings.Cut(pair, ":")
		out[value] = label
	}
	return out
}

// ListPrefs returns every server setting.
func (c *Client) ListPrefs(ctx context.Context) ([]Pref, error) {
	return c.listPrefsAt(ctx, "/:/prefs")
}

// SetPrefs changes several settings in one request. An unknown setting
// name makes Plex reject the whole request (400), so nothing is half done.
func (c *Client) SetPrefs(ctx context.Context, values map[string]string) error {
	return c.setPrefsAt(ctx, "/:/prefs", values)
}

// ListLibraryPrefs returns one library's settings (hidden, collectionMode,
// enableCreditsMarkerGeneration...). Which ones exist depends on the
// library's type and agent.
func (c *Client) ListLibraryPrefs(ctx context.Context, key string) ([]Pref, error) {
	return c.listPrefsAt(ctx, "/library/sections/"+key+"/prefs")
}

// SetLibraryPrefs changes several of a library's settings in one request.
// Like the server's, an unknown name fails the lot (400) and values aren't
// checked by Plex.
func (c *Client) SetLibraryPrefs(ctx context.Context, key string, values map[string]string) error {
	return c.setPrefsAt(ctx, "/library/sections/"+key+"/prefs", values)
}

func (c *Client) listPrefsAt(ctx context.Context, p string) ([]Pref, error) {
	var r struct {
		MediaContainer struct {
			Setting []Pref `json:"Setting"`
		} `json:"MediaContainer"`
	}
	if err := c.get(ctx, p, &r); err != nil {
		return nil, err
	}
	return r.MediaContainer.Setting, nil
}

func (c *Client) setPrefsAt(ctx context.Context, p string, values map[string]string) error {
	q := url.Values{}
	for k, v := range values {
		q.Set(k, v)
	}
	return c.do(ctx, http.MethodPut, p, q, nil, nil)
}

// ListItemPrefs returns one item's own settings: for a show that's
// showOrdering, episodeSort, flattenSeasons and friends; a season has only
// the language ones; episodes and agent-less movies have none.
func (c *Client) ListItemPrefs(ctx context.Context, key string) ([]Pref, error) {
	if _, err := strconv.Atoi(key); err != nil {
		return nil, fmt.Errorf("item id %q: must be a number (a rating key)", key)
	}
	var r struct {
		MediaContainer struct {
			Metadata []struct {
				Preferences struct {
					Setting []Pref `json:"Setting"`
				} `json:"Preferences"`
			} `json:"Metadata"`
		} `json:"MediaContainer"`
	}
	q := url.Values{"includePreferences": {"1"}}
	if err := c.do(ctx, http.MethodGet, "/library/metadata/"+key, q, nil, &r); err != nil {
		return nil, err
	}
	if len(r.MediaContainer.Metadata) == 0 {
		return nil, ErrNotFound
	}
	return r.MediaContainer.Metadata[0].Preferences.Setting, nil
}

// SetItemPrefs changes several of an item's settings in one request. An
// unknown name fails the lot (400); values aren't checked. Setting
// showOrdering on a show that isn't matched to an agent answers 500 even
// though the value is stored, so callers should read back rather than
// trust the status alone.
func (c *Client) SetItemPrefs(ctx context.Context, key string, values map[string]string) error {
	return c.setPrefsAt(ctx, "/library/metadata/"+key+"/prefs", values)
}
