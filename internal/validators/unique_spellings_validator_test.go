package validators

import (
	"context"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var valueMapEntryType = types.ObjectType{AttrTypes: map[string]attr.Type{
	"spellings": types.ListType{ElemType: types.StringType},
	"value":     types.StringType,
}}

func spellingList(spellings ...string) types.List {
	elements := make([]attr.Value, 0, len(spellings))
	for _, s := range spellings {
		elements = append(elements, types.StringValue(s))
	}
	return types.ListValueMust(types.StringType, elements)
}

func valueMapEntry(spellings types.List) attr.Value {
	return types.ObjectValueMust(valueMapEntryType.AttrTypes, map[string]attr.Value{
		"spellings": spellings,
		"value":     types.StringValue("production"),
	})
}

func valueMap(entries ...attr.Value) types.List {
	return types.ListValueMust(valueMapEntryType, entries)
}

func TestUniqueSpellings(t *testing.T) {
	for name, tc := range map[string]struct {
		value  types.List
		detail string
	}{
		"distinct in one entry":    {value: valueMap(valueMapEntry(spellingList("Prod", "prd")))},
		"distinct across entries":  {value: valueMap(valueMapEntry(spellingList("prod")), valueMapEntry(spellingList("Stage")))},
		"empty":                    {value: valueMap()},
		"null is left to the rest": {value: types.ListNull(valueMapEntryType)},
		"unknown until apply":      {value: types.ListUnknown(valueMapEntryType)},
		"an unknown entry":         {value: valueMap(valueMapEntry(spellingList("prod")), types.ObjectUnknown(valueMapEntryType.AttrTypes))},
		"unknown spellings":        {value: valueMap(valueMapEntry(spellingList("prod")), valueMapEntry(types.ListUnknown(types.StringType)))},
		"an unknown spelling": {value: valueMap(valueMapEntry(spellingList("prod")),
			valueMapEntry(types.ListValueMust(types.StringType, []attr.Value{types.StringUnknown(), types.StringValue("PROD")})))},
		"null spellings are left to Required": {value: valueMap(valueMapEntry(types.ListNull(types.StringType)))},
		"a null spelling":                     {value: valueMap(valueMapEntry(types.ListValueMust(types.StringType, []attr.Value{types.StringNull(), types.StringNull()})))},
		"case only, one entry":                {value: valueMap(valueMapEntry(spellingList("Prod", "prod"))), detail: `"Prod" and "prod"`},
		"case only, two entries": {
			value:  valueMap(valueMapEntry(spellingList("prd", "PROD")), valueMapEntry(spellingList("Prod"))),
			detail: `"PROD" and "Prod"`,
		},
		"the same spelling twice": {value: valueMap(valueMapEntry(spellingList("prod", "prod"))), detail: `"prod" and "prod"`},
		"the same spelling in two entries": {
			value:  valueMap(valueMapEntry(spellingList("prod")), valueMapEntry(spellingList("prod"))),
			detail: `"prod" and "prod"`,
		},
		"non-ASCII letters": {value: valueMap(valueMapEntry(spellingList("Größe")), valueMapEntry(spellingList("GRÖßE"))), detail: `"Größe" and "GRÖßE"`},
	} {
		t.Run(name, func(t *testing.T) {
			resp := &validator.ListResponse{}
			UniqueSpellings("spellings").ValidateList(context.Background(), validator.ListRequest{
				Path:        path.Root("value_map"),
				ConfigValue: tc.value,
			}, resp)

			if tc.detail == "" {
				if resp.Diagnostics.HasError() {
					t.Fatalf("unexpected error: %v", resp.Diagnostics)
				}
				return
			}
			if !resp.Diagnostics.HasError() {
				t.Fatal("expected an error")
			}
			diag := resp.Diagnostics.Errors()[0]
			if diag.Summary() != "Duplicate spelling" || !strings.Contains(diag.Detail(), tc.detail) ||
				!strings.Contains(diag.Detail(), "compare without case") {
				t.Fatalf("diagnostic = %q: %q", diag.Summary(), diag.Detail())
			}
		})
	}
}

func TestUniqueSpellingsRefusesElementsWithoutTheAttribute(t *testing.T) {
	other := types.ObjectType{AttrTypes: map[string]attr.Type{"name": types.StringType}}
	notAList := types.ObjectType{AttrTypes: map[string]attr.Type{"spellings": types.StringType}}
	for name, list := range map[string]types.List{
		"object without it": types.ListValueMust(other, []attr.Value{
			types.ObjectValueMust(other.AttrTypes, map[string]attr.Value{"name": types.StringValue("a")}),
		}),
		"spellings not a list": types.ListValueMust(notAList, []attr.Value{
			types.ObjectValueMust(notAList.AttrTypes, map[string]attr.Value{"spellings": types.StringValue("a")}),
		}),
		"not an object": types.ListValueMust(types.StringType, []attr.Value{types.StringValue("a")}),
	} {
		t.Run(name, func(t *testing.T) {
			resp := &validator.ListResponse{}
			UniqueSpellings("spellings").ValidateList(context.Background(), validator.ListRequest{
				Path:        path.Root("value_map"),
				ConfigValue: list,
			}, resp)

			if !resp.Diagnostics.HasError() || resp.Diagnostics.Errors()[0].Summary() != "Invalid list element" {
				t.Fatalf("diagnostics = %v", resp.Diagnostics)
			}
		})
	}
}

func TestUniqueSpellingsDescribesTheRule(t *testing.T) {
	v := UniqueSpellings("spellings")
	if got := v.Description(context.Background()); !strings.Contains(got, "each spelling once") {
		t.Fatalf("Description = %q", got)
	}
	if v.MarkdownDescription(context.Background()) != v.Description(context.Background()) {
		t.Fatal("MarkdownDescription differs from Description")
	}
}
