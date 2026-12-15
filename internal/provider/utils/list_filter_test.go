package utils

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// page / per_page fail whenever they are set, so a loop over pages cannot
// silently return the full list once per page.
func TestRemovedAttribute(t *testing.T) {
	for name, tc := range map[string]struct {
		value   types.Int64
		wantErr bool
	}{
		"not set":           {types.Int64Null(), false},
		"set":               {types.Int64Value(2), true},
		"set to 1":          {types.Int64Value(1), true},
		"known after apply": {types.Int64Unknown(), true},
	} {
		t.Run(name, func(t *testing.T) {
			resp := &validator.Int64Response{}
			removedAttribute{}.ValidateInt64(context.Background(), validator.Int64Request{
				Path:        path.Root("filter").AtName("page"),
				ConfigValue: tc.value,
			}, resp)

			if resp.Diagnostics.HasError() != tc.wantErr {
				t.Fatalf("error = %v, want %v: %v", resp.Diagnostics.HasError(), tc.wantErr, resp.Diagnostics)
			}
			if tc.wantErr && resp.Diagnostics.Errors()[0].Summary() != PaginationRemovedSummary {
				t.Fatalf("summary = %q", resp.Diagnostics.Errors()[0].Summary())
			}
		})
	}
}

func TestRemovedPaginationAttributes(t *testing.T) {
	attrs := RemovedPaginationAttributes()
	for _, name := range []string{"page", "per_page"} {
		if _, ok := attrs[name]; !ok {
			t.Errorf("missing attribute %q", name)
		}
	}
}
