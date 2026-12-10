// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"context"
	"errors"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/xorkerh/terraform-provider-plex/internal/plexapi"
)

// A data source only READS. A resource OWNS something: Terraform creates it,
// keeps its ID in the state file, and from then on compares the config to
// reality and fixes the difference. That needs four methods instead of one:
// Create, Read, Update, Delete ("CRUD"), plus ImportState for libraries
// that already existed before Terraform.
var (
	_ resource.Resource                 = &LibraryResource{}
	_ resource.ResourceWithImportState  = &LibraryResource{}
	_ resource.ResourceWithModifyPlan   = &LibraryResource{}
	_ resource.ResourceWithUpgradeState = &LibraryResource{}
)

// NewLibraryResource is what provider.go registers.
func NewLibraryResource() resource.Resource { return &LibraryResource{} }

// LibraryResource manages one library: resource "plex_library" "movies" { ... }.
type LibraryResource struct {
	client *plexapi.Client
}

// LibraryResourceModel is one library as Terraform sees it.
// Locations is a types.Set, not a list: Plex sorts the folders itself, and a
// set means "order doesn't matter", so ["/b", "/a"] never shows as a change.
type LibraryResourceModel struct {
	ID        types.String `tfsdk:"id"`
	Title     types.String `tfsdk:"title"`
	Type      types.String `tfsdk:"type"`
	Agent     types.String `tfsdk:"agent"`
	Scanner   types.String `tfsdk:"scanner"`
	Language  types.String `tfsdk:"language"`
	Locations types.Set    `tfsdk:"locations"`
	UUID      types.String `tfsdk:"uuid"`
	Settings  types.Map    `tfsdk:"settings"`
}

// Plex's usual agent and scanner for each library type, used when the
// config leaves them out. (Checked against plex-blue, 2026-12-07.)
var (
	defaultAgent = map[string]string{
		"movie":  "tv.plex.agents.movie",
		"show":   "tv.plex.agents.series",
		"artist": "tv.plex.agents.music",
		"photo":  "tv.plex.agents.none",
	}
	defaultScanner = map[string]string{
		"movie":  "Plex Movie",
		"show":   "Plex TV Series",
		"artist": "Plex Music",
		"photo":  "Plex Photo Scanner",
	}
)

func (r *LibraryResource) Metadata(ctx context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_library"
}

func (r *LibraryResource) Schema(ctx context.Context, req resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		// Version 1 renamed name to title (v0.9.0); UpgradeState moves old state.
		Version: 1,
		MarkdownDescription: "A Plex library (section). Changing `type` deletes and recreates the library, " +
			"because Plex can't change it in place. Plex does not check that the folders exist.",
		Attributes: map[string]schema.Attribute{
			// Computed = Plex decides it. UseStateForUnknown = "it won't change
			// on update, so show the old value in the plan, not (known after apply)".
			"id": schema.StringAttribute{
				MarkdownDescription: "The library's section key, e.g. `3`.",
				Computed:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"title": schema.StringAttribute{
				MarkdownDescription: "Name shown in Plex. (Called `name` before v0.9.0.)",
				Required:            true,
			},
			// RequiresReplace: this is your 400 from `PUT ?type=show`, as a rule.
			"type": schema.StringAttribute{
				MarkdownDescription: "`movie`, `show`, `artist` or `photo`. Changing it recreates the library.",
				Required:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			// Optional + Computed = "you may set it; if you don't, we fill it in".
			"agent": schema.StringAttribute{
				MarkdownDescription: "Metadata agent. Defaults to Plex's usual agent for the `type`.",
				Optional:            true,
				Computed:            true,
				PlanModifiers:       []planmodifier.String{byType{defaultAgent}},
			},
			"scanner": schema.StringAttribute{
				MarkdownDescription: "Scanner. Defaults to Plex's usual scanner for the `type`.",
				Optional:            true,
				Computed:            true,
				PlanModifiers:       []planmodifier.String{byType{defaultScanner}},
			},
			"language": schema.StringAttribute{
				MarkdownDescription: "Metadata language. Defaults to `en-US`.",
				Optional:            true,
				Computed:            true,
				PlanModifiers:       []planmodifier.String{byType{nil}},
			},
			"locations": schema.SetAttribute{
				MarkdownDescription: "Folders on the Plex server this library scans.",
				Required:            true,
				ElementType:         types.StringType,
			},
			"uuid": schema.StringAttribute{
				MarkdownDescription: "The library's UUID.",
				Computed:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"settings": schema.MapAttribute{
				MarkdownDescription: "The library's advanced settings, by Plex's name: for example " +
					"`hidden = \"1\"` (keep it off the Home screen), `collectionMode`, " +
					"`enableCreditsMarkerGeneration`. Values are strings, written the way Plex " +
					"reports them: `\"true\"`/`\"false\"` for on/off, numbers for choices. " +
					"Only the settings listed here are managed; leaving one out (or removing it later) " +
					"leaves its value alone. The `plex_library_settings` data source lists every name, " +
					"value and choice for a library.",
				Optional:    true,
				ElementType: types.StringType,
			},
		},
	}
}

func (r *LibraryResource) Configure(ctx context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

// Create runs on `terraform apply` for a library that isn't in the state yet.
// It's your curl POST: read the plan, send it, save what Plex answers.
func (r *LibraryResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan LibraryResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	in, diags := toInput(ctx, plan)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	lib, err := r.client.CreateLibrary(ctx, in)
	if err != nil {
		resp.Diagnostics.AddError("Creating Plex library", err.Error())
		return
	}
	resp.Diagnostics.Append(fromAPI(ctx, lib, &plan)...)

	// Save the library first, without settings: if applying them fails, it
	// is still tracked, and the next plan offers the settings again.
	want := plan.Settings
	plan.Settings = types.MapNull(types.StringType)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
	if resp.Diagnostics.HasError() || want.IsNull() {
		return
	}
	plan.Settings = want
	r.applySettings(ctx, &plan, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

// Read runs on every plan/refresh: "what does Plex look like right now?"
// If the library was deleted by hand, we drop it from the state, and the
// next plan offers to create it again. That's drift detection.
func (r *LibraryResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state LibraryResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	lib, err := r.client.GetLibrary(ctx, state.ID.ValueString())
	if errors.Is(err, plexapi.ErrNotFound) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Reading Plex library", err.Error())
		return
	}
	resp.Diagnostics.Append(fromAPI(ctx, lib, &state)...)
	r.readSettings(ctx, &state, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

// Update runs when the config and Plex differ on anything except type.
// It's your curl PUT, then a fresh read so the state matches Plex exactly.
func (r *LibraryResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan LibraryResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	in, diags := toInput(ctx, plan)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	key := plan.ID.ValueString()
	if err := r.client.UpdateLibrary(ctx, key, in); err != nil {
		resp.Diagnostics.AddError("Updating Plex library", err.Error())
		return
	}
	lib, err := r.client.GetLibrary(ctx, key)
	if err != nil {
		resp.Diagnostics.AddError("Reading Plex library after update", err.Error())
		return
	}
	resp.Diagnostics.Append(fromAPI(ctx, lib, &plan)...)
	r.applySettings(ctx, &plan, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

// Delete runs on `terraform destroy`, or when the library leaves the config.
// It's your curl DELETE. Already-gone is fine (DeleteLibrary handles the 404).
// Deleting a library removes it from Plex only; the media files stay on disk.
func (r *LibraryResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state LibraryResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.client.DeleteLibrary(ctx, state.ID.ValueString()); err != nil {
		resp.Diagnostics.AddError("Deleting Plex library", err.Error())
	}
}

// ImportState adopts a library that already exists:
//
//	terraform import plex_library.movies 3
//
// It just stores the key as the id. Terraform then calls Read, which fills
// in everything else.
func (r *LibraryResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}

// toInput converts Terraform's model into what the API client wants.
func toInput(ctx context.Context, m LibraryResourceModel) (plexapi.LibraryInput, diag.Diagnostics) {
	var locs []string
	diags := m.Locations.ElementsAs(ctx, &locs, false) // set of strings -> []string
	return plexapi.LibraryInput{
		Name:      m.Title.ValueString(),
		Type:      m.Type.ValueString(),
		Agent:     m.Agent.ValueString(),
		Scanner:   m.Scanner.ValueString(),
		Language:  m.Language.ValueString(),
		Locations: locs,
	}, diags
}

// fromAPI copies what Plex says into the model (the reverse of toInput).
func fromAPI(ctx context.Context, l *plexapi.Library, m *LibraryResourceModel) diag.Diagnostics {
	locs := make([]string, 0, len(l.Locations))
	for _, loc := range l.Locations {
		locs = append(locs, loc.Path)
	}
	set, diags := types.SetValueFrom(ctx, types.StringType, locs)
	m.ID = types.StringValue(l.Key)
	m.Title = types.StringValue(l.Title)
	m.Type = types.StringValue(l.Type)
	m.Agent = types.StringValue(l.Agent)
	m.Scanner = types.StringValue(l.Scanner)
	m.Language = types.StringValue(l.Language)
	m.Locations = set
	m.UUID = types.StringValue(l.UUID)
	return diags
}

// byType is a plan modifier: it decides agent/scanner/language when the
// config leaves them out.
//   - Same library, same type: keep what Plex already has. (So an imported
//     library with a custom agent isn't "fixed" just because you omitted it.)
//   - New library, or type changed: use the default for the type
//     (or en-US when there's no table, i.e. language).
type byType struct{ defaults map[string]string }

func (m byType) Description(ctx context.Context) string {
	return "Defaults to Plex's usual value for the library type, keeping the existing value when the type is unchanged."
}

func (m byType) MarkdownDescription(ctx context.Context) string { return m.Description(ctx) }

func (m byType) PlanModifyString(ctx context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse) {
	if !req.ConfigValue.IsNull() {
		return // the user set it; respect that
	}
	var planType, stateType types.String
	resp.Diagnostics.Append(req.Plan.GetAttribute(ctx, path.Root("type"), &planType)...)
	if planType.IsUnknown() {
		return // type not known yet (comes from another resource); leave "known after apply"
	}
	if !req.StateValue.IsNull() {
		resp.Diagnostics.Append(req.State.GetAttribute(ctx, path.Root("type"), &stateType)...)
		if stateType.Equal(planType) {
			resp.PlanValue = req.StateValue
			return
		}
	}
	if m.defaults == nil {
		resp.PlanValue = types.StringValue("en-US")
		return
	}
	if v, ok := m.defaults[planType.ValueString()]; ok {
		resp.PlanValue = types.StringValue(v)
	}
}

// libraryPrefsLister tells people where to look up a library's setting names.
const libraryPrefsLister = "The plex_library_settings data source lists every name for this library."

// ModifyPlan checks settings at plan time for a library that already
// exists. Plex accepts nonsense (collectionMode = 9, a bool of "abc"), so
// without this a typo would apply "successfully" and do nothing useful.
// A new library has no settings list yet; it's checked during apply.
func (r *LibraryResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	if req.Plan.Raw.IsNull() || req.State.Raw.IsNull() || r.client == nil {
		return // being created or destroyed, or the provider isn't configured yet
	}
	var plan, state LibraryResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() || plan.Settings.IsNull() || plan.Settings.IsUnknown() {
		return
	}
	if !plan.Type.Equal(state.Type) {
		return // being replaced: the new library's settings are checked at apply
	}
	want, diags := settingsMap(ctx, plan.Settings)
	resp.Diagnostics.Append(diags...)
	if diags.HasError() {
		return
	}
	prefs, err := r.client.ListLibraryPrefs(ctx, state.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Reading library settings", err.Error())
		return
	}
	for name, msg := range checkSettings(want, prefs, libraryPrefsLister) {
		resp.Diagnostics.AddAttributeError(path.Root("settings").AtMapKey(name), "Invalid library setting", msg)
	}
}

// settingsMap turns the settings attribute into a plain map, skipping
// values that aren't known yet.
func settingsMap(ctx context.Context, m types.Map) (map[string]string, diag.Diagnostics) {
	var raw map[string]types.String
	diags := m.ElementsAs(ctx, &raw, false)
	out := map[string]string{}
	for k, v := range raw {
		if !v.IsNull() && !v.IsUnknown() {
			out[k] = v.ValueString()
		}
	}
	return out, diags
}

// checkSettings returns a message per bad setting: unknown names, and
// values Plex would store but can't use.
func checkSettings(want map[string]string, prefs []plexapi.Pref, lister string) map[string]string {
	byID := map[string]plexapi.Pref{}
	for _, p := range prefs {
		byID[p.ID] = p
	}
	bad := map[string]string{}
	for name, v := range want {
		p, ok := byID[name]
		if !ok {
			bad[name] = unknownSettingHelp(name, prefs, lister)
			continue
		}
		if msg := checkValue(p, v); msg != "" {
			bad[name] = msg
		}
	}
	return bad
}

// applySettings checks and sends the planned settings, then reads them back.
func (r *LibraryResource) applySettings(ctx context.Context, m *LibraryResourceModel, diags *diag.Diagnostics) {
	if m.Settings.IsNull() {
		return
	}
	want, d := settingsMap(ctx, m.Settings)
	diags.Append(d...)
	if diags.HasError() || len(want) == 0 {
		return
	}
	key := m.ID.ValueString()
	prefs, err := r.client.ListLibraryPrefs(ctx, key)
	if err != nil {
		diags.AddError("Reading library settings", err.Error())
		return
	}
	if bad := checkSettings(want, prefs, libraryPrefsLister); len(bad) > 0 {
		for name, msg := range bad {
			diags.AddAttributeError(path.Root("settings").AtMapKey(name), "Invalid library setting", msg)
		}
		return
	}
	if err := r.client.SetLibraryPrefs(ctx, key, want); err != nil {
		diags.AddError("Changing library settings", err.Error())
		return
	}
	r.readSettings(ctx, m, diags)
}

// readSettings refreshes the managed settings from Plex, so a change made
// in the Plex web app shows up as a diff. Settings this library no longer
// has are dropped (the next plan then shows them being added, and the
// plan-time check explains why that won't work).
func (r *LibraryResource) readSettings(ctx context.Context, m *LibraryResourceModel, diags *diag.Diagnostics) {
	if m.Settings.IsNull() {
		return
	}
	var managed map[string]types.String
	diags.Append(m.Settings.ElementsAs(ctx, &managed, false)...)
	if diags.HasError() {
		return
	}
	prefs, err := r.client.ListLibraryPrefs(ctx, m.ID.ValueString())
	if err != nil {
		diags.AddError("Reading library settings", err.Error())
		return
	}
	now := map[string]string{}
	for _, p := range prefs {
		if _, ok := managed[p.ID]; ok {
			now[p.ID] = p.ValueString()
		}
	}
	v, d := types.MapValueFrom(ctx, types.StringType, now)
	diags.Append(d...)
	m.Settings = v
}

// UpgradeState: version 0 state called the title "name".
func (r *LibraryResource) UpgradeState(ctx context.Context) map[int64]resource.StateUpgrader {
	return map[int64]resource.StateUpgrader{0: renameUpgrader(map[string]string{"name": "title"})}
}
