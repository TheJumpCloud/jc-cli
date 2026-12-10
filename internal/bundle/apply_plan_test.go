package bundle

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/TheJumpCloud/jc-cli/internal/api"
	"github.com/TheJumpCloud/jc-cli/internal/apple_mdm"
)

// planTenant stubs the read-only calls BuildApplyPlan makes and counts POSTs.
func planTenant(t *testing.T) (*api.V2Client, *atomic.Int32) {
	c, posts, _ := planTenantBodies(t)
	return c, posts
}

// planTenantBodies also records the raw POST /policies bodies it receives.
func planTenantBodies(t *testing.T) (*api.V2Client, *atomic.Int32, *[]string) {
	t.Helper()
	var posts atomic.Int32
	var sent []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodPost:
			posts.Add(1)
			if r.URL.Path == "/api/v2/policies" {
				raw, _ := io.ReadAll(r.Body)
				sent = append(sent, string(raw))
			}
			_, _ = w.Write([]byte(`{"id":"x-1"}`))
		case r.URL.Path == "/api/v2/policytemplates" && strings.Contains(r.URL.Query().Get("filter"), "custom_oma_uri_mdm_windows"):
			_, _ = w.Write([]byte(`[{"id":"tmpl-oma","name":"custom_oma_uri_mdm_windows"}]`))
		case r.URL.Path == "/api/v2/policytemplates/tmpl-oma":
			_, _ = w.Write([]byte(`{"id":"tmpl-oma","name":"custom_oma_uri_mdm_windows","configFields":[{"id":"urifid","name":"uriList"}]}`))
		default:
			_, _ = w.Write([]byte(`[]`))
		}
	}))
	t.Cleanup(srv.Close)
	c := api.NewV2ClientWithKey("k")
	c.BaseURL = srv.URL + "/api/v2"
	return c, &posts, &sent
}

func buildTestPlan(t *testing.T, c *api.V2Client) *ApplyPlan {
	t.Helper()
	b, err := Parse([]byte(`
name: plan-test
version: "1.0"
policies:
  - name: Camera off
    type: windows_oma_uri
    settings:
      - {uri: ./Device/Vendor/MSFT/Policy/Config/Camera/AllowCamera, format: int, value: "0"}
`))
	if err != nil {
		t.Fatal(err)
	}
	cat, err := apple_mdm.Default()
	if err != nil {
		t.Fatal(err)
	}
	p, err := BuildApplyPlan(context.Background(), c, b, cat, ApplyOptions{})
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestApplyPlan_DigestStableAndExecutes(t *testing.T) {
	c, posts := planTenant(t)
	p := buildTestPlan(t, c)
	if p.Digest() == "" || p.Digest() != p.Digest() {
		t.Fatal("digest must be non-empty and stable")
	}
	if posts.Load() != 0 {
		t.Fatal("building a plan must not write")
	}
	if _, err := p.ExecuteReviewed(context.Background(), c, p.Digest()); err != nil {
		t.Fatal(err)
	}
	if posts.Load() != 3 { // policy + group + member
		t.Fatalf("posts = %d, want 3", posts.Load())
	}
}

func TestApplyPlan_RefusesChangedOrUnreviewedPlan(t *testing.T) {
	c, posts := planTenant(t)
	p := buildTestPlan(t, c)
	reviewed := p.Digest()

	p.policies[0].body["name"] = "tampered" // changed after review
	if _, err := p.ExecuteReviewed(context.Background(), c, reviewed); err == nil {
		t.Fatal("changed body must be refused")
	}
	if _, err := p.Execute(context.Background(), c); err == nil {
		t.Fatal("changed body must be refused by Execute")
	}

	q := buildTestPlan(t, c)
	q.DeviceGroupID = "other-group" // retargeted after review
	if _, err := q.Execute(context.Background(), c); err == nil {
		t.Fatal("retargeted plan must be refused")
	}
	r := buildTestPlan(t, c)
	if _, err := r.ExecuteReviewed(context.Background(), c, "stale"); err == nil {
		t.Fatal("stale digest must be refused")
	}
	if _, err := r.ExecuteReviewed(context.Background(), c, ""); err == nil {
		t.Fatal("empty digest must be refused")
	}
	h := &ApplyPlan{Bundle: r.Bundle, policies: r.policies} // never sealed
	if _, err := h.ExecuteReviewed(context.Background(), c, h.Digest()); err == nil {
		t.Fatal("hand-built plan must be refused")
	}
	if posts.Load() != 0 {
		t.Fatalf("refused plans wrote %d times", posts.Load())
	}
}

// Execution sends the exact bytes that were digested, not a re-encoding.
func TestApplyPlan_SendsReviewedBytes(t *testing.T) {
	c, _, sent := planTenantBodies(t)
	p := buildTestPlan(t, c)
	raw, digest, err := p.Canonical()
	if err != nil {
		t.Fatal(err)
	}
	var snap canonicalPlan
	if err := json.Unmarshal(raw, &snap); err != nil {
		t.Fatal(err)
	}
	if _, err := p.ExecuteReviewed(context.Background(), c, digest); err != nil {
		t.Fatal(err)
	}
	if len(*sent) != 1 || (*sent)[0] != string(snap.Policies[0].Body) {
		t.Fatalf("sent %v, want %s", *sent, snap.Policies[0].Body)
	}
}
