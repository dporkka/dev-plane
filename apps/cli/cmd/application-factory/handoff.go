package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path"
	"regexp"
	"strings"
	"time"

	"github.com/ai-dev-control-plane/repoprotocol"
)

const maxHandoffBytes = 128 * 1024

type Handoff struct {
	Version       int                   `json:"version"`
	CandidateHead string                `json:"candidate_head"`
	PlanSHA256    string                `json:"plan_sha256"`
	TreeSHA256    string                `json:"tree_sha256"`
	ChangedPaths  []string              `json:"changed_paths"`
	WorkItem      repoprotocol.WorkItem `json:"work_item"`
}

var repositoryID = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]{0,99}/[A-Za-z0-9][A-Za-z0-9_.-]{0,99}$`)
var commitID = regexp.MustCompile(`^(?:[a-f0-9]{40}|[a-f0-9]{64})$`)

// handoff binds the manifest and receipt to committed bytes, not a mutable
// workspace or an asserted passing gate. Admission remains an explicit
// operation in the existing control plane; a draft cannot be scheduled.
func handoff(ctx context.Context, manifest, receipt io.Reader, repoDir, repoID, candidate string) (Handoff, error) {
	if !repositoryID.MatchString(repoID) || !commitID.MatchString(candidate) || repoDir == "" {
		return Handoff{}, fmt.Errorf("repository identity, trusted local checkout and full candidate SHA required")
	}
	p, err := plan(manifest)
	if err != nil {
		return Handoff{}, err
	}
	expected, _, err := renderPlan(p)
	if err != nil {
		return Handoff{}, err
	}
	raw, err := io.ReadAll(io.LimitReader(receipt, maxHandoffBytes+1))
	if err != nil {
		return Handoff{}, err
	}
	if len(raw) > maxHandoffBytes {
		return Handoff{}, fmt.Errorf("receipt too large")
	}
	var supplied GenerationReceipt
	if err = json.Unmarshal(raw, &supplied); err != nil {
		return Handoff{}, err
	}
	// The workspace is informational and is never opened or trusted.
	expected.Workspace = supplied.Workspace
	canonical, err := json.Marshal(expected)
	if err != nil {
		return Handoff{}, err
	}
	var compact bytes.Buffer
	if err = json.Compact(&compact, raw); err != nil {
		return Handoff{}, err
	}
	if !bytes.Equal(compact.Bytes(), canonical) {
		return Handoff{}, fmt.Errorf("receipt differs from canonical pinned generation")
	}
	head, err := readGit(ctx, repoDir, "rev-parse", "--verify", "HEAD^{commit}")
	if err != nil {
		return Handoff{}, err
	}
	if strings.TrimSpace(string(head)) != candidate {
		return Handoff{}, fmt.Errorf("checkout HEAD differs from candidate")
	}
	if err = verifyInitialCommit(ctx, repoDir, candidate); err != nil {
		return Handoff{}, err
	}
	if err = verifyCommittedFiles(ctx, repoDir, candidate, expected.Files); err != nil {
		return Handoff{}, err
	}
	// Recheck the head after reading immutable objects. The actual verifier
	// must still check its own clean worktree before and after execution.
	head, err = readGit(ctx, repoDir, "rev-parse", "--verify", "HEAD^{commit}")
	if err != nil || strings.TrimSpace(string(head)) != candidate {
		return Handoff{}, fmt.Errorf("checkout HEAD changed during handoff")
	}
	paths := make([]string, 0, len(expected.Files))
	for _, f := range expected.Files {
		paths = append(paths, f.Path)
	}
	identity, err := json.Marshal([]string{repoID, candidate, expected.PlanSHA256, expected.TreeSHA256})
	if err != nil {
		return Handoff{}, err
	}
	item := repoprotocol.WorkItem{
		ID: "factory-" + digest(identity), Repository: repoID, Objective: "Qualify generated application " + p.Name,
		AcceptanceCriteria: []string{"Verify exact candidate " + candidate, "Factory plan SHA256 " + expected.PlanSHA256, "Factory content SHA256 " + expected.TreeSHA256},
		OwnershipPaths:     append([]string(nil), paths...), Risk: repoprotocol.RiskHigh, Cost: 1,
		RequiredGates: []string{"fast", "full", repoprotocol.GateIndependentReview, repoprotocol.GateHumanApproval},
		BaseSHA:       candidate, State: repoprotocol.WorkDraft,
	}
	if err = item.Validate(); err != nil {
		return Handoff{}, err
	}
	return Handoff{Version: 1, CandidateHead: candidate, PlanSHA256: expected.PlanSHA256, TreeSHA256: expected.TreeSHA256, ChangedPaths: paths, WorkItem: item}, nil
}

// readGit uses only fixed read-only builtin commands on an operator-selected
// local checkout. Ignore inherited Git overrides and prohibit lazy fetches.
// Output and runtime are bounded; no generated command is executed.
func readGit(ctx context.Context, dir string, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", append([]string{"--no-pager", "--no-replace-objects", "-c", "core.fsmonitor=false"}, args...)...)
	cmd.Dir = dir
	for _, v := range os.Environ() {
		if !strings.HasPrefix(strings.ToUpper(v), "GIT_") {
			cmd.Env = append(cmd.Env, v)
		}
	}
	cmd.Env = append(cmd.Env, "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_TERMINAL_PROMPT=0", "GIT_NO_LAZY_FETCH=1", "GIT_OPTIONAL_LOCKS=0")
	var out boundedGitOutput
	cmd.Stdout = &out
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("read git %s: %w", args[0], err)
	}
	if out.overflow {
		return nil, fmt.Errorf("git output too large")
	}
	return out.Bytes(), nil
}

type boundedGitOutput struct {
	bytes.Buffer
	overflow bool
}

func (b *boundedGitOutput) Write(p []byte) (int, error) {
	if len(p) > maxHandoffBytes-b.Len() {
		b.overflow = true
		return 0, fmt.Errorf("git output too large")
	}
	return b.Buffer.Write(p)
}

// Read the actual commit object, not rev-list: shallow history may hide
// parents but does not change the immutable commit header.
func verifyInitialCommit(ctx context.Context, dir, candidate string) error {
	raw, err := readGit(ctx, dir, "cat-file", "commit", candidate)
	if err != nil {
		return err
	}
	header, _, ok := bytes.Cut(raw, []byte("\n\n"))
	if !ok {
		return fmt.Errorf("candidate commit has no header terminator")
	}
	lines := bytes.Split(header, []byte("\n"))
	if len(lines) == 0 || !bytes.HasPrefix(lines[0], []byte("tree ")) || !commitID.MatchString(string(lines[0][5:])) {
		return fmt.Errorf("invalid candidate commit tree")
	}
	if err := requireGitObjectType(ctx, dir, string(lines[0][5:]), "tree"); err != nil {
		return err
	}
	for _, line := range lines[1:] {
		if bytes.HasPrefix(line, []byte("parent ")) {
			return fmt.Errorf("handoff requires the initial generated commit")
		}
	}
	return nil
}

func requireGitObjectType(ctx context.Context, dir, oid, expected string) error {
	actual, err := readGit(ctx, dir, "cat-file", "-t", oid)
	if err != nil {
		return err
	}
	if strings.TrimSpace(string(actual)) != expected {
		return fmt.Errorf("unexpected Git object type for %s: expected %s", oid, expected)
	}
	return nil
}

func verifyCommittedFiles(ctx context.Context, dir, candidate string, files []generatedFile) error {
	expected := map[string]string{}
	dirs := map[string]bool{}
	for _, f := range files {
		expected[f.Path] = f.SHA256
		for d := path.Dir(f.Path); d != "."; d = path.Dir(d) {
			dirs[d] = true
		}
	}
	raw, err := readGit(ctx, dir, "ls-tree", "-r", "-t", "-z", "--full-tree", candidate)
	if err != nil {
		return err
	}
	if len(raw) == 0 || raw[len(raw)-1] != 0 {
		return fmt.Errorf("invalid git tree listing")
	}
	for _, entry := range bytes.Split(raw[:len(raw)-1], []byte{0}) {
		meta, name, ok := strings.Cut(string(entry), "\t")
		fields := strings.Fields(meta)
		if !ok || len(fields) != 3 || !commitID.MatchString(fields[2]) {
			return fmt.Errorf("invalid git tree entry")
		}
		if fields[0] == "040000" && fields[1] == "tree" && dirs[name] {
			if err := requireGitObjectType(ctx, dir, fields[2], "tree"); err != nil {
				return err
			}
			delete(dirs, name)
			continue
		}
		sha, ok := expected[name]
		if !ok || fields[0] != "100644" || fields[1] != "blob" {
			return fmt.Errorf("unexpected committed path or mode: %s", name)
		}
		if err := requireGitObjectType(ctx, dir, fields[2], "blob"); err != nil {
			return err
		}
		data, err := readGit(ctx, dir, "cat-file", "blob", fields[2])
		if err != nil {
			return err
		}
		if digest(data) != sha {
			return fmt.Errorf("committed content mismatch: %s", name)
		}
		delete(expected, name)
	}
	if len(expected) != 0 || len(dirs) != 0 {
		return fmt.Errorf("candidate is missing generated paths")
	}
	return nil
}
