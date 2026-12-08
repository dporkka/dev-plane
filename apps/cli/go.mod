module github.com/ai-dev-control-plane/cli

go 1.25.11

require (
	github.com/ai-dev-control-plane/events v0.0.0
	github.com/ai-dev-control-plane/readiness v0.0.0
	github.com/ai-dev-control-plane/workspaces v0.0.0
)

require (
	github.com/klauspost/compress v1.18.6 // indirect
	github.com/nats-io/nats.go v1.52.0 // indirect
	github.com/nats-io/nkeys v0.4.16 // indirect
	github.com/nats-io/nuid v1.0.1 // indirect
	golang.org/x/crypto v0.53.0 // indirect
	golang.org/x/sys v0.46.0 // indirect
)

replace (
	github.com/ai-dev-control-plane/events => ../../packages/events
	github.com/ai-dev-control-plane/readiness => ../../packages/readiness
	github.com/ai-dev-control-plane/workspaces => ../../packages/workspaces
)
