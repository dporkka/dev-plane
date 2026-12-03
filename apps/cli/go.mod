module github.com/ai-dev-control-plane/cli

go 1.26.0

require github.com/ai-dev-control-plane/readiness v0.0.0

replace github.com/ai-dev-control-plane/readiness => ../../packages/readiness

require (
	github.com/ai-dev-control-plane/repo-manifest v0.0.0
	github.com/ai-dev-control-plane/verification v0.0.0
)

replace github.com/ai-dev-control-plane/repo-manifest => ../../packages/repo-manifest

replace github.com/ai-dev-control-plane/verification => ../../packages/verification
