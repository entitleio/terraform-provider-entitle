package bulk

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/entitleio/terraform-provider-entitle/internal/client"
	"github.com/entitleio/terraform-provider-entitle/internal/provider/utils"
)

// fakeAPI emulates the bulk resources endpoint and the bulk operations endpoint.
type fakeAPI struct {
	mu sync.Mutex

	conflictsLeft int // number of 409 responses to return before accepting
	// serverErrorsLeft submissions fail with 502 before anything is processed.
	serverErrorsLeft int
	// lostResponsesLeft submissions are processed (a job is created and holds
	// the tenant lock, so the next submission gets a 409) but answered with 504.
	lostResponsesLeft int
	missing           map[string]bool // lower-case IDs reported as not found (lower case, like the API)
	forbidden         map[string]bool // lower-case IDs the API key may not edit (403 with params.ids)
	forbidAll         bool            // every submission fails with 403 without params.ids
	// jobStatus is reported from the second poll on; firstStatus on the first
	// poll (default running).
	jobStatus   client.BulkOperationState
	firstStatus client.BulkOperationState
	jobError    string
	submitted   [][]string // IDs of accepted submissions
	bodies      []client.IntegrationResourcesBulkUpdateBodySchema
	polls       map[string]int // jobId -> number of polls
}

func (f *fakeAPI) handler(t *testing.T) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		// The generated client decodes a body only when Content-Type is JSON.
		w.Header().Set("Content-Type", "application/json")

		switch {
		case r.Method == http.MethodPatch && r.URL.Path == "/public/v1/resources/bulk":
			if r.Header.Get("Authorization") != "Bearer token" {
				t.Errorf("missing auth header")
			}
			var body client.IntegrationResourcesBulkUpdateBodySchema
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Errorf("decode: %v", err)
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			ids := testNames(body.Ids)

			if f.serverErrorsLeft > 0 {
				f.serverErrorsLeft--
				w.WriteHeader(http.StatusBadGateway)
				return
			}

			if f.conflictsLeft > 0 {
				f.conflictsLeft--
				w.WriteHeader(http.StatusConflict)
				_, _ = w.Write([]byte(`{"errorId":"bulk.conflict","message":"busy"}`))
				return
			}

			var missing []string
			for _, id := range ids {
				if f.missing[strings.ToLower(id)] {
					missing = append(missing, strings.ToLower(id))
				}
			}
			if f.forbidAll {
				w.WriteHeader(http.StatusForbidden)
				_, _ = w.Write([]byte(`{"errorId":"auth.forbidden","message":"forbidden"}`))
				return
			}

			if len(missing) == 0 {
				var forbidden []string
				for _, id := range ids {
					if f.forbidden[strings.ToLower(id)] {
						forbidden = append(forbidden, strings.ToLower(id))
					}
				}
				if len(forbidden) > 0 {
					w.WriteHeader(http.StatusForbidden)
					_ = json.NewEncoder(w).Encode(map[string]any{
						"errorId": "resource.notEditable",
						"message": "some resources cannot be edited",
						"params":  map[string]any{"ids": forbidden},
					})
					return
				}
			}

			if len(missing) > 0 {
				w.WriteHeader(http.StatusNotFound)
				_ = json.NewEncoder(w).Encode(map[string]any{
					"errorId": "resource.notFound",
					"message": "not found",
					"params":  map[string]any{"ids": missing},
				})
				return
			}

			if f.lostResponsesLeft > 0 {
				f.lostResponsesLeft--
				f.submitted = append(f.submitted, ids)
				f.bodies = append(f.bodies, body)
				f.conflictsLeft++ // the job created above is running
				w.WriteHeader(http.StatusGatewayTimeout)
				return
			}

			f.submitted = append(f.submitted, ids)
			f.bodies = append(f.bodies, body)
			w.WriteHeader(http.StatusAccepted)
			_ = json.NewEncoder(w).Encode(client.BulkOperationQueuedResponseSchema{
				Result: client.BulkOperationQueuedResultSchema{JobId: uuid.New(), Count: len(ids)},
			})

		case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/public/v1/bulkOperations/"):
			jobID := strings.TrimPrefix(r.URL.Path, "/public/v1/bulkOperations/")
			f.polls[jobID]++

			status := client.BulkOperationStateRunning
			if f.firstStatus != "" {
				status = f.firstStatus
			}
			if f.polls[jobID] > 1 {
				status = f.jobStatus
			}
			res := client.BulkOperationStatusResultSchema{Status: status, Processed: 1, Total: 1}
			if status == client.BulkOperationStateFailed {
				res.Error = &f.jobError
			}
			_ = json.NewEncoder(w).Encode(client.BulkOperationStatusResponseSchema{Result: res})

		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusTeapot)
		}
	})
}

func newTestExecutor(t *testing.T, api *fakeAPI, cfg utils.BulkConfig) *Executor {
	t.Helper()
	if api.polls == nil {
		api.polls = map[string]int{}
	}
	if api.jobStatus == "" {
		api.jobStatus = client.BulkOperationStateCompleted
	}

	srv := httptest.NewServer(api.handler(t))
	t.Cleanup(srv.Close)

	// The provider's retry doer, with fast waits, so 5xx handling is exercised.
	doer := client.NewRetryDoer(http.DefaultClient, client.RetryConfig{BaseBackoff: time.Millisecond})
	c, err := client.NewClientWithResponses(srv.URL,
		client.WithHTTPClient(doer),
		client.WithRequestEditorFn(client.SetBearerToken("token")),
	)
	if err != nil {
		t.Fatal(err)
	}

	e := NewExecutor(c, cfg)
	e.PollInterval = time.Millisecond
	e.MaxPollInterval = 2 * time.Millisecond
	e.ConflictBackoff = time.Millisecond
	e.MaxConflictBackoff = 2 * time.Millisecond
	return e
}

func tagsOp(e *Executor, ids []string, skipMissing bool) Operation {
	add := []string{"pci"}
	submit := ResourcesUpdate(e.client, client.IntegrationResourcesBulkUpdateFieldsSchema{
		Tags: &client.IntegrationResourcesBulkTagsUpdateSchema{Add: &add},
	})
	return Operation{
		Name:           "add tags",
		IDs:            ids,
		SkipMissingIDs: skipMissing,
		// The generated body takes UUIDs; short test names ("a", "role-0420")
		// are sent as derived UUIDs, which the fake maps back (testNames).
		Submit: func(ctx context.Context, ids []string) (Submitted, error) {
			return submit(ctx, testUUIDs(ids))
		},
	}
}

// testIDs maps a sent UUID (lower case, as serialized) to the test's ID.
var testIDs sync.Map

// testUUIDs converts test IDs into UUIDs: real UUIDs are kept as written,
// other names get a derived UUID. Both are remembered for testNames.
func testUUIDs(ids []string) []string {
	out := make([]string, len(ids))
	for i, id := range ids {
		u, err := uuid.Parse(id)
		if err != nil {
			u = uuid.NewSHA1(uuid.NameSpaceOID, []byte(id))
		}
		testIDs.Store(u.String(), id)
		out[i] = u.String()
	}
	return out
}

// testNames converts the UUIDs the fake received back into the test's IDs.
func testNames(ids []uuid.UUID) []string {
	out := make([]string, len(ids))
	for i, u := range ids {
		out[i] = u.String()
		if name, ok := testIDs.Load(u.String()); ok {
			if s, ok := name.(string); ok {
				out[i] = s
			}
		}
	}
	return out
}

func TestExecutorChunksAndWaits(t *testing.T) {
	api := &fakeAPI{}
	e := newTestExecutor(t, api, utils.BulkConfig{ChunkSize: 2, Parallelism: 2})

	res, err := e.Run(context.Background(), tagsOp(e, []string{"a", "b", "c", "d", "e", "a"}, false))
	if err != nil {
		t.Fatal(err)
	}

	if res.Queued != 5 {
		t.Fatalf("queued = %d, want 5", res.Queued)
	}

	if len(api.submitted) != 3 {
		t.Fatalf("submissions = %d, want 3", len(api.submitted))
	}

	var all []string
	for _, s := range api.submitted {
		if len(s) > 2 {
			t.Fatalf("chunk larger than chunk_size: %v", s)
		}
		all = append(all, s...)
	}
	sort.Strings(all)
	if strings.Join(all, ",") != "a,b,c,d,e" {
		t.Fatalf("submitted ids = %v", all)
	}

	if got := *api.bodies[0].Update.Tags.Add; len(got) != 1 || got[0] != "pci" {
		t.Fatalf("unexpected tags body: %v", got)
	}
}

func TestExecutorRetriesConflict(t *testing.T) {
	api := &fakeAPI{conflictsLeft: 3}
	e := newTestExecutor(t, api, utils.DefaultBulkConfig())

	if _, err := e.Run(context.Background(), tagsOp(e, []string{"a"}, false)); err != nil {
		t.Fatal(err)
	}
	if api.conflictsLeft != 0 || len(api.submitted) != 1 {
		t.Fatalf("conflicts left = %d, submissions = %d", api.conflictsLeft, len(api.submitted))
	}
}

func TestExecutorNotFound(t *testing.T) {
	api := &fakeAPI{missing: map[string]bool{"b": true}}
	e := newTestExecutor(t, api, utils.DefaultBulkConfig())

	_, err := e.Run(context.Background(), tagsOp(e, []string{"a", "b"}, false))
	apiErr, ok := AsAPIError(err)
	if !ok || !apiErr.IsNotFound() || len(apiErr.IDs) != 1 || apiErr.IDs[0] != "b" {
		t.Fatalf("expected not found error for b, got %v", err)
	}

	if len(api.submitted) != 0 {
		t.Fatal("nothing should be applied")
	}
}

func TestExecutorSkipMissing(t *testing.T) {
	api := &fakeAPI{missing: map[string]bool{"b": true}}
	e := newTestExecutor(t, api, utils.DefaultBulkConfig())

	res, err := e.Run(context.Background(), tagsOp(e, []string{"a", "b", "c"}, true))
	if err != nil {
		t.Fatal(err)
	}

	if len(res.Skipped) != 1 || res.Skipped[0] != "b" {
		t.Fatalf("skipped = %v", res.Skipped)
	}

	if len(api.submitted) != 1 || strings.Join(api.submitted[0], ",") != "a,c" {
		t.Fatalf("submitted = %v", api.submitted)
	}
}

// Five IDs, one deleted: the chunk is resent with the other four. Configured
// IDs may be upper case while the API reports missing ones in lower case.
func TestExecutorSkipMissingFiveIDs(t *testing.T) {
	ids := []string{
		"AAAAAAAA-0000-4000-8000-000000000001",
		"AAAAAAAA-0000-4000-8000-000000000002",
		"AAAAAAAA-0000-4000-8000-000000000003",
		"AAAAAAAA-0000-4000-8000-000000000004",
		"AAAAAAAA-0000-4000-8000-000000000005",
	}
	api := &fakeAPI{missing: map[string]bool{strings.ToLower(ids[2]): true}}
	e := newTestExecutor(t, api, utils.DefaultBulkConfig())

	res, err := e.Run(context.Background(), tagsOp(e, ids, true))
	if err != nil {
		t.Fatal(err)
	}

	if !slices.Equal(res.Skipped, []string{ids[2]}) {
		t.Fatalf("skipped = %v, want [%s]", res.Skipped, ids[2])
	}

	want := []string{ids[0], ids[1], ids[3], ids[4]}
	if len(api.submitted) != 1 || !slices.Equal(api.submitted[0], want) {
		t.Fatalf("submitted = %v, want one request with %v", api.submitted, want)
	}

	if res.Queued != 4 {
		t.Fatalf("queued = %d, want 4", res.Queued)
	}
}

// One missing ID among many chunks (a sync deleted it before apply): its chunk
// is resent without it and every other chunk is applied, none cancelled.
func TestExecutorSkipMissingAcrossChunks(t *testing.T) {
	ids := make([]string, 1000)
	for i := range ids {
		ids[i] = fmt.Sprintf("role-%04d", i)
	}
	const deleted = "role-0420"

	api := &fakeAPI{missing: map[string]bool{deleted: true}}
	e := newTestExecutor(t, api, utils.BulkConfig{ChunkSize: 100, Parallelism: 4})

	res, err := e.Run(context.Background(), tagsOp(e, ids, true))
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Skipped) != 1 || res.Skipped[0] != deleted {
		t.Fatalf("skipped = %v", res.Skipped)
	}

	if res.Queued != len(ids)-1 {
		t.Fatalf("queued = %d, want %d", res.Queued, len(ids)-1)
	}

	if len(api.submitted) != 10 {
		t.Fatalf("accepted submissions = %d, want 10", len(api.submitted))
	}

	var all []string
	for _, s := range api.submitted {
		all = append(all, s...)
	}

	if len(all) != len(ids)-1 || slices.Contains(all, deleted) {
		t.Fatalf("submitted %d ids (deleted included: %v), want %d without it", len(all), slices.Contains(all, deleted), len(ids)-1)
	}
}

// A bulk submit (PATCH) failing with 502 before being processed is retried and
// accepted; the operation succeeds with one job.
func TestExecutorRetriesServerError(t *testing.T) {
	api := &fakeAPI{serverErrorsLeft: 1}
	e := newTestExecutor(t, api, utils.DefaultBulkConfig())

	res, err := e.Run(context.Background(), tagsOp(e, []string{"a", "b"}, false))
	if err != nil {
		t.Fatal(err)
	}
	if api.serverErrorsLeft != 0 || len(api.submitted) != 1 || res.Queued != 2 {
		t.Fatalf("server errors left = %d, submissions = %v, queued = %d", api.serverErrorsLeft, api.submitted, res.Queued)
	}
}

// A bulk submit processed by the API whose response is lost (504): the retry
// gets a 409 while that job runs, the executor waits it out, and an identical
// job runs after it. The update is applied twice, which is harmless because
// bulk updates set values, and the operation succeeds.
func TestExecutorLostResponseIsResubmitted(t *testing.T) {
	api := &fakeAPI{lostResponsesLeft: 1}
	e := newTestExecutor(t, api, utils.DefaultBulkConfig())

	if _, err := e.Run(context.Background(), tagsOp(e, []string{"a", "b"}, false)); err != nil {
		t.Fatal(err)
	}
	if len(api.submitted) != 2 || api.conflictsLeft != 0 {
		t.Fatalf("submissions = %v, conflicts left = %d; want the lost job plus one resubmission", api.submitted, api.conflictsLeft)
	}
	for _, s := range api.submitted {
		if strings.Join(s, ",") != "a,b" {
			t.Fatalf("submission %v, want a,b", s)
		}
	}
}

// An ID the API key may not edit (403 with params.ids) is skipped like a
// missing one, reported separately, and the rest of the chunk is applied.
func TestExecutorSkipNotEditable(t *testing.T) {
	api := &fakeAPI{forbidden: map[string]bool{"b": true}}
	e := newTestExecutor(t, api, utils.DefaultBulkConfig())

	res, err := e.Run(context.Background(), tagsOp(e, []string{"a", "b", "c"}, true))
	if err != nil {
		t.Fatal(err)
	}

	if !slices.Equal(res.NotEditable, []string{"b"}) || len(res.Skipped) != 0 {
		t.Fatalf("not editable = %v, skipped = %v", res.NotEditable, res.Skipped)
	}

	if len(api.submitted) != 1 || strings.Join(api.submitted[0], ",") != "a,c" {
		t.Fatalf("submitted = %v", api.submitted)
	}
}

// Missing and not-editable IDs in the same chunk are both skipped, each in its own list.
func TestExecutorSkipMissingAndNotEditable(t *testing.T) {
	api := &fakeAPI{missing: map[string]bool{"a": true}, forbidden: map[string]bool{"c": true}}
	e := newTestExecutor(t, api, utils.DefaultBulkConfig())

	res, err := e.Run(context.Background(), tagsOp(e, []string{"a", "b", "c"}, true))
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(res.Skipped, []string{"a"}) || !slices.Equal(res.NotEditable, []string{"c"}) {
		t.Fatalf("skipped = %v, not editable = %v", res.Skipped, res.NotEditable)
	}
	if len(api.submitted) != 1 || strings.Join(api.submitted[0], ",") != "b" {
		t.Fatalf("submitted = %v", api.submitted)
	}
}

// Without SkipMissingIDs (an update without skip_missing_ids) a 403 with IDs fails.
func TestExecutorNotEditableFailsWithoutSkip(t *testing.T) {
	api := &fakeAPI{forbidden: map[string]bool{"b": true}}
	e := newTestExecutor(t, api, utils.DefaultBulkConfig())

	_, err := e.Run(context.Background(), tagsOp(e, []string{"a", "b"}, false))
	apiErr, ok := AsAPIError(err)
	if !ok || !apiErr.IsForbidden() || !slices.Equal(apiErr.IDs, []string{"b"}) {
		t.Fatalf("expected a 403 naming b, got %v", err)
	}
	if len(api.submitted) != 0 {
		t.Fatal("nothing should be applied")
	}
}

// A 403 without IDs (e.g. an API key without bulk access) always fails.
func TestExecutorForbiddenWithoutIDsFails(t *testing.T) {
	api := &fakeAPI{forbidAll: true}
	e := newTestExecutor(t, api, utils.DefaultBulkConfig())

	_, err := e.Run(context.Background(), tagsOp(e, []string{"a"}, true))
	apiErr, ok := AsAPIError(err)
	if !ok || !apiErr.IsForbidden() || len(apiErr.IDs) != 0 {
		t.Fatalf("expected a 403 without ids, got %v", err)
	}
}

func TestExecutorJobFailed(t *testing.T) {
	api := &fakeAPI{jobStatus: client.BulkOperationStateFailed, jobError: "boom"}
	e := newTestExecutor(t, api, utils.DefaultBulkConfig())

	_, err := e.Run(context.Background(), tagsOp(e, []string{"a"}, false))
	var jobErr *JobFailedError
	if !errors.As(err, &jobErr) || jobErr.Message != "boom" {
		t.Fatalf("expected job failed error, got %v", err)
	}
}

// A queued job is polled like a running one until it completes.
func TestExecutorWaitsForQueuedJob(t *testing.T) {
	api := &fakeAPI{firstStatus: client.BulkOperationStateQueued}
	e := newTestExecutor(t, api, utils.DefaultBulkConfig())

	if _, err := e.Run(context.Background(), tagsOp(e, []string{"a"}, false)); err != nil {
		t.Fatal(err)
	}
	for id, n := range api.polls {
		if n != 2 {
			t.Fatalf("job %s polled %d times, want 2 (queued, then completed)", id, n)
		}
	}
}

// An unknown job status fails at once instead of polling until the timeout.
func TestExecutorUnknownJobStatusFails(t *testing.T) {
	api := &fakeAPI{jobStatus: "cancelled"}
	e := newTestExecutor(t, api, utils.DefaultBulkConfig())

	_, err := e.Run(context.Background(), tagsOp(e, []string{"a"}, false))
	if err == nil || !strings.Contains(err.Error(), `unknown status "cancelled"`) {
		t.Fatalf("expected an unknown status error, got %v", err)
	}
	for id, n := range api.polls {
		if n != 2 {
			t.Fatalf("job %s polled %d times, want 2 (running, then cancelled)", id, n)
		}
	}
}

func TestExecutorEmptyIsNoop(t *testing.T) {
	api := &fakeAPI{}
	e := newTestExecutor(t, api, utils.DefaultBulkConfig())

	if _, err := e.RunAll(context.Background(), tagsOp(e, nil, false), tagsOp(e, []string{}, true)); err != nil {
		t.Fatal(err)
	}
	if len(api.submitted) != 0 {
		t.Fatal("expected no requests")
	}
}

func TestFilterIDs(t *testing.T) {
	kept, err := FilterIDs(context.Background(), 3, []string{"a", "b", "c", "d"}, func(_ context.Context, id string) (bool, error) {
		return id != "b", nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(kept, ",") != "a,c,d" {
		t.Fatalf("kept = %v", kept)
	}

	_, err = FilterIDs(context.Background(), 2, []string{"a", "b"}, func(_ context.Context, id string) (bool, error) {
		return false, errors.New("fail")
	})
	if err == nil {
		t.Fatal("expected error")
	}
}

// Executors created after SetDefaultTimingsForTesting use the given timings;
// restore brings the real ones back.
func TestSetDefaultTimingsForTesting(t *testing.T) {
	def := NewExecutor(nil, utils.DefaultBulkConfig())
	if def.PollInterval != time.Second || def.ConflictBackoff != 2*time.Second {
		t.Fatalf("default timings = %v / %v", def.PollInterval, def.ConflictBackoff)
	}

	restore := SetDefaultTimingsForTesting(FastTimingsForTesting)
	fast := NewExecutor(nil, utils.DefaultBulkConfig())
	if fast.PollInterval != FastTimingsForTesting.PollInterval || fast.MaxConflictBackoff != FastTimingsForTesting.MaxConflictBackoff {
		t.Fatalf("fast timings not applied: %v / %v", fast.PollInterval, fast.MaxConflictBackoff)
	}

	restore()
	if again := NewExecutor(nil, utils.DefaultBulkConfig()); again.PollInterval != time.Second {
		t.Fatalf("restore did not bring the defaults back: %v", again.PollInterval)
	}
}
