// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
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
	_ resource.Resource                   = &ManagedUserResource{}
	_ resource.ResourceWithConfigure      = &ManagedUserResource{}
	_ resource.ResourceWithValidateConfig = &ManagedUserResource{}
	_ resource.ResourceWithImportState    = &ManagedUserResource{}
)

// NewManagedUserResource is what provider.go registers.
func NewManagedUserResource() resource.Resource { return &ManagedUserResource{} }

// ManagedUserResource is a Plex Home managed user: a profile with no login
// of its own, picked from "Switch user" in the Plex apps.
type ManagedUserResource struct {
	client *plexapi.Client
}

type ManagedUserResourceModel struct {
	ID                 types.String `tfsdk:"id"`
	UUID               types.String `tfsdk:"uuid"`
	Name               types.String `tfsdk:"name"`
	RestrictionProfile types.String `tfsdk:"restriction_profile"`
	Pin                types.String `tfsdk:"pin"`
	Protected          types.Bool   `tfsdk:"protected"`
}

var pinRE = regexp.MustCompile(`^[0-9]{4}$`)

func (r *ManagedUserResource) Metadata(ctx context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_managed_user"
}

func (r *ManagedUserResource) Schema(ctx context.Context, req resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "A Plex Home **managed user**: a profile with no login of its own (often a " +
			"child's), picked from *Switch user* in the Plex apps. It belongs to the plex.tv account " +
			"whose token the provider uses.\n\n" +
			"~> Creating the first managed user turns on **Plex Home** for the account, so every Plex " +
			"app signed in to it starts showing a profile picker. plex.tv turns Home off again when " +
			"the last other member is removed.\n\n" +
			"To give a managed user libraries, share with it like any other user.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				MarkdownDescription: "plex.tv user id. Use it to import.",
				Computed:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"uuid": schema.StringAttribute{
				MarkdownDescription: "plex.tv user uuid.",
				Computed:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"name": schema.StringAttribute{
				MarkdownDescription: "Name shown in the profile picker. plex.tv allows two users with the same name.",
				Required:            true,
			},
			"restriction_profile": schema.StringAttribute{
				MarkdownDescription: "Age preset: `little_kid`, `older_kid` or `teen`. Leave it out for " +
					"no restrictions.",
				Optional: true,
			},
			"pin": schema.StringAttribute{
				MarkdownDescription: "4-digit PIN asked for when switching to this user. plex.tv never " +
					"gives a PIN back, so Terraform only notices if it is removed, not if it is changed " +
					"elsewhere. Kept in state; treat state as secret.",
				Optional:  true,
				Sensitive: true,
			},
			"protected": schema.BoolAttribute{
				MarkdownDescription: "Whether the user has a PIN.",
				Computed:            true,
			},
		},
	}
}

func (r *ManagedUserResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var m ManagedUserResourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if p := m.RestrictionProfile; !p.IsNull() && !p.IsUnknown() && !slices.Contains(plexapi.RestrictionProfiles, p.ValueString()) {
		resp.Diagnostics.AddAttributeError(path.Root("restriction_profile"), "Unknown restriction profile",
			fmt.Sprintf("%q isn't one of %s. Leave it out for no restrictions.",
				p.ValueString(), strings.Join(plexapi.RestrictionProfiles, ", ")))
	}
	if p := m.Pin; !p.IsNull() && !p.IsUnknown() && !pinRE.MatchString(p.ValueString()) {
		resp.Diagnostics.AddAttributeError(path.Root("pin"), "PIN must be 4 digits", "Plex PINs are exactly 4 digits.")
	}
	if n := m.Name; !n.IsNull() && !n.IsUnknown() && strings.TrimSpace(n.ValueString()) == "" {
		resp.Diagnostics.AddAttributeError(path.Root("name"), "Name is empty", "Give the user a name.")
	}
}

func (r *ManagedUserResource) Configure(ctx context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

func (r *ManagedUserResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan ManagedUserResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	u, err := r.client.CreateManagedUser(ctx, plan.Name.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Creating managed user", err.Error())
		return
	}
	plan.ID = types.StringValue(strconv.Itoa(u.ID))
	plan.UUID = types.StringValue(u.UUID)
	plan.Protected = types.BoolValue(false)
	// From here on the user exists: save state even if a later step fails,
	// so the next apply finishes the job instead of making a second one.
	if p := plan.RestrictionProfile.ValueString(); p != "" {
		if err := r.client.SetRestrictionProfile(ctx, u.ID, p); err != nil {
			plan.RestrictionProfile = types.StringNull()
			resp.Diagnostics.AddError("Setting restriction profile", err.Error())
		}
	}
	if pin := plan.Pin.ValueString(); pin != "" {
		if err := r.client.SetManagedUserPin(ctx, u.ID, pin); err != nil {
			plan.Pin = types.StringNull()
			resp.Diagnostics.AddError("Setting PIN", err.Error())
		} else {
			plan.Protected = types.BoolValue(true)
		}
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *ManagedUserResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state ManagedUserResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	id, err := strconv.Atoi(state.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Bad managed user id", fmt.Sprintf("%q isn't a plex.tv user id", state.ID.ValueString()))
		return
	}
	u, err := r.client.ManagedUser(ctx, id)
	if errors.Is(err, plexapi.ErrNotFound) {
		resp.State.RemoveResource(ctx) // deleted outside Terraform: plan will recreate it
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Reading managed user", err.Error())
		return
	}
	state.UUID = types.StringValue(u.UUID)
	state.Name = types.StringValue(u.Title)
	state.RestrictionProfile = types.StringNull()
	if u.RestrictionProfile != "" {
		state.RestrictionProfile = types.StringValue(u.RestrictionProfile)
	}
	state.Protected = types.BoolValue(u.Protected)
	if !u.Protected {
		state.Pin = types.StringNull() // PIN removed elsewhere: plan sets it again
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *ManagedUserResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state ManagedUserResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	id, _ := strconv.Atoi(state.ID.ValueString())
	if !plan.Name.Equal(state.Name) {
		if err := r.client.RenameManagedUser(ctx, id, plan.Name.ValueString()); err != nil {
			resp.Diagnostics.AddError("Renaming managed user", err.Error())
			return
		}
	}
	if !plan.RestrictionProfile.Equal(state.RestrictionProfile) {
		if err := r.client.SetRestrictionProfile(ctx, id, plan.RestrictionProfile.ValueString()); err != nil {
			resp.Diagnostics.AddError("Setting restriction profile", err.Error())
			return
		}
	}
	plan.Protected = state.Protected
	if !plan.Pin.Equal(state.Pin) {
		if err := r.client.SetManagedUserPin(ctx, id, plan.Pin.ValueString()); err != nil {
			resp.Diagnostics.AddError("Setting PIN", err.Error())
			return
		}
		plan.Protected = types.BoolValue(plan.Pin.ValueString() != "")
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *ManagedUserResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state ManagedUserResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	id, _ := strconv.Atoi(state.ID.ValueString())
	if err := r.client.DeleteManagedUser(ctx, id); err != nil {
		resp.Diagnostics.AddError("Removing managed user", err.Error())
	}
}

// ImportState takes the plex.tv user id (see data.plex_home_users, or
// https://plex.tv/api/v2/home/users). The PIN can't be imported.
func (r *ManagedUserResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	if _, err := strconv.Atoi(req.ID); err != nil {
		resp.Diagnostics.AddError("Bad import id", "Import a managed user by its numeric plex.tv user id.")
		return
	}
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}
