# Ticket Booking System

A RESTful ticket booking and event operations platform written in Go. It provides attendee booking, payment simulation, organizer and staff management, POS sales, QR ticket validation, payouts, and dashboards.

## Highlights

- JWT-based authentication with access and refresh tokens
- Attendee, organizer, admin, POS, and scanner roles
- Event publishing, ticket types, inventory, bookings, and booking expiry
- QR ticket generation and exactly-once ticket redemption
- Point-of-sale sales with idempotency keys
- Organizer payout accounts and payout approval workflow
- PostgreSQL persistence, GORM auto-migrations, and transactional services
- Swagger UI and an OpenAPI 3 specification
- Unit and integration tests

## Technology Stack

- **Language:** Go 1.25
- **HTTP:** Gin
- **Database:** PostgreSQL 17
- **ORM:** GORM
- **Authentication:** JWT and bcrypt
- **Configuration:** Environment variables with optional `.env` loading
- **API specification:** OpenAPI 3 / Swagger UI

## Architecture

The project uses a layered structure:

```text
cmd/api       Application entry point and dependency wiring
cmd/seed      Initial administrator account seeding
internal/
  application/  Use cases and application services
  config/       Environment configuration
  delivery/http/ HTTP handlers, routes, middleware, and responses
  domain/       Entities, enums, repository interfaces, and domain errors
  infrastructure/
    persistence/ PostgreSQL connection, migrations, and repositories
    security/     JWT, password hashing, and payout encryption
    services/     QR and token generation
docs/
  openapi.yaml  API specification
tests/
  integration/  PostgreSQL-backed integration tests
```

The API is organized around authentication, organizers, events, bookings, payments, tickets, staff, POS, check-in, finance, and dashboards.

## Prerequisites

- Go 1.25 or newer
- Docker and Docker Compose
- PostgreSQL client tools are optional when using Docker

## Quick Start

### 1. Start PostgreSQL

```bash
docker compose up -d postgres
```

Docker starts PostgreSQL 17 on port `5433` with:

- Database: `ticket_booking`
- User: `ticket_user`
- Password: `ticket_password`

### 2. Configure the application

Copy the example environment file:

```bash
cp .env.example .env
```

Update at least these secrets in `.env`:

```dotenv
DB_PASSWORD=ticket_password
JWT_SECRET=replace-with-a-secret-that-is-at-least-32-characters
PAYOUT_ENCRYPTION_KEY=replace-with-a-random-key-of-at-least-32-characters
```

The example database settings work with Docker Compose:

```dotenv
APP_ENV=development
APP_PORT=8080

DB_HOST=localhost
DB_PORT=5433
DB_USER=ticket_user
DB_PASSWORD=ticket_password
DB_NAME=ticket_booking
DB_SSLMODE=disable

JWT_ISSUER=brothers-it-ticketing
ACCESS_TOKEN_TTL=15m
REFRESH_TOKEN_TTL=168h
```

### 3. Run the API

```bash
go run ./cmd/api
```

The server starts on `http://localhost:8080`. On startup it connects to PostgreSQL, runs GORM auto-migrations, applies database constraints, and starts a background booking-expiry worker.

### 4. Verify the server

```bash
curl http://localhost:8080/health
```

Healthy response:

```json
{
  "status": "healthy",
  "database": "connected"
}
```

## API Documentation

When the server is running:

- Swagger UI: http://localhost:8080/docs
- OpenAPI source: http://localhost:8080/docs/openapi.yaml
- Local specification: [docs/openapi.yaml](docs/openapi.yaml)
- Base API path: `http://localhost:8080/api/v1`

Responses normally use `{"data": ...}` for success and `{"error": {"code": "...", "message": "..."}}` for errors.

## Main API Routes

| Area | Endpoints |
| --- | --- |
| Authentication | `POST /auth/register`, `POST /auth/login`, `POST /auth/refresh`, `POST /auth/logout`, `GET /auth/me` |
| Organizers | `POST/GET/PUT /organizers/me`, plus admin create, approval, rejection, suspension, and reinstatement routes |
| Events | `GET/POST /events`, `GET/PATCH /events/:id`, publish/cancel events, and create/list ticket types |
| Bookings | `GET/POST /bookings`, `GET /bookings/:id`, `POST /bookings/:id/cancel` |
| Payments | `POST /bookings/:id/payments`, `POST /payments/:id/simulate` |
| Tickets | `GET /tickets`, `POST /tickets/validate` |
| Staff | Staff creation/listing, activation/deactivation, and event assignments |
| POS | `POST/GET /pos/sales` |
| Finance | Organizer balances, payout accounts, payout requests, and admin payout decisions |
| Dashboard | `GET /dashboard` |

Protected routes require:

```http
Authorization: Bearer <access-token>
```

Use `Idempotency-Key` with `POST /api/v1/pos/sales` to safely retry POS transactions.

## Roles

- `ATTENDEE`: Register, browse events, create/cancel bookings, initiate and simulate payments, and view tickets
- `ORGANIZER`: Manage an organizer profile and events, manage staff and assignments, view sales, and request payouts
- `ADMIN`: Moderate organizers, manage payout decisions, and view administrative data
- `POS`: Record and view point-of-sale sales
- `SCANNER`: Validate and redeem assigned event tickets

POS and scanner accounts are created by organizer/admin workflows rather than through public registration.

## Seed an Administrator

```bash
ADMIN_PHONE=+251911000000 \
ADMIN_PASSWORD='a-strong-password' \
ADMIN_NAME='System Admin' \
go run ./cmd/seed
```

The seed command:

- Requires a phone number of 9–15 digits, optionally starting with `+`
- Requires a password of 8–72 characters
- Creates the account as `ADMIN`
- Leaves an existing phone number unchanged

## Testing

Run unit tests:

```bash
go test ./internal/... ./cmd/...
```

The integration suite uses PostgreSQL. Create the test database:

```bash
docker exec ticket-booking-postgres createdb -U ticket_user ticket_booking_test
```

If the database may already exist, use:

```bash
docker exec ticket-booking-postgres psql -U ticket_user -d postgres -c \
  "SELECT 'CREATE DATABASE ticket_booking_test' WHERE NOT EXISTS
   (SELECT FROM pg_database WHERE datname = 'ticket_booking_test')\gexec"
```

Run all tests:

```bash
TEST_DB_DSN='host=localhost port=5433 user=ticket_user password=ticket_password dbname=ticket_booking_test sslmode=disable' \
go test ./...
```

The test helper migrates the test database and truncates tables between integration test cases. `TEST_DB_DSN` overrides the default DSN shown above.

## Configuration Reference

| Variable | Required | Default | Description |
| --- | --- | --- | --- |
| `APP_ENV` | No | `development` | Set to `production` to enable Gin release mode |
| `APP_PORT` | No | `8080` | HTTP listen port |
| `DB_HOST` | No | `localhost` | PostgreSQL host |
| `DB_PORT` | No | `5432` | PostgreSQL port |
| `DB_USER` | No | `ticket_user` | PostgreSQL user |
| `DB_PASSWORD` | Yes | None | PostgreSQL password |
| `DB_NAME` | No | `ticket_booking` | PostgreSQL database |
| `DB_SSLMODE` | No | `disable` | PostgreSQL SSL mode |
| `JWT_SECRET` | Yes | None | JWT signing secret, minimum 32 characters |
| `JWT_ISSUER` | No | `brothers-it-ticketing` | JWT issuer |
| `ACCESS_TOKEN_TTL` | No | `15m` | Access token lifetime, as a Go duration |
| `REFRESH_TOKEN_TTL` | No | `168h` | Refresh token lifetime, as a Go duration |
| `PAYOUT_ENCRYPTION_KEY` | Yes for API startup | None | Payout account encryption key, minimum 32 characters |
| `TEST_DB_DSN` | No | Test database DSN on `5433` | PostgreSQL DSN used by integration tests |
| `ADMIN_PHONE` | Seed only | None | Initial administrator phone number |
| `ADMIN_PASSWORD` | Seed only | None | Initial administrator password |
| `ADMIN_NAME` | Seed only | `System Admin` | Initial administrator display name |

## Useful Commands

```bash
# Start PostgreSQL
docker compose up -d postgres

# Stop PostgreSQL while preserving its volume
docker compose stop postgres

# Remove the PostgreSQL container and data volume
docker compose down -v

# Run the API
go run ./cmd/api

# Format Go source
gofmt -w ./cmd ./internal ./tests

# Run unit tests
go test ./internal/... ./cmd/...
```

## Security Notes

- Keep `.env`, JWT secrets, payout encryption keys, and database credentials out of source control.
- Use a stable payout encryption key: changing it may prevent existing encrypted account data from being decrypted.
- Use strong, randomly generated secrets in production.
- Configure TLS and restricted database/network access when deploying.