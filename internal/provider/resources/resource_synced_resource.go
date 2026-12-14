// Package resources provides the implementation of the Entitle Resource Synced resource for Terraform.
// It defines the resource type, its schema, and the CRUD operations for managing synced Resources.
package resources

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/entitleio/terraform-provider-entitle/internal/validators"
	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework-validators/setvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/boolplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/listplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/objectplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/setplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-log/tflog"
	"github.com/oapi-codegen/nullable"

	"github.com/entitleio/terraform-provider-entitle/docs"
	"github.com/entitleio/terraform-provider-entitle/internal/client"
	"github.com/entitleio/terraform-provider-entitle/internal/provider/utils"
)

// Ensure provider defined types fully satisfy framework interfaces.
var _ resource.Resource = &ResourceSyncedResource{}
var _ resource.ResourceWithImportState = &ResourceSyncedResource{}

// NewResourceSyncedResource creates a new instance of the ResourceSyncedResource.
func NewResourceSyncedResource() resource.Resource {
	return &ResourceSyncedResource{}
}

// ResourceSyncedResource defines the resource implementation.
type ResourceSyncedResource struct {
	client *client.ClientWithResponses
}

type createPlan struct {
	ExternalID  types.String       `tfsdk:"external_id"`
	Name        types.String       `tfsdk:"name"`
	Integration *utils.IdNameModel `tfsdk:"integration"`
	// Remaining computed/optional fields accept unknown values via framework types.
	ID                      types.String `tfsdk:"id"`
	AllowedDurations        types.Set    `tfsdk:"allowed_durations"`
	Workflow                types.Object `tfsdk:"workflow"`
	Requestable             types.Bool   `tfsdk:"requestable"`
	Owner                   types.Object `tfsdk:"owner"`
	Maintainers             types.Set    `tfsdk:"maintainers"`
	Tags                    types.Set    `tfsdk:"tags"`
	UserDefinedTags         types.Set    `tfsdk:"user_defined_tags"`
	UserDefinedDescription  types.String `tfsdk:"user_defined_description"`
	PrerequisitePermissions types.List   `tfsdk:"prerequisite_permissions"`
}

// Metadata sets the metadata for the resource.
func (r *ResourceSyncedResource) Metadata(ctx context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_resource_synced"
}

// Schema sets the schema for the resource.
func (r *ResourceSyncedResource) Schema(ctx context.Context, req resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: docs.ResourceSyncedResourceMarkdownDescription,
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Entitle Resource identifier in UUID format",
				Description:         "Entitle Resource identifier in UUID format",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"external_id": schema.StringAttribute{
				Optional:            true,
				Computed:            true,
				Description:         "The external ID of the resource as assigned by the upstream integration.  Used together with integration.id to look up the existing synced resource.",
				MarkdownDescription: "The external ID of the resource as assigned by the upstream integration.  Used together with integration.id to look up the existing synced resource.",
				Validators: []validator.String{
					stringvalidator.LengthBetween(2, 255),
					stringvalidator.ExactlyOneOf(
						path.MatchRoot("external_id"),
						path.MatchRoot("name"),
					),
				},
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
					stringplanmodifier.RequiresReplace(),
				},
			},
			"name": schema.StringAttribute{
				Optional:            true,
				Computed:            true,
				MarkdownDescription: "The display name of the resource. Used together with integration.id to look up the existing synced resource.",
				Description:         "The display name of the resource. Used together with integration.id to look up the existing synced resource.",
				Validators: []validator.String{
					stringvalidator.LengthBetween(2, 255),
					stringvalidator.ExactlyOneOf(
						path.MatchRoot("external_id"),
						path.MatchRoot("name"),
					),
				},
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
					stringplanmodifier.RequiresReplace(),
				},
			},
			"integration": schema.SingleNestedAttribute{
				Attributes: map[string]schema.Attribute{
					"id": schema.StringAttribute{
						Required:            true,
						Description:         "The integration's id. Used together with name to look up the existing synced resource.",
						MarkdownDescription: "The integration's id. Used together with name to look up the existing synced resource.",
						PlanModifiers: []planmodifier.String{
							stringplanmodifier.RequiresReplace(),
						},
					},
					"name": schema.StringAttribute{
						Computed:            true,
						Description:         "The integration's name.",
						MarkdownDescription: "The integration's name.",
					},
				},
				Required:            true,
				Description:         "The integration this resource belongs to. Required to locate the synced resource.",
				MarkdownDescription: "The integration this resource belongs to. Required to locate the synced resource.",
				PlanModifiers: []planmodifier.Object{
					objectplanmodifier.UseStateForUnknown(),
				},
			},
			"allowed_durations": schema.SetAttribute{
				ElementType:         types.NumberType,
				Optional:            true,
				Computed:            true,
				Description:         "As the admin, you can set different durations for the resource, compared to the workflow linked to it.  \nAllowed values:\n  - 1800 - 30min\n  - 3600 - 1 hour\n  - 10800 - 3 hours\n  - 21600 - 6 hours\n  - 43200 - 12 hours\n  - 57600 - 16 hours\n  - 86400 - 24 hours\n  - 259200 - 3 days\n  - 604800 - 7 days\n  - 2628000  - ~30,4 days\n  - 7884000 - 91,25 days\n  - 15768000 - 182,5 days\n  - 31536000 - 365 days\n  - 63072000 - 730 days\n  - -1 - unlimited",
				MarkdownDescription: "As the admin, you can set different durations for the resource, compared to the workflow linked to it.  \nAllowed values:\n  - 1800 - 30min\n  - 3600 - 1 hour\n  - 10800 - 3 hours\n  - 21600 - 6 hours\n  - 43200 - 12 hours\n  - 57600 - 16 hours\n  - 86400 - 24 hours\n  - 259200 - 3 days\n  - 604800 - 7 days\n  - 2628000  - ~30,4 days\n  - 7884000 - 91,25 days\n  - 15768000 - 182,5 days\n  - 31536000 - 365 days\n  - 63072000 - 730 days\n  - -1 - unlimited",
				Validators: []validator.Set{
					setvalidator.SizeAtLeast(1),
					validators.DurationSetValidator(),
				},
				PlanModifiers: []planmodifier.Set{
					setplanmodifier.UseStateForUnknown(),
				},
			},
			"workflow": schema.SingleNestedAttribute{
				Attributes: map[string]schema.Attribute{
					"id": schema.StringAttribute{
						Optional:            true,
						Computed:            true,
						Description:         "The workflow's id.",
						MarkdownDescription: "The workflow's id.",
						PlanModifiers: []planmodifier.String{
							stringplanmodifier.UseStateForUnknown(),
						},
					},
					"name": schema.StringAttribute{
						Computed:            true,
						Description:         "The workflow's name.",
						MarkdownDescription: "The workflow's name.",
					},
				},
				Optional:            true,
				Computed:            true,
				Description:         "The default approval workflow for entitlements for this resource.",
				MarkdownDescription: "The default approval workflow for entitlements for this resource.",
				PlanModifiers: []planmodifier.Object{
					objectplanmodifier.UseStateForUnknown(),
				},
			},
			"requestable": schema.BoolAttribute{
				Optional:            true,
				Computed:            true,
				Description:         "Indicates if the resource is requestable.",
				MarkdownDescription: "Indicates if the resource is requestable.",
				PlanModifiers: []planmodifier.Bool{
					boolplanmodifier.UseStateForUnknown(),
				},
			},
			"owner": schema.SingleNestedAttribute{
				Attributes: map[string]schema.Attribute{
					"id": schema.StringAttribute{
						Optional:            true,
						Computed:            true,
						Description:         "The owner's id.",
						MarkdownDescription: "The owner's id.",
						PlanModifiers: []planmodifier.String{
							stringplanmodifier.UseStateForUnknown(),
						},
					},
					"email": schema.StringAttribute{
						Optional:            true,
						Computed:            true,
						Description:         "The owner's email (lowercase) is used when id was not provided.",
						MarkdownDescription: "The owner's email (lowercase) is used when id was not provided.",
						PlanModifiers: []planmodifier.String{
							stringplanmodifier.UseStateForUnknown(),
						},
					},
				},
				Optional:            true,
				Computed:            true,
				Description:         "The owner of the resource, used for administrative purposes and approval workflows.",
				MarkdownDescription: "The owner of the resource, used for administrative purposes and approval workflows.",
				PlanModifiers: []planmodifier.Object{
					objectplanmodifier.UseStateForUnknown(),
				},
			},
			"maintainers": schema.SetNestedAttribute{
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"type": schema.StringAttribute{
							Optional:            true,
							Computed:            true,
							Description:         "\"user\" or \"group\" (default: \"user\")",
							MarkdownDescription: "\"user\" or \"group\" (default: \"user\")",
							PlanModifiers: []planmodifier.String{
								stringplanmodifier.UseStateForUnknown(),
							},
						},
						"entity": schema.SingleNestedAttribute{
							Attributes: map[string]schema.Attribute{
								"id": schema.StringAttribute{
									Optional:            true,
									Computed:            true,
									Description:         "Maintainer's unique identifier.",
									MarkdownDescription: "Maintainer's unique identifier.",
									PlanModifiers: []planmodifier.String{
										stringplanmodifier.UseStateForUnknown(),
									},
								},
								"email": schema.StringAttribute{
									Computed:            true,
									Description:         "Maintainer's email.",
									MarkdownDescription: "Maintainer's email.",
									PlanModifiers: []planmodifier.String{
										stringplanmodifier.UseStateForUnknown(),
									},
								},
							},
							Optional:            true,
							Computed:            true,
							Description:         "Maintainer's entity.",
							MarkdownDescription: "Maintainer's entity.",
						},
					},
				},
				Optional:            true,
				Computed:            true,
				Description:         "Secondary owners of the resource. Can be users or IDP groups.",
				MarkdownDescription: "Secondary owners of the resource. Can be users or IDP groups.",
				PlanModifiers: []planmodifier.Set{
					setplanmodifier.UseStateForUnknown(),
				},
			},
			"tags": schema.SetAttribute{
				ElementType:         types.StringType,
				Computed:            true,
				Description:         "System-generated searchable tags.",
				MarkdownDescription: "System-generated searchable tags.",
			},
			"user_defined_tags": schema.SetAttribute{
				ElementType:         types.StringType,
				Optional:            true,
				Computed:            true,
				Description:         "User-defined searchable metadata tags.",
				MarkdownDescription: "User-defined searchable metadata tags.",
				Validators: []validator.Set{
					setvalidator.SizeAtLeast(1),
				},
				PlanModifiers: []planmodifier.Set{
					setplanmodifier.UseStateForUnknown(),
				},
			},
			"user_defined_description": schema.StringAttribute{
				Optional: true,
				Computed: true,
				Validators: []validator.String{
					stringvalidator.LengthBetween(2, 50),
				},
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"prerequisite_permissions": schema.ListNestedAttribute{
				Optional:            true,
				Computed:            true,
				Description:         "Users granted any role from this resource through a request will automatically receive the permissions to the roles selected below.",
				MarkdownDescription: "Users granted any role from this resource through a request will automatically receive the permissions to the roles selected below.",
				PlanModifiers: []planmodifier.List{
					listplanmodifier.UseStateForUnknown(),
				},
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"default": schema.BoolAttribute{
							Optional:            true,
							Computed:            true,
							Default:             booldefault.StaticBool(false),
							Description:         "Indicates whether this prerequisite permission should be automatically granted as a default permission. When set to true, users will receive this permission by default when accessing the associated resource (default: false).",
							MarkdownDescription: "Indicates whether this prerequisite permission should be automatically granted as a default permission. When set to true, users will receive this permission by default when accessing the associated resource (default: false).",
							PlanModifiers: []planmodifier.Bool{
								boolplanmodifier.UseStateForUnknown(),
							},
						},
						"role": schema.SingleNestedAttribute{
							Optional: true,
							Computed: true,
							Attributes: map[string]schema.Attribute{
								"id": schema.StringAttribute{
									Optional:            true,
									Computed:            true,
									Description:         "The identifier of the role to be granted.",
									MarkdownDescription: "The identifier of the role to be granted.",
									PlanModifiers: []planmodifier.String{
										stringplanmodifier.UseStateForUnknown(),
									},
								},
								"name": schema.StringAttribute{
									Computed:            true,
									Description:         "The name of the role.",
									MarkdownDescription: "The name of the role.",
								},
								"resource": schema.SingleNestedAttribute{
									Attributes: map[string]schema.Attribute{
										"id": schema.StringAttribute{
											Computed:            true,
											Description:         "The unique identifier of the resource.",
											MarkdownDescription: "The unique identifier of the resource.",
										},
										"name": schema.StringAttribute{
											Computed:            true,
											Description:         "The display name of the resource.",
											MarkdownDescription: "The display name of the resource.",
										},
										"integration": schema.SingleNestedAttribute{
											Attributes: map[string]schema.Attribute{
												"id": schema.StringAttribute{
													Computed:            true,
													Description:         "The identifier of the integration.",
													MarkdownDescription: "The identifier of the integration.",
												},
												"name": schema.StringAttribute{
													Computed:            true,
													Description:         "The display name of the integration.",
													MarkdownDescription: "The display name of the integration.",
												},
												"application": schema.SingleNestedAttribute{
													Attributes: map[string]schema.Attribute{
														"name": schema.StringAttribute{
															Computed:            true,
															Description:         "The name of the connected application.",
															MarkdownDescription: "The name of the connected application.",
														},
													},
													Computed:            true,
													Description:         "The application that the integration is connected to.",
													MarkdownDescription: "The application that the integration is connected to.",
												},
											},
											Computed:            true,
											Description:         "The integration that the resource belongs to.",
											MarkdownDescription: "The integration that the resource belongs to.",
										},
									},
									Computed:            true,
									Description:         "The specific resource associated with the role.",
									MarkdownDescription: "The specific resource associated with the role.",
								},
							},
						},
					},
				},
			},
		},
	}
}

// Configure configures the resource with the provided client.
func (r *ResourceSyncedResource) Configure(ctx context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}

	c, ok := utils.ClientFromProviderData(req.ProviderData)
	if !ok {
		resp.Diagnostics.AddError(
			"Unexpected Resource Configure Type",
			fmt.Sprintf("Expected *client.ClientWithResponses, got: %T. Please report this issue to the provider developers.", req.ProviderData),
		)
		return
	}

	r.client = c
}

// Create handles the "creation" of an entitle_resource_synced resource.
//
// Since synced resources already exist in Entitle (managed by the integration),
// this operation looks up the resource by name + integration.id and imports it into state.
// No resource is created; no DELETE will be sent on destroy.
func (r *ResourceSyncedResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan createPlan
	diags := req.Plan.Get(ctx, &plan)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	integrationID := plan.Integration.ID.ValueString()
	name := plan.Name.ValueStringPointer()
	externalID := plan.ExternalID.ValueStringPointer()

	resourceID, err := r.getResourceID(ctx, integrationID, externalID, name)
	if err != nil {
		resp.Diagnostics.AddError("Resource not found", fmt.Sprintf(
			"Failed to get the Resource by name (%s) or external id (%s) and integration (%s): %s",
			plan.Name.ValueString(), plan.ExternalID.ValueString(), integrationID, err.Error(),
		))
		return
	}

	apiResp, err := r.client.ResourcesShowWithResponse(ctx, *resourceID)
	if err != nil {
		resp.Diagnostics.AddError(
			utils.ErrApiConnection.Error(),
			fmt.Sprintf("Unable to get the resource. If you want to create a new one use entitle_resource. Got error: %v", err),
		)
		return
	}

	err = utils.HTTPResponseToError(apiResp.StatusCode(), apiResp.Body)
	if err != nil {
		resp.Diagnostics.AddError(
			utils.ErrApiResponse.Error(),
			fmt.Sprintf("Failed to get the resource: %s", err.Error()),
		)
		return
	}

	if !utils.IsApplicationWithSyncedResources(apiResp.JSON200.Result.Integration.Application.Name) {
		resp.Diagnostics.AddError(
			utils.ErrApiResponse.Error(),
			"The matched resource belongs to a manual or virtual integration. Use entitle_resource instead.",
		)
		return
	}
	state, diags := convertFullResourceResultResponseSchemaToModel(ctx, &apiResp.JSON200.Result)
	if diags.HasError() {
		resp.Diagnostics.Append(diags...)
		return
	}
	diags = resp.State.Set(ctx, &state)

	r.compareAndUpdate(ctx, plan, apiResp.JSON200.Result, resp)
	if resp.Diagnostics.HasError() {
		return
	}

	resp.Diagnostics.Append(diags...)
}

func (r *ResourceSyncedResource) compareAndUpdate(ctx context.Context, plan createPlan, result client.IntegrationResourceResultSchema, resp *resource.CreateResponse) {
	var updateRequest client.ResourcesUpdateJSONRequestBody
	diff := false

	// Requestable
	if !plan.Requestable.IsNull() && !plan.Requestable.IsUnknown() {
		if plan.Requestable.ValueBool() != result.Requestable {
			diff = true
			updateRequest.Requestable = plan.Requestable.ValueBoolPointer()
		}
	}

	// AllowedDurations
	if !plan.AllowedDurations.IsNull() && !plan.AllowedDurations.IsUnknown() {
		planDurations, diags := utils.ConvertTerraformSetToAllowedDurations(ctx, plan.AllowedDurations)
		if diags.HasError() {
			resp.Diagnostics.Append(diags...)
			return
		}
		if !utils.AllowedDurationsEqual(planDurations, result.AllowedDurations) {
			diff = true
			updateRequest.AllowedDurations = nullable.NewNullableWithValue(planDurations)
		}
	}

	// Workflow
	if !plan.Workflow.IsNull() && !plan.Workflow.IsUnknown() {
		if idAttr, ok := plan.Workflow.Attributes()["id"].(types.String); ok && !idAttr.IsNull() && !idAttr.IsUnknown() {
			planWorkflowID := idAttr.ValueString()
			apiWorkflow, err := result.Workflow.Get() // null: inherited from the integration
			if err != nil || !strings.EqualFold(apiWorkflow.Id.String(), planWorkflowID) {
				diff = true
				wfID, err := uuid.Parse(planWorkflowID)
				if err != nil {
					resp.Diagnostics.AddError("Client Error", fmt.Sprintf("Failed to parse workflow id to UUID: %v", err))
					return
				}
				updateRequest.Workflow = nullable.NewNullableWithValue(client.IdParamsSchema{Id: wfID})
			}
		}
	}

	// Owner
	if !plan.Owner.IsNull() && !plan.Owner.IsUnknown() {
		attrs := plan.Owner.Attributes()
		planOwnerID := ""
		if idAttr, ok := attrs["id"].(types.String); ok && !idAttr.IsNull() && !idAttr.IsUnknown() && idAttr.ValueString() != "" {
			planOwnerID = utils.TrimPrefixSuffix(idAttr.ValueString())
		} else if emailAttr, ok := attrs["email"].(types.String); ok && !emailAttr.IsNull() && !emailAttr.IsUnknown() && emailAttr.ValueString() != "" {
			planOwnerID = utils.TrimPrefixSuffix(emailAttr.ValueString())
		}
		if planOwnerID != "" {
			// The plan names the owner by UUID or email; null in the API means
			// the owner is inherited from the integration (no match).
			matches := false
			if owner, err := result.Owner.Get(); err == nil {
				email, _ := owner.Email.Get()
				matches = strings.EqualFold(owner.Id.String(), planOwnerID) ||
					(email != "" && strings.EqualFold(email, planOwnerID))
			}
			if !matches {
				diff = true
				updateRequest.Owner = nullable.NewNullableWithValue(client.UserEntitySchema{Id: planOwnerID})
			}
		}
	}

	// UserDefinedDescription
	if !plan.UserDefinedDescription.IsNull() && !plan.UserDefinedDescription.IsUnknown() {
		planDesc := plan.UserDefinedDescription.ValueString()
		apiDesc := result.UserDefinedDescription.GetOrEmpty() // null: ""

		if planDesc != apiDesc {
			diff = true
			updateRequest.UserDefinedDescription = &planDesc
		}
	}

	// UserDefinedTags
	if !plan.UserDefinedTags.IsNull() && !plan.UserDefinedTags.IsUnknown() {
		var planTags []string
		for _, tag := range plan.UserDefinedTags.Elements() {
			if sv, ok := tag.(types.String); ok {
				planTags = append(planTags, sv.ValueString())
			}
		}
		apiTags := result.UserDefinedTags.GetOrEmpty() // null: no tags
		if !utils.StringSlicesEqualUnordered(planTags, apiTags) {
			diff = true
			updateRequest.UserDefinedTags = &planTags
		}
	}

	// Maintainers — include if set in plan (opaque union types prevent deep comparison)
	if !plan.Maintainers.IsNull() && !plan.Maintainers.IsUnknown() && len(plan.Maintainers.Elements()) > 0 {
		var maintainerModels []utils.MaintainerModel
		if diags := plan.Maintainers.ElementsAs(ctx, &maintainerModels, false); diags.HasError() {
			resp.Diagnostics.Append(diags...)
			return
		}
		maintainers, buildErr := buildUpdateMaintainers(ctx, maintainerModels)
		if buildErr != nil {
			resp.Diagnostics.AddError("Client Error", buildErr.Error())
			return
		}
		if len(maintainers) > 0 {
			diff = true
			updateRequest.Maintainers = nullable.NewNullableWithValue(maintainers)
		}
	}

	// PrerequisitePermissions — include if set in plan
	if !plan.PrerequisitePermissions.IsNull() && !plan.PrerequisitePermissions.IsUnknown() && len(plan.PrerequisitePermissions.Elements()) > 0 {
		var ppModels []utils.PrerequisitePermissionModel
		if diags := plan.PrerequisitePermissions.ElementsAs(ctx, &ppModels, false); diags.HasError() {
			resp.Diagnostics.Append(diags...)
			return
		}
		ppData := make([][]client.IntegrationResourcesUpdateBodySchema_PrerequisitePermissions_Item, 0, len(ppModels))
		for _, pp := range ppModels {
			if pp.Role == nil || pp.Role.ID.IsNull() || pp.Role.ID.IsUnknown() {
				continue
			}
			item := client.IntegrationResourcesUpdateBodySchema_PrerequisitePermissions_Item{}
			mergeErr := item.MergePrerequisitePermissionCreateBodySchema(client.PrerequisitePermissionCreateBodySchema{
				Default: pp.Default.ValueBool(),
				Role: client.PrerequisitePermissionRoleCreateBodySchema{
					Id: utils.TerraformValueToUUID(pp.Role.ID),
				},
			})
			if mergeErr != nil {
				resp.Diagnostics.AddError("Client Error", fmt.Sprintf("Failed to merge prerequisite permission data, error: %v", mergeErr))
				return
			}
			ppData = append(ppData, []client.IntegrationResourcesUpdateBodySchema_PrerequisitePermissions_Item{item})
		}
		if len(ppData) > 0 {
			diff = true
			updateRequest.PrerequisitePermissions = nullable.NewNullableWithValue(ppData)
		}
	}

	if !diff {
		return
	}

	apiResp, err := r.client.ResourcesUpdateWithResponse(ctx, result.Id, updateRequest)
	if err != nil {
		resp.Diagnostics.AddError(
			utils.ErrApiConnection.Error(),
			fmt.Sprintf("Unable to update the resource. Got error: %v", err),
		)
		return
	}

	err = utils.HTTPResponseToError(apiResp.StatusCode(), apiResp.Body)
	if err != nil {
		resp.Diagnostics.AddError(
			utils.ErrApiResponse.Error(),
			fmt.Sprintf("Failed to update the resource: %s", err.Error()),
		)
		return
	}

	state, diags := convertFullResourceResultResponseSchemaToModel(ctx, &apiResp.JSON200.Result)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	diags = resp.State.Set(ctx, &state)
	resp.Diagnostics.Append(diags...)
}

// Read retrieves the current state of an entitle_resource_synced resource.
func (r *ResourceSyncedResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var data ResourceResourceModel

	diags := req.State.Get(ctx, &data)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	uid, err := uuid.Parse(data.ID.String())
	if err != nil {
		resp.Diagnostics.AddError(
			"Client Error",
			fmt.Sprintf("Failed to parse the resource id (%s) to UUID, got error: %s", data.ID.String(), err),
		)
		return
	}

	resourceResp, err := r.client.ResourcesShowWithResponse(ctx, uid)
	if err != nil {
		resp.Diagnostics.AddError(
			utils.ErrApiConnection.Error(),
			fmt.Sprintf("Unable to get the resource by the id (%s), got error: %s", uid.String(), err),
		)
		return
	}

	err = utils.HTTPResponseToError(resourceResp.HTTPResponse.StatusCode, resourceResp.Body)
	if err != nil {
		if errors.Is(err, utils.ErrNotFound) {
			tflog.Debug(ctx, "Resource no longer exists, removing from state")
			resp.State.RemoveResource(ctx)
			return
		}

		resp.Diagnostics.AddError(
			utils.ErrApiResponse.Error(),
			fmt.Sprintf("Failed to get the resource by the id (%s), %s", uid.String(), err.Error()),
		)
		return
	}

	if !utils.IsApplicationWithSyncedResources(resourceResp.JSON200.Result.Integration.Application.Name) {
		resp.Diagnostics.AddError(
			utils.ErrApiResponse.Error(),
			"The resource belongs to a manual or virtual integration. Use entitle_resource instead.",
		)
		return
	}

	data, diags = convertFullResourceResultResponseSchemaToModel(ctx, &resourceResp.JSON200.Result)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	diags = resp.State.Set(ctx, &data)
	resp.Diagnostics.Append(diags...)
}

// Update handles updates to an entitle_resource_synced resource.
// Only mutable Entitle settings are updated; the underlying synced resource is not recreated.
func (r *ResourceSyncedResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var data ResourceResourceModel

	diags := req.Plan.Get(ctx, &data)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	uid, err := uuid.Parse(data.ID.String())
	if err != nil {
		resp.Diagnostics.AddError(
			"Client Error",
			fmt.Sprintf("Failed to parse the given id to UUID format, got error: %v", err),
		)
		return
	}

	var allowedDurations nullable.Nullable[[]client.EnumAllowedDurations]
	if !data.AllowedDurations.IsNull() && !data.AllowedDurations.IsUnknown() {
		aDurations, diags := utils.ConvertTerraformSetToAllowedDurations(ctx, data.AllowedDurations)
		if diags.HasError() {
			resp.Diagnostics.Append(diags...)
			return
		}
		if len(aDurations) > 0 {
			allowedDurations = nullable.NewNullableWithValue(aDurations)
		}
	}

	var workflow nullable.Nullable[client.IdParamsSchema]
	if data.Workflow != nil && !data.Workflow.ID.IsNull() && !data.Workflow.ID.IsUnknown() {
		var w client.IdParamsSchema
		w.Id, err = uuid.Parse(data.Workflow.ID.String())
		if err != nil {
			resp.Diagnostics.AddError(
				"Client Error",
				fmt.Sprintf("Failed to parse given workflow id to UUID, got error: %v", err),
			)
			return
		}

		workflow = nullable.NewNullableWithValue(w)
	}

	var owner nullable.Nullable[client.UserEntitySchema]
	if data.Owner != nil {
		var o client.UserEntitySchema
		if v := data.Owner.Id.ValueString(); v != "" {
			o.Id = utils.TrimPrefixSuffix(v)
		} else if v := data.Owner.Email.ValueString(); v != "" {
			o.Id = utils.TrimPrefixSuffix(v)
		}

		if o.Id != "" {
			owner = nullable.NewNullableWithValue(o)
		}
	}

	maintainers, buildErr := buildUpdateMaintainers(ctx, data.Maintainers)
	if buildErr != nil {
		resp.Diagnostics.AddError("Client Error", buildErr.Error())
		return
	}

	var prerequisitePermissions nullable.Nullable[[][]client.IntegrationResourcesUpdateBodySchema_PrerequisitePermissions_Item]
	if len(data.PrerequisitePermissions) > 0 {
		ppData := make([][]client.IntegrationResourcesUpdateBodySchema_PrerequisitePermissions_Item, 0, len(data.PrerequisitePermissions))
		for _, pp := range data.PrerequisitePermissions {
			if pp.Role.ID.IsNull() || pp.Role.ID.IsUnknown() {
				continue
			}

			item := client.IntegrationResourcesUpdateBodySchema_PrerequisitePermissions_Item{}
			mergeErr := item.MergePrerequisitePermissionCreateBodySchema(client.PrerequisitePermissionCreateBodySchema{
				Default: pp.Default.ValueBool(),
				Role: client.PrerequisitePermissionRoleCreateBodySchema{
					Id: utils.TerraformValueToUUID(pp.Role.ID),
				},
			})
			if mergeErr != nil {
				resp.Diagnostics.AddError(
					"Client Error",
					fmt.Sprintf("Failed to merge prerequisite permission data, error: %v", mergeErr),
				)

				return
			}

			ppData = append(ppData, []client.IntegrationResourcesUpdateBodySchema_PrerequisitePermissions_Item{item})
		}
		prerequisitePermissions = nullable.NewNullableWithValue(ppData)
	}

	request := client.ResourcesUpdateJSONRequestBody{
		PrerequisitePermissions: prerequisitePermissions,
		UserDefinedDescription:  data.UserDefinedDescription.ValueStringPointer(),
	}

	if !data.Requestable.IsNull() && !data.Requestable.IsUnknown() {
		request.Requestable = data.Requestable.ValueBoolPointer()
	}

	if len(maintainers) > 0 {
		request.Maintainers = nullable.NewNullableWithValue(maintainers)
	}

	if owner != nil {
		request.Owner = owner
	}

	if allowedDurations != nil {
		request.AllowedDurations = allowedDurations
	}

	if workflow != nil {
		request.Workflow = workflow
	}

	if !data.UserDefinedTags.IsNull() && !data.UserDefinedTags.IsUnknown() {
		var userDefinedTags []string
		for _, tag := range data.UserDefinedTags.Elements() {
			if sv, ok := tag.(types.String); ok {
				userDefinedTags = append(userDefinedTags, sv.ValueString())
			}
		}
		if len(userDefinedTags) > 0 {
			request.UserDefinedTags = &userDefinedTags
		}
	}

	resourceResp, err := r.client.ResourcesUpdateWithResponse(ctx, uid, request)
	if err != nil {
		resp.Diagnostics.AddError(
			utils.ErrApiConnection.Error(),
			fmt.Sprintf("Unable to update the resource by the id (%s), got error: %s", uid.String(), err),
		)
		return
	}

	err = utils.HTTPResponseToError(resourceResp.HTTPResponse.StatusCode, resourceResp.Body)
	if err != nil {
		if errors.Is(err, utils.ErrNotFound) {
			tflog.Debug(ctx, "Resource no longer exists, removing from state")
			resp.State.RemoveResource(ctx)
			return
		}

		resp.Diagnostics.AddError(
			utils.ErrApiResponse.Error(),
			fmt.Sprintf("Failed to update the resource by the id (%s), %s", uid.String(), err.Error()),
		)
		return
	}

	data, diags = convertFullResourceResultResponseSchemaToModel(ctx, &resourceResp.JSON200.Result)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	diags = resp.State.Set(ctx, &data)
	resp.Diagnostics.Append(diags...)
}

// Delete is a no-op for synced resources — Terraform state is removed but no DELETE
// request is sent to Entitle, because synced resources are owned by the upstream integration.
func (r *ResourceSyncedResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	// Read state to satisfy the framework, then return without making any API call.
	var data ResourceResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
}

// ImportState imports an existing entitle_resource_synced by its UUID.
func (r *ResourceSyncedResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}

// getResourceID paginates through ResourcesIndex to find a resource by exact name
// within the given integrationId.
func (r *ResourceSyncedResource) getResourceID(ctx context.Context, integrationID string, externalID, name *string) (*uuid.UUID, error) {
	fetch := func(ctx context.Context, page int) ([]client.IntegrationResourceDetailedListItemResponseSchema, int, error) {
		params := client.ResourcesIndexParams{
			PerPage:       utils.IntPointer(100),
			Page:          utils.IntPointer(page),
			Search:        name,
			IntegrationId: new(uuid.MustParse(integrationID)),
			ExternalId:    externalID,
		}

		resp, err := r.client.ResourcesIndexWithResponse(ctx, &params)
		if err != nil {
			return nil, 0, fmt.Errorf("failed to list resources: %w", err)
		}

		if resp.HTTPResponse.StatusCode >= http.StatusBadRequest {
			return nil, 0, fmt.Errorf("API returned status %d while listing resources (page %d)",
				resp.HTTPResponse.StatusCode, page)
		}

		if resp.JSON200 == nil || resp.JSON200.Result == nil {
			return nil, 0, fmt.Errorf("received invalid resource response structure (page %d)", page)
		}

		items := resp.JSON200.Result
		total := resp.JSON200.Pagination.TotalPages
		return items, total, nil
	}

	if externalID != nil && *externalID != "" {
		return utils.FindIDByExternalID(ctx, *externalID, fetch)
	}
	if name != nil && *name != "" {
		return utils.FindIDByName(ctx, *name, fetch)
	}

	return nil, fmt.Errorf("name or externalId must be set")
}
