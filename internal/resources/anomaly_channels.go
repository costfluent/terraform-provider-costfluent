package resources

import (
	"context"

	"github.com/costfluent/terraform-provider-costfluent/internal/validators"
	"github.com/hashicorp/terraform-plugin-framework-validators/setvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// maxAnomalyChannels is how many channels the API lets one owner name.
const maxAnomalyChannels = 20

// anomalyAppIDsAttribute is the anomaly_app_ids attribute of a segment or a team, whose description
// says whose anomalies the channels receive.
func anomalyAppIDsAttribute(description string) schema.SetAttribute {
	return schema.SetAttribute{
		Optional:    true,
		ElementType: types.StringType,
		Description: description + " At most 20 app IDs. Remove the attribute to clear them.",
		Validators: []validator.Set{
			// An empty set reads back as no channels, an unset attribute, which Terraform would take as
			// an inconsistent result: clearing them is removing the attribute.
			setvalidator.SizeBetween(1, maxAnomalyChannels),
			setvalidator.ValueStringsAre(validators.TokenPrefix("app_")),
		},
	}
}

// anomalyAppIDsSet is the stored channels as the model's set. None reads back as an unset attribute,
// so a configuration without one plans nothing.
func anomalyAppIDsSet(ids []string, configured types.Set) types.Set {
	if len(ids) == 0 && configured.IsNull() {
		return types.SetNull(types.StringType)
	}
	values := make([]attr.Value, 0, len(ids))
	for _, id := range ids {
		values = append(values, types.StringValue(id))
	}
	return types.SetValueMust(types.StringType, values)
}

// plannedAnomalyAppIDs is the channels the plan names; nil when it names none.
func plannedAnomalyAppIDs(ctx context.Context, planned types.Set, diags *diag.Diagnostics) []string {
	if planned.IsNull() || planned.IsUnknown() {
		return nil
	}
	var ids []string
	diags.Append(planned.ElementsAs(ctx, &ids, false)...)
	return ids
}

// changedAnomalyAppIDs is the channels an update sends: the plan's when they differ from the state,
// an empty list when the plan removed them, and nil, which keeps the stored ones, when unchanged.
func changedAnomalyAppIDs(ctx context.Context, planned, stored types.Set, diags *diag.Diagnostics) *[]string {
	if planned.Equal(stored) {
		return nil
	}
	ids := plannedAnomalyAppIDs(ctx, planned, diags)
	if ids == nil {
		ids = []string{}
	}
	return &ids
}
