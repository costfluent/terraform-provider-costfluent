package validators

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

func TestRegexpTakesRE2SyntaxOnly(t *testing.T) {
	for value, ok := range map[string]bool{
		"^prod-":     true,
		"(?i)-data$": true,
		"(":          false,
		"(?<=a)b":    false,
		`(a)\1`:      false,
		"a{2000}":    false,
	} {
		resp := &validator.StringResponse{}
		Regexp().ValidateString(context.Background(), validator.StringRequest{
			Path: path.Root("pattern"), ConfigValue: types.StringValue(value),
		}, resp)
		if resp.Diagnostics.HasError() == ok {
			t.Errorf("%q: valid = %v, want %v", value, !resp.Diagnostics.HasError(), ok)
		}
	}

	for _, value := range []types.String{types.StringUnknown(), types.StringNull()} {
		resp := &validator.StringResponse{}
		Regexp().ValidateString(context.Background(), validator.StringRequest{ConfigValue: value}, resp)
		if resp.Diagnostics.HasError() {
			t.Errorf("%v: an unknown or absent value is left to the apply", value)
		}
	}
}
