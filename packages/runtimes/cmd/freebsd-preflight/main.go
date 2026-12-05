// Command freebsd-preflight reports advisory host prerequisites without mutation.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"time"

	"github.com/ai-dev-control-plane/runtimes/freebsd"
)

func main() {
	workspace := flag.String("workspace", "", "ZFS pool/factory/workspaces dataset")
	snapshot := flag.String("snapshot", "", "explicit sibling template dataset@snapshot")
	flag.Parse()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	facts, err := freebsd.Probe(ctx, *workspace, *snapshot)
	if err == nil {
		err = facts.Validate()
	}
	result := struct {
		Status              string        `json:"status"`
		Facts               freebsd.Facts `json:"facts"`
		ExecutionAuthorized bool          `json:"execution_authorized"`
		Error               string        `json:"error,omitempty"`
	}{Status: "prerequisites_met", Facts: facts}
	if err != nil {
		result.Status = "blocked"
		result.Error = err.Error()
	}
	if e := json.NewEncoder(os.Stdout).Encode(result); e != nil {
		fmt.Fprintln(os.Stderr, e)
		os.Exit(1)
	}
	if err != nil {
		os.Exit(1)
	}
}
