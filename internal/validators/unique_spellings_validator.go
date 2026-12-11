package validators

import (
	"context"
	"fmt"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

type uniqueSpellingsValidator struct {
	attribute string
}

// UniqueSpellings requires the string lists held in attribute, across every object of a list, to
// name each spelling once, compared without case. The API lowercases each spelling and keeps one of
// two that match: within one object it drops the second, so the apply fails as an inconsistent
// result, and across two it refuses the whole list. An unknown spelling leaves the check to the
// apply; a null list is left to its Required.
func UniqueSpellings(attribute string) validator.List {
	return uniqueSpellingsValidator{attribute: attribute}
}

func (v uniqueSpellingsValidator) Description(_ context.Context) string {
	return fmt.Sprintf("must name each spelling once across every %s, compared without case", v.attribute)
}

func (v uniqueSpellingsValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (v uniqueSpellingsValidator) ValidateList(ctx context.Context, req validator.ListRequest, resp *validator.ListResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}

	seen := map[string]string{}
	for _, element := range req.ConfigValue.Elements() {
		object, ok := element.(types.Object)
		if ok && (object.IsNull() || object.IsUnknown()) {
			return
		}
		var spellings types.List
		if ok {
			spellings, ok = object.Attributes()[v.attribute].(types.List)
		}
		if !ok {
			resp.Diagnostics.AddAttributeError(req.Path, "Invalid list element",
				fmt.Sprintf("Expected objects with a list %s, got %s", v.attribute, element.Type(ctx)))
			return
		}
		if spellings.IsUnknown() {
			return
		}
		for _, value := range spellings.Elements() {
			spelling, isString := value.(types.String)
			if !isString || spelling.IsNull() {
				continue
			}
			if spelling.IsUnknown() {
				return
			}
			key := strings.ToLower(spelling.ValueString())
			if first, repeated := seen[key]; repeated {
				resp.Diagnostics.AddAttributeError(req.Path, "Duplicate spelling",
					fmt.Sprintf("List each spelling once across the value map: spellings compare without case, and the "+
						"API stores them lowercased, so %q and %q are one spelling.", first, spelling.ValueString()))
				return
			}
			seen[key] = spelling.ValueString()
		}
	}
}
