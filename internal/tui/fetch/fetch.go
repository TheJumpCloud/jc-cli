package fetch

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"
	"sync/atomic"
	"time"

	"github.com/TheJumpCloud/jc-cli/internal/api"
	"github.com/TheJumpCloud/jc-cli/internal/filter"
	"github.com/TheJumpCloud/jc-cli/internal/text"
	tea "github.com/charmbracelet/bubbletea"
)

// Default TTLs for cache entries.
const (
	ListTTL   = 30 * time.Second
	DetailTTL = 60 * time.Second
)

// Generation is a monotonically increasing counter used to discard stale responses.
var generation atomic.Int64

// NextGeneration returns a new unique generation value.
func NextGeneration() int64 {
	return generation.Add(1)
}

// ListResultMsg is sent when a list fetch completes.
type ListResultMsg struct {
	ResourceKey string
	Data        []json.RawMessage
	TotalCount  int
	Generation  int64
	Err         error
}

// DetailResultMsg is sent when a detail fetch completes.
type DetailResultMsg struct {
	ResourceKey string
	ID          string
	Data        json.RawMessage
	Generation  int64
	Err         error
}

// V1ClientFactory creates a V1 client.
type V1ClientFactory func() (*api.V1Client, error)

// V2ClientFactory creates a V2 client.
type V2ClientFactory func() (*api.V2Client, error)

// InsightsClientFactory creates an Insights client.
type InsightsClientFactory func() (*api.InsightsClient, error)

// Fetcher handles async data fetching for the TUI.
type Fetcher struct {
	identity    Identity
	Cache       *Cache
	NewV1Client V1ClientFactory
	NewV2Client V2ClientFactory
	NewInsights InsightsClientFactory
}

// NewFetcher creates a Fetcher with default client factories.
func NewFetcher() *Fetcher {
	return &Fetcher{
		Cache:       NewCache(),
		NewV1Client: api.NewV1Client,
		NewV2Client: api.NewV2Client,
		NewInsights: api.NewInsightsClient,
	}
}

// NewFetcherFor binds a fetcher to an immutable effective session identity.
func NewFetcherFor(identity Identity) *Fetcher {
	f := NewFetcher()
	f.identity = identity
	return f
}

// Identity returns the effective identity bound to this fetcher.
func (f *Fetcher) Identity() Identity { return f.identity }

func (f *Fetcher) legacyKey(key string) string {
	if f.identity == (Identity{}) {
		return key
	}
	b, _ := json.Marshal(f.identity)
	return fmt.Sprintf("identity:%x:%s", b, key)
}

// CountResultMsg is sent when a count-only fetch completes.
type CountResultMsg struct {
	ResourceKey string
	Count       int
	Generation  int64
	Err         error
}

// TODO: Add filtered counts only after the endpoint's filtered totalCount contract is verified.
// FetchV1Count fetches only the total count for a V1 resource using a minimal
// request (limit=1). V1 responses include totalCount in the body regardless
// of the limit, so we get an accurate count without loading all records.
func (f *Fetcher) FetchV1Count(resourceKey, endpoint string, gen int64) tea.Cmd {
	return func() tea.Msg {
		client, err := f.NewV1Client()
		if err != nil {
			return CountResultMsg{ResourceKey: resourceKey, Generation: gen, Err: err}
		}

		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()

		result, err := client.ListAll(ctx, endpoint, api.ListOptions{Limit: 1, PageSize: 1})
		if err != nil {
			return CountResultMsg{ResourceKey: resourceKey, Generation: gen, Err: err}
		}

		return CountResultMsg{
			ResourceKey: resourceKey,
			Count:       result.TotalCount,
			Generation:  gen,
		}
	}
}

// FetchV1List fetches a V1 list as a tea.Cmd.
func (f *Fetcher) FetchV1List(resourceKey, endpoint string, opts api.ListOptions, gen int64) tea.Cmd {
	return func() tea.Msg {
		cacheKey := f.legacyKey(fmt.Sprintf("v1:%s:%s:%v", resourceKey, endpoint, opts))

		if data, ok := f.Cache.Get(cacheKey); ok {
			return ListResultMsg{
				ResourceKey: resourceKey,
				Data:        data,
				TotalCount:  len(data),
				Generation:  gen,
			}
		}

		client, err := f.NewV1Client()
		if err != nil {
			return ListResultMsg{ResourceKey: resourceKey, Generation: gen, Err: err}
		}

		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()

		result, err := client.ListAll(ctx, endpoint, opts)
		if err != nil {
			return ListResultMsg{ResourceKey: resourceKey, Generation: gen, Err: err}
		}

		f.Cache.Set(cacheKey, result.Data, ListTTL)

		return ListResultMsg{
			ResourceKey: resourceKey,
			Data:        result.Data,
			TotalCount:  result.TotalCount,
			Generation:  gen,
		}
	}
}

// FetchV1Search uses POST /search/ endpoints for more powerful case-insensitive
// multi-field search. Only users and devices have these endpoints.
func (f *Fetcher) FetchV1Search(resourceKey, searchEndpoint, term string, fields []string, sort string, filters []filter.Expression, gen int64) tea.Cmd {
	return func() tea.Msg {
		cacheKey := f.legacyKey(fmt.Sprintf("v1search:%s:%s:%s:%s:%v:%v", resourceKey, searchEndpoint, term, sort, fields, filters))

		if data, ok := f.Cache.Get(cacheKey); ok {
			return ListResultMsg{
				ResourceKey: resourceKey,
				Data:        data,
				TotalCount:  len(data),
				Generation:  gen,
			}
		}

		client, err := f.NewV1Client()
		if err != nil {
			return ListResultMsg{ResourceKey: resourceKey, Generation: gen, Err: err}
		}

		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()

		searchBody := map[string]any{
			"searchFilter": map[string]any{
				"searchTerm": term,
				"fields":     fields,
			},
		}
		if len(filters) > 0 {
			searchBody["filter"] = filter.ToV1Queries(filters)
		}

		result, err := client.Search(ctx, searchEndpoint, searchBody, api.SearchOptions{Sort: sort})
		if err != nil {
			return ListResultMsg{ResourceKey: resourceKey, Generation: gen, Err: err}
		}

		f.Cache.Set(cacheKey, result.Data, ListTTL)

		return ListResultMsg{
			ResourceKey: resourceKey,
			Data:        result.Data,
			TotalCount:  result.TotalCount,
			Generation:  gen,
		}
	}
}

// FetchV2List fetches a V2 list as a tea.Cmd.
func (f *Fetcher) FetchV2List(resourceKey, endpoint string, opts api.V2ListOptions, gen int64) tea.Cmd {
	return func() tea.Msg {
		cacheKey := f.legacyKey(fmt.Sprintf("v2:%s:%s:%v", resourceKey, endpoint, opts))

		if data, ok := f.Cache.Get(cacheKey); ok {
			return ListResultMsg{
				ResourceKey: resourceKey,
				Data:        data,
				TotalCount:  len(data),
				Generation:  gen,
			}
		}

		client, err := f.NewV2Client()
		if err != nil {
			return ListResultMsg{ResourceKey: resourceKey, Generation: gen, Err: err}
		}

		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()

		result, err := client.ListAll(ctx, endpoint, opts)
		if err != nil {
			return ListResultMsg{ResourceKey: resourceKey, Generation: gen, Err: err}
		}

		f.Cache.Set(cacheKey, result.Data, ListTTL)

		return ListResultMsg{
			ResourceKey: resourceKey,
			Data:        result.Data,
			TotalCount:  len(result.Data),
			Generation:  gen,
		}
	}
}

// InsightsResultMsg is sent when an Insights query completes.
type InsightsResultMsg struct {
	ResourceKey string
	Data        []json.RawMessage
	Generation  int64
	Err         error
}

// FetchInsightsList fetches Insights events as a tea.Cmd.
func (f *Fetcher) FetchInsightsList(resourceKey string, query api.InsightsQuery, opts api.InsightsQueryOptions, gen int64) tea.Cmd {
	return func() tea.Msg {
		client, err := f.NewInsights()
		if err != nil {
			return InsightsResultMsg{ResourceKey: resourceKey, Generation: gen, Err: err}
		}

		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer cancel()

		result, err := client.QueryEvents(ctx, query, opts)
		if err != nil {
			return InsightsResultMsg{ResourceKey: resourceKey, Generation: gen, Err: err}
		}

		return InsightsResultMsg{
			ResourceKey: resourceKey,
			Data:        result.Data,
			Generation:  gen,
		}
	}
}

// InsightsCountResultMsg is sent when an Insights count fetch completes.
type InsightsCountResultMsg struct {
	ResourceKey string
	Count       int
	Generation  int64
	Err         error
}

// FetchInsightsCount fetches the event count for an Insights query.
func (f *Fetcher) FetchInsightsCount(resourceKey string, query api.InsightsQuery, gen int64) tea.Cmd {
	return func() tea.Msg {
		client, err := f.NewInsights()
		if err != nil {
			return InsightsCountResultMsg{ResourceKey: resourceKey, Generation: gen, Err: err}
		}

		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()

		count, err := client.CountEvents(ctx, query)
		if err != nil {
			return InsightsCountResultMsg{ResourceKey: resourceKey, Generation: gen, Err: err}
		}

		return InsightsCountResultMsg{
			ResourceKey: resourceKey,
			Count:       count,
			Generation:  gen,
		}
	}
}

// AssociationsResultMsg is sent when an associations fetch completes.
type AssociationsResultMsg struct {
	ResourceKey string
	TargetType  string
	Data        []json.RawMessage
	Generation  int64
	Err         error
}

// FetchAssociations fetches V2 graph associations for a resource.
func (f *Fetcher) FetchAssociations(resourceKey, graphEndpoint, id, targetType string, gen int64) tea.Cmd {
	return func() tea.Msg {
		client, err := f.NewV2Client()
		if err != nil {
			return AssociationsResultMsg{ResourceKey: resourceKey, TargetType: targetType, Generation: gen, Err: err}
		}

		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()

		endpoint := fmt.Sprintf("%s/%s/associations?targets=%s", graphEndpoint, id, targetType)
		result, err := client.ListAll(ctx, endpoint, api.V2ListOptions{})
		if err != nil {
			return AssociationsResultMsg{ResourceKey: resourceKey, TargetType: targetType, Generation: gen, Err: err}
		}

		// Flatten nested {"to":{"type":"...","id":"..."}} to top-level.
		flattened := make([]json.RawMessage, 0, len(result.Data))
		for _, item := range result.Data {
			flat := flattenAssociation(item)
			flattened = append(flattened, flat)
		}

		return AssociationsResultMsg{
			ResourceKey: resourceKey,
			TargetType:  targetType,
			Data:        flattened,
			Generation:  gen,
		}
	}
}

// FetchMembership fetches group members via the dedicated membership endpoint.
// User groups: GET /usergroups/{id}/members → {"to":{"id","type"},"attributes"} (same wrapper as associations).
// Device groups: GET /systemgroups/{id}/membership → {"id","type","compiledAttributes","paths"} (flat).
func (f *Fetcher) FetchMembership(resourceKey, memberEndpoint, id, memberType string, gen int64) tea.Cmd {
	return func() tea.Msg {
		client, err := f.NewV2Client()
		if err != nil {
			return AssociationsResultMsg{ResourceKey: resourceKey, TargetType: memberType, Generation: gen, Err: err}
		}

		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()

		endpoint := fmt.Sprintf("%s/%s/%s", memberEndpoint, id, "members")
		if memberType == "system" {
			endpoint = fmt.Sprintf("%s/%s/%s", memberEndpoint, id, "membership")
		}
		result, err := client.ListAll(ctx, endpoint, api.V2ListOptions{})
		if err != nil {
			return AssociationsResultMsg{ResourceKey: resourceKey, TargetType: memberType, Generation: gen, Err: err}
		}

		// Normalize to flat {id, type} objects.
		// User group /members uses the "to" wrapper (like associations) — flatten it.
		// Device group /membership is already flat — just ensure "type" and "id" exist.
		normalized := make([]json.RawMessage, 0, len(result.Data))
		for _, item := range result.Data {
			flat := flattenAssociation(item)
			// Ensure "type" field exists (device group /membership already has it).
			var obj map[string]json.RawMessage
			if err := json.Unmarshal(flat, &obj); err != nil {
				normalized = append(normalized, flat)
				continue
			}
			if _, hasType := obj["type"]; !hasType {
				typeBytes, _ := json.Marshal(memberType)
				obj["type"] = typeBytes
				out, _ := json.Marshal(obj)
				normalized = append(normalized, out)
			} else {
				normalized = append(normalized, flat)
			}
		}

		return AssociationsResultMsg{
			ResourceKey: resourceKey,
			TargetType:  memberType,
			Data:        normalized,
			Generation:  gen,
		}
	}
}

// FetchMemberOf fetches the groups a user or device belongs to via the /memberof endpoint.
// Unlike graph associations, /memberof returns which groups contain this resource.
// The targetType filter ensures we only return the expected group type (e.g. "user_group").
func (f *Fetcher) FetchMemberOf(resourceKey, graphEndpoint, id, targetType string, gen int64) tea.Cmd {
	return func() tea.Msg {
		client, err := f.NewV2Client()
		if err != nil {
			return AssociationsResultMsg{ResourceKey: resourceKey, TargetType: targetType, Generation: gen, Err: err}
		}

		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()

		endpoint := fmt.Sprintf("%s/%s/memberof", graphEndpoint, id)
		result, err := client.ListAll(ctx, endpoint, api.V2ListOptions{})
		if err != nil {
			return AssociationsResultMsg{ResourceKey: resourceKey, TargetType: targetType, Generation: gen, Err: err}
		}

		// Filter to the requested target type (memberof can return multiple group types).
		filtered := make([]json.RawMessage, 0, len(result.Data))
		for _, item := range result.Data {
			flat := flattenAssociation(item)
			var obj struct {
				Type string `json:"type"`
			}
			if err := json.Unmarshal(flat, &obj); err == nil && obj.Type == targetType {
				filtered = append(filtered, flat)
			}
		}

		return AssociationsResultMsg{
			ResourceKey: resourceKey,
			TargetType:  targetType,
			Data:        filtered,
			Generation:  gen,
		}
	}
}

// flattenAssociation extracts "to.type" and "to.id" to top level.
func flattenAssociation(data json.RawMessage) json.RawMessage {
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(data, &obj); err != nil {
		return data
	}

	toRaw, ok := obj["to"]
	if !ok {
		return data
	}

	var to map[string]json.RawMessage
	if err := json.Unmarshal(toRaw, &to); err != nil {
		return data
	}

	result := make(map[string]json.RawMessage)
	// Copy non-"to" fields.
	for k, v := range obj {
		if k != "to" {
			result[k] = v
		}
	}
	// Promote "to" sub-fields.
	for k, v := range to {
		result[k] = v
	}

	out, err := json.Marshal(result)
	if err != nil {
		return data
	}
	return out
}

// FetchV1Detail fetches a single V1 resource.
func (f *Fetcher) FetchV1Detail(resourceKey, endpoint, id string, gen int64) tea.Cmd {
	return func() tea.Msg {
		client, err := f.NewV1Client()
		if err != nil {
			return DetailResultMsg{ResourceKey: resourceKey, ID: id, Generation: gen, Err: err}
		}

		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()

		fullEndpoint := fmt.Sprintf("%s/%s", endpoint, id)
		data, err := client.Get(ctx, fullEndpoint)
		if err != nil {
			return DetailResultMsg{ResourceKey: resourceKey, ID: id, Generation: gen, Err: err}
		}

		return DetailResultMsg{
			ResourceKey: resourceKey,
			ID:          id,
			Data:        data,
			Generation:  gen,
		}
	}
}

// FetchV2Detail fetches a single V2 resource.
func (f *Fetcher) FetchV2Detail(resourceKey, endpoint, id string, gen int64) tea.Cmd {
	return func() tea.Msg {
		client, err := f.NewV2Client()
		if err != nil {
			return DetailResultMsg{ResourceKey: resourceKey, ID: id, Generation: gen, Err: err}
		}

		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()

		fullEndpoint := fmt.Sprintf("%s/%s", endpoint, id)
		data, err := client.Get(ctx, fullEndpoint)
		if err != nil {
			return DetailResultMsg{ResourceKey: resourceKey, ID: id, Generation: gen, Err: err}
		}

		return DetailResultMsg{
			ResourceKey: resourceKey,
			ID:          id,
			Data:        data,
			Generation:  gen,
		}
	}
}

// FetchV2DetailViaList fetches one object by listing its endpoint and
// matching the id field — for V2 resources with no single-get endpoint
// (GET /applemdms/{id} is a 404 on every tenant; the list is the only
// read the API offers).
func (f *Fetcher) FetchV2DetailViaList(resourceKey, endpoint, id string, gen int64) tea.Cmd {
	return func() tea.Msg {
		client, err := f.NewV2Client()
		if err != nil {
			return DetailResultMsg{ResourceKey: resourceKey, ID: id, Generation: gen, Err: err}
		}

		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()

		result, err := client.ListAll(ctx, endpoint, api.V2ListOptions{})
		if err != nil {
			return DetailResultMsg{ResourceKey: resourceKey, ID: id, Generation: gen, Err: err}
		}
		for _, raw := range result.Data {
			var obj struct {
				ID string `json:"id"`
			}
			if json.Unmarshal(raw, &obj) == nil && obj.ID == id {
				return DetailResultMsg{ResourceKey: resourceKey, ID: id, Data: raw, Generation: gen}
			}
		}
		return DetailResultMsg{
			ResourceKey: resourceKey, ID: id, Generation: gen,
			Err: fmt.Errorf("no %s object with id %s in the list response (%s)", resourceKey, id, text.Count(len(result.Data), "item")),
		}
	}
}

// AssocNameReq describes a single resource whose name should be resolved.
type AssocNameReq struct {
	ID        string
	V1        bool   // true for V1 client, false for V2
	Endpoint  string // list endpoint (e.g. "/policies")
	NameField string // JSON field containing the name (e.g. "name")
}

// AssocNamesResolvedMsg carries resolved id→name mappings.
type AssocNamesResolvedMsg struct {
	Names      map[string]string // id → resolved name
	Generation int64
}

// ResolveAssocNames concurrently fetches resources by ID to extract their names.
func (f *Fetcher) ResolveAssocNames(reqs []AssocNameReq, gen int64) tea.Cmd {
	return func() tea.Msg {
		names := make(map[string]string)
		var mu sync.Mutex
		var wg sync.WaitGroup
		sem := make(chan struct{}, 10) // concurrency limit

		for _, req := range reqs {
			wg.Add(1)
			go func(r AssocNameReq) {
				defer wg.Done()
				sem <- struct{}{}
				defer func() { <-sem }()

				ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
				defer cancel()

				ep := fmt.Sprintf("%s/%s", r.Endpoint, r.ID)
				var data json.RawMessage
				if r.V1 {
					client, err := f.NewV1Client()
					if err != nil {
						return
					}
					data, _ = client.Get(ctx, ep)
				} else {
					client, err := f.NewV2Client()
					if err != nil {
						return
					}
					data, _ = client.Get(ctx, ep)
				}

				if data == nil {
					return
				}
				name := extractNameField(data, r.NameField)
				if name != "" {
					mu.Lock()
					names[r.ID] = name
					mu.Unlock()
				}
			}(req)
		}

		wg.Wait()
		return AssocNamesResolvedMsg{Names: names, Generation: gen}
	}
}

// extractNameField extracts a string field from a JSON object.
func extractNameField(data json.RawMessage, field string) string {
	if field == "" {
		return ""
	}
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(data, &obj); err != nil {
		return ""
	}
	raw, ok := obj[field]
	if !ok {
		return ""
	}
	var s string
	if err := json.Unmarshal(raw, &s); err != nil {
		return ""
	}
	return s
}

// CustomListFunc lists one resource through its area's own package code.
type CustomListFunc func(ctx context.Context, c *api.V2Client) ([]json.RawMessage, int, error)

// FetchCustomList runs an area's own list function. A search term, when
// given, is applied to the rows locally: these areas have no server search.
// Results are cached like any other list.
func (f *Fetcher) FetchCustomList(resourceKey string, fn CustomListFunc,
	match func([]json.RawMessage) []json.RawMessage, gen int64) tea.Cmd {
	return func() tea.Msg {
		cacheKey := f.legacyKey("custom:" + resourceKey + ":")
		data, ok := f.Cache.Get(cacheKey)
		total := len(data)
		if !ok {
			client, err := f.NewV2Client()
			if err != nil {
				return ListResultMsg{ResourceKey: resourceKey, Generation: gen, Err: err}
			}
			ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
			defer cancel()
			rows, n, err := fn(ctx, client)
			if err != nil {
				return ListResultMsg{ResourceKey: resourceKey, Generation: gen, Err: err}
			}
			f.Cache.Set(cacheKey, rows, ListTTL)
			data, total = rows, n
		}
		if match != nil {
			data = match(data)
			total = len(data)
		}
		return ListResultMsg{ResourceKey: resourceKey, Data: data, TotalCount: total, Generation: gen}
	}
}

// FetchCustomDetail finds one row in an area's own listing.
func (f *Fetcher) FetchCustomDetail(resourceKey string, fn CustomListFunc, idOf func(json.RawMessage) string,
	id string, gen int64) tea.Cmd {
	return func() tea.Msg {
		rows, ok := f.Cache.Get(f.legacyKey("custom:" + resourceKey + ":"))
		if !ok {
			client, err := f.NewV2Client()
			if err != nil {
				return DetailResultMsg{ResourceKey: resourceKey, ID: id, Generation: gen, Err: err}
			}
			ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
			defer cancel()
			if rows, _, err = fn(ctx, client); err != nil {
				return DetailResultMsg{ResourceKey: resourceKey, ID: id, Generation: gen, Err: err}
			}
		}
		for _, r := range rows {
			if idOf(r) == id {
				return DetailResultMsg{ResourceKey: resourceKey, ID: id, Data: r, Generation: gen}
			}
		}
		return DetailResultMsg{ResourceKey: resourceKey, ID: id, Generation: gen,
			Err: fmt.Errorf("no %s with id %s in the listing", resourceKey, id)}
	}
}
