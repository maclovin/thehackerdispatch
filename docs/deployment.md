# Deployment

You need PostgreSQL 16+ and Kubernetes 1.30+. The container image and the Helm chart are published to GHCR under the same version. The chart is available since [0.3.0](https://github.com/maclovin/thehackerdispatch/releases).

## Kubernetes

1. Create the Secret, or let an [external secret manager](#external-secret-managers) create it:

   ```sh
   kubectl create namespace thehackerdispatch
   kubectl -n thehackerdispatch create secret generic thehackerdispatch-secrets \
     --from-literal=DATABASE_URL='postgres://user:password@host:5432/thehackerdispatch?sslmode=require' \
     --from-literal=SECRETS_KEY="$(openssl rand -base64 32)"
   ```

   Keep a copy of [`SECRETS_KEY`](configuration.md#secrets_key). Slack and SSO need more keys: see [Configuration](configuration.md).

2. Write a `values.yaml` (all options are in the chart's [`values.yaml`](../charts/thehackerdispatch/values.yaml)):

   ```yaml
   baseUrl: https://news.example.com
   existingSecret: thehackerdispatch-secrets
   ingress:
     enabled: true
     className: nginx
     tlsSecretName: thehackerdispatch-tls
   ```

3. Install, replacing `<version>` with a release (without the `v`):

   ```sh
   helm install thehackerdispatch oci://ghcr.io/maclovin/charts/thehackerdispatch \
     --version <version> --namespace thehackerdispatch -f values.yaml
   ```

Then continue with [Getting started](getting-started.md).

To upgrade, run the same command with `helm upgrade` and the new version. Migrations run at startup, and `helm rollback` doesn't undo them.

## External secret managers

Any tool that writes a Kubernetes Secret works, such as [External Secrets Operator](https://external-secrets.io) with OpenBao or Vault:

```yaml
apiVersion: external-secrets.io/v1
kind: ExternalSecret
metadata:
  name: thehackerdispatch-secrets
  namespace: thehackerdispatch
spec:
  refreshInterval: 1h
  secretStoreRef:
    kind: ClusterSecretStore
    name: openbao
  target:
    name: thehackerdispatch-secrets
  dataFrom:
    - extract:
        key: thehackerdispatch
```

The app only reads the Secret when it starts. To restart it automatically after a change, install [Reloader](https://github.com/stakater/Reloader) and set `reloader.enabled: true`. The old pod keeps serving until the new one is ready, so a resync causes no downtime, even if a bad value keeps the new pod from starting. Don't rotate [`SECRETS_KEY`](configuration.md#secrets_key).

## Operations

- **Health:** `/healthz` (the process is up) and `/readyz` (the database is reachable).
- **Logs:** JSON to stdout.
- **Backups:** expired content stays in database backups until they are deleted, so keep their retention short.

## Lost master password

If there is another admin, they can reset it in **users**. Otherwise, delete the master account in the database:

```sql
DELETE FROM users WHERE is_master;
```

With Docker Compose, run it with `docker compose exec db psql -U thehacker -d thehackerdispatch -c 'DELETE FROM users WHERE is_master'`.

Then restart the app, which creates the account again, and read the new password as in [Getting started](getting-started.md):

```sh
kubectl -n thehackerdispatch rollout restart deployment/thehackerdispatch    # Kubernetes
docker compose restart app                                               # Docker Compose
```
