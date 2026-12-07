// Worker service for the AI Dev Control Plane.
//
// The worker connects to NATS JetStream and processes events for task lifecycle
// management, agent run execution, reviews, approvals, and PR creation.
module github.com/ai-dev-control-plane/worker

go 1.26.0

require (
	github.com/ai-dev-control-plane/api v0.0.0
	github.com/ai-dev-control-plane/crypto v0.0.0
	github.com/ai-dev-control-plane/db v0.0.0
	github.com/ai-dev-control-plane/events v0.0.0
	github.com/ai-dev-control-plane/gateway v0.0.0
	github.com/ai-dev-control-plane/models v0.0.0
	github.com/ai-dev-control-plane/policies v0.0.0
	github.com/ai-dev-control-plane/prfactory v0.0.0
	github.com/ai-dev-control-plane/readiness v0.0.0
	github.com/ai-dev-control-plane/reviewer v0.0.0
	github.com/ai-dev-control-plane/runtimes v0.0.0
	github.com/ai-dev-control-plane/scheduler v0.0.0
	github.com/google/uuid v1.6.0
	github.com/mattn/go-sqlite3 v1.14.47
	github.com/nats-io/nats.go v1.52.0
)

require (
	github.com/ai-dev-control-plane/agent-runtime v0.0.0 // indirect
	github.com/ai-dev-control-plane/execution v0.0.0 // indirect
	github.com/ai-dev-control-plane/repoprotocol v0.0.0 // indirect
	github.com/cespare/xxhash/v2 v2.3.0 // indirect
	github.com/go-logr/logr v1.4.4 // indirect
	github.com/go-logr/stdr v1.2.2 // indirect
	go.opentelemetry.io/auto/sdk v1.2.1 // indirect
	go.opentelemetry.io/otel/metric v1.46.0 // indirect
	gopkg.in/yaml.v3 v3.0.1 // indirect
)

require (
	github.com/ai-dev-control-plane/securityscan v0.0.0 // indirect
	github.com/klauspost/compress v1.18.7 // indirect
	github.com/lib/pq v1.12.3
	github.com/mfridman/interpolate v0.0.2 // indirect
	github.com/nats-io/nkeys v0.4.16 // indirect
	github.com/nats-io/nuid v1.0.1 // indirect
	github.com/pressly/goose/v3 v3.27.1 // indirect
	github.com/sethvargo/go-retry v0.3.0 // indirect
	go.opentelemetry.io/otel v1.46.0
	go.opentelemetry.io/otel/exporters/stdout/stdouttrace v1.44.0
	go.opentelemetry.io/otel/sdk v1.46.0
	go.opentelemetry.io/otel/trace v1.46.0
	go.uber.org/multierr v1.11.0 // indirect
	golang.org/x/crypto v0.57.0 // indirect
	golang.org/x/oauth2 v0.36.0 // indirect
	golang.org/x/sync v0.21.0 // indirect
	golang.org/x/sys v0.48.0 // indirect
)

replace (
	github.com/ai-dev-control-plane/api => ../../apps/api
	github.com/ai-dev-control-plane/crypto => ../../packages/crypto
	github.com/ai-dev-control-plane/db => ../../packages/db
	github.com/ai-dev-control-plane/events => ../../packages/events
	github.com/ai-dev-control-plane/gateway => ../../packages/gateway
	github.com/ai-dev-control-plane/models => ../../packages/models
	github.com/ai-dev-control-plane/policies => ../../packages/policies
	github.com/ai-dev-control-plane/prfactory => ../../packages/prfactory
	github.com/ai-dev-control-plane/readiness => ../../packages/readiness
	github.com/ai-dev-control-plane/reviewer => ../../packages/reviewer
	github.com/ai-dev-control-plane/runtimes => ../../packages/runtimes
	github.com/ai-dev-control-plane/scheduler => ../../packages/scheduler
	github.com/ai-dev-control-plane/securityscan => ../../packages/securityscan
)

replace github.com/ai-dev-control-plane/agent-runtime => ../../packages/agent-runtime

replace github.com/ai-dev-control-plane/execution => ../../packages/execution

replace github.com/ai-dev-control-plane/repoprotocol => ../../packages/repoprotocol
