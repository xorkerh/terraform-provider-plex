// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"context"
	"os"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/provider"
	"github.com/hashicorp/terraform-plugin-framework/provider/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/xorkerh/terraform-provider-plex/internal/plexapi"
)

var _ provider.Provider = &PlexProvider{}

// PlexProvider is the provider implementation.
type PlexProvider struct {
	// "dev" for local builds, "test" in acceptance tests, the tag on release.
	version string
}

// PlexProviderModel is the provider block in HCL.
type PlexProviderModel struct {
	URL   types.String `tfsdk:"url"`
	Token types.String `tfsdk:"token"`
}

func (p *PlexProvider) Metadata(ctx context.Context, req provider.MetadataRequest, resp *provider.MetadataResponse) {
	resp.TypeName = "plex"
	resp.Version = p.version
}

func (p *PlexProvider) Schema(ctx context.Context, req provider.SchemaRequest, resp *provider.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Manage a Plex Media Server.",
		Attributes: map[string]schema.Attribute{
			"url": schema.StringAttribute{
				MarkdownDescription: "Base URL of the Plex Media Server, e.g. `http://192.168.1.10:32400`. Can also be set with `PLEX_URL`.",
				Optional:            true,
			},
			"token": schema.StringAttribute{
				MarkdownDescription: "Plex auth token (`X-Plex-Token`). Can also be set with `PLEX_TOKEN`, which keeps it out of your .tf files.",
				Optional:            true,
				Sensitive:           true,
			},
		},
	}
}

func (p *PlexProvider) Configure(ctx context.Context, req provider.ConfigureRequest, resp *provider.ConfigureResponse) {
	var cfg PlexProviderModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// HCL wins, then the environment.
	url := os.Getenv("PLEX_URL")
	if !cfg.URL.IsNull() {
		url = cfg.URL.ValueString()
	}
	token := os.Getenv("PLEX_TOKEN")
	if !cfg.Token.IsNull() {
		token = cfg.Token.ValueString()
	}

	if url == "" {
		resp.Diagnostics.AddAttributeError(path.Root("url"), "Missing Plex URL",
			"Set url in the provider block or the PLEX_URL environment variable.")
	}
	if token == "" {
		resp.Diagnostics.AddAttributeError(path.Root("token"), "Missing Plex token",
			"Set token in the provider block or the PLEX_TOKEN environment variable.")
	}
	if resp.Diagnostics.HasError() {
		return
	}

	client := plexapi.New(url, token, p.version)
	resp.DataSourceData = client
	resp.ResourceData = client
}

func (p *PlexProvider) Resources(ctx context.Context) []func() resource.Resource {
	return []func() resource.Resource{
		NewLibraryResource,
		NewSharedUserResource,
		NewServerSettingsResource,
		NewCollectionResource,
		NewPlaylistResource,
		NewWebhookResource,
		NewManagedUserResource,
		NewItemLabelsResource,
		NewItemMetadataResource,
		NewItemArtResource,
		NewItemSettingsResource,
		NewItemTagsResource,
		NewOnlineMediaSourcesResource,
		NewLibraryHubsResource,
	}
}

func (p *PlexProvider) DataSources(ctx context.Context) []func() datasource.DataSource {
	return []func() datasource.DataSource{
		NewServerDataSource,
		NewLibrariesDataSource,
		NewSharedUsersDataSource,
		NewServerSettingsDataSource,
		NewLibraryItemsDataSource,
		NewLibrarySettingsDataSource,
		NewWebhooksDataSource,
		NewHomeUsersDataSource,
		NewItemDataSource,
		NewLibraryHubsDataSource,
		NewCollectionDataSource,
		NewPlaylistDataSource,
	}
}

func New(version string) func() provider.Provider {
	return func() provider.Provider {
		return &PlexProvider{version: version}
	}
}
