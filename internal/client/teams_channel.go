package client

// Microsoft Teams channel approval and notified entities for workflows.
//
// main-api's OpenAPI spec no longer declares TeamsChannel, so regenerating
// entitle.gen.go drops it. These definitions mirror the generated Slack channel
// ones (ApprovalEntitySlackChannelSchema and friends) and live outside the
// generated file so they survive `go generate`. Methods on the generated union
// items work because this file is in the same package.
//
// If the spec declares TeamsChannel again, the generator emits the same names
// and this file must be deleted, or the build fails with duplicate
// declarations.

import (
	"encoding/json"

	"github.com/oapi-codegen/runtime"
)

// EnumApprovalEntityTeamsChannel Entity type.
type EnumApprovalEntityTeamsChannel string

// Defines values for EnumApprovalEntityTeamsChannel.
const (
	TeamsChannel EnumApprovalEntityTeamsChannel = "TeamsChannel"
)

// Valid indicates whether the value is a known member of the EnumApprovalEntityTeamsChannel enum.
func (e EnumApprovalEntityTeamsChannel) Valid() bool {
	switch e {
	case TeamsChannel:
		return true
	default:
		return false
	}
}

// TeamsChannelEntitySchema defines model for TeamsChannelEntitySchema.
type TeamsChannelEntitySchema struct {
	// Id Unique identifier for the Teams channel
	Id string `json:"id"`
}

// TeamsChannelEntityResponseSchema defines model for TeamsChannelEntityResponseSchema.
type TeamsChannelEntityResponseSchema struct {
	// Id Unique identifier for the Teams channel
	Id string `json:"id"`
}

// ApprovalEntityTeamsChannelSchema defines model for ApprovalEntityTeamsChannelSchema.
type ApprovalEntityTeamsChannelSchema struct {
	// Entity Teams channel entity details
	Entity TeamsChannelEntitySchema `json:"entity"`

	// Type Entity type: TeamsChannel
	Type EnumApprovalEntityTeamsChannel `json:"type"`
}

// ApprovalEntityTeamsChannelResponseSchema defines model for ApprovalEntityTeamsChannelResponseSchema.
type ApprovalEntityTeamsChannelResponseSchema struct {
	// Entity Teams channel entity metadata without sensitive values
	Entity TeamsChannelEntityResponseSchema `json:"entity"`

	// Type Entity type
	Type EnumApprovalEntityTeamsChannel `json:"type"`
}

// --- Request: ApprovalFlowSchema approvalEntities ---------------------------

// AsApprovalEntityTeamsChannelSchema returns the union data inside the ApprovalFlowSchema_ApprovalEntities_Item as a ApprovalEntityTeamsChannelSchema.
func (t ApprovalFlowSchema_ApprovalEntities_Item) AsApprovalEntityTeamsChannelSchema() (ApprovalEntityTeamsChannelSchema, error) {
	var body ApprovalEntityTeamsChannelSchema
	err := json.Unmarshal(t.union, &body)
	return body, err
}

// FromApprovalEntityTeamsChannelSchema overwrites any union data inside the ApprovalFlowSchema_ApprovalEntities_Item as the provided ApprovalEntityTeamsChannelSchema.
func (t *ApprovalFlowSchema_ApprovalEntities_Item) FromApprovalEntityTeamsChannelSchema(v ApprovalEntityTeamsChannelSchema) error {
	b, err := json.Marshal(v)
	t.union = b
	return err
}

// MergeApprovalEntityTeamsChannelSchema performs a merge with any union data inside the ApprovalFlowSchema_ApprovalEntities_Item, using the provided ApprovalEntityTeamsChannelSchema.
func (t *ApprovalFlowSchema_ApprovalEntities_Item) MergeApprovalEntityTeamsChannelSchema(v ApprovalEntityTeamsChannelSchema) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}

	merged, err := runtime.JSONMerge(t.union, b)
	t.union = merged
	return err
}

// --- Request: ApprovalFlowSchema notifiedEntities ---------------------------

// AsApprovalEntityTeamsChannelSchema returns the union data inside the ApprovalFlowSchema_NotifiedEntities_Item as a ApprovalEntityTeamsChannelSchema.
func (t ApprovalFlowSchema_NotifiedEntities_Item) AsApprovalEntityTeamsChannelSchema() (ApprovalEntityTeamsChannelSchema, error) {
	var body ApprovalEntityTeamsChannelSchema
	err := json.Unmarshal(t.union, &body)
	return body, err
}

// FromApprovalEntityTeamsChannelSchema overwrites any union data inside the ApprovalFlowSchema_NotifiedEntities_Item as the provided ApprovalEntityTeamsChannelSchema.
func (t *ApprovalFlowSchema_NotifiedEntities_Item) FromApprovalEntityTeamsChannelSchema(v ApprovalEntityTeamsChannelSchema) error {
	b, err := json.Marshal(v)
	t.union = b
	return err
}

// MergeApprovalEntityTeamsChannelSchema performs a merge with any union data inside the ApprovalFlowSchema_NotifiedEntities_Item, using the provided ApprovalEntityTeamsChannelSchema.
func (t *ApprovalFlowSchema_NotifiedEntities_Item) MergeApprovalEntityTeamsChannelSchema(v ApprovalEntityTeamsChannelSchema) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}

	merged, err := runtime.JSONMerge(t.union, b)
	t.union = merged
	return err
}

// --- Response: ApprovalFlowStepResponseSchema -------------------------------

// AsApprovalEntityTeamsChannelResponseSchema returns the union data inside the ApprovalFlowStepResponseSchema_ApprovalEntities_Item as a ApprovalEntityTeamsChannelResponseSchema.
func (t ApprovalFlowStepResponseSchema_ApprovalEntities_Item) AsApprovalEntityTeamsChannelResponseSchema() (ApprovalEntityTeamsChannelResponseSchema, error) {
	var body ApprovalEntityTeamsChannelResponseSchema
	err := json.Unmarshal(t.union, &body)
	return body, err
}

// AsApprovalEntityTeamsChannelResponseSchema returns the union data inside the ApprovalFlowStepResponseSchema_NotifiedEntities_Item as a ApprovalEntityTeamsChannelResponseSchema.
func (t ApprovalFlowStepResponseSchema_NotifiedEntities_Item) AsApprovalEntityTeamsChannelResponseSchema() (ApprovalEntityTeamsChannelResponseSchema, error) {
	var body ApprovalEntityTeamsChannelResponseSchema
	err := json.Unmarshal(t.union, &body)
	return body, err
}
