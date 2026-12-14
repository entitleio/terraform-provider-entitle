package resources

import (
	"context"
	"slices"

	"github.com/hashicorp/terraform-plugin-framework-validators/setvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-log/tflog"

	"github.com/entitleio/terraform-provider-entitle/docs"
	"github.com/entitleio/terraform-provider-entitle/internal/client"
	"github.com/entitleio/terraform-provider-entitle/internal/provider/bulk"
	"github.com/entitleio/terraform-provider-entitle/internal/validators"
)

var _ resource.Resource = &ResourceTagsResource{}
var _ resource.ResourceWithConfigure = &ResourceTagsResource{}

// NewResourceTagsResource creates a new entitle_resource_tags resource.
func NewResourceTagsResource() resource.Resource {
	return &ResourceTagsResource{}
}

// ResourceTagsResource adds a set of tags to many Entitle resources using the bulk API.
type ResourceTagsResource struct {
	client   *client.ClientWithResponses
	executor *bulk.Executor
}

// ResourceTagsResourceModel describes the resource data model.
type ResourceTagsResourceModel struct {
	ResourceIDs    types.Set  `tfsdk:"resource_ids"`
	Tags           types.Set  `tfsdk:"tags"`
	SkipMissingIDs types.Bool `tfsdk:"skip_missing_ids"`
}

// Metadata sets the resource type name.
func (r *ResourceTagsResource) Metadata(ctx context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_resource_tags"
}

// Schema defines the resource schema.
func (r *ResourceTagsResource) Schema(ctx context.Context, req resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: docs.ResourceTagsResourceMarkdownDescription,
		Attributes: map[string]schema.Attribute{
			"resource_ids": schema.SetAttribute{
				ElementType:         types.StringType,
				Required:            true,
				MarkdownDescription: "IDs (UUID) of the Entitle resources the tags are added to.",
				Description:         "IDs (UUID) of the Entitle resources the tags are added to.",
				Validators: []validator.Set{
					setvalidator.SizeAtLeast(1),
					setvalidator.ValueStringsAre(validators.UUID{}),
				},
			},
			"tags": schema.SetAttribute{
				ElementType:         types.StringType,
				Required:            true,
				MarkdownDescription: "Custom tags added to every resource in `resource_ids`, each 2 to 50 characters (the API's limit). Matched exactly, including case.",
				Description:         "Custom tags added to every resource in resource_ids, each 2 to 50 characters (the API's limit). Matched exactly, including case.",
				Validators: []validator.Set{
					setvalidator.SizeAtLeast(1),
					// The bulk API rejects custom tags outside 2-50 characters with a 400
					// that fails the whole chunk; catch it at plan time.
					setvalidator.ValueStringsAre(stringvalidator.LengthBetween(2, 50)),
				},
			},
			bulk.AttrSkipMissingIDs: bulk.SkipMissingIDsAttribute("resources"),
		},
	}
}

// Configure wires the API client and the bulk executor.
func (r *ResourceTagsResource) Configure(ctx context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	executor, c, err := bulk.NewExecutorFromProviderData(req.ProviderData)
	if err != nil {
		resp.Diagnostics.AddError("Unexpected Resource Configure Type", err.Error())
		return
	}
	if executor == nil {
		return
	}

	r.client = c
	r.executor = executor
}

// Create adds the tags to every resource. Tags a resource already has are
// recorded as pre-existing and will never be removed by this resource.
func (r *ResourceTagsResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan ResourceTagsResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	ids, tags := r.values(ctx, plan, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	planned, err := bulk.PlanAdditive(ctx, bulk.Additive{NewIDs: ids, NewValues: tags}, r.inspect)
	if err != nil {
		resp.Diagnostics.AddError("Failed to Read Resources Before Adding Tags", err.Error())
		return
	}

	res, err := r.apply(ctx, planned, plan.SkipMissingIDs.ValueBool())
	if err != nil {
		// Persist state so Terraform marks the resource as tainted; the next
		// apply removes the partially added (owned) tags and re-creates it.
		resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
		resp.Diagnostics.Append(planned.OnError.Save(ctx, resp.Private)...)
		resp.Diagnostics.AddError("Failed to Add Resource Tags", err.Error())
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
	resp.Diagnostics.Append(planned.Next.Save(ctx, resp.Private)...)
	bulk.AddResultWarnings(&resp.Diagnostics, "resources", ids, res)
}

// Read verifies that every managed resource still exists and carries all tags.
// Resources that no longer exist are forgotten. Resources missing a tag are
// dropped from resource_ids (so the next plan re-applies the tags) but stay
// managed in private state.
func (r *ResourceTagsResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state ResourceTagsResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	ids, tags := r.values(ctx, state, &resp.Diagnostics)
	ownership, diags := bulk.LoadOwnership(ctx, req.Private)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	inSync, next, err := bulk.Refresh(ctx, ids, ownership, tags, r.inspect)
	if err != nil {
		resp.Diagnostics.AddError("Failed to Read Resource Tags", err.Error())
		return
	}
	if len(next.Drifted) > 0 || len(inSync) != len(ids) {
		tflog.Info(ctx, "Resources drifted from entitle_resource_tags", map[string]any{
			"drifted": next.Drifted,
			"in_sync": len(inSync),
		})
	}

	set, diags := bulk.ToStringSet(ctx, inSync)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	state.ResourceIDs = set

	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
	resp.Diagnostics.Append(next.Save(ctx, resp.Private)...)
}

// Update applies only the differences between prior state and plan, never
// removing pre-existing tags.
func (r *ResourceTagsResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state ResourceTagsResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	newIDs, newTags := r.values(ctx, plan, &resp.Diagnostics)
	oldIDs, oldTags := r.values(ctx, state, &resp.Diagnostics)
	ownership, diags := bulk.LoadOwnership(ctx, req.Private)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	planned, err := bulk.PlanAdditive(ctx, bulk.Additive{
		OldIDs:    oldIDs,
		NewIDs:    newIDs,
		OldValues: oldTags,
		NewValues: newTags,
		Prior:     ownership,
	}, r.inspect)
	if err != nil {
		resp.Diagnostics.AddError("Failed to Read Resources Before Updating Tags", err.Error())
		return
	}

	res, err := r.apply(ctx, planned, plan.SkipMissingIDs.ValueBool())
	if err != nil {
		// Keep every resource and tag that might have been touched, plus all
		// ownership learned, so Read detects what was partially applied and
		// the next apply finishes it without losing track of pre-existing tags.
		failed := state
		ids, d1 := bulk.ToStringSet(ctx, bulk.Unique(append(slices.Clone(oldIDs), newIDs...)))
		tags, d2 := bulk.ToStringSet(ctx, bulk.Unique(append(slices.Clone(oldTags), newTags...)))
		resp.Diagnostics.Append(d1...)
		resp.Diagnostics.Append(d2...)
		failed.ResourceIDs, failed.Tags = ids, tags

		resp.Diagnostics.Append(resp.State.Set(ctx, &failed)...)
		resp.Diagnostics.Append(planned.OnError.Save(ctx, resp.Private)...)
		resp.Diagnostics.AddError("Failed to Update Resource Tags", err.Error())
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
	resp.Diagnostics.Append(planned.Next.Save(ctx, resp.Private)...)
	bulk.AddResultWarnings(&resp.Diagnostics, "resources", newIDs, res)
}

// Delete removes the tags this resource added. Pre-existing tags stay, and
// resources that no longer exist are skipped.
func (r *ResourceTagsResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state ResourceTagsResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	ids, tags := r.values(ctx, state, &resp.Diagnostics)
	ownership, diags := bulk.LoadOwnership(ctx, req.Private)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	ops := r.operations("remove resource tags", ownership.RemoveAll(ids, tags), true)
	res, err := r.executor.RunAll(ctx, ops...)
	if err != nil {
		resp.Diagnostics.AddError("Failed to Remove Resource Tags", err.Error())
		return
	}
	// Resources whose tags could not be removed keep them.
	bulk.AddNotEditableWarning(&resp.Diagnostics, "resources", res.NotEditable)
}

// apply runs removals first, then the additions. Removing tags this resource
// added — from IDs removed from resource_ids, and tags removed from tags on
// resources that stay — always skips resources that no longer exist or cannot
// be edited (documented for skip_missing_ids); additions skip them only when
// skipMissing (skip_missing_ids) is set. The result lists the skipped IDs.
func (r *ResourceTagsResource) apply(ctx context.Context, p bulk.AdditivePlan, skipMissing bool) (bulk.Result, error) {
	removals, additions := bulk.SplitRemovals(p.Changes)
	ops := append(
		r.operations("remove resource tags", append(slices.Clone(p.Removals), removals...), true),
		r.operations("update resource tags", additions, skipMissing)...,
	)
	res, err := r.executor.RunAll(ctx, ops...)
	return res, err
}

func (r *ResourceTagsResource) parallelism() int {
	return int(r.executor.Config().Parallelism)
}

// values extracts resource IDs and tags from a model.
func (r *ResourceTagsResource) values(ctx context.Context, m ResourceTagsResourceModel, diags *diag.Diagnostics) ([]string, []string) {
	ids, d := bulk.StringSet(ctx, m.ResourceIDs)
	diags.Append(d...)
	tags, d := bulk.StringSet(ctx, m.Tags)
	diags.Append(d...)
	return ids, tags
}

// operations converts change groups into bulk operations on resource tags.
func (r *ResourceTagsResource) operations(name string, groups []bulk.ChangeGroup, skipMissing bool) []bulk.Operation {
	ops := make([]bulk.Operation, 0, len(groups))
	for _, g := range groups {
		tagsUpdate := &client.IntegrationResourcesBulkTagsUpdateSchema{}
		if len(g.Add) > 0 {
			add := g.Add
			tagsUpdate.Add = &add
		}
		if len(g.Remove) > 0 {
			remove := g.Remove
			tagsUpdate.Remove = &remove
		}

		ops = append(ops, bulk.Operation{
			Name:           name,
			IDs:            g.IDs,
			SkipMissingIDs: skipMissing,
			Submit:         bulk.ResourcesUpdate(r.client, client.IntegrationResourcesBulkUpdateFieldsSchema{Tags: tagsUpdate}),
		})
	}
	return ops
}

// inspect reads the resources (100 per list request) and reports which of the
// wanted tags each has (case-insensitive, returned in the given spelling).
func (r *ResourceTagsResource) inspect(ctx context.Context, want map[string][]string) (map[string]bulk.Presence, error) {
	return inspectResources(ctx, r.client, r.parallelism(), want, resourceTagsPresence)
}

// resourceTagsPresence reports which of tags the resource has. It compares
// exact strings against the custom tags (userDefinedTags) only, like the bulk
// API: system tags from the integration (tags) are not managed by this
// resource, and "Prod" is a different tag from "prod". Matching more loosely
// would report a tag as present that the API never wrote, or make a removal
// that differs in case silently do nothing.
func resourceTagsPresence(result *client.IntegrationResourceDetailedListItemResponseSchema, tags []string) (bulk.Presence, error) {
	current := map[string]struct{}{}
	userDefined, _ := result.UserDefinedTags.Get() // null or missing: no custom tags
	for _, t := range userDefined {
		current[t] = struct{}{}
	}

	presence := bulk.Presence{Exists: true}
	for _, t := range tags {
		if _, ok := current[t]; ok {
			presence.Values = append(presence.Values, t)
		}
	}
	return presence, nil
}
