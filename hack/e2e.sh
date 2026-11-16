#!/usr/bin/env bash
# End-to-end test: builds the image, deploys the rendered install manifests (exactly what
# the release workflow commits to the GitOps repo) into a kind cluster and calls the API
# through the NodePort Service.
#
# Usage: hack/e2e.sh [cluster-name] [image]
#   KEEP_CLUSTER=1 leaves the cluster running for debugging.
set -euo pipefail

CLUSTER="${1:-qr-e2e}"
IMG="${2:-ghcr.io/danielklt/qr-code-generator:e2e}"
NS=home-system
cd "$(dirname "$0")/.."

for cmd in docker kind kubectl curl; do
  command -v "$cmd" >/dev/null || { echo "error: $cmd not found" >&2; exit 1; }
done

created=0
if ! kind get clusters | grep -qx "$CLUSTER"; then
  kind create cluster --name "$CLUSTER" --wait 120s
  created=1
fi
cleanup() {
  if [[ "$created" == 1 && -z "${KEEP_CLUSTER:-}" ]]; then kind delete cluster --name "$CLUSTER"; fi
}
trap cleanup EXIT
CTX="kind-$CLUSTER"
k() { kubectl --context "$CTX" "$@"; }
fail() { echo "FAIL: $*" >&2; exit 1; }

echo "--- building $IMG"
docker build -t "$IMG" .
kind load docker-image --name "$CLUSTER" "$IMG"

echo "--- deploying"
make build-installer IMG="$IMG"
k create namespace "$NS" --dry-run=client -o yaml | k apply -f -
# The image is preloaded; never pull it (the e2e tag doesn't exist on ghcr.io).
grep -q 'imagePullPolicy: IfNotPresent' dist/install.yaml || fail "deployment must set imagePullPolicy"
sed 's/imagePullPolicy: IfNotPresent/imagePullPolicy: Never/' dist/install.yaml | k apply -f -
if ! k -n "$NS" rollout status deployment/qr-code-generator --timeout=120s; then
  k -n "$NS" describe pods -l app.kubernetes.io/name=qr-code-generator
  k -n "$NS" logs -l app.kubernetes.io/name=qr-code-generator --tail=50 || true
  exit 1
fi

echo "--- calling the API through the Service"
k -n "$NS" port-forward svc/qr-code-generator 18080:8080 >/dev/null 2>&1 &
pf=$!
trap 'kill $pf 2>/dev/null || true; cleanup' EXIT
for _ in $(seq 1 30); do curl -fsS http://127.0.0.1:18080/healthz >/dev/null 2>&1 && break; sleep 1; done

curl -fsS http://127.0.0.1:18080/ | grep -q "QR Code Generator" || fail "UI not served"
ct="$(curl -fsS -o /tmp/qr-e2e.png -w '%{content_type}' 'http://127.0.0.1:18080/api/qr?data=https%3A%2F%2Fexample.com&overlay=watch-me')"
[[ "$ct" == image/png ]] || fail "content type $ct"
head -c 8 /tmp/qr-e2e.png | od -An -tx1 | grep -q "89 50 4e 47" || fail "not a PNG"
ct="$(curl -fsS -o /dev/null -w '%{content_type}' 'http://127.0.0.1:18080/api/qr?data=hi&overlay=scan-me&format=svg')"
[[ "$ct" == image/svg+xml ]] || fail "svg content type $ct"
code="$(curl -s -o /dev/null -w '%{http_code}' 'http://127.0.0.1:18080/api/qr?data=x&size=1')"
[[ "$code" == 400 ]] || fail "bad request returned $code"

nodeport="$(k -n "$NS" get svc qr-code-generator -o jsonpath='{.spec.ports[0].nodePort}')"
[[ "$nodeport" == 30088 ]] || fail "nodePort is $nodeport, want 30088"

echo "e2e passed"
