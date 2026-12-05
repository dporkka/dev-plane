package scheduler

import (
	"crypto/sha256"
	"encoding/hex"
	repoprotocol "github.com/ai-dev-control-plane/repoprotocol"
	"reflect"
	"strings"
	"testing"
	"time"
)

const previewSpec = `{"version":"factory.spec.v1","source_sha256":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","application":{"version":1,"name":"sample","backend":"go","ui":"none","database":"postgres","deployment":"local"},"requirements":[{"id":"REQ-001","description":"Health endpoint"}],"tasks":[{"id":"T-001","title":"Foundation","depends_on":[],"acceptance":["Harness runs"]},{"id":"T-002","title":"Health","requirement_id":"REQ-001","depends_on":["T-001"],"acceptance":["Health returns success"]}],"spending_authorized":false,"production_authorized":false,"execution_authorized":false,"review_required":true}`
const previewConfig = `version: 1
verification:
  test:
    command: go test ./...
  security:
    command: go vet ./...
work:
  isolation: worktree
  max_parallel_cost: 2
risk:
  - paths: ["main.go"]
    level: high
    requires: [security]
`

func previewHash(s string) string { h := sha256.Sum256([]byte(s)); return hex.EncodeToString(h[:]) }

func previewFixture() FactoryPreviewRequest {
	return FactoryPreviewRequest{Specification: []byte(previewSpec), SpecificationSHA256: previewHash(previewSpec), Config: []byte(previewConfig), ConfigSHA256: previewHash(previewConfig), Repository: "example/app", BaseSHA: strings.Repeat("a", 40), Bindings: []FactoryTaskBinding{
		{TaskID: "T-002", OwnershipPaths: []string{"main.go"}, Cost: 1, AcceptanceGates: []string{"test"}},
		{TaskID: "T-001", OwnershipPaths: []string{"main_test.go"}, Cost: 1, AcceptanceGates: []string{"test"}},
	}}
}

func TestFactoryPreviewUsesExistingSchedulerAndGatePolicy(t *testing.T) {
	req := previewFixture()
	p, e := PreviewFactoryDraft(req)
	if e != nil {
		t.Fatal(e)
	}
	if p.ExecutionAuthorized || p.SpendingAuthorized || p.ProductionAuthorized || p.VerificationStatus != "not-run" || p.MaxSpendMicrousd != 0 {
		t.Fatalf("unsafe preview %+v", p)
	}
	if len(p.WorkItems) != 2 || len(p.Waves) != 2 {
		t.Fatal(p)
	}
	first, second := p.WorkItems[0], p.WorkItems[1]
	if first.State != repoprotocol.WorkDraft || second.State != repoprotocol.WorkDraft || first.CanClaim() || second.CanClaim() {
		t.Fatal("preview made runnable work")
	}
	if !reflect.DeepEqual(p.Waves, [][]string{{first.ID}, {second.ID}}) || !reflect.DeepEqual(second.DependsOn, []string{first.ID}) {
		t.Fatal("dependency identity lost")
	}
	if !reflect.DeepEqual(second.RequiredGates, []string{"human_approval", "independent_review", "security", "test"}) {
		t.Fatal(second.RequiredGates)
	}
	if !reflect.DeepEqual(second.AcceptanceCriteria, []string{"Health returns success"}) {
		t.Fatal(second.AcceptanceCriteria)
	}
	req.Bindings[0], req.Bindings[1] = req.Bindings[1], req.Bindings[0]
	q, e := PreviewFactoryDraft(req)
	if e != nil || !reflect.DeepEqual(p, q) {
		t.Fatal("nondeterministic preview", e)
	}
	req.BaseSHA = strings.Repeat("b", 40)
	q, e = PreviewFactoryDraft(req)
	if e != nil || q.WorkItems[0].ID == first.ID {
		t.Fatal("base identity not bound", e)
	}
}

func TestFactoryPreviewRejectsUnpinnedOrIncompleteInputs(t *testing.T) {
	for _, tc := range []struct {
		name   string
		mutate func(*FactoryPreviewRequest)
	}{
		{"changed config", func(r *FactoryPreviewRequest) { r.Config = append(r.Config, ' ') }},
		{"wrong digest", func(r *FactoryPreviewRequest) { r.SpecificationSHA256 = strings.Repeat("0", 64) }},
		{"missing task", func(r *FactoryPreviewRequest) { r.Bindings = r.Bindings[:1] }},
		{"duplicate binding", func(r *FactoryPreviewRequest) { r.Bindings[0].TaskID = "T-001" }},
		{"unknown gate", func(r *FactoryPreviewRequest) { r.Bindings[0].AcceptanceGates = []string{"unknown"} }},
		{"human-only gate", func(r *FactoryPreviewRequest) { r.Bindings[0].AcceptanceGates = []string{"human_approval"} }},
		{"missing acceptance mapping", func(r *FactoryPreviewRequest) { r.Bindings[0].AcceptanceGates = nil }},
		{"unsafe path", func(r *FactoryPreviewRequest) { r.Bindings[0].OwnershipPaths = []string{"../escape"} }},
		{"ambiguous path", func(r *FactoryPreviewRequest) { r.Bindings[0].OwnershipPaths = []string{"dir/../main.go"} }},
		{"over capacity", func(r *FactoryPreviewRequest) { r.Bindings[0].Cost = 3 }},
		{"unpinned base", func(r *FactoryPreviewRequest) { r.BaseSHA = "main" }},
		{"invalid repo", func(r *FactoryPreviewRequest) { r.Repository = "https://example.invalid/repo" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := previewFixture()
			tc.mutate(&r)
			if _, e := PreviewFactoryDraft(r); e == nil {
				t.Fatal("unsafe preview accepted")
			}
		})
	}
}

func TestFactoryPreviewBindsOperatorMappingAndCannotClaim(t *testing.T) {
	req := previewFixture()
	p, e := PreviewFactoryDraft(req)
	if e != nil {
		t.Fatal(e)
	}
	req.Bindings[0].AcceptanceGates = []string{"security"}
	q, e := PreviewFactoryDraft(req)
	if e != nil {
		t.Fatal(e)
	}
	if p.WorkItems[0].ID == q.WorkItems[0].ID {
		t.Fatal("changed acceptance mapping did not change plan identity")
	}
	req = previewFixture()
	req.Bindings[0].OwnershipPaths = []string{"main.go", "README.md"}
	a, e := PreviewFactoryDraft(req)
	if e != nil {
		t.Fatal(e)
	}
	req.Bindings[0].OwnershipPaths = []string{"README.md", "main.go"}
	b, e := PreviewFactoryDraft(req)
	if e != nil || !reflect.DeepEqual(a, b) {
		t.Fatal("path ordering changed identity", e)
	}
	if _, e = NextWork(p.WorkItems, WorkScheduleOptions{MaxParallelCost: 2, Now: time.Unix(1, 0)}); e == nil {
		t.Fatal("preview accepted by real work scheduler")
	}
}
