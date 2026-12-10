package client

import (
	"encoding/json"
	"testing"
)

// workflow and owner have three states: left out, null (inherit), or a reference.
func TestNullableRefJSON(t *testing.T) {
	requestable := true
	for name, tc := range map[string]struct {
		update BulkSettingsUpdate
		want   string
	}{
		"left out":  {BulkSettingsUpdate{Requestable: &requestable}, `{"requestable":true}`},
		"inherit":   {BulkSettingsUpdate{Workflow: Inherit(), Owner: Inherit()}, `{"workflow":null,"owner":null}`},
		"reference": {BulkSettingsUpdate{Workflow: RefTo("w"), Owner: RefTo("o@example.com")}, `{"workflow":{"id":"w"},"owner":{"id":"o@example.com"}}`},
	} {
		t.Run(name, func(t *testing.T) {
			got, err := json.Marshal(tc.update)
			if err != nil {
				t.Fatal(err)
			}
			if string(got) != tc.want {
				t.Fatalf("got %s, want %s", got, tc.want)
			}

			// Round trip, as the fake APIs in the provider tests decode requests.
			var back BulkSettingsUpdate
			if err := json.Unmarshal(got, &back); err != nil {
				t.Fatal(err)
			}
			if !sameRef(back.Workflow, tc.update.Workflow) || !sameRef(back.Owner, tc.update.Owner) {
				t.Fatalf("round trip: got %+v / %+v, want %+v / %+v", back.Workflow, back.Owner, tc.update.Workflow, tc.update.Owner)
			}
		})
	}
}

func sameRef(a, b NullableRef) bool {
	if a.Set != b.Set || (a.Ref == nil) != (b.Ref == nil) {
		return false
	}
	return a.Ref == nil || a.Ref.Id == b.Ref.Id
}

// Inherit is a change, so an update that only clears a field is not empty.
func TestBulkSettingsUpdateIsEmpty(t *testing.T) {
	if !(BulkSettingsUpdate{}).IsEmpty() {
		t.Error("zero update should be empty")
	}
	if (BulkSettingsUpdate{Workflow: Inherit()}).IsEmpty() {
		t.Error("inherit workflow is a change")
	}
	if (BulkSettingsUpdate{Owner: RefTo("o")}).IsEmpty() {
		t.Error("owner reference is a change")
	}
}

// The role update keeps a workflow reset and drops the owner.
func TestAsRoleUpdateKeepsInherit(t *testing.T) {
	got, err := json.Marshal(BulkSettingsUpdate{Workflow: Inherit(), Owner: RefTo("o")}.AsRoleUpdate())
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != `{"workflow":null}` {
		t.Fatalf("got %s", got)
	}
}
