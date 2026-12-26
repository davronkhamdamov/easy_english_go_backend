#!/usr/bin/env bash
set -euo pipefail
umask 077

root="$HOME/projects"
config="$HOME/.config/easy-english"
state="$HOME/.local/state/easy-english"
ready="$config/cutover"
module=/etc/nixos/easy-english-api-https.nix
domain=api.easy-english.uz
backup=$(mktemp -d "$config/before-cutover.XXXXXXXX")
exec 9>"$root/.deploy.lock"
flock -w 60 9

database=$(cat "$ready/database")
[[ $database =~ ^easy_live_[0-9]{8}_[0-9]{6}$ ]]
staged="$state/migrations/$database"
python="$root/current/django_backend/.venv/bin/python"
LD_LIBRARY_PATH="$state/runtime/compiler-libs/lib:$state/runtime/zlib/lib" \
  "$python" "$staged/verify_snapshot.py" "$staged/manifest.json" "$state/socket" "$database"
for app in gateway django; do
  cp -- "$config/$app.env" "$backup/$app.env"
  test -s "$ready/$app.env"
done
grep -Fxq "POSTGRES_DB=$database" "$ready/gateway.env"
grep -Fxq "DB_NAME=$database" "$ready/django.env"
cp -- "$module" "$backup/maintenance.nix"
grep -Fq 'return 503;' "$backup/maintenance.nix"
nix-instantiate --parse "$ready/live.nix" >/dev/null

sudo -v
cmp -- "$module" "$backup/maintenance.nix"
activated=false
rollback() {
  local status=$?
  if [[ $activated == false ]]; then
    trap '' HUP INT TERM
    if sudo -n install -m 0644 -- "$backup/maintenance.nix" "$module" && sudo -n nixos-rebuild switch; then
      for app in gateway django; do install -m 0600 -- "$backup/$app.env" "$config/$app.env"; done
      systemctl --user restart easy-english-django easy-english-go || true
      echo 'Restored the maintenance configuration and the previous app settings.' >&2
    else
      echo "Cutover needs manual recovery. Backup: $backup" >&2
    fi
  fi
  exit "$status"
}

trap 'rollback' EXIT
trap 'exit 129' HUP
trap 'exit 130' INT
trap 'exit 143' TERM

systemctl --user stop easy-english-go easy-english-django
sudo install -m 0644 -- "$ready/live.nix" "$module"
sudo nixos-rebuild switch
for app in gateway django; do install -m 0600 -- "$ready/$app.env" "$config/$app.env"; done
systemctl --user start easy-english-django easy-english-go

for endpoint in /api/v1/ping /api/v1/grammar/topics/; do
  curl --noproxy '*' --fail --silent --show-error --max-time 5 --retry 12 --retry-delay 2 \
    --retry-all-errors --resolve "$domain:443:127.0.0.1" --output /dev/null \
    --write-out '%{http_code} %{url_effective}\n' "https://$domain$endpoint"
done
activated=true
printf 'The HTTPS API is serving the migrated database %s.\n' "$database"
