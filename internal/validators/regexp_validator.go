package validators

import (
	"context"
	"regexp"

	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
)

type regexpValidator struct{}

// Regexp requires a string Go's regexp compiles: RE2 syntax, the dialect the API's store reads. A
// first check only, so a mistake shows at plan; the API compiles each expression again on save.
func Regexp() validator.String {
	return regexpValidator{}
}

func (regexpValidator) Description(context.Context) string {
	return "must be a regular expression in RE2 syntax"
}

func (v regexpValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (v regexpValidator) ValidateString(ctx context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	if _, err := regexp.Compile(req.ConfigValue.ValueString()); err != nil {
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid regular expression",
			"Attribute "+req.Path.String()+" "+v.Description(ctx)+", which has no lookarounds or backreferences: "+err.Error())
	}
}
