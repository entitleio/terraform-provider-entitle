package validators

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
)

var _ validator.String = UUIDOrEmail{}

// UUIDOrEmail accepts a UUID or an email address. Use it for user and group
// references that are compared with what the API returns (ID and email) on
// refresh: the API accepts other identifiers too (e.g. an EUID), but those
// cannot be matched against the response, so the plan would show a change on
// every run.
type UUIDOrEmail struct{}

// Description satisfies the validator.String interface.
func (UUIDOrEmail) Description(context.Context) string {
	return "value must be a UUID or an email address"
}

// MarkdownDescription satisfies the validator.String interface.
func (v UUIDOrEmail) MarkdownDescription(ctx context.Context) string { return v.Description(ctx) }

// ValidateString satisfies the validator.String interface.
func (UUIDOrEmail) ValidateString(_ context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsUnknown() || req.ConfigValue.IsNull() {
		return
	}

	value := req.ConfigValue.ValueString()
	if _, err := uuid.Parse(value); err == nil {
		return
	}
	if emailRegex.MatchString(value) {
		return
	}

	resp.Diagnostics.AddAttributeError(req.Path, "Invalid User or Group Reference",
		fmt.Sprintf("%q is neither a UUID nor an email address. Other identifiers, such as an EUID, are not supported "+
			"here: they cannot be matched against the API response, so every plan would show a change.", value))
}
