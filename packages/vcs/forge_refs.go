package vcs

import (
	"context"
	"errors"
	"net/url"
	"sort"
	"strings"
)

type ForgeKind string

const (
	ForgeGitHub        ForgeKind = "github"
	ForgeGitea         ForgeKind = "gitea"
	ForgeNuggit        ForgeKind = "nuggit"
	maxForgeRefQueries           = 128
)

// ForgeRefScope is supplied by trusted operator configuration, not agent input.
// The provider label identifies the configured authority; Git transport alone
// cannot authenticate the vendor or establish tenant authorization.
type ForgeRefScope struct {
	Provider   ForgeKind
	Instance   string
	Tenant     string
	Repository string
	URL        string
}

// ForgeRefObservation records only the named refs advertised to this credential.
// Missing means not advertised, not proof of deletion. No merge/write authority.
type ForgeRefObservation struct {
	Scope     ForgeRefScope
	Requested []string
	Refs      map[string]string
}

type ForgeRefReader interface {
	ReadRefs(context.Context, ForgeRefScope, []string, map[string]string) (ForgeRefObservation, error)
}

type GitForgeRefReader struct{ runner CommandRunner }

func NewGitForgeRefReader(runner CommandRunner) *GitForgeRefReader {
	if runner == nil {
		runner = ExecRunner{}
	}
	return &GitForgeRefReader{runner: runner}
}

func validForgeScope(s ForgeRefScope) bool {
	switch s.Provider {
	case ForgeGitHub, ForgeGitea, ForgeNuggit:
	default:
		return false
	}
	for _, v := range []string{s.Instance, s.Tenant, s.Repository} {
		if v == "" || strings.TrimSpace(v) != v || strings.ContainsAny(v, "\r\n\t") {
			return false
		}
	}
	owner, repo, ok := strings.Cut(s.Repository, "/")
	if !ok || owner == "" || repo == "" || strings.Contains(repo, "/") || owner == "." || owner == ".." || repo == "." || repo == ".." {
		return false
	}
	u, err := url.Parse(s.URL)
	return err == nil && u.Scheme == "https" && u.Hostname() != "" && u.User == nil && u.RawQuery == "" && !u.ForceQuery && u.Fragment == "" && u.Opaque == "" && u.RawPath == "" &&
		(strings.HasSuffix(u.Path, "/"+s.Repository+".git") || strings.HasSuffix(u.Path, "/"+s.Repository))
}

func validForgeRef(s string) bool {
	if !strings.HasPrefix(s, "refs/") || strings.Contains(s, "..") || strings.Contains(s, "@{") || strings.HasSuffix(s, ".") {
		return false
	}
	for _, c := range s {
		if c <= 32 || c == 127 || strings.ContainsRune("~^:?*[\\", c) {
			return false
		}
	}
	for _, part := range strings.Split(s, "/") {
		if part == "" || strings.HasPrefix(part, ".") || strings.HasSuffix(part, ".lock") {
			return false
		}
	}
	return true
}

func validForgeOID(s string) bool {
	if len(s) != 40 && len(s) != 64 {
		return false
	}
	nonzero := false
	for _, c := range s {
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
		if c != '0' {
			nonzero = true
		}
	}
	return nonzero
}

func requestedForgeRefs(refs []string) (map[string]bool, error) {
	if len(refs) == 0 || len(refs) > maxForgeRefQueries {
		return nil, errors.New("invalid exact-ref query size")
	}
	m := make(map[string]bool, len(refs))
	for _, ref := range refs {
		if !validForgeRef(ref) || m[ref] {
			return nil, errors.New("invalid or duplicate exact ref")
		}
		m[ref] = true
	}
	return m, nil
}

func (r *GitForgeRefReader) ReadRefs(ctx context.Context, scope ForgeRefScope, refs []string, env map[string]string) (ForgeRefObservation, error) {
	if !validForgeScope(scope) {
		return ForgeRefObservation{}, errors.New("invalid trusted forge scope")
	}
	wanted, err := requestedForgeRefs(refs)
	if err != nil {
		return ForgeRefObservation{}, err
	}
	// The runner and authentication environment are trusted runtime boundaries.
	// No API calls or local/remote ref writes are performed.
	args := append([]string{"-c", "http.followRedirects=false", "ls-remote", "--refs", "--", scope.URL}, refs...)
	result, err := r.runner.Run(ctx, Command{Name: "git", Args: args, Env: env})
	if err != nil {
		return ForgeRefObservation{}, errors.New("forge ref transport failed")
	}
	out := ForgeRefObservation{Scope: scope, Requested: append([]string(nil), refs...), Refs: map[string]string{}}
	if len(result.Stdout) > 1024*1024 {
		return ForgeRefObservation{}, errors.New("forge ref output exceeded observation limit")
	}
	width := 0
	for _, line := range strings.Split(strings.TrimSuffix(result.Stdout, "\n"), "\n") {
		if line == "" && result.Stdout == "" {
			break
		}
		oid, ref, ok := strings.Cut(line, "\t")
		if !ok || !wanted[ref] || !validForgeOID(oid) || out.Refs[ref] != "" || (width != 0 && width != len(oid)) {
			return ForgeRefObservation{}, errors.New("invalid or unexpected forge ref advertisement")
		}
		width = len(oid)
		out.Refs[ref] = oid
	}
	return out, nil
}

type ForgeRefDifference struct{ Ref, Before, After string }

func validateForgeObservation(o ForgeRefObservation) (map[string]bool, int, error) {
	if !validForgeScope(o.Scope) {
		return nil, 0, errors.New("invalid forge observation scope")
	}
	refs, err := requestedForgeRefs(o.Requested)
	if err != nil {
		return nil, 0, err
	}
	width := 0
	for ref, oid := range o.Refs {
		if !refs[ref] || !validForgeOID(oid) || (width != 0 && width != len(oid)) {
			return nil, 0, errors.New("invalid forge observation contents")
		}
		width = len(oid)
	}
	return refs, width, nil
}

// CompareForgeRefObservations is a deterministic advisory comparison. The
// caller must establish that observations share a trusted authority and
// credential visibility; differences are not authorization to act.
func CompareForgeRefObservations(before, after ForgeRefObservation) ([]ForgeRefDifference, error) {
	if before.Scope != after.Scope {
		return nil, errors.New("forge observation scope mismatch")
	}
	a, aw, err := validateForgeObservation(before)
	if err != nil {
		return nil, err
	}
	b, bw, err := validateForgeObservation(after)
	if err != nil {
		return nil, err
	}
	if len(a) != len(b) || (aw != 0 && bw != 0 && aw != bw) {
		return nil, errors.New("incompatible forge observations")
	}
	keys := make([]string, 0, len(a))
	for ref := range a {
		if !b[ref] {
			return nil, errors.New("incompatible requested ref set")
		}
		keys = append(keys, ref)
	}
	sort.Strings(keys)
	changes := make([]ForgeRefDifference, 0)
	for _, ref := range keys {
		if before.Refs[ref] != after.Refs[ref] {
			changes = append(changes, ForgeRefDifference{Ref: ref, Before: before.Refs[ref], After: after.Refs[ref]})
		}
	}
	return changes, nil
}
