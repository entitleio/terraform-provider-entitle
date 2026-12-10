package bulk

import (
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/diag"
)

func TestAddSkippedWarning(t *testing.T) {
	var diags diag.Diagnostics
	// "c" was skipped by a cleanup of an entity no longer in config: not reported.
	AddSkippedWarning(&diags, "roles", []string{"a", "b"}, []string{"b", "c"})

	if diags.HasError() || diags.WarningsCount() != 1 {
		t.Fatalf("diags = %v", diags)
	}
	w := diags.Warnings()[0]
	if w.Summary() != "Skipped 1 roles that no longer exist" {
		t.Errorf("summary = %q", w.Summary())
	}
	if !strings.HasSuffix(w.Detail(), ": b") {
		t.Errorf("detail = %q", w.Detail())
	}
}

func TestAddSkippedWarningNothingSkipped(t *testing.T) {
	var diags diag.Diagnostics
	AddSkippedWarning(&diags, "roles", []string{"a"}, nil)
	AddSkippedWarning(&diags, "roles", []string{"a"}, []string{"c"})
	if len(diags) != 0 {
		t.Fatalf("expected no diagnostics, got %v", diags)
	}
}

func TestAddNotEditableWarning(t *testing.T) {
	var diags diag.Diagnostics
	// Every not-editable ID is reported, also ones outside the configuration.
	AddNotEditableWarning(&diags, "roles", []string{"b", "c", "b"})

	if diags.HasError() || diags.WarningsCount() != 1 {
		t.Fatalf("diags = %v", diags)
	}
	w := diags.Warnings()[0]
	if w.Summary() != "Skipped 2 roles that cannot be edited" || !strings.HasSuffix(w.Detail(), ": b, c") {
		t.Errorf("summary = %q, detail = %q", w.Summary(), w.Detail())
	}

	var none diag.Diagnostics
	AddNotEditableWarning(&none, "roles", nil)
	if len(none) != 0 {
		t.Fatalf("expected no diagnostics, got %v", none)
	}
}

func TestAddResultWarnings(t *testing.T) {
	var diags diag.Diagnostics
	AddResultWarnings(&diags, "roles", []string{"a", "b"}, Result{Skipped: []string{"a"}, NotEditable: []string{"x"}})
	if diags.WarningsCount() != 2 {
		t.Fatalf("diags = %v, want a missing and a not-editable warning", diags)
	}
}
