// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"context"
	"fmt"
	"slices"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/xorkerh/terraform-provider-plex/internal/plexapi"
)

var (
	_ resource.Resource                   = &OnlineMediaSourcesResource{}
	_ resource.ResourceWithConfigure      = &OnlineMediaSourcesResource{}
	_ resource.ResourceWithValidateConfig = &OnlineMediaSourcesResource{}
	_ resource.ResourceWithImportState    = &OnlineMediaSourcesResource{}
)

// NewOnlineMediaSourcesResource is what provider.go registers.
func NewOnlineMediaSourcesResource() resource.Resource { return &OnlineMediaSourcesResource{} }

// OnlineMediaSourcesResource is the account's Settings → Online Media
// Sources page on plex.tv.
type OnlineMediaSourcesResource struct {
	client *plexapi.Client
}

// The words used in config, and what plex.tv stores for each.
const (
	sourceEnabled         = "enabled"
	sourceDisabled        = "disabled"
	sourceManagedDisabled = "disabled_for_managed_accounts"
)

var sourceValues = map[string]string{
	sourceEnabled:         plexapi.OptIn,
	sourceDisabled:        plexapi.OptOut,
	sourceManagedDisabled: plexapi.OptOutManaged,
}

// onlineSource is one row of the web app's page (Plex Web 4.163). choices
// are the ones the page offers for that row, and def is what it shows
// when the account has never changed the row.
type onlineSource struct {
	attr, key, title string
	choices          []string
	def              string // plex.tv's value
}

var allThree = []string{sourceEnabled, sourceDisabled, sourceManagedDisabled}

var onlineSources = []onlineSource{
	{"movies_and_shows", "tv.plex.provider.vod", "Movies & Shows (Plex's free movies and TV)", allThree, plexapi.OptIn},
	{"live_tv", "tv.plex.provider.epg", "Live TV (Plex's free live channels)", allThree, plexapi.OptOutManaged},
	{"discover_source", "includeDiscoverSource", "Discover Source (activity and trending views)",
		[]string{sourceDisabled, sourceManagedDisabled}, plexapi.OptOutManaged},
	{"more_ways_to_watch", "includeMetadataInSearch", "Display \"More Ways To Watch\" search results",
		[]string{sourceDisabled, sourceManagedDisabled}, plexapi.OptOutManaged},
	{"streaming_availability", "includeAvailabilities", "Display availabilities from other streaming services on detail pages",
		allThree, plexapi.OptIn},
	{"friends_activity", "includeSocialProof", "Display activity from my friends on detail pages",
		[]string{sourceEnabled, sourceDisabled}, plexapi.OptIn},
}

// sourceWord turns plex.tv's value into the config word. Anything
// unexpected is kept as it is, so it shows as a difference.
func sourceWord(v string) string {
	for w, pv := range sourceValues {
		if pv == v {
			return w
		}
	}
	return v
}

type OnlineMediaSourcesResourceModel struct {
	ID                    types.String `tfsdk:"id"`
	MoviesAndShows        types.String `tfsdk:"movies_and_shows"`
	LiveTV                types.String `tfsdk:"live_tv"`
	DiscoverSource        types.String `tfsdk:"discover_source"`
	MoreWaysToWatch       types.String `tfsdk:"more_ways_to_watch"`
	StreamingAvailability types.String `tfsdk:"streaming_availability"`
	FriendsActivity       types.String `tfsdk:"friends_activity"`
}

// field gives the model's attribute for a row.
func (m *OnlineMediaSourcesResourceModel) field(attr string) *types.String {
	switch attr {
	case "movies_and_shows":
		return &m.MoviesAndShows
	case "live_tv":
		return &m.LiveTV
	case "discover_source":
		return &m.DiscoverSource
	case "more_ways_to_watch":
		return &m.MoreWaysToWatch
	case "streaming_availability":
		return &m.StreamingAvailability
	case "friends_activity":
		return &m.FriendsActivity
	}
	panic("unknown online media source attribute " + attr)
}

// wanted is the plex.tv value for each row the config sets, by key.
func (m *OnlineMediaSourcesResourceModel) wanted() map[string]string {
	out := map[string]string{}
	for _, s := range onlineSources {
		if v := m.field(s.attr); !v.IsNull() && !v.IsUnknown() {
			out[s.key] = sourceValues[v.ValueString()]
		}
	}
	return out
}

// Private state "before" (shared helpers with plex_item_settings): what
// each row was before this resource took it over (key -> plex.tv value),
// so letting go of a row puts it back.

func (r *OnlineMediaSourcesResource) Metadata(ctx context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_online_media_sources"
}

func (r *OnlineMediaSourcesResource) Schema(ctx context.Context, req resource.SchemaRequest, resp *resource.SchemaResponse) {
	attrs := map[string]schema.Attribute{
		"id": schema.StringAttribute{
			MarkdownDescription: "Always `account`: there's one of these per Plex account.",
			Computed:            true,
			PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
		},
	}
	for _, s := range onlineSources {
		attrs[s.attr] = schema.StringAttribute{
			MarkdownDescription: fmt.Sprintf("%s: %s. Plex's default is `%s`.",
				s.title, quoted(s.choices), sourceWord(s.def)),
			Optional: true,
		}
	}
	resp.Schema = schema.Schema{
		MarkdownDescription: "The Plex account's online media sources (Settings → Online Media Sources in the web app): " +
			"Plex's own free movies, shows and live TV, and what Discover shows on detail pages and in search. " +
			"These belong to the account whose token the provider uses, not to a server, and apply in every Plex app " +
			"signed in to it. `disabled_for_managed_accounts` leaves a source on for you and hides it from your " +
			"Plex Home's managed users.\n\n" +
			"Set only the rows you want to manage. Removing one, or destroying the resource, puts back what it was " +
			"before Terraform took it over (after an import, Plex's default). The token must be a plex.tv account " +
			"token, not a server's own token.",
		Attributes: attrs,
	}
}

func (r *OnlineMediaSourcesResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var m OnlineMediaSourcesResourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	given := false
	for _, s := range onlineSources {
		v := m.field(s.attr)
		if v.IsNull() {
			continue
		}
		given = true
		if v.IsUnknown() || slices.Contains(s.choices, v.ValueString()) {
			continue
		}
		resp.Diagnostics.AddAttributeError(path.Root(s.attr), "Not a choice for this source",
			fmt.Sprintf("%s is %q. Plex offers %s here.", s.attr, v.ValueString(), quoted(s.choices)))
	}
	if !given {
		resp.Diagnostics.AddError("Nothing to manage",
			"Set at least one source, e.g. live_tv = \"disabled\".")
	}
}

func (r *OnlineMediaSourcesResource) Configure(ctx context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	client, ok := req.ProviderData.(*plexapi.Client)
	if !ok {
		resp.Diagnostics.AddError("Unexpected provider data", fmt.Sprintf("expected *plexapi.Client, got %T", req.ProviderData))
		return
	}
	r.client = client
}

// current is every row's value now: stored, else the default.
func current(stored map[string]string) map[string]string {
	out := map[string]string{}
	for _, s := range onlineSources {
		out[s.key] = s.def
		if v, ok := stored[s.key]; ok {
			out[s.key] = v
		}
	}
	return out
}

// apply sets the wanted rows and gives back the ones in had that are no
// longer wanted (their saved value, else the default). before is updated
// as rows are taken over and let go. Then it reads back and checks.
func (r *OnlineMediaSourcesResource) apply(ctx context.Context, want map[string]string, had []string, before map[string]string) error {
	stored, err := r.client.OptOuts(ctx)
	if err != nil {
		return err
	}
	now := current(stored)
	send := map[string]string{}
	for _, s := range onlineSources {
		v, wanted := want[s.key]
		switch {
		case wanted:
			if _, saved := before[s.key]; !saved && !slices.Contains(had, s.key) {
				before[s.key] = now[s.key]
			}
			send[s.key] = v
		case slices.Contains(had, s.key):
			send[s.key] = s.def
			if b, ok := before[s.key]; ok {
				send[s.key] = b
			}
			delete(before, s.key)
		}
	}
	for _, s := range onlineSources { // in a fixed order
		v, ok := send[s.key]
		if !ok || v == now[s.key] {
			continue
		}
		if err := r.client.SetOptOut(ctx, s.key, v); err != nil {
			return fmt.Errorf("setting %s: %w", s.attr, err)
		}
	}
	if stored, err = r.client.OptOuts(ctx); err != nil {
		return err
	}
	now = current(stored)
	for _, s := range onlineSources {
		if v, ok := send[s.key]; ok && now[s.key] != v {
			return fmt.Errorf("%s is %s after setting it to %s", s.attr, sourceWord(now[s.key]), sourceWord(v))
		}
	}
	return nil
}

// managedKeys lists the keys of the rows m sets.
func managedKeys(m OnlineMediaSourcesResourceModel) []string {
	var keys []string
	for _, s := range onlineSources {
		if !m.field(s.attr).IsNull() {
			keys = append(keys, s.key)
		}
	}
	return keys
}

func (r *OnlineMediaSourcesResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan OnlineMediaSourcesResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	before := map[string]string{}
	err := r.apply(ctx, plan.wanted(), nil, before)
	setItemSettingsBefore(ctx, resp.Private.SetKey, before, &resp.Diagnostics)
	if err != nil {
		resp.Diagnostics.AddError("Setting online media sources", err.Error())
		return
	}
	plan.ID = types.StringValue("account")
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *OnlineMediaSourcesResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state OnlineMediaSourcesResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	stored, err := r.client.OptOuts(ctx)
	if err != nil {
		resp.Diagnostics.AddError("Reading online media sources", err.Error())
		return
	}
	now := current(stored)
	imported := false
	if b, d := req.Private.GetKey(ctx, onlineSourcesImportedKey); !d.HasError() && len(b) > 0 {
		imported = true
		resp.Diagnostics.Append(resp.Private.SetKey(ctx, onlineSourcesImportedKey, nil)...)
	}
	for _, s := range onlineSources {
		f := state.field(s.attr)
		// After an import, take over every row the account has changed.
		_, changed := stored[s.key]
		if !f.IsNull() || (imported && changed) {
			*f = types.StringValue(sourceWord(now[s.key]))
		}
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *OnlineMediaSourcesResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state OnlineMediaSourcesResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	before := getItemSettingsBefore(ctx, req.Private.GetKey, &resp.Diagnostics)
	err := r.apply(ctx, plan.wanted(), managedKeys(state), before)
	setItemSettingsBefore(ctx, resp.Private.SetKey, before, &resp.Diagnostics)
	if err != nil {
		resp.Diagnostics.AddError("Setting online media sources", err.Error())
		return
	}
	plan.ID = state.ID
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *OnlineMediaSourcesResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state OnlineMediaSourcesResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	before := getItemSettingsBefore(ctx, req.Private.GetKey, &resp.Diagnostics)
	if err := r.apply(ctx, nil, managedKeys(state), before); err != nil {
		resp.Diagnostics.AddError("Putting online media sources back", err.Error())
	}
}

// Private state flag: the next Read takes over the rows the account has
// changed from Plex's defaults.
const onlineSourcesImportedKey = "imported"

// ImportState takes any id (use "account"). What the rows were before is
// unknown, so letting go of one later sets Plex's default.
func (r *OnlineMediaSourcesResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), "account")...)
	resp.Diagnostics.Append(resp.Private.SetKey(ctx, onlineSourcesImportedKey, []byte(`true`))...)
}
