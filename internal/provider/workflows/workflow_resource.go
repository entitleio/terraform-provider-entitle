package workflows

import (
	"context"
	"errors"
	"fmt"
	"math/big"

	"github.com/hashicorp/terraform-plugin-framework-validators/listvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/boolplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/numberplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"

	"github.com/entitleio/terraform-provider-entitle/docs"
	"github.com/entitleio/terraform-provider-entitle/internal/validators"

	"github.com/entitleio/terraform-provider-entitle/internal/provider/utils"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/numberdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-log/tflog"

	"github.com/entitleio/terraform-provider-entitle/internal/client"
)

// Ensure provider defined types fully satisfy framework interfaces.
var _ resource.Resource = &WorkflowResource{}
var _ resource.ResourceWithImportState = &WorkflowResource{}

// notifiedEntityTypes and approvalEntityTypes are the accepted values for the
// "type" attribute of notified_entities and approval_entities.
//
// These are the single source of truth for both the schema validators below and
// the switch statements in getWorkflowsRules. TestGetWorkflowsRules_AllEntityTypes
// walks every value here through getWorkflowsRules, so adding a value without
// handling it in the corresponding switch fails the test rather than reaching
// users as an "Unsupported entity type" error at apply time.
var notifiedEntityTypes = []string{
	string(client.OnCallIntegrationSchedule),
	string(client.DirectoryGroup),
	string(client.SlackChannel),
	string(client.TeamsChannel),
	string(client.EnumApprovalEntityUserUserUser),
	string(client.EnumNotifiedEntityWithoutEntityDirectManager),
	string(client.EnumNotifiedEntityWithoutEntityIntegrationMaintainer),
	string(client.EnumNotifiedEntityWithoutEntityIntegrationOwner),
	string(client.EnumNotifiedEntityWithoutEntityResourceMaintainer),
	string(client.EnumNotifiedEntityWithoutEntityResourceOwner),
	string(client.EnumNotifiedEntityWithoutEntityTeamMember),
	"Webhook",
}

var approvalEntityTypes = []string{
	string(client.OnCallIntegrationSchedule),
	string(client.DirectoryGroup),
	string(client.SlackChannel),
	string(client.TeamsChannel),
	string(client.EnumApprovalEntityUserUserUser),
	string(client.EnumApprovalEntityWithoutEntityAutomatic),
	string(client.EnumApprovalEntityWithoutEntityDirectManager),
	string(client.EnumApprovalEntityWithoutEntityIntegrationMaintainer),
	string(client.EnumApprovalEntityWithoutEntityIntegrationOwner),
	string(client.EnumApprovalEntityWithoutEntityResourceMaintainer),
	string(client.EnumApprovalEntityWithoutEntityResourceOwner),
	string(client.EnumApprovalEntityWithoutEntityTeamMember),
	"Webhook",
}

func NewWorkflowResource() resource.Resource {
	return &WorkflowResource{}
}

// WorkflowResource defines the resource implementation.
type WorkflowResource struct {
	client *client.ClientWithResponses
}

// WorkflowResourceModel describes the resource data model.
type WorkflowResourceModel struct {
	ID    types.String          `tfsdk:"id" json:"id"`
	Name  types.String          `tfsdk:"name" json:"name"`
	Rules []*workflowRulesModel `tfsdk:"rules" json:"rules"`
}

func (r *WorkflowResource) Metadata(ctx context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_workflow"
}

func (r *WorkflowResource) Schema(ctx context.Context, req resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: docs.WorkflowResourceMarkdownDescription,
		Description:         "Manages an Entitle workflow that defines approval processes for just-in-time access requests.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Entitle Workflow identifier in uuid format",
				Description:         "Entitle Workflow identifier in uuid format",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
				Validators: []validator.String{
					validators.UUID{},
				},
			},
			"name": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "The human-readable name of the workflow. Must be between 2 and 50 characters. Must be unique within your Entitle organization",
				Description:         "The human-readable name of the workflow. Must be between 2 and 50 characters. Must be unique within your Entitle organization",
				Validators: []validator.String{
					stringvalidator.LengthBetween(2, 50),
				},
			},
			"rules": schema.ListNestedAttribute{
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"any_schedule": schema.BoolAttribute{
							Computed:            true,
							Optional:            true,
							Default:             booldefault.StaticBool(false),
							Description:         "Indicates whether the rule requires a matching schedule. Defaults to false. When set to true, the schedule must match.",
							MarkdownDescription: "Indicates whether the rule requires a matching schedule. Defaults to false. When set to true, the schedule must match.",
							PlanModifiers: []planmodifier.Bool{
								boolplanmodifier.UseStateForUnknown(),
							},
						},
						"sort_order": schema.NumberAttribute{
							Computed:            true,
							Optional:            true,
							Description:         "Determines the evaluation priority of the rule.",
							MarkdownDescription: "Determines the evaluation priority of the rule.",
							Default:             numberdefault.StaticBigFloat(big.NewFloat(0)),
							PlanModifiers: []planmodifier.Number{
								numberplanmodifier.UseStateForUnknown(),
							},
						},
						"under_duration": schema.NumberAttribute{
							Computed:            true,
							Optional:            true,
							Description:         "Maximum request duration (in seconds) for which the rule applies. Defaults to 3600 seconds (1 hour). Allowed values:\n  - 1800 - 30min\n  - 3600 - 1 hour\n  - 10800 - 3 hours\n  - 21600 - 6 hours\n  - 43200 - 12 hours\n  - 57600 - 16 hours\n  - 86400 - 24 hours\n  - 259200 - 3 days\n  - 604800 - 7 days\n  - 2628000  - ~30,4 days\n  - 7884000 - 91,25 days\n  - 15768000 - 182,5 days\n  - 31536000 - 365 days\n  - 63072000 - 730 days\n  - -1 - unlimited",
							MarkdownDescription: "Maximum request duration (in seconds) for which the rule applies. Defaults to 3600 seconds (1 hour). Allowed values:\n  - 1800 - 30min\n  - 3600 - 1 hour\n  - 10800 - 3 hours\n  - 21600 - 6 hours\n  - 43200 - 12 hours\n  - 57600 - 16 hours\n  - 86400 - 24 hours\n  - 259200 - 3 days\n  - 604800 - 7 days\n  - 2628000  - ~30,4 days\n  - 7884000 - 91,25 days\n  - 15768000 - 182,5 days\n  - 31536000 - 365 days\n  - 63072000 - 730 days\n  - -1 - unlimited",
							Default:             numberdefault.StaticBigFloat(big.NewFloat(3600)),
							PlanModifiers: []planmodifier.Number{
								numberplanmodifier.UseStateForUnknown(),
							},
							Validators: []validator.Number{
								validators.DurationValidator(),
							},
						},
						"in_groups": schema.ListNestedAttribute{
							NestedObject: schema.NestedAttributeObject{
								Attributes: map[string]schema.Attribute{
									"id": schema.StringAttribute{
										Optional: true,
										Computed: true,
										PlanModifiers: []planmodifier.String{
											stringplanmodifier.UseStateForUnknown(),
										},
										Description:         "A unique identifier of the group",
										MarkdownDescription: "A unique identifier of the group",
									},
									"name": schema.StringAttribute{
										Computed:            true,
										Description:         "The name of the group.",
										MarkdownDescription: "The name of the group.",
									},
								},
							},
							Optional:            true,
							Description:         "List of user groups for which this rule is applicable.",
							MarkdownDescription: "List of user groups for which this rule is applicable.",
							Validators: []validator.List{
								listvalidator.SizeAtLeast(1),
							},
						},
						"in_schedules": schema.ListNestedAttribute{
							NestedObject: schema.NestedAttributeObject{
								Attributes: map[string]schema.Attribute{
									"id": schema.StringAttribute{
										Optional: true,
										Computed: true,
										PlanModifiers: []planmodifier.String{
											stringplanmodifier.UseStateForUnknown(),
										},
										Description:         "A unique identifier of the schedule",
										MarkdownDescription: "A unique identifier of the schedule",
									},
									"name": schema.StringAttribute{
										Computed:            true,
										Description:         "The name of the schedule.",
										MarkdownDescription: "The name of the schedule.",
									},
								},
							},
							Optional:            true,
							Description:         "List of schedules during which this rule is valid.",
							MarkdownDescription: "List of schedules during which this rule is valid.",
							Validators: []validator.List{
								listvalidator.SizeAtLeast(1),
							},
						},
						"approval_flow": schema.SingleNestedAttribute{
							Attributes: map[string]schema.Attribute{
								"steps": schema.ListNestedAttribute{
									NestedObject: schema.NestedAttributeObject{
										Attributes: map[string]schema.Attribute{
											"operator": schema.StringAttribute{
												Computed:            true,
												Optional:            true,
												Description:         "Logical operator for combining approval entities.",
												MarkdownDescription: "Logical operator for combining approval entities.",
												Default:             stringdefault.StaticString("and"),
												PlanModifiers: []planmodifier.String{
													stringplanmodifier.UseStateForUnknown(),
												},
											},
											"sort_order": schema.NumberAttribute{
												Computed:            true,
												Optional:            true,
												Description:         "Order of the step within the approval flow. Lower numbers indicate earlier steps.",
												MarkdownDescription: "Order of the step within the approval flow. Lower numbers indicate earlier steps.",
												Default:             numberdefault.StaticBigFloat(big.NewFloat(0)),
												PlanModifiers: []planmodifier.Number{
													numberplanmodifier.UseStateForUnknown(),
												},
											},
											"notified_entities": schema.ListNestedAttribute{
												NestedObject: schema.NestedAttributeObject{
													Attributes: map[string]schema.Attribute{
														"type": schema.StringAttribute{
															Required:            true,
															Description:         "Type of notified entity. One of: OnCallIntegrationSchedule, DirectoryGroup, SlackChannel, TeamsChannel, User, DirectManager, IntegrationMaintainer, IntegrationOwner, ResourceMaintainer, ResourceOwner, TeamMember, Webhook.",
															MarkdownDescription: "Type of notified entity. One of: `OnCallIntegrationSchedule`, `DirectoryGroup`, `SlackChannel`, `TeamsChannel`, `User`, `DirectManager`, `IntegrationMaintainer`, `IntegrationOwner`, `ResourceMaintainer`, `ResourceOwner`, `TeamMember`, `Webhook`. Entity types that reference an object also require the matching nested block (`user`, `group`, `schedule`, `webhook`, `channel`).",
															Validators: []validator.String{
																stringvalidator.OneOf(notifiedEntityTypes...),
															},
														},
														"user": schema.SingleNestedAttribute{
															Attributes: map[string]schema.Attribute{
																"id": schema.StringAttribute{
																	Optional: true,
																	Computed: true,
																	PlanModifiers: []planmodifier.String{
																		stringplanmodifier.UseStateForUnknown(),
																	},
																	Description:         "Unique identifier of the notified user.",
																	MarkdownDescription: "Unique identifier of the notified user.",
																},
																"email": schema.StringAttribute{
																	Computed:            true,
																	Description:         "Email address of the notified user.",
																	MarkdownDescription: "Email address of the notified user.",
																},
															},
															Optional:            true,
															Description:         "Represents an individual user who will be notified during this step of the approval process.",
															MarkdownDescription: "Represents an individual user who will be notified during this step of the approval process.",
														},
														"group": schema.SingleNestedAttribute{
															Attributes: map[string]schema.Attribute{
																"id": schema.StringAttribute{
																	Optional: true,
																	Computed: true,
																	PlanModifiers: []planmodifier.String{
																		stringplanmodifier.UseStateForUnknown(),
																	},
																	Description:         "A unique identifier of the group",
																	MarkdownDescription: "A unique identifier of the group",
																},
																"name": schema.StringAttribute{
																	Computed:            true,
																	Description:         "Name of the notified group.",
																	MarkdownDescription: "Name of the notified group.",
																},
															},
															Optional:            true,
															Description:         "Represents a user group whose members will be notified during this step of the approval process.",
															MarkdownDescription: "Represents a user group whose members will be notified during this step of the approval process.",
														},
														"schedule": schema.SingleNestedAttribute{
															Attributes: map[string]schema.Attribute{
																"id": schema.StringAttribute{
																	Optional: true,
																	Computed: true,
																	PlanModifiers: []planmodifier.String{
																		stringplanmodifier.UseStateForUnknown(),
																	},
																	Description:         "A unique identifier of the schedule",
																	MarkdownDescription: "A unique identifier of the schedule",
																},
																"name": schema.StringAttribute{
																	Computed:            true,
																	Description:         "A name of the schedule",
																	MarkdownDescription: "A name of the schedule",
																},
															},
															Optional:            true,
															Description:         "Schedule applied to the approval entity.",
															MarkdownDescription: "Schedule applied to the approval entity.",
														},
														"webhook": schema.SingleNestedAttribute{
															Attributes: map[string]schema.Attribute{
																"id": schema.StringAttribute{
																	Optional: true,
																	Computed: true,
																	PlanModifiers: []planmodifier.String{
																		stringplanmodifier.UseStateForUnknown(),
																	},
																	Description:         "Unique identifier of the webhook.",
																	MarkdownDescription: "Unique identifier of the webhook.",
																},
																"name": schema.StringAttribute{
																	Computed:            true,
																	Description:         "Name of the webhook.",
																	MarkdownDescription: "Name of the webhook.",
																},
															},
															Optional:            true,
															Description:         "Webhook to be invoked for notification.",
															MarkdownDescription: "Webhook to be invoked for notification.",
														},
														"channel": schema.SingleNestedAttribute{
															Attributes: map[string]schema.Attribute{
																"id": schema.StringAttribute{
																	Optional: true,
																	Computed: true,
																	PlanModifiers: []planmodifier.String{
																		stringplanmodifier.UseStateForUnknown(),
																	},
																	Description:         "Unique identifier (name) of the Slack or Teams channel.",
																	MarkdownDescription: "Unique identifier (name) of the Slack or Teams channel.",
																},
															},
															Optional:            true,
															Description:         "Slack or Teams channel for this step. Use with type = \"SlackChannel\" or \"TeamsChannel\". [Read more about Slack Channels](https://docs.beyondtrust.com/entitle/docs/entitle-for-slack-admins)",
															MarkdownDescription: "Slack or Teams channel for this step. Use with `type = \"SlackChannel\"` or `type = \"TeamsChannel\"`.",
														},
													},
												},
												Optional:            true,
												Description:         "List of users or groups to be notified during this approval step.",
												MarkdownDescription: "List of users or groups to be notified during this approval step.",

												Validators: []validator.List{
													listvalidator.SizeAtLeast(1),
												},
											},
											"approval_entities": schema.ListNestedAttribute{
												NestedObject: schema.NestedAttributeObject{
													Attributes: map[string]schema.Attribute{
														"type": schema.StringAttribute{
															Required:            true,
															Description:         "Type of approval entity. One of: OnCallIntegrationSchedule, DirectoryGroup, SlackChannel, TeamsChannel, User, Automatic, DirectManager, IntegrationMaintainer, IntegrationOwner, ResourceMaintainer, ResourceOwner, TeamMember, Webhook.",
															MarkdownDescription: "Type of approval entity. One of: `OnCallIntegrationSchedule`, `DirectoryGroup`, `SlackChannel`, `TeamsChannel`, `User`, `Automatic`, `DirectManager`, `IntegrationMaintainer`, `IntegrationOwner`, `ResourceMaintainer`, `ResourceOwner`, `TeamMember`, `Webhook`. Entity types that reference an object also require the matching nested block (`user`, `group`, `schedule`, `webhook`, `channel`).",
															Validators: []validator.String{
																stringvalidator.OneOf(approvalEntityTypes...),
															},
														},
														"user": schema.SingleNestedAttribute{
															Attributes: map[string]schema.Attribute{
																"id": schema.StringAttribute{
																	Optional: true,
																	Computed: true,
																	PlanModifiers: []planmodifier.String{
																		stringplanmodifier.UseStateForUnknown(),
																	},
																	Description:         "Unique identifier of the approver.",
																	MarkdownDescription: "Unique identifier of the approver.",
																},
																"email": schema.StringAttribute{
																	Computed:            true,
																	Description:         "Email address of the approver.",
																	MarkdownDescription: "Email address of the approver.",
																},
															},
															Optional:            true,
															Description:         "Represents an individual user who is required to approve the permission request at this step.",
															MarkdownDescription: "Represents an individual user who is required to approve the permission request at this step.",
														},
														"group": schema.SingleNestedAttribute{
															Attributes: map[string]schema.Attribute{
																"id": schema.StringAttribute{
																	Optional: true,
																	Computed: true,
																	PlanModifiers: []planmodifier.String{
																		stringplanmodifier.UseStateForUnknown(),
																	},
																	Description:         "Unique identifier of the approver group.",
																	MarkdownDescription: "Unique identifier of the approver group.",
																},
																"name": schema.StringAttribute{
																	Computed:            true,
																	Description:         "Name of the approver group.",
																	MarkdownDescription: "Name of the approver group.",
																},
															},
															Optional:            true,
															Description:         "Represents a group whose members are responsible for approving the permission request at this step.",
															MarkdownDescription: "Represents a group whose members are responsible for approving the permission request at this step.",
														},
														"schedule": schema.SingleNestedAttribute{
															Attributes: map[string]schema.Attribute{
																"id": schema.StringAttribute{
																	Optional: true,
																	Computed: true,
																	PlanModifiers: []planmodifier.String{
																		stringplanmodifier.UseStateForUnknown(),
																	},
																	Description:         "Unique identifier of the schedule for the approval entity.",
																	MarkdownDescription: "Unique identifier of the schedule for the approval entity.",
																},
																"name": schema.StringAttribute{
																	Computed:            true,
																	Description:         "Name of the approval schedule.",
																	MarkdownDescription: "Name of the approval schedule.",
																},
															},
															Optional:            true,
															Description:         "Schedule applied to the approval entity.",
															MarkdownDescription: "Schedule applied to the approval entity.",
														},
														"webhook": schema.SingleNestedAttribute{
															Attributes: map[string]schema.Attribute{
																"id": schema.StringAttribute{
																	Optional: true,
																	Computed: true,
																	PlanModifiers: []planmodifier.String{
																		stringplanmodifier.UseStateForUnknown(),
																	},
																	Description:         "Unique identifier of the webhook.",
																	MarkdownDescription: "Unique identifier of the webhook.",
																},
																"name": schema.StringAttribute{
																	Computed:            true,
																	Description:         "Name of the webhook.",
																	MarkdownDescription: "Name of the webhook.",
																},
															},
															Optional:            true,
															Description:         "Webhook to be invoked for approval.",
															MarkdownDescription: "Webhook to be invoked for approval.",
														},
														"channel": schema.SingleNestedAttribute{
															Attributes: map[string]schema.Attribute{
																"id": schema.StringAttribute{
																	Optional: true,
																	Computed: true,
																	PlanModifiers: []planmodifier.String{
																		stringplanmodifier.UseStateForUnknown(),
																	},
																	Description:         "Unique identifier of the Slack or Teams channel.",
																	MarkdownDescription: "Unique identifier of the Slack or Teams channel.",
																},
															},
															Optional:            true,
															Description:         "Slack or Teams channel for this step. Use with type = \"SlackChannel\" or \"TeamsChannel\".",
															MarkdownDescription: "Slack or Teams channel for this step. Use with `type = \"SlackChannel\"` or `type = \"TeamsChannel\"`.",
														},
													},
												},
												Optional:            true,
												Description:         "List of users or groups that must approve in this step.",
												MarkdownDescription: "List of users or groups that must approve in this step.",
											},
										},
									},
									Optional:            true,
									Description:         "List of approval steps defining the sequence and conditions of approval.",
									MarkdownDescription: "List of approval steps defining the sequence and conditions of approval.",
									Validators: []validator.List{
										validators.UniqueChildAttribute("sort_order"),
									},
								},
							},
							Optional:            true,
							Description:         "The approval process defined by one or more ordered steps. Each step includes approvers and conditions.",
							MarkdownDescription: "The approval process defined by one or more ordered steps. Each step includes approvers and conditions.",
						},
					},
				},
				Optional:            true,
				Description:         "A list of rules that determine how approvals should be handled based on specific conditions.",
				MarkdownDescription: "A list of rules that determine how approvals should be handled based on specific conditions.",
				Validators: []validator.List{
					validators.UniqueChildAttribute("sort_order"),
				},
			},
		},
	}
}

func (r *WorkflowResource) Configure(
	ctx context.Context,
	req resource.ConfigureRequest,
	resp *resource.ConfigureResponse,
) {
	// Prevent panic if the provider has not been configured.
	if req.ProviderData == nil {
		return
	}

	c, ok := utils.ClientFromProviderData(req.ProviderData)

	if !ok {
		resp.Diagnostics.AddError(
			"Unexpected Resource Configure Type",
			fmt.Sprintf("Expected *http.Client, got: %T. Please report this issue to the provider developers.", req.ProviderData),
		)

		return
	}

	r.client = c
}

// Create this function is responsible for creating a new resource of type Entitle Workflow.
//
// Its reads the Terraform plan data provided in req.Plan and maps it to the WorkflowResourceModel.
// And sends a request to the Entitle API to create the resource using API requests.
// If the creation is successful, it saves the resource's data into Terraform state.
func (r *WorkflowResource) Create(
	ctx context.Context,
	req resource.CreateRequest,
	resp *resource.CreateResponse,
) {
	var err error
	var plan WorkflowResourceModel

	// Read Terraform plan data into the model
	diags := req.Plan.Get(ctx, &plan)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	name := plan.Name.ValueString()
	planRules := plan.Rules

	rules, diags := getWorkflowsRules(ctx, plan.Rules)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	workflowResp, err := r.client.WorkflowsCreateWithResponse(ctx, client.WorkflowCreateBodySchema{
		Name:  name,
		Rules: rules,
	})
	if err != nil {
		resp.Diagnostics.AddError(
			utils.ErrApiConnection.Error(),
			fmt.Sprintf("Unable to create the workflow, got error: %v", err),
		)
		return
	}

	err = utils.HTTPResponseToError(workflowResp.HTTPResponse.StatusCode, workflowResp.Body)
	if err != nil {
		resp.Diagnostics.AddError(
			utils.ErrApiResponse.Error(),
			fmt.Sprintf(
				"Failed to create the Workflow, status code: %d, %s",
				workflowResp.HTTPResponse.StatusCode,
				err.Error(),
			),
		)
		return
	}

	tflog.Trace(ctx, "created a entitle workflow resource")

	plan.ID = utils.TrimmedStringValue(workflowResp.JSON200.Result.Id.String())

	plan, diags = convertFullWorkflowResultResponseSchemaToModel(ctx, &workflowResp.JSON200.Result)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	reconcileEntityOrder(planRules, plan.Rules)

	// Save data into Terraform state
	diags = resp.State.Set(ctx, &plan)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
}

// Read this function is used to read an existing resource of type Entitle Workflow.
//
// It retrieves the resource's data from the provider API requests.
// The retrieved data is then mapped to the WorkflowResourceModel,
// and the data is saved to Terraform state.
func (r *WorkflowResource) Read(
	ctx context.Context,
	req resource.ReadRequest,
	resp *resource.ReadResponse,
) {
	var data WorkflowResourceModel

	// Read Terraform prior state data into the model
	diags := req.State.Get(ctx, &data)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	uid := uuid.MustParse(data.ID.ValueString())
	priorRules := data.Rules

	workflowResp, err := r.client.WorkflowsShowWithResponse(ctx, uid)
	if err != nil {
		resp.Diagnostics.AddError(
			utils.ErrApiConnection.Error(),
			fmt.Sprintf("Unable to get the workflow by the id (%s), got error: %s", uid.String(), err),
		)
		return
	}

	err = utils.HTTPResponseToError(workflowResp.HTTPResponse.StatusCode, workflowResp.Body)
	if err != nil {
		if errors.Is(err, utils.ErrNotFound) {
			tflog.Debug(ctx, "Resource no longer exists, removing from state")

			resp.State.RemoveResource(ctx)
			return
		}

		resp.Diagnostics.AddError(
			utils.ErrApiResponse.Error(),
			fmt.Sprintf(
				"Failed to get the Workflow by the id (%s), status code: %d, %s",
				uid.String(),
				workflowResp.HTTPResponse.StatusCode,
				err.Error(),
			),
		)
		return
	}

	data, diags = convertFullWorkflowResultResponseSchemaToModel(ctx, &workflowResp.JSON200.Result)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	reconcileEntityOrder(priorRules, data.Rules)

	// Save updated data into Terraform state
	diags = resp.State.Set(ctx, &data)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
}

// Update this function handles updates to an existing resource of type Entitle Workflow.
//
// It reads the updated Terraform plan data provided in req.Plan and maps it to the WorkflowResourceModel.
// And sends a request to the Entitle API to update the resource using API requests.
// If the update is successful, it saves the updated resource data into Terraform state.
func (r *WorkflowResource) Update(
	ctx context.Context,
	req resource.UpdateRequest,
	resp *resource.UpdateResponse,
) {
	var data WorkflowResourceModel

	// Read Terraform plan data into the model
	diags := req.Plan.Get(ctx, &data)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	uid := uuid.MustParse(data.ID.ValueString())
	name := data.Name.ValueStringPointer()
	planRules := data.Rules

	rules, diags := getWorkflowsRules(ctx, data.Rules)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	workflowResp, err := r.client.WorkflowsUpdateWithResponse(ctx, uid, client.WorkflowUpdatedBodySchema{
		Name:  name,
		Rules: utils.WorkflowRuleSchemaPointer(rules),
	})
	if err != nil {
		resp.Diagnostics.AddError(
			utils.ErrApiConnection.Error(),
			fmt.Sprintf("Unable to update the workflow by the id (%s), got error: %s", uid.String(), err),
		)

		return
	}

	err = utils.HTTPResponseToError(workflowResp.HTTPResponse.StatusCode, workflowResp.Body)
	if err != nil {
		if errors.Is(err, utils.ErrNotFound) {
			tflog.Debug(ctx, "Resource no longer exists, removing from state")

			resp.State.RemoveResource(ctx)
			return
		}

		resp.Diagnostics.AddError(
			utils.ErrApiResponse.Error(),
			fmt.Sprintf(
				"Failed to update the Workflow by the id (%s), status code: %d, %s",
				uid.String(),
				workflowResp.HTTPResponse.StatusCode,
				err.Error(),
			),
		)
		return
	}

	data, diags = convertFullWorkflowResultResponseSchemaToModel(ctx, &workflowResp.JSON200.Result)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	reconcileEntityOrder(planRules, data.Rules)

	// Save updated data into Terraform state
	diags = resp.State.Set(ctx, &data)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
}

// Delete this function is responsible for deleting an existing resource of type
//
// It reads the resource's data from Terraform state, extracts the unique identifier,
// and sends a request to delete the resource using API requests.
// If the deletion is successful, it removes the resource from Terraform state.
func (r *WorkflowResource) Delete(
	ctx context.Context,
	req resource.DeleteRequest,
	resp *resource.DeleteResponse,
) {
	var data WorkflowResourceModel

	// Read Terraform prior state data into the model
	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)

	if resp.Diagnostics.HasError() {
		return
	}

	parsedUUID := uuid.MustParse(data.ID.ValueString())

	httpResp, err := r.client.WorkflowsDestroyWithResponse(ctx, parsedUUID)
	if err != nil {
		resp.Diagnostics.AddError(
			utils.ErrApiConnection.Error(),
			fmt.Sprintf("Unable to delete workflow, id: (%s), got error: %v", data.ID.String(), err),
		)
		return
	}

	err = utils.HTTPResponseToError(httpResp.HTTPResponse.StatusCode, httpResp.Body, utils.WithIgnoreNotFound())
	if err != nil {
		resp.Diagnostics.AddError(
			utils.ErrApiResponse.Error(),
			fmt.Sprintf(
				"Failed to delete the Workflow by the id (%s), status code: %d, %s",
				parsedUUID.String(),
				httpResp.HTTPResponse.StatusCode,
				err.Error(),
			),
		)
		return
	}
}

// ImportState this function is used to import an existing resource's state into Terraform.
//
// It extracts the resource's identifier from the import request and sets
// it in Terraform state using resource.ImportStatePassthroughID.
func (r *WorkflowResource) ImportState(
	ctx context.Context,
	req resource.ImportStateRequest,
	resp *resource.ImportStateResponse,
) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}
