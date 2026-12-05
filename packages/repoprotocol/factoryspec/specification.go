package factoryspec

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"regexp"
	"sort"
	"strings"
	"unicode/utf8"
)

const MaxSpecBytes = 128 * 1024

var specSHA256 = regexp.MustCompile(`^[a-f0-9]{64}$`)

func digestBytes(raw []byte) string { sum := sha256.Sum256(raw); return hex.EncodeToString(sum[:]) }

func explicitlyFalse(m map[string]json.RawMessage, k string) bool {
	return bytes.Equal(bytes.TrimSpace(m[k]), []byte("false"))
}

var specID = regexp.MustCompile(`^[A-Z][A-Z0-9-]{0,63}$`)

type SpecRequirement struct {
	ID          string `json:"id"`
	Description string `json:"description"`
}

type SpecTask struct {
	Title         string   `json:"title"`
	ID            string   `json:"id"`
	RequirementID string   `json:"requirement_id,omitempty"`
	DependsOn     []string `json:"depends_on"`
	Acceptance    []string `json:"acceptance"`
}

type SpecDraft struct {
	Version      string            `json:"version"`
	SourceSHA256 string            `json:"source_sha256"`
	Application  json.RawMessage   `json:"application"`
	Requirements []SpecRequirement `json:"requirements"`
	Tasks        []SpecTask        `json:"tasks"`
}

type SpecPlan struct {
	Version              string            `json:"version"`
	SpecificationSHA256  string            `json:"specification_sha256"`
	SourceSHA256         string            `json:"source_sha256"`
	Plan                 Plan              `json:"plan"`
	Requirements         []SpecRequirement `json:"requirements"`
	Tasks                []SpecTask        `json:"tasks"`
	SpendingAuthorized   bool              `json:"spending_authorized"`
	ProductionAuthorized bool              `json:"production_authorized"`
	ExecutionAuthorized  bool              `json:"execution_authorized"`
	ReviewRequired       bool              `json:"review_required"`
	VerificationStatus   string            `json:"verification_status"`
}

// specObject enforces case-sensitive field names, presence, and non-null values.
// The caller must first reject duplicate keys recursively.
func specObject(raw []byte, required, optional []string) (map[string]json.RawMessage, error) {
	var m map[string]json.RawMessage
	if err := json.Unmarshal(raw, &m); err != nil || m == nil {
		return nil, fmt.Errorf("invalid specification object")
	}
	allowed := map[string]bool{}
	for _, k := range required {
		allowed[k] = true
		if _, ok := m[k]; !ok {
			return nil, fmt.Errorf("missing specification field: %s", k)
		}
	}
	for _, k := range optional {
		allowed[k] = true
	}
	for k, v := range m {
		if !allowed[k] || bytes.Equal(bytes.TrimSpace(v), []byte("null")) {
			return nil, fmt.Errorf("unknown or null specification field: %s", k)
		}
	}
	return m, nil
}

func specText(s string) bool { return strings.TrimSpace(s) != "" && len(s) <= 4096 }

// PlanSpecification validates a pinned, untrusted draft and delegates component
// resolution to the existing planner. It does not authorize, fetch, schedule,
// persist or execute anything. SourceSHA256 is a claimed reference, not a
// verified producer attestation.
func PlanSpecification(r io.Reader, pin string) (SpecPlan, error) {
	var empty SpecPlan
	raw, err := io.ReadAll(io.LimitReader(r, MaxSpecBytes+1))
	if err != nil {
		return empty, err
	}
	if len(raw) > MaxSpecBytes || !utf8.Valid(raw) || !specSHA256.MatchString(pin) || digestBytes(raw) != pin {
		return empty, fmt.Errorf("specification size or pin mismatch")
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	if err = CheckJSON(d, 0); err != nil {
		return empty, err
	}
	if _, err = d.Token(); err != io.EOF {
		return empty, fmt.Errorf("trailing specification data")
	}
	fields, err := specObject(raw, []string{"version", "source_sha256", "application", "requirements", "tasks", "spending_authorized", "production_authorized", "execution_authorized", "review_required"}, nil)
	if err != nil {
		return empty, err
	}
	if !explicitlyFalse(fields, "spending_authorized") || !explicitlyFalse(fields, "production_authorized") || !explicitlyFalse(fields, "execution_authorized") || !bytes.Equal(bytes.TrimSpace(fields["review_required"]), []byte("true")) {
		return empty, fmt.Errorf("specification must be an unauthorized review draft")
	}
	var draft SpecDraft
	if err = json.Unmarshal(raw, &draft); err != nil {
		return empty, err
	}
	if draft.Version != "factory.spec.v1" || !specSHA256.MatchString(draft.SourceSHA256) {
		return empty, fmt.Errorf("unsupported specification or source digest")
	}
	if len(draft.Requirements) == 0 || len(draft.Requirements) > 128 || len(draft.Tasks) == 0 || len(draft.Tasks) > 256 {
		return empty, fmt.Errorf("invalid specification graph size")
	}
	var rr, tt []json.RawMessage
	if err = json.Unmarshal(fields["requirements"], &rr); err != nil {
		return empty, err
	}
	if err = json.Unmarshal(fields["tasks"], &tt); err != nil {
		return empty, err
	}
	reqs := map[string]bool{}
	for i, req := range draft.Requirements {
		if _, err = specObject(rr[i], []string{"id", "description"}, nil); err != nil {
			return empty, err
		}
		if !specID.MatchString(req.ID) || reqs[req.ID] || !specText(req.Description) {
			return empty, fmt.Errorf("invalid or duplicate requirement")
		}
		reqs[req.ID] = true
	}
	tasks := map[string]SpecTask{}
	covered := map[string]bool{}
	for i, task := range draft.Tasks {
		if _, err = specObject(tt[i], []string{"id", "title", "depends_on", "acceptance"}, []string{"requirement_id"}); err != nil {
			return empty, err
		}
		if _, ok := tasks[task.ID]; ok || !specID.MatchString(task.ID) || !specText(task.Title) || task.DependsOn == nil || len(task.DependsOn) > 256 || len(task.Acceptance) == 0 || len(task.Acceptance) > 32 {
			return empty, fmt.Errorf("invalid or duplicate task")
		}
		if task.RequirementID != "" {
			if !reqs[task.RequirementID] {
				return empty, fmt.Errorf("unknown requirement")
			}
			covered[task.RequirementID] = true
		}
		seen := map[string]bool{}
		for _, dep := range task.DependsOn {
			if seen[dep] || !specID.MatchString(dep) {
				return empty, fmt.Errorf("invalid or duplicate dependency")
			}
			seen[dep] = true
		}
		for _, a := range task.Acceptance {
			if !specText(a) {
				return empty, fmt.Errorf("invalid acceptance draft")
			}
		}
		sort.Strings(task.DependsOn)
		tasks[task.ID] = task
	}
	for id := range reqs {
		if !covered[id] {
			return empty, fmt.Errorf("requirement not mapped to task")
		}
	}
	ids := make([]string, 0, len(tasks))
	for id := range tasks {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	state := map[string]uint8{}
	ordered := make([]SpecTask, 0, len(tasks))
	var visit func(string) error
	visit = func(id string) error {
		task, ok := tasks[id]
		if !ok {
			return fmt.Errorf("unknown task dependency")
		}
		if state[id] == 1 {
			return fmt.Errorf("task dependency cycle")
		}
		if state[id] == 2 {
			return nil
		}
		state[id] = 1
		for _, dep := range task.DependsOn {
			if err := visit(dep); err != nil {
				return err
			}
		}
		state[id] = 2
		ordered = append(ordered, task)
		return nil
	}
	for _, id := range ids {
		if err = visit(id); err != nil {
			return empty, err
		}
	}
	sort.Slice(draft.Requirements, func(i, j int) bool { return draft.Requirements[i].ID < draft.Requirements[j].ID })
	p, err := PlanManifest(bytes.NewReader(draft.Application))
	if err != nil {
		return empty, err
	}
	return SpecPlan{Version: draft.Version, SpecificationSHA256: pin, SourceSHA256: draft.SourceSHA256, Plan: p, Requirements: draft.Requirements, Tasks: ordered, ReviewRequired: true, VerificationStatus: "not-run"}, nil
}
