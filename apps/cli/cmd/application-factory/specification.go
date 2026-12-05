package main

import (
	"github.com/ai-dev-control-plane/repoprotocol/factoryspec"
	"io"
)

func planSpecification(r io.Reader, pin string) (factoryspec.SpecPlan, error) {
	return factoryspec.PlanSpecification(r, pin)
}
