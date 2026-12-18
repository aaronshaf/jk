#!/usr/bin/env bash
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
JENKINS_BASE_IMAGE="${JENKINS_BASE_IMAGE:-jenkins/jenkins:lts-jdk21}"
IMAGE_SLUG="$(printf '%s' "${JENKINS_BASE_IMAGE}" | tr '/:' '--' | tr -cd 'A-Za-z0-9._-')"
JENKINS_LOCAL_IMAGE="${JENKINS_LOCAL_IMAGE:-jk-local-jenkins:${IMAGE_SLUG}}"
JENKINS_CONTAINER="${JENKINS_CONTAINER:-jk-local-jenkins}"
JENKINS_PORT="${JENKINS_PORT:-18081}"
JENKINS_PORTLESS="${JENKINS_PORTLESS:-auto}"
JENKINS_PORTLESS_NAME="${JENKINS_PORTLESS_NAME:-jk-jenkins}"
JENKINS_READY_TIMEOUT="${JENKINS_READY_TIMEOUT:-180}"
JENKINS_SENTINEL="jk-local-integration-only"
JENKINS_LOCAL_URL="http://127.0.0.1:${JENKINS_PORT}"
STATE_FILE="${TMPDIR:-/tmp}/jk-local-jenkins-${JENKINS_PORT}.env"

STATE_TMP=""
CLEANUP_UP_ON_EXIT=0

cleanup() {
  rm -f "${STATE_TMP:-}"
  if [[ "${CLEANUP_UP_ON_EXIT}" == "1" ]]; then
    if command -v docker >/dev/null 2>&1; then
      docker rm -f "${JENKINS_CONTAINER}" >/dev/null 2>&1 || true
    fi
    if command -v portless >/dev/null 2>&1; then
      portless alias --remove "${JENKINS_PORTLESS_NAME}" >/dev/null 2>&1 || true
    fi
    rm -f "${STATE_FILE}"
  fi
}
trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM

cmd="${1:-status}"

require_docker() {
  if ! command -v docker >/dev/null 2>&1; then
    echo "error: docker is required to run local Jenkins" >&2
    exit 1
  fi
  if ! docker info >/dev/null 2>&1; then
    echo "error: docker daemon is not running (try: orbctl start or colima start)" >&2
    exit 1
  fi
}

use_portless() {
  case "${JENKINS_PORTLESS}" in
    0|false|no) return 1 ;;
    1|true|yes)
      command -v portless >/dev/null 2>&1 && return 0
      echo "error: JENKINS_PORTLESS=${JENKINS_PORTLESS} requested but portless is not installed" >&2
      exit 1
      ;;
    auto)
      command -v portless >/dev/null 2>&1 && portless list >/dev/null 2>&1
      return $?
      ;;
    *)
      echo "error: invalid JENKINS_PORTLESS=${JENKINS_PORTLESS} (expected auto, 1, or 0)" >&2
      exit 64
      ;;
  esac
}

shell_quote() {
  printf "'%s'" "${1//\'/\'\\\'\'}"
}

curl_auth() {
  local user="$1"
  local token="$2"
  shift 2
  printf 'user = "%s:%s"\n' "${user}" "${token}" | curl -K - "$@"
}

build_image() {
  require_docker
  echo "Building local Jenkins image ${JENKINS_LOCAL_IMAGE} (base: ${JENKINS_BASE_IMAGE})..." >&2
  docker build \
    --build-arg "JENKINS_BASE_IMAGE=${JENKINS_BASE_IMAGE}" \
    -t "${JENKINS_LOCAL_IMAGE}" \
    "${SCRIPT_DIR}/local-jenkins"
}

ensure_image() {
  if ! docker image inspect "${JENKINS_LOCAL_IMAGE}" >/dev/null 2>&1; then
    build_image
  fi
}

wait_ready() {
  local probe_url="$1"
  local deadline=$((SECONDS + JENKINS_READY_TIMEOUT))
  while (( SECONDS < deadline )); do
    if ! docker ps --format '{{.Names}}' 2>/dev/null | grep -qx "${JENKINS_CONTAINER}"; then
      echo "error: local Jenkins container ${JENKINS_CONTAINER} exited prematurely" >&2
      exit 1
    fi
    if docker exec "${JENKINS_CONTAINER}" test -f /var/jenkins_home/.jk-bootstrap-done 2>/dev/null; then
      local tok
      tok="$(docker exec "${JENKINS_CONTAINER}" cat /var/jenkins_home/.jk-admin-token 2>/dev/null || true)"
      if [[ -n "${tok}" ]]; then
        local body
        body="$(curl_auth "admin" "${tok}" -fsS --connect-timeout 2 --max-time 5 "${probe_url}/api/json?tree=description" 2>/dev/null || true)"
        if [[ "${body}" == *"${JENKINS_SENTINEL}"* ]]; then
          return 0
        fi
      fi
    fi
    sleep 1
  done
  echo "error: timed out waiting for local Jenkins at ${probe_url} after ${JENKINS_READY_TIMEOUT}s" >&2
  docker logs --tail 60 "${JENKINS_CONTAINER}" >&2 || true
  exit 1
}

case "${cmd}" in
  build-image)
    build_image
    ;;
  up)
    require_docker
    ensure_image
    docker rm -f "${JENKINS_CONTAINER}" >/dev/null 2>&1 || true
    rm -f "${STATE_FILE}"
    CLEANUP_UP_ON_EXIT=1

    public_url="${JENKINS_LOCAL_URL}"
    if use_portless; then
      portless alias "${JENKINS_PORTLESS_NAME}" "${JENKINS_PORT}" --force >/dev/null 2>&1 \
        || portless alias "${JENKINS_PORTLESS_NAME}" "${JENKINS_PORT}" >/dev/null
      public_url="$(portless get "${JENKINS_PORTLESS_NAME}")"
      public_url="${public_url%/}"
      if [[ -z "${public_url}" ]]; then
        echo "error: portless get ${JENKINS_PORTLESS_NAME} returned an empty URL" >&2
        exit 1
      fi
    fi

    echo "Starting local Jenkins (${JENKINS_LOCAL_IMAGE}) at ${public_url} (127.0.0.1:${JENKINS_PORT})..." >&2
    docker run -d --rm \
      --name "${JENKINS_CONTAINER}" \
      -p "127.0.0.1:${JENKINS_PORT}:8080" \
      -e "JENKINS_URL=${public_url}/" \
      "${JENKINS_LOCAL_IMAGE}" >/dev/null

    wait_ready "${public_url}"

    admin_token="$(docker exec "${JENKINS_CONTAINER}" cat /var/jenkins_home/.jk-admin-token)"
    readonly_token="$(docker exec "${JENKINS_CONTAINER}" cat /var/jenkins_home/.jk-readonly-token)"

    # Verify both accounts work against the local server.
    curl_auth "admin" "${admin_token}" -fsS --connect-timeout 5 --max-time 15 "${public_url}/me/api/json" >/dev/null
    curl_auth "readonly" "${readonly_token}" -fsS --connect-timeout 5 --max-time 15 "${public_url}/me/api/json" >/dev/null

    version="$(curl_auth "admin" "${admin_token}" -fsSI --connect-timeout 5 --max-time 15 "${public_url}/api/json" | awk -F': ' 'tolower($1)=="x-jenkins"{gsub(/\r/,"",$2); print $2}' | tail -n 1)"

    STATE_TMP="$(mktemp "${TMPDIR:-/tmp}/jk-local-jenkins-state.XXXXXX")"
    chmod 600 "${STATE_TMP}"
    {
      printf 'export JK_INTEGRATION_URL=%s\n' "$(shell_quote "${public_url}")"
      printf 'export JK_INTEGRATION_USERNAME=%s\n' "$(shell_quote "admin")"
      printf 'export JK_INTEGRATION_API_TOKEN=%s\n' "$(shell_quote "${admin_token}")"
      printf 'export JK_INTEGRATION_READONLY_USERNAME=%s\n' "$(shell_quote "readonly")"
      printf 'export JK_INTEGRATION_READONLY_API_TOKEN=%s\n' "$(shell_quote "${readonly_token}")"
      printf 'export JK_INTEGRATION_SENTINEL=%s\n' "$(shell_quote "${JENKINS_SENTINEL}")"
    } > "${STATE_TMP}"
    mv -f "${STATE_TMP}" "${STATE_FILE}"
    STATE_TMP=""

    CLEANUP_UP_ON_EXIT=0
    echo "Local Jenkins ${version:-unknown} ready at ${public_url}" >&2
    echo "State saved to ${STATE_FILE}" >&2
    ;;
  down)
    if command -v docker >/dev/null 2>&1; then
      docker rm -f "${JENKINS_CONTAINER}" >/dev/null 2>&1 || true
    fi
    if command -v portless >/dev/null 2>&1; then
      portless alias --remove "${JENKINS_PORTLESS_NAME}" >/dev/null 2>&1 || true
    fi
    rm -f "${STATE_FILE}"
    echo "Stopped local Jenkins (${JENKINS_CONTAINER})" >&2
    ;;
  env)
    if [[ ! -f "${STATE_FILE}" ]]; then
      echo "error: no local Jenkins state file at ${STATE_FILE}; run '$0 up' first" >&2
      exit 1
    fi
    cat "${STATE_FILE}"
    ;;
  status)
    if docker ps --format '{{.Names}}' 2>/dev/null | grep -qx "${JENKINS_CONTAINER}"; then
      url="${JENKINS_LOCAL_URL}"
      if [[ -f "${STATE_FILE}" ]]; then
        state_url="$(sed -n "s/^export JK_INTEGRATION_URL='\(.*\)'$/\1/p" "${STATE_FILE}")"
        [[ -n "${state_url}" ]] && url="${state_url}"
      fi
      echo "running: ${JENKINS_CONTAINER} at ${url}"
    else
      echo "stopped: ${JENKINS_CONTAINER}"
      exit 1
    fi
    ;;
  *)
    echo "usage: $0 {build-image|up|down|env|status}" >&2
    exit 64
    ;;
esac
