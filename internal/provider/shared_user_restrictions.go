// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/boolplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/objectplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"

	"github.com/xorkerh/terraform-provider-plex/internal/plexapi"
)

// Restrictions on plex_shared_user: allow_sync, allow_camera_upload and a
// filter per library type. All are Optional+Computed: leave one out and
// whatever plex.tv has is kept (and shown in the state); set it and it's
// managed. To lift a filter, set it to {}.

// restriction is one filter attribute: its Terraform name, plex.tv's
// name, and whether it can filter by content rating (music can't).
type restriction struct {
	attr, plex string
	ratings    bool
}

var restrictions = []restriction{
	{"movie_filter", "filterMovies", true},
	{"television_filter", "filterTelevision", true},
	{"music_filter", "filterMusic", false},
}

func filterAttrTypes(ratings bool) map[string]attr.Type {
	set := types.SetType{ElemType: types.StringType}
	t := map[string]attr.Type{"allowed_labels": set, "excluded_labels": set}
	if ratings {
		t["allowed_ratings"] = set
		t["excluded_ratings"] = set
	}
	return t
}

// restrictionSchema adds the restriction attributes to plex_shared_user.
func restrictionSchema(attrs map[string]schema.Attribute) {
	note := " plex.tv keeps one set of restrictions per person: they also apply to any other server " +
		"of yours shared with them. Leave it out to keep whatever is set now."
	attrs["allow_sync"] = schema.BoolAttribute{
		MarkdownDescription: "Let them download items to their devices." + note,
		Optional:            true,
		Computed:            true,
		PlanModifiers:       []planmodifier.Bool{boolplanmodifier.UseStateForUnknown()},
	}
	attrs["allow_camera_upload"] = schema.BoolAttribute{
		MarkdownDescription: "Let them upload photos from their phone to your server." + note,
		Optional:            true,
		Computed:            true,
		PlanModifiers:       []planmodifier.Bool{boolplanmodifier.UseStateForUnknown()},
	}
	// The inner sets are Computed too: otherwise Terraform blanks them
	// whenever the whole filter is left out, and every plan shows a change.
	// filterMember then makes "filter given, this part left out" mean none.
	set := func(desc string) schema.Attribute {
		return schema.SetAttribute{
			MarkdownDescription: desc,
			Optional:            true,
			Computed:            true,
			ElementType:         types.StringType,
			PlanModifiers:       []planmodifier.Set{filterMember{}},
		}
	}
	for _, r := range restrictions {
		kind := strings.TrimSuffix(r.attr, "_filter")
		inner := map[string]schema.Attribute{
			"allowed_labels":  set("Only show items with one of these labels."),
			"excluded_labels": set("Never show items with any of these labels."),
		}
		desc := "Restrict what they see in " + kind + " libraries by label."
		if r.ratings {
			inner["allowed_ratings"] = set("Only show these content ratings, e.g. `[\"G\", \"PG\"]`.")
			inner["excluded_ratings"] = set("Never show these content ratings, e.g. `[\"R\", \"NC-17\"]`.")
			desc = "Restrict what they see in " + kind + " libraries by content rating or label."
		}
		attrs[r.attr] = schema.SingleNestedAttribute{
			MarkdownDescription: desc + " Use only one of allowed/excluded for each. `{}` lifts the restriction." + note,
			Optional:            true,
			Computed:            true,
			Attributes:          inner,
			PlanModifiers:       []planmodifier.Object{objectplanmodifier.UseStateForUnknown()},
		}
	}
}

// filterFromObject turns a filter attribute into plexapi's Filter.
func filterFromObject(o types.Object) plexapi.Filter {
	var f plexapi.Filter
	get := func(name string, into *[]string) {
		v, ok := o.Attributes()[name]
		if !ok {
			return
		}
		s, ok := v.(basetypes.SetValue)
		if !ok || s.IsNull() || s.IsUnknown() {
			return
		}
		for _, e := range s.Elements() {
			if str, ok := e.(basetypes.StringValue); ok {
				*into = append(*into, str.ValueString())
			}
		}
		sort.Strings(*into)
	}
	get("allowed_ratings", &f.AllowedRatings)
	get("excluded_ratings", &f.ExcludedRatings)
	get("allowed_labels", &f.AllowedLabels)
	get("excluded_labels", &f.ExcludedLabels)
	return f
}

// objectFromFilter is the reverse: empty lists become null, matching a
// config that leaves them out.
func objectFromFilter(f plexapi.Filter, ratings bool) (types.Object, diag.Diagnostics) {
	set := func(v []string) attr.Value {
		if len(v) == 0 {
			return types.SetNull(types.StringType)
		}
		elems := make([]attr.Value, len(v))
		for i, s := range v {
			elems[i] = types.StringValue(s)
		}
		return types.SetValueMust(types.StringType, elems)
	}
	vals := map[string]attr.Value{"allowed_labels": set(f.AllowedLabels), "excluded_labels": set(f.ExcludedLabels)}
	if ratings {
		vals["allowed_ratings"] = set(f.AllowedRatings)
		vals["excluded_ratings"] = set(f.ExcludedRatings)
	}
	return types.ObjectValue(filterAttrTypes(ratings), vals)
}

// validateRestrictions catches allowed+excluded together and values
// plex.tv can't store, at plan time.
func validateRestrictions(m SharedUserResourceModel, diags *diag.Diagnostics) {
	for _, r := range restrictions {
		o := m.filter(r.attr)
		if o.IsNull() || o.IsUnknown() {
			continue
		}
		f := filterFromObject(o)
		pairs := [][2]string{{"allowed_labels", "excluded_labels"}}
		if r.ratings {
			pairs = append(pairs, [2]string{"allowed_ratings", "excluded_ratings"})
		}
		for _, p := range pairs {
			a, aok := o.Attributes()[p[0]].(basetypes.SetValue)
			b, bok := o.Attributes()[p[1]].(basetypes.SetValue)
			if aok && bok && len(a.Elements()) > 0 && len(b.Elements()) > 0 {
				diags.AddAttributeError(path.Root(r.attr).AtName(p[1]), "Choose allowed or excluded",
					fmt.Sprintf("Plex's sharing screen offers %s or %s, not both. Use one.", p[0], p[1]))
			}
		}
		for _, v := range append(append(append(f.AllowedRatings, f.ExcludedRatings...), f.AllowedLabels...), f.ExcludedLabels...) {
			if msg := plexapi.CheckFilterValue(v); msg != "" {
				diags.AddAttributeError(path.Root(r.attr), "Invalid restriction", msg)
			}
		}
	}
}

func (m *SharedUserResourceModel) filter(name string) types.Object {
	switch name {
	case "movie_filter":
		return m.MovieFilter
	case "television_filter":
		return m.TelevisionFilter
	default:
		return m.MusicFilter
	}
}

func (m *SharedUserResourceModel) setFilter(name string, o types.Object) {
	switch name {
	case "movie_filter":
		m.MovieFilter = o
	case "television_filter":
		m.TelevisionFilter = o
	default:
		m.MusicFilter = o
	}
}

func plexBool(b bool) string {
	if b {
		return "1"
	}
	return "0"
}

// restrictionChanges is what to send plex.tv: every restriction the plan
// knows that differs from before (before is nil on create, so then it's
// every restriction the config sets).
func restrictionChanges(plan, before *SharedUserResourceModel) map[string]string {
	out := map[string]string{}
	known := func(v attr.Value) bool { return !v.IsNull() && !v.IsUnknown() }
	if known(plan.AllowSync) && (before == nil || !plan.AllowSync.Equal(before.AllowSync)) {
		out["allowSync"] = plexBool(plan.AllowSync.ValueBool())
	}
	if known(plan.AllowCameraUpload) && (before == nil || !plan.AllowCameraUpload.Equal(before.AllowCameraUpload)) {
		out["allowCameraUpload"] = plexBool(plan.AllowCameraUpload.ValueBool())
	}
	for _, r := range restrictions {
		o := plan.filter(r.attr)
		if !known(o) || (before != nil && o.Equal(before.filter(r.attr))) {
			continue
		}
		out[r.plex] = filterFromObject(o).String()
	}
	return out
}

// restrictionsFromShare copies plex.tv's restrictions into the model.
func restrictionsFromShare(s *plexapi.Share, m *SharedUserResourceModel, diags *diag.Diagnostics) {
	ss := s.SharingSettings
	m.AllowSync = types.BoolValue(ss.AllowSync)
	m.AllowCameraUpload = types.BoolValue(ss.AllowCameraUpload)
	raw := map[string]string{"filterMovies": ss.FilterMovies, "filterTelevision": ss.FilterTelevision, "filterMusic": ss.FilterMusic}
	for _, r := range restrictions {
		f, err := plexapi.ParseFilter(raw[r.plex])
		if err != nil {
			diags.AddAttributeError(path.Root(r.attr), "Unreadable restriction",
				err.Error()+"\n\nThis provider understands content-rating and label filters only. Was it set in the Plex app?")
			continue
		}
		o, d := objectFromFilter(f, r.ratings)
		diags.Append(d...)
		m.setFilter(r.attr, o)
	}
}

// otherServers names the account's OTHER servers this person is shared
// on, for the "these restrictions reach further" warning. Matches by
// plex.tv user id when known, else by username or email.
func otherServers(all []plexapi.Share, machineID string, userID int, who string) []string {
	who = strings.ToLower(who)
	seen := map[string]bool{}
	var names []string
	for _, s := range all {
		if s.MachineIdentifier == machineID {
			continue
		}
		same := (userID != 0 && s.InvitedID == userID) ||
			(who != "" && (strings.ToLower(s.Invited.Username) == who || strings.ToLower(s.InvitedEmail) == who))
		if same && !seen[s.Name] {
			seen[s.Name] = true
			names = append(names, s.Name)
		}
	}
	sort.Strings(names)
	return names
}

// filterMember plans one part of a filter (allowed_ratings...). If the
// filter is written in the config but this part isn't, it's planned as
// empty, so `{ excluded_labels = [...] }` really means only that. If the
// whole filter is left out, Terraform has already planned the current
// value, which is kept.
type filterMember struct{}

func (filterMember) Description(context.Context) string {
	return "Left out of a written filter means none."
}

func (m filterMember) MarkdownDescription(ctx context.Context) string { return m.Description(ctx) }

func (filterMember) PlanModifySet(ctx context.Context, req planmodifier.SetRequest, resp *planmodifier.SetResponse) {
	if !req.ConfigValue.IsNull() {
		return
	}
	var parent types.Object
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, req.Path.ParentPath(), &parent)...)
	if parent.IsNull() || parent.IsUnknown() {
		return
	}
	resp.PlanValue = types.SetNull(types.StringType)
}
