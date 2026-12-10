// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/xorkerh/terraform-provider-plex/internal/plexapi"
)

// Same CRUD shape as plex_library, plus ValidateConfig: a check that runs
// on `terraform plan`, before anything is sent to Plex.
var (
	_ resource.Resource                   = &SharedUserResource{}
	_ resource.ResourceWithImportState    = &SharedUserResource{}
	_ resource.ResourceWithValidateConfig = &SharedUserResource{}
	_ resource.ResourceWithModifyPlan     = &SharedUserResource{}
	_ resource.ResourceWithUpgradeState   = &SharedUserResource{}
)

// NewSharedUserResource is what provider.go registers.
func NewSharedUserResource() resource.Resource { return &SharedUserResource{} }

// SharedUserResource is one person's access to this server:
// resource "plex_shared_user" "mom" { ... }.
type SharedUserResource struct {
	client *plexapi.Client
}

// SharedUserResourceModel is one share as Terraform sees it. LibraryKeys
// are strings so a config can say plex_library.movies.id directly.
type SharedUserResourceModel struct {
	ID            types.String `tfsdk:"id"`
	Username      types.String `tfsdk:"username"`
	ManagedUserID types.String `tfsdk:"managed_user_id"`
	AllLibraries  types.Bool   `tfsdk:"all_libraries"`
	LibraryKeys   types.Set    `tfsdk:"library_ids"`
	Accepted      types.Bool   `tfsdk:"accepted"`

	// Restrictions: see shared_user_restrictions.go.
	AllowSync         types.Bool   `tfsdk:"allow_sync"`
	AllowCameraUpload types.Bool   `tfsdk:"allow_camera_upload"`
	MovieFilter       types.Object `tfsdk:"movie_filter"`
	TelevisionFilter  types.Object `tfsdk:"television_filter"`
	MusicFilter       types.Object `tfsdk:"music_filter"`
}

func (r *SharedUserResource) Metadata(ctx context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_shared_user"
}

func (r *SharedUserResource) Schema(ctx context.Context, req resource.SchemaRequest, resp *resource.SchemaResponse) {
	attrs := map[string]schema.Attribute{}
	resp.Schema = schema.Schema{
		// Version 1 renamed library_keys to library_ids (v0.9.0).
		Version: 1,
		MarkdownDescription: "Shares this server with a Plex user or one of your Plex Home's managed users, either every library or chosen ones. " +
			"Needs the server owner's token. Removing it unshares this server only; the person stays " +
			"your Plex friend and keeps any other servers you share with them.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				MarkdownDescription: "plex.tv's id for this share.",
				Computed:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			// A share belongs to one person, so a different person is a new share.
			"username": schema.StringAttribute{
				MarkdownDescription: "The person's Plex username or email. Changing it removes this share and invites the new person. " +
					"Set this or `managed_user_id`, not both.",
				Optional:      true,
				Sensitive:     true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"managed_user_id": schema.StringAttribute{
				MarkdownDescription: "Share with a managed user of your Plex Home instead of inviting someone, " +
					"e.g. `plex_managed_user.kid.id`. There's no invite: the share is accepted at once. " +
					"plex.tv can't change a managed user's filters on an existing share, so changing " +
					"`movie_filter`, `television_filter` or `music_filter` replaces the share (it's back a moment later, " +
					"with the new filters). Changing it shares with the other user instead.",
				Optional:      true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			// Default needs Computed: "if you leave it out, it's false".
			"all_libraries": schema.BoolAttribute{
				MarkdownDescription: "Share every library, including ones added later. Set this or `library_ids`, not both.",
				Optional:            true,
				Computed:            true,
				Default:             booldefault.StaticBool(false),
			},
			"library_ids": schema.SetAttribute{
				MarkdownDescription: "Ids of the libraries to share, e.g. `[plex_library.movies.id]`. (Called `library_keys` before v0.9.0.)",
				Optional:            true,
				ElementType:         types.StringType,
			},
			// No UseStateForUnknown here: it can flip from false to true on
			// its own when they accept, and a plan must never promise a value
			// the apply then contradicts.
			"accepted": schema.BoolAttribute{
				MarkdownDescription: "Whether the person has accepted the invite yet.",
				Computed:            true,
			},
		},
	}
	restrictionSchema(attrs)
	for k, v := range attrs {
		resp.Schema.Attributes[k] = v
	}
}

// ValidateConfig turns "both or neither" into a plan-time error, instead of
// a confusing failure halfway through an apply.
func (r *SharedUserResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var m SharedUserResourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	validateRestrictions(m, &resp.Diagnostics)
	if !m.Username.IsUnknown() && !m.ManagedUserID.IsUnknown() {
		hasUser := !m.Username.IsNull() && m.Username.ValueString() != ""
		hasManaged := !m.ManagedUserID.IsNull()
		switch {
		case hasUser && hasManaged:
			resp.Diagnostics.AddAttributeError(path.Root("managed_user_id"), "Choose who to share with",
				"Set username (a friend) or managed_user_id (a managed user of your Plex Home), not both.")
		case !hasUser && !hasManaged:
			resp.Diagnostics.AddAttributeError(path.Root("username"), "Who to share with",
				"Set username (a friend's username or email) or managed_user_id (a managed user of your Plex Home).")
		case hasManaged:
			if _, err := strconv.Atoi(m.ManagedUserID.ValueString()); err != nil {
				resp.Diagnostics.AddAttributeError(path.Root("managed_user_id"), "Bad managed user id",
					fmt.Sprintf("%q is not a plex.tv user id (they're numbers, e.g. plex_managed_user.kid.id)", m.ManagedUserID.ValueString()))
			}
		}
	}
	// Unknown = it depends on something not created yet (a new library's
	// id). Terraform calls this again once it's known.
	if m.AllLibraries.IsUnknown() || m.LibraryKeys.IsUnknown() {
		return
	}
	all := m.AllLibraries.ValueBool()
	some := !m.LibraryKeys.IsNull() && len(m.LibraryKeys.Elements()) > 0
	switch {
	case all && some:
		resp.Diagnostics.AddAttributeError(path.Root("library_ids"), "Choose one way to share",
			"Set all_libraries = true or list library_ids, not both.")
	case !all && !some:
		resp.Diagnostics.AddAttributeError(path.Root("library_ids"), "Nothing to share",
			"Set all_libraries = true, or list at least one library in library_ids.")
	}
}

func (r *SharedUserResource) Configure(ctx context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

// machineID asks the server who it is. Shares live on plex.tv and are
// keyed by this id, which is what keeps blue's shares apart from prod's.
func (r *SharedUserResource) machineID(ctx context.Context) (string, error) {
	srv, err := r.client.GetServer(ctx)
	if err != nil {
		return "", err
	}
	return srv.MachineIdentifier, nil
}

func (r *SharedUserResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan SharedUserResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	in, diags := shareInput(ctx, plan)
	resp.Diagnostics.Append(diags...)
	in.Settings = restrictionChanges(&plan, nil)
	if resp.Diagnostics.HasError() {
		return
	}
	mid, err := r.machineID(ctx)
	if err != nil {
		resp.Diagnostics.AddError("Reading Plex server", err.Error())
		return
	}

	id, err := r.client.CreateShare(ctx, mid, in)
	if err != nil {
		resp.Diagnostics.AddError("Sharing Plex server",
			err.Error()+"\n\nIf this person already has access, import their share instead: terraform import <address> <share id>")
		return
	}
	s, err := r.client.GetShare(ctx, mid, id)
	if err != nil {
		resp.Diagnostics.AddError("Reading new share",
			fmt.Sprintf("The invite was sent (share %d), but reading it back failed: %v\nImport it with that id.", id, err))
		return
	}
	fromShare(ctx, s, &plan, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

// Read is drift detection again: a share removed in the Plex app drops out
// of the state, and the next plan offers to invite them again.
func (r *SharedUserResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state SharedUserResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	id, err := strconv.Atoi(state.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Bad share id", fmt.Sprintf("%q is not a share id (they're numbers)", state.ID.ValueString()))
		return
	}
	mid, err := r.machineID(ctx)
	if err != nil {
		resp.Diagnostics.AddError("Reading Plex server", err.Error())
		return
	}

	s, err := r.client.GetShare(ctx, mid, id)
	if errors.Is(err, plexapi.ErrNotFound) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Reading share", err.Error())
		return
	}
	fromShare(ctx, s, &state, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *SharedUserResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state SharedUserResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	changes := restrictionChanges(&plan, &state)
	in, diags := shareInput(ctx, plan)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	id, err := strconv.Atoi(plan.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Bad share id", err.Error())
		return
	}
	mid, err := r.machineID(ctx)
	if err != nil {
		resp.Diagnostics.AddError("Reading Plex server", err.Error())
		return
	}

	if err := r.client.UpdateShare(ctx, mid, id, in); err != nil {
		resp.Diagnostics.AddError("Updating share", err.Error())
		return
	}
	s, err := r.client.GetShare(ctx, mid, id)
	if err != nil {
		resp.Diagnostics.AddError("Reading share", err.Error())
		return
	}
	if len(changes) > 0 {
		if err := r.client.SetRestrictions(ctx, s.InvitedID, changes); err != nil {
			resp.Diagnostics.AddError("Changing restrictions", err.Error())
			return
		}
		if s, err = r.client.GetShare(ctx, mid, id); err != nil {
			resp.Diagnostics.AddError("Reading share", err.Error())
			return
		}
	}
	fromShare(ctx, s, &plan, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

// Delete unshares THIS server only (see DeleteShare).
func (r *SharedUserResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state SharedUserResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	id, err := strconv.Atoi(state.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Bad share id", err.Error())
		return
	}
	mid, err := r.machineID(ctx)
	if err != nil {
		resp.Diagnostics.AddError("Reading Plex server", err.Error())
		return
	}
	if err := r.client.DeleteShare(ctx, mid, id); err != nil {
		resp.Diagnostics.AddError("Removing share", err.Error())
	}
}

// ImportState adopts a share that already exists:
//
//	terraform import plex_shared_user.mom 44389774
//
// A managed user's share imports with managed_user_id set, a friend's
// with their username.
// The id is the "id" field of plex.tv's share list. Read fills in the rest.
func (r *SharedUserResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}

// shareInput turns the Terraform model into what the API client sends.
func shareInput(ctx context.Context, m SharedUserResourceModel) (plexapi.ShareInput, diag.Diagnostics) {
	var diags diag.Diagnostics
	in := plexapi.ShareInput{Username: m.Username.ValueString(), AllLibraries: m.AllLibraries.ValueBool()}
	if !m.ManagedUserID.IsNull() {
		id, err := strconv.Atoi(m.ManagedUserID.ValueString())
		if err != nil {
			diags.AddAttributeError(path.Root("managed_user_id"), "Bad managed user id", err.Error())
		}
		in.ManagedUserID = id
	}
	if in.AllLibraries {
		return in, diags
	}
	var keys []string
	diags.Append(m.LibraryKeys.ElementsAs(ctx, &keys, false)...)
	for _, k := range keys {
		n, err := strconv.Atoi(k)
		if err != nil {
			diags.AddAttributeError(path.Root("library_ids"), "Bad library key",
				fmt.Sprintf("%q is not a library key (they look like \"3\")", k))
			continue
		}
		in.LibraryKeys = append(in.LibraryKeys, n)
	}
	return in, diags
}

// fromShare copies what plex.tv says into the model.
func fromShare(ctx context.Context, s *plexapi.Share, m *SharedUserResourceModel, diags *diag.Diagnostics) {
	m.ID = types.StringValue(strconv.Itoa(s.ID))
	m.Accepted = types.BoolValue(s.Accepted)
	m.AllLibraries = types.BoolValue(s.AllLibraries)
	restrictionsFromShare(s, m, diags)

	// Only on import: otherwise keep what the config says, because the
	// config may hold their email while plex.tv reports their username.
	// A managed user has no username, so an import of one fills in
	// managed_user_id instead.
	if (m.Username.IsNull() || m.Username.ValueString() == "") && m.ManagedUserID.IsNull() {
		if s.IsManaged() {
			m.Username = types.StringNull()
			m.ManagedUserID = types.StringValue(strconv.Itoa(s.InvitedID))
		} else {
			m.Username = types.StringValue(s.Invited.Username)
		}
	}

	switch {
	case s.AllLibraries:
		// plex.tv lists every library here, but the config leaves
		// library_ids out, so the state must too or every plan shows a diff.
		m.LibraryKeys = types.SetNull(types.StringType)
	case !s.Accepted && len(s.Libraries) == 0:
		// A pending invite may not list its libraries yet. Keep what we
		// asked for rather than plan an endless "update".
	default:
		keys := make([]string, 0, len(s.Libraries))
		for _, l := range s.Libraries {
			keys = append(keys, strconv.Itoa(l.Key))
		}
		set, d := types.SetValueFrom(ctx, types.StringType, keys)
		diags.Append(d...)
		m.LibraryKeys = set
	}
}

// ModifyPlan warns when a restriction change will reach further than this
// server: plex.tv keeps one set per person, so a person shared on two of
// your servers gets the same restrictions on both.
func (r *SharedUserResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	if req.Plan.Raw.IsNull() || r.client == nil {
		return
	}
	var plan SharedUserResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	var before *SharedUserResourceModel
	if !req.State.Raw.IsNull() {
		var state SharedUserResourceModel
		resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
		before = &state
	}
	if resp.Diagnostics.HasError() {
		return
	}
	// plex.tv ignores filter changes for a managed user's existing share
	// (it answers 200 and keeps the old ones), but a new share sets them.
	if before != nil && !plan.ManagedUserID.IsNull() {
		for _, rs := range restrictions {
			o := plan.filter(rs.attr)
			if !o.IsUnknown() && !o.IsNull() && !o.Equal(before.filter(rs.attr)) {
				resp.RequiresReplace = append(resp.RequiresReplace, path.Root(rs.attr))
			}
		}
	}
	changes := restrictionChanges(&plan, before)
	if len(changes) == 0 {
		return
	}
	mid, err := r.machineID(ctx)
	if err != nil {
		return // only a warning; the apply reports real errors
	}
	all, err := r.client.ListAllShares(ctx)
	if err != nil {
		return
	}
	userID := 0
	if n, err := strconv.Atoi(plan.ManagedUserID.ValueString()); err == nil {
		userID = n
	}
	if before != nil {
		for _, s := range all {
			if strconv.Itoa(s.ID) == before.ID.ValueString() {
				userID = s.InvitedID
			}
		}
	}
	if others := otherServers(all, mid, userID, plan.Username.ValueString()); len(others) > 0 {
		resp.Diagnostics.AddAttributeWarning(path.Root("username"), "Restrictions apply to all your servers",
			fmt.Sprintf("plex.tv keeps one set of restrictions per person, so this change also applies to their share of: %s.",
				strings.Join(others, ", ")))
	}
}

// UpgradeState: version 0 state called library_ids "library_keys".
func (r *SharedUserResource) UpgradeState(ctx context.Context) map[int64]resource.StateUpgrader {
	return map[int64]resource.StateUpgrader{0: renameUpgrader(map[string]string{"library_keys": "library_ids"})}
}
