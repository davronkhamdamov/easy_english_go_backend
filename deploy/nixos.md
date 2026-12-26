# Deploy Easy English to NixOS

The Go, Django, and AI engine repositories each have a `.github/workflows/ci-cd.yml`. Pull requests run checks. A push to `master` or a manual run on `master` can deploy the tested commit when `NIXOS_DEPLOY_ENABLED` is `true`. The workflows run the native deployment script over SSH.

## Configure GitHub

Set these repository variables in each of the three repositories. The deploy job uses the `production` environment.

| Variable | Value |
| --- | --- |
| `NIXOS_HOST` | Hostname or IP address of the NixOS host |
| `NIXOS_USER` | SSH account that owns the release directories |
| `NIXOS_HOST_FINGERPRINT` | SHA256 fingerprint of the host's SSH public key |
| `NIXOS_PORT` | SSH port, defaults to `22` |
| `NIXOS_DEPLOY_ROOT` | Absolute host path, defaults to `/srv/easy-english` |
| `NIXOS_SYSTEMD_SCOPE` | `system` for system units or `user` for the SSH account's units, defaults to `system` |
| `NIXOS_DEPLOY_ENABLED` | `true` once the host is ready |

Set `NIXOS_SSH_KEY` as a GitHub Actions secret. Authorize its public key for `NIXOS_USER` on the server. The server also needs Git read access to the component repositories. [GitHub workflow environments](https://docs.github.com/en/actions/how-tos/write-workflows/choose-when-workflows-run/trigger-a-workflow)

## Configure the host

Clone all three repositories under the deploy root using their directory names `easy_english_go_backend`, `easy_english_django_backend`, and `easy_english_services`. Install the Go repository's `deploy/nixos.sh` at `DEPLOY_ROOT/deploy/nixos.sh` on the host. Install Git, Go matching `go.mod`, Python 3.13, uv, curl, and the standard Bash, tar, and flock commands. Make the deploy root writable by the SSH account and traversable by your application service accounts.

Define the following systemd units with unprivileged `User` accounts. The paths show the default deploy root. The deployment script builds each release, then switches its `current` symlink before starting the unit.

| Unit | Working directory | Command |
| --- | --- | --- |
| `easy-english-go.service` | `/srv/easy-english/current/go_backend` | `/srv/easy-english/current/go_backend/gateway` |
| `easy-english-django.service` | `/srv/easy-english/current/django_backend` | `/srv/easy-english/current/django_backend/.venv/bin/python -m gunicorn config.wsgi:application --bind 127.0.0.1:8001 --workers 2 --timeout 120` |
| `easy-english-ai.service` | `/srv/easy-english/current/ai_engine/ai_engine` | `/srv/easy-english/current/ai_engine/.venv/bin/python -m uvicorn app:app --host 127.0.0.1 --port 8000` |

Set the Django unit's `ExecStartPre` to `/srv/easy-english/current/django_backend/.venv/bin/python manage.py migrate --noinput`. If you configure Celery or MCP units, use the active Django release and order them `After=easy-english-django.service` with `PartOf=easy-english-django.service` so they follow Django restarts.

For system units, give the deploy user passwordless `sudo` access to the systemctl `restart` and `stop` commands for these three units. For user units, configure them under the SSH account and enable lingering for that account. Keep app settings in systemd environment files outside the release directories. Set `ENV=production`, `BIND_HOST=127.0.0.1`, and `PORT=8080` on Go and `DEBUG=False` on Django. Configure PostgreSQL, the signing and shared service secrets, and the internal HTTP addresses from the table. The production Go gateway requires Redis. Include the compiler runtime and zlib library paths for the AI and Django units if you use PyPI wheels, as shown in the workspace's `nix/shell.nix`.

For the first run, enable deployment and dispatch each workflow on `master` after the host dependencies are ready. The deploy script skips superseded commits, checks each service on loopback, and restores the previous release symlink if startup fails. Keep schema migrations compatible with the previous release because database changes persist after a code rollback.
