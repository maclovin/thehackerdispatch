# Development

## Run locally

With Docker or Podman (`CONTAINER_TOOL=podman`):

```sh
make up      # PostgreSQL + the app at http://localhost:8080
make down    # remove the containers, keep the data
```

With Go 1.27, quicker when changing code:

```sh
make db      # PostgreSQL only
make run     # the app at http://localhost:8080
go run ./cmd/thehackerdispatch master-password    # in another terminal
```

Both use the same database and port, so run one at a time. Only the one that created the master account has its password file; if it's gone, see [Lost master password](deployment.md#lost-master-password).

## Test

```sh
make db      # the database tests need it
make test
make lint
```

CI runs the same tests on every pull request, and checks the image build and the Helm chart.

## Code

- `cmd/` only wires things together. The code is in `internal/`, one package per concept, with no `utils` or `common` packages.
- Dependencies are passed through constructors: no globals, no `init()` side effects, no frameworks. Interfaces are small and defined where they are used.
- HTTP uses `net/http`. The database uses `pgx` with plain SQL, and each package owns its queries. Migrations are in `internal/store/migrations/`.
- Errors are wrapped with `%w`, and logs use `slog`.
- Tests use the standard `testing` package and are table-driven where it helps. Database tests use a real PostgreSQL.

## Releases

Only a new tag `vX.Y.Z` on `main` publishes a release. `release.yml` runs the tests, pushes the image and the Helm chart to GHCR, and creates the GitHub release. A tag with a suffix, such as `v1.2.3-rc.1`, creates a pre-release.

An image version that is already published is never overwritten. If a release fails, fix the problem and create a new tag.

GHCR creates new packages as private. After the first release, make both the image and the chart public in their package settings.
