package resources

import (
	"context"
	"regexp"
	"time"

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
	_ resource.Resource                = &TeamResource{}
	_ resource.ResourceWithConfigure   = &TeamResource{}
	_ resource.ResourceWithModifyPlan  = &TeamResource{}
	_ resource.ResourceWithImportState = &TeamResource{}
)

type TeamResource struct {
	managed
}

type TeamResourceModel struct {
	ID          types.String `tfsdk:"id"`
	Name        types.String `tfsdk:"name"`
	Description types.String `tfsdk:"description"`
	Visibility  types.String `tfsdk:"visibility"`
	// AnomalyAppIDs are the channels an anomaly of the team's segments goes to when the segment names none.
	AnomalyAppIDs types.Set    `tfsdk:"anomaly_app_ids"`
	CreatedAt     types.String `tfsdk:"created_at"`
}

// teamDescription is a description the API stores as sent: it trims the whitespace .NET's
// char.IsWhiteSpace names, which Go's \s leaves out the vertical tab, U+0085 and the Unicode
// separators of, and stores a blank description as none, so the state would never match it.
var teamDescription = regexp.MustCompile(`^[^\s\x{0B}\x{85}\p{Z}](?s:.*[^\s\x{0B}\x{85}\p{Z}])?$`)

// The team's visibility values, as the API names them.
const (
	teamVisibilityOrganization = "organization"
	teamVisibilityMembers      = "members"
)

func NewTeamResource() resource.Resource {
	return &TeamResource{managed{name: "team", needs: Needs{
		Organization: true,
		Create:       []costfluent.Capability{costfluent.CapabilityCreateTeam},
		Read:         []costfluent.Capability{costfluent.CapabilityViewMembers},
		Update:       []costfluent.Capability{costfluent.CapabilityManageTeam},
		Delete:       []costfluent.Capability{costfluent.CapabilityDeleteTeam},
	}}}
}

func (r *TeamResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages a Costfluent team: a group of the organization's members that workspace access is " +
			"granted to with costfluent_team_workspace_access. Its members are costfluent_team_member " +
			"resources. " +
			r.needs.sentence(),
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "Team ID.",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"name": schema.StringAttribute{
				Required:    true,
				Description: "Team name, unique in the organization.",
				Validators: []validator.String{
					stringvalidator.LengthBetween(1, 200),
				},
			},
			"description": schema.StringAttribute{
				Optional: true,
				Description: "What the team is for, at most 500 characters, neither starting nor ending with whitespace " +
					"(wrap a heredoc in `chomp()`). Removing it clears the team's description.",
				Validators: []validator.String{
					validators.UTF16LengthBetween(1, 500),
					stringvalidator.RegexMatches(teamDescription, "must not start or end with whitespace, which the API trims"),
				},
			},
			"visibility": schema.StringAttribute{
				Optional: true,
				Computed: true,
				Description: "Who lists the team: `organization` (everyone who may view the organization's members, the " +
					"default) or `members` (its own members, whoever manages teams, and API tokens). It narrows " +
					"listing only; the team's workspace access is the same either way. Left unset, the team keeps " +
					"the visibility it has.",
				Validators: []validator.String{
					stringvalidator.OneOf(teamVisibilityOrganization, teamVisibilityMembers),
				},
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"anomaly_app_ids": anomalyAppIDsAttribute("The notification channels an anomaly goes to when most of its " +
				"increase is one of the team's segments and that segment names none of its own, beside the " +
				"workspace's channels."),
			"created_at": schema.StringAttribute{
				Computed:    true,
				Description: "Creation timestamp.",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
		},
	}
}

func (r *TeamResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan TeamResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	team, err := r.client.CreateTeam(ctx, &costfluent.CreateTeamInput{
		Name:          plan.Name.ValueString(),
		Description:   plan.Description.ValueStringPointer(),
		Visibility:    knownVisibility(plan.Visibility),
		AnomalyAppIDs: plannedAnomalyAppIDs(ctx, plan.AnomalyAppIDs, &resp.Diagnostics),
	})
	if err != nil {
		apidiag.AddError(&resp.Diagnostics, "Failed to create team", err)
		return
	}

	// The create answers the team without its anomaly channels; they are the planned ones it stored.
	mapTeamToModel(team.ID, team.Name, team.Description, team.Visibility, team.CreatedAt, &plan)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
	resp.Diagnostics.Append(setETag(ctx, resp.Private, team.ETag)...)
}

func (r *TeamResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state TeamResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	team, err := r.client.GetTeam(ctx, state.ID.ValueString())
	if costfluent.IsNotFound(err) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		apidiag.AddError(&resp.Diagnostics, "Failed to read team", err)
		return
	}

	mapTeamToModel(team.ID, team.Name, team.Description, team.Visibility, team.CreatedAt, &state)
	state.AnomalyAppIDs = anomalyAppIDsSet(team.AnomalyAppIDs, state.AnomalyAppIDs)
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
	resp.Diagnostics.Append(setETag(ctx, resp.Private, team.ETag)...)
}

func (r *TeamResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state TeamResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// A description removed from the configuration is cleared, since the API keeps an omitted one.
	description := ""
	if !plan.Description.IsNull() {
		description = plan.Description.ValueString()
	}
	input := &costfluent.UpdateTeamInput{
		Name:          plan.Name.ValueString(),
		Description:   &description,
		Visibility:    knownVisibility(plan.Visibility),
		AnomalyAppIDs: changedAnomalyAppIDs(ctx, plan.AnomalyAppIDs, state.AnomalyAppIDs, &resp.Diagnostics),
	}
	team, err := r.client.UpdateTeam(ctx, state.ID.ValueString(), input, ifMatch(ctx, req.Private, &resp.Diagnostics))
	if changedOutsideTerraform(err, &resp.Diagnostics, "Team", false) {
		return
	}
	if err != nil {
		apidiag.AddError(&resp.Diagnostics, "Failed to update team", err)
		return
	}

	mapTeamToModel(team.ID, team.Name, team.Description, team.Visibility, team.CreatedAt, &plan)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
	resp.Diagnostics.Append(setETag(ctx, resp.Private, team.ETag)...)
}

func (r *TeamResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state TeamResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	err := r.client.DeleteTeam(ctx, state.ID.ValueString(), ifMatch(ctx, req.Private, &resp.Diagnostics))
	if costfluent.IsNotFound(err) || changedOutsideTerraform(err, &resp.Diagnostics, "Team", true) {
		return
	}
	if err != nil {
		apidiag.AddError(&resp.Diagnostics, "Failed to delete team", err)
	}
}

func (r *TeamResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}

func mapTeamToModel(id, name string, description *string, visibility string, createdAt time.Time, model *TeamResourceModel) {
	model.ID = types.StringValue(id)
	model.Name = types.StringValue(name)
	model.Description = types.StringPointerValue(description)
	model.Visibility = types.StringValue(visibility)
	model.CreatedAt = types.StringValue(createdAt.Format(time.RFC3339))
}

// knownVisibility is the visibility to send: empty, which the API reads as the default on create and
// as unchanged on update, while the configuration leaves it unset.
func knownVisibility(value types.String) string {
	if value.IsNull() || value.IsUnknown() {
		return ""
	}
	return value.ValueString()
}
