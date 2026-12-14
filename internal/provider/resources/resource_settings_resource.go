package resources

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/resource"

	"github.com/entitleio/terraform-provider-entitle/docs"
	"github.com/entitleio/terraform-provider-entitle/internal/client"
	"github.com/entitleio/terraform-provider-entitle/internal/provider/bulksettings"
)

// NewResourceSettingsResource creates the entitle_resource_settings resource:
// the same settings applied to many resources with PATCH /public/v1/resources/bulk.
// The behaviour is shared with entitle_integration_settings (see package bulksettings).
func NewResourceSettingsResource() resource.Resource {
	return bulksettings.New(bulksettings.Kind{
		TypeSuffix:          "_resource_settings",
		IDsAttribute:        "resource_ids",
		Entity:              "resource",
		Entities:            "resources",
		MarkdownDescription: docs.ResourceSettingsResourceMarkdownDescription,
		Fetch:               fetchResourceSettings,
		WithOwner:           true,
		WithMaintainers:     true,
		InheritWorkflow:     true, // a resource can inherit its integration's workflow and owner
		InheritOwner:        true,
		Submit:              bulksettings.SubmitResources,
	})
}

// fetchResourceSettings reads resources (100 per list request) into the common settings view.
func fetchResourceSettings(ctx context.Context, c *client.ClientWithResponses, parallelism int, ids []string) (map[string]*bulksettings.Entity, error) {
	found, err := fetchResourcesForBulk(ctx, c, parallelism, ids)
	if err != nil {
		return nil, err
	}

	out := make(map[string]*bulksettings.Entity, len(found))
	for id, res := range found {
		var maintainers []bulksettings.Maintainer
		if items, err := res.Maintainers.Get(); err == nil {
			if maintainers, err = bulksettings.ParseMaintainers(items); err != nil {
				return nil, err
			}
		}
		e := &bulksettings.Entity{Requestable: res.Requestable, Maintainers: maintainers}
		if owner, err := res.Owner.Get(); err == nil {
			e.Owner = bulksettings.IdentityOf(&owner)
		}
		if wf, err := res.Workflow.Get(); err == nil {
			e.WorkflowID = wf.Id.String()
		}
		out[id] = e
	}
	return out, nil
}
