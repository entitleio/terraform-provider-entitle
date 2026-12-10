package provider

// The provider's retry block: how persistently API requests are retried on
// 429 (rate limited), 502/504 and transport errors.

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/provider/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/entitleio/terraform-provider-entitle/internal/client"
)

const (
	envRetryMaxAttempts = "ENTITLE_RETRY_MAX_ATTEMPTS"
	envRetryBudget      = "ENTITLE_RETRY_BUDGET"

	maxRetryAttempts = 50
	minRetryBudget   = time.Second
)

// RetryProviderModel describes the provider-wide retry settings.
type RetryProviderModel struct {
	MaxAttempts types.Int64  `tfsdk:"max_attempts"`
	Budget      types.String `tfsdk:"budget"`
}

func retryBlockSchema() schema.SingleNestedBlock {
	attemptsDesc := fmt.Sprintf("Maximum number of attempts per API request, including the first one, when the API "+
		"rate-limits (429) or is temporarily unavailable (502/503/504), or a network error occurs. Rate-limited requests are "+
		"always retried; the other errors for every request except creates. Between %d and %d. Defaults to `%d`. "+
		"Can also be set via the `%s` environment variable.",
		1, maxRetryAttempts, client.DefaultRetryMaxAttempts, envRetryMaxAttempts)
	budgetDesc := fmt.Sprintf("Maximum total time for one API request, including all attempts and the waits between them, "+
		"as a duration such as `\"10m\"` or `\"90s\"`. When the next wait would not fit, the last response (e.g. the 429) is "+
		"returned. At least `1s`. Defaults to `\"%s\"`. Can also be set via the `%s` environment variable.",
		formatDuration(client.DefaultRetryBudget), envRetryBudget)

	return schema.SingleNestedBlock{
		MarkdownDescription: "Provider-wide retry settings for API requests. Waits follow the API's `Retry-After` header in full " +
			"(plus up to 25%) when present; otherwise they double after each attempt, from up to 2s to up to 64s, each picked at " +
			"random between half and the full value, so parallel requests do not retry in lockstep.",
		Description: "Provider-wide retry settings for API requests.",
		Attributes: map[string]schema.Attribute{
			"max_attempts": schema.Int64Attribute{
				MarkdownDescription: attemptsDesc,
				Description:         attemptsDesc,
				Optional:            true,
				Validators:          []validator.Int64{int64validator.Between(1, maxRetryAttempts)},
			},
			"budget": schema.StringAttribute{
				MarkdownDescription: budgetDesc,
				Description:         budgetDesc,
				Optional:            true,
				Validators:          []validator.String{durationValidator{min: minRetryBudget}},
			},
		},
	}
}

// resolveRetryConfig builds the effective retry configuration. Precedence:
// provider configuration, then environment variables, then defaults.
func resolveRetryConfig(model *RetryProviderModel, getenv func(string) string) (client.RetryConfig, diag.Diagnostics) {
	var diags diag.Diagnostics
	cfg := client.DefaultRetryConfig()

	attempts, budget := types.Int64Null(), types.StringNull()
	if model != nil {
		attempts, budget = model.MaxAttempts, model.Budget
	}

	switch raw := getenv(envRetryMaxAttempts); {
	case !attempts.IsNull() && !attempts.IsUnknown():
		cfg.MaxAttempts = int(attempts.ValueInt64())
	case raw != "":
		v, err := strconv.Atoi(raw)
		if err != nil || v < 1 || v > maxRetryAttempts {
			diags.AddAttributeError(path.Root("retry").AtName("max_attempts"), "Invalid Retry Configuration",
				fmt.Sprintf("The %s environment variable must be an integer between 1 and %d, got: %q.", envRetryMaxAttempts, maxRetryAttempts, raw))
		} else {
			cfg.MaxAttempts = v
		}
	}

	switch raw := getenv(envRetryBudget); {
	case !budget.IsNull() && !budget.IsUnknown():
		// Already validated by the schema.
		if d, err := time.ParseDuration(budget.ValueString()); err == nil {
			cfg.Budget = d
		}
	case raw != "":
		d, err := time.ParseDuration(raw)
		if err != nil || d < minRetryBudget {
			diags.AddAttributeError(path.Root("retry").AtName("budget"), "Invalid Retry Configuration",
				fmt.Sprintf("The %s environment variable must be a duration of at least %s (e.g. \"10m\"), got: %q.", envRetryBudget, minRetryBudget, raw))
		} else {
			cfg.Budget = d
		}
	}

	return cfg, diags
}

// durationValidator accepts a Go duration string (e.g. "10m", "90s") of at least min.
type durationValidator struct {
	min time.Duration
}

func (v durationValidator) Description(context.Context) string {
	return fmt.Sprintf("must be a duration such as \"10m\" or \"90s\", at least %s", formatDuration(v.min))
}

func (v durationValidator) MarkdownDescription(ctx context.Context) string { return v.Description(ctx) }

func (v durationValidator) ValidateString(ctx context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	d, err := time.ParseDuration(req.ConfigValue.ValueString())
	if err != nil || d < v.min {
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid Duration",
			fmt.Sprintf("Value %s, got: %q.", v.Description(ctx), req.ConfigValue.ValueString()))
	}
}

// formatDuration prints whole minutes as "10m" instead of time.Duration's "10m0s".
func formatDuration(d time.Duration) string {
	if d >= time.Minute && d%time.Minute == 0 {
		return fmt.Sprintf("%dm", int(d/time.Minute))
	}
	return d.String()
}
