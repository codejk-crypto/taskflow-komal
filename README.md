# TaskFlow — Backend

A minimal but complete task management REST API built in **Go**.

---

## 1. Overview

TaskFlow lets users register, log in, create projects, add tasks to those projects, and assign tasks to themselves or others.

**Tech stack**

| Layer       | Technology                                                   |
|-------------|--------------------------------------------------------------|
| Language    | Go 1.22                                                      |
| Router      | [chi v5](https://github.com/go-chi/chi)                      |
| Database    | PostgreSQL 16                                                |
| Driver      | [pgx v5](https://github.com/jackc/pgx) (via `database/sql`) |
| Migrations  | [golang-migrate v4](https://github.com/golang-migrate/migrate) — embedded in binary via `go:embed` |
| Auth        | JWT (HS256, 24 h expiry) · bcrypt cost 12 for passwords     |
| Logging     | stdlib `log/slog` (structured JSON)                          |
| Containers  | Docker (multi-stage build) + Docker Compose                  |

---

## 2. Architecture Decisions

**Layered, package-per-resource structure** — `auth`, `project`, and `task` packages each own their handler and repository. This keeps the dependency graph flat and makes it easy to read, test, or replace any one slice without touching others.

**`database/sql` over pgx directly** — Using the standard library interface keeps handler code portable and makes mocking in tests straightforward. The pgx stdlib adapter is transparent.

**Embedded migrations** — `go:embed` bakes the SQL files into the binary at compile time, so the Docker image is truly self-contained (no mounted volumes or init scripts needed). Migrations run automatically on startup before the HTTP server binds.

**No service layer** — For a project of this scope a handler → repository pattern is the right abstraction. Adding a service layer would be indirection without benefit; the business logic that exists lives clearly in the handlers.

**Dynamic PATCH with `map[string]json.RawMessage`** — Distinguishing "field not sent" from "field set to null" (e.g., clearing an assignee) requires parsing the raw JSON map rather than decoding into a struct. This is intentional and follows standard REST semantics.

**Retry loop on DB connect** — Docker Compose starts the API container and Postgres at nearly the same time. A simple retry loop (10 × 2 s) avoids needing a separate entrypoint wrapper script while keeping the compose file clean.

**What I intentionally left out** — HTTPS (TLS termination belongs at the load-balancer / reverse proxy layer in production), refresh tokens (out of scope for this assignment), and a metrics endpoint. Rate limiting is listed as a seed task to show I know where it would go.

---

## 3. Running Locally

**Prerequisites:** Docker and Docker Compose only — no local Go installation needed.

```bash
git clone https://github.com/komalj/taskflow-komal
cd taskflow-komal

cp .env.example .env          # review defaults — they work out of the box

docker compose up --build
```

The API will be available at **http://localhost:8080** once both services are healthy (typically ~15 seconds on first run while Postgres initialises and migrations apply).

To run in the background:

```bash
docker compose up --build -d
docker compose logs -f api    # tail logs
```

To tear everything down (including the Postgres volume):

```bash
docker compose down -v
```

---

## 4. Running Migrations

Migrations run **automatically on container start** — no manual step required.

If you want to run them outside of Docker (e.g. against a local Postgres):

```bash
cd backend
DATABASE_URL="postgres://taskflow:secret@localhost:5432/taskflow?sslmode=disable" \
JWT_SECRET="any-string" \
go run ./cmd/server
```

The server will apply all pending migrations then start serving.

To run migrations standalone with the `migrate` CLI:

```bash
migrate -path backend/internal/database/migrations \
        -database "postgres://taskflow:secret@localhost:5432/taskflow?sslmode=disable" \
        up
```

---

## 5. Test Credentials

A seed user and sample data are created automatically by migration `000004_seed_data`.

```
Email:    test@example.com
Password: password123
```

The seed data also includes one project ("Demo Project") with three tasks covering all three statuses (`done`, `in_progress`, `todo`).

---

## 6. API Reference

Import `taskflow.postman_collection.json` into Postman. The collection:

- Sets the `token` collection variable automatically after Register or Login.
- Sets `projectId` and `taskId` variables after Create requests so subsequent requests work without manual copying.
- Includes a dedicated **Error Cases** folder covering 400, 401, and 404 scenarios.

### Quick reference

| Method | Path | Auth | Description |
|--------|------|------|-------------|
| `POST` | `/auth/register` | — | Create account; returns JWT |
| `POST` | `/auth/login` | — | Authenticate; returns JWT |
| `GET` | `/projects` | ✓ | List projects user owns or is assigned tasks in |
| `POST` | `/projects` | ✓ | Create a project |
| `GET` | `/projects/:id` | ✓ | Get project + all its tasks |
| `PATCH` | `/projects/:id` | ✓ (owner) | Update name/description |
| `DELETE` | `/projects/:id` | ✓ (owner) | Delete project and tasks |
| `GET` | `/projects/:id/tasks` | ✓ | List tasks (`?status=`, `?assignee=`, `?page=`, `?limit=`) |
| `POST` | `/projects/:id/tasks` | ✓ | Create task |
| `GET` | `/projects/:id/stats` | ✓ | Task counts by status and assignee *(bonus)* |
| `PATCH` | `/tasks/:id` | ✓ (owner or creator) | Partial update |
| `DELETE` | `/tasks/:id` | ✓ (owner or creator) | Delete task |

**Error shape** — all errors return `Content-Type: application/json`:

```json
{ "error": "not found" }

{ "error": "validation failed", "fields": { "email": "is required" } }
```

**Status codes used correctly:**
- `400` validation / bad input
- `401` missing or invalid JWT
- `403` valid JWT but wrong user (e.g. not the project owner)
- `404` resource doesn't exist

---

## 7. Integration Tests (bonus)

Tests live in `backend/integration_test/api_test.go` and require a running PostgreSQL instance.

```bash
# Start just Postgres (or use the full compose stack).
docker compose up -d postgres

TEST_DATABASE_URL="postgres://taskflow:secret@localhost:5432/taskflow?sslmode=disable" \
    go test ./integration_test/... -v
```

The test suite covers: register (happy path, missing fields, duplicate email), login (happy path, wrong password), project create + list, and task create + list — 7 test cases in total.

---

## 8. What You'd Do With More Time

**Shortcuts taken:**

- The `PATCH /projects/:id` update query uses a `CASE WHEN $3::boolean` pattern to handle nullable description updates cleanly in SQL without a dynamic query builder — it works but reads a bit oddly; a query builder or explicit partial update logic would be cleaner.
- No refresh token flow — the 24 h JWT is fine for a demo but a production app needs token rotation.
- Integration tests clean up by `DELETE FROM tasks/projects/users` rather than using database transactions with rollback — simpler to write but slower if the test suite grows.

**With more time I'd add:**

- **Refresh tokens** with a `refresh_tokens` table and revocation support.
- **Rate limiting** on `/auth/*` endpoints (token-bucket per IP) to prevent brute-force attacks.
- **Testcontainers** in the integration test suite so tests are fully self-contained with no external dependency.
- **OpenTelemetry** tracing so each request carries a trace ID through DB calls.
- **Input sanitisation middleware** to strip control characters and enforce maximum body size.
- **A proper query builder** (e.g. `squirrel`) to replace the handful of places where dynamic SQL is built with `fmt.Sprintf`.
- **`EXPLAIN ANALYSE`-backed index review** — the current indexes are reasonable but a real workload might reveal missing composite indexes (e.g. `(project_id, status)`).
