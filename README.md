# The Hacker Dispatch

Your internal hub for external news, advisories, and key publications.

## Features

- **AI curation.** An LLM reads RSS/Atom feeds, discards noise, merges duplicates, scores each story, and writes the post, with no human approval.
- **Paced publishing.** A daily cap, spread across the day, best stories first. Critical stories go out right away.
- **Discussion.** Threaded comments, ranked by votes. People you allow can post stories too.
- **Fresh by design.** Every post, thread, and vote is deleted after a configurable time.
- **Slack alerts** per section, with updates as thread replies.
- **Webhooks:** signed POSTs for the events you choose, from new stories to sign-ins and admin changes.
- **Any LLM provider:** Anthropic, OpenAI, or any OpenAI-compatible API (Gemini included), with fallbacks.
- **Sign-in** with SSO through OpenID Connect (tested with Keycloak) or local accounts, optionally limited to company email domains. The board can be public to read.
- **White-label:** display name and colors, light and dark themes.
- **Simple to run:** one Go binary and one PostgreSQL database. No queue, no cache, no extra services.

## Quick start

Requirements: `make` and Docker. With Podman, run `make up CONTAINER_TOOL=podman` and use `podman` in the commands below.

```sh
make up    # PostgreSQL + the app at http://localhost:8080
```

In another terminal, read the master password and sign in as `admin`:

```sh
docker compose exec app /thehackerdispatch master-password
```

Then follow [Getting started](docs/getting-started.md) to choose who can sign in, add sources, and connect an LLM provider.

## Deploy with Helm

A ready-to-use [Helm chart](charts/thehackerdispatch) is published with every release since 0.3.0. It needs Kubernetes 1.30+ and reads every credential from Secrets you manage. It connects to your PostgreSQL 16+, managed or run by an operator, or runs one in the same namespace. With `DATABASE_URL` and `SECRETS_KEY` in one Secret:

```sh
helm install thehackerdispatch oci://ghcr.io/maclovin/charts/thehackerdispatch \
  --version <version> --namespace thehackerdispatch \
  --set baseUrl=https://news.example.com \
  --set existingSecret=thehackerdispatch-secrets
```

See [Deployment](docs/deployment.md#kubernetes) for the full steps, the database options, and external secret managers.

## Documentation

- [Getting started](docs/getting-started.md): first-time setup in the admin panel
- [Configuration](docs/configuration.md): environment variables and SSO
- [Deployment](docs/deployment.md): Kubernetes, secrets, operations
- [Development](docs/development.md): running locally, tests, code, releases
- [Architecture](docs/architecture.md): how it works, webhooks, security

## License

[BSD 2-Clause](LICENSE)
