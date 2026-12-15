package validators

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

func TestUUIDOrEmail(t *testing.T) {
	for value, wantErr := range map[string]bool{
		"3fa85f64-5717-4562-b3fc-2c963f66afa6": false,
		"3FA85F64-5717-4562-B3FC-2C963F66AFA6": false,
		"alice@example.com":                    false,
		"Alice.Smith+ops@corp.example.io":      false,
		"":                                     true,
		"alice":                                true,
		"EUID-12345":                           true,
		"alice@example":                        true,
	} {
		resp := &validator.StringResponse{}
		UUIDOrEmail{}.ValidateString(context.Background(), validator.StringRequest{
			Path:        path.Root("owner"),
			ConfigValue: types.StringValue(value),
		}, resp)
		if resp.Diagnostics.HasError() != wantErr {
			t.Errorf("%q: error = %v, want %v", value, resp.Diagnostics.HasError(), wantErr)
		}
	}

	// Null and unknown values are not validated.
	for _, v := range []types.String{types.StringNull(), types.StringUnknown()} {
		resp := &validator.StringResponse{}
		UUIDOrEmail{}.ValidateString(context.Background(), validator.StringRequest{Path: path.Root("owner"), ConfigValue: v}, resp)
		if resp.Diagnostics.HasError() {
			t.Errorf("%v: unexpected error %v", v, resp.Diagnostics)
		}
	}
}
