package client

import (
	"encoding/json"
	"testing"
)

// The hand-written Teams channel union methods produce the same wire format
// as the generated Slack ones: {"entity":{"id":...},"type":"TeamsChannel"}.
func TestTeamsChannelRequestItems(t *testing.T) {
	const channelID = "19:abc@thread.tacv2"
	v := ApprovalEntityTeamsChannelSchema{
		Type:   TeamsChannel,
		Entity: TeamsChannelEntitySchema{Id: channelID},
	}

	check := func(t *testing.T, raw []byte) {
		t.Helper()
		var got struct {
			Type   string `json:"type"`
			Entity struct {
				Id string `json:"id"`
			} `json:"entity"`
		}
		if err := json.Unmarshal(raw, &got); err != nil {
			t.Fatalf("decoding %s: %v", raw, err)
		}
		if got.Type != "TeamsChannel" || got.Entity.Id != channelID {
			t.Fatalf("got %s", raw)
		}
	}

	t.Run("approval from", func(t *testing.T) {
		var item ApprovalFlowSchema_ApprovalEntities_Item
		if err := item.FromApprovalEntityTeamsChannelSchema(v); err != nil {
			t.Fatal(err)
		}
		raw, err := item.MarshalJSON()
		if err != nil {
			t.Fatal(err)
		}
		check(t, raw)

		back, err := item.AsApprovalEntityTeamsChannelSchema()
		if err != nil || back != v {
			t.Fatalf("round trip = %+v, %v", back, err)
		}
	})

	t.Run("approval merge", func(t *testing.T) {
		var item ApprovalFlowSchema_ApprovalEntities_Item
		if err := item.MergeApprovalEntityTeamsChannelSchema(v); err != nil {
			t.Fatal(err)
		}
		raw, err := item.MarshalJSON()
		if err != nil {
			t.Fatal(err)
		}
		check(t, raw)
	})

	t.Run("notified from", func(t *testing.T) {
		var item ApprovalFlowSchema_NotifiedEntities_Item
		if err := item.FromApprovalEntityTeamsChannelSchema(v); err != nil {
			t.Fatal(err)
		}
		raw, err := item.MarshalJSON()
		if err != nil {
			t.Fatal(err)
		}
		check(t, raw)

		back, err := item.AsApprovalEntityTeamsChannelSchema()
		if err != nil || back != v {
			t.Fatalf("round trip = %+v, %v", back, err)
		}
	})

	t.Run("notified merge", func(t *testing.T) {
		var item ApprovalFlowSchema_NotifiedEntities_Item
		if err := item.MergeApprovalEntityTeamsChannelSchema(v); err != nil {
			t.Fatal(err)
		}
		raw, err := item.MarshalJSON()
		if err != nil {
			t.Fatal(err)
		}
		check(t, raw)
	})
}

// A Teams channel in a workflow response decodes through the generated union
// items and reads back with the hand-written As methods.
func TestTeamsChannelResponseItems(t *testing.T) {
	const body = `{
	  "approvalEntities": [{"type": "TeamsChannel", "entity": {"id": "19:approve@thread.tacv2"}}],
	  "notifiedEntities": [{"type": "TeamsChannel", "entity": {"id": "19:notify@thread.tacv2"}}],
	  "operator": "and",
	  "sortOrder": 0
	}`

	var step ApprovalFlowStepResponseSchema
	if err := json.Unmarshal([]byte(body), &step); err != nil {
		t.Fatal(err)
	}
	if len(step.ApprovalEntities) != 1 || len(step.NotifiedEntities) != 1 {
		t.Fatalf("step = %+v", step)
	}

	approval, err := step.ApprovalEntities[0].AsApprovalEntityTeamsChannelResponseSchema()
	if err != nil || approval.Type != TeamsChannel || approval.Entity.Id != "19:approve@thread.tacv2" {
		t.Errorf("approval = %+v, %v", approval, err)
	}

	notified, err := step.NotifiedEntities[0].AsApprovalEntityTeamsChannelResponseSchema()
	if err != nil || notified.Type != TeamsChannel || notified.Entity.Id != "19:notify@thread.tacv2" {
		t.Errorf("notified = %+v, %v", notified, err)
	}
}

func TestEnumApprovalEntityTeamsChannelValid(t *testing.T) {
	if !TeamsChannel.Valid() {
		t.Error("TeamsChannel must be valid")
	}
	if EnumApprovalEntityTeamsChannel("SlackChannel").Valid() {
		t.Error("SlackChannel must not be a valid Teams channel type")
	}
}
