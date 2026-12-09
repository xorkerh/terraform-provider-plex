// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"context"
	"fmt"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/xorkerh/terraform-provider-plex/internal/plexapi"
)

var (
	_ resource.Resource                = &ServerSettingsResource{}
	_ resource.ResourceWithConfigure   = &ServerSettingsResource{}
	_ resource.ResourceWithModifyPlan  = &ServerSettingsResource{}
	_ resource.ResourceWithImportState = &ServerSettingsResource{}
)

// NewServerSettingsResource is what provider.go registers.
func NewServerSettingsResource() resource.Resource { return &ServerSettingsResource{} }

// ServerSettingsResource manages a chosen handful of Plex's server settings
// (/:/prefs). Only the settings listed are touched; the rest of Plex's ~175
// are left alone. Removing one from the map, or destroying the resource,
// leaves its value as it is: Terraform just stops managing it.
type ServerSettingsResource struct {
	client *plexapi.Client
}

type ServerSettingsModel struct {
	ID       types.String `tfsdk:"id"`
	Settings types.Map    `tfsdk:"settings"`
}

func (r *ServerSettingsResource) Metadata(ctx context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_server_settings"
}

func (r *ServerSettingsResource) Schema(ctx context.Context, req resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Manages chosen Plex server settings (the ones under Settings in the Plex web app). " +
			"Only the settings listed are touched. Removing one from `settings`, or destroying this resource, " +
			"leaves its current value on the server; Terraform just stops managing it. " +
			"Use one of these per server. The `plex_server_settings` data source lists every setting name.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				MarkdownDescription: "The server's machine identifier.",
				Computed:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"settings": schema.MapAttribute{
				MarkdownDescription: "Setting name → value, all as strings: `\"true\"`/`\"false\"` for on/off settings, " +
					"digits for numbers, and for pick-one settings the value (not the label) of a choice. " +
					"Names are case-sensitive. Plex itself accepts nonsense values without complaint, " +
					"so this provider checks every value at plan time.",
				Required:    true,
				ElementType: types.StringType,
			},
		},
	}
}

func (r *ServerSettingsResource) Configure(ctx context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

// ModifyPlan runs during `terraform plan`. It's where the value checks live:
// it reads the server's list of settings and complains about anything Plex
// would reject or, worse, silently accept.
func (r *ServerSettingsResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	if req.Plan.Raw.IsNull() || r.client == nil {
		return // being destroyed, or the provider isn't configured yet
	}
	var plan ServerSettingsModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() || plan.Settings.IsUnknown() {
		return
	}
	var want map[string]types.String
	resp.Diagnostics.Append(plan.Settings.ElementsAs(ctx, &want, false)...)
	if resp.Diagnostics.HasError() {
		return
	}

	prefs, err := r.client.ListPrefs(ctx)
	if err != nil {
		resp.Diagnostics.AddError("Reading Plex settings", err.Error())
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
			resp.Diagnostics.AddAttributeError(at, "Unknown Plex setting", unknownSettingHelp(name, prefs, serverSettingsLister))
			continue
		}
		if problem := checkValue(p, v.ValueString()); problem != "" {
			resp.Diagnostics.AddAttributeError(at, "Invalid value for "+name, problem)
		}
	}
}

// checkValue returns "" if value is acceptable for p, else what's wrong.
// Values must also be in the exact form Plex hands back (e.g. "3", not
// "03"), or every plan afterwards would show a false difference.
func checkValue(p plexapi.Pref, value string) string {
	switch p.Type {
	case "bool":
		if value != "true" && value != "false" {
			return fmt.Sprintf("%s is an on/off setting: use \"true\" or \"false\", not %q.", p.ID, value)
		}
	case "int":
		n, err := strconv.Atoi(value)
		if err != nil {
			return fmt.Sprintf("%s takes a whole number, not %q.", p.ID, value)
		}
		if strconv.Itoa(n) != value {
			return fmt.Sprintf("Write %q as %q.", value, strconv.Itoa(n))
		}
	case "double":
		f, err := strconv.ParseFloat(value, 64)
		if err != nil {
			return fmt.Sprintf("%s takes a number, not %q.", p.ID, value)
		}
		if canon := strconv.FormatFloat(f, 'f', -1, 64); canon != value {
			return fmt.Sprintf("Write %q as %q (that's how Plex reports it back).", value, canon)
		}
	}
	if choices := p.Choices(); choices != nil && !slices.Contains(choices, value) {
		return fmt.Sprintf("%s must be one of these (value:label):\n  %s",
			p.ID, strings.ReplaceAll(p.EnumValues, "|", "\n  "))
	}
	return ""
}

// unknownSettingHelp suggests the right spelling when only the case is off
// (Plex's names are a mix: FriendlyName, secureConnections...).
const serverSettingsLister = "The plex_server_settings data source lists every name."

// The lister argument says where to find the valid names, such as
// serverSettingsLister.
func unknownSettingHelp(name string, prefs []plexapi.Pref, lister string) string {
	for _, p := range prefs {
		if strings.EqualFold(p.ID, name) {
			return fmt.Sprintf("Plex has no setting %q. Did you mean %q? Names are case-sensitive.", name, p.ID)
		}
	}
	return fmt.Sprintf("Plex has no setting %q. %s", name, lister)
}

func (r *ServerSettingsResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan ServerSettingsModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	r.apply(ctx, &plan, resp.Diagnostics.AddError)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *ServerSettingsResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan ServerSettingsModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	r.apply(ctx, &plan, resp.Diagnostics.AddError)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

// apply sends every managed setting in one request, then reads them back.
// Sending all (not only changed ones) also repairs any drift in one go.
func (r *ServerSettingsResource) apply(ctx context.Context, m *ServerSettingsModel, addError func(string, string)) {
	var want map[string]string
	if d := m.Settings.ElementsAs(ctx, &want, false); d.HasError() {
		addError("Reading settings from the plan", fmt.Sprint(d))
		return
	}
	if err := r.client.SetPrefs(ctx, want); err != nil {
		addError("Changing Plex settings", err.Error())
		return
	}
	srv, err := r.client.GetServer(ctx)
	if err != nil {
		addError("Reading Plex server", err.Error())
		return
	}
	m.ID = types.StringValue(srv.MachineIdentifier)
	r.readInto(ctx, m, addError)
}

func (r *ServerSettingsResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state ServerSettingsModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	r.readInto(ctx, &state, resp.Diagnostics.AddError)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

// readInto replaces each managed setting's value with what the server
// really has. That's how a change made in the Plex web app shows up in
// the next plan. A setting Plex no longer has (removed in an upgrade)
// is dropped, so the plan offers to set it again and the check explains.
func (r *ServerSettingsResource) readInto(ctx context.Context, m *ServerSettingsModel, addError func(string, string)) {
	var managed map[string]string
	if d := m.Settings.ElementsAs(ctx, &managed, false); d.HasError() {
		addError("Reading settings from the state", fmt.Sprint(d))
		return
	}
	prefs, err := r.client.ListPrefs(ctx)
	if err != nil {
		addError("Reading Plex settings", err.Error())
		return
	}
	now := map[string]string{}
	for _, p := range prefs {
		if _, ok := managed[p.ID]; ok {
			now[p.ID] = p.ValueString()
		}
	}
	v, d := types.MapValueFrom(ctx, types.StringType, now)
	if d.HasError() {
		addError("Building settings", fmt.Sprint(d))
		return
	}
	m.Settings = v
}

// Delete only forgets: Plex settings can't be "deleted", and resetting a
// real server to defaults because a block was removed would be a nasty
// surprise.
func (r *ServerSettingsResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
}

// ImportState takes the setting names to start managing, comma-separated:
//
//	terraform import plex_server_settings.this FriendlyName,ButlerStartHour
//
// Their current values are read from the server.
func (r *ServerSettingsResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	names := map[string]string{}
	for _, n := range strings.Split(req.ID, ",") {
		if n = strings.TrimSpace(n); n != "" {
			names[n] = ""
		}
	}
	if len(names) == 0 {
		resp.Diagnostics.AddError("Nothing to import",
			"Give the setting names to manage, comma-separated, e.g. FriendlyName,ButlerStartHour")
		return
	}
	prefs, err := r.client.ListPrefs(ctx)
	if err != nil {
		resp.Diagnostics.AddError("Reading Plex settings", err.Error())
		return
	}
	var missing []string
	for n := range names {
		if !slices.ContainsFunc(prefs, func(p plexapi.Pref) bool { return p.ID == n }) {
			missing = append(missing, n)
		}
	}
	if len(missing) > 0 {
		sort.Strings(missing)
		resp.Diagnostics.AddError("Unknown Plex setting", unknownSettingHelp(missing[0], prefs, serverSettingsLister))
		return
	}
	srv, err := r.client.GetServer(ctx)
	if err != nil {
		resp.Diagnostics.AddError("Reading Plex server", err.Error())
		return
	}
	v, d := types.MapValueFrom(ctx, types.StringType, names)
	resp.Diagnostics.Append(d...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), srv.MachineIdentifier)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("settings"), v)...)
	// Read runs next and fills in the real values.
}
