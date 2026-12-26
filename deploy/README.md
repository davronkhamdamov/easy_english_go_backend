# Easy English VPS deployment

This guide covers the manual Docker Compose deployment on the VPS. For the GitHub Actions deployment, see [Deploy Easy English to NixOS](nixos.md).

## Current VPS

Nginx on the VPS sends `api.easy-english.uz` traffic to the Mac gateway through SSH on port `8080`. The public MCP hostname reaches a separate Mac process through SSH on port `18002`. The Mac runs both processes against the live `easy_db` database. The older Easy English Docker stack is stopped. Its checkouts and volumes are still on the VPS.

The new stack uses these existing checkouts and independent Docker volumes. All published ports listen on the VPS loopback interface.

| Repository | VPS checkout | Local VPS endpoint |
| --- | --- | --- |
| `easy_english_go_backend` | `/root/easy/go_backend` | `http://127.0.0.1:18080/api/v1/ping` |
| `easy_english_django_backend` | `/root/easy/backend` | `http://127.0.0.1:18001/swagger/` |
| MCP process from the Django repository | `/root/easy/backend` | `http://127.0.0.1:18003/.well-known/oauth-protected-resource/mcp` |
| `easy_english_services` | `/root/easy/services` | `http://127.0.0.1:18000/health` |

## First run on the VPS

If `/root/easy-vps-rehearsal` is running, stop it before starting the stack from `/root/easy` so the loopback ports are available. This command retains the rehearsal database volumes.

```bash
cd /root/easy-vps-rehearsal
docker compose --project-directory "$PWD" --env-file .env.vps -f go_backend/deploy/compose.vps.yml stop
```

Commit and push the changes in each component repository to `master` before running these commands. Each VPS checkout must be on `master`, with a clean tracked worktree and read access to its GitHub remote. The `go_backend/deploy/vps.sh` script appears after the Go checkout pulls the commit containing it.

```bash
cd /root/easy
for repo in go_backend backend services; do
  git -C "$repo" pull --ff-only origin master || break
done
```

If a pull fails, resolve it before continuing. Prepare the local configuration.

```bash
cd /root/easy
umask 077
mkdir -p secrets
cp -n go_backend/deploy/.env.vps.example .env.vps
chmod 600 .env.vps
${EDITOR:-nano} .env.vps
```

Set the five empty values in `.env.vps`. For a rehearsal, generate fresh random values with `openssl rand -hex 32`. For production, use the live gateway JWT and Django signing secrets to retain existing sessions where supported. Set matching gateway and AI secrets through `.env.vps`.

Optional service settings live in files beside `.env.vps` with mode 600.

| File | Settings |
| --- | --- |
| `gateway.env` | Firebase project and FCM settings, APNs settings, Google OAuth, rate limits, and ChatGPT OAuth settings |
| `django.env` | Telegram membership settings, placement audio URL, App Review settings, and ChatGPT OAuth settings |
| `ai.env` | `OPENAI_API_KEY`, `GEMINI_API_KEY`, and `ZAI_API_KEY`, as used |

Compose mounts `/root/easy/secrets` at `/run/easy-english` in Go and Django. Point file settings such as `FCM_SERVICE_ACCOUNT_KEY_PATH`, `APNS_KEY_PATH`, and `EASY_ENGLISH_OAUTH_SIGNING_KEY_FILE` at their paths under that container directory.

MCP uses the Django image and database. Its discovery metadata advertises the public OAuth issuer and its token verifier fetches signing keys from Django over the private Compose network. Set your OAuth issuer, public JWKS URL, and signing key path in `django.env` before switching public traffic.

Start and check the isolated stack. The command builds the images, starts PostgreSQL and Redis, runs Django migrations, starts Celery and the HTTP services, and checks MCP discovery and the Go-to-Django route.

```bash
cd /root/easy
bash go_backend/deploy/vps.sh status
bash go_backend/deploy/vps.sh config && bash go_backend/deploy/vps.sh bootstrap
```

## Move live traffic

1. Rehearse with a copy of the live PostgreSQL data and test provider credentials. The active Mac database and the old VPS Docker database have separate histories. Confirm account, lesson, and progress data against the Mac copy. Verify the integrations you use, including sign-in, notifications, and ChatGPT linking.
2. Schedule the cutover. Pause writes to the Mac deployment and drain or explicitly migrate outstanding Redis jobs before taking the final PostgreSQL dump. Keep the dump private. For example, run this from a secure directory on the Mac using the PostgreSQL 16 or newer client and a database login with backup access.

   ```bash
   umask 077
   pg_dump -h 127.0.0.1 -p 5432 -U postgres -Fc -f easy-db-final.dump easy_db
   pg_restore --list easy-db-final.dump >/dev/null
   ```

3. Transfer the dump securely to `/root/easy/` on the VPS. Restore into a fresh database in the new stack. This example calls it `easy_live`. Start PostgreSQL with the rehearsal settings before running the restore.

   ```bash
   cd /root/easy
   compose() {
     docker compose --project-directory /root/easy --env-file /root/easy/.env.vps \
       -f /root/easy/go_backend/deploy/compose.vps.yml "$@"
   }
   compose up --wait postgres
   compose exec -T postgres sh -eu -c 'createdb -U "$POSTGRES_USER" -T template0 easy_live' &&
     compose exec -T postgres sh -eu -c 'pg_restore -U "$POSTGRES_USER" -d easy_live --single-transaction --exit-on-error --no-owner --no-privileges' < easy-db-final.dump
   ```

   After a successful restore, set `POSTGRES_DB=easy_live` in `.env.vps`, set the live signing settings and provider credentials, and rerun `bash go_backend/deploy/vps.sh bootstrap`. Verify the containerized stack before updating the Nginx upstreams.

4. Back up the Easy English Nginx configuration and point `api.easy-english.uz` and the landing host's `/api/` proxy at port `18080`. Route the AI, writing, and grammar evaluation locations through that gateway so account authentication and quotas apply. Map any legacy `/v1/ai/` calls to `/api/v1/ai/`. Point the direct Django locations, `/admin/` and `/django/`, at `18001` with their existing path rewrites. Point `mcp.easy-english.uz` at `127.0.0.1:18003` in the same cutover so MCP and Django use the same database. Run `nginx -t && systemctl reload nginx`. Check the public API health, `/api/v1/grammar/topics/`, a signed-in AI request, and MCP discovery and account linking.
5. Retain the Mac database, tunnel, and old Nginx configuration during validation. Rolling traffic back after writes reach the new database requires reconciling those writes before reopening the old service. For an application regression after cutover, revert the offending commit and deploy the revert. Handle database migration reversals separately.

## Deploy a backend update

On the VPS, run `bash /root/easy/go_backend/deploy/vps.sh deploy COMPONENT COMMIT_SHA` with `go_backend`, `django_backend`, or `ai_engine` and the full commit SHA on `master`. The script skips stale commits, refuses dirty tracked checkouts and non-fast-forward updates, and serializes deployments across repositories. Django migrations run before updating the web, Celery, and MCP processes.

Run `bash /root/easy/go_backend/deploy/vps.sh status` to see the local probes.
