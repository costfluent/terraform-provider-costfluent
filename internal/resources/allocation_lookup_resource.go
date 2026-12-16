package resources

import (
	"context"
	"slices"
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
	_ resource.Resource                   = &AllocationLookupResource{}
	_ resource.ResourceWithConfigure      = &AllocationLookupResource{}
	_ resource.ResourceWithModifyPlan     = &AllocationLookupResource{}
	_ resource.ResourceWithImportState    = &AllocationLookupResource{}
	_ resource.ResourceWithValidateConfig = &AllocationLookupResource{}
)

// AllocationLookupResource manages a lookup table: per key of one cost row field, a value for each
// of its columns, which reports, filters and rules read like any other dimension.
//
// Lookups are read at query time, so applying a change restates every past month that reads the
// table, as an allocation rule change does.
type AllocationLookupResource struct {
	managed
}

type AllocationLookupResourceModel struct {
	ID          types.String                   `tfsdk:"id"`
	WorkspaceID types.String                   `tfsdk:"workspace_id"`
	Name        types.String                   `tfsdk:"name"`
	KeyField    types.String                   `tfsdk:"key_field"`
	KeyTagKey   types.String                   `tfsdk:"key_tag_key"`
	Columns     []AllocationLookupColumnModel  `tfsdk:"columns"`
	Filter      types.String                   `tfsdk:"filter"`
	Entries     []AllocationLookupEntryModel   `tfsdk:"entries"`
	EntryCount  types.Int64                    `tfsdk:"entry_count"`
	Patterns    []AllocationLookupPatternModel `tfsdk:"patterns"`
	CreatedAt   types.String                   `tfsdk:"created_at"`
	UpdatedAt   types.String                   `tfsdk:"updated_at"`
}

type AllocationLookupColumnModel struct {
	Name         types.String `tfsdk:"name"`
	DefaultValue types.String `tfsdk:"default_value"`
	PreferTagKey types.String `tfsdk:"prefer_tag_key"`
}

type AllocationLookupEntryModel struct {
	Key        types.String   `tfsdk:"key"`
	Values     []types.String `tfsdk:"values"`
	ValidFrom  types.String   `tfsdk:"valid_from"`
	ValidUntil types.String   `tfsdk:"valid_until"`
}

type AllocationLookupPatternModel struct {
	Pattern    types.String   `tfsdk:"pattern"`
	Values     []types.String `tfsdk:"values"`
	ValidFrom  types.String   `tfsdk:"valid_from"`
	ValidUntil types.String   `tfsdk:"valid_until"`
}

// The API's limits on a lookup table.
const (
	allocationLookupMaxNameLength       = 100
	allocationLookupMaxColumns          = 5
	allocationLookupMaxColumnNameLength = 64
	allocationLookupMaxEntries          = 10_000
	allocationLookupMaxKeyLength        = 256
	allocationLookupMaxValueLength      = 256
	allocationLookupMaxPatterns         = 100
	allocationLookupMaxPatternLength    = 256
)

// allocationLookupKeyFieldTag is the key field whose table names the tag key it looks up.
const allocationLookupKeyFieldTag = "Tag"

// allocationLookupKeyFields are the cost row fields a table may be keyed on.
var allocationLookupKeyFields = []string{
	"SubAccount", "BillingAccount", "ServiceName", "ServiceCategory", "Region", "ResourceGroup", "Cluster", "Namespace",
	allocationLookupKeyFieldTag,
}

func NewAllocationLookupResource() resource.Resource {
	return &AllocationLookupResource{managed{name: "allocation_lookup", needs: Needs{
		Create:      []costfluent.Capability{costfluent.CapabilityManageCostAllocation},
		Read:        []costfluent.Capability{costfluent.CapabilityViewCostAllocation},
		Update:      []costfluent.Capability{costfluent.CapabilityManageCostAllocation},
		Delete:      []costfluent.Capability{costfluent.CapabilityManageCostAllocation},
		Conditional: []Conditional{{Capability: costfluent.CapabilityViewCosts, Sent: sentForCQL(path.MatchRoot("filter"))}},
	}}}
}

func (r *AllocationLookupResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	date := []validator.String{stringvalidator.RegexMatches(isoDate, "must be a date as YYYY-MM-DD")}
	resp.Schema = schema.Schema{
		Description: "Manages a Costfluent allocation lookup table: per key of one cost row field, such as an account " +
			"or a service, a value for each of its columns, which reports, filters and allocation rules read like any " +
			"other dimension. " + r.needs.sentence(),
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "Lookup table token.",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"workspace_id": schema.StringAttribute{
				Required:    true,
				Description: "Workspace token the table belongs to.",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
				Validators: []validator.String{
					validators.TokenPrefix("wsp_"),
				},
			},
			"name": schema.StringAttribute{
				Required:    true,
				Description: "Table name, 1 to 100 characters, unique in the workspace.",
				Validators: []validator.String{
					validators.UTF16LengthBetween(1, allocationLookupMaxNameLength),
					notBlankValidator{},
				},
			},
			"key_field": schema.StringAttribute{
				Required:    true,
				Description: "The cost row field looked up: SubAccount, BillingAccount, ServiceName, ServiceCategory, Region, ResourceGroup, Cluster, Namespace or Tag.",
				Validators: []validator.String{
					stringvalidator.OneOf(allocationLookupKeyFields...),
				},
			},
			"key_tag_key": schema.StringAttribute{
				Optional:    true,
				Description: "The tag key looked up; required when key_field is Tag, refused otherwise.",
				Validators:  []validator.String{notBlankValidator{}},
			},
			"columns": schema.ListNestedAttribute{
				Required:    true,
				Description: "The table's columns, one to five, in the order each entry's values follow.",
				Validators: []validator.List{
					listvalidator.SizeBetween(1, allocationLookupMaxColumns),
				},
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"name": schema.StringAttribute{
							Required:    true,
							Description: "Column name, unique in the table; reports group and filter by it.",
							Validators: []validator.String{
								validators.UTF16LengthBetween(1, allocationLookupMaxColumnNameLength),
							},
						},
						"default_value": schema.StringAttribute{
							Required: true,
							Description: "The value a row takes when no entry is in force for its key on its day, or when it is " +
								"outside the table's filter.",
							Validators: []validator.String{
								validators.UTF16LengthBetween(0, allocationLookupMaxValueLength),
							},
						},
						"prefer_tag_key": schema.StringAttribute{
							Optional:    true,
							Description: "A tag key whose non-empty value a row keeps for this column ahead of any entry.",
							Validators:  []validator.String{notBlankValidator{}},
						},
					},
				},
			},
			"filter": schema.StringAttribute{
				Optional: true,
				Description: "The rows the table applies to, as the cost filter's JSON document (build it with jsonencode) or " +
					"as CQL text, reading only the provider and the key fields, at most five clauses. Omitted, the table applies " +
					"to every row.",
			},
			"entries": schema.ListNestedAttribute{
				Optional: true,
				Description: "The table's entries, at most 10,000; a list such as " +
					"[for row in csvdecode(file(\"owners.csv\")) : { key = row.service, values = [row.team] }] reads them from a " +
					"CSV file. A key holds one entry on any day: dated entries of one key may not overlap. Omitted, Terraform " +
					"leaves the entries to whoever manages them, such as the console's CSV upload; an empty list removes them all.",
				Validators: []validator.List{
					listvalidator.SizeAtMost(allocationLookupMaxEntries),
				},
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"key": schema.StringAttribute{
							Required:    true,
							Description: "The key field's value the entry is for.",
							Validators: []validator.String{
								validators.UTF16LengthBetween(1, allocationLookupMaxKeyLength),
							},
						},
						"values": schema.ListAttribute{
							Required:    true,
							ElementType: types.StringType,
							Description: "One value per column, in the columns' order.",
						},
						"valid_from": schema.StringAttribute{
							Optional:    true,
							Description: "The first day the entry is in force, as YYYY-MM-DD; omitted for every day before its end.",
							Validators:  date,
						},
						"valid_until": schema.StringAttribute{
							Optional:    true,
							Description: "The first day it is no longer in force, as YYYY-MM-DD; omitted for no end.",
							Validators:  date,
						},
					},
				},
			},
			"patterns": schema.ListNestedAttribute{
				Optional: true,
				Description: "Values for the keys no entry in force names, at most 100: such a key takes the first pattern in " +
					"force, in this order, that matches it. The same expression may be listed twice only with dates that do " +
					"not overlap. Terraform manages the patterns even when this is omitted, unlike the entries: omitted or " +
					"empty, the table holds none, and a plan shows the removal of any added in the console or over the API.",
				Validators: []validator.List{
					listvalidator.SizeAtMost(allocationLookupMaxPatterns),
				},
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"pattern": schema.StringAttribute{
							Required: true,
							Description: "A regular expression in RE2 syntax, matched anywhere in the key and case-sensitive: start it " +
								"with ^ to match from the key's first character, and with (?i) to ignore case.",
							Validators: []validator.String{
								validators.UTF16LengthBetween(1, allocationLookupMaxPatternLength),
								validators.Regexp(),
							},
						},
						"values": schema.ListAttribute{
							Required:    true,
							ElementType: types.StringType,
							Description: "One value per column, in the columns' order.",
						},
						"valid_from": schema.StringAttribute{
							Optional:    true,
							Description: "The first day the pattern is in force, as YYYY-MM-DD; omitted for every day before its end.",
							Validators:  date,
						},
						"valid_until": schema.StringAttribute{
							Optional:    true,
							Description: "The first day it is no longer in force, as YYYY-MM-DD; omitted for no end.",
							Validators:  date,
						},
					},
				},
			},
			"entry_count": schema.Int64Attribute{
				Computed:    true,
				Description: "How many entries the table holds, whoever manages them.",
			},
			"created_at": schema.StringAttribute{
				Computed:    true,
				Description: "Creation timestamp.",
			},
			"updated_at": schema.StringAttribute{
				Computed:    true,
				Description: "Last update timestamp.",
			},
		},
	}
}

func (r *AllocationLookupResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan AllocationLookupResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	input := &costfluent.CreateAllocationLookupInput{
		WorkspaceID: plan.WorkspaceID.ValueString(),
		Name:        plan.Name.ValueString(),
		KeyField:    plan.KeyField.ValueString(),
		KeyTagKey:   plan.KeyTagKey.ValueStringPointer(),
		Columns:     allocationLookupColumnsOf(plan.Columns),
		Filter:      plan.Filter.ValueStringPointer(),
		Patterns:    allocationLookupPatternsOf(plan.Patterns),
	}
	if plan.Entries != nil {
		input.Entries = allocationLookupEntriesOf(plan.Entries)
	}

	lookup, err := r.client.CreateAllocationLookup(ctx, input)
	if err != nil {
		apidiag.AddError(&resp.Diagnostics, "Failed to create allocation lookup table", err)
		return
	}

	diags := mapAllocationLookupToModel(ctx, r.client, lookup, &plan)
	if diags.HasError() {
		createdButUnmapped(ctx, resp, lookup.ID, diags, plan.WorkspaceID)
		return
	}
	resp.Diagnostics.Append(diags...)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
	resp.Diagnostics.Append(setETag(ctx, resp.Private, lookup.ETag)...)
}

func (r *AllocationLookupResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state AllocationLookupResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	lookup, err := r.client.GetAllocationLookup(ctx, state.WorkspaceID.ValueString(), state.ID.ValueString())
	if costfluent.IsNotFound(err) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		apidiag.AddError(&resp.Diagnostics, "Failed to read allocation lookup table", err)
		return
	}

	prior := state
	resp.Diagnostics.Append(mapAllocationLookupToModel(ctx, r.client, lookup, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
	resp.Diagnostics.Append(keepETagWhileUnchanged(ctx, resp.Private, allocationLookupModelsEqual(state, prior))...)
}

func (r *AllocationLookupResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state AllocationLookupResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// The whole definition in one edit. Entries left out of the configuration are left out of the
	// request, which keeps whatever the table holds; patterns are always sent, so removing them from
	// the configuration clears them.
	patterns := allocationLookupPatternsOf(plan.Patterns)
	input := &costfluent.UpdateAllocationLookupInput{
		Name:      plan.Name.ValueString(),
		KeyField:  plan.KeyField.ValueString(),
		KeyTagKey: plan.KeyTagKey.ValueStringPointer(),
		Columns:   allocationLookupColumnsOf(plan.Columns),
		Filter:    plan.Filter.ValueStringPointer(),
		Patterns:  &patterns,
	}
	if plan.Entries != nil {
		entries := allocationLookupEntriesOf(plan.Entries)
		input.Entries = &entries
	}

	lookup, err := r.client.UpdateAllocationLookup(
		ctx, state.WorkspaceID.ValueString(), state.ID.ValueString(), input, ifMatch(ctx, req.Private, &resp.Diagnostics))
	if changedOutsideTerraform(err, &resp.Diagnostics, "Allocation lookup table", false) {
		return
	}
	if err != nil {
		apidiag.AddError(&resp.Diagnostics, "Failed to update allocation lookup table", err)
		return
	}

	resp.Diagnostics.Append(mapAllocationLookupToModel(ctx, r.client, lookup, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
	resp.Diagnostics.Append(setETag(ctx, resp.Private, lookup.ETag)...)
}

func (r *AllocationLookupResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state AllocationLookupResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	err := r.client.DeleteAllocationLookup(
		ctx, state.WorkspaceID.ValueString(), state.ID.ValueString(), ifMatch(ctx, req.Private, &resp.Diagnostics))
	if costfluent.IsNotFound(err) || changedOutsideTerraform(err, &resp.Diagnostics, "Allocation lookup table", true) {
		return
	}
	if err != nil {
		apidiag.AddError(&resp.Diagnostics, "Failed to delete allocation lookup table", err)
	}
}

// ImportState takes "<workspace token>:<lookup table token>". See splitWorkspaceScopedID. An
// imported table manages its entries: they are read into state.
func (r *AllocationLookupResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	workspace, id, ok := splitWorkspaceScopedID(req.ID)
	if !ok {
		resp.Diagnostics.AddError(
			"Unexpected import identifier",
			"Expected \"<workspace token>:<allocation lookup table token>\", got: "+req.ID)
		return
	}

	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("workspace_id"), workspace)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), id)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("entries"), []AllocationLookupEntryModel{})...)
}

func allocationLookupColumnsOf(columns []AllocationLookupColumnModel) []costfluent.AllocationLookupColumn {
	out := make([]costfluent.AllocationLookupColumn, 0, len(columns))
	for _, c := range columns {
		out = append(out, costfluent.AllocationLookupColumn{
			Name:         c.Name.ValueString(),
			DefaultValue: c.DefaultValue.ValueString(),
			PreferTagKey: c.PreferTagKey.ValueStringPointer(),
		})
	}
	return out
}

func allocationLookupEntriesOf(entries []AllocationLookupEntryModel) []costfluent.AllocationLookupEntry {
	out := make([]costfluent.AllocationLookupEntry, 0, len(entries))
	for _, e := range entries {
		values := make([]string, 0, len(e.Values))
		for _, v := range e.Values {
			values = append(values, v.ValueString())
		}
		out = append(out, costfluent.AllocationLookupEntry{
			Key:        e.Key.ValueString(),
			Values:     values,
			ValidFrom:  e.ValidFrom.ValueStringPointer(),
			ValidUntil: e.ValidUntil.ValueStringPointer(),
		})
	}
	return out
}

func allocationLookupPatternsOf(patterns []AllocationLookupPatternModel) []costfluent.AllocationLookupPattern {
	out := make([]costfluent.AllocationLookupPattern, 0, len(patterns))
	for _, p := range patterns {
		values := make([]string, 0, len(p.Values))
		for _, v := range p.Values {
			values = append(values, v.ValueString())
		}
		out = append(out, costfluent.AllocationLookupPattern{
			Pattern:    p.Pattern.ValueString(),
			Values:     values,
			ValidFrom:  p.ValidFrom.ValueStringPointer(),
			ValidUntil: p.ValidUntil.ValueStringPointer(),
		})
	}
	return out
}

// ValidateConfig refuses at plan what the API would not store as written: a tag key on a table
// keyed on anything but a tag, which it drops, and a tag table without one, which it refuses.
func (r *AllocationLookupResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var keyField, keyTagKey types.String
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("key_field"), &keyField)...)
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("key_tag_key"), &keyTagKey)...)
	if resp.Diagnostics.HasError() || keyField.IsUnknown() || keyField.IsNull() || keyTagKey.IsUnknown() {
		return
	}
	tagKeyed := keyField.ValueString() == allocationLookupKeyFieldTag
	switch {
	case tagKeyed && keyTagKey.IsNull():
		resp.Diagnostics.AddAttributeError(path.Root("key_tag_key"), "Missing tag key",
			"A table keyed on Tag needs key_tag_key, the tag key it looks up.")
	case !tagKeyed && !keyTagKey.IsNull():
		resp.Diagnostics.AddAttributeError(path.Root("key_tag_key"), "Unexpected tag key",
			"Only a table keyed on Tag names key_tag_key; remove it or set key_field to Tag.")
	}
}

// mapAllocationLookupToModel writes the stored table into the model. The API returns the filter as
// its JSON document, so a configured filter that means the stored one is kept as written. Entries
// are read only while the model manages them: a configuration that leaves them out keeps them out
// of state, whatever the table holds. Patterns are always read, so any the configuration does not
// name show as a change; a table without them keeps an omitted list omitted.
func mapAllocationLookupToModel(
	ctx context.Context, client *costfluent.Client, lookup *costfluent.AllocationLookup, model *AllocationLookupResourceModel,
) diag.Diagnostics {
	var diags diag.Diagnostics
	filter, err := keepConfiguredFilter(ctx, client, model.Filter, lookup.Filter)
	if err != nil {
		apidiag.AddError(&diags, "Failed to compare the allocation lookup table filter", err)
		return diags
	}

	model.ID = types.StringValue(lookup.ID)
	model.Name = sameTrimmed(model.Name, lookup.Name)
	model.KeyField = types.StringValue(lookup.KeyField)
	model.KeyTagKey = types.StringPointerValue(lookup.KeyTagKey)
	model.Filter = filter
	model.CreatedAt = types.StringValue(lookup.CreatedAt.Format(time.RFC3339))
	if lookup.UpdatedAt != nil {
		model.UpdatedAt = types.StringValue(lookup.UpdatedAt.Format(time.RFC3339))
	} else {
		model.UpdatedAt = types.StringNull()
	}

	configured := model.Columns
	model.Columns = make([]AllocationLookupColumnModel, 0, len(lookup.Columns))
	for i, c := range lookup.Columns {
		name := types.StringValue(c.Name)
		if i < len(configured) {
			name = sameTrimmed(configured[i].Name, c.Name)
		}
		model.Columns = append(model.Columns, AllocationLookupColumnModel{
			Name:         name,
			DefaultValue: types.StringValue(c.DefaultValue),
			PreferTagKey: types.StringPointerValue(c.PreferTagKey),
		})
	}

	model.EntryCount = types.Int64Value(int64(len(lookup.Entries)))
	if lookup.EntryCount != nil {
		model.EntryCount = types.Int64Value(int64(*lookup.EntryCount))
	}
	if model.Entries != nil {
		model.Entries = make([]AllocationLookupEntryModel, 0, len(lookup.Entries))
		for _, e := range lookup.Entries {
			values := make([]types.String, 0, len(e.Values))
			for _, v := range e.Values {
				values = append(values, types.StringValue(v))
			}
			model.Entries = append(model.Entries, AllocationLookupEntryModel{
				Key:        types.StringValue(e.Key),
				Values:     values,
				ValidFrom:  types.StringPointerValue(e.ValidFrom),
				ValidUntil: types.StringPointerValue(e.ValidUntil),
			})
		}
	}
	if model.Patterns != nil || len(lookup.Patterns) > 0 {
		model.Patterns = make([]AllocationLookupPatternModel, 0, len(lookup.Patterns))
		for _, p := range lookup.Patterns {
			values := make([]types.String, 0, len(p.Values))
			for _, v := range p.Values {
				values = append(values, types.StringValue(v))
			}
			model.Patterns = append(model.Patterns, AllocationLookupPatternModel{
				Pattern:    types.StringValue(p.Pattern),
				Values:     values,
				ValidFrom:  types.StringPointerValue(p.ValidFrom),
				ValidUntil: types.StringPointerValue(p.ValidUntil),
			})
		}
	}
	return diags
}

// allocationLookupModelsEqual compares two models field by field, since the model holds slices and
// cannot be compared with ==.
func allocationLookupModelsEqual(a, b AllocationLookupResourceModel) bool {
	if !a.ID.Equal(b.ID) || !a.WorkspaceID.Equal(b.WorkspaceID) || !a.Name.Equal(b.Name) || !a.KeyField.Equal(b.KeyField) ||
		!a.KeyTagKey.Equal(b.KeyTagKey) || !a.Filter.Equal(b.Filter) || !a.EntryCount.Equal(b.EntryCount) ||
		!a.CreatedAt.Equal(b.CreatedAt) || !a.UpdatedAt.Equal(b.UpdatedAt) ||
		len(a.Columns) != len(b.Columns) || len(a.Entries) != len(b.Entries) || (a.Entries == nil) != (b.Entries == nil) ||
		(a.Patterns == nil) != (b.Patterns == nil) {
		return false
	}
	for i := range a.Columns {
		if a.Columns[i] != b.Columns[i] {
			return false
		}
	}
	for i := range a.Entries {
		x, y := a.Entries[i], b.Entries[i]
		if !x.Key.Equal(y.Key) || !x.ValidFrom.Equal(y.ValidFrom) || !x.ValidUntil.Equal(y.ValidUntil) ||
			!slices.Equal(x.Values, y.Values) {
			return false
		}
	}
	return slices.EqualFunc(a.Patterns, b.Patterns, func(x, y AllocationLookupPatternModel) bool {
		return x.Pattern.Equal(y.Pattern) && x.ValidFrom.Equal(y.ValidFrom) && x.ValidUntil.Equal(y.ValidUntil) &&
			slices.Equal(x.Values, y.Values)
	})
}
