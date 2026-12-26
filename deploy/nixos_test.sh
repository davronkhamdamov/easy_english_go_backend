#!/usr/bin/env bash
set -euo pipefail

deploy=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)/nixos.sh
sandbox=$(mktemp -d)
trap 'rm -r -- "$sandbox"' EXIT
upstream=$sandbox/upstream
host=$sandbox/host
mkdir -p "$host" "$sandbox/bin"

cat > "$sandbox/bin/sudo" <<'SH'
#!/usr/bin/env bash
set -eu
test "${TEST_DENY_SUDO:-0}" = 0
test "$1" = -n
shift
exec "$@"
SH
cat > "$sandbox/bin/systemctl" <<'SH'
#!/usr/bin/env bash
case "$*" in
  'restart easy-english-go.service'|'--user restart easy-english-go.service') exit 0 ;;
  *) exit 1 ;;
esac
SH
cat > "$sandbox/bin/curl" <<'SH'
#!/usr/bin/env bash
test "${TEST_HEALTH_FAILURE:-0}" = 0
SH
chmod +x "$sandbox/bin/"*
export PATH="$sandbox/bin:$PATH"

git init --quiet --initial-branch=master "$upstream"
git -C "$upstream" config user.name 'Deployment fixture'
git -C "$upstream" config user.email 'fixture@example.test'
mkdir -p "$upstream/cmd/api"
printf 'module fixture\n\ngo 1.20\n' > "$upstream/go.mod"
printf 'package main\nfunc main() {}\n' > "$upstream/cmd/api/main.go"
git -C "$upstream" add .
git -C "$upstream" commit --quiet -m 'Initial release'
first=$(git -C "$upstream" rev-parse HEAD)
git clone --quiet "$upstream" "$host/easy_english_go_backend"

bash "$deploy" go_backend "$first" "$host"
active=$host/current/go_backend
previous=$(readlink "$active")
test -x "$active/gateway"

git -C "$upstream" commit --quiet --allow-empty -m 'Second release'
second=$(git -C "$upstream" rev-parse HEAD)
bash "$deploy" go_backend "$first" "$host"
test "$(readlink "$active")" = "$previous"

if TEST_HEALTH_FAILURE=1 bash "$deploy" go_backend "$second" "$host" > "$sandbox/failure.log" 2>&1; then
  echo 'Expected the deployment to fail its health check.' >&2
  exit 1
fi
grep -q 'Restored the previous release' "$sandbox/failure.log"
test "$(readlink "$active")" = "$previous"

TEST_DENY_SUDO=1 bash "$deploy" go_backend "$second" "$host" user
test "$(readlink "$active")" != "$previous"
echo 'NixOS release, stale commit, user service, and rollback checks passed.'
