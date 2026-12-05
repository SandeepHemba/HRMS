# hrms-platform
Isolated HRMS workspace. Stack: Go/Gin/sqlc/pgx · Postgres · Redis · NATS · MinIO · React/TS/Vite/Tailwind · Python (scripts only) · Docker.
Docs: `docs/ENGINEERING_CONVENTIONS.md` · `docs/DECISIONS.md` · `docs/DATABASE_DESIGN.md` · `docs/PROJECT_PLAN.md` · `docs/API.md`

Layout (service-oriented monorepo; one Go module per service, see `docs/API.md`):
```
services/
  hrms-gateway/     single public entry: routing, CORS, secure headers, request id
  hrms-identity/    auth, TOTP, sessions, company onboarding and approval
  hrms-workforce/   org masters, employees
  hrms-time/        attendance, leave (+ monitor, accrual, default-leave-type jobs)
  hrms-platform/    outbox relay, notification consumers, housekeeping
  hrms-web/         React frontend (auth, masters, employees, attendance, leave, payroll)
shared/             libraries every service imports (config, db, middleware, outbox, ...)
tests/              cross-service integration tests (gateway + all services)
deploy/  docs/  scripts/  frontend/ (legacy placeholder)
```
`make build | vet | test | test-all | up | down` from the repository root.
