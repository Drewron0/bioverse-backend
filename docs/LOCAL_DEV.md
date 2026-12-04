# Running BioVerse locally (without touching production)

This guide is for a developer setting up the backend, the admin web and the
Flutter app on their own machine for the first time. Follow it in order.
Every step uses **local** services only: a Postgres container, a SeaweedFS S3
container and an API process started from a folder of your own.

Placeholders like `<local-db-password>` are values you choose. Never copy real
keys from someone else's `.env`, and never commit any `.env` file.

---

## 0. Read this first: the `.env` trap

The API loads configuration from environment variables, and **also** from
`.env`, `../.env` and `../../.env` relative to the folder it runs in
(`internal/platform/config/config.go`). A variable that is already set in the
environment always wins; the files only fill in what is missing.

The `.env` that may sit in the repository root on a team machine can hold
**production** credentials (the production database, the real Xendit key,
the real Resend key). So:

- **Never run `go run ./cmd/api`, `go test`, `goose`, or `adminctl` from the
  repository folder with nothing exported.** `go test ./internal/...` runs
  inside `internal/<pkg>/`, so `../../.env` is the repository root `.env`, and
  the tests would write test users and donations into production.
- **Never run `docker compose up` in the repository folder without
  `--env-file`.** Compose reads `./.env` automatically to fill
  `${DB_PASSWORD}`, `${XENDIT_SECRET_KEY}` and so on.
- Note that `APP_ENV=development` in a `.env` does not mean the database in it
  is a development database. Check `DATABASE_URL`, not `APP_ENV`.

The safe pattern, used throughout this guide:

1. Keep a separate folder for local runs, for example `~/bioverse-local/`
   (outside the repository).
2. Put a **local** `.env` there (section 3).
3. Before any command that touches the database, export that file into your
   shell (`env.sh`, section 4) and check `DATABASE_URL` points at
   `127.0.0.1:5434`.

Because exported variables win, the repository `.env` can then only add keys
your local file does not define (and none of those reach a database or a
payment provider).

---

## 1. Prerequisites

| Tool | Notes |
| --- | --- |
| Go (version in `go.mod`) | `go version` |
| Docker Desktop | Compose v2 (`docker compose version`) |
| goose | `go install github.com/pressly/goose/v3/cmd/goose@latest` |
| sqlc 1.31.1 | only if you change `db/queries` (`sqlc version`) |
| Flutter + Android SDK | for the app (`adb` on PATH) |
| Node.js | for the admin web |

Ports used below: Postgres **5434**, S3 **9000**, API **8090**.
They are picked to avoid ports that are often already taken on dev machines:
5432 (a local Postgres or Supabase), 8080/8081 (other dev servers, Supabase
tooling). If one of them is busy on your machine, pick another and change it
everywhere in this guide.

---

## 2. Start Postgres and SeaweedFS

Create your local folder and two small files in it.

`~/bioverse-local/compose.env` (only used by `docker compose`):

```dotenv
DB_NAME=bioverse
DB_USER=bioverse
DB_PASSWORD=<local-db-password>
DB_PORT=5434
```

`~/bioverse-local/s3.json` (SeaweedFS S3 identities):

```json
{
  "identities": [
    {
      "name": "local",
      "credentials": [{ "accessKey": "<local-s3-access-key>", "secretKey": "<local-s3-secret-key>" }],
      "actions": ["Admin", "Read", "Write", "List", "Tagging"]
    },
    {
      "name": "anonymous",
      "actions": ["Read:bioverse-media/content_assets/*", "Read:bioverse-media/field_evidence/*"]
    }
  ]
}
```

The `anonymous` identity makes admin uploads (project images in
`content_assets/`, milestone photos in `field_evidence/`) publicly readable,
which is what the apps expect. Avatars and mission proofs stay private.
Keep the trailing `/*`: without it SeaweedFS answers 403 to anonymous reads.
Restart the container (`docker restart bioverse-s3`) after editing `s3.json`.

### Postgres (docker compose, only the `postgres` service)

From the repository folder:

```bash
docker compose -p bioverse-local --env-file ~/bioverse-local/compose.env up -d postgres
```

- `-p bioverse-local` gives the project an explicit name, so its volume is
  `bioverse-local_bioverse_pgdata` and it never mixes with another checkout.
- `--env-file` replaces the automatic `./.env` lookup, so the production
  values in the repository `.env` are not used.
- Only start `postgres`. Do not start the `minio`/`minio-init` services (the
  MinIO images are no longer pullable) and do not start `api`/`worker` from
  compose (they would also need the env file and you lose `go run` speed).

Check it: `docker ps` shows `bioverse-postgres` with `0.0.0.0:5434->5432/tcp`.

### SeaweedFS (S3 on port 9000)

MinIO images can no longer be pulled, so use SeaweedFS, which speaks the same
S3 API:

```bash
docker run -d --name bioverse-s3 --restart unless-stopped \
  -p 9000:8333 \
  -v ~/bioverse-local/s3.json:/etc/seaweedfs/s3.json \
  -v bioverse-local_s3data:/data \
  chrislusf/seaweedfs server -s3 -s3.config=/etc/seaweedfs/s3.json -dir=/data
```

On Windows Git Bash use an absolute Windows path for the bind mount, e.g.
`-v "C:/Users/<you>/bioverse-local/s3.json:/etc/seaweedfs/s3.json"`.

Create the bucket once:

```bash
echo "s3.bucket.create -name bioverse-media" | docker exec -i bioverse-s3 weed shell
echo "s3.bucket.list" | docker exec -i bioverse-s3 weed shell   # should list bioverse-media
```

---

## 3. The local API `.env`

`~/bioverse-local/.env`:

```dotenv
APP_NAME=BioVerse Local
APP_ENV=development
PORT=8090
LOG_LEVEL=info
# Browser origins allowed by CORS (see "CORS" below)
ALLOWED_ORIGINS=http://localhost:5173,http://localhost:3000

DATABASE_URL=postgres://bioverse:<local-db-password>@127.0.0.1:5434/bioverse?sslmode=disable

# Any long random strings (e.g. `openssl rand -hex 32`); APP_ENCRYPTION_KEY must be 64 hex chars
JWT_SECRET=<random-64-chars>
JWT_ACCESS_EXPIRY=15m
JWT_REFRESH_EXPIRY=168h
APP_ENCRYPTION_KEY=<64-hex-chars>
HMAC_SECRET=<random-32-chars>

STORAGE_ENDPOINT=http://127.0.0.1:9000
STORAGE_ACCESS_KEY=<local-s3-access-key>
STORAGE_SECRET_KEY=<local-s3-secret-key>
STORAGE_BUCKET_NAME=bioverse-media
STORAGE_REGION=us-east-1
STORAGE_USE_SSL=false

# A key ending in "_placeholder" is never sent to Xendit: checkout returns a
# mock invoice (with a QRIS payload and a virtual account number) instead.
XENDIT_SECRET_KEY=xnd_development_placeholder
XENDIT_WEBHOOK_TOKEN=webhook_verification_token_placeholder
# Enables POST /v1/webhooks/xendit/simulate-paid (forced off outside development)
ALLOW_SIMULATE_PAID=true

GOOGLE_CLIENT_ID=
RESEND_API_KEY=
EMAIL_FROM=BioVerse <onboarding@resend.dev>
FCM_CREDENTIALS_JSON_PATH=
# Empty: mission photos use the stub CV verifier
CV_SERVICE_URL=
CV_FALLBACK_AUTO_APPROVE=true
```

Keep **every** key in this file, even empty ones: an exported empty value
still counts as "set", so the repository `.env` cannot fill it in. In
particular `CV_SERVICE_URL=` and `RESEND_API_KEY=` must be present and empty.

---

## 4. `env.sh`: export the local `.env` into your shell

`~/bioverse-local/env.sh`:

```bash
# Source me: exports every KEY=value from the .env next to this file
# (values may contain spaces or <>, so no `export $(cat .env)` tricks).
while IFS= read -r line; do
  case "$line" in [A-Z_]*=*) export "${line%%=*}=${line#*=}";; esac
done < "$(dirname "${BASH_SOURCE[0]}")/.env"
```

Use it in the **same command** as anything that touches the database, and
check the target before running:

```bash
source ~/bioverse-local/env.sh && echo "${DATABASE_URL##*@}"
# must print 127.0.0.1:5434/bioverse?sslmode=disable
```

---

## 5. Migrations and seed data

Seed data (currencies, demo projects, missions, B2B demo company...) lives in
the migrations themselves (`00013_seeds.sql`, `00015`-`00017`), so one command
creates the schema and the demo data:

```bash
cd <repo>
source ~/bioverse-local/env.sh && echo "${DATABASE_URL##*@}" \
  && goose -dir db/migrations postgres "$DATABASE_URL" up
goose -dir db/migrations postgres "$DATABASE_URL" status   # all "Applied"
```

When you pull new migrations, run `up` again. A migration that adds a column
to a table read with `SELECT *` / `RETURNING *` breaks an **older** API binary
that is still running, so restart the API (section 6) right after migrating.

---

## 6. Run the API (from your local folder)

Build in the repository, run in the local folder:

```bash
cd <repo> && go build -o ~/bioverse-local/bioverse-api ./cmd/api
cd ~/bioverse-local && source ./env.sh && ./bioverse-api
# (Windows: -o ~/bioverse-local/bioverse-api.exe, then ./bioverse-api.exe)
```

Running from `~/bioverse-local` means `.env` is the local one and `../.env`
/ `../../.env` are outside the repository. Check it:

```bash
curl http://localhost:8090/v1/health
curl "http://localhost:8090/v1/app/catalog/exchange-rate"
```

The first log lines show `env=development port=8090` and
`CV_SERVICE_URL is not set; using StubCVVerifier`.

The worker (`cmd/worker`) is only needed for scheduled jobs (expiring unpaid
donations, subscription billing); build and run it the same way if you need it.

### Tests

Most service tests talk to a real database. Always:

```bash
cd <repo>
source ~/bioverse-local/env.sh && echo "${DATABASE_URL##*@}" && go test -count=1 ./...
```

### CORS (`ALLOWED_ORIGINS`)

Browsers (admin web, B2B web, Flutter web) can only call the API from origins
listed in `ALLOWED_ORIGINS` (comma separated, exact `scheme://host:port`, no
path). One `*` inside an entry is a wildcard, e.g. `http://localhost:*`
allows any local port (handy for `flutter run -d chrome`).

| `APP_ENV` | `ALLOWED_ORIGINS` unset | bare `*` |
| --- | --- | --- |
| development | `http://localhost:3000,5173,8080` | allowed |
| staging / production | **no** browser origin | refused at startup |

So the admin web dev server (Vite, `http://localhost:5173`) works locally by
default, while production only allows what it lists explicitly. Do **not** add
`http://localhost:...` to the production value; point your local admin web at
your local API instead. Mobile apps are not affected by CORS.

---

## 7. Create an admin

There is no API to create admins; use `adminctl` (it connects to
`DATABASE_URL`, so export the local env first):

```bash
cd <repo>
source ~/bioverse-local/env.sh && echo "${DATABASE_URL##*@}" \
  && go run ./cmd/adminctl create --email admin@bioverse.local --name "Local Admin" --role super_admin
```

It asks for the password without echo (at least 12 characters). Roles:
`super_admin`, `operations`, `finance`, `content`, `support`.
`adminctl unlock --email ...` clears a lockout, `adminctl reset-mfa --email ...`
removes MFA.

Log in from the admin web, or:

```bash
curl -X POST http://localhost:8090/v1/admin/auth/login \
  -H "Content-Type: application/json" \
  -d '{"email":"admin@bioverse.local","password":"<your-admin-password>"}'
```

---

## 8. Pay for a donation locally (simulate-paid)

With the placeholder Xendit key, `POST /v1/app/donations/checkout` returns a
mock invoice (QRIS payload, VA number, a `checkout-staging.xendit.co/web/mock-...`
URL that does not open a real payment page). Nobody will ever call the
webhook, so mark it paid yourself:

```bash
curl -X POST http://localhost:8090/v1/webhooks/xendit/simulate-paid \
  -H "Content-Type: application/json" \
  -d '{"donation_id":"<donation-uuid-from-checkout>"}'
```

This runs the same fulfilment as a real paid webhook (coral fragments are
allocated, mangrove/tree units appear in "my units", points are spent).
The route only exists when `APP_ENV=development` and `ALLOW_SIMULATE_PAID=true`.

---

## 9. Android emulator

The emulator's `localhost` is the emulator itself. Forward the API and the S3
port to your machine:

```bash
adb reverse tcp:8090 tcp:8090
adb reverse tcp:9000 tcp:9000   # images stored as http://127.0.0.1:9000/... / localhost:9000
adb reverse --list
```

`adb reverse` is lost when the emulator restarts; run it again.

Run or build the app against the local API:

```bash
cd <flutter-app>
flutter run --dart-define=API_BASE_URL=http://localhost:8090/v1
flutter build apk --release --dart-define=API_BASE_URL=http://localhost:8090/v1
```

Without `--dart-define=API_BASE_URL=...` the app falls back to the
**production** API (`lib/core/config/env.dart`), so always pass it for local
work. Register a fresh test user in the app; do not sign in with real accounts.

---

## 10. Common errors

| Symptom | Cause / fix |
| --- | --- |
| `bind: address already in use` on 5432, 8080 or 8081 | Another Postgres, Supabase or dev server owns it. This guide uses 5434 / 8090 / 9000; change `DB_PORT` / `PORT` if those are taken too. |
| Tests or adminctl created rows you cannot find locally | They ran against the database in the repository `.env`. You forgot `source env.sh`, or ran from a shell where it was not sourced. Check `echo ${DATABASE_URL##*@}` first, every time. |
| `docker compose up` started `bioverse-minio` / pulled `minio/minio` and failed | You ran compose without a service name. Use `... up -d postgres` and SeaweedFS from section 2. |
| Compose used the wrong DB password / your volume has another password | Compose read `./.env` (no `--env-file`), or the volume was created with an older password. Use `--env-file`; to start over: `docker compose -p bioverse-local down -v` (deletes local data). |
| Checkout fails with Xendit `401` | Old binary: a placeholder key was sent to Xendit as a real key. Fixed: keys ending in `_placeholder` now use the mock invoice. Rebuild the API and make sure `XENDIT_SECRET_KEY` ends in `_placeholder`. |
| `404` on `/v1/webhooks/xendit/simulate-paid` | `ALLOW_SIMULATE_PAID` is not `true`, or `APP_ENV` is not `development`. |
| Browser: `blocked by CORS policy` | Add the exact origin (scheme, host and port, no trailing path) to `ALLOWED_ORIGINS` and restart the API. |
| Images do not load in the emulator | Missing `adb reverse tcp:9000 tcp:9000`, or the object is not under `content_assets/` / `field_evidence/` (only those are public). |
| Uploads fail with `AccessDenied` / signature errors | `STORAGE_ACCESS_KEY` / `STORAGE_SECRET_KEY` do not match `s3.json`, or `STORAGE_ENDPOINT` is not `http://127.0.0.1:9000`. |
| Admin unit list or field media `500` right after migrating | An older API binary is still running against the new schema. Rebuild and restart it. |
| `failed to connect to db` in tests | The Postgres container is not running (`docker start bioverse-postgres`). |
