package integrations

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/entitleio/terraform-provider-entitle/internal/client"
	"github.com/entitleio/terraform-provider-entitle/internal/provider/utils"
	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"
	"github.com/hashicorp/terraform-plugin-log/tflog"
	"github.com/oapi-codegen/nullable"
)

func CreateIntegration(
	ctx context.Context,
	cli *client.ClientWithResponses,
	base BaseIntegrationResourceModel,
	appName applicationName,
	parsedConnectionJson *map[string]interface{},
) (BaseIntegrationResourceModel, diag.Diagnostics) {
	var diags diag.Diagnostics

	var connectionJson nullable.Nullable[map[string]interface{}] // unset = omitted
	if parsedConnectionJson != nil {
		connectionJson = nullable.NewNullableWithValue(*parsedConnectionJson)
	}

	body, diags := BuildCreateBodyFromPlan(ctx, base, appName, connectionJson)
	if diags.HasError() {
		return BaseIntegrationResourceModel{}, diags
	}

	integrationResp, err := cli.IntegrationsCreateWithResponse(ctx, body)
	if err != nil {
		diags.AddError(
			utils.ErrApiConnection.Error(),
			fmt.Sprintf("Unable to create the integration, got error: %v", err),
		)
		return BaseIntegrationResourceModel{}, diags
	}

	if err = utils.HTTPResponseToError(integrationResp.HTTPResponse.StatusCode, integrationResp.Body); err != nil {
		diags.AddError(
			utils.ErrApiResponse.Error(),
			fmt.Sprintf(
				"Failed to create the Integration, %s, status code: %d, %s",
				string(integrationResp.Body),
				integrationResp.HTTPResponse.StatusCode,
				err.Error(),
			),
		)
		return BaseIntegrationResourceModel{}, diags
	}

	agentTokenName := ""
	if base.AgentToken != nil {
		agentTokenName = base.AgentToken.Name.ValueString()
	}

	result, _, rDiags := ConvertBaseIntegrationResultToBaseModel(ctx, &integrationResp.JSON200.Result, agentTokenName)
	diags.Append(rDiags...)
	if diags.HasError() {
		return BaseIntegrationResourceModel{}, diags
	}

	tflog.Trace(ctx, "Created a entitle integration resource")
	return result, diags
}

func UpdateIntegration(
	ctx context.Context,
	cli *client.ClientWithResponses,
	base BaseIntegrationResourceModel,
	appName applicationName,
	parsedConnectionJson *map[string]interface{},
	resp *resource.UpdateResponse,
) *BaseIntegrationResourceModel {
	uid, err := uuid.Parse(base.ID.String())
	if err != nil {
		resp.Diagnostics.AddError(
			"Client Error",
			fmt.Sprintf("Failed to parse the given id to UUID format, got error: %v", err),
		)
		return nil
	}

	body, bDiags := BuildUpdateBodyFromPlan(ctx, base, appName, parsedConnectionJson)
	resp.Diagnostics.Append(bDiags...)
	if resp.Diagnostics.HasError() {
		return nil
	}

	integrationResp, err := cli.IntegrationsUpdateWithResponse(ctx, uid, body)
	if err != nil {
		resp.Diagnostics.AddError(
			utils.ErrApiConnection.Error(),
			fmt.Sprintf("Unable to update the integration by the id (%s), got error: %s", uid.String(), err),
		)
		return nil
	}

	if err = utils.HTTPResponseToError(integrationResp.HTTPResponse.StatusCode, integrationResp.Body); err != nil {
		if errors.Is(err, utils.ErrNotFound) {
			tflog.Debug(ctx, "Resource no longer exists, removing from state")
			resp.State.RemoveResource(ctx)
			return nil
		}

		resp.Diagnostics.AddError(
			utils.ErrApiResponse.Error(),
			fmt.Sprintf(
				"Failed to update the Integration by the id (%s), status code: %d, %s",
				uid.String(),
				integrationResp.HTTPResponse.StatusCode,
				err.Error(),
			),
		)
		return nil
	}

	agentTokenName := ""
	if base.AgentToken != nil {
		agentTokenName = base.AgentToken.Name.ValueString()
	}

	result, _, rDiags := ConvertBaseIntegrationResultToBaseModel(ctx, &integrationResp.JSON200.Result, agentTokenName)
	resp.Diagnostics.Append(rDiags...)
	if resp.Diagnostics.HasError() {
		return nil
	}

	return &result
}

func ReadIntegration(
	ctx context.Context,
	cli *client.ClientWithResponses,
	base BaseIntegrationResourceModel,
	resp *resource.ReadResponse,
) (BaseIntegrationResourceModel, string, bool) {
	uid, err := uuid.Parse(base.ID.String())
	if err != nil {
		resp.Diagnostics.AddError(
			"Client Error",
			fmt.Sprintf("Failed to parse the resource id (%s) to UUID, got error: %s", base.ID.String(), err),
		)
		return BaseIntegrationResourceModel{}, "", false
	}

	integrationResp, err := cli.IntegrationsShowWithResponse(ctx, uid)
	if err != nil {
		resp.Diagnostics.AddError(
			utils.ErrApiConnection.Error(),
			fmt.Sprintf("Unable to get the integration by the id (%s), got error: %s", uid.String(), err),
		)
		return BaseIntegrationResourceModel{}, "", false
	}

	if err = utils.HTTPResponseToError(integrationResp.HTTPResponse.StatusCode, integrationResp.Body); err != nil {
		if errors.Is(err, utils.ErrNotFound) {
			tflog.Debug(ctx, "Resource no longer exists, removing from state")
			resp.State.RemoveResource(ctx)
			return BaseIntegrationResourceModel{}, "", false
		}
		resp.Diagnostics.AddError(
			utils.ErrApiResponse.Error(),
			fmt.Sprintf(
				"Failed to get the Integration by the id (%s), status code: %d, %s",
				uid.String(),
				integrationResp.HTTPResponse.StatusCode,
				err.Error(),
			),
		)
		return BaseIntegrationResourceModel{}, "", false
	}

	agentTokenName := ""
	if base.AgentToken != nil {
		agentTokenName = base.AgentToken.Name.ValueString()
	}

	result, appName, rDiags := ConvertBaseIntegrationResultToBaseModel(ctx, &integrationResp.JSON200.Result, agentTokenName)
	resp.Diagnostics.Append(rDiags...)
	if resp.Diagnostics.HasError() {
		return BaseIntegrationResourceModel{}, "", false
	}

	return result, appName, true
}

func DeleteIntegration(ctx context.Context, cli *client.ClientWithResponses, data BaseIntegrationResourceModel, resp *resource.DeleteResponse) {
	parsedUUID, err := uuid.Parse(data.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError(
			"Client Error",
			fmt.Sprintf("Failed to parse the resource id (%s) to UUID, got error: %v; the integration was NOT deleted", data.ID.String(), err),
		)
		return
	}

	httpResp, err := cli.IntegrationsDestroyWithResponse(ctx, parsedUUID)
	if err != nil {
		resp.Diagnostics.AddError(
			utils.ErrApiConnection.Error(),
			fmt.Sprintf("Unable to delete integrations, id: (%s), got error: %v", data.ID.String(), err),
		)
		return
	}

	err = utils.HTTPResponseToError(httpResp.HTTPResponse.StatusCode, httpResp.Body, utils.WithIgnoreNotFound())
	if err != nil {
		resp.Diagnostics.AddError(
			utils.ErrApiResponse.Error(),
			fmt.Sprintf(
				"Failed to delete the Integration by the id (%s), status code: %d, %s",
				data.ID.String(),
				httpResp.HTTPResponse.StatusCode,
				err.Error(),
			),
		)
		return
	}
}

// BuildUpdateBodyFromPlan constructs the full IntegrationsUpdateBodySchema from the base plan.
func BuildUpdateBodyFromPlan(
	ctx context.Context,
	data BaseIntegrationResourceModel,
	applicationName applicationName,
	parsedConnectionJson *map[string]interface{},
) (client.IntegrationsUpdateBodySchema, diag.Diagnostics) {
	var diags diag.Diagnostics

	if vDiags := ValidateVirtualApplicationConstraints(data, applicationName); vDiags.HasError() {
		diags.Append(vDiags...)
		return client.IntegrationsUpdateBodySchema{}, diags
	}

	var allowedDurations nullable.Nullable[[]client.EnumAllowedDurations]
	aDurations, aDiags := utils.GetEnumAllowedDurationsSliceFromNumberSet(ctx, data.AllowedDurations)
	if aDiags.HasError() {
		diags.Append(aDiags...)
		return client.IntegrationsUpdateBodySchema{}, diags
	}
	if aDurations != nil {
		allowedDurations.Set(aDurations)
	}

	var workflow client.IdParamsSchema
	if data.Workflow.ID.ValueString() != "" {
		id, err := uuid.Parse(data.Workflow.ID.ValueString())
		if err != nil {
			diags.AddError(
				"Client Error",
				fmt.Sprintf("Failed to parse given workflow id to UUID, got error: %v", err),
			)
			return client.IntegrationsUpdateBodySchema{}, diags
		}
		workflow.Id = id
	}

	maintainers, mDiags := BuildUpdateMaintainersFromPlan(ctx, data.Maintainers)
	if mDiags.HasError() {
		diags.Append(mDiags...)
		return client.IntegrationsUpdateBodySchema{}, diags
	}

	prereqs, pDiags := BuildUpdatePrerequisitePermissionsFromPlan(data.PrerequisitePermissions)
	if pDiags.HasError() {
		diags.Append(pDiags...)
		return client.IntegrationsUpdateBodySchema{}, diags
	}

	return client.IntegrationsUpdateBodySchema{
		AllowedDurations:                     allowedDurations,
		AutoAssignRecommendedMaintainers:     utils.BoolPointer(data.AutoAssignRecommendedMaintainers.ValueBool()),
		AutoAssignRecommendedOwners:          utils.BoolPointer(data.AutoAssignRecommendedOwners.ValueBool()),
		ConnectionJson:                       parsedConnectionJson,
		Maintainers:                          &maintainers,
		Name:                                 utils.StringPointer(data.Name.ValueString()),
		NotifyAboutExternalPermissionChanges: utils.BoolPointer(data.NotifyAboutExternalPermissionChanges.ValueBool()),
		Owner:                                &client.UserEntitySchema{Id: data.Owner.Id.ValueString()},
		Workflow:                             &workflow,
		PrerequisitePermissions:              prereqs,
		Requestable:                          data.Requestable.ValueBoolPointer(),
		RequestableByDefault:                 data.RequestableByDefault.ValueBoolPointer(),
	}, diags
}

// BuildCreateBodyFromPlan constructs the full IntegrationCreateBodySchema from the base plan.
// parseConnectionJson is called with connectionJson and the result is set on the returned body,
// so the caller only needs a single call to obtain a ready-to-send body.
func BuildCreateBodyFromPlan(
	ctx context.Context,
	plan BaseIntegrationResourceModel,
	appName applicationName,
	parsedConnectionJson nullable.Nullable[map[string]interface{}],
) (client.IntegrationCreateBodySchema, diag.Diagnostics) {
	var diags diag.Diagnostics

	if vDiags := ValidateVirtualApplicationConstraints(plan, appName); vDiags.HasError() {
		diags.Append(vDiags...)
		return client.IntegrationCreateBodySchema{}, diags
	}

	var allowedDurations nullable.Nullable[[]client.EnumAllowedDurations]
	aDurations, aDiags := utils.GetEnumAllowedDurationsSliceFromNumberSet(ctx, plan.AllowedDurations)
	if aDiags.HasError() {
		diags.Append(aDiags...)
		return client.IntegrationCreateBodySchema{}, diags
	}
	if aDurations != nil {
		allowedDurations.Set(aDurations)
	}

	var agentToken *client.NameSchema
	if plan.AgentToken != nil {
		agentToken = &client.NameSchema{Name: plan.AgentToken.Name.ValueString()}
	}

	maintainers, mDiags := BuildCreateMaintainersFromPlan(ctx, plan.Maintainers)
	if mDiags.HasError() {
		diags.Append(mDiags...)
		return client.IntegrationCreateBodySchema{}, diags
	}

	prereqs, pDiags := BuildCreatePrerequisitePermissionsFromPlan(plan.PrerequisitePermissions)
	if pDiags.HasError() {
		diags.Append(pDiags...)
		return client.IntegrationCreateBodySchema{}, diags
	}

	workflowID, err := uuid.Parse(plan.Workflow.ID.ValueString())
	if err != nil {
		diags.AddError("Client Error", fmt.Sprintf("Failed to parse given workflow id to UUID, got error: %v", err))

		return client.IntegrationCreateBodySchema{}, diags
	}

	return client.IntegrationCreateBodySchema{
		AgentToken:                           agentToken,
		AllowChangingAccountPermissions:      plan.AllowChangingAccountPermissions.ValueBool(),
		AllowCreatingAccounts:                plan.AllowCreatingAccounts.ValueBool(),
		Requestable:                          plan.Requestable.ValueBoolPointer(),
		RequestableByDefault:                 plan.RequestableByDefault.ValueBoolPointer(),
		AllowedDurations:                     allowedDurations,
		Application:                          client.NameSchema{Name: appName.String()},
		AutoAssignRecommendedMaintainers:     plan.AutoAssignRecommendedMaintainers.ValueBool(),
		AutoAssignRecommendedOwners:          plan.AutoAssignRecommendedOwners.ValueBool(),
		ConnectionJson:                       parsedConnectionJson,
		Maintainers:                          &maintainers,
		Name:                                 plan.Name.ValueString(),
		NotifyAboutExternalPermissionChanges: plan.NotifyAboutExternalPermissionChanges.ValueBool(),
		Owner:                                client.UserEntitySchema{Id: utils.TrimPrefixSuffix(plan.Owner.Id.ValueString())},
		Readonly:                             plan.Readonly.ValueBool(),
		Workflow:                             client.IdParamsSchema{Id: workflowID},
		PrerequisitePermissions:              prereqs,
	}, diags
}

// ConvertBaseIntegrationResultToBaseModel converts an API IntegrationResultSchema into a
// BaseIntegrationResourceModel. This is shared across all integration resource types so that
// each resource only needs to handle its own extra fields (e.g. connection_json).
func ConvertBaseIntegrationResultToBaseModel(
	ctx context.Context,
	data *client.IntegrationResultSchema,
	agentTokenName string,
) (BaseIntegrationResourceModel, string, diag.Diagnostics) {
	var diags diag.Diagnostics

	if data == nil {
		diags.AddError("No data", "Failed: the given schema data is nil")
		return BaseIntegrationResourceModel{}, "", diags
	}

	allowedDurationsValues, advDiags := utils.GetNumberSetFromAllowedDurations(data.AllowedDurations)
	if advDiags.HasError() {
		diags.Append(advDiags...)
		return BaseIntegrationResourceModel{}, "", diags
	}

	var resultMaintainers []client.IntegrationResultSchema_Maintainers_Item
	if data.Maintainers != nil {
		resultMaintainers = *data.Maintainers
	}
	maintainers, maintainerDiags := utils.GetMaintainers(ctx, resultMaintainers)
	if maintainerDiags.HasError() {
		diags.Append(maintainerDiags...)
		return BaseIntegrationResourceModel{}, "", diags
	}

	var agentToken *utils.NameModel
	if len(agentTokenName) != 0 {
		agentToken = &utils.NameModel{Name: utils.TrimmedStringValue(agentTokenName)}
	}

	var prerequisitePermissions []utils.PrerequisitePermissionModel
	if data.PrerequisitePermissions != nil {
		for _, pp := range *data.PrerequisitePermissions {
			for _, item := range pp {
				v, err := item.AsPrerequisiteRolePermissionResponseSchema()
				if err != nil {
					diags.AddError(
						"No data",
						fmt.Sprintf("failed to unmarshal the prerequisite permissions data, err: %s", err.Error()),
					)
					return BaseIntegrationResourceModel{}, "", diags
				}

				roleModel, diagsGetRoles := utils.GetRole(ctx, v.Role.Id.String(), v.Role.Name, v.Role.Resource)
				if diagsGetRoles.HasError() {
					diags.Append(diagsGetRoles...)
					return BaseIntegrationResourceModel{}, "", diags
				}

				prerequisitePermissions = append(prerequisitePermissions,
					utils.PrerequisitePermissionModel{
						Default: types.BoolValue(v.Default),
						Role:    roleModel,
					},
				)
			}
		}
	}

	maintainerElementType := types.ObjectType{
		AttrTypes: map[string]attr.Type{
			"type": types.StringType,
			"entity": types.ObjectType{
				AttrTypes: map[string]attr.Type{
					"id":    types.StringType,
					"email": types.StringType,
				},
			},
		},
	}

	maintainerModels := make([]utils.MaintainerModel, 0, len(maintainers))
	for _, m := range maintainers {
		if m != nil {
			maintainerModels = append(maintainerModels, *m)
		}
	}

	var maintainersSet types.Set
	if len(maintainerModels) == 0 {
		maintainersSet = types.SetNull(maintainerElementType)
	} else {
		var setDiags diag.Diagnostics
		maintainersSet, setDiags = types.SetValueFrom(ctx, maintainerElementType, maintainerModels)
		if setDiags.HasError() {
			diags.Append(setDiags...)
			return BaseIntegrationResourceModel{}, "", diags
		}
	}

	// workflow and owner are required objects in the spec, so a null from the
	// API decodes to a zero value: treat the zero ID as none.
	var owner *utils.IdEmailModel
	if data.Owner.Id != uuid.Nil {
		owner = &utils.IdEmailModel{
			Id:    utils.TrimmedStringValue(data.Owner.Id.String()),
			Email: utils.GetNullableEmailStringValue(data.Owner.Email),
		}
	}
	var workflow *utils.IdNameModel
	if data.Workflow.Id != uuid.Nil {
		workflow = &utils.IdNameModel{
			ID:   utils.TrimmedStringValue(data.Workflow.Id.String()),
			Name: utils.TrimmedStringValue(data.Workflow.Name),
		}
	}

	return BaseIntegrationResourceModel{
		ID:                                   utils.TrimmedStringValue(data.Id.String()),
		Name:                                 utils.TrimmedStringValue(data.Name),
		AllowedDurations:                     allowedDurationsValues,
		AllowChangingAccountPermissions:      types.BoolValue(data.AllowChangingAccountPermissions),
		AllowCreatingAccounts:                types.BoolValue(data.AllowCreatingAccounts),
		Readonly:                             types.BoolValue(data.Readonly),
		Requestable:                          types.BoolValue(data.Requestable),
		RequestableByDefault:                 types.BoolValue(data.RequestableByDefault),
		AutoAssignRecommendedMaintainers:     types.BoolValue(data.AutoAssignRecommendedMaintainers),
		AutoAssignRecommendedOwners:          types.BoolValue(data.AutoAssignRecommendedOwners),
		NotifyAboutExternalPermissionChanges: types.BoolValue(data.NotifyAboutExternalPermissionChanges),
		Owner:                                owner,
		AgentToken:                           agentToken,
		Workflow:                             workflow,
		Maintainers:                          maintainersSet,
		PrerequisitePermissions:              prerequisitePermissions,
	}, strings.ToLower(data.Application.Name), diags
}

// ValidateVirtualApplicationConstraints checks that virtual application integrations do not
// have settings that are incompatible with their type. Returns diagnostics with errors if any
// constraint is violated. Call this in Create (virtual apps cannot be created from Terraform
// with connection_json, and several flags must hold specific values).
func ValidateVirtualApplicationConstraints(baseData BaseIntegrationResourceModel, appName applicationName) diag.Diagnostics {
	var diags diag.Diagnostics

	if appName != applicationVirtual {
		return diags
	}

	if baseData.NotifyAboutExternalPermissionChanges.ValueBool() {
		diags.AddError("Client Error", "Virtual integrations cannot set notifyAboutExternalPermissions to true")
	}
	if baseData.AutoAssignRecommendedMaintainers.ValueBool() {
		diags.AddError("Client Error", "Virtual integrations cannot set autoAssignRecommendedResourceMaintainers to true")
	}
	if baseData.AutoAssignRecommendedOwners.ValueBool() {
		diags.AddError("Client Error", "Virtual integrations cannot set autoAssignRecommendedResourceOwner to true")
	}
	if baseData.Readonly.ValueBool() {
		diags.AddError("Client Error", "Virtual integrations cannot set readonly to true")
	}
	if !baseData.Requestable.ValueBool() {
		diags.AddError("Client Error", "Virtual integrations cannot set requestable to false")
	}
	if !baseData.RequestableByDefault.ValueBool() {
		diags.AddError("Client Error", "Virtual integrations cannot set requestableByDefault to false")
	}

	return diags
}

// maintainerItemPtr is the pointer constraint used by buildMaintainersFromPlan. It requires
// that *T exposes the two Merge methods that all generated maintainer union types share.
type maintainerItemPtr[T any] interface {
	*T
	MergeUserMaintainerSchema(client.UserMaintainerSchema) error
	MergeGroupMaintainerSchema(client.GroupMaintainerSchema) error
}

// buildMaintainersFromPlan is the shared generic core for BuildCreateMaintainersFromPlan
// and BuildUpdateMaintainersFromPlan. T is the value type (e.g.
// IntegrationCreateBodySchema_Maintainers_Item); PT is its pointer (*T), which carries
// the Merge methods.
func buildMaintainersFromPlan[T any, PT maintainerItemPtr[T]](ctx context.Context, plan types.Set) ([]T, diag.Diagnostics) {
	var diags diag.Diagnostics
	maintainers := make([]T, 0)

	if plan.IsNull() || plan.IsUnknown() {
		return maintainers, diags
	}

	var planMaintainerModels []utils.MaintainerModel
	if elemDiags := plan.ElementsAs(ctx, &planMaintainerModels, false); elemDiags.HasError() {
		diags.Append(elemDiags...)
		return nil, diags
	}

	for _, maintainer := range planMaintainerModels {
		if maintainer.Type.IsNull() || maintainer.Type.IsUnknown() {
			continue
		}

		if maintainer.Entity.IsNull() {
			diags.AddError("Client Error", "Missing data for entity maintainer")
			return nil, diags
		}

		entityID, ok := extractMaintainerEntityID(&maintainer, &diags)
		if !ok {
			return nil, diags
		}

		var item T
		pt := PT(&item)
		switch maintainer.Type.ValueString() {
		case utils.MaintainerTypeUser:
			if err := pt.MergeUserMaintainerSchema(client.UserMaintainerSchema{
				Type: client.EnumMaintainerTypeUserUser,
				User: client.UserEntitySchema{Id: entityID},
			}); err != nil {
				diags.AddError("Client Error", fmt.Sprintf("Failed to merge user maintainer data, error: %v", err))
				return nil, diags
			}

		case utils.MaintainerTypeGroup:
			if err := pt.MergeGroupMaintainerSchema(client.GroupMaintainerSchema{
				Type:  client.EnumMaintainerTypeGroupGroup,
				Group: client.GroupEntitySchema{Id: entityID},
			}); err != nil {
				diags.AddError("Client Error", "Failed to merge group maintainer")
				return nil, diags
			}

		default:
			diags.AddError("Client Error", "Invalid maintainer type only support user and group")
			return nil, diags
		}

		maintainers = append(maintainers, item)
	}

	return maintainers, diags
}

// BuildCreateMaintainersFromPlan converts plan maintainer models into the API create body items.
func BuildCreateMaintainersFromPlan(
	ctx context.Context,
	plan types.Set,
) ([]client.IntegrationCreateBodySchema_Maintainers_Item, diag.Diagnostics) {
	return buildMaintainersFromPlan[
		client.IntegrationCreateBodySchema_Maintainers_Item,
		*client.IntegrationCreateBodySchema_Maintainers_Item,
	](ctx, plan)
}

// BuildUpdateMaintainersFromPlan converts plan maintainer models into the API update body items.
func BuildUpdateMaintainersFromPlan(
	ctx context.Context,
	plan types.Set,
) ([]client.IntegrationsUpdateBodySchema_Maintainers_Item, diag.Diagnostics) {
	return buildMaintainersFromPlan[
		client.IntegrationsUpdateBodySchema_Maintainers_Item,
		*client.IntegrationsUpdateBodySchema_Maintainers_Item,
	](ctx, plan)
}

// prereqPermItemPtr is the pointer constraint used by buildPrerequisitePermissionsFromPlan.
// It requires that *T exposes MergePrerequisitePermissionCreateBodySchema, which all
// generated prerequisite-permission union types share.
type prereqPermItemPtr[T any] interface {
	*T
	MergePrerequisitePermissionCreateBodySchema(client.PrerequisitePermissionCreateBodySchema) error
}

// buildPrerequisitePermissionsFromPlan is the shared generic core for
// BuildCreatePrerequisitePermissionsFromPlan and BuildUpdatePrerequisitePermissionsFromPlan.
// T is the value type; PT is its pointer (*T), which carries the Merge method.
func buildPrerequisitePermissionsFromPlan[T any, PT prereqPermItemPtr[T]](
	plan []utils.PrerequisitePermissionModel,
) (nullable.Nullable[[][]T], diag.Diagnostics) {
	var diags diag.Diagnostics

	if len(plan) == 0 {
		return nil, diags
	}

	ppData := make([][]T, 0, len(plan))
	for _, pp := range plan {
		if pp.Role.ID.IsNull() || pp.Role.ID.IsUnknown() {
			continue
		}

		var item T
		if err := PT(&item).MergePrerequisitePermissionCreateBodySchema(client.PrerequisitePermissionCreateBodySchema{
			Default: pp.Default.ValueBool(),
			Role: client.PrerequisitePermissionRoleCreateBodySchema{
				Id: utils.TerraformValueToUUID(pp.Role.ID),
			},
		}); err != nil {
			diags.AddError("Client Error", fmt.Sprintf("Failed to merge prerequisite permission data, error: %v", err))
			return nil, diags
		}

		ppData = append(ppData, []T{item})
	}

	return nullable.NewNullableWithValue(ppData), diags
}

// BuildCreatePrerequisitePermissionsFromPlan converts plan prerequisite permissions into API create body items.
// Returns nil if the plan slice is empty.
func BuildCreatePrerequisitePermissionsFromPlan(
	plan []utils.PrerequisitePermissionModel,
) (nullable.Nullable[[][]client.IntegrationCreateBodySchema_PrerequisitePermissions_Item], diag.Diagnostics) {
	return buildPrerequisitePermissionsFromPlan[
		client.IntegrationCreateBodySchema_PrerequisitePermissions_Item,
		*client.IntegrationCreateBodySchema_PrerequisitePermissions_Item,
	](plan)
}

// BuildUpdatePrerequisitePermissionsFromPlan converts plan prerequisite permissions into API update body items.
// Returns nil if the plan slice is empty.
func BuildUpdatePrerequisitePermissionsFromPlan(
	plan []utils.PrerequisitePermissionModel,
) (nullable.Nullable[[][]client.IntegrationsUpdateBodySchema_PrerequisitePermissions_Item], diag.Diagnostics) {
	return buildPrerequisitePermissionsFromPlan[
		client.IntegrationsUpdateBodySchema_PrerequisitePermissions_Item,
		*client.IntegrationsUpdateBodySchema_PrerequisitePermissions_Item,
	](plan)
}

// extractMaintainerEntityID pulls the "id" string out of a MaintainerModel's entity object.
// It adds an error to diags and returns false if the extraction fails.
func extractMaintainerEntityID(maintainer *utils.MaintainerModel, diags *diag.Diagnostics) (string, bool) {
	idAttr := maintainer.Entity.Attributes()["id"]
	strVal, ok := idAttr.(basetypes.StringValue)
	if !ok {
		diags.AddError("Client Error", "Missing data for entity maintainer id")
		return "", false
	}
	return strVal.ValueString(), true
}

// ParseConnectionJson validates and parses a connection_json string into the typed map form
// expected by the API. Returns nil and error diagnostics if the value is not valid JSON.
func ParseConnectionJson(v string) (*map[string]interface{}, diag.Diagnostics) {
	var diags diag.Diagnostics

	if v == "" {
		return nil, diags
	}

	var data map[string]interface{}
	if err := json.Unmarshal([]byte(v), &data); err != nil {
		diags.AddError(
			"Client Error",
			fmt.Sprintf("Failed to parse connection_json as JSON, error: %v", err),
		)
		return nil, diags
	}

	return &data, diags
}

// configureIntegrationResource is the shared Configure implementation for all integration
// resource types. It extracts the *client.ClientWithResponses from the provider data and assigns
// it to the given pointer, or adds an error diagnostic if the type is unexpected.
func configureIntegrationResource(
	providerData any,
	target **client.ClientWithResponses,
	diagsOut *diag.Diagnostics,
) {
	if providerData == nil {
		return
	}

	c, ok := utils.ClientFromProviderData(providerData)
	if !ok {
		diagsOut.AddError(
			"Unexpected Resource Configure Type",
			fmt.Sprintf("Expected *utils.ProviderData, got: %T. Please report this issue to the provider developers.", providerData),
		)
		return
	}

	*target = c
}
