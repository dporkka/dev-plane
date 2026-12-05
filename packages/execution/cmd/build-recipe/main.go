// Command build-recipe emits an advisory deterministic plan; it never executes.
package main

import (
	"fmt"
	"os"

	"github.com/ai-dev-control-plane/execution/buildrecipe"
)

func main() {
	if err := buildrecipe.WritePlan(os.Stdin, os.Stdout); err != nil {
		fail(err)
	}
}
func fail(err error) { fmt.Fprintln(os.Stderr, err); os.Exit(1) }
