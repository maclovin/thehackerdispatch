# Deployment

You need PostgreSQL 16+ and Kubernetes 1.30+. The container image and the Helm chart are published to GHCR under the same version. See the [releases](https://github.com/maclovin/thehackerdispatch/releases).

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

To apply changes automatically, install [Reloader](https://github.com/stakater/Reloader) and set `reloader.enabled: true`. The old pod keeps serving until the new one is ready, so a resync causes no downtime, even if a bad value keeps the new pod from starting.

## Operations

- **Health:** `/healthz` (the process is up) and `/readyz` (the database is reachable).
- **Logs:** JSON to stdout.
- **Backups:** expired content stays in database backups until they are deleted, so keep their retention short.

## Lost master password

The password file is deleted on the first login and lost when the pod or container is recreated. To get a new password, delete the master account in the database:

```sql
DELETE FROM users WHERE is_master;
```

Then restart the app and read the new password, as in [Getting started](getting-started.md):

```sh
kubectl -n thehackerdispatch rollout restart deploy/thehackerdispatch    # Kubernetes
docker compose restart app                                               # Docker Compose
```
