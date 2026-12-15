package bulk

import (
	"context"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/entitleio/terraform-provider-entitle/internal/client"
	"github.com/entitleio/terraform-provider-entitle/internal/provider/utils"
)

// NewExecutorFromProviderData builds an Executor from the value passed to a
// resource's Configure method. It returns (nil, nil) when providerData is nil
// (the provider is not configured yet).
func NewExecutorFromProviderData(providerData any) (*Executor, *client.ClientWithResponses, error) {
	if providerData == nil {
		return nil, nil, nil
	}

	c, ok := utils.ClientFromProviderData(providerData)
	if !ok {
		return nil, nil, fmt.Errorf("expected *utils.ProviderData, got: %T. Please report this issue to the provider developers", providerData)
	}

	return NewExecutor(c, utils.BulkConfigFromProviderData(providerData)), c, nil
}

// ResourcesUpdate returns a SubmitFunc that applies update to each chunk via
// PATCH /public/v1/resources/bulk.
func ResourcesUpdate(c *client.ClientWithResponses, update client.IntegrationResourcesBulkUpdateFieldsSchema) SubmitFunc {
	return func(ctx context.Context, ids []string) (Submitted, error) {
		uuids, err := ParseIDs(ids)
		if err != nil {
			return Submitted{}, err
		}
		resp, err := c.ResourcesBulkUpdateWithResponse(ctx, client.IntegrationResourcesBulkUpdateBodySchema{
			Ids:    uuids,
			Update: update,
		})
		if err != nil {
			return Submitted{}, err
		}

		out := Submitted{StatusCode: resp.StatusCode(), Body: resp.Body}
		if resp.JSON202 != nil {
			out.HasJob, out.JobID, out.Count = true, resp.JSON202.Result.JobId, resp.JSON202.Result.Count
		}
		return out, nil
	}
}

// IntegrationsUpdate returns a SubmitFunc that applies update to each chunk via
// PATCH /public/v1/integrations/bulk.
func IntegrationsUpdate(c *client.ClientWithResponses, update client.IntegrationsBulkUpdateFieldsSchema) SubmitFunc {
	return func(ctx context.Context, ids []string) (Submitted, error) {
		uuids, err := ParseIDs(ids)
		if err != nil {
			return Submitted{}, err
		}
		resp, err := c.IntegrationsBulkUpdateWithResponse(ctx, client.IntegrationsBulkUpdateBodySchema{
			Ids:    uuids,
			Update: update,
		})
		if err != nil {
			return Submitted{}, err
		}

		out := Submitted{StatusCode: resp.StatusCode(), Body: resp.Body}
		if resp.JSON202 != nil {
			out.HasJob, out.JobID, out.Count = true, resp.JSON202.Result.JobId, resp.JSON202.Result.Count
		}
		return out, nil
	}
}

// RolesUpdate returns a SubmitFunc that applies update to each chunk via
// PATCH /public/v1/roles/bulk.
func RolesUpdate(c *client.ClientWithResponses, update client.IntegrationResourceRolesBulkUpdateFieldsSchema) SubmitFunc {
	return func(ctx context.Context, ids []string) (Submitted, error) {
		uuids, err := ParseIDs(ids)
		if err != nil {
			return Submitted{}, err
		}
		resp, err := c.RolesBulkUpdateWithResponse(ctx, client.IntegrationResourceRolesBulkUpdateBodySchema{
			Ids:    uuids,
			Update: update,
		})
		if err != nil {
			return Submitted{}, err
		}

		out := Submitted{StatusCode: resp.StatusCode(), Body: resp.Body}
		if resp.JSON202 != nil {
			out.HasJob, out.JobID, out.Count = true, resp.JSON202.Result.JobId, resp.JSON202.Result.Count
		}
		return out, nil
	}
}

// ParseIDs converts entity IDs (validated as UUIDs in the schemas) into the
// UUIDs the generated bulk bodies take.
func ParseIDs(ids []string) ([]openapi_types.UUID, error) {
	out := make([]openapi_types.UUID, len(ids))
	for i, id := range ids {
		u, err := uuid.Parse(id)
		if err != nil {
			return nil, fmt.Errorf("invalid id %q: %w", id, err)
		}
		out[i] = u
	}
	return out, nil
}

// StringSet converts a known types.Set of strings into a slice. Null/unknown sets yield nil.
func StringSet(ctx context.Context, set types.Set) ([]string, diag.Diagnostics) {
	if set.IsNull() || set.IsUnknown() {
		return nil, nil
	}

	var out []string
	diags := set.ElementsAs(ctx, &out, false)
	return out, diags
}

// ToStringSet converts a slice into a types.Set of strings (empty, not null, for no items).
func ToStringSet(ctx context.Context, items []string) (types.Set, diag.Diagnostics) {
	if items == nil {
		items = []string{}
	}
	return types.SetValueFrom(ctx, types.StringType, items)
}

// AttrSkipMissingIDs is the name of the skip_missing_ids attribute of bulk resources.
const AttrSkipMissingIDs = "skip_missing_ids"

// SkipMissingIDsAttribute is the skip_missing_ids attribute of bulk resources.
// It only affects updates: removing what the resource added always skips
// entities that no longer exist. Null means false.
func SkipMissingIDsAttribute(entities string) schema.BoolAttribute {
	description := fmt.Sprintf("When `true`, %[1]s that no longer exist in Entitle (for example, deleted by a sync between plan and apply), "+
		"and %[1]s the API key is not allowed to edit, are skipped with a warning, and the change is applied to all other %[1]s. "+
		"When `false` (default), the apply fails and names them. "+
		"Removing what this resource added always skips such %[1]s, with a warning for those that could not be edited.", entities)
	return schema.BoolAttribute{
		Optional:            true,
		MarkdownDescription: description,
		Description:         strings.ReplaceAll(description, "`", ""),
	}
}

// AddNotEditableWarning warns about IDs skipped because the API key may not
// edit them (403). Unlike missing IDs, these entities still exist and keep
// their previous values, so every one is reported, including cleanup of
// entities removed from config (a tag or maintainer that could not be removed
// stays in Entitle).
func AddNotEditableWarning(diags *diag.Diagnostics, entities string, notEditable []string) {
	ids := Unique(notEditable)
	if len(ids) == 0 {
		return
	}
	diags.AddWarning(
		fmt.Sprintf("Skipped %d %s that cannot be edited", len(ids), entities),
		fmt.Sprintf("Entitle did not allow this API key to change these %s, so they were skipped and keep their previous "+
			"values (including anything this resource tried to remove); every other change was applied. Check that the "+
			"API key may edit their integrations, or remove them from the configuration: %s", entities, strings.Join(ids, ", ")),
	)
}

// AddResultWarnings adds the warnings for a bulk Result: missing IDs among
// wanted, and every ID that could not be edited.
func AddResultWarnings(diags *diag.Diagnostics, entities string, wanted []string, res Result) {
	AddSkippedWarning(diags, entities, wanted, res.Skipped)
	AddNotEditableWarning(diags, entities, res.NotEditable)
}

// AddSkippedWarning warns about wanted IDs that were skipped because the API
// reported them as not found (they were deleted before apply). IDs skipped
// outside wanted (e.g. cleanup of entities removed from config) are expected
// and not reported. The IDs stay in state, which must match the plan; the next
// refresh forgets them.
func AddSkippedWarning(diags *diag.Diagnostics, entities string, wanted, skipped []string) {
	missing := Intersection(wanted, skipped)
	if len(missing) == 0 {
		return
	}
	diags.AddWarning(
		fmt.Sprintf("Skipped %d %s that no longer exist", len(missing), entities),
		fmt.Sprintf("These %s were not found in Entitle (they were probably deleted after the plan) and were skipped; "+
			"every other change was applied. They are dropped from state on the next refresh; "+
			"remove them from the configuration if they are listed there: %s", entities, strings.Join(missing, ", ")),
	)
}
