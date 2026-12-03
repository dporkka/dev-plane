module github.com/ai-dev-control-plane/verifier

go 1.26.0

require (
	github.com/ai-dev-control-plane/db v0.0.0
	github.com/ai-dev-control-plane/repoprotocol v0.0.0
	github.com/ai-dev-control-plane/runtimes v0.0.0
	github.com/ai-dev-control-plane/verification v0.0.0
	golang.org/x/sys v0.46.0
)

require (
	github.com/ai-dev-control-plane/agent-runtime v0.0.0 // indirect
	github.com/ai-dev-control-plane/repo-manifest v0.0.0 // indirect
	github.com/lib/pq v1.12.3 // indirect
	github.com/mattn/go-sqlite3 v1.14.47 // indirect
	github.com/mfridman/interpolate v0.0.2 // indirect
	github.com/pressly/goose/v3 v3.27.1 // indirect
	github.com/sethvargo/go-retry v0.3.0 // indirect
	go.uber.org/multierr v1.11.0 // indirect
	golang.org/x/sync v0.21.0 // indirect
	gopkg.in/yaml.v3 v3.0.1 // indirect
)

replace (
	github.com/ai-dev-control-plane/db => ../db
	github.com/ai-dev-control-plane/repoprotocol => ../repoprotocol
	github.com/ai-dev-control-plane/runtimes => ../runtimes
)

replace github.com/ai-dev-control-plane/verification => ../verification

replace github.com/ai-dev-control-plane/repo-manifest => ../repo-manifest

replace github.com/ai-dev-control-plane/agent-runtime => ../agent-runtime
