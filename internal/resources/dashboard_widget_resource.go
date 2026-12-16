package resources

import (
	"context"
	"slices"
	"strings"

	"github.com/costfluent/terraform-provider-costfluent/internal/apidiag"
	"github.com/costfluent/terraform-provider-costfluent/internal/costfluent"
	"github.com/costfluent/terraform-provider-costfluent/internal/validators"
	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/boolplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/objectplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"
)

var (
	_ resource.Resource                   = &DashboardWidgetResource{}
	_ resource.ResourceWithConfigure      = &DashboardWidgetResource{}
	_ resource.ResourceWithModifyPlan     = &DashboardWidgetResource{}
	_ resource.ResourceWithImportState    = &DashboardWidgetResource{}
	_ resource.ResourceWithValidateConfig = &DashboardWidgetResource{}
)

// The widget types as the API spells them; a configuration may use any case.
const (
	widgetTypeCostReport = "costReport"
	widgetTypeText       = "text"
	widgetTypeBudget     = "budget"
	widgetMaxContent     = 10000
)

// DashboardWidgetResource manages one widget of a dashboard: a saved cost report drawn as a chart,
// a table or a KPI, or a text widget's words.
type DashboardWidgetResource struct {
	managed
}

type DashboardWidgetResourceModel struct {
	ID           types.String `tfsdk:"id"`
	WorkspaceID  types.String `tfsdk:"workspace_id"`
	DashboardID  types.String `tfsdk:"dashboard_id"`
	Type         types.String `tfsdk:"type"`
	CostReportID types.String `tfsdk:"cost_report_id"`
	BudgetID     types.String `tfsdk:"budget_id"`
	Display      types.String `tfsdk:"display"`
	Palette      types.String `tfsdk:"palette"`
	TableOptions types.Object `tfsdk:"table_options"`
	Range        types.Object `tfsdk:"range"`
	// UseDashboardGrouping is whether a report widget reads its dashboard's grouping.
	UseDashboardGrouping types.Bool   `tfsdk:"use_dashboard_grouping"`
	Content              types.String `tfsdk:"content"`
	Title                types.String `tfsdk:"title"`
	Position             types.Object `tfsdk:"position"`
}

type DashboardWidgetPositionModel struct {
	X types.Int64 `tfsdk:"x"`
	Y types.Int64 `tfsdk:"y"`
	W types.Int64 `tfsdk:"w"`
	H types.Int64 `tfsdk:"h"`
}

// DashboardWidgetTableOptionsModel is a table widget's layout; a null member reads as the default.
type DashboardWidgetTableOptionsModel struct {
	View              types.String `tfsdk:"view"`
	Sort              types.String `tfsdk:"sort"`
	Direction         types.String `tfsdk:"direction"`
	HideEmptyRows     types.Bool   `tfsdk:"hide_empty_rows"`
	Top               types.Int64  `tfsdk:"top"`
	Decimals          types.Int64  `tfsdk:"decimals"`
	ShowPreviousCost  types.Bool   `tfsdk:"show_previous_cost"`
	ShowChange        types.Bool   `tfsdk:"show_change"`
	ShowChangePercent types.Bool   `tfsdk:"show_change_percent"`
}

var dashboardWidgetTableOptionsAttrTypes = map[string]attr.Type{
	"view":                types.StringType,
	"sort":                types.StringType,
	"direction":           types.StringType,
	"hide_empty_rows":     types.BoolType,
	"top":                 types.Int64Type,
	"decimals":            types.Int64Type,
	"show_previous_cost":  types.BoolType,
	"show_change":         types.BoolType,
	"show_change_percent": types.BoolType,
}

// DashboardWidgetRangeModel is a widget's own window, bin and comparison; a null member follows the
// dashboard or the report.
type DashboardWidgetRangeModel struct {
	DateInterval   types.String `tfsdk:"date_interval"`
	StartDate      types.String `tfsdk:"start_date"`
	EndDate        types.String `tfsdk:"end_date"`
	DateBin        types.String `tfsdk:"date_bin"`
	ComparisonMode types.String `tfsdk:"comparison_mode"`
}

var dashboardWidgetRangeAttrTypes = map[string]attr.Type{
	"date_interval":   types.StringType,
	"start_date":      types.StringType,
	"end_date":        types.StringType,
	"date_bin":        types.StringType,
	"comparison_mode": types.StringType,
}

var dashboardWidgetPositionAttrTypes = map[string]attr.Type{
	"x": types.Int64Type,
	"y": types.Int64Type,
	"w": types.Int64Type,
	"h": types.Int64Type,
}

func NewDashboardWidgetResource() resource.Resource {
	return &DashboardWidgetResource{managed{name: "dashboard_widget", needs: Needs{
		Create: []costfluent.Capability{costfluent.CapabilityViewCostReports, costfluent.CapabilityUpdateDashboard, costfluent.CapabilityViewDashboards},
		Read:   []costfluent.Capability{costfluent.CapabilityViewDashboards},
		Update: []costfluent.Capability{costfluent.CapabilityUpdateDashboard},
		Delete: []costfluent.Capability{costfluent.CapabilityUpdateDashboard},
		// Only a budget widget's create needs it; changing budget_id recreates the widget.
		Conditional: []Conditional{{Capability: costfluent.CapabilityViewBudgets, Sent: sentWhenSet(path.Root("budget_id"))}},
	}}}
}

// requiresReplaceUnlessSameEnum replaces the resource when an enum changes other than in case:
// the API reads enums case-insensitively, so CostReport and costReport are one value.
func requiresReplaceUnlessSameEnum(attribute string) planmodifier.String {
	description := "Changing " + attribute + " recreates the resource, because the API cannot change it."
	return stringplanmodifier.RequiresReplaceIf(
		func(_ context.Context, req planmodifier.StringRequest, resp *stringplanmodifier.RequiresReplaceIfFuncResponse) {
			resp.RequiresReplace = !strings.EqualFold(req.StateValue.ValueString(), req.PlanValue.ValueString())
		},
		description,
		description,
	)
}

func (r *DashboardWidgetResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages one widget of a Costfluent dashboard: a saved cost report drawn as a chart, a table or " +
			"a KPI, or a text widget whose words are rendered as markdown emphasis without HTML. " +
			r.needs.sentence(),
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "Widget ID.",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"workspace_id": schema.StringAttribute{
				Optional: true,
				Computed: true,
				Description: "Workspace ID of the dashboard. When omitted, the provider's default workspace at creation " +
					"is recorded and kept, so a later change to the provider's default does not move it.",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
					stringplanmodifier.RequiresReplace(),
				},
				Validators: []validator.String{
					validators.TokenPrefix("wsp_"),
				},
			},
			"dashboard_id": schema.StringAttribute{
				Required:    true,
				Description: "ID of the dashboard the widget is on. Changing it recreates the widget.",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
				Validators: []validator.String{
					validators.TokenPrefix("dsh_"),
				},
			},
			"type": schema.StringAttribute{
				Optional: true,
				Computed: true,
				Default:  stringdefault.StaticString(widgetTypeCostReport),
				Description: "costReport (the default) for a saved cost report, budget for a budget's standing, " +
					"text for words. Changing it recreates the widget.",
				PlanModifiers: []planmodifier.String{
					requiresReplaceUnlessSameEnum("type"),
				},
				Validators: []validator.String{
					stringvalidator.OneOfCaseInsensitive(widgetTypeCostReport, widgetTypeText, widgetTypeBudget),
				},
			},
			"cost_report_id": schema.StringAttribute{
				Optional: true,
				Description: "ID of the cost report a CostReport widget renders; required for one, not allowed " +
					"on a Text widget. Changing it recreates the widget, because a different report is a new widget.",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
				Validators: []validator.String{
					validators.TokenPrefix("crp_"),
				},
			},
			"budget_id": schema.StringAttribute{
				Optional: true,
				Description: "ID of the budget a budget widget shows; required for one, not allowed on another " +
					"type. Changing it recreates the widget. Deleting the budget removes the widget.",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
				Validators: []validator.String{
					validators.TokenPrefix("bud_"),
				},
			},
			"display": schema.StringAttribute{
				Optional: true,
				Computed: true,
				Description: "How a CostReport widget draws its report: chart (the default at creation), table " +
					"or kpi. Not allowed on a Text widget. Omitting it later keeps the display the widget has.",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
				Validators: []validator.String{
					stringvalidator.OneOfCaseInsensitive(
						costfluent.WidgetDisplayChart, costfluent.WidgetDisplayTable, costfluent.WidgetDisplayKPI),
				},
			},
			"palette": schema.StringAttribute{
				Optional: true,
				Computed: true,
				Description: "The colours a CostReport widget's chart draws in: default, muted, vivid or monochrome. " +
					"Unset draws the default. Not allowed on a Text widget. Omitting it later keeps the palette the widget has.",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
				Validators: []validator.String{
					stringvalidator.OneOf(
						costfluent.ChartPaletteDefault, costfluent.ChartPaletteMuted,
						costfluent.ChartPaletteVivid, costfluent.ChartPaletteMonochrome),
				},
			},
			"table_options": schema.SingleNestedAttribute{
				Optional: true,
				Computed: true,
				Description: "How a CostReport widget lays out a table. view applies to every table; the other members to " +
					"the group view alone. A member left out reads as the default table: by group, by cost descending, every " +
					"group, the currency's decimals and no comparison column. Setting it replaces the widget's table whole. " +
					"Not allowed on a Text widget. Omitting it later keeps the table the widget has.",
				PlanModifiers: []planmodifier.Object{
					objectplanmodifier.UseStateForUnknown(),
				},
				Attributes: map[string]schema.Attribute{
					"view": schema.StringAttribute{
						Optional: true,
						Description: "group (each group beside the previous period), period (one column per period) " +
							"or rows (the rows by date). Unset draws group.",
						Validators: []validator.String{
							stringvalidator.OneOf(costfluent.WidgetTableViewGroup, costfluent.WidgetTableViewPeriod, costfluent.WidgetTableViewRows),
						},
					},
					"sort": schema.StringAttribute{
						Optional:    true,
						Description: "The column the groups are ordered by: cost, change, changePercent or name. Unset orders by cost.",
						Validators: []validator.String{
							stringvalidator.OneOf(costfluent.WidgetTableSortCost, costfluent.WidgetTableSortChange,
								costfluent.WidgetTableSortChangePercent, costfluent.WidgetTableSortName),
						},
					},
					"direction": schema.StringAttribute{
						Optional:    true,
						Description: "ascending or descending. Unset is descending.",
						Validators: []validator.String{
							stringvalidator.OneOf(costfluent.SortAscending, costfluent.SortDescending),
						},
					},
					"hide_empty_rows": schema.BoolAttribute{Optional: true, Description: "Leaves out a group whose cost is zero."},
					"top": schema.Int64Attribute{
						Optional:    true,
						Description: "The groups shown, 1 to 100, the rest folded into Other for each currency. Unset shows every group.",
						Validators:  []validator.Int64{int64validator.Between(1, 100)},
					},
					"decimals": schema.Int64Attribute{
						Optional:    true,
						Description: "The decimal places each figure shows, 0 to 4. Unset uses the currency's own.",
						Validators:  []validator.Int64{int64validator.Between(0, 4)},
					},
					"show_previous_cost":  schema.BoolAttribute{Optional: true, Description: "Adds the previous period's cost."},
					"show_change":         schema.BoolAttribute{Optional: true, Description: "Adds the change from the previous period."},
					"show_change_percent": schema.BoolAttribute{Optional: true, Description: "Adds the change from the previous period as a percentage."},
				},
			},
			"range": schema.SingleNestedAttribute{
				Optional: true,
				Computed: true,
				Description: "The window, bin and comparison a CostReport widget reads in place of the dashboard's, on the " +
					"dashboard, its share link and its digest alike. A member left out follows the dashboard (the window and " +
					"the bin) or the report (the comparison); an empty range follows the dashboard again. Setting it replaces " +
					"the widget's range whole. Not allowed on a Text widget. Omitting it later keeps the range the widget has.",
				PlanModifiers: []planmodifier.Object{
					objectplanmodifier.UseStateForUnknown(),
				},
				Attributes: map[string]schema.Attribute{
					"date_interval": schema.StringAttribute{
						Optional: true,
						Description: "The widget's own window, as a dashboard's date_interval, such as last12Months or custom. " +
							"https://docs.costfluent.com/api/dashboards lists every value.",
					},
					"start_date": schema.StringAttribute{
						Optional:    true,
						Description: "First day of a custom date_interval, YYYY-MM-DD; required with custom and ignored otherwise.",
					},
					"end_date": schema.StringAttribute{
						Optional:    true,
						Description: "Last day of a custom date_interval, YYYY-MM-DD; required with custom and ignored otherwise.",
					},
					"date_bin": schema.StringAttribute{
						Optional: true,
						Description: "The widget's own bin: hour, day, week, month, quarter or cumulative. `hour` reads the UTC " +
							"hours of the connections that keep hourly cost.",
						Validators: []validator.String{
							stringvalidator.OneOf("hour", "day", "week", "month", "quarter", "cumulative"),
						},
					},
					"comparison_mode": schema.StringAttribute{
						Optional: true,
						Description: "previousPeriod or samePeriodLastYear, which turns the widget's comparison on; " +
							"unset keeps the report's comparison.",
						Validators: []validator.String{
							stringvalidator.OneOf("previousPeriod", "samePeriodLastYear"),
						},
					},
				},
			},
			"use_dashboard_grouping": schema.BoolAttribute{
				Optional: true,
				Computed: true,
				Description: "Whether a CostReport widget reads its dashboard's group_by in place of its report's grouping, " +
					"on the dashboard, its share link and its digest alike. Unset reads the report's grouping. Not allowed " +
					"on a Text widget. Omitting it later keeps what the widget has; set false to read the report's again.",
				PlanModifiers: []planmodifier.Bool{
					boolplanmodifier.UseStateForUnknown(),
				},
			},
			"content": schema.StringAttribute{
				Optional: true,
				Description: "A Text widget's words, at most 10,000 characters, rendered as markdown emphasis " +
					"without HTML; required for one, not allowed on a CostReport widget.",
				Validators: []validator.String{
					stringvalidator.LengthBetween(1, widgetMaxContent),
				},
			},
			"title": schema.StringAttribute{
				Required:    true,
				Description: "Widget title.",
				Validators: []validator.String{
					stringvalidator.LengthBetween(1, 200),
				},
			},
			"position": schema.SingleNestedAttribute{
				Required:    true,
				Description: "Where the widget sits on the dashboard grid.",
				Attributes: map[string]schema.Attribute{
					"x": schema.Int64Attribute{Required: true, Description: "Column the widget starts at."},
					"y": schema.Int64Attribute{Required: true, Description: "Row the widget starts at."},
					"w": schema.Int64Attribute{
						Required:    true,
						Description: "Width in grid columns.",
						Validators:  []validator.Int64{int64validator.AtLeast(1)},
					},
					"h": schema.Int64Attribute{
						Required:    true,
						Description: "Height in grid rows.",
						Validators:  []validator.Int64{int64validator.AtLeast(1)},
					},
				},
			},
		},
	}
}

// ValidateConfig holds each type to its own fields, as the API does, so a plan fails before apply.
func (r *DashboardWidgetResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var config DashboardWidgetResourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() || config.Type.IsUnknown() {
		return
	}

	set := func(v types.String) bool { return !v.IsNull() }
	if isBudgetWidget(config.Type) {
		if config.BudgetID.IsNull() {
			resp.Diagnostics.AddAttributeError(path.Root("budget_id"), "Missing budget_id",
				"A budget widget needs the budget it shows.")
		}
		for _, given := range []struct {
			attribute string
			set       bool
		}{
			{"cost_report_id", set(config.CostReportID)}, {"display", set(config.Display)}, {"content", set(config.Content)},
			{"palette", set(config.Palette)}, {"table_options", !config.TableOptions.IsNull()}, {"range", !config.Range.IsNull()},
			{"use_dashboard_grouping", !config.UseDashboardGrouping.IsNull()},
		} {
			if given.set {
				resp.Diagnostics.AddAttributeError(path.Root(given.attribute), "Unexpected "+given.attribute,
					"A budget widget shows its budget alone; remove "+given.attribute+" or set another type.")
			}
		}
		return
	}
	if set(config.BudgetID) {
		resp.Diagnostics.AddAttributeError(path.Root("budget_id"), "Unexpected budget_id",
			"Only a budget widget shows a budget; remove budget_id or set type to budget.")
	}
	if isTextWidget(config.Type) {
		if config.Content.IsNull() {
			resp.Diagnostics.AddAttributeError(path.Root("content"), "Missing content", "A Text widget needs content.")
		}
		if set(config.CostReportID) {
			resp.Diagnostics.AddAttributeError(path.Root("cost_report_id"), "Unexpected cost_report_id",
				"A Text widget renders no report; remove cost_report_id or set type to CostReport.")
		}
		if set(config.Display) {
			resp.Diagnostics.AddAttributeError(path.Root("display"), "Unexpected display",
				"A Text widget has no display; remove display or set type to CostReport.")
		}
		if set(config.Palette) {
			resp.Diagnostics.AddAttributeError(path.Root("palette"), "Unexpected palette",
				"A Text widget draws no chart; remove palette or set type to CostReport.")
		}
		if !config.TableOptions.IsNull() {
			resp.Diagnostics.AddAttributeError(path.Root("table_options"), "Unexpected table_options",
				"A Text widget draws no table; remove table_options or set type to CostReport.")
		}
		if !config.Range.IsNull() {
			resp.Diagnostics.AddAttributeError(path.Root("range"), "Unexpected range",
				"A Text widget reads no report; remove range or set type to CostReport.")
		}
		if !config.UseDashboardGrouping.IsNull() {
			resp.Diagnostics.AddAttributeError(path.Root("use_dashboard_grouping"), "Unexpected use_dashboard_grouping",
				"A Text widget groups no report; remove use_dashboard_grouping or set type to CostReport.")
		}
		return
	}
	if config.CostReportID.IsNull() {
		resp.Diagnostics.AddAttributeError(path.Root("cost_report_id"), "Missing cost_report_id",
			"A CostReport widget needs the cost report it renders.")
	}
	if set(config.Content) {
		resp.Diagnostics.AddAttributeError(path.Root("content"), "Unexpected content",
			"A CostReport widget has no words of its own; remove content or set type to Text.")
	}
}

// isBudgetWidget reads a configured type; unset is the CostReport default.
func isBudgetWidget(widgetType types.String) bool {
	return strings.EqualFold(widgetType.ValueString(), widgetTypeBudget)
}

// isTextWidget reads a configured type; unset is the CostReport default.
func isTextWidget(widgetType types.String) bool {
	return strings.EqualFold(widgetType.ValueString(), widgetTypeText)
}

func (r *DashboardWidgetResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan DashboardWidgetResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	plan.WorkspaceID = resolvedWorkspace(r.client, plan.WorkspaceID)
	position, diags := plannedWidgetPosition(ctx, plan.Position)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	input := &costfluent.CreateDashboardWidgetInput{
		Type:     costfluent.WidgetTypeCostReport,
		Title:    plan.Title.ValueString(),
		Position: *position,
	}
	switch {
	case isBudgetWidget(plan.Type):
		input.Type = costfluent.WidgetTypeBudget
		input.BudgetID = knownString(plan.BudgetID)
	case isTextWidget(plan.Type):
		input.Type = costfluent.WidgetTypeText
		input.Content = knownString(plan.Content)
	default:
		input.CostReportID = knownString(plan.CostReportID)
		input.Display = wireDisplay(plan.Display)
		options := costfluent.WidgetOptions{Palette: knownString(plan.Palette)}
		table, diags := plannedTableOptions(ctx, plan.TableOptions)
		resp.Diagnostics.Append(diags...)
		if resp.Diagnostics.HasError() {
			return
		}
		options.Table = table
		options.Range = plannedRange(ctx, plan.Range, &resp.Diagnostics)
		if resp.Diagnostics.HasError() {
			return
		}
		options.UseDashboardGrouping = knownBoolAttr(plan.UseDashboardGrouping)
		if options != (costfluent.WidgetOptions{}) {
			input.Options = &options
		}
	}

	widget, err := r.client.CreateDashboardWidget(ctx, plan.WorkspaceID.ValueString(), plan.DashboardID.ValueString(), input)
	if err != nil {
		// Delete addresses a widget through its dashboard, so a widget kept as tainted keeps it too.
		if _, created := costfluent.CreatedID(err); created {
			resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("dashboard_id"), plan.DashboardID)...)
		}
		createFailed(ctx, resp, "Failed to create dashboard widget", err, plan.WorkspaceID)
		return
	}

	resp.Diagnostics.Append(mapDashboardWidgetToModel(ctx, widget, &plan)...)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
	resp.Diagnostics.Append(setETag(ctx, resp.Private, widget.ETag)...)
}

func (r *DashboardWidgetResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state DashboardWidgetResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	state.WorkspaceID = resolvedWorkspace(r.client, state.WorkspaceID)

	widget, err := r.client.GetDashboardWidget(ctx, state.WorkspaceID.ValueString(), state.DashboardID.ValueString(), state.ID.ValueString())
	if costfluent.IsNotFound(err) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		apidiag.AddError(&resp.Diagnostics, "Failed to read dashboard widget", err)
		return
	}

	resp.Diagnostics.Append(mapDashboardWidgetToModel(ctx, widget, &state)...)
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
	resp.Diagnostics.Append(setETag(ctx, resp.Private, widget.ETag)...)
}

func (r *DashboardWidgetResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state DashboardWidgetResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	input := &costfluent.UpdateDashboardWidgetInput{}
	if !plan.Title.Equal(state.Title) {
		input.Title = plan.Title.ValueStringPointer()
	}
	if !plan.Display.IsUnknown() && !strings.EqualFold(plan.Display.ValueString(), state.Display.ValueString()) {
		input.Display = wireDisplay(plan.Display)
	}
	options := costfluent.WidgetOptions{}
	if palette := knownString(plan.Palette); palette != nil && !plan.Palette.Equal(state.Palette) {
		options.Palette = palette
	}
	if !plan.TableOptions.Equal(state.TableOptions) {
		table, diags := plannedTableOptions(ctx, plan.TableOptions)
		resp.Diagnostics.Append(diags...)
		if resp.Diagnostics.HasError() {
			return
		}
		options.Table = table
	}
	if !plan.Range.Equal(state.Range) {
		options.Range = plannedRange(ctx, plan.Range, &resp.Diagnostics)
		if resp.Diagnostics.HasError() {
			return
		}
	}
	if uses := knownBoolAttr(plan.UseDashboardGrouping); uses != nil && !plan.UseDashboardGrouping.Equal(state.UseDashboardGrouping) {
		options.UseDashboardGrouping = uses
	}
	if options != (costfluent.WidgetOptions{}) {
		input.Options = &options
	}
	if !plan.Content.Equal(state.Content) {
		input.Content = knownString(plan.Content)
	}
	if !plan.Position.Equal(state.Position) {
		position, diags := plannedWidgetPosition(ctx, plan.Position)
		resp.Diagnostics.Append(diags...)
		if resp.Diagnostics.HasError() {
			return
		}
		input.Position = position
	}

	widget, err := r.client.UpdateDashboardWidget(ctx, state.WorkspaceID.ValueString(), state.DashboardID.ValueString(), state.ID.ValueString(), input, ifMatch(ctx, req.Private, &resp.Diagnostics))
	if changedOutsideTerraform(err, &resp.Diagnostics, "Dashboard widget", false) {
		return
	}
	if err != nil {
		apidiag.AddError(&resp.Diagnostics, "Failed to update dashboard widget", err)
		return
	}

	resp.Diagnostics.Append(mapDashboardWidgetToModel(ctx, widget, &plan)...)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
	resp.Diagnostics.Append(setETag(ctx, resp.Private, widget.ETag)...)
}

func (r *DashboardWidgetResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state DashboardWidgetResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	err := r.client.DeleteDashboardWidget(ctx, state.WorkspaceID.ValueString(), state.DashboardID.ValueString(), state.ID.ValueString(), ifMatch(ctx, req.Private, &resp.Diagnostics))
	if costfluent.IsNotFound(err) || changedOutsideTerraform(err, &resp.Diagnostics, "Dashboard widget", true) {
		return
	}
	if err != nil {
		apidiag.AddError(&resp.Diagnostics, "Failed to delete dashboard widget", err)
	}
}

// ImportState takes "<workspace ID>:<dashboard ID>:<widget ID>", or "<dashboard ID>:<widget ID>"
// in the provider's workspace: a widget is addressed through its dashboard.
func (r *DashboardWidgetResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	parts := strings.Split(req.ID, ":")
	if slices.Contains(parts, "") || len(parts) < 2 || len(parts) > 3 {
		resp.Diagnostics.AddError("Unexpected import identifier",
			"Expected \"<workspace ID>:<dashboard ID>:<widget ID>\" or \"<dashboard ID>:<widget ID>\", got: "+req.ID)
		return
	}
	if len(parts) == 3 {
		resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("workspace_id"), parts[0])...)
		parts = parts[1:]
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("dashboard_id"), parts[0])...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), parts[1])...)
}

// wireDisplay is the display to send: the API's lowercase spelling, nil while unset or unknown.
func wireDisplay(display types.String) *string {
	value := knownString(display)
	if value == nil {
		return nil
	}
	lower := strings.ToLower(*value)
	return &lower
}

func plannedWidgetPosition(ctx context.Context, object types.Object) (*costfluent.WidgetPosition, diag.Diagnostics) {
	var model DashboardWidgetPositionModel
	diags := object.As(ctx, &model, basetypes.ObjectAsOptions{})
	if diags.HasError() {
		return nil, diags
	}
	return &costfluent.WidgetPosition{
		X: int(model.X.ValueInt64()),
		Y: int(model.Y.ValueInt64()),
		W: int(model.W.ValueInt64()),
		H: int(model.H.ValueInt64()),
	}, diags
}

// plannedTableOptions is the table a plan sets, or nil where it sets none or leaves it to the API.
func plannedTableOptions(ctx context.Context, value types.Object) (*costfluent.WidgetTableOptions, diag.Diagnostics) {
	if value.IsNull() || value.IsUnknown() {
		return nil, nil
	}
	var model DashboardWidgetTableOptionsModel
	diags := value.As(ctx, &model, basetypes.ObjectAsOptions{})
	if diags.HasError() {
		return nil, diags
	}
	return &costfluent.WidgetTableOptions{
		View:              knownString(model.View),
		Sort:              knownString(model.Sort),
		Direction:         knownString(model.Direction),
		HideEmptyRows:     model.HideEmptyRows.ValueBoolPointer(),
		Top:               knownInt(model.Top),
		Decimals:          knownInt(model.Decimals),
		ShowPreviousCost:  model.ShowPreviousCost.ValueBoolPointer(),
		ShowChange:        model.ShowChange.ValueBoolPointer(),
		ShowChangePercent: model.ShowChangePercent.ValueBoolPointer(),
	}, diags
}

// plannedRange is the range a plan sets, or nil where it sets none or leaves it to the API.
func plannedRange(ctx context.Context, value types.Object, diags *diag.Diagnostics) *costfluent.WidgetRange {
	if value.IsNull() || value.IsUnknown() {
		return nil
	}
	var model DashboardWidgetRangeModel
	diags.Append(value.As(ctx, &model, basetypes.ObjectAsOptions{})...)
	if diags.HasError() {
		return nil
	}
	return &costfluent.WidgetRange{
		DateInterval:   knownString(model.DateInterval),
		StartDate:      knownString(model.StartDate),
		EndDate:        knownString(model.EndDate),
		DateBin:        knownString(model.DateBin),
		ComparisonMode: knownString(model.ComparisonMode),
	}
}

// rangeValue is the state of the range the API answered, null where the widget has none.
func rangeValue(ctx context.Context, widgetRange *costfluent.WidgetRange) (types.Object, diag.Diagnostics) {
	if widgetRange == nil {
		return types.ObjectNull(dashboardWidgetRangeAttrTypes), nil
	}
	return types.ObjectValueFrom(ctx, dashboardWidgetRangeAttrTypes, DashboardWidgetRangeModel{
		DateInterval:   types.StringPointerValue(widgetRange.DateInterval),
		StartDate:      types.StringPointerValue(widgetRange.StartDate),
		EndDate:        types.StringPointerValue(widgetRange.EndDate),
		DateBin:        types.StringPointerValue(widgetRange.DateBin),
		ComparisonMode: types.StringPointerValue(widgetRange.ComparisonMode),
	})
}

// tableOptionsValue is the state of the table the API answered, null where the widget has none.
func tableOptionsValue(ctx context.Context, table *costfluent.WidgetTableOptions) (types.Object, diag.Diagnostics) {
	if table == nil {
		return types.ObjectNull(dashboardWidgetTableOptionsAttrTypes), nil
	}
	intValue := func(n *int) types.Int64 {
		if n == nil {
			return types.Int64Null()
		}
		return types.Int64Value(int64(*n))
	}
	return types.ObjectValueFrom(ctx, dashboardWidgetTableOptionsAttrTypes, DashboardWidgetTableOptionsModel{
		View:              types.StringPointerValue(table.View),
		Sort:              types.StringPointerValue(table.Sort),
		Direction:         types.StringPointerValue(table.Direction),
		HideEmptyRows:     types.BoolPointerValue(table.HideEmptyRows),
		Top:               intValue(table.Top),
		Decimals:          intValue(table.Decimals),
		ShowPreviousCost:  types.BoolPointerValue(table.ShowPreviousCost),
		ShowChange:        types.BoolPointerValue(table.ShowChange),
		ShowChangePercent: types.BoolPointerValue(table.ShowChangePercent),
	})
}

func mapDashboardWidgetToModel(ctx context.Context, w *costfluent.Widget, model *DashboardWidgetResourceModel) diag.Diagnostics {
	model.ID = types.StringValue(w.ID)
	model.Type = sameEnum(model.Type, w.Type)
	model.CostReportID = types.StringPointerValue(w.CostReportID)
	model.BudgetID = types.StringPointerValue(w.BudgetID)
	if w.Display != nil {
		model.Display = sameEnum(model.Display, *w.Display)
	} else {
		model.Display = types.StringNull()
	}
	model.Palette = types.StringPointerValue(w.Options.Palette)
	tableOptions, diags := tableOptionsValue(ctx, w.Options.Table)
	if diags.HasError() {
		return diags
	}
	model.TableOptions = tableOptions
	widgetRange, diags := rangeValue(ctx, w.Options.Range)
	if diags.HasError() {
		return diags
	}
	model.Range = widgetRange
	model.UseDashboardGrouping = types.BoolPointerValue(w.Options.UseDashboardGrouping)
	model.Content = types.StringPointerValue(w.Content)
	model.Title = types.StringValue(w.Title)

	position, diags := types.ObjectValueFrom(ctx, dashboardWidgetPositionAttrTypes, DashboardWidgetPositionModel{
		X: types.Int64Value(int64(w.Position.X)),
		Y: types.Int64Value(int64(w.Position.Y)),
		W: types.Int64Value(int64(w.Position.W)),
		H: types.Int64Value(int64(w.Position.H)),
	})
	model.Position = position
	return diags
}
