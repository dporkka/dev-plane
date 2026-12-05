package budget

import (
	"context"
	"testing"
	"time"
)

func TestModelUsageByProviderAndModel(t *testing.T) {
	db := setupTestDB(t)
	defer db.Close()
	ctx := context.Background()
	_, err := db.Exec(`
 INSERT INTO projects (id, organization_id, name, slug) VALUES ('p1','o1','P1','p1'),('p2','o2','P2','p2');
 INSERT INTO tasks (id,project_id,repository_id,created_by,title) VALUES ('t1','p1','r','u','T1'),('t2','p2','r','u','T2');
 INSERT INTO agent_runs (id,task_id,status) VALUES ('r1','t1','completed'),('r2','t2','completed');
 `)
	if err != nil {
		t.Fatal(err)
	}
	engine := NewEngine(db)
	before := time.Now().UTC().Add(-time.Minute)
	for _, v := range []struct {
		run, task, model, provider string
		in, out                    int
		cost                       float64
	}{
		{"r1", "t1", "luna", "openai", 100, 20, 0.125},
		{"r1", "t1", "luna", "openai", 50, 10, 0.125},
		{"r1", "t1", "luna", "other", 200, 30, 0.5},
		{"r1", "t1", "sol", "openai", 400, 40, 1},
		{"r2", "t2", "luna", "openai", 9000, 9000, 99},
	} {
		if err := engine.RecordUsage(ctx, v.run, v.task, v.model, v.provider, v.in, v.out, v.cost, 1); err != nil {
			t.Fatal(err)
		}
	}
	var stored int
	if err := db.QueryRow("SELECT total_tokens FROM model_usage WHERE provider='other'").Scan(&stored); err != nil || stored != 230 {
		t.Fatalf("persisted total = %d, err=%v", stored, err)
	}
	// A pre-existing record from the old writer had a zero total; retain its input/output.
	_, err = db.Exec(`INSERT INTO model_usage (id,agent_run_id,task_id,model,provider,prompt_tokens,completion_tokens,total_tokens,cost,created_at) VALUES ('legacy','r1','t1','luna','openai',10,5,0,0.25,CURRENT_TIMESTAMP),('old','r1','t1','luna','openai',999,999,1998,9,'2000-01-01 00:00:00')`)
	if err != nil {
		t.Fatal(err)
	}
	got, err := engine.GetModelUsage(ctx, "o1", before, time.Now().UTC().Add(time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 {
		t.Fatalf("rows=%+v", got)
	}
	if g := got[0]; g.Provider != "openai" || g.Model != "luna" || g.Calls != 3 || g.InputTokens != 160 || g.OutputTokens != 35 || g.TotalTokens != 195 || g.RecordedCostUSD != 0.5 {
		t.Fatalf("luna=%+v", g)
	}
	if g := got[1]; g.Provider != "openai" || g.Model != "sol" || g.TotalTokens != 440 {
		t.Fatalf("sol=%+v", g)
	}
	if g := got[2]; g.Provider != "other" || g.Model != "luna" || g.TotalTokens != 230 {
		t.Fatalf("other=%+v", g)
	}
	if _, err = engine.GetModelUsage(ctx, "", before, time.Now().UTC()); err == nil {
		t.Fatal("empty organization accepted")
	}
	if _, err = engine.GetModelUsage(ctx, "o1", before, before); err == nil {
		t.Fatal("empty time window accepted")
	}
	if _, err = NewEngine(nil).GetModelUsage(ctx, "o1", before, time.Now().UTC()); err == nil {
		t.Fatal("missing ledger reported as zero usage")
	}
}
