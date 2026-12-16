package datasources

import (
	"context"
	"strings"
	"time"

	"github.com/costfluent/terraform-provider-costfluent/internal/apidiag"
	"github.com/costfluent/terraform-provider-costfluent/internal/costfluent"
	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/listvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var _ datasource.DataSource = &CostDataDataSource{}
var _ datasource.DataSourceWithConfigure = &CostDataDataSource{}

type CostDataDataSource struct {
	client *costfluent.Client
}

type CostDataDataSourceModel struct {
	WorkspaceID        types.String `tfsdk:"workspace_id"`
	StartDate          types.String `tfsdk:"start_date"`
	EndDate            types.String `tfsdk:"end_date"`
	Granularity        types.String `tfsdk:"granularity"`
	GroupBy            types.List   `tfsdk:"group_by"`
	Filter             types.String `tfsdk:"filter"`
	Measure            types.String `tfsdk:"measure"`
	Amount             types.String `tfsdk:"amount"`
	Limit              types.Int64  `tfsdk:"limit"`
	IncludeEstimates   types.Bool   `tfsdk:"include_estimates"`
	Data               types.List   `tfsdk:"data"`
	TotalCost          types.String `tfsdk:"total_cost"`
	TotalEstimatedCost types.String `tfsdk:"total_estimated_cost"`
	TotalRecords       types.Int64  `tfsdk:"total_records"`
	Currency           types.String `tfsdk:"currency"`
	// ConnectionsWithoutHours names, for an hourly read, the connections whose cost no hour holds.
	ConnectionsWithoutHours types.List `tfsdk:"connections_without_hours"`
}

type CostDataRowModel struct {
	Date          types.String  `tfsdk:"date"`
	Hour          types.String  `tfsdk:"hour"`
	Dimensions    types.Map     `tfsdk:"dimensions"`
	Cost          types.String  `tfsdk:"cost"`
	ListCost      types.String  `tfsdk:"list_cost"`
	AmortizedCost types.String  `tfsdk:"amortized_cost"`
	EstimatedCost types.String  `tfsdk:"estimated_cost"`
	Currency      types.String  `tfsdk:"currency"`
	Quantity      types.Float64 `tfsdk:"quantity"`
	Unit          types.String  `tfsdk:"unit"`
}

var costDataRowAttrTypes = map[string]attr.Type{
	"date":           types.StringType,
	"hour":           types.StringType,
	"dimensions":     types.MapType{ElemType: types.StringType},
	"cost":           types.StringType,
	"list_cost":      types.StringType,
	"amortized_cost": types.StringType,
	"estimated_cost": types.StringType,
	"currency":       types.StringType,
	"quantity":       types.Float64Type,
	"unit":           types.StringType,
}

func NewCostDataDataSource() datasource.DataSource {
	return &CostDataDataSource{}
}

func (d *CostDataDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_cost_data"
}

func (d *CostDataDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Query cost over time with optional grouping and filtering. This query may be slow for large windows.",
		Attributes: map[string]schema.Attribute{
			"workspace_id": schema.StringAttribute{
				Optional:    true,
				Description: "Workspace ID. Uses the provider's workspace if not specified, and the whole organization when neither is set.",
			},
			"start_date": schema.StringAttribute{
				Required:    true,
				Description: "First day of the window (YYYY-MM-DD).",
			},
			"end_date": schema.StringAttribute{
				Required:    true,
				Description: "Last day of the window (YYYY-MM-DD).",
			},
			"granularity": schema.StringAttribute{
				Optional:    true,
				Description: "Period each row covers: day, week, month, quarter, cumulative for daily points that each carry the window's running total, or hour for UTC hours, each row carrying its hour, over at most 31 days within the last 62, from the connections with hourly_cost on. Defaults to day.",
			},
			"group_by": schema.ListAttribute{
				Optional:    true,
				ElementType: types.StringType,
				Description: "Up to three slots to group by, outermost first, each a dimension or " +
					"`Dimension:key`: " + strings.Join(costfluent.CostGroupDimensions(), ", ") + ". Tag needs the tag key (`Tag:team`), " +
					"VirtualTag the virtual tag token, LookupColumn the lookup table's id and a column joined by a dot " +
					"(`LookupColumn:alk_....team`); Segment, VirtualTag and LookupColumn need a workspace. " +
					"Each row's `dimensions` is keyed by the slot as written here.",
				Validators: []validator.List{
					listvalidator.SizeAtMost(3),
				},
			},
			"filter": schema.StringAttribute{
				Optional:    true,
				Description: "Cost filter expression.",
			},
			"amount": schema.StringAttribute{
				Optional: true,
				Description: "Which cost the read sums: `billed`, `effective`, `list` or `contracted`. List and contracted " +
					"count only the rows whose source states them and leave the rest out of every figure. Defaults to `effective`.",
				Validators: []validator.String{
					stringvalidator.OneOf(costfluent.Amounts()...),
				},
			},
			"measure": schema.StringAttribute{
				Optional: true,
				Description: "What each row's `quantity` holds beside its cost: `usage`, the consumed quantity, one row per " +
					"`unit`, or `count`, the distinct resources. Omitted, or `cost`, leaves `quantity` and `unit` null.",
				Validators: []validator.String{
					stringvalidator.OneOf(costfluent.MeasureCost, costfluent.MeasureUsage, costfluent.MeasureCount),
				},
			},
			"include_estimates": schema.BoolAttribute{
				Optional: true,
				Description: "Adds the unbilled-day estimates of each source billed by the month: its last billed month's cost " +
					"per day, carried onto each later day up to yesterday until the next bill replaces them. They are read " +
					"apart, in each row's `estimated_cost` and `total_estimated_cost`, and every other figure stays billed. Defaults to false, which leaves them null.",
			},
			"limit": schema.Int64Attribute{
				Optional:    true,
				Description: "Maximum number of rows to return, from 1 to 5000. Defaults to 5000.",
				Validators: []validator.Int64{
					int64validator.Between(1, costfluent.CostDataPageSize),
				},
			},
			"data": schema.ListNestedAttribute{
				Computed:    true,
				Description: "Cost rows.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"date": schema.StringAttribute{
							Computed:    true,
							Description: "First day of the period the row covers.",
						},
						"hour": schema.StringAttribute{
							Computed:    true,
							Description: "With granularity hour, the UTC hour the row starts at (RFC 3339), on date; null otherwise.",
						},
						"dimensions": schema.MapAttribute{
							Computed:    true,
							ElementType: types.StringType,
							Description: "Group values for this row, keyed by slot, such as `ServiceName` or `Tag:team`.",
						},
						"cost": schema.StringAttribute{
							Computed:    true,
							Description: "Cost.",
						},
						"list_cost": schema.StringAttribute{
							Computed:    true,
							Description: "Cost at list prices.",
						},
						"amortized_cost": schema.StringAttribute{
							Computed:    true,
							Description: "Amortized cost.",
						},
						"estimated_cost": schema.StringAttribute{
							Computed: true,
							Description: "With `include_estimates`, the row's unbilled-day estimate, outside `cost` and every total; " +
								"a row of estimates alone reads `cost` 0, and a row with nothing estimated reads 0 here. Null otherwise.",
						},
						"currency": schema.StringAttribute{
							Computed:    true,
							Description: "Currency of the row.",
						},
						"quantity": schema.Float64Attribute{
							Computed:    true,
							Description: "With `measure = \"usage\"` the consumed quantity in `unit`, with `count` the distinct resources; null for cost.",
						},
						"unit": schema.StringAttribute{
							Computed:    true,
							Description: "With `measure = \"usage\"` the provider's consumed unit, such as `Hours`; null otherwise.",
						},
					},
				},
			},
			"total_cost": schema.StringAttribute{
				Computed:    true,
				Description: "Total cost of the rows in `currency`; rows of spend no exchange rate converts keep their billing currency and are not in it.",
			},
			"total_estimated_cost": schema.StringAttribute{
				Computed:    true,
				Description: "With `include_estimates`, every row's `estimated_cost` summed, outside `total_cost`. Null otherwise, and when `total_cost` is.",
			},
			"connections_without_hours": schema.ListAttribute{
				Computed:    true,
				ElementType: types.StringType,
				Description: "With granularity hour, the IDs of the connections with no hourly cost in the window, whose cost is missing from every hour rather than zero; empty otherwise.",
			},
			"total_records": schema.Int64Attribute{
				Computed:    true,
				Description: "Number of rows that match, beyond the limit too.",
			},
			"currency": schema.StringAttribute{
				Computed:    true,
				Description: "Currency of the total.",
			},
		},
	}
}

func (d *CostDataDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	client, ok := req.ProviderData.(*costfluent.Client)
	if !ok {
		resp.Diagnostics.AddError("Unexpected DataSource Configure Type", "Expected *costfluent.Client")
		return
	}
	d.client = client
}

func (d *CostDataDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var config CostDataDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}

	var slots []string
	if !config.GroupBy.IsNull() {
		resp.Diagnostics.Append(config.GroupBy.ElementsAs(ctx, &slots, false)...)
		if resp.Diagnostics.HasError() {
			return
		}
	}
	groupBy := make([]costfluent.Grouping, len(slots))
	for i, slot := range slots {
		dimension, key, keyed := strings.Cut(slot, ":")
		groupBy[i] = costfluent.Grouping{Dimension: dimension}
		if keyed {
			groupBy[i].Key = &key
		}
	}

	result, err := d.client.QueryCostData(ctx, &costfluent.CostDataQuery{
		CostFilterOptions: costfluent.CostFilterOptions{
			StartDate:        config.StartDate.ValueString(),
			EndDate:          config.EndDate.ValueString(),
			WorkspaceID:      config.WorkspaceID.ValueString(),
			Filter:           config.Filter.ValueString(),
			Amount:           config.Amount.ValueString(),
			IncludeEstimates: config.IncludeEstimates.ValueBoolPointer(),
		},
		Granularity: config.Granularity.ValueString(),
		GroupBy:     groupBy,
		Measure:     config.Measure.ValueString(),
		PageOptions: costfluent.PageOptions{Limit: int(config.Limit.ValueInt64())},
	})
	if err != nil {
		apidiag.AddError(&resp.Diagnostics, "Failed to query cost data", err)
		return
	}

	slotByCanonical := slotsByCanonicalKey(slots)
	rows := make([]CostDataRowModel, len(result.Data))
	for i, row := range result.Data {
		dims, diags := types.MapValueFrom(ctx, types.StringType, keyBySlot(row.Dimensions, slotByCanonical))
		resp.Diagnostics.Append(diags...)
		rows[i] = CostDataRowModel{
			Date:          types.StringValue(row.Date),
			Hour:          hourValue(row.Hour),
			Dimensions:    dims,
			Cost:          decimalValue(row.Cost),
			ListCost:      decimalValue(row.ListCost),
			AmortizedCost: decimalValue(row.AmortizedCost),
			EstimatedCost: optionalDecimal(row.EstimatedCost),
			Currency:      types.StringValue(row.Currency),
			Quantity:      types.Float64PointerValue(row.Quantity),
			Unit:          types.StringPointerValue(row.Unit),
		}
	}
	data, diags := types.ListValueFrom(ctx, types.ObjectType{AttrTypes: costDataRowAttrTypes}, rows)
	resp.Diagnostics.Append(diags...)
	config.Data = data
	config.TotalCost = decimalValue(result.Meta.TotalCost)
	config.TotalEstimatedCost = optionalDecimal(result.Meta.TotalEstimatedCost)
	config.TotalRecords = types.Int64Value(int64(result.Meta.TotalRecords))
	config.Currency = types.StringValue(result.Meta.Currency)
	withoutHours, diags := types.ListValueFrom(ctx, types.StringType, append([]string{}, result.Meta.ConnectionsWithoutHours...))
	resp.Diagnostics.Append(diags...)
	config.ConnectionsWithoutHours = withoutHours

	resp.Diagnostics.Append(resp.State.Set(ctx, &config)...)
}

// hourValue is a row's UTC hour as RFC 3339, null for a row of any other granularity.
func hourValue(hour *time.Time) types.String {
	if hour == nil {
		return types.StringNull()
	}
	return types.StringValue(hour.UTC().Format(time.RFC3339))
}

// slotsByCanonicalKey maps the key the API answers each slot under to the slot as configured. The
// API reads a dimension case-insensitively but keys every row by its canonical name (serviceName
// comes back as ServiceName), while group_by promises the slot as written, so without this a lookup
// by a non-canonical slot finds nothing. The key after the first colon comes back as sent.
func slotsByCanonicalKey(slots []string) map[string]string {
	bySlot := make(map[string]string, len(slots))
	for _, slot := range slots {
		dimension, key, keyed := strings.Cut(slot, ":")
		for _, canonical := range costfluent.CostGroupDimensions() {
			if strings.EqualFold(dimension, canonical) {
				dimension = canonical
				break
			}
		}
		grouping := costfluent.Grouping{Dimension: dimension}
		if keyed {
			grouping.Key = &key
		}
		bySlot[grouping.String()] = slot
	}
	return bySlot
}

// keyBySlot re-keys a row's dimensions by the configured slots; a key no slot claims is kept as the
// API wrote it.
func keyBySlot(dimensions map[string]string, slotByCanonical map[string]string) map[string]string {
	if dimensions == nil {
		return nil
	}
	keyed := make(map[string]string, len(dimensions))
	for key, value := range dimensions {
		if slot, ok := slotByCanonical[key]; ok {
			key = slot
		}
		keyed[key] = value
	}
	return keyed
}
