#!/usr/bin/env bash
set -euo pipefail

root=${EASY_ENGLISH_ROOT:-$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/../.." && pwd -P)}
mcp_metadata_path=/.well-known/oauth-protected-resource/mcp
compose() {
  docker compose --project-directory "$root" --env-file "$root/.env.vps" \
    -f "$root/go_backend/deploy/compose.vps.yml" "$@"
}

die() {
  echo "$*" >&2
  exit 1
}

probe() {
  curl --fail --silent --show-error --max-time 5 --output /dev/null \
    --retry 5 --retry-delay 2 --retry-connrefused "$1"
}

check_service() {
  case "$1" in
    go_backend|django_backend)
      probe http://127.0.0.1:18080/api/v1/ping
      probe http://127.0.0.1:18080/api/v1/grammar/topics/
      ;;
    ai_engine) probe http://127.0.0.1:18000/health ;;
    mcp_server) probe "http://127.0.0.1:18003$mcp_metadata_path" ;;
  esac
}

checkout_for() {
  case "$1" in
    go_backend) printf '%s\n' "$root/go_backend" ;;
    django_backend) printf '%s\n' "$root/backend" ;;
    ai_engine) printf '%s\n' "$root/services" ;;
    *) die "Unknown deployment service: $1" ;;
  esac
}

check_checkout() {
  local checkout=$1
  test "$(git -C "$checkout" branch --show-current)" = master ||
    die "$checkout must be on master."
  test -z "$(git -C "$checkout" status --porcelain --untracked-files=no)" ||
    die "$checkout has changes to tracked files."
}

migrate_django() {
  compose run --rm --no-deps django_backend python manage.py migrate --noinput
}

action=${1:-status}
case "$action" in
  status)
    echo "Docker Compose projects"
    docker compose ls
    echo
    echo "HTTP checks from the VPS"
    for endpoint in \
      8080/health 8001/swagger/ 8002/health \
      18080/api/v1/ping 18001/swagger/ 18000/health \
      "18002$mcp_metadata_path" "18003$mcp_metadata_path"; do
      result=$(curl --silent --connect-timeout 2 --max-time 4 --output /dev/null \
        --write-out '%{http_code}' "http://127.0.0.1:$endpoint") || true
      printf '%-24s %s\n' "$endpoint" "${result:-unreachable}"
    done
    exit 0
    ;;
  config|bootstrap|deploy) ;;
  *) die "Usage: $0 {status|config|bootstrap|deploy SERVICE COMMIT_SHA}" ;;
esac

test -f "$root/.env.vps" || die "Create $root/.env.vps using deploy/.env.vps.example."
if [[ "$action" == config ]]; then
  compose config --quiet
  exit 0
fi

# A single lock covers initial setup and deploys started by different GitHub repositories.
exec 9>"$root/.easy-english-vps.lock"
flock -w 1200 9 || die "Timed out waiting for another Easy English deployment."

services=(ai_engine django_backend go_backend)
if [[ "$action" == bootstrap ]]; then
  for service in "${services[@]}"; do
    check_checkout "$(checkout_for "$service")"
  done
  test -d "$root/secrets" || die "Create $root/secrets before bootstrapping."
  compose config --quiet
  compose build "${services[@]}"
  compose up --wait --wait-timeout 120 postgres redis
  migrate_django
  compose up --no-deps --wait --wait-timeout 120 "${services[@]}" celery_worker celery_beat mcp_server
  for service in "${services[@]}" mcp_server; do
    check_service "$service"
  done
  compose ps
  exit 0
fi

service=${2:-}
sha=${3:-}
[[ "$sha" =~ ^[0-9a-f]{40}$ ]] || die "Supply the full GitHub commit SHA."
checkout=$(checkout_for "$service")
check_checkout "$checkout"
git -C "$checkout" fetch --no-tags origin refs/heads/master
if [[ "$(git -C "$checkout" rev-parse FETCH_HEAD)" != "$sha" ]]; then
  echo "GitHub master moved past this workflow's commit. Skipping $service."
  exit 0
fi
git -C "$checkout" merge-base --is-ancestor HEAD "$sha" ||
  die "$checkout cannot fast-forward to $sha. Review its history."
compose config --quiet
running=$(compose ps --status running --services)
for dependency in postgres redis; do
  grep -Fxq "$dependency" <<<"$running" || die "Run bootstrap before deploying $service."
done

git -C "$checkout" merge --ff-only "$sha"
compose build "$service"
if [[ "$service" == django_backend ]]; then
  migrate_django
  compose up --no-deps --wait --wait-timeout 120 django_backend celery_worker celery_beat mcp_server
  check_service mcp_server
else
  compose up --no-deps --wait --wait-timeout 120 "$service"
fi
check_service "$service"
echo "Deployed $service at $sha."
