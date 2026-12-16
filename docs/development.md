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

### Without Docker

You need Go 1.27 and PostgreSQL 16+. Create the database the other commands expect:

```sql
CREATE USER thehacker WITH PASSWORD 'dispatch';
CREATE DATABASE thehackerdispatch OWNER thehacker;
```

Then set the variables and start the app. It applies the migrations on startup. The `SECRETS_KEY` below is for development only.

Linux and macOS:

```sh
export DATABASE_URL='postgres://thehacker:dispatch@localhost:5432/thehackerdispatch?sslmode=disable'
export BASE_URL=http://localhost:8080
export SECRETS_KEY=ZGV2LW9ubHkta2V5LWRvLW5vdC11c2UtaW4tcHJvZCE=
export MASTER_PASSWORD_FILE="$HOME/.thehackerdispatch/master-password"
export LOG_LEVEL=debug
go run ./cmd/thehackerdispatch
```

Windows (PowerShell):

```powershell
$env:DATABASE_URL = 'postgres://thehacker:dispatch@localhost:5432/thehackerdispatch?sslmode=disable'
$env:BASE_URL = 'http://localhost:8080'
$env:SECRETS_KEY = 'ZGV2LW9ubHkta2V5LWRvLW5vdC11c2UtaW4tcHJvZCE='
$env:MASTER_PASSWORD_FILE = "$env:LOCALAPPDATA\thehackerdispatch\master-password"
$env:LOG_LEVEL = 'debug'
go run ./cmd/thehackerdispatch
```

To read the master password, set the same `MASTER_PASSWORD_FILE` in another terminal and run `go run ./cmd/thehackerdispatch master-password`. The other variables are in [Configuration](configuration.md).

## Test

```sh
make db      # the database tests need it
make test
make lint
```

Without Docker or `make`, point `TEST_DATABASE_URL` at the database above and run `go test ./...`. Without it, the database tests are skipped.

CI runs the same tests on every pull request, and checks the image build and the Helm chart. `govulncheck` checks the Go dependencies for known vulnerabilities on every pull request and on `main`.

## Code

- `cmd/` only wires things together. The code is in `internal/`, one package per concept, with no `utils` or `common` packages.
- Dependencies are passed through constructors, with no `init()` functions or frameworks. Interfaces are small and defined where they are used.
- HTTP uses `net/http`. The database uses `pgx` with plain SQL, and each package owns its queries. Migrations are in `internal/store/migrations/`.
- Errors are wrapped with `%w`, and logs use `slog`.
- Tests use the standard `testing` package and are table-driven where it helps. Database tests use a real PostgreSQL.

## Releases

To release, create a new tag `vX.Y.Z` on `main` (the workflow doesn't check the branch). Nothing else publishes. `release.yml` runs the tests, pushes the image and the Helm chart to GHCR, and creates the GitHub release. A tag with a suffix, such as `v1.2.3-rc.1`, creates a pre-release.

An image version that is already published is never overwritten. If a release fails, fix the problem and create a new tag.
