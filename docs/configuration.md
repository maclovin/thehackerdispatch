# Configuration

Connections and secrets come from environment variables, read at startup. Everything else is set in the admin panel.

| Variable | Required | Helm chart | Description |
|---|---|---|---|
| `DATABASE_URL` | yes | Secret | PostgreSQL connection URL |
| `BASE_URL` | yes | `baseUrl` | Public URL, e.g. `https://news.example.com` |
| `SECRETS_KEY` | yes | Secret | Encrypts the LLM API keys. Generate it with `openssl rand -base64 32` |
| `SLACK_BOT_TOKEN` | no | Secret | Slack bot token with the `chat:write` scope, for alerts |
| `OIDC_ISSUER_URL` | no | `oidc.issuerUrl` | Identity provider's issuer URL (with Keycloak, the realm URL) |
| `OIDC_CLIENT_ID` | no | `oidc.clientId` | OIDC client ID |
| `OIDC_CLIENT_SECRET` | no | Secret | OIDC client secret |
| `LOG_LEVEL` | no | `logLevel` | `debug`, `info` (default), `warn`, or `error` |
| `HTTP_ADDR` | no | | Listen address (default `:8080`) |
| `MASTER_PASSWORD_FILE` | no | | Default `/tmp/thehackerdispatch/master-password` |

## `SECRETS_KEY`

Keep a copy and don't change it. With a different key, the saved LLM API keys can't be decrypted: curation and writing fail until they are entered again in the panel.

## SSO

Any OpenID Connect provider should work; it is tested with Keycloak. Set the three `OIDC_*` variables together, or none to use only local accounts.

- The client must be confidential, with the redirect URI `<BASE_URL>/auth/callback`.
- Users need a verified email (`email_verified: true`) in a domain allowed in **admin panel → settings**.
- Accounts are created on the first login. Each account uses either SSO or a local password, never both.
