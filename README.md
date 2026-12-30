# PodStory

Read live Kubernetes logs for the namespaces you have been given, without kubectl
access.

![Live logs from a pod](docs/screenshots/04-live-logs-light.png)

Tick several pods to read them in one log, in order of time, or side by side.

![Two pods merged into one log](docs/screenshots/04-many-pods-together-dark.png)

PodStory is a set of reusable packages with a finished app on top.

> **Work in progress.** Login, grants and the crash story are still being built.
> Until login exists, the server only listens on localhost.

| Part | Where | What it is |
| --- | --- | --- |
| Protocol | [`protocol/`](protocol) | The stream contract, with examples that both test suites read |
| Go core | [`go/core`](go/core) | Access checks, streaming and limits, with no Kubernetes or HTTP code |
| Go adapters | [`go/adapters`](go/adapters) | Kubernetes, REST and WebSocket |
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

This creates a three-node cluster with invented apps, runs the browser tests and
leaves the cluster running. To open the dashboard yourself:

```bash
export KUBECONFIG=$PWD/deploy/local/kubeconfig-kind
PODSTORY_NAMESPACES=payments,orders PODSTORY_KUBE_CONTEXT=kind-podstory \
  PODSTORY_WEB_DIR=web/dist/app/browser ./bin/podstory
```

Then visit http://127.0.0.1:8080.

## Limits

PodStory is a live viewer. It never stores log content, and a deleted pod takes
its logs with it. For history, use something like Loki.
