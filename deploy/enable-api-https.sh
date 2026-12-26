#!/usr/bin/env bash
set -euo pipefail
umask 077

config=/etc/nixos/configuration.nix
module=/etc/nixos/easy-english-api-https.nix
domain=api.easy-english.uz
email=${1:-}
if [[ -z $email ]]; then
  read -r -p 'Email for the ACME certificate: ' email
fi
if [[ ! $email =~ ^[A-Za-z0-9._%+-]+@[A-Za-z0-9.-]+\.[A-Za-z]{2,}$ ]]; then
  echo 'Enter a valid ACME contact email.' >&2
  exit 1
fi

work=$(mktemp -d)
trap 'rm -r -- "$work"' EXIT
cp -- "$config" "$work/original.nix"
python3.13 - "$work/original.nix" "$work/configuration.nix" <<'PY'
from pathlib import Path
import re
import sys

original, updated = map(Path, sys.argv[1:])
text = original.read_text()
module = "./easy-english-api-https.nix"
if not re.search(rf"(?m)^[ \t]*{re.escape(module)}[ \t]*$", text):
    text, matches = re.subn(
        r"(?m)^([ \t]*)\./hardware-configuration\.nix[ \t]*$",
        lambda match: f"{match[0]}\n{match[1]}{module}",
        text,
    )
    if matches != 1:
        raise SystemExit("Could not locate the host's hardware-configuration import.")
updated.write_text(text)
PY

cat > "$work/easy-english-api-https.nix" <<EOF
{
  security.acme.acceptTerms = true;
  security.acme.certs."$domain".email = "$email";

  services.nginx.virtualHosts."$domain" = {
    enableACME = true;
    forceSSL = true;
    locations."/".extraConfig = "return 503;";
  };
}
EOF

nix-instantiate --parse "$work/configuration.nix" >/dev/null
nix-instantiate --parse "$work/easy-english-api-https.nix" >/dev/null
if [[ -e $module ]] && ! cmp -s "$module" "$work/easy-english-api-https.nix"; then
  echo "Review the existing configuration at $module before replacing it." >&2
  exit 1
fi

sudo -v
cmp -- "$config" "$work/original.nix"
mode=$(stat -c '%a' "$config")
backup=$(sudo mktemp /etc/nixos/configuration.nix.before-api-https.XXXXXXXX)
sudo install -m 0600 -- "$work/original.nix" "$backup"
sudo install -m 0644 -- "$work/easy-english-api-https.nix" "$module"
sudo install -m "$mode" -- "$work/configuration.nix" "$config"
if ! sudo nixos-rebuild switch; then
  sudo install -m "$mode" -- "$backup" "$config"
  echo "Restored $config after the rebuild failed. Backup: $backup" >&2
  exit 1
fi

printf 'HTTPS configuration applied. The API serves maintenance responses until database cutover.\n'
printf 'Certificate status: sudo systemctl status acme-%s.service --no-pager\n' "$domain"
