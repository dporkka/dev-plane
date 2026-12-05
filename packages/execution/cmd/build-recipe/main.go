// Command build-recipe emits an advisory deterministic plan; it never executes.
package main

import (
	"encoding/json"
	"fmt"
	"github.com/ai-dev-control-plane/execution/buildrecipe"
	"os"
)

func main() {
	r, err := buildrecipe.Decode(os.Stdin)
	if err != nil {
		fail(err)
	}
	order, err := r.Order()
	if err != nil {
		fail(err)
	}
	digest, err := r.Digest()
	if err != nil {
		fail(err)
	}
	profile, err := buildrecipe.OfflineProfile(r.Style)
	if err != nil {
		fail(err)
	}
	result := struct {
		Digest     string              `json:"recipe_sha256"`
		Order      []string            `json:"build_order"`
		Target     string              `json:"target"`
		Profile    buildrecipe.Profile `json:"profile"`
		Authorized bool                `json:"execution_authorized"`
	}{Digest: digest, Order: order, Target: r.Target, Profile: profile}
	if err := json.NewEncoder(os.Stdout).Encode(result); err != nil {
		fail(err)
	}
}
func fail(err error) { fmt.Fprintln(os.Stderr, err); os.Exit(1) }
