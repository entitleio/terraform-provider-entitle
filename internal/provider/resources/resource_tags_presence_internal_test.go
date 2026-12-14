package resources

import (
	"slices"
	"testing"

	"github.com/oapi-codegen/nullable"

	"github.com/entitleio/terraform-provider-entitle/internal/client"
)

// Tags match exactly and only against custom tags, like the bulk API.
func TestResourceTagsPresence(t *testing.T) {
	custom := []string{"Prod", "pci", " spaced "}
	system := []string{"prod", "sox"}
	res := &client.IntegrationResourceDetailedListItemResponseSchema{
		UserDefinedTags: nullable.NewNullableWithValue(custom),
		Tags:            nullable.NewNullableWithValue(system),
	}

	for name, tc := range map[string]struct {
		wanted []string
		want   []string
	}{
		"exact custom tag":          {[]string{"pci"}, []string{"pci"}},
		"different case":            {[]string{"PCI", "prod"}, nil},
		"system tag does not count": {[]string{"sox"}, nil},
		"surrounding spaces matter": {[]string{"spaced", " spaced "}, []string{" spaced "}},
		"mixed":                     {[]string{"Prod", "prod", "pci", "sox"}, []string{"Prod", "pci"}},
	} {
		t.Run(name, func(t *testing.T) {
			p, err := resourceTagsPresence(res, tc.wanted)
			if err != nil {
				t.Fatal(err)
			}
			if !p.Exists || !slices.Equal(p.Values, tc.want) {
				t.Fatalf("got exists=%v values=%q, want %q", p.Exists, p.Values, tc.want)
			}
		})
	}

	// No custom tags at all: missing or null.
	for _, udt := range []nullable.Nullable[[]string]{nil, nullable.NewNullNullable[[]string]()} {
		res := &client.IntegrationResourceDetailedListItemResponseSchema{UserDefinedTags: udt, Tags: nullable.NewNullableWithValue(system)}
		p, err := resourceTagsPresence(res, []string{"prod"})
		if err != nil || len(p.Values) != 0 {
			t.Fatalf("got %q, %v; want no values", p.Values, err)
		}
	}
}
