package resources

import (
	"context"
	"fmt"
	"strings"

	"github.com/costfluent/terraform-provider-costfluent/internal/apidiag"
	"github.com/costfluent/terraform-provider-costfluent/internal/costfluent"
	"github.com/costfluent/terraform-provider-costfluent/internal/validators"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var (
	_ resource.Resource                   = &TeamWorkspaceAccessResource{}
	_ resource.ResourceWithConfigure      = &TeamWorkspaceAccessResource{}
	_ resource.ResourceWithModifyPlan     = &TeamWorkspaceAccessResource{}
	_ resource.ResourceWithImportState    = &TeamWorkspaceAccessResource{}
	_ resource.ResourceWithValidateConfig = &TeamWorkspaceAccessResource{}
)

// teamWorkspaceAccessLevels are the API's WorkspaceAccessLevel names.
var teamWorkspaceAccessLevels = []string{"noAccess", "canView", "canEdit"}

// teamCostAmounts are the API's CostAmount names a team's new reports may open in.
var teamCostAmounts = []string{"billed", "effective", "list", "contracted"}

type TeamWorkspaceAccessResource struct {
	managed
}

type TeamWorkspaceAccessResourceModel struct {
	ID          types.String `tfsdk:"id"`
	TeamID      types.String `tfsdk:"team_id"`
	WorkspaceID types.String `tfsdk:"workspace_id"`
	AccessLevel types.String `tfsdk:"access_level"`
	// DefaultDashboardID is set through its own call after the access level, which keeps it.
	DefaultDashboardID types.String `tfsdk:"default_dashboard_id"`
	// DefaultSavedFilterID and DefaultCostAmount are set together through their own call after the
	// access level, which keeps them.
	DefaultSavedFilterID types.String `tfsdk:"default_saved_filter_id"`
	DefaultCostAmount    types.String `tfsdk:"default_cost_amount"`
}

func NewTeamWorkspaceAccessResource() resource.Resource {
	// Reading needs viewWorkspace although the list declares viewMembers only: the list answers a
	// token without viewWorkspace none of the team's grants, so Read fails for such a token rather than
	// lose a grant it cannot see. Declared here, the plan refuses to create or change a grant under
	// such a token; without it the create would succeed and every later refresh would then fail.
	return &TeamWorkspaceAccessResource{managed{name: "team_workspace_access", needs: Needs{
		Organization: true,
		Create:       []costfluent.Capability{costfluent.CapabilityManageWorkspaceAccess},
		Read:         []costfluent.Capability{costfluent.CapabilityViewMembers, costfluent.CapabilityViewWorkspace},
		Update:       []costfluent.Capability{costfluent.CapabilityManageWorkspaceAccess},
		Delete:       []costfluent.Capability{costfluent.CapabilityManageWorkspaceAccess},
		Conditional: []Conditional{
			{Capability: costfluent.CapabilityManageWorkspaceAccess, Sent: sentWhenSet(path.Root("default_dashboard_id"),
				path.Root("default_saved_filter_id"), path.Root("default_cost_amount"))},
			{Capability: costfluent.CapabilityViewDashboards, Sent: sentWhenSet(path.Root("default_dashboard_id"))},
			{Capability: costfluent.CapabilityViewCostReports, Sent: sentWhenSet(path.Root("default_saved_filter_id"),
				path.Root("default_cost_amount"))},
		},
	}}}
}

func (r *TeamWorkspaceAccessResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages what one team's members may do in one workspace. " +
			r.needs.sentence(),
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "\"<team ID>:<workspace ID>\".",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"team_id": schema.StringAttribute{
				Required:    true,
				Description: "Team ID.",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
				Validators: []validator.String{
					validators.TokenPrefix("team_"),
				},
			},
			"workspace_id": schema.StringAttribute{
				Required:    true,
				Description: "Workspace ID.",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
				Validators: []validator.String{
					validators.TokenPrefix("wsp_"),
				},
			},
			"access_level": schema.StringAttribute{
				Required:    true,
				Description: "One of noAccess, canView or canEdit.",
				Validators: []validator.String{
					stringvalidator.OneOf(teamWorkspaceAccessLevels...),
				},
			},
			"default_dashboard_id": schema.StringAttribute{
				Optional: true,
				Description: "ID of a dashboard in the workspace that the team's members open after signing in, " +
					"unless they chose their own; not allowed with noAccess. Remove it to clear the default. Setting " +
					"or clearing it also needs `viewDashboards`. Changing the team's default in the console shows as " +
					"drift, which the next apply sets back; deleting the dashboard clears the default.",
				Validators: []validator.String{
					validators.TokenPrefix("dsh_"),
				},
			},
			"default_saved_filter_id": schema.StringAttribute{
				Optional: true,
				Description: "ID of a saved filter in the workspace that the team's members' new reports open " +
					"narrowed by, labelled with the team; not allowed with noAccess. Remove it to clear it. Setting or " +
					"clearing it also needs `viewCostReports`. A member in several teams takes the scope of the first " +
					"team they joined that sets one. Deleting the saved filter is refused while a team names it.",
				Validators: []validator.String{
					validators.TokenPrefix("flt_"),
				},
			},
			"default_cost_amount": schema.StringAttribute{
				Optional: true,
				Description: "The amount the team's members' new reports open in: one of billed, effective, list " +
					"or contracted; not allowed with noAccess. Remove it for the workspace's. Setting or clearing it " +
					"also needs `viewCostReports`.",
				Validators: []validator.String{
					stringvalidator.OneOf(teamCostAmounts...),
				},
			},
		},
	}
}

func (r *TeamWorkspaceAccessResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan TeamWorkspaceAccessResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if err := r.setLevel(ctx, plan); err != nil {
		apidiag.AddError(&resp.Diagnostics, "Failed to set team workspace access", err)
		return
	}
	plan.ID = types.StringValue(plan.TeamID.ValueString() + ":" + plan.WorkspaceID.ValueString())

	// The grant exists from here, so a failure to set the default still records it, without one: the
	// next apply sets the default.
	if !plan.DefaultDashboardID.IsNull() {
		if err := r.setDefaultDashboard(ctx, &plan); err != nil {
			plan.DefaultDashboardID = types.StringNull()
			resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
			apidiag.AddError(&resp.Diagnostics, "Failed to set the team's default dashboard", err)
			return
		}
	}

	if !plan.DefaultSavedFilterID.IsNull() || !plan.DefaultCostAmount.IsNull() {
		if err := r.setReportDefaults(ctx, &plan); err != nil {
			plan.DefaultSavedFilterID = types.StringNull()
			plan.DefaultCostAmount = types.StringNull()
			resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
			apidiag.AddError(&resp.Diagnostics, "Failed to set the team's report defaults", err)
			return
		}
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *TeamWorkspaceAccessResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state TeamWorkspaceAccessResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	grants, err := r.client.ListAllTeamWorkspaceAccess(ctx, state.TeamID.ValueString(), 100)
	if costfluent.IsNotFound(err) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		apidiag.AddError(&resp.Diagnostics, "Failed to read team workspace access", err)
		return
	}

	for _, grant := range grants {
		if grant.WorkspaceID == state.WorkspaceID.ValueString() {
			state.AccessLevel = types.StringValue(grant.AccessLevel)
			state.DefaultDashboardID = types.StringPointerValue(grant.DefaultDashboardID)
			state.DefaultSavedFilterID = types.StringPointerValue(grant.DefaultSavedFilterID)
			state.DefaultCostAmount = types.StringPointerValue(grant.DefaultCostAmount)
			state.ID = types.StringValue(state.TeamID.ValueString() + ":" + grant.WorkspaceID)
			resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
			return
		}
	}
	// The API lists only the grants on workspaces the token can view, none for a token without
	// viewWorkspace, so for such a token a missing grant proves nothing. Removing it from state here
	// would turn the next removal or destroy into a success that sends no DELETE while the team keeps
	// its access. Failing, as a 403 from the API would, keeps the grant in state until the token can.
	if !r.me.Can(costfluent.CapabilityViewWorkspace) {
		resp.Diagnostics.AddError("Failed to read team workspace access", fmt.Sprintf(
			"The API token lacks `%s`; create a token that carries it in Settings, API tokens. Without it the API "+
				"lists none of a team's workspace access, so the access of %s on %s cannot be read, nor told from "+
				"access removed.", costfluent.CapabilityViewWorkspace, state.TeamID.ValueString(), state.WorkspaceID.ValueString()))
		return
	}
	// With viewWorkspace the listing is still scoped per workspace: a token bounded by a member who is
	// not an Owner sees only that member's workspaces, and a workspace token only its own. A missing
	// grant proves removal on a workspace the token can read, or on one the API answers not found for,
	// which is deleted with its grants. On a workspace the API answers forbidden for, the state is kept
	// as it was, so a later removal or destroy still sends the DELETE, which is not workspace-scoped.
	workspaceID := state.WorkspaceID.ValueString()
	_, err = r.client.GetWorkspace(ctx, workspaceID)
	if costfluent.IsForbidden(err) {
		detail := fmt.Sprintf("The API token cannot view workspace %s (the API answers forbidden), so the API does "+
			"not list the access of %s on it, nor tell it from access removed.", workspaceID, state.TeamID.ValueString())
		// An import has no level to keep.
		if state.AccessLevel.IsNull() {
			resp.Diagnostics.AddError("Failed to read team workspace access", detail+
				" Import it with a token that can view the workspace.")
			return
		}
		resp.Diagnostics.AddWarning("Team workspace access kept unread", detail+
			" The access is kept in state as last read; use a token that can view the workspace to read it.")
		return
	}
	if err != nil && !costfluent.IsNotFound(err) {
		apidiag.AddError(&resp.Diagnostics, "Failed to read team workspace access", err)
		return
	}
	resp.State.RemoveResource(ctx)
}

func (r *TeamWorkspaceAccessResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state TeamWorkspaceAccessResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// The level goes first: a grant leaving noAccess can then take a default, and one moving to
	// noAccess can still have its default cleared.
	if !plan.AccessLevel.Equal(state.AccessLevel) {
		if err := r.setLevel(ctx, plan); err != nil {
			apidiag.AddError(&resp.Diagnostics, "Failed to set team workspace access", err)
			return
		}
	}

	if !plan.DefaultDashboardID.Equal(state.DefaultDashboardID) {
		if err := r.setDefaultDashboard(ctx, &plan); err != nil {
			// The level may already be written, so it is recorded with the default it replaced.
			plan.DefaultDashboardID = state.DefaultDashboardID
			resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
			apidiag.AddError(&resp.Diagnostics, "Failed to set the team's default dashboard", err)
			return
		}
	}

	if !plan.DefaultSavedFilterID.Equal(state.DefaultSavedFilterID) || !plan.DefaultCostAmount.Equal(state.DefaultCostAmount) {
		if err := r.setReportDefaults(ctx, &plan); err != nil {
			// The level and the dashboard may already be written, so they are recorded with the
			// report defaults they replaced.
			plan.DefaultSavedFilterID = state.DefaultSavedFilterID
			plan.DefaultCostAmount = state.DefaultCostAmount
			resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
			apidiag.AddError(&resp.Diagnostics, "Failed to set the team's report defaults", err)
			return
		}
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *TeamWorkspaceAccessResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state TeamWorkspaceAccessResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	err := r.client.RemoveTeamWorkspaceAccess(ctx, state.TeamID.ValueString(), state.WorkspaceID.ValueString())
	if costfluent.IsNotFound(err) {
		return
	}
	if err != nil {
		apidiag.AddError(&resp.Diagnostics, "Failed to remove team workspace access", err)
	}
}

// ImportState takes "<team ID>:<workspace ID>".
func (r *TeamWorkspaceAccessResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	team, workspace, ok := strings.Cut(req.ID, ":")
	if !ok || team == "" || workspace == "" {
		resp.Diagnostics.AddError("Invalid import ID", fmt.Sprintf("expected \"<team ID>:<workspace ID>\", got %q", req.ID))
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), req.ID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("team_id"), team)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("workspace_id"), workspace)...)
}

// ValidateConfig refuses a default dashboard or report default on a noAccess grant, which the API
// refuses after the grant is already written.
func (r *TeamWorkspaceAccessResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var config TeamWorkspaceAccessResourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() || config.AccessLevel.IsUnknown() || config.AccessLevel.ValueString() != "noAccess" {
		return
	}
	if !config.DefaultDashboardID.IsNull() {
		resp.Diagnostics.AddAttributeError(path.Root("default_dashboard_id"), "No default dashboard without access",
			"A team with noAccess on the workspace has no default dashboard there: remove default_dashboard_id or grant canView or canEdit.")
	}
	for _, attribute := range []struct {
		name  string
		value types.String
	}{{"default_saved_filter_id", config.DefaultSavedFilterID}, {"default_cost_amount", config.DefaultCostAmount}} {
		if !attribute.value.IsNull() {
			resp.Diagnostics.AddAttributeError(path.Root(attribute.name), "No report default without access",
				"A team with noAccess on the workspace has no report defaults there: remove "+attribute.name+" or grant canView or canEdit.")
		}
	}
}

func (r *TeamWorkspaceAccessResource) setLevel(ctx context.Context, model TeamWorkspaceAccessResourceModel) error {
	return r.client.SetTeamWorkspaceAccess(ctx, model.TeamID.ValueString(), model.WorkspaceID.ValueString(),
		&costfluent.SetTeamWorkspaceAccessInput{AccessLevel: model.AccessLevel.ValueString()})
}

// setDefaultDashboard sets or, when the model has none, clears the grant's default dashboard, and
// records the one the API answers.
func (r *TeamWorkspaceAccessResource) setDefaultDashboard(ctx context.Context, model *TeamWorkspaceAccessResourceModel) error {
	grant, err := r.client.SetTeamDefaultDashboard(ctx, model.TeamID.ValueString(), model.WorkspaceID.ValueString(),
		model.DefaultDashboardID.ValueStringPointer())
	if err != nil {
		return err
	}
	model.DefaultDashboardID = types.StringPointerValue(grant.DefaultDashboardID)
	return nil
}

// setReportDefaults sets both report defaults as the model has them, a null one clearing it, and
// records the ones the API answers.
func (r *TeamWorkspaceAccessResource) setReportDefaults(ctx context.Context, model *TeamWorkspaceAccessResourceModel) error {
	grant, err := r.client.SetTeamReportDefaults(ctx, model.TeamID.ValueString(), model.WorkspaceID.ValueString(),
		&costfluent.SetTeamReportDefaultsInput{
			SavedFilterID: model.DefaultSavedFilterID.ValueStringPointer(),
			CostAmount:    model.DefaultCostAmount.ValueStringPointer(),
		})
	if err != nil {
		return err
	}
	model.DefaultSavedFilterID = types.StringPointerValue(grant.DefaultSavedFilterID)
	model.DefaultCostAmount = types.StringPointerValue(grant.DefaultCostAmount)
	return nil
}
