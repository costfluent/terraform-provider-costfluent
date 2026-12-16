package resources

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/costfluent/terraform-provider-costfluent/internal/apidiag"
	"github.com/costfluent/terraform-provider-costfluent/internal/costfluent"
	"github.com/costfluent/terraform-provider-costfluent/internal/validators"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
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
	_ resource.Resource                   = &ObjectAccessResource{}
	_ resource.ResourceWithConfigure      = &ObjectAccessResource{}
	_ resource.ResourceWithModifyPlan     = &ObjectAccessResource{}
	_ resource.ResourceWithImportState    = &ObjectAccessResource{}
	_ resource.ResourceWithValidateConfig = &ObjectAccessResource{}
)

// objectKind is one kind of object a restriction applies to: its resource, its ID's prefix, the
// capability its access calls need, and those calls. Each kind is a resource of its own because the
// token a plan needs is decided per resource, a destroy's included.
type objectKind struct {
	name       string
	label      string
	prefix     string
	capability costfluent.Capability
	get        func(c *costfluent.Client, ctx context.Context, workspaceID, id string) (*costfluent.ObjectAccess, error)
	set        func(c *costfluent.Client, ctx context.Context, workspaceID, id string, input *costfluent.SetObjectAccessInput) (*costfluent.ObjectAccess, error)
}

// The prefix of each principal that carries an ID.
var principalPrefixes = map[costfluent.ObjectGrantPrincipalType]string{
	costfluent.ObjectGrantPrincipalUser: "usr_",
	costfluent.ObjectGrantPrincipalTeam: "team_",
}

type ObjectAccessResource struct {
	managed
	kind objectKind
}

type ObjectAccessResourceModel struct {
	ID          types.String `tfsdk:"id"`
	WorkspaceID types.String `tfsdk:"workspace_id"`
	ObjectID    types.String `tfsdk:"object_id"`
	Grants      types.Set    `tfsdk:"grants"`
}

type objectGrantModel struct {
	PrincipalType types.String `tfsdk:"principal_type"`
	PrincipalID   types.String `tfsdk:"principal_id"`
	Right         types.String `tfsdk:"right"`
}

var objectGrantAttrTypes = map[string]attr.Type{
	"principal_type": types.StringType,
	"principal_id":   types.StringType,
	"right":          types.StringType,
}

func NewDashboardAccessResource() resource.Resource {
	return newObjectAccessResource(objectKind{"dashboard_access", "dashboard", "dsh_", costfluent.CapabilityUpdateDashboard,
		(*costfluent.Client).GetDashboardAccess, (*costfluent.Client).SetDashboardAccess})
}

func NewCostReportAccessResource() resource.Resource {
	return newObjectAccessResource(objectKind{"cost_report_access", "cost report", "crp_", costfluent.CapabilityUpdateCostReport,
		(*costfluent.Client).GetCostReportAccess, (*costfluent.Client).SetCostReportAccess})
}

func NewCostAlertAccessResource() resource.Resource {
	return newObjectAccessResource(objectKind{"cost_alert_access", "cost alert", "alrt_", costfluent.CapabilityManageAlerts,
		(*costfluent.Client).GetCostAlertAccess, (*costfluent.Client).SetCostAlertAccess})
}

func newObjectAccessResource(kind objectKind) resource.Resource {
	every := []costfluent.Capability{kind.capability}
	return &ObjectAccessResource{
		managed: managed{name: kind.name, needs: Needs{Create: every, Read: every, Update: every, Delete: every}},
		kind:    kind,
	}
}

func (r *ObjectAccessResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	rights := make([]string, 0, len(costfluent.ObjectRights()))
	for _, right := range costfluent.ObjectRights() {
		rights = append(rights, string(right))
	}
	principals := make([]string, 0, len(costfluent.ObjectGrantPrincipalTypes()))
	for _, principal := range costfluent.ObjectGrantPrincipalTypes() {
		principals = append(principals, string(principal))
	}

	label := r.kind.label
	resp.Schema = schema.Schema{
		Description: fmt.Sprintf("Restricts one %s to the members, teams or organization its grants name. While the "+
			"resource exists the %s is reached only by those grants, at their right, and by the organization's Owners "+
			"and service tokens; workspace access still bounds every grant. Destroying it lifts the "+
			"restriction, so everyone the workspace reaches reaches the %s again. ", label, label, label) +
			r.needs.sentence() + fmt.Sprintf(" A member's token also needs Can manage on the %s, and the API keeps that "+
			"member at Can manage, so its grants must name them at canManage.", label),
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: fmt.Sprintf("The %s's ID.", label),
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"workspace_id": schema.StringAttribute{
				Optional: true,
				Computed: true,
				Description: fmt.Sprintf("Workspace ID of the %s. When omitted, the provider's default workspace at "+
					"creation is recorded and kept.", label),
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
					stringplanmodifier.RequiresReplace(),
				},
				Validators: []validator.String{
					validators.TokenPrefix("wsp_"),
				},
			},
			"object_id": schema.StringAttribute{
				Required:    true,
				Description: fmt.Sprintf("ID of the %s to restrict.", label),
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
				Validators: []validator.String{
					validators.TokenPrefix(r.kind.prefix),
				},
			},
			"grants": schema.SetNestedAttribute{
				Required: true,
				Description: "Who reaches the object beyond the organization's Owners and service tokens. An empty set " +
					"leaves it to them alone.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"principal_type": schema.StringAttribute{
							Required:    true,
							Description: "One of user, team or organization.",
							Validators: []validator.String{
								stringvalidator.OneOf(principals...),
							},
						},
						"principal_id": schema.StringAttribute{
							Optional:    true,
							Description: "The member's user ID (`usr_`) or the team's ID (`team_`); none for organization.",
						},
						"right": schema.StringAttribute{
							Required: true,
							Description: "One of canView, canEdit or canManage; each includes the ones before it. Can manage " +
								"also lets the principal change the object's access.",
							Validators: []validator.String{
								stringvalidator.OneOf(rights...),
							},
						},
					},
				},
			},
		},
	}
}

// ValidateConfig refuses a grant whose principal ID does not fit its type, which the API would
// refuse only at apply.
func (r *ObjectAccessResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var config ObjectAccessResourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if config.Grants.IsUnknown() || config.Grants.IsNull() {
		return
	}
	var grants []objectGrantModel
	resp.Diagnostics.Append(config.Grants.ElementsAs(ctx, &grants, false)...)
	for _, grant := range grants {
		if grant.PrincipalType.IsUnknown() || grant.PrincipalID.IsUnknown() {
			continue
		}
		principal := costfluent.ObjectGrantPrincipalType(grant.PrincipalType.ValueString())
		prefix, needsID := principalPrefixes[principal]
		switch {
		case principal == costfluent.ObjectGrantPrincipalOrganization && !grant.PrincipalID.IsNull():
			resp.Diagnostics.AddAttributeError(path.Root("grants"), "Principal ID on an organization grant",
				"A grant to the organization names no principal_id.")
		case needsID && grant.PrincipalID.IsNull():
			resp.Diagnostics.AddAttributeError(path.Root("grants"), "Missing principal ID",
				fmt.Sprintf("A %s grant names the %s's ID in principal_id.", principal, principal))
		case needsID && !strings.HasPrefix(grant.PrincipalID.ValueString(), prefix):
			resp.Diagnostics.AddAttributeError(path.Root("grants"), "Principal ID of another type",
				fmt.Sprintf("A %s's ID starts with %q; got %q.", principal, prefix, grant.PrincipalID.ValueString()))
		}
	}
}

func (r *ObjectAccessResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan ObjectAccessResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	plan.WorkspaceID = resolvedWorkspace(r.client, plan.WorkspaceID)

	if err := r.restrict(ctx, &plan); err != nil {
		var kept *actorKeptError
		if errors.As(err, &kept) {
			// The restriction is applied: recorded as the API stored it, it is tainted and replaced once
			// the config names the member, and destroying it lifts the restriction.
			plan.ID = plan.ObjectID
			resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
		}
		apidiag.AddError(&resp.Diagnostics, "Failed to restrict the "+r.kind.label, err)
		return
	}
	plan.ID = plan.ObjectID
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *ObjectAccessResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state ObjectAccessResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	state.WorkspaceID = resolvedWorkspace(r.client, state.WorkspaceID)

	access, err := r.kind.get(r.client, ctx, state.WorkspaceID.ValueString(), state.ObjectID.ValueString())
	// A deleted object takes its restriction with it, and one lifted outside Terraform is a
	// restriction gone, which the next apply puts back.
	if costfluent.IsNotFound(err) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		apidiag.AddError(&resp.Diagnostics, "Failed to read the "+r.kind.label+"'s access", err)
		return
	}
	if !access.Restricted {
		resp.State.RemoveResource(ctx)
		return
	}

	grants, diags := grantsValue(access.Grants)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	state.Grants = grants
	state.ID = state.ObjectID
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

func (r *ObjectAccessResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state ObjectAccessResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	plan.WorkspaceID = state.WorkspaceID

	if err := r.restrict(ctx, &plan); err != nil {
		apidiag.AddError(&resp.Diagnostics, "Failed to set the "+r.kind.label+"'s grants", err)
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

// Delete lifts the restriction. An object already gone has none to lift.
func (r *ObjectAccessResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state ObjectAccessResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	_, err := r.kind.set(r.client, ctx, state.WorkspaceID.ValueString(), state.ObjectID.ValueString(),
		&costfluent.SetObjectAccessInput{Restricted: false})
	if costfluent.IsNotFound(err) {
		return
	}
	if err != nil {
		apidiag.AddError(&resp.Diagnostics, "Failed to lift the "+r.kind.label+"'s restriction", err)
	}
}

// ImportState takes the object's ID, or "<workspace ID>:<object ID>" for an object outside the
// provider's default workspace.
func (r *ObjectAccessResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	workspace, id, scoped := strings.Cut(req.ID, ":")
	if !scoped {
		workspace, id = "", req.ID
	}
	if id == "" || (scoped && workspace == "") || strings.Contains(id, ":") {
		resp.Diagnostics.AddError("Invalid import ID", fmt.Sprintf(
			"expected \"<%s ID>\" or \"<workspace ID>:<%s ID>\", got %q", r.kind.label, r.kind.label, req.ID))
		return
	}
	if workspace != "" {
		resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("workspace_id"), workspace)...)
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), id)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("object_id"), id)...)
}

// restrict replaces the object's grants with the plan's and records them as the API stored them.
func (r *ObjectAccessResource) restrict(ctx context.Context, plan *ObjectAccessResourceModel) error {
	var grants []objectGrantModel
	if diags := plan.Grants.ElementsAs(ctx, &grants, false); diags.HasError() {
		return fmt.Errorf("reading the planned grants: %v", diags)
	}
	input := &costfluent.SetObjectAccessInput{Restricted: true, Grants: make([]costfluent.ObjectGrant, 0, len(grants))}
	for _, grant := range grants {
		input.Grants = append(input.Grants, costfluent.ObjectGrant{
			Principal: costfluent.ObjectGrantPrincipal{
				Type: costfluent.ObjectGrantPrincipalType(grant.PrincipalType.ValueString()),
				ID:   grant.PrincipalID.ValueStringPointer(),
			},
			Right: costfluent.ObjectRight(grant.Right.ValueString()),
		})
	}

	stored, err := r.kind.set(r.client, ctx, plan.WorkspaceID.ValueString(), plan.ObjectID.ValueString(), input)
	if err != nil {
		return err
	}
	value, diags := grantsValue(stored.Grants)
	if diags.HasError() {
		return fmt.Errorf("recording the stored grants: %v", diags)
	}
	plan.Grants = value
	if actor := keptActor(input.Grants, stored.Grants); actor != "" {
		return &actorKeptError{label: r.kind.label, user: actor}
	}
	return nil
}

// actorKeptError is the API keeping the member a token acts for at canManage on an object it
// restricts, which the config did not name at that right.
type actorKeptError struct {
	label, user string
}

func (e *actorKeptError) Error() string {
	return fmt.Sprintf("The token applying this acts for user %s, and the API keeps whoever restricts a %s able to "+
		"manage it. Add this grant and apply again: { principal_type = \"user\", principal_id = \"%s\", right = \"canManage\" }.",
		e.user, e.label, e.user)
}

// keptActor is the user the API stored at canManage although the grants sent did not name them at
// that right; empty when the API stored what was sent.
func keptActor(sent, stored []costfluent.ObjectGrant) string {
	named := map[string]bool{}
	for _, grant := range sent {
		if grant.Principal.Type == costfluent.ObjectGrantPrincipalUser && grant.Principal.ID != nil && grant.Right == costfluent.ObjectRightCanManage {
			named[*grant.Principal.ID] = true
		}
	}
	for _, grant := range stored {
		if grant.Principal.Type == costfluent.ObjectGrantPrincipalUser && grant.Principal.ID != nil &&
			grant.Right == costfluent.ObjectRightCanManage && !named[*grant.Principal.ID] {
			return *grant.Principal.ID
		}
	}
	return ""
}

// grantsValue is the API's grants as the resource's set.
func grantsValue(grants []costfluent.ObjectGrant) (types.Set, diag.Diagnostics) {
	elements := make([]attr.Value, 0, len(grants))
	var diags diag.Diagnostics
	for _, grant := range grants {
		element, d := types.ObjectValue(objectGrantAttrTypes, map[string]attr.Value{
			"principal_type": types.StringValue(string(grant.Principal.Type)),
			"principal_id":   types.StringPointerValue(grant.Principal.ID),
			"right":          types.StringValue(string(grant.Right)),
		})
		diags.Append(d...)
		elements = append(elements, element)
	}
	set, d := types.SetValue(types.ObjectType{AttrTypes: objectGrantAttrTypes}, elements)
	diags.Append(d...)
	return set, diags
}
