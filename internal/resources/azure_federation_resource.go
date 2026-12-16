package resources

import (
	"context"

	"github.com/costfluent/terraform-provider-costfluent/internal/apidiag"
	"github.com/costfluent/terraform-provider-costfluent/internal/costfluent"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var (
	_ resource.Resource               = &AzureFederationResource{}
	_ resource.ResourceWithConfigure  = &AzureFederationResource{}
	_ resource.ResourceWithModifyPlan = &AzureFederationResource{}
)

// AzureFederationResource is what a Microsoft Entra app registration's federated credential trusts
// so an Azure connection signs in without a client secret. It belongs to the organization, not to
// this configuration: creating or refreshing it provisions or reads it, and destroying it only
// forgets it.
type AzureFederationResource struct {
	managed
}

type AzureFederationResourceModel struct {
	ID       types.String `tfsdk:"id"`
	Issuer   types.String `tfsdk:"issuer"`
	Subject  types.String `tfsdk:"subject"`
	Audience types.String `tfsdk:"audience"`
}

func NewAzureFederationResource() resource.Resource {
	return &AzureFederationResource{managed{name: "azure_federation", needs: Needs{
		Organization: true,
		Create:       []costfluent.Capability{costfluent.CapabilityManageProviders},
		Read:         []costfluent.Capability{costfluent.CapabilityManageProviders},
	}}}
}

func (r *AzureFederationResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	computed := func(description string) schema.StringAttribute {
		return schema.StringAttribute{
			Computed:      true,
			Description:   description,
			PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
		}
	}

	resp.Schema = schema.Schema{
		Description: "The values a federated credential on your Microsoft Entra app registration names so an Azure " +
			"`costfluent_provider` signs in without a client secret. Add the credential with these values, then " +
			"connect the tenant and app with `authentication = \"federated\"` in its credentials. The identity " +
			"behind them is created on first use and belongs to the organization: destroying this resource " +
			"only removes it from state. Every refresh provisions it, so a subject that changed because " +
			"Costfluent recreated the identity shows in the next plan. " +
			r.needs.sentence(),
		Attributes: map[string]schema.Attribute{
			"id":       computed("The subject."),
			"issuer":   computed("The issuer the federated credential trusts."),
			"subject":  computed("The subject identifier the federated credential names, unique to your organization."),
			"audience": computed("The audience the federated credential names."),
		},
	}
}

func (r *AzureFederationResource) Create(ctx context.Context, _ resource.CreateRequest, resp *resource.CreateResponse) {
	state, ok := r.provision(ctx, &resp.Diagnostics)
	if !ok {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

// Read provisions again rather than keeping state: Costfluent may recreate the identity behind the
// values, which gives it a new subject, and the app registration's credential must follow it or
// the connection's sign-in is refused.
func (r *AzureFederationResource) Read(ctx context.Context, _ resource.ReadRequest, resp *resource.ReadResponse) {
	state, ok := r.provision(ctx, &resp.Diagnostics)
	if !ok {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

func (r *AzureFederationResource) provision(ctx context.Context, diags *diag.Diagnostics) (AzureFederationResourceModel, bool) {
	federation, err := r.client.ProvisionAzureFederation(ctx)
	if err != nil {
		apidiag.AddError(diags, "Failed to provision the Azure federation", err)
		return AzureFederationResourceModel{}, false
	}

	return AzureFederationResourceModel{
		ID:       types.StringValue(federation.Subject),
		Issuer:   types.StringValue(federation.Issuer),
		Subject:  types.StringValue(federation.Subject),
		Audience: types.StringValue(federation.Audience),
	}, true
}

// Update has nothing to change: the resource has no arguments.
func (r *AzureFederationResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var state AzureFederationResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

func (r *AzureFederationResource) Delete(_ context.Context, _ resource.DeleteRequest, resp *resource.DeleteResponse) {
	resp.Diagnostics.AddWarning(
		"Azure federation kept",
		"The identity belongs to your Costfluent organization and is not deleted. Remove the federated "+
			"credential from your app registration to revoke Costfluent's access.",
	)
}
