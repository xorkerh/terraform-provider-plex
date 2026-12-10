// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"context"
	"errors"
	"fmt"
	"net/url"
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
	_ resource.Resource                   = &WebhookResource{}
	_ resource.ResourceWithConfigure      = &WebhookResource{}
	_ resource.ResourceWithValidateConfig = &WebhookResource{}
	_ resource.ResourceWithImportState    = &WebhookResource{}
)

// NewWebhookResource is what provider.go registers.
func NewWebhookResource() resource.Resource { return &WebhookResource{} }

// WebhookResource is one webhook URL on the plex.tv account. Other webhooks
// on the account, set up by hand or by other configs, are left alone.
type WebhookResource struct {
	client *plexapi.Client
}

type WebhookResourceModel struct {
	ID  types.String `tfsdk:"id"`
	URL types.String `tfsdk:"url"`
}

func (r *WebhookResource) Metadata(ctx context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_webhook"
}

func (r *WebhookResource) Schema(ctx context.Context, req resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "A webhook: Plex sends an HTTP POST to this URL on events like play, pause " +
			"and new media. Webhooks belong to the plex.tv **account** (the one whose token the " +
			"provider uses), so they fire for every server it owns. Needs Plex Pass. " +
			"Other webhooks on the account are left alone.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				MarkdownDescription: "Same as `url`.",
				Computed:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"url": schema.StringAttribute{
				MarkdownDescription: "Where Plex sends events: an `http://` or `https://` URL. " +
					"Changing it replaces the webhook.",
				Required:      true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
		},
	}
}

func (r *WebhookResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var m WebhookResourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() || m.URL.IsNull() || m.URL.IsUnknown() {
		return
	}
	u, err := url.Parse(m.URL.ValueString())
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		resp.Diagnostics.AddAttributeError(path.Root("url"), "Not a web address",
			fmt.Sprintf("%q isn't an http:// or https:// URL, which is all Plex accepts.", m.URL.ValueString()))
	}
}

func (r *WebhookResource) Configure(ctx context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

func (r *WebhookResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan WebhookResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	err := r.client.AddWebhook(ctx, plan.URL.ValueString())
	if errors.Is(err, plexapi.ErrWebhookExists) {
		resp.Diagnostics.AddAttributeError(path.Root("url"), "Webhook already exists",
			"The account already has this webhook. To manage it here, import it: "+
				"terraform import <address> '"+plan.URL.ValueString()+"'")
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Adding webhook", err.Error())
		return
	}
	plan.ID = plan.URL
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *WebhookResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state WebhookResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	urls, err := r.client.Webhooks(ctx)
	if err != nil {
		resp.Diagnostics.AddError("Reading webhooks", err.Error())
		return
	}
	if !slices.Contains(urls, state.ID.ValueString()) {
		resp.State.RemoveResource(ctx) // removed outside Terraform: plan will add it back
		return
	}
	state.URL = state.ID
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

// Update is never called with a real change: url forces a replacement.
func (r *WebhookResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan WebhookResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *WebhookResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state WebhookResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.client.DeleteWebhook(ctx, state.ID.ValueString()); err != nil {
		resp.Diagnostics.AddError("Removing webhook", err.Error())
	}
}

// ImportState takes the URL itself.
func (r *WebhookResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}
