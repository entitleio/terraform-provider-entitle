package workflows

// Unit tests for TeamsChannel approval and notified entities. The client types
// are hand-written (internal/client/teams_channel.go) because the OpenAPI spec
// no longer declares them, so these tests guard both directions: plan to
// request body, and API response to Terraform model.

import (
	"context"
	"encoding/json"
	"math/big"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/entitleio/terraform-provider-entitle/internal/client"
	"github.com/entitleio/terraform-provider-entitle/internal/provider/utils"
)

func teamsChannelEntity(t *testing.T, channelID string) *workflowRulesApprovalFlowStepApprovalNotifiedModel {
	t.Helper()
	channel, diags := utils.IdentityOnlyModel{Id: types.StringValue(channelID)}.AsObjectValue(context.Background())
	if diags.HasError() {
		t.Fatalf("channel object: %v", diags)
	}
	return &workflowRulesApprovalFlowStepApprovalNotifiedModel{
		Type:     types.StringValue(string(client.TeamsChannel)),
		User:     types.ObjectNull((&utils.IdEmailModel{}).AttributeTypes()),
		Group:    types.ObjectNull((&utils.IdNameModel{}).AttributeTypes()),
		Schedule: types.ObjectNull((&utils.IdNameModel{}).AttributeTypes()),
		Webhook:  types.ObjectNull((&utils.IdNameModel{}).AttributeTypes()),
		Channel:  channel,
	}
}

// decodeEntity reads the type and entity id of a marshalled union item.
func decodeEntity(t *testing.T, item interface{ MarshalJSON() ([]byte, error) }) (string, string) {
	t.Helper()
	raw, err := item.MarshalJSON()
	if err != nil {
		t.Fatal(err)
	}
	var got struct {
		Type   string `json:"type"`
		Entity struct {
			Id string `json:"id"`
		} `json:"entity"`
	}
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatalf("decoding %s: %v", raw, err)
	}
	return got.Type, got.Entity.Id
}

// A TeamsChannel approval and notified entity are sent as
// {"type":"TeamsChannel","entity":{"id":...}} with the configured channel ID.
func TestUnitWorkflowTeamsChannelRequest(t *testing.T) {
	const (
		approveID = "19:approve@thread.tacv2"
		notifyID  = "19:notify@thread.tacv2"
	)

	rules, diags := getWorkflowsRules(context.Background(), []*workflowRulesModel{{
		SortOrder:     types.NumberValue(big.NewFloat(0)),
		UnderDuration: types.NumberValue(big.NewFloat(3600)),
		AnySchedule:   types.BoolValue(false),
		ApprovalFlow: &workflowRulesApprovalFlowModel{
			Steps: []*workflowRulesApprovalFlowStepModel{{
				SortOrder:        types.NumberValue(big.NewFloat(0)),
				Operator:         types.StringValue("and"),
				ApprovalEntities: []*workflowRulesApprovalFlowStepApprovalNotifiedModel{teamsChannelEntity(t, approveID)},
				NotifiedEntities: []*workflowRulesApprovalFlowStepApprovalNotifiedModel{teamsChannelEntity(t, notifyID)},
			}},
		},
	}})
	if diags.HasError() {
		t.Fatalf("getWorkflowsRules: %v", diags)
	}

	step := rules[0].ApprovalFlow.Steps[0]
	if len(step.ApprovalEntities) != 1 || len(step.NotifiedEntities) != 1 {
		t.Fatalf("step = %+v", step)
	}
	if typ, id := decodeEntity(t, step.ApprovalEntities[0]); typ != "TeamsChannel" || id != approveID {
		t.Errorf("approval entity = %s %q, want TeamsChannel %q", typ, id, approveID)
	}
	if typ, id := decodeEntity(t, step.NotifiedEntities[0]); typ != "TeamsChannel" || id != notifyID {
		t.Errorf("notified entity = %s %q, want TeamsChannel %q", typ, id, notifyID)
	}
}

// A TeamsChannel in the API response maps to type = "TeamsChannel" with
// channel.id set, for both approval and notified entities.
func TestUnitWorkflowTeamsChannelResponse(t *testing.T) {
	const body = `{
	  "id": "3fa85f64-5717-4562-b3fc-2c963f66afa6",
	  "name": "wf",
	  "rules": [{
	    "anySchedule": true,
	    "inGroups": [],
	    "inSchedules": [],
	    "sortOrder": 0,
	    "underDuration": 3600,
	    "approvalFlow": {"steps": [{
	      "operator": "and",
	      "sortOrder": 0,
	      "approvalEntities": [{"type": "TeamsChannel", "entity": {"id": "19:approve@thread.tacv2"}}],
	      "notifiedEntities": [{"type": "TeamsChannel", "entity": {"id": "19:notify@thread.tacv2"}}]
	    }]}
	  }]
	}`

	var data client.FullWorkflowResultResponseSchema
	if err := json.Unmarshal([]byte(body), &data); err != nil {
		t.Fatal(err)
	}

	model, diags := converterWorkflow(context.Background(), &data)
	if diags.HasError() {
		t.Fatalf("converterWorkflow: %v", diags)
	}
	if len(model.Rules) != 1 || model.Rules[0].ApprovalFlow == nil || len(model.Rules[0].ApprovalFlow.Steps) != 1 {
		t.Fatalf("rules = %+v", model.Rules)
	}
	step := model.Rules[0].ApprovalFlow.Steps[0]

	check := func(name string, entities []*workflowRulesApprovalFlowStepApprovalNotifiedModel, wantID string) {
		t.Helper()
		if len(entities) != 1 {
			t.Fatalf("%s entities = %d, want 1", name, len(entities))
		}
		e := entities[0]
		if e.Type.ValueString() != "TeamsChannel" {
			t.Errorf("%s type = %q", name, e.Type.ValueString())
		}
		if e.Channel.IsNull() {
			t.Fatalf("%s channel is null", name)
		}
		id, ok := e.Channel.Attributes()["id"].(types.String)
		if !ok || id.ValueString() != wantID {
			t.Errorf("%s channel.id = %v, want %q", name, e.Channel.Attributes()["id"], wantID)
		}
	}
	check("approval", step.ApprovalEntities, "19:approve@thread.tacv2")
	check("notified", step.NotifiedEntities, "19:notify@thread.tacv2")
}
