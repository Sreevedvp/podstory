# PodStory

Share Kubernetes logs without sharing the cluster.

Give someone the logs of one namespace for two hours instead of kubectl access.
PodStory tells them why a pod died, with the evidence, and records who opened what.

![Why a container was killed](docs/screenshots/07-story-out-of-memory.png)

- **Temporary access.** A grant covers one namespace and can end by itself. Open
  logs close with it.
- **Crash story.** One screen shows the cause, how certain it is, the exit code, the
  last lines and the events.
- **Audit.** Every opened log is recorded before the first line is sent.
- **Live logs.** Several pods in one view, search, colors and JSON, at thousands of
  lines a second.
- **Reusable.** An Angular component and a Go module, with the app built on both.

Tools such as Headlamp and Kubetail show logs well to people who have cluster
access. PodStory is for the people who should not need it.

## Install

```bash
helm install podstory oci://ghcr.io/sreevedvp/charts/podstory \
  --namespace podstory --create-namespace --values my-values.yaml
```

The [chart's README](deploy/helm/podstory/README.md) has an example of
`my-values.yaml`. You need an OpenID Connect provider for the login. PostgreSQL is
included. The image is built for amd64 and arm64, and the same tests run on kind, K3s
and minikube.

The npm packages and the tagged Go modules are still to come.

![Two pods merged into one log](docs/screenshots/04-many-pods-together-dark.png)

## Who may do what

Access belongs to one namespace and to a time range: two hours, one day from 9:00 to
17:00, or the same hours on several days. Outside the range nothing opens.

![An owner gives access that ends](docs/screenshots/06-access-owner-light.png)

| | Viewer | Owner | Admin |
| --- | --- | --- | --- |
| Read logs | Granted namespaces | Owned namespaces | Only with a grant |
| Give and remove viewer access | No | Owned namespaces | Any namespace |
| Make someone an owner | No | No | Yes |
| Read the audit list | No | Owned namespaces | All |

- No grant means no access, and so does a database error.
- An owner cannot give access that lasts longer than their own.
- Open logs close when a time range ends, and within 30 seconds after it is removed.
- A log opens only after its audit record has been written.
- People can be given access once they have signed in for the first time.
- Removing an owner does not remove the access that this owner gave to others.

## Why did it crash?

The screen separates what Kubernetes confirmed from what PodStory suspects.

| Evidence | Answer | Certainty |
| --- | --- | --- |
| `OOMKilled` | Killed for running out of memory | Confirmed |
| `ErrImagePull`, `ImagePullBackOff` | The image could not be pulled | Confirmed |
| `CreateContainerConfigError` | Configuration is missing or invalid | Confirmed |
| `StartError`, `RunContainerError` | The command could not run | Confirmed |
| `FailedScheduling` | No node could take the pod | Confirmed |
| Evicted pod | The node removed the pod | Confirmed |
| Failed liveness or startup check, then a restart | The health check caused the restart | Likely |
| Non-zero exit code | The app exited with this code | Exit confirmed, cause unknown |
| Exit code 137 without `OOMKilled` | The process was force-stopped | Cause unknown |

`CrashLoopBackOff` is never the answer, because it only says that a container keeps
failing. Kubernetes keeps logs only of the current and the previous run, and events
often for about an hour. The screen says when something is gone.

Common tokens and passwords are masked in logs, events and messages. This is best
effort and will miss some. Access control is the real protection.

## Login

PodStory works with any OpenID Connect provider, such as Dex, Keycloak or Entra ID.
The local setup uses Dex. Issuer and subject identify a person, so switching the
provider creates new users, and they need new grants.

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
| Angular library | [`web/projects/angular`](web/projects/angular) | `ps-log-viewer` and `ps-crash-story` |
| Helm chart | [`deploy/helm/podstory`](deploy/helm/podstory) | Installs the image and PostgreSQL |
| App | [`web/projects/app`](web/projects/app) | The dashboard |

## Run it locally

You need Docker, Go 1.27, Node 24, kubectl, kind and Chrome.

```bash
cd web && npm ci && npm run build && cd ..
KEEP=1 deploy/local/test.sh kind
```

This creates a three-node cluster with invented apps, starts Dex and
PostgreSQL, runs the browser tests and
leaves the cluster running. Use `MODE=helm` to
build the image and test the chart instead. To open the dashboard yourself:

```bash
export KUBECONFIG=$PWD/deploy/local/kubeconfig-kind
source deploy/local/env.sh
PODSTORY_KUBE_CONTEXT=kind-podstory ./bin/podstory
```

Then visit http://localhost:8080 and sign in as `alice@example.com` (viewer) or
`adam@example.com` (admin) with the password `podstory-local`. `olivia` and `bob`
exist, too. The Go tests that need a database run if
`PODSTORY_TEST_DATABASE_URL` is set to the address in `deploy/local/env.sh`.

## Limits

PodStory is a live viewer. It never stores log content, and a deleted pod takes
its logs with it. For history, use something like Loki.
