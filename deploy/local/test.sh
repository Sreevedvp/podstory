#!/usr/bin/env bash
# Creates a local cluster, installs the sample apps and runs the browser tests.
#
#   deploy/local/test.sh kind|k3d|minikube
#
# MODE=server (default) runs the server on this computer, which is quick.
# MODE=helm builds the image and installs the chart, as other people will.
# KEEP=1 leaves the cluster running.
set -euo pipefail
cd "$(dirname "$0")/../.."

cluster=${1:-kind}
mode=${MODE:-server}
port=${PORT:-8089}
# A file of its own, so that your normal kubectl context stays as it is.
export KUBECONFIG="$PWD/deploy/local/kubeconfig-$cluster"
mkdir -p bin

case $cluster in
  kind)
    context=kind-podstory
    kind get clusters 2>/dev/null | grep -qx podstory ||
      kind create cluster --name podstory --config deploy/local/kind.yaml --wait 120s
    load() { kind load docker-image --name podstory "$1"; }
    remove() { kind delete cluster --name podstory; } ;;
  k3d)
    context=k3d-podstory-k3s
    k3d cluster list podstory-k3s >/dev/null 2>&1 || k3d cluster create podstory-k3s --agents 2 --wait
    load() { k3d image import --cluster podstory-k3s "$1"; }
    remove() { k3d cluster delete podstory-k3s; } ;;
  minikube)
    context=podstory-mini
    minikube status -p podstory-mini >/dev/null 2>&1 ||
      minikube start -p podstory-mini --driver=docker --nodes 3
    load() { minikube image load -p podstory-mini "$1"; }
    remove() { minikube delete -p podstory-mini; } ;;
  *) echo "use kind, k3d or minikube" >&2; exit 2 ;;
esac

running=()
finish() {
  if [ $? -ne 0 ] && [ "$mode" = helm ]; then
    echo "--- state of the installation"
    kubectl get pods,pvc -n podstory -o wide || true
    kubectl logs -n podstory -l app.kubernetes.io/instance=podstory --prefix --tail=20 || true
  fi
  for process in ${running[@]+"${running[@]}"}; do kill "$process" 2>/dev/null || true; done
  [ -n "${KEEP:-}" ] || remove
}
trap finish EXIT

wait_for() { curl --silent --fail --output /dev/null --retry 60 --retry-all-errors --retry-delay 1 "$1"; }

start_apps() {
  kubectl config use-context "$context" >/dev/null
  kubectl wait --for=condition=Ready nodes --all --timeout=180s
  kubectl apply -f deploy/local/samples/05-incidents.yaml -f deploy/local/samples/10-apps.yaml
  kubectl rollout status -n payments deploy/api --timeout=240s
  kubectl rollout status -n orders deploy/worker --timeout=240s
  kubectl version | sed -n 's/^Server/Server/p'
}

# The server on this computer, with Dex and PostgreSQL in Docker.
start_server() {
  kubectl apply -f deploy/local/samples/20-access.yaml
  docker compose -f deploy/local/compose.yaml up -d --wait
  wait_for http://localhost:5556/dex/.well-known/openid-configuration
  (cd go/cmd/podstory && go build -o ../../../bin/podstory .)

  source deploy/local/env.sh
  # Tests start with an empty database and leave the one for daily work alone.
  database() { docker compose -f deploy/local/compose.yaml exec -T postgres psql -qU podstory -c "$1"; }
  database "DROP DATABASE IF EXISTS podstory_e2e WITH (FORCE)" 2>/dev/null
  database "CREATE DATABASE podstory_e2e"
  # It acts as its own restricted account, as it does inside the cluster.
  PODSTORY_DATABASE_URL="${PODSTORY_DATABASE_URL}_e2e" \
    PODSTORY_ADDRESS="127.0.0.1:$port" PODSTORY_PUBLIC_URL="http://localhost:$port" \
    PODSTORY_KUBE_CONTEXT="$context" PODSTORY_KUBE_AS=system:serviceaccount:podstory:podstory \
    ./bin/podstory 2>"bin/podstory-$cluster.log" &
  running+=($!)
}

# Everything inside the cluster. Dex gets a name that works there and, with a rule
# for the browser and a forwarded port, here as well.
install_chart() {
  local dex=dex.login.svc.cluster.local:5557
  # The chart brings its own account and roles.
  kubectl delete -f deploy/local/samples/20-access.yaml --ignore-not-found --wait >/dev/null
  if [ -z "${IMAGE:-}" ]; then
    IMAGE=podstory:test
    docker build -t "$IMAGE" .
  fi
  load "$IMAGE"

  kubectl create namespace login --dry-run=client -o yaml | kubectl apply -f -
  sed "s|^issuer: .*|issuer: http://$dex/dex|" deploy/local/dex.yaml |
    kubectl create configmap dex -n login --from-file=config.yaml=/dev/stdin --dry-run=client -o yaml | kubectl apply -f -
  kubectl apply -n login -f deploy/local/dex-in-cluster.yaml
  kubectl rollout status -n login deploy/dex --timeout=180s

  source deploy/local/env.sh
  local values=(
    --set "image.repository=${IMAGE%:*}" --set "image.tag=${IMAGE##*:}"
    --set "publicURL=http://localhost:$port" --set "namespaces={$PODSTORY_NAMESPACES}"
    --set "admins={$PODSTORY_ADMIN_SUBJECTS}" --set "oidc.issuer=http://$dex/dex"
    --set "oidc.clientID=$PODSTORY_OIDC_CLIENT_ID" --set "oidc.clientSecret=$PODSTORY_OIDC_CLIENT_SECRET"
  )
  # Its volumes belong to root on every node but the first.
  [ "$cluster" != minikube ] || values+=(--set postgres.fixPermissions=true)
  helm upgrade --install podstory deploy/helm/podstory -n podstory --create-namespace --wait --timeout 5m "${values[@]}"
  # A second time, because an upgrade must keep the password of the database.
  helm upgrade podstory deploy/helm/podstory -n podstory --wait --timeout 5m "${values[@]}" --set resources.requests.cpu=60m
  kubectl get pods -n podstory -o wide

  kubectl port-forward -n podstory svc/podstory "$port:80" >/dev/null &
  running+=($!)
  kubectl port-forward -n login svc/dex 5557:5557 >/dev/null &
  running+=($!)
  export PODSTORY_HOST_RULES="MAP dex.login.svc.cluster.local 127.0.0.1"
}

start_apps
case $mode in
  server) start_server ;;
  helm) install_chart ;;
  *) echo "MODE is server or helm" >&2; exit 2 ;;
esac
wait_for "http://localhost:$port/healthz"
(cd web && PODSTORY_URL="http://localhost:$port" npx playwright test)
