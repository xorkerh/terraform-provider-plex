// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"context"
	"fmt"
	"strconv"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/xorkerh/terraform-provider-plex/internal/plexapi"
)

var _ datasource.DataSource = &SharedUsersDataSource{}

// NewSharedUsersDataSource is what provider.go registers.
func NewSharedUsersDataSource() datasource.DataSource { return &SharedUsersDataSource{} }

// SharedUsersDataSource lists everyone this server is shared with:
// data "plex_shared_users" "all" {}. Its main job is giving you the share
// ids that `terraform import plex_shared_user...` needs.
type SharedUsersDataSource struct {
	client *plexapi.Client
}

type SharedUsersDataSourceModel struct {
	ID     types.String      `tfsdk:"id"`
	Shares []SharedUserModel `tfsdk:"shares"`
}

// SharedUserModel is ONE entry in the shares list. Same names as the
// plex_shared_user resource, so values can be copied straight across.
type SharedUserModel struct {
	ID            types.String   `tfsdk:"id"`
	Username      types.String   `tfsdk:"username"`
	ManagedUserID types.String   `tfsdk:"managed_user_id"`
	AllLibraries  types.Bool     `tfsdk:"all_libraries"`
	LibraryKeys   []types.String `tfsdk:"library_ids"`
	Accepted      types.Bool     `tfsdk:"accepted"`
}

func (d *SharedUsersDataSource) Metadata(ctx context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_shared_users"
}

func (d *SharedUsersDataSource) Schema(ctx context.Context, req datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Lists everyone this server is shared with, including invites not accepted yet. " +
			"Handy for finding the share ids that importing `plex_shared_user` needs. Needs the server owner's token.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{MarkdownDescription: "The server's machine identifier.", Computed: true},
			"shares": schema.ListNestedAttribute{
				MarkdownDescription: "One entry per person.",
				Computed:            true,
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"id": schema.StringAttribute{
							MarkdownDescription: "plex.tv's share id: what `terraform import` takes.",
							Computed:            true,
						},
						"username": schema.StringAttribute{
							MarkdownDescription: "Their Plex username, or the email the invite went to if they haven't accepted yet. Empty for a managed user.",
							Computed:            true,
						},
						"managed_user_id": schema.StringAttribute{
							MarkdownDescription: "For a managed user of your Plex Home, their plex.tv user id (as in `plex_managed_user`). Null for everyone else.",
							Computed:            true,
						},
						"all_libraries": schema.BoolAttribute{
							MarkdownDescription: "Whether they get every library, including ones added later.",
							Computed:            true,
						},
						"library_ids": schema.SetAttribute{
							MarkdownDescription: "Section keys of the libraries they can see.",
							Computed:            true,
							ElementType:         types.StringType,
						},
						"accepted": schema.BoolAttribute{
							MarkdownDescription: "Whether they've accepted the invite.",
							Computed:            true,
						},
					},
				},
			},
		},
	}
}

func (d *SharedUsersDataSource) Configure(ctx context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	client, ok := req.ProviderData.(*plexapi.Client)
	if !ok {
		resp.Diagnostics.AddError("Unexpected provider data", fmt.Sprintf("expected *plexapi.Client, got %T", req.ProviderData))
		return
	}
	d.client = client
}

func (d *SharedUsersDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	srv, err := d.client.GetServer(ctx)
	if err != nil {
		resp.Diagnostics.AddError("Reading Plex server", err.Error())
		return
	}
	shares, err := d.client.ListShares(ctx, srv.MachineIdentifier)
	if err != nil {
		resp.Diagnostics.AddError("Listing shares", err.Error())
		return
	}

	state := SharedUsersDataSourceModel{ID: types.StringValue(srv.MachineIdentifier)}
	state.Shares = []SharedUserModel{} // an empty list, not null, when there are none
	for _, s := range shares {
		name := s.Invited.Username
		if name == "" {
			name = s.InvitedEmail // a pending invite to someone without a username yet
		}
		keys := []types.String{}
		for _, l := range s.Libraries {
			keys = append(keys, types.StringValue(strconv.Itoa(l.Key)))
		}
		managed := types.StringNull()
		if s.IsManaged() {
			managed = types.StringValue(strconv.Itoa(s.InvitedID))
		}
		state.Shares = append(state.Shares, SharedUserModel{
			ManagedUserID: managed,
			ID:            types.StringValue(strconv.Itoa(s.ID)),
			Username:      types.StringValue(name),
			AllLibraries:  types.BoolValue(s.AllLibraries),
			LibraryKeys:   keys,
			Accepted:      types.BoolValue(s.Accepted),
		})
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}
