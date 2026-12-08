# Worker container qualification

The worker image consumes the complete Go workspace and requires the pinned
Go builder. Use a clean, tracked-only context. In an admitted isolated build
lane, from the repository root:

```sh
sha=$(git rev-parse HEAD)
context=$(mktemp -d)
git archive "$sha" -- go.work apps packages infra/networking infra/docker/worker.Dockerfile | tar -x -C "$context"
podman build -f "$context/infra/docker/worker.Dockerfile" -t localhost/dev-plane-worker:"$sha" "$context"
```

Do not use a working directory containing local environment files, private
provider material, node_modules, generated artifacts or credentials. The
context above includes only tracked paths from the selected immutable commit.
The build uses CGO for SQLite and the runtime must be qualified with a
disposable database and NATS fixture before release. A script-level test
does not establish native image runtime acceptance. Use an isolated storage
root, record exact image digests, and enforce the host's admission floors.
