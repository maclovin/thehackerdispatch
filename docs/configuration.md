# Configuration

Connections and secrets come from environment variables, read at startup. Everything else is set in the admin panel.

| Variable | Required | Helm chart | Description |
|---|---|---|---|
| `DATABASE_URL` | yes | [`database` or `postgresql`](deployment.md#database) | PostgreSQL connection URL |
| `BASE_URL` | yes | `baseUrl` | Public URL, e.g. `https://news.example.com` |
| `SECRETS_KEY` | yes | Secret | Encrypts the LLM API keys, the webhook secrets and the temporary SSO sign-in cookie. Generate it with `openssl rand -base64 32` |
| `SLACK_BOT_TOKEN` | no | Secret | Slack bot token with the `chat:write` scope, for alerts |
| `OIDC_ISSUER_URL` | no | `oidc.issuerUrl` | Identity provider's issuer URL (with Keycloak, the realm URL) |
| `OIDC_CLIENT_ID` | no | `oidc.clientId` | OIDC client ID |
| `OIDC_CLIENT_SECRET` | no | Secret | OIDC client secret |
| `LOG_LEVEL` | no | `logLevel` | `debug`, `info` (default), `warn`, or `error` |
| `WEBHOOKS_ALLOW_PRIVATE` | no | `webhooks.allowPrivate` | `true` lets webhooks reach internal addresses and plain `http://` URLs. Default `false` |
| `HTTP_ADDR` | no | leave unset | Listen address (default `:8080`) |
| `MASTER_PASSWORD_FILE` | no | leave unset | Where the first master password is saved (default `/tmp/thehackerdispatch/master-password`) |

## `SECRETS_KEY`

Keep a copy and don't change it. With a different key, the app can't read the saved LLM API keys: new items are discarded after 3 attempts, and posts use the feed's own text. To fix it, restore the old key. If you lost it, delete the providers in **llm**, add them and their models again, and choose the models for each stage. Webhook deliveries fail too, until you rotate each webhook's secret.

## SSO

Any OpenID Connect provider should work; it is tested with Keycloak. Set the three `OIDC_*` variables together, or none to use only local accounts.

- The client must be confidential, with the redirect URI `<BASE_URL>/sign-in/callback`.
- Users need a verified email (`email_verified: true`). If **settings**, in the admin panel, limits sign-in to company email domains, the email must be in one of them.
- With the domain limit on, accounts are created on the first sign-in. With it off, SSO only signs in accounts an admin created in **users**.
- Each account uses either SSO or a local password. An admin can switch it in **users**.
