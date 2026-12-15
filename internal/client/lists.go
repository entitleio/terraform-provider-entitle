package client

// List calls for resources, roles and integrations on top of the generated
// client: ListQuery is the provider-facing query, converted per endpoint into
// the generated ...IndexParams, and ListAll / ListAllPaged read every page.

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/google/uuid"
	openapi_types "github.com/oapi-codegen/runtime/types"
)

// MaxListIDs is the maximum number of IDs accepted by the ids list filter.
const MaxListIDs = 100

// MaxListPerPage is the maximum page size of list endpoints.
const MaxListPerPage = 100

// IDsOperator controls how the ids filter is matched.
type IDsOperator string

const (
	IDsOperatorIs    IDsOperator = "is"
	IDsOperatorIsNot IDsOperator = "isNot"
)

// Defaults sent for unset filter operators, so results do not depend on the
// API's own defaults. An operator is only sent together with its values.
const (
	DefaultOperator           = "is"
	DefaultMaintainerOperator = "contains"
	DefaultNameOperator       = "contains"
	DefaultTagsRelation       = "or"
	DefaultNameRelation       = "or"
)

// ListQuery holds the query parameters shared by the list endpoints. Zero
// values are omitted. Not every endpoint supports every parameter.
type ListQuery struct {
	IDs         []string
	IDsOperator IDsOperator
	AfterID     string
	Page        int
	PerPage     int
	Search      string
	ExternalID  string

	IntegrationID string // resources, roles
	ResourceID    string // roles

	// Role, resource and integration filters.
	Requestable        *bool
	WorkflowIDs        []string
	WorkflowIDOperator string // is, isNot

	// Resource and integration filters.
	OwnerIDs             []string
	OwnerIDOperator      string // is, isNot
	MaintainerIDs        []string
	MaintainerIDOperator string // contains, notContains

	// Integration filters (GET /public/v1/integrations).
	Names                 []string // must not contain commas
	NameOperator          string   // contains, notContains
	NameRelation          string   // and, or
	ApplicationIDs        []string
	ApplicationIDOperator string // is, isNot

	// Resource filters (GET /public/v1/resources).
	Types        []string
	TypeOperator string // is, isNot, contains, notContains
	Tags         []string
	TagsOperator string // is, isNot
	TagsRelation string // and, or

	// Role filters (GET /public/v1/roles).
	ResourceTypes        []string
	ResourceTypeOperator string // is, isNot, contains, notContains
	ResourceTags         []string
	ResourceTagsOperator string // is, isNot
	ResourceTagsRelation string // and, or
}

// ListFunc performs one list call.
type ListFunc[T any] func(ctx context.Context, q ListQuery) (*ListResponse[T], error)

// maxListPages bounds ListAll so a misbehaving API cannot loop forever.
const maxListPages = 100_000

// ListAll reads every page of a list endpoint with the afterId cursor, which
// does not skip or repeat items while the list changes, and returns all items
// sorted by ID (the cursor order). Page, PerPage and AfterID of q are ignored.
//
// It stops on an empty page, not on a short one: if the server applies a
// smaller page size than requested, a short page is not the last, and
// stopping there would silently return an incomplete list. This costs one
// extra request per list. The API does not accept afterId
// together with search, so a query with Search is rejected; filter by name locally.
//
// When a call returns a non-200 status, ListAll stops and returns that
// response with a nil error; the caller reports it (Body holds the API error).
// On success the returned response is the last page's.
func ListAll[T any](ctx context.Context, q ListQuery, call ListFunc[T], idOf func(T) string) ([]T, *ListResponse[T], error) {
	if q.Search != "" {
		return nil, nil, fmt.Errorf("ListAll does not support search: the API does not accept it with the afterId cursor")
	}
	q.PerPage = MaxListPerPage
	q.Page = 0
	q.AfterID = ""

	var all []T
	for range maxListPages {
		resp, err := call(ctx, q)
		if err != nil {
			return nil, nil, err
		}
		if resp.StatusCode() != http.StatusOK {
			return nil, resp, nil
		}

		if len(resp.Result) == 0 {
			return all, resp, nil
		}
		all = append(all, resp.Result...)

		next := idOf(resp.Result[len(resp.Result)-1])
		if next == "" || strings.EqualFold(next, q.AfterID) {
			return nil, nil, fmt.Errorf("list cursor did not advance past %q", q.AfterID)
		}
		q.AfterID = next
	}
	return nil, nil, fmt.Errorf("list did not finish after %d pages", maxListPages)
}

// ListAllPaged reads every page of a list endpoint with page numbers and
// returns all items in the API's order, without repeats. Use it only where
// ListAll cannot be used: the API does not accept the afterId cursor together
// with search. PerPage, Page and AfterID of q are ignored.
//
// Page numbers can skip or repeat items when the list changes between pages.
// Repeats are dropped by ID; skips are accepted, as search results are small
// and short-lived. Like ListAll, it stops on an empty page, not a short one,
// and returns a non-200 response with a nil error for the caller to report.
func ListAllPaged[T any](ctx context.Context, q ListQuery, call ListFunc[T], idOf func(T) string) ([]T, *ListResponse[T], error) {
	q.PerPage = MaxListPerPage
	q.AfterID = ""

	var (
		all  []T
		seen = map[string]struct{}{}
	)
	for page := 1; page <= maxListPages; page++ {
		q.Page = page
		resp, err := call(ctx, q)
		if err != nil {
			return nil, nil, err
		}
		if resp.StatusCode() != http.StatusOK {
			return nil, resp, nil
		}
		if len(resp.Result) == 0 {
			return all, resp, nil
		}

		added := 0
		for _, it := range resp.Result {
			id := strings.ToLower(idOf(it))
			if _, dup := seen[id]; dup {
				continue
			}
			seen[id] = struct{}{}
			all = append(all, it)
			added++
		}
		if added == 0 {
			// Only repeats: the server is not advancing (e.g. it ignores page).
			return all, resp, nil
		}
	}
	return nil, nil, fmt.Errorf("list did not finish after %d pages", maxListPages)
}

// ListResponse is the raw + parsed response of a list call. Result is set only on 200.
type ListResponse[T any] struct {
	Body         []byte
	HTTPResponse *http.Response
	Pagination   *PaginationResponseSchema
	Result       []T
}

// StatusCode returns HTTPResponse.StatusCode.
func (r ListResponse[T]) StatusCode() int {
	if r.HTTPResponse != nil {
		return r.HTTPResponse.StatusCode
	}
	return 0
}

// ResourcesListWithResponse calls GET /public/v1/resources. Items carry every
// field of GET /public/v1/resources/{id}. Without integrationId it lists the
// resources of every integration.
func (c *ClientWithResponses) ResourcesListWithResponse(ctx context.Context, q ListQuery) (*ListResponse[IntegrationResourceDetailedListItemResponseSchema], error) {
	params, err := q.resourcesParams()
	if err != nil {
		return nil, err
	}
	editors, err := workflowIDEditors(q.WorkflowIDs)
	if err != nil {
		return nil, err
	}
	r, err := c.ResourcesIndexWithResponse(ctx, params, editors...)
	if err != nil {
		return nil, err
	}

	out := &ListResponse[IntegrationResourceDetailedListItemResponseSchema]{Body: r.Body, HTTPResponse: r.HTTPResponse}
	if r.JSON200 != nil {
		out.Pagination, out.Result = &r.JSON200.Pagination, r.JSON200.Result
	}
	return out, nil
}

// RolesListWithResponse calls GET /public/v1/roles.
func (c *ClientWithResponses) RolesListWithResponse(ctx context.Context, q ListQuery) (*ListResponse[IntegrationResourceRoleListResultSchema], error) {
	params, err := q.rolesParams()
	if err != nil {
		return nil, err
	}
	editors, err := workflowIDEditors(q.WorkflowIDs)
	if err != nil {
		return nil, err
	}
	r, err := c.RolesIndexWithResponse(ctx, params, editors...)
	if err != nil {
		return nil, err
	}

	out := &ListResponse[IntegrationResourceRoleListResultSchema]{Body: r.Body, HTTPResponse: r.HTTPResponse}
	if r.JSON200 != nil {
		out.Pagination, out.Result = &r.JSON200.Pagination, r.JSON200.Result
	}
	return out, nil
}

// IntegrationsListWithResponse calls GET /public/v1/integrations.
func (c *ClientWithResponses) IntegrationsListWithResponse(ctx context.Context, q ListQuery) (*ListResponse[IntegrationListItemResponseSchema], error) {
	params, err := q.integrationsParams()
	if err != nil {
		return nil, err
	}
	r, err := c.IntegrationsIndexWithResponse(ctx, params)
	if err != nil {
		return nil, err
	}

	out := &ListResponse[IntegrationListItemResponseSchema]{Body: r.Body, HTTPResponse: r.HTTPResponse}
	if r.JSON200 != nil {
		out.Pagination, out.Result = &r.JSON200.Pagination, r.JSON200.Result
	}
	return out, nil
}

// resourcesParams converts the query into GET /public/v1/resources parameters.
func (q ListQuery) resourcesParams() (*ResourcesIndexParams, error) {
	var (
		p   ResourcesIndexParams
		err error
	)
	p.Page, p.PerPage, p.Search, p.ExternalId = intPtr(q.Page), intPtr(q.PerPage), strPtr(q.Search), strPtr(q.ExternalID)
	p.Requestable = q.Requestable
	if p.AfterId, err = uuidPtr("afterId", q.AfterID); err != nil {
		return nil, err
	}
	if p.IntegrationId, err = uuidPtr("integrationId", q.IntegrationID); err != nil {
		return nil, err
	}
	if p.Ids, err = uuidsPtr("ids", q.IDs); err != nil {
		return nil, err
	}
	p.IdsOperator = operator[ResourcesIndexParamsIdsOperator](q.IDs, string(q.IDsOperator), string(IDsOperatorIs))
	// p.WorkflowId stays unset: workflowIDEditors sends it. Validated here so
	// an invalid ID fails like the other parameters.
	if _, err = uuidsPtr("workflowId", q.WorkflowIDs); err != nil {
		return nil, err
	}
	p.WorkflowIdOperator = operator[ResourcesIndexParamsWorkflowIdOperator](q.WorkflowIDs, q.WorkflowIDOperator, DefaultOperator)
	if p.OwnerId, err = uuidsPtr("ownerId", q.OwnerIDs); err != nil {
		return nil, err
	}
	p.OwnerIdOperator = operator[ResourcesIndexParamsOwnerIdOperator](q.OwnerIDs, q.OwnerIDOperator, DefaultOperator)
	if p.MaintainerId, err = uuidsPtr("maintainerId", q.MaintainerIDs); err != nil {
		return nil, err
	}
	p.MaintainerIdOperator = operator[ResourcesIndexParamsMaintainerIdOperator](q.MaintainerIDs, q.MaintainerIDOperator, DefaultMaintainerOperator)
	p.Type = slicePtr(q.Types)
	p.TypeOperator = operator[ResourcesIndexParamsTypeOperator](q.Types, q.TypeOperator, DefaultOperator)
	p.Tags = slicePtr(q.Tags)
	p.TagsOperator = operator[ResourcesIndexParamsTagsOperator](q.Tags, q.TagsOperator, DefaultOperator)
	p.TagsRelation = operator[ResourcesIndexParamsTagsRelation](q.Tags, q.TagsRelation, DefaultTagsRelation)
	return &p, nil
}

// rolesParams converts the query into GET /public/v1/roles parameters.
func (q ListQuery) rolesParams() (*RolesIndexParams, error) {
	var (
		p   RolesIndexParams
		err error
	)
	p.Page, p.PerPage, p.Search, p.ExternalId = intPtr(q.Page), intPtr(q.PerPage), strPtr(q.Search), strPtr(q.ExternalID)
	p.Requestable = q.Requestable
	if p.AfterId, err = uuidPtr("afterId", q.AfterID); err != nil {
		return nil, err
	}
	if p.ResourceId, err = uuidPtr("resourceId", q.ResourceID); err != nil {
		return nil, err
	}
	if p.IntegrationId, err = uuidPtr("integrationId", q.IntegrationID); err != nil {
		return nil, err
	}
	if p.Ids, err = uuidsPtr("ids", q.IDs); err != nil {
		return nil, err
	}
	p.IdsOperator = operator[RolesIndexParamsIdsOperator](q.IDs, string(q.IDsOperator), string(IDsOperatorIs))
	// p.WorkflowId stays unset: workflowIDEditors sends it. Validated here so
	// an invalid ID fails like the other parameters.
	if _, err = uuidsPtr("workflowId", q.WorkflowIDs); err != nil {
		return nil, err
	}
	p.WorkflowIdOperator = operator[RolesIndexParamsWorkflowIdOperator](q.WorkflowIDs, q.WorkflowIDOperator, DefaultOperator)
	p.ResourceType = slicePtr(q.ResourceTypes)
	p.ResourceTypeOperator = operator[RolesIndexParamsResourceTypeOperator](q.ResourceTypes, q.ResourceTypeOperator, DefaultOperator)
	p.ResourceTags = slicePtr(q.ResourceTags)
	p.ResourceTagsOperator = operator[RolesIndexParamsResourceTagsOperator](q.ResourceTags, q.ResourceTagsOperator, DefaultOperator)
	p.ResourceTagsRelation = operator[RolesIndexParamsResourceTagsRelation](q.ResourceTags, q.ResourceTagsRelation, DefaultTagsRelation)
	return &p, nil
}

// integrationsParams converts the query into GET /public/v1/integrations
// parameters. The endpoint has no search, external ID or scope.
func (q ListQuery) integrationsParams() (*IntegrationsIndexParams, error) {
	var (
		p   IntegrationsIndexParams
		err error
	)
	p.Page, p.PerPage = intPtr(q.Page), intPtr(q.PerPage)
	p.Requestable = q.Requestable
	if p.AfterId, err = uuidPtr("afterId", q.AfterID); err != nil {
		return nil, err
	}
	if p.Ids, err = uuidsPtr("ids", q.IDs); err != nil {
		return nil, err
	}
	p.IdsOperator = operator[IntegrationsIndexParamsIdsOperator](q.IDs, string(q.IDsOperator), string(IDsOperatorIs))
	p.Name = slicePtr(q.Names)
	p.NameOperator = operator[IntegrationsIndexParamsNameOperator](q.Names, q.NameOperator, DefaultNameOperator)
	p.NameRelation = operator[IntegrationsIndexParamsNameRelation](q.Names, q.NameRelation, DefaultNameRelation)
	if p.WorkflowId, err = uuidsPtr("workflowId", q.WorkflowIDs); err != nil {
		return nil, err
	}
	p.WorkflowIdOperator = operator[IntegrationsIndexParamsWorkflowIdOperator](q.WorkflowIDs, q.WorkflowIDOperator, DefaultOperator)
	if p.OwnerId, err = uuidsPtr("ownerId", q.OwnerIDs); err != nil {
		return nil, err
	}
	p.OwnerIdOperator = operator[IntegrationsIndexParamsOwnerIdOperator](q.OwnerIDs, q.OwnerIDOperator, DefaultOperator)
	if p.MaintainerId, err = uuidsPtr("maintainerId", q.MaintainerIDs); err != nil {
		return nil, err
	}
	p.MaintainerIdOperator = operator[IntegrationsIndexParamsMaintainerIdOperator](q.MaintainerIDs, q.MaintainerIDOperator, DefaultMaintainerOperator)
	if p.ApplicationId, err = uuidsPtr("applicationId", q.ApplicationIDs); err != nil {
		return nil, err
	}
	p.ApplicationIdOperator = operator[IntegrationsIndexParamsApplicationIdOperator](q.ApplicationIDs, q.ApplicationIDOperator, DefaultOperator)
	return &p, nil
}

// operator returns the operator (or relation) to send for a filter: nil when
// the filter has no values (the API rejects an operator without them),
// otherwise op, or def when op is unset.
func operator[T ~string](values []string, op, def string) *T {
	if len(values) == 0 {
		return nil
	}
	if op == "" {
		op = def
	}
	v := T(op)
	return &v
}

func intPtr(n int) *int {
	if n <= 0 {
		return nil
	}
	return &n
}

func strPtr(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func slicePtr(in []string) *[]string {
	if len(in) == 0 {
		return nil
	}
	out := append([]string(nil), in...)
	return &out
}

func uuidPtr(name, s string) (*openapi_types.UUID, error) {
	if s == "" {
		return nil, nil
	}
	id, err := uuid.Parse(s)
	if err != nil {
		return nil, fmt.Errorf("%s: invalid UUID %q: %w", name, s, err)
	}
	return &id, nil
}

func uuidsPtr(name string, in []string) (*[]openapi_types.UUID, error) {
	if len(in) == 0 {
		return nil, nil
	}
	out := make([]openapi_types.UUID, len(in))
	for i, s := range in {
		id, err := uuid.Parse(s)
		if err != nil {
			return nil, fmt.Errorf("%s: invalid UUID %q: %w", name, s, err)
		}
		out[i] = id
	}
	return &out, nil
}

// workflowIDEditors returns a request editor that adds the workflowId filter
// of GET /public/v1/roles and /public/v1/resources. The spec allows null items
// there ("no workflow of its own"), so the generated parameter is
// []nullable.Nullable[UUID], which the oapi-codegen runtime cannot serialize
// into a query string. The provider only sends UUIDs, appended to the URL the
// generated client built (repeated parameter, like its other arrays).
func workflowIDEditors(ids []string) ([]RequestEditorFn, error) {
	parsed, err := uuidsPtr("workflowId", ids)
	if err != nil || parsed == nil {
		return nil, err
	}
	return []RequestEditorFn{func(_ context.Context, req *http.Request) error {
		for _, id := range *parsed {
			if req.URL.RawQuery != "" {
				req.URL.RawQuery += "&"
			}
			req.URL.RawQuery += "workflowId=" + url.QueryEscape(id.String())
		}
		return nil
	}}, nil
}
