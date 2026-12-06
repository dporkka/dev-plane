module github.com/ai-dev-control-plane/cli

go 1.25.11

require (
	github.com/ai-dev-control-plane/readiness v0.0.0
	github.com/ai-dev-control-plane/repoprotocol v0.0.0
	github.com/ai-dev-control-plane/runtimes v0.0.0
	github.com/ai-dev-control-plane/verifier v0.0.0
)

require (
	github.com/ai-dev-control-plane/execution v0.0.0
	github.com/pelletier/go-toml/v2 v2.2.4
	gopkg.in/yaml.v3 v3.0.1 // indirect
)

replace (
	github.com/ai-dev-control-plane/readiness => ../../packages/readiness
	github.com/ai-dev-control-plane/repoprotocol => ../../packages/repoprotocol
	github.com/ai-dev-control-plane/runtimes => ../../packages/runtimes
	github.com/ai-dev-control-plane/verifier => ../../packages/verifier
)

replace github.com/ai-dev-control-plane/execution => ../../packages/execution

replace github.com/ai-dev-control-plane/securityscan => ../../packages/securityscan
