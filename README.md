# PodStory

Read live Kubernetes logs for the namespaces you have been given, without kubectl
access.

![Live logs from a pod](docs/screenshots/04-live-logs-light.png)

Tick several pods to read them in one log, in order of time, or side by side.

![Two pods merged into one log](docs/screenshots/04-many-pods-together-dark.png)

## Who may do what

Access belongs to one namespace and can end by itself, for example after two hours.

![An owner gives access that ends](docs/screenshots/06-access-owner-light.png)

| | Viewer | Owner | Admin |
| --- | --- | --- | --- |
| Read logs | Granted namespaces | Owned namespaces | Only with a grant |
| Give and remove viewer access | No | Owned namespaces | Any namespace |
| Make someone an owner | No | No | Yes |
| Read the audit list | No | Owned namespaces | All |

- No grant means no access, and so does a database error.
- An owner cannot give access that lasts longer than their own.
- Open logs close when a grant expires, and within 30 seconds after it is removed.
- A log opens only after its audit record has been written.
- People can be given access once they have signed in for the first time.
- Removing an owner does not remove the access that this owner gave to others.

## Parts

PodStory is a set of reusable packages with a finished app on top.

> **Work in progress.** The crash story and the Helm chart are still being built.

| Part | Where | What it is |
| --- | --- | --- |
| Protocol | [`protocol/`](protocol) | The stream contract, with examples that both test suites read |
| Go core | [`go/core`](go/core) | Access checks, streaming and limits, with no Kubernetes or HTTP code |
| Go adapters | [`go/adapters`](go/adapters) | Kubernetes, REST and WebSocket, OpenID Connect login, PostgreSQL |
| Server | [`go/cmd/podstory`](go/cmd/podstory) | The adapters put together |
| TypeScript core | [`web/projects/core`](web/projects/core) | Parsing, buffering, search and reconnecting, with no framework |
| Angular library | [`web/projects/angular`](web/projects/angular) | `ps-log-viewer` |
| App | [`web/projects/app`](web/projects/app) | The dashboard |

## Run it locally

You need Docker, Go 1.27, Node 24, kubectl, kind and Chrome.

```bash
cd web && npm ci && npm run build && cd ..
KEEP=1 deploy/local/test.sh kind
```

This creates a three-node cluster with invented apps, starts Keycloak and
PostgreSQL, runs the browser tests and
leaves the cluster running. To open the dashboard yourself:

```bash
export KUBECONFIG=$PWD/deploy/local/kubeconfig-kind
source deploy/local/env.sh
PODSTORY_KUBE_CONTEXT=kind-podstory ./bin/podstory
```

Then visit http://localhost:8080 and sign in as `alice`, `bob`, `olivia` or `adam`
with the password `podstory-local`. The Go tests that need a database run if
`PODSTORY_TEST_DATABASE_URL` is set to the address in `deploy/local/env.sh`.

## Limits

PodStory is a live viewer. It never stores log content, and a deleted pod takes
its logs with it. For history, use something like Loki.
