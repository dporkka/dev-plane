package runtimes

import (
	"encoding/hex"
	"fmt"
	"strings"
)

// NuOSGenerationState is a caller-supplied snapshot, not an authoritative store.
// Digests identify immutable image manifests. Revision must be checked again by
// the trusted installer in its atomic transaction; planning alone grants nothing.
type NuOSGenerationState struct {
	Revision  uint64
	Confirmed string
	Pending   string
	Booted    bool
}

// Healthy is an observation supplied by the caller, not authenticated evidence.
// A trusted installer must independently validate the health receipt, image
// signature, anti-downgrade policy, recovery compatibility and revision.
type NuOSGenerationRequest struct {
	ExpectedRevision uint64
	Action           string
	Candidate        string
	Healthy          bool
}

type NuOSGenerationPlan struct {
	Next                NuOSGenerationState
	ExecutionAuthorized bool
}

func validNuOSGenerationDigest(digest string) bool {
	if len(digest) != 64 || strings.ToLower(digest) != digest {
		return false
	}
	_, err := hex.DecodeString(digest)
	return err == nil
}

// PlanNuOSGenerationTransition is a deterministic advisory projection. It never
// writes files, changes boot targets, authenticates health, or authorizes execution.
func PlanNuOSGenerationTransition(state NuOSGenerationState, req NuOSGenerationRequest) (NuOSGenerationPlan, error) {
	deny := func() (NuOSGenerationPlan, error) {
		return NuOSGenerationPlan{}, fmt.Errorf("invalid or stale NuOS generation transition")
	}
	if state.Revision == 0 || state.Revision == ^uint64(0) || req.ExpectedRevision != state.Revision ||
		!validNuOSGenerationDigest(state.Confirmed) || !validNuOSGenerationDigest(req.Candidate) ||
		(state.Pending == "" && state.Booted) ||
		(state.Pending != "" && (!validNuOSGenerationDigest(state.Pending) || state.Pending == state.Confirmed)) {
		return deny()
	}
	if req.Healthy && req.Action != "confirm" {
		return deny()
	}
	next := state
	switch req.Action {
	case "stage":
		if state.Pending != "" || req.Candidate == state.Confirmed {
			return deny()
		}
		next.Pending = req.Candidate
	case "observe-boot":
		if state.Pending != req.Candidate || state.Booted {
			return deny()
		}
		next.Booted = true
	case "confirm":
		if state.Pending != req.Candidate || !state.Booted || !req.Healthy {
			return deny()
		}
		next.Confirmed = state.Pending
		next.Pending = ""
		next.Booted = false
	case "rollback":
		if state.Pending != req.Candidate {
			return deny()
		}
		next.Pending = ""
		next.Booted = false
	default:
		return deny()
	}
	next.Revision++
	return NuOSGenerationPlan{Next: next}, nil
}
