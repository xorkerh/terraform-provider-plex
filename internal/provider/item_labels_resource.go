// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"context"
	"errors"
	"fmt"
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
	_ resource.Resource                   = &ItemLabelsResource{}
	_ resource.ResourceWithImportState    = &ItemLabelsResource{}
	_ resource.ResourceWithValidateConfig = &ItemLabelsResource{}
)

func NewItemLabelsResource() resource.Resource { return &ItemLabelsResource{} }

// ItemLabelsResource puts labels on one movie, show or artist.
// It owns only the labels it lists: labels added by hand in Plex stay.
type ItemLabelsResource struct {
	client *plexapi.Client
}

type ItemLabelsResourceModel struct {
	ID     types.String `tfsdk:"id"`
	ItemID types.String `tfsdk:"item_id"`
	Labels types.Set    `tfsdk:"labels"`
}

func (r *ItemLabelsResource) Metadata(ctx context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_item_labels"
}

func (r *ItemLabelsResource) Schema(ctx context.Context, req resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Labels on one movie, show, episode, artist, album or track. " +
			"Labels are what `plex_shared_user` filters exclude (`excluded_labels = [\"scary\"]`), and smart " +
			"collections can use them too (`label=Halloween`). Only the labels listed here are " +
			"managed: labels added by hand in Plex stay, and removing this resource removes only " +
			"its own. Use one `plex_item_labels` per item. Plex compares labels ignoring case " +
			"(and shows them with a capital first letter), so `kids` and `Kids` are the same label. " +
			"Labels are locked against metadata refreshes once set.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				MarkdownDescription: "Same as `item_id`.",
				Computed:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"item_id": schema.StringAttribute{
				MarkdownDescription: "The item's rating key, e.g. `data.plex_item.casino.id`.",
				Required:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"labels": schema.SetAttribute{
				MarkdownDescription: "The labels to put on the item.",
				Required:            true,
				ElementType:         types.StringType,
			},
		},
	}
}

func (r *ItemLabelsResource) Configure(ctx context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

// ValidateConfig: at least one label, none blank, no two the same apart
// from case (Plex would keep one, and the other would show as a diff forever).
func (r *ItemLabelsResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var m ItemLabelsResourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() || m.Labels.IsUnknown() || m.Labels.IsNull() {
		return
	}
	var labels []types.String
	resp.Diagnostics.Append(m.Labels.ElementsAs(ctx, &labels, false)...)
	if len(labels) == 0 {
		resp.Diagnostics.AddAttributeError(path.Root("labels"), "No labels",
			"List at least one label. To take every label off, remove the resource.")
	}
	seen := map[string]string{}
	for _, l := range labels {
		if l.IsUnknown() {
			continue
		}
		v := l.ValueString()
		if strings.TrimSpace(v) == "" {
			resp.Diagnostics.AddAttributeError(path.Root("labels"), "Blank label", "Labels can't be empty.")
			continue
		}
		if prev, ok := seen[strings.ToLower(v)]; ok {
			resp.Diagnostics.AddAttributeError(path.Root("labels"), "Duplicate label",
				fmt.Sprintf("%q and %q are the same label to Plex, which ignores case. Keep one.", prev, v))
		}
		seen[strings.ToLower(v)] = v
	}
}

// labelsOf reads a set of labels from the plan or state.
func labelsOf(ctx context.Context, s types.Set) ([]string, error) {
	var out []string
	if d := s.ElementsAs(ctx, &out, false); d.HasError() {
		return nil, fmt.Errorf("reading labels: %v", d)
	}
	return out, nil
}

// minus returns the labels in a that aren't in b, ignoring case.
func minus(a, b []string) []string {
	in := map[string]bool{}
	for _, l := range b {
		in[strings.ToLower(l)] = true
	}
	var out []string
	for _, l := range a {
		if !in[strings.ToLower(l)] {
			out = append(out, l)
		}
	}
	return out
}

func (r *ItemLabelsResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan ItemLabelsResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	labels, err := labelsOf(ctx, plan.Labels)
	if err == nil {
		err = r.apply(ctx, plan.ItemID.ValueString(), labels, nil)
	}
	if err != nil {
		resp.Diagnostics.AddError("Adding labels", err.Error())
		return
	}
	plan.ID = plan.ItemID
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

// apply adds and removes labels on one item.
func (r *ItemLabelsResource) apply(ctx context.Context, itemID string, add, remove []string) error {
	it, err := r.client.GetItem(ctx, itemID)
	if errors.Is(err, plexapi.ErrNotFound) {
		return fmt.Errorf("there's no item %s on this server", itemID)
	}
	if err != nil {
		return err
	}
	if err := r.client.RemoveLabels(ctx, it, remove); err != nil {
		return err
	}
	return r.client.AddLabels(ctx, it, add)
}

// Read keeps the labels this resource owns that are still on the item, in
// the spelling from the config. After an import (nothing owned yet) it
// takes every label the item has.
func (r *ItemLabelsResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state ItemLabelsResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	it, err := r.client.GetItem(ctx, state.ItemID.ValueString())
	if errors.Is(err, plexapi.ErrNotFound) {
		resp.State.RemoveResource(ctx) // the item was deleted, and its labels with it
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Reading labels", err.Error())
		return
	}
	current := it.Labels()
	owned := current
	if !state.Labels.IsNull() {
		mine, err := labelsOf(ctx, state.Labels)
		if err != nil {
			resp.Diagnostics.AddError("Reading labels", err.Error())
			return
		}
		gone := minus(mine, current)
		owned = minus(mine, gone)
	}
	set, d := types.SetValueFrom(ctx, types.StringType, owned)
	resp.Diagnostics.Append(d...)
	state.Labels = set
	state.ID = state.ItemID
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *ItemLabelsResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state ItemLabelsResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	want, err := labelsOf(ctx, plan.Labels)
	if err != nil {
		resp.Diagnostics.AddError("Changing labels", err.Error())
		return
	}
	had, err := labelsOf(ctx, state.Labels)
	if err != nil {
		resp.Diagnostics.AddError("Changing labels", err.Error())
		return
	}
	// A change of case only ("kids" -> "Kids") is no change to Plex.
	if err := r.apply(ctx, plan.ItemID.ValueString(), minus(want, had), minus(had, want)); err != nil {
		resp.Diagnostics.AddError("Changing labels", err.Error())
		return
	}
	plan.ID = plan.ItemID
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *ItemLabelsResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state ItemLabelsResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	had, err := labelsOf(ctx, state.Labels)
	if err != nil {
		resp.Diagnostics.AddError("Removing labels", err.Error())
		return
	}
	it, err := r.client.GetItem(ctx, state.ItemID.ValueString())
	if errors.Is(err, plexapi.ErrNotFound) {
		return
	}
	if err == nil {
		err = r.client.RemoveLabels(ctx, it, had)
	}
	if err != nil {
		resp.Diagnostics.AddError("Removing labels", err.Error())
	}
}

// ImportState takes the item's rating key and adopts every label it has.
func (r *ItemLabelsResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("item_id"), req.ID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), req.ID)...)
}
