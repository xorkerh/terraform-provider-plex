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

var _ datasource.DataSource = &HomeUsersDataSource{}

func NewHomeUsersDataSource() datasource.DataSource { return &HomeUsersDataSource{} }

// HomeUsersDataSource lists the account's Plex Home members.
type HomeUsersDataSource struct {
	client *plexapi.Client
}

type HomeUsersDataSourceModel struct {
	ID    types.String    `tfsdk:"id"`
	Users []homeUserModel `tfsdk:"users"`
}

type homeUserModel struct {
	ID                 types.String `tfsdk:"id"`
	UUID               types.String `tfsdk:"uuid"`
	Name               types.String `tfsdk:"name"`
	Admin              types.Bool   `tfsdk:"admin"`
	Managed            types.Bool   `tfsdk:"managed"`
	Protected          types.Bool   `tfsdk:"protected"`
	RestrictionProfile types.String `tfsdk:"restriction_profile"`
}

func (d *HomeUsersDataSource) Metadata(ctx context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_home_users"
}

func (d *HomeUsersDataSource) Schema(ctx context.Context, req datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	str := func(desc string) schema.StringAttribute {
		return schema.StringAttribute{MarkdownDescription: desc, Computed: true}
	}
	boolean := func(desc string) schema.BoolAttribute {
		return schema.BoolAttribute{MarkdownDescription: desc, Computed: true}
	}
	resp.Schema = schema.Schema{
		MarkdownDescription: "Everyone in the plex.tv account's Plex Home, the account itself included. " +
			"With no Home, that's just the account. Use a managed user's `id` to import it into `plex_managed_user`.",
		Attributes: map[string]schema.Attribute{
			"id": str("Always `home_users`."),
			"users": schema.ListNestedAttribute{
				MarkdownDescription: "Home members, in the order plex.tv lists them.",
				Computed:            true,
				NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
					"id":                  str("plex.tv user id."),
					"uuid":                str("plex.tv user uuid."),
					"name":                str("Name shown in the profile picker."),
					"admin":               boolean("The account that owns the Home."),
					"managed":             boolean("A managed user (no login of its own)."),
					"protected":           boolean("Has a PIN."),
					"restriction_profile": str("`little_kid`, `older_kid`, `teen`, or null for none."),
				}},
			},
		},
	}
}

func (d *HomeUsersDataSource) Configure(ctx context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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

func (d *HomeUsersDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	users, err := d.client.HomeUsers(ctx)
	if err != nil {
		resp.Diagnostics.AddError("Reading Plex Home users", err.Error())
		return
	}
	state := HomeUsersDataSourceModel{ID: types.StringValue("home_users"), Users: []homeUserModel{}}
	state.Users = []homeUserModel{} // an empty list, not null, when there are none
	for _, u := range users {
		profile := types.StringNull()
		if u.RestrictionProfile != "" {
			profile = types.StringValue(u.RestrictionProfile)
		}
		state.Users = append(state.Users, homeUserModel{
			ID: types.StringValue(strconv.Itoa(u.ID)), UUID: types.StringValue(u.UUID),
			Name: types.StringValue(u.Title), Admin: types.BoolValue(u.Admin),
			Managed: types.BoolValue(u.Restricted && !u.Admin), Protected: types.BoolValue(u.Protected),
			RestrictionProfile: profile,
		})
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}
