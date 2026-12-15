package bulksettings

import (
	"context"
	"fmt"
	"slices"
	"sort"
	"strings"

	"github.com/google/uuid"
	"github.com/oapi-codegen/nullable"

	"github.com/entitleio/terraform-provider-entitle/internal/client"
	"github.com/entitleio/terraform-provider-entitle/internal/provider/bulk"
)

// Update is one bulk settings change, independent of the endpoint. Nil fields
// are left untouched. The Submit* functions convert it into the generated
// request body of each bulk endpoint.
type Update struct {
	Requestable *bool              `json:"requestable,omitempty"`
	Workflow    *string            `json:"workflow,omitempty"` // inheritValue: clear (inherit)
	Owner       *string            `json:"owner,omitempty"`    // inheritValue: clear (inherit)
	Maintainers *MaintainersUpdate `json:"maintainers,omitempty"`
}

// MaintainersUpdate describes maintainer changes; nil lists are left out.
type MaintainersUpdate struct {
	Replace *[]maintainerRef `json:"replace,omitempty"`
	Add     *[]maintainerRef `json:"add,omitempty"`
	Remove  *[]maintainerRef `json:"remove,omitempty"`
}

// IsEmpty reports whether the update changes nothing.
func (u Update) IsEmpty() bool {
	return u.Requestable == nil && u.Workflow == nil && u.Owner == nil && u.Maintainers == nil
}

// SubmitResources sends u via PATCH /public/v1/resources/bulk.
func SubmitResources(c *client.ClientWithResponses, u Update) bulk.SubmitFunc {
	fields := client.IntegrationResourcesBulkUpdateFieldsSchema{Requestable: u.Requestable}

	var err error
	if fields.Workflow, err = nullableWorkflow(u.Workflow); err != nil {
		return failed(err)
	}
	fields.Owner = nullableOwner(u.Owner)
	if fields.Maintainers, err = u.Maintainers.schema(); err != nil {
		return failed(err)
	}
	return bulk.ResourcesUpdate(c, fields)
}

// SubmitRoles sends u via PATCH /public/v1/roles/bulk. Roles have no owner or
// maintainers, so those fields are dropped.
func SubmitRoles(c *client.ClientWithResponses, u Update) bulk.SubmitFunc {
	fields := client.IntegrationResourceRolesBulkUpdateFieldsSchema{Requestable: u.Requestable}

	var err error
	if fields.Workflow, err = nullableWorkflow(u.Workflow); err != nil {
		return failed(err)
	}
	return bulk.RolesUpdate(c, fields)
}

// SubmitIntegrations sends u via PATCH /public/v1/integrations/bulk.
// Integrations have no parent, so workflow and owner cannot be inherited.
func SubmitIntegrations(c *client.ClientWithResponses, u Update) bulk.SubmitFunc {
	fields := client.IntegrationsBulkUpdateFieldsSchema{Requestable: u.Requestable}

	if u.Workflow != nil {
		id, err := parseWorkflowID(*u.Workflow)
		if err != nil {
			return failed(err)
		}
		fields.Workflow = &client.IdParamsSchema{Id: id}
	}
	if u.Owner != nil {
		if *u.Owner == inheritValue {
			return failed(fmt.Errorf("integrations cannot inherit an owner"))
		}
		fields.Owner = &client.UserEntitySchema{Id: *u.Owner}
	}

	var err error
	if fields.Maintainers, err = u.Maintainers.schema(); err != nil {
		return failed(err)
	}
	return bulk.IntegrationsUpdate(c, fields)
}

// failed returns a SubmitFunc that fails every chunk with err.
func failed(err error) bulk.SubmitFunc {
	return func(context.Context, []string) (bulk.Submitted, error) {
		return bulk.Submitted{}, err
	}
}

// nullableWorkflow converts a configured workflow: unset when unmanaged, null
// for inheritValue, otherwise a reference.
func nullableWorkflow(v *string) (nullable.Nullable[client.IdParamsSchema], error) {
	switch {
	case v == nil:
		return nil, nil
	case *v == inheritValue:
		return nullable.NewNullNullable[client.IdParamsSchema](), nil
	}
	id, err := parseWorkflowID(*v)
	if err != nil {
		return nil, err
	}
	return nullable.NewNullableWithValue(client.IdParamsSchema{Id: id}), nil
}

// nullableOwner converts a configured owner: unset when unmanaged, null for
// inheritValue, otherwise a reference (UUID or email).
func nullableOwner(v *string) nullable.Nullable[client.UserEntitySchema] {
	switch {
	case v == nil:
		return nil
	case *v == inheritValue:
		return nullable.NewNullNullable[client.UserEntitySchema]()
	default:
		return nullable.NewNullableWithValue(client.UserEntitySchema{Id: *v})
	}
}

func parseWorkflowID(s string) (uuid.UUID, error) {
	id, err := uuid.Parse(s)
	if err != nil {
		return uuid.UUID{}, fmt.Errorf("invalid workflow_id %q: %w", s, err)
	}
	return id, nil
}

// schema converts the maintainer changes into the generated request body.
func (m *MaintainersUpdate) schema() (*client.PublicBulkMaintainersUpdateSchema, error) {
	if m == nil {
		return nil, nil
	}
	var (
		out client.PublicBulkMaintainersUpdateSchema
		err error
	)
	if out.Replace, err = maintainerItems[client.PublicBulkMaintainersUpdateSchema_Replace_Item](m.Replace); err != nil {
		return nil, err
	}
	if out.Add, err = maintainerItems[client.PublicBulkMaintainersUpdateSchema_Add_Item](m.Add); err != nil {
		return nil, err
	}
	if out.Remove, err = maintainerItems[client.PublicBulkMaintainersUpdateSchema_Remove_Item](m.Remove); err != nil {
		return nil, err
	}
	return &out, nil
}

// maintainerItem is implemented by the generated maintainer union items
// (replace, add and remove use distinct but identical types).
type maintainerItem[T any] interface {
	*T
	FromUserMaintainerSchema(client.UserMaintainerSchema) error
	FromGroupMaintainerSchema(client.GroupMaintainerSchema) error
}

// maintainerItems converts refs into generated union items, sorted by key so
// identical sets produce identical requests.
func maintainerItems[T any, P maintainerItem[T]](refs *[]maintainerRef) (*[]T, error) {
	if refs == nil {
		return nil, nil
	}
	sorted := slices.Clone(*refs)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].key() < sorted[j].key() })

	out := make([]T, len(sorted))
	for i, m := range sorted {
		item := P(&out[i])
		var err error
		if strings.EqualFold(m.Type, MaintainerTypeGroup) {
			err = item.FromGroupMaintainerSchema(client.GroupMaintainerSchema{
				Type:  client.EnumMaintainerTypeGroupGroup,
				Group: client.GroupEntitySchema{Id: m.ID},
			})
		} else {
			err = item.FromUserMaintainerSchema(client.UserMaintainerSchema{
				Type: client.EnumMaintainerTypeUserUser,
				User: client.UserEntitySchema{Id: m.ID},
			})
		}
		if err != nil {
			return nil, err
		}
	}
	return &out, nil
}
