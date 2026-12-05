package handlers

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"github.com/pressly/goose/v3"
	"net/url"
	"os"
	"strings"
	"sync"
	"testing"

	"github.com/ai-dev-control-plane/scheduler"
)

func admissionHash(raw []byte) string { sum := sha256.Sum256(raw); return hex.EncodeToString(sum[:]) }

func admissionFixture(t *testing.T, db *sql.DB) (*Handler, factoryAdmissionRequest) {
	t.Helper()
	h, draft, pin := reviewFixture(t, db)
	cfg := []byte("version: 1\nverification:\n  test:\n    command: go test ./...\nwork:\n  isolation: worktree\n  max_parallel_cost: 2\n")
	req := factoryAdmissionRequest{ActorID: reviewAdmin, OrganizationID: reviewOrg, ProjectID: reviewProject, RepositoryID: reviewRepo, DraftID: draft, Preview: scheduler.FactoryPreviewRequest{Specification: []byte(factoryDraftFixture), SpecificationSHA256: pin, Config: cfg, ConfigSHA256: admissionHash(cfg), Repository: "example/a", BaseSHA: strings.Repeat("a", 40), Bindings: []scheduler.FactoryTaskBinding{{TaskID: "T-001", OwnershipPaths: []string{"main_test.go"}, Cost: 1, AcceptanceGates: []string{"test"}}, {TaskID: "T-002", OwnershipPaths: []string{"main.go"}, Cost: 1, AcceptanceGates: []string{"test"}}}}}
	p, e := scheduler.PreviewFactoryDraft(req.Preview)
	if e != nil {
		t.Fatal(e)
	}
	raw, e := json.Marshal(p)
	if e != nil {
		t.Fatal(e)
	}
	req.PreviewSHA256 = admissionHash(raw)
	return h, req
}

func TestFactoryAdmissionExactApprovalAndRevocation(t *testing.T) {
	checkFactoryAdmissionExactApprovalAndRevocation(t, factoryDraftDB(t))
}

func checkFactoryAdmissionExactApprovalAndRevocation(t *testing.T, db *sql.DB) {
	t.Helper()
	h, req := admissionFixture(t, db)
	ctx := context.Background()
	if _, _, e := h.prepareFactoryAdmission(ctx, req); e == nil {
		t.Fatal("missing approval")
	}
	r := reviewCall(h, reviewAdmin, reviewOrg, reviewRepo, req.DraftID, req.Preview.SpecificationSHA256, "approve", "")
	if r.Code != 201 {
		t.Fatal(r.Code, r.Body.String())
	}
	var approved factoryReviewReceipt
	if e := json.Unmarshal(r.Body.Bytes(), &approved); e != nil {
		t.Fatal(e)
	}
	req.ApprovalID = approved.ID
	for _, mutate := range []func(*factoryAdmissionRequest){
		func(r *factoryAdmissionRequest) { r.ActorID = reviewMember },
		func(r *factoryAdmissionRequest) { r.ActorID = reviewCreator },
		func(r *factoryAdmissionRequest) { r.OrganizationID = "b0000000-0000-4000-8000-000000000001" },
		func(r *factoryAdmissionRequest) { r.RepositoryID = "b0000000-0000-4000-8000-000000000004" },
		func(r *factoryAdmissionRequest) { r.ApprovalID = r.DraftID },
		func(r *factoryAdmissionRequest) { r.Preview.BaseSHA = strings.Repeat("b", 40) },
		func(r *factoryAdmissionRequest) { r.Preview.Repository = "example/b" },
		func(r *factoryAdmissionRequest) { r.MaxSpendMicrousd = 1 },
	} {
		bad := req
		mutate(&bad)
		if _, _, e := h.prepareFactoryAdmission(ctx, bad); e == nil {
			t.Fatal("invalid preparation accepted")
		}
	}
	receipt, created, e := h.prepareFactoryAdmission(ctx, req)
	if e != nil || !created || receipt.ID == "" || receipt.ExecutionAuthorized || receipt.MaxSpendMicrousd != 0 {
		t.Fatal(receipt, created, e)
	}
	replay, created, e := h.prepareFactoryAdmission(ctx, req)
	if e != nil || created || replay != receipt {
		t.Fatal(replay, created, e)
	}
	if e = h.checkFactoryAdmission(ctx, req, receipt.ID); e != nil {
		t.Fatal(e)
	}
	bad := req
	bad.Preview.BaseSHA = strings.Repeat("b", 40)
	if e = h.checkFactoryAdmission(ctx, bad, receipt.ID); e == nil {
		t.Fatal("changed revision accepted")
	}
	if _, e = db.Exec("UPDATE factory_specification_reviews SET max_spend_microusd=1 WHERE id=$1", req.ApprovalID); e == nil {
		t.Fatal("positive review budget accepted")
	}
	r = reviewCall(h, reviewCreator, reviewOrg, reviewRepo, req.DraftID, req.Preview.SpecificationSHA256, "revoke", "")
	if r.Code != 201 {
		t.Fatal(r.Code, r.Body.String())
	}
	if e = h.checkFactoryAdmission(ctx, req, receipt.ID); e == nil {
		t.Fatal("revoked admission accepted")
	}
	if _, _, e = h.prepareFactoryAdmission(ctx, req); e == nil {
		t.Fatal("revoked admission replayed")
	}
	for table, want := range map[string]int{"factory_execution_preparations": 1, "tasks": 0, "agent_runs": 0, "model_attempt_authorities": 0} {
		var n int
		if e = db.QueryRow("SELECT COUNT(*) FROM " + table).Scan(&n); e != nil || n != want {
			t.Fatal(table, n, e)
		}
	}
}

func TestFactoryAdmissionRejectsCorruptStoredDAG(t *testing.T) {
	db := factoryDraftDB(t)
	h, req := admissionFixture(t, db)
	r := reviewCall(h, reviewAdmin, reviewOrg, reviewRepo, req.DraftID, req.Preview.SpecificationSHA256, "approve", "")
	if r.Code != 201 {
		t.Fatal(r.Code, r.Body.String())
	}
	var approved factoryReviewReceipt
	if e := json.Unmarshal(r.Body.Bytes(), &approved); e != nil {
		t.Fatal(e)
	}
	req.ApprovalID = approved.ID
	if _, e := db.Exec("UPDATE factory_specification_tasks SET payload='{}' WHERE draft_id=$1", req.DraftID); e != nil {
		t.Fatal(e)
	}
	if _, _, e := h.prepareFactoryAdmission(context.Background(), req); e == nil {
		t.Fatal("corrupt persisted graph accepted")
	}
}

func TestFactoryAdmissionConcurrentSQLite(t *testing.T) {
	checkFactoryAdmissionConcurrent(t, factoryDraftDB(t))
}

func checkFactoryAdmissionConcurrent(t *testing.T, db *sql.DB) {
	t.Helper()
	h, req := admissionFixture(t, db)
	r := reviewCall(h, reviewAdmin, reviewOrg, reviewRepo, req.DraftID, req.Preview.SpecificationSHA256, "approve", "")
	if r.Code != 201 {
		t.Fatal(r.Code, r.Body.String())
	}
	var approved factoryReviewReceipt
	if e := json.Unmarshal(r.Body.Bytes(), &approved); e != nil {
		t.Fatal(e)
	}
	req.ApprovalID = approved.ID
	type outcome struct {
		r       factoryAdmissionReceipt
		created bool
		err     error
	}
	out := make(chan outcome, 8)
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 8; j++ {
				receipt, created, e := h.prepareFactoryAdmission(context.Background(), req)
				if e == nil || j == 7 {
					out <- outcome{receipt, created, e}
					return
				}
			}
		}()
	}
	wg.Wait()
	close(out)
	var expected factoryAdmissionReceipt
	created := 0
	for result := range out {
		if result.err != nil {
			t.Fatal(result.err)
		}
		if result.created {
			created++
		}
		if expected.ID == "" {
			expected = result.r
		} else if expected != result.r {
			t.Fatal("different preparation receipt")
		}
	}
	if created != 1 {
		t.Fatal("created count", created)
	}
	if _, e := db.Exec("UPDATE users SET role='member' WHERE id=$1", reviewAdmin); e != nil {
		t.Fatal(e)
	}
	if e := h.checkFactoryAdmission(context.Background(), req, expected.ID); e == nil {
		t.Fatal("revoked reviewer role still authorizes preparation")
	}
}

func TestFactoryAdmissionPostgres(t *testing.T) {
	raw := os.Getenv("FACTORY_PREPARATION_TEST_POSTGRES_URL")
	if raw == "" {
		t.Skip("requires explicitly provisioned local disposable PostgreSQL")
	}
	u, e := url.Parse(raw)
	if e != nil || u.Hostname() != "127.0.0.1" || u.Path != "/factory_preparation_test" {
		t.Fatal("refusing non-disposable PostgreSQL URL")
	}
	db, e := sql.Open("postgres", raw)
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	db.SetMaxOpenConns(4)
	if e = goose.SetDialect("postgres"); e != nil {
		t.Fatal(e)
	}
	if e = goose.Up(db, "../../../../packages/db/migrations"); e != nil {
		t.Fatal(e)
	}
	seedFactoryDraftDB(t, db)
	checkFactoryAdmissionConcurrent(t, db)
}
