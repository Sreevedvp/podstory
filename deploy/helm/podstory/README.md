# PodStory Helm chart

```bash
helm install podstory oci://ghcr.io/sreevedvp/charts/podstory \
  --namespace podstory --create-namespace --values my-values.yaml
```

```yaml
# my-values.yaml
publicURL: https://logs.example.com
namespaces: [payments, orders]       # these have to exist
admins: ["<your subject ID at the login provider>"]
oidc:
  issuer: https://login.example.com
  clientID: podstory
  existingSecret: podstory-login     # key: client-secret
ingress:
  enabled: true
  className: nginx
  tlsSecret: logs-example-com
```

Register `https://logs.example.com/auth/callback` as a redirect address at the login
provider. The server and the browser must reach the provider at the same address.

The chart creates a read-only Role in each listed namespace: pods, events and pod
logs. It cannot read Secrets.

All settings are explained in [`values.yaml`](values.yaml).

## Database

The chart brings a single PostgreSQL that uses the default storage class. For your
own database, put its URL in a Secret with the key `url` and set
`database.existingSecret`.

If PostgreSQL reports `Permission denied` on its volume, as on minikube with several
nodes, set `postgres.fixPermissions=true`.

`helm uninstall` keeps the volume and the password of the bundled database. To
delete them as well:

```bash
kubectl delete -n podstory pvc,secret -l app.kubernetes.io/instance=podstory
```
