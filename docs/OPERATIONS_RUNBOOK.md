# HRMS Operations Runbook (Deliverable 7)

Audience: the engineer who deploys, monitors and recovers the platform. Commands run from `deploy/` unless noted.

## 1. Architecture

```
                 Internet
                    |  80/443 (TLS, HSTS, CSP, X-Frame-Options DENY, nosniff)
              +-----v------+        files.<domain>  (presigned URLs)
              |  web/Caddy |-------------------------------+
              |  SPA + /api|                               |
              +-----+------+                               |
                    | /api/*                               |
              +-----v------+                         +-----v-----+
              |hrms-gateway|  :8080                  |   MinIO   | :9000 (internal)
              +--+--+--+--++                         +-----------+
   +-------------+  |  |  +--------------+
   v                v  v                 v
hrms-identity   hrms-workforce  hrms-time  hrms-payroll  hrms-operations      hrms-platform
   :8081           :8082          :8083       :8085         :8086            :8084 (worker only)
      \               |             |           |              |                 |
       +--------------+-------------+-----------+--------------+-----------------+
                      |                |                 |
                 PostgreSQL 16     Redis 7            NATS JetStream
                 (RLS per tenant)  (rate limit/jobs)  (outbox events)
```

- One Go module per service; each owns its tables and migrations (`services/<svc>/migrations`). Tenant isolation is PostgreSQL row-level security (`FORCE ROW LEVEL SECURITY`) keyed on `company_id`; the API connects as the non-owner `hrms_app` role.
- Events: services write to a transactional outbox; `hrms-platform` relays to NATS and runs notification consumers and housekeeping.
- Money is integer paise end to end. Files (documents, receipts, payslips, F&F PDFs) are in MinIO and served through short-lived presigned URLs.

### Service code layout (all seven Go services)

Every service follows the same clean / hexagonal vertical layout, so an engineer who has debugged one can debug any of them (rationale: `DECISIONS.md` A10).

```
services/<svc>/
  cmd/server/main.go            entrypoint: boot, config.Load, app.New, serve
  app/app.go                    public facade (used by tests/e2e)
  internal/app/                 composition root (wires repositories, domain, handlers)
  internal/config/              typed startup config, validated before the service listens
  internal/domain/<context>/    business rules, no SQL / pgx / Gin
  internal/repository/postgres/ all SQL, run inside tenant (RLS) transactions
  internal/transport/http/      Gin routers and handlers
```

Where to look: a wrong HTTP status or payload -> `transport/http`; a business rule (state machine, limits, eligibility) -> `domain/<context>`; a data or RLS problem -> `repository/postgres` (and the migration under `migrations/`). `hrms-payroll` adds `domain/engine` (pure salary and tax maths) and `internal/render` (PDF).

**Startup validation.** Each service validates its configuration before it listens and exits non-zero with every problem listed at once (for `hrms-payroll`: database URL, Redis address, JWT secret of at least 32 characters, NATS URL and stream, a 32-byte `FIELD_ENCRYPTION_KEY` (required in production), MinIO endpoint, credentials and bucket, presign TTL up to 7 days). A container that restarts in a loop right after a config change is almost always this check: read `docker logs <container>` for the list.

### Port map

| Service | Container port | Published (dev) | Published (prod) |
|---|---|---|---|
| web (Caddy) | 80, 443 | - | **80, 443** |
| hrms-gateway | 8080 | `${HTTP_PORT:-8080}` | none |
| hrms-identity / workforce / time / platform / payroll / operations | 8081 / 8082 / 8083 / 8084 / 8085 / 8086 | none | none |
| PostgreSQL / Redis | 5432 / 6379 | none | none |
| NATS (client / monitor) | 4222 / 8222 | none | none |
| MinIO (S3 / console) | 9000 / 9001 | `127.0.0.1:9000` | none (via `files.<domain>`) |
| mailhog (dev profile) | 8025 | 8025 | not deployed |

## 2. Deploy

Prerequisites: Docker 24+ with Compose v2.24+, DNS records for `SITE_DOMAIN` and `FILES_DOMAIN` pointing at the host, ports 80/443 open.

```bash
cp .env.example .env          # replace every CHANGE_ME; add the production overlay variables
docker compose -f docker-compose.yml -f docker-compose.prod.yml --env-file .env up -d --build
docker compose -f docker-compose.yml -f docker-compose.prod.yml ps
curl -fsS https://$SITE_DOMAIN/healthz
```

Migrations run automatically (`migrate-*` one-shot containers) before the services start, in order identity -> workforce -> time -> payroll -> operations. On first boot the bootstrap platform administrator is created and is forced to change the password at first login.

## 3. Environment variable reference

| Variable | Purpose | Notes |
|---|---|---|
| `APP_ENV` | `development` / `staging` / `production` | prod overlay forces `production` + `GIN_MODE=release` |
| `LOG_LEVEL` | log verbosity | `info` in production |
| `PUBLIC_URL` | public base URL (links in e-mail) | `https://<SITE_DOMAIN>` |
| `CORS_ALLOWED_ORIGINS` | exact browser origins | no wildcard; same origin as the SPA |
| `SITE_DOMAIN`, `FILES_DOMAIN`, `ACME_EMAIL` | TLS proxy hostnames and ACME contact | prod overlay |
| `POSTGRES_DB`, `POSTGRES_OWNER_USER/PASSWORD` | DB name; owner runs migrations | |
| `HRMS_APP_DB_PASSWORD` | password of the RLS-bound `hrms_app` role | rotate with `ALTER ROLE` + restart |
| `REDIS_PASSWORD` | Redis auth | |
| `MINIO_ROOT_USER/PASSWORD`, `MINIO_BUCKET` | object storage credentials / bucket | |
| `MINIO_PUBLIC_ENDPOINT`, `MINIO_PUBLIC_USE_SSL` | host used inside presigned URLs | `FILES_DOMAIN`, `true` |
| `JWT_SECRET` | signs access tokens | `openssl rand -base64 48`; rotating logs everyone out |
| `FIELD_ENCRYPTION_KEY` | encrypts PAN/bank/ID fields | `openssl rand -base64 32`; **never lose or rotate without a re-encrypt plan** |
| `TOTP_ENFORCED_ROLES` | roles that must use 2FA | default `PLATFORM_ADMIN,COMPANY_ADMIN` |
| `LOGIN_RATE_PER_MINUTE` | `/auth/login` limit per IP | default 10 |
| `TRUSTED_PROXIES` | CIDRs whose `X-Forwarded-For` is trusted | private ranges |
| `BOOTSTRAP_PLATFORM_ADMIN_*` | first platform admin (created once) | remove the password after first login |
| `SMTP_*`, `PLATFORM_OPS_EMAIL` | outbound mail; empty host disables e-mail | |
| `BACKUP_DIR`, `BACKUP_RETENTION_DAYS` | used by `scripts/backup.sh` | default `/var/backups/hrms`, 14 |

## 4. Migrations and rollback

- Forward: automatic on `up`. To run by hand: `docker compose run --rm migrate-payroll` (each service has its own `schema_migrations_<service>` table).
- Pre-deploy: take a backup (section 6). Releases that include migrations must be deployed with a fresh dump.
- Roll back application only (no schema change): `git checkout <previous-tag>` then `up -d --build`.
- Roll back a migration: `docker run --rm --network hrms_backend -v ../services/<svc>/migrations:/migrations:ro migrate/migrate:v4.18.1 -path=/migrations -database "postgres://<owner>:<pw>@postgres:5432/<db>?sslmode=disable&x-migrations-table=schema_migrations_<svc>" down 1`. Only do this when the matching `.down.sql` is non-destructive; otherwise restore the pre-deploy dump (section 6).
- Never edit an applied migration; add a new numbered pair.

## 5. Monitoring

| Check | Command / URL | Healthy |
|---|---|---|
| Container health | `docker compose ps` | all `healthy`; migrate-* `exited (0)` |
| Gateway | `GET /healthz` | 200 `{"status":"ok"}` |
| NATS JetStream | `docker compose exec nats wget -qO- http://localhost:8222/jsz?streams=1` | streams present, no growing `num_pending` |
| Outbox backlog (worker lag) | `SELECT count(*) FROM outbox_events WHERE published_at IS NULL AND failed_at IS NULL;` | near 0; sustained growth = `hrms-platform` down or NATS unreachable |
| Worker logs | `docker compose logs -f hrms-platform hrms-time` | no repeating errors; attendance monitor and accrual jobs log each tick |
| Attendance 24 h job | `docker compose logs hrms-time \| grep -i auto` | sessions past the deadline are closed as `AUTO_ABSENT` |
| Disk | `docker system df`, `df -h /var/lib/docker $BACKUP_DIR` | > 20 % free |
| Certificates | `docker compose logs web \| grep -i certificate` | Caddy renews ~30 days before expiry |
| Login abuse | gateway/identity logs for `429` | spikes = credential stuffing; consider firewall rules |

Logs are JSON with a `request_id`; every API error body returns the same id, so a user report maps to one log trace.

## 6. Backup and restore

Backups: `scripts/backup.sh` writes `db/hrms-<UTC>.dump` (custom format, compression 9, with `.sha256`) and mirrors the bucket to `minio/<bucket>`, then deletes dumps older than `BACKUP_RETENTION_DAYS`. Schedule it nightly and copy `BACKUP_DIR` off-host (object storage, another region).

```
0 2 * * *  /opt/hrms/deploy/scripts/backup.sh >> /var/log/hrms-backup.log 2>&1
```

Restore (also the **drill** - run quarterly on a staging host):

1. `scripts/restore.sh /var/backups/hrms/db/hrms-<stamp>.dump --with-files` (prompts for the DB name; `--yes` skips the prompt).
2. The script verifies the checksum, stops the app services, runs `pg_restore --clean --if-exists`, mirrors files back, restarts the services.
3. Verify: `GET /healthz`; log in as a company admin; open Payroll -> Payroll Runs (counts match); open a payslip PDF and an uploaded document (proves MinIO + keys); run a payroll **preview** for the open month.
4. Record the elapsed time (RTO) and the age of the dump (RPO) in your drill log. Target: RPO <= 24 h, RTO <= 1 h.

Disaster recovery on a new host: install Docker, restore `.env` (from the secrets vault), copy `BACKUP_DIR`, `up -d postgres minio`, then `restore.sh ... --with-files`, then `up -d`.

## 7. Routine operations

- **Upgrade**: backup -> `git pull` -> `docker compose -f ... up -d --build` -> health checks -> smoke test (log in, dashboard, payroll preview). Compose keeps old containers until new ones are healthy per service.
- **Add a company**: companies self-register at `/signup`; a platform administrator approves them under Platform -> Company Approvals (default leave types are seeded by event).
- **Unlock / reset a user**: Company admin -> Users & Roles (`unlock`, `reset password`); every session of that user is revoked.
- **Payroll month-end**: Preview -> Create draft -> review warnings -> Process -> Lock (payslips generated and mailed) -> Mark paid. A locked run cannot change; corrections flow through arrears in the next run.
- **Rotate secrets**: `HRMS_APP_DB_PASSWORD` (`ALTER ROLE hrms_app PASSWORD ...` then restart services), `JWT_SECRET` (restart; users re-login), `MINIO_ROOT_*`, `REDIS_PASSWORD`. Do not rotate `FIELD_ENCRYPTION_KEY` without re-encrypting stored values.

## 8. Troubleshooting

| Symptom | Likely cause | Action |
|---|---|---|
| Users cannot sign in, `429` | login rate limit (10/min/IP; shared NAT) | raise `LOGIN_RATE_PER_MINUTE` or wait one minute |
| Login works, API returns CORS errors | `CORS_ALLOWED_ORIGINS` differs from the SPA origin | set the exact `https://<SITE_DOMAIN>` and restart gateway + services |
| Documents / payslip PDFs fail to open | `MINIO_PUBLIC_ENDPOINT` / `FILES_DOMAIN` wrong or DNS missing | fix the variable, `up -d`, check `files.<domain>` certificate |
| E-mails missing | `SMTP_HOST` empty or blocked | set SMTP variables; check `hrms-platform` logs |
| Attendance not auto-closing | `hrms-time` unhealthy | `docker compose logs hrms-time`; restart |
| Events not arriving (approvals, notifications) | NATS or `hrms-platform` down; outbox backlog | restart `nats` then `hrms-platform`; backlog drains automatically |
| `migrate-*` exits non-zero | dirty migration | inspect `schema_migrations_<svc>`; fix forward or restore the pre-deploy dump |

## 9. Security checklist

- [ ] `.env` is not in git, mode `600`, secrets generated with `openssl rand`; none are default values.
- [ ] Only ports 80/443 are reachable from the internet (`docker compose ps`, firewall); PostgreSQL, Redis, NATS, MinIO console are internal.
- [ ] `APP_ENV=production`, `GIN_MODE=release`; `CORS_ALLOWED_ORIGINS` is the exact SPA origin.
- [ ] HSTS, CSP, `X-Frame-Options: DENY`, `X-Content-Type-Options: nosniff` present (`curl -sI https://<SITE_DOMAIN>`).
- [ ] 2FA enabled for platform and company admins (`TOTP_ENFORCED_ROLES`).
- [ ] Bootstrap admin password changed; `BOOTSTRAP_PLATFORM_ADMIN_PASSWORD` removed from `.env`.
- [ ] Services run read-only, `cap_drop: ALL`, `no-new-privileges`; edge container holds no datastore secrets.
- [ ] Backups run nightly, are copied off-host, and a restore drill has passed in the last quarter.
- [ ] `FIELD_ENCRYPTION_KEY` and `JWT_SECRET` are stored in a vault separate from the backups.
- [ ] Audit log (Company admin -> Audit Log) is reviewed; downloads of statutory reports are recorded there.
- [ ] OS and base-image updates are applied monthly (`docker compose pull && up -d --build`).
