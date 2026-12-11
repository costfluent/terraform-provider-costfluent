package resources

import (
	"context"
	"encoding/json"
	"io"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/costfluent/terraform-provider-costfluent/internal/apidiag"
	"github.com/costfluent/terraform-provider-costfluent/internal/costfluent"
	"github.com/costfluent/terraform-provider-costfluent/internal/validators"
	"github.com/hashicorp/terraform-plugin-framework-validators/listvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var (
	_ resource.Resource                = &VirtualTagResource{}
	_ resource.ResourceWithConfigure   = &VirtualTagResource{}
	_ resource.ResourceWithModifyPlan  = &VirtualTagResource{}
	_ resource.ResourceWithImportState = &VirtualTagResource{}
)

type VirtualTagResource struct {
	managed
}

type VirtualTagResourceModel struct {
	ID               types.String                  `tfsdk:"id"`
	WorkspaceID      types.String                  `tfsdk:"workspace_id"`
	Key              types.String                  `tfsdk:"key"`
	Description      types.String                  `tfsdk:"description"`
	DefaultValue     types.String                  `tfsdk:"default_value"`
	CollapsedTagKeys types.List                    `tfsdk:"collapsed_tag_keys"`
	Rules            []VirtualTagRuleModel         `tfsdk:"rule"`
	ValueMap         []VirtualTagValueMappingModel `tfsdk:"value_map"`
	CreatedAt        types.String                  `tfsdk:"created_at"`
	UpdatedAt        types.String                  `tfsdk:"updated_at"`
}

type VirtualTagRuleModel struct {
	Value  types.String `tfsdk:"value"`
	Filter types.String `tfsdk:"filter"`
}

type VirtualTagValueMappingModel struct {
	Spellings []types.String `tfsdk:"spellings"`
	Value     types.String   `tfsdk:"value"`
}

// virtualTagDescriptionMaxLength is the API's limit on a virtual tag description.
const virtualTagDescriptionMaxLength = 1000

// virtualTagDescription matches a description the API stores as written. The API stores one that is
// empty or all whitespace as none, so letting one through would save the tag and then fail the apply
// as an inconsistent result. Its whitespace is .NET's: Unicode White_Space, which RE2's \s alone
// is not.
var virtualTagDescription = regexp.MustCompile(`[^\s\x{0B}\x{85}\p{Z}]`)

func NewVirtualTagResource() resource.Resource {
	return &VirtualTagResource{managed{name: "virtual_tag", needs: Needs{
		Create: []costfluent.Capability{costfluent.CapabilityManageTags, costfluent.CapabilityViewTags},
		Read:   []costfluent.Capability{costfluent.CapabilityViewTags},
		Update: []costfluent.Capability{costfluent.CapabilityManageTags, costfluent.CapabilityViewTags},
		Delete: []costfluent.Capability{costfluent.CapabilityManageTags},
		Conditional: []Conditional{{
			Capability: costfluent.CapabilityViewCosts,
			Sent:       sentForCQL(path.MatchRoot("rule").AtAnyListIndex().AtName("filter")),
		}},
	}}}
}

func (r *VirtualTagResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages a Costfluent virtual tag: a tag key whose value per cost row is the first collapsed " +
			"provider tag key the row carries, then the first rule whose filter matches, then the default. " +
			"It is evaluated when cost is read, so an edit applies to the next report. " +
			r.needs.sentence(),
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "Virtual tag ID.",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"workspace_id": schema.StringAttribute{
				Optional: true,
				Computed: true,
				Description: "Workspace ID. When omitted, the provider's default workspace at creation " +
					"is recorded and kept, so a later change to the provider's default does not move it.",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
					stringplanmodifier.RequiresReplace(),
				},
				Validators: []validator.String{
					validators.TokenPrefix("wsp_"),
				},
			},
			"key": schema.StringAttribute{
				Required:    true,
				Description: "The key reports group and filter by. Unique in the workspace, case-sensitively.",
				Validators: []validator.String{
					stringvalidator.LengthBetween(1, 128),
				},
			},
			"description": schema.StringAttribute{
				Optional: true,
				Description: "Virtual tag description, at most 1000 characters. Leave it unset for none: an empty " +
					"or whitespace-only value is refused.",
				Validators: []validator.String{
					validators.UTF16LengthBetween(1, virtualTagDescriptionMaxLength),
					stringvalidator.RegexMatches(virtualTagDescription,
						"must not be blank; leave it unset for no description"),
				},
			},
			"default_value": schema.StringAttribute{
				Optional:    true,
				Description: "Value for rows no collapsed key or rule claims. Unset, such rows have an empty value.",
				Validators: []validator.String{
					stringvalidator.LengthBetween(1, 256),
				},
			},
			"collapsed_tag_keys": schema.ListAttribute{
				Optional:    true,
				ElementType: types.StringType,
				Description: "Provider tag keys read in order before any rule; the first a row carries gives its " +
					"value, so team and Team can be one tag. At most 10.",
				Validators: []validator.List{
					listvalidator.SizeAtMost(10),
				},
			},
			"created_at": schema.StringAttribute{
				Computed:    true,
				Description: "Creation timestamp.",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"updated_at": schema.StringAttribute{
				Computed:    true,
				Description: "Last update timestamp.",
			},
		},
		Blocks: map[string]schema.Block{
			"rule": schema.ListNestedBlock{
				Description: "Rules in evaluation order; the first whose filter matches assigns its value. At most 50, with at most 50 filter clauses across them. " +
					"A virtual tag needs at least one rule or one collapsed tag key.",
				Validators: []validator.List{
					listvalidator.SizeAtMost(50),
				},
				NestedObject: schema.NestedBlockObject{
					Attributes: map[string]schema.Attribute{
						"value": schema.StringAttribute{
							Required:    true,
							Description: "The value a matching row gets.",
							Validators: []validator.String{
								stringvalidator.LengthBetween(1, 256),
							},
						},
						"filter": schema.StringAttribute{
							Required: true,
							Description: "The cost filter as its JSON document (build it with jsonencode) or as CQL text, " +
								"as costfluent_cost_report takes it. At least one clause and no OR: write each alternative as its own rule. " +
								"A clause may read another virtual tag of the workspace (field VirtualTag, tagKey its id) when that tag " +
								"reads none itself and no other tag reads this one, so nesting stays one level deep.",
						},
					},
				},
			},
			"value_map": schema.ListNestedBlock{
				Description: "Spellings that read as one value, whether a collapsed tag key or a rule gave them, such as prod and prd " +
					"as production. Spellings compare without case and the API stores them lowercased; one spelling belongs to one entry. " +
					"At most 100 entries.",
				Validators: []validator.List{
					listvalidator.SizeAtMost(100),
					validators.UniqueSpellings("spellings"),
				},
				NestedObject: schema.NestedBlockObject{
					Attributes: map[string]schema.Attribute{
						"spellings": schema.ListAttribute{
							Required:    true,
							ElementType: types.StringType,
							Description: "The spellings that read as value.",
							Validators: []validator.List{
								listvalidator.SizeAtLeast(1),
							},
						},
						"value": schema.StringAttribute{
							Required:    true,
							Description: "The value they read as.",
							Validators: []validator.String{
								stringvalidator.LengthBetween(1, 256),
							},
						},
					},
				},
			},
		},
	}
}

func (r *VirtualTagResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan VirtualTagResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	plan.WorkspaceID = resolvedWorkspace(r.client, plan.WorkspaceID)

	collapsed, diags := collapsedTagKeysOf(ctx, plan.CollapsedTagKeys)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	tag, err := r.client.CreateVirtualTag(ctx, &costfluent.CreateVirtualTagInput{
		WorkspaceID:      plan.WorkspaceID.ValueString(),
		Key:              plan.Key.ValueString(),
		Description:      knownString(plan.Description),
		DefaultValue:     knownString(plan.DefaultValue),
		CollapsedTagKeys: collapsed,
		Rules:            virtualTagRulesOf(plan.Rules),
		ValueMap:         virtualTagValueMapOf(plan.ValueMap),
	})
	if err != nil {
		createFailed(ctx, resp, "Failed to create virtual tag", err, plan.WorkspaceID)
		return
	}

	resp.Diagnostics.Append(mapVirtualTagToModel(ctx, r.client, tag, &plan)...)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
	resp.Diagnostics.Append(setETag(ctx, resp.Private, tag.ETag)...)
}

func (r *VirtualTagResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state VirtualTagResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	state.WorkspaceID = resolvedWorkspace(r.client, state.WorkspaceID)

	tag, err := r.client.GetVirtualTag(ctx, state.WorkspaceID.ValueString(), state.ID.ValueString())
	if costfluent.IsNotFound(err) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		apidiag.AddError(&resp.Diagnostics, "Failed to read virtual tag", err)
		return
	}

	resp.Diagnostics.Append(mapVirtualTagToModel(ctx, r.client, tag, &state)...)
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
	resp.Diagnostics.Append(setETag(ctx, resp.Private, tag.ETag)...)
}

// Update sends the whole definition: the API keeps an omitted field, so an attribute removed from
// the configuration is sent empty, which clears it.
func (r *VirtualTagResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state VirtualTagResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	collapsed, diags := collapsedTagKeysOf(ctx, plan.CollapsedTagKeys)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	rules := virtualTagRulesOf(plan.Rules)
	valueMap := virtualTagValueMapOf(plan.ValueMap)

	tag, err := r.client.UpdateVirtualTag(ctx, state.ID.ValueString(), &costfluent.UpdateVirtualTagInput{
		WorkspaceID:       state.WorkspaceID.ValueString(),
		Key:               plan.Key.ValueStringPointer(),
		Description:       knownString(plan.Description),
		ClearDescription:  plan.Description.IsNull(),
		DefaultValue:      knownString(plan.DefaultValue),
		ClearDefaultValue: plan.DefaultValue.IsNull(),
		CollapsedTagKeys:  &collapsed,
		Rules:             &rules,
		ValueMap:          &valueMap,
	}, ifMatch(ctx, req.Private, &resp.Diagnostics))
	if changedOutsideTerraform(err, &resp.Diagnostics, "Virtual tag", false) {
		return
	}
	if err != nil {
		apidiag.AddError(&resp.Diagnostics, "Failed to update virtual tag", err)
		return
	}

	resp.Diagnostics.Append(mapVirtualTagToModel(ctx, r.client, tag, &plan)...)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
	resp.Diagnostics.Append(setETag(ctx, resp.Private, tag.ETag)...)
}

func (r *VirtualTagResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state VirtualTagResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	err := r.client.DeleteVirtualTag(ctx, state.WorkspaceID.ValueString(), state.ID.ValueString(), ifMatch(ctx, req.Private, &resp.Diagnostics))
	if costfluent.IsNotFound(err) || changedOutsideTerraform(err, &resp.Diagnostics, "Virtual tag", true) {
		return
	}
	if err != nil {
		apidiag.AddError(&resp.Diagnostics, "Failed to delete virtual tag", err)
	}
}

// ImportState takes "<workspace ID>:<ID>", or a bare ID in the provider's workspace.
func (r *VirtualTagResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	importOptionallyWorkspaceScoped(ctx, req, resp)
}

func collapsedTagKeysOf(ctx context.Context, list types.List) ([]string, diag.Diagnostics) {
	keys := []string{}
	if list.IsNull() || list.IsUnknown() {
		return keys, nil
	}
	diags := list.ElementsAs(ctx, &keys, false)
	return keys, diags
}

func virtualTagRulesOf(rules []VirtualTagRuleModel) []costfluent.VirtualTagRule {
	out := make([]costfluent.VirtualTagRule, 0, len(rules))
	for _, rule := range rules {
		out = append(out, costfluent.VirtualTagRule{Value: rule.Value.ValueString(), Filter: rule.Filter.ValueString()})
	}
	return out
}

func virtualTagValueMapOf(entries []VirtualTagValueMappingModel) []costfluent.VirtualTagValueMapping {
	out := make([]costfluent.VirtualTagValueMapping, 0, len(entries))
	for _, entry := range entries {
		spellings := make([]string, 0, len(entry.Spellings))
		for _, spelling := range entry.Spellings {
			spellings = append(spellings, spelling.ValueString())
		}
		out = append(out, costfluent.VirtualTagValueMapping{Spellings: spellings, Value: entry.Value.ValueString()})
	}
	return out
}

// valueMapModelOf writes the stored value map into the model. The API lowercases each spelling, so
// a configured spelling equal to the stored one but for case is kept as configured, which plans no
// change that is not one.
func valueMapModelOf(stored []costfluent.VirtualTagValueMapping, configured []VirtualTagValueMappingModel) []VirtualTagValueMappingModel {
	if len(stored) == 0 {
		return nil
	}
	out := make([]VirtualTagValueMappingModel, 0, len(stored))
	for i, entry := range stored {
		spellings := make([]types.String, 0, len(entry.Spellings))
		for j, spelling := range entry.Spellings {
			if i < len(configured) && j < len(configured[i].Spellings) && strings.EqualFold(configured[i].Spellings[j].ValueString(), spelling) {
				spellings = append(spellings, configured[i].Spellings[j])
				continue
			}
			spellings = append(spellings, types.StringValue(spelling))
		}
		out = append(out, VirtualTagValueMappingModel{Spellings: spellings, Value: types.StringValue(entry.Value)})
	}
	return out
}

// mapVirtualTagToModel writes the stored tag into the model. A filter the API returns in a
// different form that means the same keeps the configured string, and an unset collapsed_tag_keys
// stays unset while the API holds none, so neither plans a change that is not one.
func mapVirtualTagToModel(
	ctx context.Context, client *costfluent.Client, t *costfluent.VirtualTag, model *VirtualTagResourceModel,
) diag.Diagnostics {
	model.ID = types.StringValue(t.ID)
	model.Key = types.StringValue(t.Key)
	model.Description = types.StringPointerValue(t.Description)
	model.DefaultValue = types.StringPointerValue(t.DefaultValue)
	model.CreatedAt = types.StringValue(t.CreatedAt.Format(time.RFC3339))
	model.UpdatedAt = optionalTime(t.UpdatedAt)

	var diags diag.Diagnostics
	if len(t.CollapsedTagKeys) == 0 && model.CollapsedTagKeys.IsNull() {
		model.CollapsedTagKeys = types.ListNull(types.StringType)
	} else {
		var listDiags diag.Diagnostics
		model.CollapsedTagKeys, listDiags = types.ListValueFrom(ctx, types.StringType, t.CollapsedTagKeys)
		diags.Append(listDiags...)
	}

	rules := make([]VirtualTagRuleModel, 0, len(t.Rules))
	for i, rule := range t.Rules {
		configured := types.StringNull()
		if i < len(model.Rules) {
			configured = model.Rules[i].Filter
		}
		filter, err := keepConfiguredFilter(ctx, client, configured, &rule.Filter)
		if err != nil {
			apidiag.AddError(&diags, "Failed to compare a virtual tag rule filter", err)
			return diags
		}
		rules = append(rules, VirtualTagRuleModel{Value: types.StringValue(rule.Value), Filter: filter})
	}
	model.Rules = rules
	model.ValueMap = valueMapModelOf(t.ValueMap, model.ValueMap)

	return diags
}

// keepConfiguredFilter returns the configured filter while it means the stored one, and the stored
// one otherwise. The API stores and returns every filter as one canonical JSON document, so without
// this a filter written as CQL, or as JSON in any other spelling the API accepts, would plan a change
// on every refresh and fail apply as an inconsistent result. JSON is compared as the filter the API
// reads it as, without a request; CQL is translated by the API, which owns the grammar, and its JSON
// compared. With nothing configured, as after an import, the stored value is taken as jsonencode
// writes it.
func keepConfiguredFilter(
	ctx context.Context, client *costfluent.Client, configured types.String, stored *string,
) (types.String, error) {
	if stored == nil {
		return types.StringNull(), nil
	}
	if configured.IsNull() || configured.IsUnknown() {
		return types.StringValue(asJSONEncodeWrites(*stored)), nil
	}

	text := configured.ValueString()
	if !isCQL(text) {
		if sameFilter(text, *stored) {
			return configured, nil
		}
		return types.StringValue(*stored), nil
	}

	translated, err := client.TranslateCostFilter(ctx, text)
	if err != nil {
		return types.StringNull(), err
	}
	if sameFilter(translated.Filter, *stored) {
		return configured, nil
	}
	return types.StringValue(*stored), nil
}

// asJSONEncodeWrites spells a stored JSON filter as Terraform's jsonencode spells the same value:
// members sorted by name, no whitespace, and only <, >, &, U+2028 and U+2029 escaped, which is how
// encoding/json writes it too. The API writes a clause's tagKey after its values and escapes every
// character outside ASCII, and an import has no configuration to keep, so without this an import into
// a configuration that builds the filter with jsonencode plans an update of a filter that did not
// change. Text that is not JSON is returned as it is.
func asJSONEncodeWrites(stored string) string {
	decoder := json.NewDecoder(strings.NewReader(stored))
	// Numbers keep their exact text rather than passing through a float64.
	decoder.UseNumber()
	var value any
	if decoder.Decode(&value) == nil && decoder.Decode(new(any)) == io.EOF {
		if spelled, err := json.Marshal(value); err == nil {
			return string(spelled)
		}
	}
	return stored
}

// isCQL reports whether a filter is written as CQL, which the API translates, rather than as its
// JSON document.
func isCQL(filter string) bool {
	trimmed := strings.TrimSpace(filter)
	return trimmed != "" && trimmed[0] != '[' && trimmed[0] != '{'
}

// filterClause is one clause of a JSON cost filter, holding only the members the API reads.
type filterClause struct {
	Field    string
	Operator string
	Values   []string
	TagKey   *string
}

// sameFilter reports whether two JSON cost filters mean the same filter to the API. The API matches
// member names exactly and skips any it does not know, reads field and operator values in any case,
// one group wrapped in anyOf as the bare array it stores, absent or null values as none, and a null
// tag key as none, and answers one canonical document; comparing the text or the JSON would count a
// filter it accepted as a change and fail the create that sent it. Values and tag keys are kept as
// sent, so they compare exactly and in order. Text that does not read as a filter is compared as
// text.
func sameFilter(a, b string) bool {
	x, okX := readFilter(a)
	y, okY := readFilter(b)
	if !okX || !okY {
		return a == b
	}
	return slices.EqualFunc(x, y, func(g, h []filterClause) bool {
		return slices.EqualFunc(g, h, func(c, d filterClause) bool {
			return strings.EqualFold(c.Field, d.Field) &&
				strings.EqualFold(c.Operator, d.Operator) &&
				slices.Equal(c.Values, d.Values) &&
				(c.TagKey == nil) == (d.TagKey == nil) &&
				(c.TagKey == nil || *c.TagKey == *d.TagKey)
		})
	})
}

func readFilter(text string) ([][]filterClause, bool) {
	trimmed := strings.TrimSpace(text)
	var groups [][]map[string]json.RawMessage
	if strings.HasPrefix(trimmed, "{") {
		var document map[string]json.RawMessage
		if json.Unmarshal([]byte(trimmed), &document) != nil ||
			!readMember(document, "anyOf", &groups) || groups == nil {
			return nil, false
		}
	} else {
		var group []map[string]json.RawMessage
		if json.Unmarshal([]byte(trimmed), &group) != nil {
			return nil, false
		}
		groups = [][]map[string]json.RawMessage{group}
	}

	filter := make([][]filterClause, len(groups))
	for i, group := range groups {
		filter[i] = make([]filterClause, len(group))
		for j, members := range group {
			clause := &filter[i][j]
			if !readMember(members, "field", &clause.Field) ||
				!readMember(members, "operator", &clause.Operator) ||
				!readMember(members, "values", &clause.Values) ||
				!readMember(members, "tagKey", &clause.TagKey) {
				return nil, false
			}
		}
	}
	return filter, true
}

// readMember decodes the member named exactly name into target, and leaves target as it is when
// there is none. Decoding into a struct would also take a member named in another case, which the
// API skips, and so count a filter it stored without that member as a change.
func readMember(members map[string]json.RawMessage, name string, target any) bool {
	raw, ok := members[name]
	return !ok || json.Unmarshal(raw, target) == nil
}
