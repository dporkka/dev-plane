package gateway

import (
	"crypto/hmac"
	"crypto/sha1" // walgit delivery identifier, not authentication
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"unicode/utf8"
)

// NuggitRefEvent is a verified wire event, not a task or merge authorization.
// The receiver must bind the configured forge instance and repository to a tenant.
type NuggitRefEvent struct {
	Repository    string
	Sequence      uint64
	Ref           string
	RefType       string
	Action        string
	OldOID        string
	NewOID        string
	Pusher        string
	CorrelationID string
	EntryKind     string
	RequestID     string
}

// NuggitRefKey identifies an event within a single authoritative forge instance.
// Persist this with the instance identity and the effect in one transaction.
type NuggitRefKey struct {
	Repository string
	Sequence   uint64
	Ref        string
}

func (e NuggitRefEvent) Key() NuggitRefKey {
	return NuggitRefKey{e.Repository, e.Sequence, e.Ref}
}

type nuggitWireEvent struct {
	Repository    string `json:"repo"`
	Ref           string `json:"ref_name"`
	RefType       string `json:"ref_type"`
	Action        string `json:"action"`
	OldOID        string `json:"old"`
	NewOID        string `json:"new"`
	Pusher        string `json:"pusher"`
	CorrelationID string `json:"correlation_id"`
	WAL           struct {
		Version   uint32 `json:"schema_version"`
		Sequence  string `json:"seq"`
		EntryKind string `json:"entry_kind"`
		RequestID string `json:"request_id"`
	} `json:"_walgit"`
}

const nuggitBatchLimit = 10 * 1024 * 1024

// ParseNuggitRefBatch authenticates the exact raw POST and validates the entire
// walgit v1 array before returning any event. expectedRepository and secret
// must come from trusted receiver configuration, not from the request.
// The parser is stateless: it neither acknowledges delivery nor commits effects.
// WAL sequences need not be contiguous (maintenance entries produce no events).
func ParseNuggitRefBatch(r *http.Request, secret, expectedRepository string) ([]NuggitRefEvent, error) {
	if r == nil || r.Body == nil || r.Method != http.MethodPost || secret == "" || expectedRepository == "" {
		return nil, errors.New("invalid Nuggit receiver configuration or request")
	}
	defer func() { _ = r.Body.Close() }()
	signatures := r.Header.Values("X-Walgit-Signature")
	deliveries := r.Header.Values("X-Walgit-Delivery")
	if len(signatures) != 1 || len(deliveries) != 1 {
		return nil, errors.New("missing or ambiguous Nuggit authentication headers")
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, nuggitBatchLimit+1))
	if err != nil || len(body) > nuggitBatchLimit {
		return nil, errors.New("invalid or oversized Nuggit body")
	}
	expected := "sha256=" + computeHMACSHA256(body, secret)
	if !hmac.Equal([]byte(expected), []byte(signatures[0])) {
		return nil, errors.New("invalid Nuggit signature")
	}
	digest := sha1.Sum(body)
	if deliveries[0] != hex.EncodeToString(digest[:]) {
		return nil, errors.New("invalid Nuggit delivery identifier")
	}
	var batch []nuggitWireEvent
	if !utf8.Valid(body) || json.Unmarshal(body, &batch) != nil || len(batch) == 0 {
		return nil, errors.New("invalid Nuggit event array")
	}
	events := make([]NuggitRefEvent, 0, len(batch))
	seen := make(map[NuggitRefKey]struct{}, len(batch))
	var previous uint64
	for _, w := range batch {
		seq, err := strconv.ParseUint(w.WAL.Sequence, 10, 64)
		if err != nil || seq == 0 || strconv.FormatUint(seq, 10) != w.WAL.Sequence || seq < previous || w.Repository != expectedRepository || w.WAL.Version != 1 || (w.WAL.EntryKind != "push" && w.WAL.EntryKind != "ref_update") {
			return nil, errors.New("invalid Nuggit event scope, schema or sequence")
		}
		if !validNuggitRef(w.Ref) || nuggitRefType(w.Ref) != w.RefType || !validNuggitOID(w.OldOID) || !validNuggitOID(w.NewOID) || len(w.OldOID) != len(w.NewOID) || w.OldOID == w.NewOID {
			return nil, errors.New("invalid Nuggit reference transition")
		}
		action := "update"
		if strings.Trim(w.OldOID, "0") == "" {
			action = "create"
		} else if strings.Trim(w.NewOID, "0") == "" {
			action = "delete"
		}
		if w.Action != action {
			return nil, errors.New("invalid Nuggit action")
		}
		e := NuggitRefEvent{Repository: w.Repository, Sequence: seq, Ref: w.Ref, RefType: w.RefType, Action: w.Action, OldOID: w.OldOID, NewOID: w.NewOID, Pusher: w.Pusher, CorrelationID: w.CorrelationID, EntryKind: w.WAL.EntryKind, RequestID: w.WAL.RequestID}
		if _, ok := seen[e.Key()]; ok {
			return nil, errors.New("duplicate Nuggit event identity within batch")
		}
		seen[e.Key()] = struct{}{}
		events = append(events, e)
		previous = seq
	}
	return events, nil
}

func nuggitRefType(ref string) string {
	if strings.HasPrefix(ref, "refs/heads/") {
		return "branch"
	}
	if strings.HasPrefix(ref, "refs/tags/") {
		return "tag"
	}
	return ""
}

func validNuggitOID(s string) bool {
	if len(s) != 40 && len(s) != 64 {
		return false
	}
	for _, c := range s {
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
}

func validNuggitRef(s string) bool {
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
