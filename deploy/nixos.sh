#!/usr/bin/env bash
set -euo pipefail

if [[ $# -lt 3 || $# -gt 4 || ! $2 =~ ^[0-9a-f]{40}$ || $3 != /* ]]; then
  echo "Usage: $0 COMPONENT COMMIT_SHA ABSOLUTE_DEPLOY_ROOT [system|user]" >&2
  exit 1
fi

component=$1
sha=$2
root=$(cd -- "$3" && pwd -P)
systemctl=$(command -v systemctl)
case "${4:-system}" in
  system) service_manager=(sudo -n "$systemctl") ;;
  user) service_manager=("$systemctl" --user) ;;
  *) echo 'Expected system or user for the systemd scope.' >&2; exit 1 ;;
esac
requirements=
case "$component" in
  go_backend)
    repo=$root/easy_english_go_backend
    unit=easy-english-go.service
    health=http://127.0.0.1:8080/api/v1/ping
    ;;
  django_backend)
    repo=$root/easy_english_django_backend
    unit=easy-english-django.service
    health=http://127.0.0.1:8001/swagger/
    requirements='requirements-mcp.txt'
    ;;
  ai_engine)
    repo=$root/easy_english_services
    unit=easy-english-ai.service
    health=http://127.0.0.1:8000/health
    requirements=ai_engine/requirements.txt
    ;;
  *) echo "Unknown component: $component" >&2; exit 1 ;;
esac

exec 9>"$root/.deploy.lock"
flock -w 900 9 || { echo 'Timed out waiting for another deployment.' >&2; exit 1; }

git -C "$repo" fetch --no-tags origin refs/heads/master
if [[ $(git -C "$repo" rev-parse FETCH_HEAD) != "$sha" ]]; then
  if git -C "$repo" merge-base --is-ancestor "$sha" FETCH_HEAD; then
    echo "Skipping $component at $sha because master has advanced."
    exit 0
  fi
  echo "$sha is not the fetched master commit for $component." >&2
  exit 1
fi

active=$root/current/$component
mkdir -p -- "$root/current" "$root/releases/$component"
if [[ -e $active && ! -L $active ]]; then
  echo "Expected $active to be a deployment symlink." >&2
  exit 1
fi
previous=$(readlink -- "$active" || true)
link_dir=$(mktemp -d "$root/current/.$component.XXXXXXXX")
release=$(mktemp -d "$root/releases/$component/$sha.XXXXXXXX")
committed=false

switch_to() {
  ln -s -- "$1" "$link_dir/release" && mv -Tf -- "$link_dir/release" "$active"
}

cleanup() {
  local status=$?
  trap '' HUP INT TERM
  set +e
  if [[ $committed == false && $(readlink -- "$active" || true) == "$release" ]]; then
    if [[ -n $previous ]]; then
      if switch_to "$previous" && "${service_manager[@]}" restart "$unit"; then
        echo "Restored the previous release for $component." >&2
      else
        echo "Could not restart the previous release for $component." >&2
      fi
    elif "${service_manager[@]}" stop "$unit"; then
      unlink "$active"
    else
      echo "Could not stop $unit after its first deployment failed." >&2
    fi
  fi
  if [[ $committed == false ]]; then
    echo "Deployment failed. Release files are in $release." >&2
  fi
  if [[ -L $link_dir/release ]]; then
    unlink "$link_dir/release"
  fi
  rmdir -- "$link_dir"
  exit "$status"
}

trap 'cleanup' EXIT
trap 'exit 129' HUP
trap 'exit 130' INT
trap 'exit 143' TERM

git -C "$repo" archive "$sha" | tar -xf - -C "$release"
chmod 0755 "$release"
cd -- "$release"
if [[ $component == go_backend ]]; then
  CGO_ENABLED=0 GOTOOLCHAIN=local go build -o gateway ./cmd/api
else
  UV_PYTHON_DOWNLOADS=never uv venv --python "$(command -v python3.13)" .venv
  uv --no-cache pip install --python .venv/bin/python -r "$requirements"
fi

switch_to "$release"
"${service_manager[@]}" restart "$unit"
curl --noproxy '*' --silent --show-error --fail --max-time 5 --retry 20 \
  --retry-all-errors --retry-delay 2 --retry-max-time 90 --output /dev/null "$health"

committed=true
echo "Deployed $component at $sha."
