package provider

import (
	"context"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/entitleio/terraform-provider-entitle/internal/client"
)

func TestResolveRetryConfig(t *testing.T) {
	env := func(vals map[string]string) func(string) string {
		return func(k string) string { return vals[k] }
	}
	nullModel := func() *RetryProviderModel {
		return &RetryProviderModel{MaxAttempts: types.Int64Null(), Budget: types.StringNull()}
	}

	tests := []struct {
		name    string
		model   *RetryProviderModel
		env     map[string]string
		want    client.RetryConfig
		wantErr bool
	}{
		{
			name: "no block, no env uses defaults",
			want: client.DefaultRetryConfig(),
		},
		{
			name:  "empty block uses defaults",
			model: nullModel(),
			want:  client.DefaultRetryConfig(),
		},
		{
			name:  "config values",
			model: &RetryProviderModel{MaxAttempts: types.Int64Value(20), Budget: types.StringValue("30m")},
			want:  client.RetryConfig{MaxAttempts: 20, Budget: 30 * time.Minute},
		},
		{
			name: "env values",
			env:  map[string]string{envRetryMaxAttempts: "15", envRetryBudget: "90s"},
			want: client.RetryConfig{MaxAttempts: 15, Budget: 90 * time.Second},
		},
		{
			name:  "config overrides env",
			model: &RetryProviderModel{MaxAttempts: types.Int64Value(3), Budget: types.StringNull()},
			env:   map[string]string{envRetryMaxAttempts: "15", envRetryBudget: "90s"},
			want:  client.RetryConfig{MaxAttempts: 3, Budget: 90 * time.Second},
		},
		{
			name:    "invalid attempts env",
			env:     map[string]string{envRetryMaxAttempts: "many"},
			wantErr: true,
		},
		{
			name:    "attempts env out of range",
			env:     map[string]string{envRetryMaxAttempts: "0"},
			wantErr: true,
		},
		{
			name:    "invalid budget env",
			env:     map[string]string{envRetryBudget: "10 minutes"},
			wantErr: true,
		},
		{
			name:    "budget env too short",
			env:     map[string]string{envRetryBudget: "500ms"},
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, diags := resolveRetryConfig(tt.model, env(tt.env))
			if diags.HasError() != tt.wantErr {
				t.Fatalf("unexpected diagnostics: %v", diags)
			}
			if tt.wantErr {
				return
			}
			if got != tt.want {
				t.Fatalf("got %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestDurationValidator(t *testing.T) {
	v := durationValidator{min: time.Second}
	for value, wantErr := range map[string]bool{
		"10m":   false,
		"90s":   false,
		"1h30m": false,
		"1s":    false,
		"500ms": true,
		"10":    true,
		"soon":  true,
	} {
		resp := &validator.StringResponse{}
		v.ValidateString(context.Background(), validator.StringRequest{
			Path:        path.Root("retry").AtName("budget"),
			ConfigValue: types.StringValue(value),
		}, resp)
		if resp.Diagnostics.HasError() != wantErr {
			t.Errorf("%q: error = %v, want %v", value, resp.Diagnostics.HasError(), wantErr)
		}
	}
}

func TestFormatDuration(t *testing.T) {
	for d, want := range map[time.Duration]string{
		10 * time.Minute: "10m",
		90 * time.Second: "1m30s",
		time.Second:      "1s",
	} {
		if got := formatDuration(d); got != want {
			t.Errorf("formatDuration(%v) = %q, want %q", d, got, want)
		}
	}
}
