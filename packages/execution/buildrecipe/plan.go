package buildrecipe

import (
	"encoding/json"
	"io"
)

// WritePlan emits a deterministic advisory build plan; it grants no authority.
func WritePlan(in io.Reader, out io.Writer) error {
	r, err := Decode(in)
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
	profile, err := OfflineProfile(r.Style)
	if err != nil {
		return err
	}
	return json.NewEncoder(out).Encode(struct {
		Digest     string   `json:"recipe_sha256"`
		Order      []string `json:"build_order"`
		Target     string   `json:"target"`
		Profile    Profile  `json:"profile"`
		Authorized bool     `json:"execution_authorized"`
	}{Digest: digest, Order: order, Target: r.Target, Profile: profile})
}
