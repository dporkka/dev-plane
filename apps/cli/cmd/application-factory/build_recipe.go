package main

import (
	"io"

	"github.com/ai-dev-control-plane/execution/buildrecipe"
)

func writeBuildRecipePlan(in io.Reader, out io.Writer) error {
	return buildrecipe.WritePlan(in, out)
}
