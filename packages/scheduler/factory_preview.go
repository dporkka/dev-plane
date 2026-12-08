package scheduler

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"path"
	"regexp"
	"sort"
	"strings"

	repoprotocol "github.com/ai-dev-control-plane/repoprotocol"
	"github.com/ai-dev-control-plane/repoprotocol/factoryspec"
)

// FactoryTaskBinding is an operator-supplied mapping, not a model-generated
// command. The gate list has one entry per acceptance criterion, in order.
type FactoryTaskBinding struct {
	TaskID          string
	OwnershipPaths  []string
	Cost            int
	AcceptanceGates []string
}

type FactoryPreviewRequest struct {
	Specification       []byte
	SpecificationSHA256 string
	Config              []byte
	ConfigSHA256        string
	Repository          string
	BaseSHA             string
	Bindings            []FactoryTaskBinding
}

type FactoryPreview struct {
	SpecificationSHA256  string                  `json:"specification_sha256"`
	ConfigSHA256         string                  `json:"config_sha256"`
	Repository           string                  `json:"repository"`
	BaseSHA              string                  `json:"base_sha"`
	WorkItems            []repoprotocol.WorkItem `json:"work_items"`
	AcceptanceBindings   map[string][]string     `json:"acceptance_bindings"`
	Waves                [][]string              `json:"advisory_waves"`
	VerificationStatus   string                  `json:"verification_status"`
	ExecutionAuthorized  bool                    `json:"execution_authorized"`
	SpendingAuthorized   bool                    `json:"spending_authorized"`
	ProductionAuthorized bool                    `json:"production_authorized"`
	MaxSpendMicrousd     int64                   `json:"max_spend_microusd"`
}

var (
	previewRepository = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]{0,99}/[A-Za-z0-9][A-Za-z0-9_.-]{0,99}$`)
	previewBase       = regexp.MustCompile(`^[a-f0-9]{40}$`)
	previewPath       = regexp.MustCompile(`^[A-Za-z0-9_.-]+(/[A-Za-z0-9_.-]+)*$`)
)

func previewDigest(data []byte) string { sum := sha256.Sum256(data); return hex.EncodeToString(sum[:]) }

// PreviewFactoryDraft maps a validated exact-byte specification and pinned
// repository verification configuration to nonclaimable work drafts. Waves
// are a hypothetical ordering only; the actual scheduler rejects draft items.
// The caller must separately verify the actual repository base, policy
// ownership and concurrent PRs. No provider call or persistence occurs.
func PreviewFactoryDraft(req FactoryPreviewRequest) (FactoryPreview, error) {
	var empty FactoryPreview
	if !previewRepository.MatchString(req.Repository) || !previewBase.MatchString(req.BaseSHA) || req.BaseSHA == strings.Repeat("0", 40) {
		return empty, errors.New("explicit repository and base pin required")
	}
	if len(req.Config) == 0 || len(req.Config) > 128*1024 || previewDigest(req.Config) != req.ConfigSHA256 {
		return empty, errors.New("verification configuration pin mismatch")
	}
	cfg, err := repoprotocol.ParseConfigYAML(req.Config)
	if err != nil {
		return empty, err
	}
	if cfg.Work.Isolation == repoprotocol.IsolationNone {
		return empty, errors.New("isolated work policy required")
	}
	plan, err := factoryspec.PlanSpecification(bytes.NewReader(req.Specification), req.SpecificationSHA256)
	if err != nil {
		return empty, err
	}
	if len(req.Bindings) != len(plan.Tasks) {
		return empty, errors.New("one explicit binding required for every task")
	}
	bindings := make(map[string]FactoryTaskBinding, len(req.Bindings))
	for _, b := range req.Bindings {
		if _, ok := bindings[b.TaskID]; ok {
			return empty, errors.New("duplicate task binding")
		}
		bindings[b.TaskID] = b
	}
	// Bind canonical operator mappings too: gate order is criterion order;
	// ownership paths and task binding order are semantically unordered.
	canonical := make([]FactoryTaskBinding, 0, len(plan.Tasks))
	for _, task := range plan.Tasks {
		b, ok := bindings[task.ID]
		if !ok {
			return empty, errors.New("missing task binding")
		}
		if len(b.OwnershipPaths) > 64 || len(b.AcceptanceGates) != len(task.Acceptance) {
			return empty, errors.New("invalid binding size")
		}
		b.OwnershipPaths = append([]string(nil), b.OwnershipPaths...)
		sort.Strings(b.OwnershipPaths)
		canonical = append(canonical, b)
	}
	mapping, err := json.Marshal(canonical)
	if err != nil {
		return empty, err
	}
	mappingPin := previewDigest(mapping)
	// These identities are advisory; admission must also bind the tenant
	// and approval revision and verify current repository state.
	prefix := "factory-" + previewDigest([]byte(strings.ToLower(req.Repository)+"\n"+req.BaseSHA+"\n"+req.SpecificationSHA256+"\n"+req.ConfigSHA256+"\n"+mappingPin)) + "-"
	result := FactoryPreview{SpecificationSHA256: req.SpecificationSHA256, ConfigSHA256: req.ConfigSHA256, Repository: req.Repository, BaseSHA: req.BaseSHA, VerificationStatus: "not-run", AcceptanceBindings: map[string][]string{}}
	manifest := Manifest{MaxParallel: len(plan.Tasks), Capacity: Capacity{CPU: float64(cfg.Work.MaxParallelCost), MemoryMB: len(plan.Tasks)}}
	for _, t := range plan.Tasks {
		b, ok := bindings[t.ID]
		if !ok || b.Cost <= 0 || b.Cost > cfg.Work.MaxParallelCost || len(b.OwnershipPaths) == 0 || len(b.OwnershipPaths) > 64 || len(b.AcceptanceGates) != len(t.Acceptance) {
			return empty, errors.New("missing or invalid task binding")
		}
		paths := append([]string(nil), b.OwnershipPaths...)
		sort.Strings(paths)
		for i, p := range paths {
			if len(p) > 512 || !previewPath.MatchString(p) || path.Clean(p) != p || p == "." || p == ".." || strings.HasPrefix(p, "../") || (i > 0 && paths[i-1] == p) {
				return empty, errors.New("invalid ownership path")
			}
			for _, segment := range strings.Split(p, "/") {
				if segment == "." || segment == ".." || strings.EqualFold(segment, ".git") {
					return empty, errors.New("unsafe ownership path")
				}
			}
		}
		gates := map[string]bool{repoprotocol.GateIndependentReview: true, repoprotocol.GateHumanApproval: true}
		for _, g := range b.AcceptanceGates {
			if _, ok := cfg.Verification[g]; !ok || g == repoprotocol.GateIndependentReview || g == repoprotocol.GateHumanApproval {
				return empty, errors.New("acceptance criterion requires a known executable gate")
			}
			gates[g] = true
		}
		for _, g := range cfg.RequiredGatesForPaths(paths) {
			gates[g] = true
		}
		required := make([]string, 0, len(gates))
		for g := range gates {
			required = append(required, g)
		}
		sort.Strings(required)
		var deps []string
		for _, d := range t.DependsOn {
			deps = append(deps, prefix+d)
		}
		item := repoprotocol.WorkItem{ID: prefix + t.ID, Repository: req.Repository, Objective: t.Title, AcceptanceCriteria: append([]string(nil), t.Acceptance...), DependsOn: deps, OwnershipPaths: paths, Risk: repoprotocol.RiskHigh, Cost: b.Cost, RequiredGates: required, BaseSHA: req.BaseSHA, State: repoprotocol.WorkDraft}
		if err = item.Validate(); err != nil {
			return empty, err
		}
		result.WorkItems = append(result.WorkItems, item)
		result.AcceptanceBindings[item.ID] = append([]string(nil), b.AcceptanceGates...)
		manifest.Tasks = append(manifest.Tasks, Task{ID: item.ID, Owns: paths, DependsOn: deps, Resources: Resources{CPU: float64(b.Cost), MemoryMB: 1}})
	}
	result.Waves, err = PlanWaves(manifest)
	if err != nil {
		return empty, err
	}
	return result, nil
}
