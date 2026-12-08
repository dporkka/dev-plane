package modelrouter

import "encoding/json"

// ReportedUsage keeps provider measurements separate from legacy estimates.
// Cache and reasoning counts are subsets of input and output, respectively.
// Nil means unreported, not zero. This struct contains no conversation content.
type ReportedUsage struct {
	InputTokens       *int `json:"input_tokens,omitempty"`
	OutputTokens      *int `json:"output_tokens,omitempty"`
	TotalTokens       *int `json:"total_tokens,omitempty"`
	CachedInputTokens *int `json:"cached_input_tokens,omitempty"`
	ReasoningTokens   *int `json:"reasoning_tokens,omitempty"`
}

func parseReportedOpenAIUsage(raw []byte) (*ReportedUsage, string) {
	if len(raw) == 0 {
		return nil, "missing"
	}
	var v struct {
		Input        *int `json:"prompt_tokens"`
		Output       *int `json:"completion_tokens"`
		Total        *int `json:"total_tokens"`
		InputDetails struct {
			Cache *int `json:"cached_tokens"`
		} `json:"prompt_tokens_details"`
		OutputDetails struct {
			Reasoning *int `json:"reasoning_tokens"`
		} `json:"completion_tokens_details"`
	}
	if err := json.Unmarshal(raw, &v); err != nil {
		return nil, "invalid"
	}
	u := &ReportedUsage{InputTokens: v.Input, OutputTokens: v.Output, TotalTokens: v.Total, CachedInputTokens: v.InputDetails.Cache, ReasoningTokens: v.OutputDetails.Reasoning}
	for _, n := range []*int{u.InputTokens, u.OutputTokens, u.TotalTokens, u.CachedInputTokens, u.ReasoningTokens} {
		if n != nil && (*n < 0 || uint64(*n) > 4294967295) {
			return nil, "invalid"
		}
	}
	if u.InputTokens == nil && u.OutputTokens == nil && u.TotalTokens == nil && u.CachedInputTokens == nil && u.ReasoningTokens == nil {
		return nil, "missing"
	}
	if u.CachedInputTokens != nil && u.InputTokens != nil && *u.CachedInputTokens > *u.InputTokens {
		return nil, "invalid"
	}
	if u.ReasoningTokens != nil && u.OutputTokens != nil && *u.ReasoningTokens > *u.OutputTokens {
		return nil, "invalid"
	}
	if u.InputTokens == nil || u.OutputTokens == nil {
		return u, "partial"
	}
	total := uint64(*u.InputTokens) + uint64(*u.OutputTokens)
	if total > 4294967295 || (u.TotalTokens != nil && uint64(*u.TotalTokens) != total) {
		return nil, "invalid"
	}
	if u.TotalTokens == nil {
		v := int(total)
		u.TotalTokens = &v
	}
	return u, "reported"
}
