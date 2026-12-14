// Package bulk contains the logic shared by all bulk-update resources:
// chunking IDs, submitting asynchronous bulk jobs with bounded parallelism,
// retrying while another bulk operation holds the tenant lock (409), and
// polling jobs until they complete.
package bulk

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"sync"
	"time"

	"github.com/hashicorp/terraform-plugin-log/tflog"
	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/entitleio/terraform-provider-entitle/internal/client"
	"github.com/entitleio/terraform-provider-entitle/internal/provider/utils"
)

// DefaultTimeout bounds a whole Run when the caller's context has no deadline.
const DefaultTimeout = 60 * time.Minute

// Timings are the waits of an Executor: polling a job (growing from
// PollInterval to MaxPollInterval) and retrying while another bulk operation
// holds the tenant lock (growing from ConflictBackoff to MaxConflictBackoff).
type Timings struct {
	PollInterval       time.Duration
	MaxPollInterval    time.Duration
	ConflictBackoff    time.Duration
	MaxConflictBackoff time.Duration
}

// defaultTimings are used by NewExecutor. They are a variable only so that
// tests running the provider against a fake API can shorten them (see
// SetDefaultTimingsForTesting); users cannot configure them.
var defaultTimings = Timings{
	PollInterval:       1 * time.Second,
	MaxPollInterval:    15 * time.Second,
	ConflictBackoff:    2 * time.Second,
	MaxConflictBackoff: 30 * time.Second,
}

// FastTimingsForTesting are millisecond waits for tests against a fake API,
// whose jobs finish at once.
var FastTimingsForTesting = Timings{
	PollInterval:       time.Millisecond,
	MaxPollInterval:    5 * time.Millisecond,
	ConflictBackoff:    time.Millisecond,
	MaxConflictBackoff: 5 * time.Millisecond,
}

// SetDefaultTimingsForTesting replaces the timings of executors created from
// now on and returns a function that restores the previous ones, for use with
// t.Cleanup. It is meant for provider tests against a fake API, where real
// waits would add seconds per bulk job. Not safe for parallel tests.
func SetDefaultTimingsForTesting(t Timings) (restore func()) {
	prev := defaultTimings
	defaultTimings = t
	return func() { defaultTimings = prev }
}

// Submitted is the outcome of one bulk submit. The generated bulk responses
// differ per endpoint (roles vs resources and integrations), so each SubmitFunc
// copies the fields the executor needs into this common shape.
type Submitted struct {
	StatusCode int
	Body       []byte // the API error on a non-2xx status
	HasJob     bool   // the API accepted a job (202 with a result)
	JobID      openapi_types.UUID
	Count      int
}

// SubmitFunc sends one bulk request for the given chunk of IDs.
//
// The executor marks ctx with client.WithIdempotent, so the request is retried
// on 502/503/504 and network errors even though bulk endpoints use PATCH. A
// SubmitFunc must therefore only send updates that set values (applying the
// same request twice equals applying it once). If the first request was
// processed despite the error, the retry gets a 409 while that job runs, the
// executor waits it out, and an identical job runs after it: one bulk job runs
// per tenant at a time, so it cannot land after a later operation.
type SubmitFunc func(ctx context.Context, ids []string) (Submitted, error)

// Operation is a single logical bulk change applied to a set of IDs.
type Operation struct {
	// Name is used in logs and error messages, e.g. "add resource tags".
	Name string
	// IDs to apply the change to. Split into chunks of BulkConfig.ChunkSize.
	IDs []string
	// Submit sends the request for one chunk.
	Submit SubmitFunc
	// SkipMissingIDs drops IDs the API rejects and resubmits the rest, so one
	// entity does not block the change for every other entity:
	//   - 404 with params.ids: the entity no longer exists (e.g. deleted by a
	//     sync between plan and apply); reported in Result.Skipped.
	//   - 403 with params.ids: the API key cannot edit the entity (e.g. its
	//     integration is out of the key's scope); reported in Result.NotEditable.
	// A 404/403 without IDs, or about anything else (e.g. a missing workflow, an
	// invalid API key), still fails. Removals always set it; updates follow the
	// resource's skip_missing_ids.
	SkipMissingIDs bool
}

// Result summarises a completed Run.
type Result struct {
	// Queued is the number of items accepted by the API across all chunks.
	Queued int
	// Skipped lists IDs dropped because SkipMissingIDs was set and the API reported them missing (404).
	Skipped []string
	// NotEditable lists IDs dropped because SkipMissingIDs was set and the API
	// reported that they cannot be edited with this API key (403).
	NotEditable []string
}

// Executor runs bulk operations according to the provider-wide BulkConfig.
type Executor struct {
	client *client.ClientWithResponses
	config utils.BulkConfig

	PollInterval       time.Duration
	MaxPollInterval    time.Duration
	ConflictBackoff    time.Duration
	MaxConflictBackoff time.Duration
}

// NewExecutor creates an Executor with default timings.
func NewExecutor(c *client.ClientWithResponses, cfg utils.BulkConfig) *Executor {
	return &Executor{
		client:             c,
		config:             cfg,
		PollInterval:       defaultTimings.PollInterval,
		MaxPollInterval:    defaultTimings.MaxPollInterval,
		ConflictBackoff:    defaultTimings.ConflictBackoff,
		MaxConflictBackoff: defaultTimings.MaxConflictBackoff,
	}
}

// Config returns the bulk limits used by this executor.
func (e *Executor) Config() utils.BulkConfig { return e.config }

// RunAll runs operations sequentially, skipping ones with no IDs. It stops at the first error.
func (e *Executor) RunAll(ctx context.Context, ops ...Operation) (Result, error) {
	var total Result
	for _, op := range ops {
		res, err := e.Run(ctx, op)
		total.Queued += res.Queued
		total.Skipped = append(total.Skipped, res.Skipped...)
		total.NotEditable = append(total.NotEditable, res.NotEditable...)
		if err != nil {
			return total, err
		}
	}
	return total, nil
}

// Run applies a single operation: it chunks the IDs, submits the chunks with at
// most BulkConfig.Parallelism in flight, and waits for every job to finish.
func (e *Executor) Run(ctx context.Context, op Operation) (Result, error) {
	ids := Unique(op.IDs)
	if len(ids) == 0 {
		return Result{}, nil
	}
	if op.Submit == nil {
		return Result{}, fmt.Errorf("%s: no submit function configured", op.Name)
	}

	if _, ok := ctx.Deadline(); !ok {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, DefaultTimeout)
		defer cancel()
	}

	chunks := Chunk(ids, int(e.config.ChunkSize))
	workers := min(int(e.config.Parallelism), len(chunks))

	tflog.Info(ctx, "Starting bulk operation", map[string]any{
		"operation":   op.Name,
		"items":       len(ids),
		"chunks":      len(chunks),
		"parallelism": workers,
	})

	var (
		mu     sync.Mutex
		result Result
	)

	err := ForEach(ctx, workers, chunks, func(ctx context.Context, chunk []string) error {
		res, err := e.runChunk(ctx, op, chunk)
		mu.Lock()
		result.Queued += res.Queued
		result.Skipped = append(result.Skipped, res.Skipped...)
		result.NotEditable = append(result.NotEditable, res.NotEditable...)
		mu.Unlock()
		return err
	})
	if err != nil {
		return result, fmt.Errorf("%s: %w", op.Name, err)
	}

	tflog.Info(ctx, "Finished bulk operation", map[string]any{
		"operation":    op.Name,
		"queued":       result.Queued,
		"skipped":      len(result.Skipped),
		"not_editable": len(result.NotEditable),
	})

	return result, nil
}

func (e *Executor) runChunk(ctx context.Context, op Operation, ids []string) (Result, error) {
	var res Result

	for len(ids) > 0 {
		job, err := e.submit(ctx, op, ids)
		if err != nil {
			apiErr, ok := AsAPIError(err)
			if !ok || !op.SkipMissingIDs || len(apiErr.IDs) == 0 || (!apiErr.IsNotFound() && !apiErr.IsForbidden()) {
				return res, err
			}

			// Compare case-insensitively: configured UUIDs may be upper case,
			// the API reports them lower case.
			rejected := IntersectionFold(ids, apiErr.IDs)
			if len(rejected) == 0 {
				// The error refers to something other than the target IDs (e.g. owner/workflow).
				return res, err
			}

			if apiErr.IsForbidden() {
				tflog.Warn(ctx, "Skipping IDs that cannot be edited with this API key", map[string]any{
					"operation": op.Name,
					"ids":       rejected,
				})
				res.NotEditable = append(res.NotEditable, rejected...)
			} else {
				tflog.Warn(ctx, "Skipping IDs reported as not found", map[string]any{
					"operation": op.Name,
					"ids":       rejected,
				})
				res.Skipped = append(res.Skipped, rejected...)
			}
			ids = Difference(ids, rejected)
			continue
		}

		res.Queued += job.Count
		return res, e.wait(ctx, op, job.JobID)
	}

	return res, nil
}

// submit sends a chunk, retrying while another bulk operation is running (409).
func (e *Executor) submit(ctx context.Context, op Operation, ids []string) (Submitted, error) {
	backoff := e.ConflictBackoff

	for {
		resp, err := op.Submit(client.WithIdempotent(ctx), ids)
		if err != nil {
			return Submitted{}, err
		}

		switch code := resp.StatusCode; code {
		case http.StatusOK, http.StatusAccepted:
			if !resp.HasJob {
				return Submitted{}, fmt.Errorf("bulk request returned status %d without a job", code)
			}
			return resp, nil

		case http.StatusConflict:
			tflog.Debug(ctx, "Another bulk operation is in progress, retrying", map[string]any{
				"operation": op.Name,
				"backoff":   backoff.String(),
			})
			if err := sleep(ctx, backoff); err != nil {
				return Submitted{}, fmt.Errorf("waiting for another bulk operation to finish: %w", err)
			}
			backoff = min(backoff*2, e.MaxConflictBackoff)

		default:
			return Submitted{}, NewAPIError(code, resp.Body)
		}
	}
}

// wait polls a job until it reaches a terminal status.
func (e *Executor) wait(ctx context.Context, op Operation, jobID openapi_types.UUID) error {
	interval := e.PollInterval

	for {
		if err := sleep(ctx, interval); err != nil {
			return fmt.Errorf("waiting for bulk operation %s: %w", jobID, err)
		}

		resp, err := e.client.BulkOperationsShowWithResponse(ctx, jobID)
		if err != nil {
			return fmt.Errorf("polling bulk operation %s: %w", jobID, err)
		}
		if resp.StatusCode() != http.StatusOK || resp.JSON200 == nil {
			return fmt.Errorf("polling bulk operation %s: %w", jobID, NewAPIError(resp.StatusCode(), resp.Body))
		}

		status := resp.JSON200.Result
		tflog.Debug(ctx, "Bulk operation progress", map[string]any{
			"operation": op.Name,
			"job_id":    jobID.String(),
			"status":    string(status.Status),
			"processed": status.Processed,
			"total":     status.Total,
		})

		switch status.Status {
		case client.BulkOperationStateCompleted:
			return nil
		case client.BulkOperationStateFailed:
			return &JobFailedError{
				JobID:     jobID.String(),
				Message:   utils.StringValue(status.Error),
				Processed: status.Processed,
				Total:     status.Total,
			}
		case client.BulkOperationStateQueued, client.BulkOperationStateRunning:
			// Still in progress: keep polling.
		default:
			// A status this provider does not know (e.g. a future "cancelled")
			// would otherwise be polled until the 60-minute timeout.
			return fmt.Errorf("bulk operation %s returned unknown status %q", jobID, status.Status)
		}

		interval = min(interval*3/2, e.MaxPollInterval)
	}
}

func sleep(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return fmt.Errorf("timed out: %w", ctx.Err())
		}
		return ctx.Err()
	case <-t.C:
		return nil
	}
}
