// SPDX-License-Identifier: MPL-2.0

package plexapi

import (
	"context"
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

// ListPrefs returns every server setting.
func (c *Client) ListPrefs(ctx context.Context) ([]Pref, error) {
	var r struct {
		MediaContainer struct {
			Setting []Pref `json:"Setting"`
		} `json:"MediaContainer"`
	}
	if err := c.get(ctx, "/:/prefs", &r); err != nil {
		return nil, err
	}
	return r.MediaContainer.Setting, nil
}

// SetPrefs changes several settings in one request. An unknown setting
// name makes Plex reject the whole request (400), so nothing is half done.
func (c *Client) SetPrefs(ctx context.Context, values map[string]string) error {
	q := url.Values{}
	for k, v := range values {
		q.Set(k, v)
	}
	return c.do(ctx, http.MethodPut, "/:/prefs", q, nil, nil)
}
