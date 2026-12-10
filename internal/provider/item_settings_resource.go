// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/xorkerh/terraform-provider-plex/internal/plexapi"
)

var (
	_ resource.Resource                = &ItemSettingsResource{}
	_ resource.ResourceWithImportState = &ItemSettingsResource{}
	_ resource.ResourceWithModifyPlan  = &ItemSettingsResource{}
)

func NewItemSettingsResource() resource.Resource { return &ItemSettingsResource{} }

// ItemSettingsResource manages the settings one item (usually a show) has
// under Edit → Advanced in the Plex web app: episode ordering, sorting,
// seasons shown or hidden, preferred languages, auto-delete.
type ItemSettingsResource struct {
	client *plexapi.Client
}

type ItemSettingsResourceModel struct {
	ID       types.String `tfsdk:"id"`
	ItemID   types.String `tfsdk:"item_id"`
	Settings types.Map    `tfsdk:"settings"`
}

// itemSettingsBeforeKey holds, in private state, what each managed setting
// was before this resource took it over (JSON name -> value), so letting
// go of it puts that back. After an import it's unknown, and letting go
// sets Plex's default instead (for most settings, "Library default").
const itemSettingsBeforeKey = "before"

func (r *ItemSettingsResource) Metadata(ctx context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_item_settings"
}

func (r *ItemSettingsResource) Schema(ctx context.Context, req resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Manages chosen settings of one library item: the ones under **Edit → Advanced** in the Plex " +
			"web app. Shows have the most (`showOrdering` for which episode order to follow, `episodeSort`, " +
			"`flattenSeasons`, preferred audio and subtitle languages, auto-delete); seasons have only the language " +
			"ones; episodes have none. Only the settings listed are touched. Removing one from `settings`, or " +
			"destroying this resource, puts back the value it had before Terraform took it over (after an import, " +
			"which can't know that, Plex's default, usually \"Library default\").",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				MarkdownDescription: "Same as `item_id`.",
				Computed:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"item_id": schema.StringAttribute{
				MarkdownDescription: "The item's rating key, e.g. from the `plex_item` data source. Changing it " +
					"gives the old item its settings back and manages the new one.",
				Required:      true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"settings": schema.MapAttribute{
				MarkdownDescription: "Setting name → value, all as strings; for pick-one settings the value (not " +
					"the label) of a choice, e.g. `showOrdering = \"tmdbAiring\"`, `episodeSort = \"1\"` (newest " +
					"first), `flattenSeasons = \"1\"` (hide seasons). Which names exist depends on the item's type " +
					"and on whether it's matched to an agent; a wrong name is reported at plan time with the list " +
					"of names the item has. Plex accepts nonsense values without complaint, so this provider " +
					"checks every value at plan time.",
				Required:    true,
				ElementType: types.StringType,
			},
		},
	}
}

func (r *ItemSettingsResource) Configure(ctx context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

// itemSettingNames is the "where to find valid names" part of an
// unknown-name error: the names this item really has.
func itemSettingNames(prefs []plexapi.Pref) string {
	if len(prefs) == 0 {
		return "This item has no settings at all (episodes and movies without an agent have none)."
	}
	names := make([]string, 0, len(prefs))
	for _, p := range prefs {
		names = append(names, p.ID)
	}
	return "This item's settings are: " + strings.Join(names, ", ") + "."
}

// ModifyPlan checks every name and value against the item's own list.
func (r *ItemSettingsResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	if req.Plan.Raw.IsNull() || r.client == nil {
		return
	}
	var plan ItemSettingsResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() || plan.ItemID.IsUnknown() || plan.Settings.IsUnknown() {
		return
	}
	var want map[string]types.String
	resp.Diagnostics.Append(plan.Settings.ElementsAs(ctx, &want, false)...)
	if resp.Diagnostics.HasError() {
		return
	}
	prefs, err := r.client.ListItemPrefs(ctx, plan.ItemID.ValueString())
	if errors.Is(err, plexapi.ErrNotFound) {
		resp.Diagnostics.AddAttributeError(path.Root("item_id"), "No such item",
			fmt.Sprintf("Plex has no item with rating key %s.", plan.ItemID.ValueString()))
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Reading the item's settings", err.Error())
		return
	}
	byID := map[string]plexapi.Pref{}
	for _, p := range prefs {
		byID[p.ID] = p
	}
	for name, v := range want {
		if v.IsUnknown() || v.IsNull() {
			continue
		}
		at := path.Root("settings").AtMapKey(name)
		p, ok := byID[name]
		if !ok {
			resp.Diagnostics.AddAttributeError(at, "Unknown item setting", unknownSettingHelp(name, prefs, itemSettingNames(prefs)))
			continue
		}
		if problem := checkValue(p, v.ValueString()); problem != "" {
			resp.Diagnostics.AddAttributeError(at, "Invalid value for "+name, problem)
		}
	}
}

func getItemSettingsBefore(ctx context.Context, get func(context.Context, string) ([]byte, diag.Diagnostics), diags *diag.Diagnostics) map[string]string {
	out := map[string]string{}
	b, d := get(ctx, itemSettingsBeforeKey)
	diags.Append(d...)
	if len(b) > 0 {
		if err := json.Unmarshal(b, &out); err != nil {
			diags.AddWarning("Ignoring saved settings", "Couldn't read what the item had before: "+err.Error())
		}
	}
	return out
}

func setItemSettingsBefore(ctx context.Context, set func(context.Context, string, []byte) diag.Diagnostics, before map[string]string, diags *diag.Diagnostics) {
	var b []byte // nil deletes the key
	if len(before) > 0 {
		b, _ = json.Marshal(before)
	}
	diags.Append(set(ctx, itemSettingsBeforeKey, b)...)
}

// apply makes the item's settings match want. Names in had but not in want
// are given back (their saved value, else the default). before is updated
// as names are taken over and given back.
func (r *ItemSettingsResource) apply(ctx context.Context, key string, want map[string]string, had []string, before map[string]string) error {
	prefs, err := r.client.ListItemPrefs(ctx, key)
	if err != nil {
		return err
	}
	byID := map[string]plexapi.Pref{}
	for _, p := range prefs {
		byID[p.ID] = p
	}
	send := map[string]string{}
	maps.Copy(send, want)
	for name := range want {
		if _, ok := before[name]; !ok && !slices.Contains(had, name) {
			if p, ok := byID[name]; ok {
				before[name] = p.ValueString()
			}
		}
	}
	for _, name := range had {
		if _, kept := want[name]; kept {
			continue
		}
		if p, ok := byID[name]; ok { // a setting Plex dropped needs nothing
			send[name] = givenBack(p, before)
		}
		delete(before, name)
	}
	if len(send) == 0 {
		return nil
	}
	putErr := r.client.SetItemPrefs(ctx, key, send)
	// Read back whatever the status: Plex answers 500 to showOrdering on an
	// unmatched show but stores it, and a 200 doesn't prove much either.
	now, err := r.client.ListItemPrefs(ctx, key)
	if err != nil {
		return errors.Join(putErr, err)
	}
	var wrong []string
	for name, v := range send {
		i := slices.IndexFunc(now, func(p plexapi.Pref) bool { return p.ID == name })
		if i < 0 || now[i].ValueString() != v {
			got := "(gone)"
			if i >= 0 {
				got = fmt.Sprintf("%q", now[i].ValueString())
			}
			wrong = append(wrong, fmt.Sprintf("%s: sent %q, Plex has %s", name, v, got))
		}
	}
	if len(wrong) > 0 {
		slices.Sort(wrong)
		return errors.Join(putErr, fmt.Errorf("not every setting stuck:\n  %s", strings.Join(wrong, "\n  ")))
	}
	return nil
}

// givenBack is the value a setting returns to when Terraform lets go of it.
func givenBack(p plexapi.Pref, before map[string]string) string {
	if v, ok := before[p.ID]; ok {
		return v
	}
	return p.DefaultString()
}

func (r *ItemSettingsResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan ItemSettingsResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	var want map[string]string
	resp.Diagnostics.Append(plan.Settings.ElementsAs(ctx, &want, false)...)
	if resp.Diagnostics.HasError() {
		return
	}
	before := map[string]string{}
	err := r.apply(ctx, plan.ItemID.ValueString(), want, nil, before)
	setItemSettingsBefore(ctx, resp.Private.SetKey, before, &resp.Diagnostics)
	if err != nil {
		resp.Diagnostics.AddError("Changing the item's settings", err.Error())
		return
	}
	plan.ID = plan.ItemID
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

// Read replaces each managed setting's value with what Plex has, so a
// change made in the Plex web app shows up in the next plan. A setting the
// item no longer has (e.g. it was unmatched) is dropped from the state.
func (r *ItemSettingsResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state ItemSettingsResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	var managed map[string]string
	resp.Diagnostics.Append(state.Settings.ElementsAs(ctx, &managed, false)...)
	if resp.Diagnostics.HasError() {
		return
	}
	prefs, err := r.client.ListItemPrefs(ctx, state.ItemID.ValueString())
	if errors.Is(err, plexapi.ErrNotFound) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Reading the item's settings", err.Error())
		return
	}
	now := map[string]string{}
	for _, p := range prefs {
		if _, ok := managed[p.ID]; ok {
			now[p.ID] = p.ValueString()
		}
	}
	v, d := types.MapValueFrom(ctx, types.StringType, now)
	resp.Diagnostics.Append(d...)
	state.Settings = v
	state.ID = state.ItemID
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *ItemSettingsResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state ItemSettingsResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	var want, had map[string]string
	resp.Diagnostics.Append(plan.Settings.ElementsAs(ctx, &want, false)...)
	resp.Diagnostics.Append(state.Settings.ElementsAs(ctx, &had, false)...)
	if resp.Diagnostics.HasError() {
		return
	}
	before := getItemSettingsBefore(ctx, req.Private.GetKey, &resp.Diagnostics)
	err := r.apply(ctx, plan.ItemID.ValueString(), want, slices.Collect(maps.Keys(had)), before)
	setItemSettingsBefore(ctx, resp.Private.SetKey, before, &resp.Diagnostics)
	if err != nil {
		resp.Diagnostics.AddError("Changing the item's settings", err.Error())
		return
	}
	plan.ID = plan.ItemID
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

// Delete gives every managed setting back.
func (r *ItemSettingsResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state ItemSettingsResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	var had map[string]string
	resp.Diagnostics.Append(state.Settings.ElementsAs(ctx, &had, false)...)
	if resp.Diagnostics.HasError() {
		return
	}
	before := getItemSettingsBefore(ctx, req.Private.GetKey, &resp.Diagnostics)
	err := r.apply(ctx, state.ItemID.ValueString(), nil, slices.Collect(maps.Keys(had)), before)
	if errors.Is(err, plexapi.ErrNotFound) {
		return // the item is gone, and its settings with it
	}
	if err != nil {
		resp.Diagnostics.AddError("Giving the item's settings back", err.Error())
	}
}

// ImportState takes the rating key and the setting names to manage:
//
//	terraform import plex_item_settings.show 613:showOrdering,episodeSort
//
// Their current values are read from Plex. Destroying an imported resource
// sets them to Plex's defaults, since what they were before is unknown.
func (r *ItemSettingsResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	key, list, _ := strings.Cut(req.ID, ":")
	names := map[string]string{}
	for _, n := range strings.Split(list, ",") {
		if n = strings.TrimSpace(n); n != "" {
			names[n] = ""
		}
	}
	if key == "" || len(names) == 0 {
		resp.Diagnostics.AddError("Bad import ID",
			"Give the item's rating key, a colon, then the setting names, e.g. 613:showOrdering,episodeSort")
		return
	}
	prefs, err := r.client.ListItemPrefs(ctx, key)
	if errors.Is(err, plexapi.ErrNotFound) {
		resp.Diagnostics.AddError("No such item",
			fmt.Sprintf("This Plex server has no item with rating key %q. The plex_item data source looks items up by title.", key))
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Reading the item's settings", err.Error())
		return
	}
	for n := range names {
		if !slices.ContainsFunc(prefs, func(p plexapi.Pref) bool { return p.ID == n }) {
			resp.Diagnostics.AddError("Unknown item setting", unknownSettingHelp(n, prefs, itemSettingNames(prefs)))
		}
	}
	if resp.Diagnostics.HasError() {
		return
	}
	v, d := types.MapValueFrom(ctx, types.StringType, names)
	resp.Diagnostics.Append(d...)
	resp.Diagnostics.Append(resp.State.Set(ctx, &ItemSettingsResourceModel{
		ID: types.StringValue(key), ItemID: types.StringValue(key), Settings: v,
	})...)
}
