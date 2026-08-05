#!/usr/bin/env bash
set -euo pipefail

if [[ -z "${SKILLHUB_TEST_DATABASE_URL:-}" ]]; then
  echo "SKILLHUB_TEST_DATABASE_URL is required" >&2
  exit 1
fi

smoke_dir="$(mktemp -d)"
server_log="${smoke_dir}/server.log"
cookie_jar="${smoke_dir}/cookies.txt"
server_pid=""

cleanup() {
  if [[ -n "${server_pid}" ]]; then
    kill "${server_pid}" 2>/dev/null || true
    wait "${server_pid}" 2>/dev/null || true
  fi
  rm -rf "${smoke_dir}"
}
trap cleanup EXIT

(
  cd "$(dirname "$0")/../server"
  SKILLHUB_HTTP_ADDR=127.0.0.1:18080 \
  SKILLHUB_DATABASE_URL="${SKILLHUB_TEST_DATABASE_URL}" \
  SKILLHUB_STORAGE_PATH="${smoke_dir}/objects" \
  GOPATH=/private/tmp/juggle-skillhub-gopath \
  GOMODCACHE=/private/tmp/juggle-skillhub-gomodcache \
  GOCACHE=/private/tmp/juggle-skillhub-gocache \
  go run ./cmd/server >"${server_log}" 2>&1
) &
server_pid=$!

for _ in $(seq 1 40); do
  if curl -fsS http://127.0.0.1:18080/ready >/dev/null 2>&1; then
    break
  fi
  sleep 0.25
done

health_response="$(curl -fsS http://127.0.0.1:18080/api/v1/health)"
providers_response="$(curl -fsS -c "${cookie_jar}" http://127.0.0.1:18080/api/v1/auth/providers)"

if [[ "${health_response}" != *'"status":"UP"'* ]]; then
  echo "health response is incompatible: ${health_response}" >&2
  exit 1
fi
if [[ "${providers_response}" != *'"data":[]'* ]]; then
  echo "auth providers response is incompatible: ${providers_response}" >&2
  exit 1
fi
if ! grep -q 'XSRF-TOKEN' "${cookie_jar}"; then
  echo "auth providers response did not set XSRF-TOKEN" >&2
  exit 1
fi

echo "Web-to-Go smoke test passed"
