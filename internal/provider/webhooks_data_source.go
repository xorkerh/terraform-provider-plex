// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/xorkerh/terraform-provider-plex/internal/plexapi"
)

var _ datasource.DataSource = &WebhooksDataSource{}

func NewWebhooksDataSource() datasource.DataSource { return &WebhooksDataSource{} }

// WebhooksDataSource lists the account's webhook URLs.
type WebhooksDataSource struct {
	client *plexapi.Client
}

type WebhooksDataSourceModel struct {
	ID   types.String `tfsdk:"id"`
	URLs types.List   `tfsdk:"urls"`
}

func (d *WebhooksDataSource) Metadata(ctx context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_webhooks"
}

func (d *WebhooksDataSource) Schema(ctx context.Context, req datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Every webhook URL on the plex.tv account, including ones not managed by Terraform. Needs Plex Pass.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{MarkdownDescription: "Always `webhooks`.", Computed: true},
			"urls": schema.ListAttribute{
				MarkdownDescription: "The webhook URLs, in the order Plex lists them.",
				Computed:            true,
				ElementType:         types.StringType,
			},
		},
	}
}

func (d *WebhooksDataSource) Configure(ctx context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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

func (d *WebhooksDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	urls, err := d.client.Webhooks(ctx)
	if err != nil {
		resp.Diagnostics.AddError("Reading webhooks", err.Error())
		return
	}
	if urls == nil {
		urls = []string{} // an empty list, not null, when there are none
	}
	list, diags := types.ListValueFrom(ctx, types.StringType, urls)
	resp.Diagnostics.Append(diags...)
	state := WebhooksDataSourceModel{ID: types.StringValue("webhooks"), URLs: list}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}
