package main

import (
	"encoding/json"
	"github.com/ai-dev-control-plane/execution/buildrecipe"
	"io"
)

func writeBuildRecipePlan(in io.Reader, out io.Writer) error {
	r, err := buildrecipe.Decode(in)
	if err != nil {
		return err
	}
	order, err := r.Order()
	if err != nil {
		return err
	}
	digest, err := r.Digest()
	if err != nil {
		return err
	}
	profile, err := buildrecipe.OfflineProfile(r.Style)
	if err != nil {
		return err
	}
	return json.NewEncoder(out).Encode(struct {
		Digest     string              `json:"recipe_sha256"`
		Order      []string            `json:"build_order"`
		Target     string              `json:"target"`
		Profile    buildrecipe.Profile `json:"profile"`
		Authorized bool                `json:"execution_authorized"`
	}{Digest: digest, Order: order, Target: r.Target, Profile: profile})
}
