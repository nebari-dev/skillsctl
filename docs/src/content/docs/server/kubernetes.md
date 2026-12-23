---
title: "Kubernetes (Helm)"
---

SkillsCtl ships a Helm chart for deploying the registry server to Kubernetes.

## Prerequisites

- Kubernetes 1.24 or later
- Helm 3.10 or later
- A storage class backed by block or node-local storage. NFS-based classes such as EFS do not work, even with `ReadWriteOnce`

## Install

The server refuses to start without an authentication choice, so `values.yaml` must set one of:

- `oidc.issuerURL` and `oidc.clientID`, as in the [production example](#example-production-deployment-with-oidc)
- `nebariapp.enabled: true` on a [Nebari cluster](/server/nebari/)
- `server.devMode: true` for evaluation only, which disables authentication

Add the Helm repository and install:

```bash
helm repo add nebari https://nebari-dev.github.io/helm-repository/
helm repo update
helm install skillsctl nebari/skillsctl -f values.yaml
```

Alternatively, install directly from the OCI registry:

```bash
helm install skillsctl oci://quay.io/nebari/charts/skillsctl -f values.yaml
```

The default install creates:

- 1 replica
- A 1Gi `ReadWriteOnce` PVC named `skillsctl-data`
- No Ingress (you configure external access separately)

## Verify the deployment

```bash
kubectl get pods -l app.kubernetes.io/name=skillsctl
kubectl port-forward svc/skillsctl 8080:80 &
curl --retry 5 --retry-connrefused localhost:8080/healthz
kill %1
```

## Configuration values

Pass values with `--set` or a `values.yaml` file (`helm install skillsctl nebari/skillsctl -f values.yaml`).

### Image

| Value | Default | Description |
|-------|---------|-------------|
| `image.repository` | `ghcr.io/nebari-dev/skillsctl-backend` | Container image repository |
| `image.tag` | chart app version | Image tag |
| `image.pullPolicy` | `IfNotPresent` | Image pull policy |

### Replicas

| Value | Default | Description |
|-------|---------|-------------|
| `replicaCount` | `1` | Number of server replicas. Values above `1` need an [external database](#external-database). |

### Persistence

| Value | Default | Description |
|-------|---------|-------------|
| `persistence.enabled` | `true` | Create a PVC for the SQLite database |
| `persistence.storageClassName` | `""` (cluster default) | Storage class for the PVC |
| `persistence.accessMode` | `ReadWriteOnce` | PVC access mode |
| `persistence.size` | `1Gi` | PVC size |

The PVC is annotated with `helm.sh/resource-policy: keep`, so it survives `helm uninstall`. This protects your skill data from accidental deletion. To delete the PVC, remove it manually:

```bash
kubectl delete pvc skillsctl-data
```

### External database

| Value | Default | Description |
|-------|---------|-------------|
| `externalDatabase.existingSecret` | `""` | Existing Secret with a PostgreSQL connection string. Setting it switches the server from SQLite to PostgreSQL. |
| `externalDatabase.urlKey` | `url` | Key in the Secret that holds the connection string |
| `externalDatabase.schema` | `""` (usually `public`) | Schema that holds all tables |
| `externalDatabase.tablePrefix` | `""` | Prefix for table and index names, such as `skillsctl_` |

The chart does not create a PVC when it uses an external database. See [High availability](#high-availability) for an example, and the [PostgreSQL settings](/server/configuration/#postgresql) for schema, prefix and permission details.

### OIDC

| Value | Default | Description |
|-------|---------|-------------|
| `oidc.issuerURL` | `""` | OIDC issuer URL. If empty, set `server.devMode: true` or use the NebariApp integration. |
| `oidc.clientID` | `""` | OIDC client ID |
| `oidc.adminGroup` | `skillsctl-admins` | Group whose members can unpublish any skill. `""` for no admins. |
| `oidc.groupsClaim` | `groups` | JWT claim name containing group membership |

Set `oidc.issuerURL` and `oidc.clientID` to enable authentication. See [Configuration reference](/server/configuration/) for details on OIDC setup.

### Ingress

| Value | Default | Description |
|-------|---------|-------------|
| `ingress.enabled` | `false` | Create an Ingress resource |
| `ingress.className` | `""` | Ingress class name |
| `ingress.hosts` | `skillsctl.example.com` | List of hosts, each with `host` and `paths` |
| `ingress.tls` | `[]` | TLS configuration |

If you are running on a Nebari cluster, use the [NebariApp integration](/server/nebari/) instead of enabling Ingress.

### Security context

| Value | Default | Description |
|-------|---------|-------------|
| `podSecurityContext` | non-root, `runAsUser` and `fsGroup` `65534` | Pod security context |
| `securityContext` | read-only root filesystem, no capabilities, `RuntimeDefault` seccomp | Container security context |

Helm merges your values into these defaults, so setting `podSecurityContext: {}` changes nothing. To remove a key, set it to `null`. See [OpenShift](#openshift) for an example.

### Service account

| Value | Default | Description |
|-------|---------|-------------|
| `serviceAccount.automount` | `false` | Mount a Kubernetes API token in the pod. The server does not need one, but some injected sidecars do. |

### Resources

| Value | Default | Description |
|-------|---------|-------------|
| `resources` | 64Mi memory requested, 512Mi memory limit | Container resources |

Raise the memory limit if you raise the [upload limits](/server/configuration/#upload-limits) or expect many large publishes and downloads at once: about 30 parallel downloads of maximum-size skills need close to 512Mi. To run without a limit, set `resources.limits.memory` to `null`.

### Connections

| Value | Default | Description |
|-------|---------|-------------|
| `server.port` | `8080` | Port of the server |
| `server.maxConnections` | `512` | [Connections](/server/configuration/#connection-limit) that can be open at once in each pod. `0` removes the limit. |

Raise the memory limit too if you raise `server.maxConnections`. Remove `image.tag` from your values before you upgrade the chart, or set it to `0.3.2` or later. The health checks of this chart do not work with older images. The old pod stops before the new one is ready, so the registry would be down.

### Private CA

| Value | Default | Description |
|-------|---------|-------------|
| `caBundle.configMapName` | `""` | Existing ConfigMap with CA certificates to trust |
| `caBundle.secretName` | `""` | Existing Secret with CA certificates to trust. Set this or `configMapName`, not both. |
| `caBundle.key` | `ca.crt` | Key that holds the PEM certificates |

Use this when the certificate of your OIDC provider or database is signed by a private CA. The server trusts these certificates in addition to the public CAs in its image. It reads them at startup, so restart it after changing them:

```bash
kubectl rollout restart deployment/skillsctl
```

### NebariApp

| Value | Default | Description |
|-------|---------|-------------|
| `nebariapp.enabled` | `false` | Create a NebariApp resource |
| `nebariapp.hostname` | `""` | Hostname for the NebariApp |

See [Nebari integration](/server/nebari/) for details.

## Example: production deployment with OIDC

```yaml
# values-prod.yaml
replicaCount: 1

persistence:
  size: 5Gi

oidc:
  issuerURL: https://keycloak.example.com/realms/myrealm
  clientID: SkillsCtl
  adminGroup: platform-admins

ingress:
  enabled: true
  className: nginx
  hosts:
    - host: skills.example.com
      paths:
        - path: /
          pathType: Prefix
  tls:
    - secretName: skillsctl-tls
      hosts:
        - skills.example.com
```

```bash
kubectl create secret tls skillsctl-tls --cert=tls.crt --key=tls.key
helm install skillsctl nebari/skillsctl -f values-prod.yaml
```

## OpenShift

The default `restricted-v2` security context constraint assigns each namespace its own user ID range and rejects pods that ask for an ID outside it. Remove the chart's fixed IDs so that OpenShift assigns them. No custom security context constraint is needed.

```yaml
# values-openshift.yaml
podSecurityContext:
  runAsUser: null
  fsGroup: null

caBundle:
  configMapName: skillsctl-ca

oidc:
  issuerURL: https://keycloak.example.com/realms/myrealm
  clientID: skillsctl

ingress:
  enabled: true
  hosts:
    - host: skills.apps.example.com
      paths:
        - path: /
          pathType: Prefix
  tls:
    - secretName: skillsctl-tls
      hosts:
        - skills.apps.example.com
```

```bash
oc create configmap skillsctl-ca --from-file=ca.crt=internal-ca.pem
oc create secret tls skillsctl-tls --cert=tls.crt --key=tls.key
helm install skillsctl nebari/skillsctl -f values-openshift.yaml
```

OpenShift creates a Route from the Ingress, using the certificate in `skillsctl-tls`. It creates no Route while that secret is missing. Leave out `caBundle` if your OIDC provider uses a publicly trusted certificate.

## High availability

To run several replicas, use an external PostgreSQL database. Put the connection string in a Secret:

```bash
kubectl create secret generic skillsctl-db \
  --from-literal=url='postgres://skillsctl:password@postgres.example.com:5432/skillsctl?sslmode=verify-full'
```

```yaml
replicaCount: 2

externalDatabase:
  existingSecret: skillsctl-db
```

If a private CA signed the database certificate, add that CA to [`caBundle`](#private-ca). Upgrades replace the replicas gradually, so the registry stays available. After changing the Secret, restart the server with `kubectl rollout restart deployment/skillsctl`.

Switching an existing release to PostgreSQL starts with an empty registry. Skills are not copied, and the old PVC is kept.

### Single replica with SQLite

Without an external database, the server runs as a single replica. Its SQLite database uses WAL mode, which depends on shared memory between processes on one host and [does not work over a network filesystem](https://sqlite.org/wal.html#overview). Several pods sharing a `ReadWriteMany` volume risk lock errors and database corruption, for reads as well as writes, so the chart rejects `replicaCount` above 1.

Upgrades replace the pod without starting a second one alongside it, so expect a short interruption. The new pod can still start while the old one is shutting down. If your storage driver supports it, set `persistence.accessMode: ReadWriteOncePod` on a new install to rule that overlap out.

If a node fails, Kubernetes reschedules the pod once the volume can attach elsewhere. Back up the volume to protect against losing it.

If you followed earlier versions of this page and run several replicas on a `ReadWriteMany` volume:

1. Set `replicaCount: 1` and keep your existing `persistence` values. The volume claim is immutable, so changing its access mode or storage class makes `helm upgrade` fail.
2. Plan a move to block or node-local storage. That needs a new volume and a copy of the whole data directory, taken while the server is stopped. Copy `skillsctl.db-wal` and `skillsctl.db-shm` along with `skillsctl.db`: recent writes stay in the `-wal` file even after the server exits, and copying the database file alone loses them.

## Upgrading

```bash
helm repo update
helm upgrade skillsctl nebari/skillsctl -f values.yaml
```

Do not use `--reuse-values`. It leaves out values that a newer chart adds, and the chart stops with an error when it needs one that is missing. `--reset-then-reuse-values` (Helm 3.14 or later) works.

## Uninstalling

```bash
helm uninstall skillsctl
```

The PVC is retained due to `helm.sh/resource-policy: keep`. Delete it manually if you want to remove all data.

## Next steps

- [Nebari integration](/server/nebari/) - NebariApp CRD for Nebari clusters
- [Configuration reference](/server/configuration/) - all environment variables and OIDC setup
