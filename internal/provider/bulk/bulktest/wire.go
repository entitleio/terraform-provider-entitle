// Package bulktest decodes bulk request bodies in the fake APIs of the unit
// tests. It mirrors the wire format of the bulk endpoints independently of the
// generated client, so the tests check what is actually sent, and gives the
// fakes plain types to inspect (string IDs, a set/null/value reference)
// instead of the generated union and nullable types. Test use only.
package bulktest

import (
	"bytes"
	"encoding/json"
)

// BulkEntityRef references an entity by identifier (UUID, email or unique identifier).
type BulkEntityRef struct {
	Id string `json:"id"`
}

// NullableRef is a reference that was left out (Set false), sent as null
// (Set, Ref nil: inherit) or sent as a reference.
type NullableRef struct {
	Set bool
	Ref *BulkEntityRef
}

// IsZero reports whether the field was left out (used by omitzero).
func (n NullableRef) IsZero() bool { return !n.Set }

// MarshalJSON writes null or the reference.
func (n NullableRef) MarshalJSON() ([]byte, error) {
	if n.Ref == nil {
		return []byte("null"), nil
	}
	return json.Marshal(n.Ref)
}

// UnmarshalJSON reads null or a reference; a missing field leaves the zero value.
func (n *NullableRef) UnmarshalJSON(data []byte) error {
	n.Set = true
	n.Ref = nil
	if string(bytes.TrimSpace(data)) == "null" {
		return nil
	}
	n.Ref = new(BulkEntityRef)
	return json.Unmarshal(data, n.Ref)
}

// BulkMaintainer is one maintainer entry.
type BulkMaintainer struct {
	Type  string         `json:"type"` // "user" or "group"
	User  *BulkEntityRef `json:"user,omitempty"`
	Group *BulkEntityRef `json:"group,omitempty"`
}

// BulkMaintainersUpdate describes maintainer changes.
type BulkMaintainersUpdate struct {
	Replace *[]BulkMaintainer `json:"replace,omitempty"`
	Add     *[]BulkMaintainer `json:"add,omitempty"`
	Remove  *[]BulkMaintainer `json:"remove,omitempty"`
}

// BulkTagsUpdate describes tag changes.
type BulkTagsUpdate struct {
	Add    *[]string `json:"add,omitempty"`
	Remove *[]string `json:"remove,omitempty"`
}

// BulkResourceUpdate is the update of PATCH /public/v1/resources/bulk.
type BulkResourceUpdate struct {
	Requestable *bool                  `json:"requestable,omitempty"`
	Workflow    NullableRef            `json:"workflow,omitzero"`
	Owner       NullableRef            `json:"owner,omitzero"`
	Maintainers *BulkMaintainersUpdate `json:"maintainers,omitempty"`
	Tags        *BulkTagsUpdate        `json:"tags,omitempty"`
}

// BulkSettingsUpdate is the update of PATCH /public/v1/integrations/bulk.
type BulkSettingsUpdate struct {
	Requestable *bool                  `json:"requestable,omitempty"`
	Workflow    NullableRef            `json:"workflow,omitzero"`
	Owner       NullableRef            `json:"owner,omitzero"`
	Maintainers *BulkMaintainersUpdate `json:"maintainers,omitempty"`
}

// BulkRoleUpdate is the update of PATCH /public/v1/roles/bulk. Owner and
// maintainers do not exist on roles; they are decoded so tests can assert
// that they are never sent.
type BulkRoleUpdate struct {
	Requestable *bool                  `json:"requestable,omitempty"`
	Workflow    NullableRef            `json:"workflow,omitzero"`
	Owner       NullableRef            `json:"owner,omitzero"`
	Maintainers *BulkMaintainersUpdate `json:"maintainers,omitempty"`
}

// BulkUpdateResourcesRequest is the body of PATCH /public/v1/resources/bulk.
type BulkUpdateResourcesRequest struct {
	Ids    []string           `json:"ids"`
	Update BulkResourceUpdate `json:"update"`
}

// BulkUpdateIntegrationsRequest is the body of PATCH /public/v1/integrations/bulk.
type BulkUpdateIntegrationsRequest struct {
	Ids    []string           `json:"ids"`
	Update BulkSettingsUpdate `json:"update"`
}

// BulkUpdateRolesRequest is the body of PATCH /public/v1/roles/bulk.
type BulkUpdateRolesRequest struct {
	Ids    []string       `json:"ids"`
	Update BulkRoleUpdate `json:"update"`
}
