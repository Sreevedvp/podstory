#!/usr/bin/env bash
# Creates a local cluster, installs the sample apps and runs the browser tests.
#   deploy/local/test.sh kind|k3d|minikube
# Set KEEP=1 to leave the cluster running.
set -euo pipefail
cd "$(dirname "$0")/../.."

kind_of_cluster=${1:-kind}
# A file of its own, so that your normal kubectl context stays as it is.
export KUBECONFIG="$PWD/deploy/local/kubeconfig-$kind_of_cluster"

case $kind_of_cluster in
  kind)
    context=kind-podstory
    kind get clusters 2>/dev/null | grep -qx podstory ||
      kind create cluster --name podstory --config deploy/local/kind.yaml --wait 120s
    remove() { kind delete cluster --name podstory; } ;;
  k3d)
    context=k3d-podstory-k3s
    k3d cluster list podstory-k3s >/dev/null 2>&1 || k3d cluster create podstory-k3s --agents 2 --wait
    remove() { k3d cluster delete podstory-k3s; } ;;
  minikube)
    context=podstory-mini
    minikube status -p podstory-mini >/dev/null 2>&1 ||
      minikube start -p podstory-mini --driver=docker --nodes 3
    remove() { minikube delete -p podstory-mini; } ;;
  *) echo "use kind, k3d or minikube" >&2; exit 2 ;;
esac

server=
finish() {
  [ -z "$server" ] || kill "$server" 2>/dev/null || true
  [ -n "${KEEP:-}" ] || remove
}
trap finish EXIT

kubectl config use-context "$context" >/dev/null
kubectl wait --for=condition=Ready nodes --all --timeout=180s
kubectl apply -f deploy/local/samples/
kubectl rollout status -n payments deploy/api --timeout=240s
kubectl rollout status -n orders deploy/worker --timeout=240s
kubectl version | sed -n 's/^Server/Server/p'

docker compose -f deploy/local/compose.yaml up -d --wait
curl --silent --fail --output /dev/null --retry 60 --retry-all-errors --retry-delay 2 \
  http://localhost:8180/realms/podstory/.well-known/openid-configuration

(cd go/cmd/podstory && go build -o ../../../bin/podstory .)
port=${PORT:-8089}
source deploy/local/env.sh
# Tests start with an empty database and leave the one for daily work alone.
database() { docker compose -f deploy/local/compose.yaml exec -T postgres psql -qU podstory -c "$1"; }
database "DROP DATABASE IF EXISTS podstory_e2e WITH (FORCE)" 2>/dev/null
database "CREATE DATABASE podstory_e2e"
export PODSTORY_DATABASE_URL="${PODSTORY_DATABASE_URL}_e2e"
# The server uses its own restricted account, as it will inside the cluster.
PODSTORY_ADDRESS="127.0.0.1:$port" PODSTORY_PUBLIC_URL="http://localhost:$port" \
  PODSTORY_KUBE_CONTEXT="$context" PODSTORY_KUBE_AS=system:serviceaccount:podstory:podstory \
  PODSTORY_WEB_DIR=web/dist/app/browser ./bin/podstory 2>"bin/podstory-$kind_of_cluster.log" &
server=$!
curl --silent --fail --retry 20 --retry-connrefused --retry-delay 1 "http://127.0.0.1:$port/healthz"
(cd web && PODSTORY_URL="http://localhost:$port" npx playwright test)
