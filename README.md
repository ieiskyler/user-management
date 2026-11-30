# Go User Management API

A RESTful User Management API built with Go, Gin, GORM, and PostgreSQL.

The API supports:

- User registration
- User login
- Password hashing with bcrypt
- JWT authentication
- Protected user listing
- Unit and integration tests

## Technology Stack

- Go 1.26+
- Gin
- GORM
- PostgreSQL
- JWT
- bcrypt
- SQLite for integration tests

## Project Structure

```text
user-management/
├── cmd/
│   └── api/
│       ├── main.go
│       └── main_test.go
├── docs/
│   └── UAT/
│       └── UAT_Login_Rate_Limiter.xlsx
├── internal/
│   ├── config/
│   │   ├── auth.go
│   │   ├── auth_test.go
│   │   ├── database.go
│   │   ├── database_test.go
│   │   ├── database_pool.go
│   │   ├── database_pool_test.go
│   │   ├── rate_limiter.go
│   │   └── rate_limiter_test.go
│   ├── handler/
│   │   ├── auth_handler.go
│   │   ├── auth_handler_test.go
│   │   ├── user_handler.go
│   │   ├── user_handler_test.go
│   │   ├── user_query.go
│   │   ├── user_query_test.go
│   │   ├── user_response.go
│   │   └── user_response_test.go
│   ├── middleware/
│   │   ├── auth_middleware.go
│   │   ├── auth_middleware_test.go
│   │   ├── login_rate_limit.go
│   │   └── login_rate_limit_test.go
│   ├── models/
│   │   ├── user.go
│   │   └── user_test.go
│   ├── ratelimit/
│   │   ├── redis_login_limiter.go
│   │   └── redis_login_limiter_test.go
│   ├── repository/
│   │   ├── user_repository.go
│   │   └── user_repository_test.go
│   ├── response/
│   │   ├── response_test.go
│   │   └── response.go
│   ├── server/
│   │   ├── router.go
│   │   └── router_test.go
│   └── service/
│       ├── auth_service.go
│       ├── auth_service_test.go
│       ├── user_service.go
│       └── user_service_test.go
├── .env.example
├── .gitignore
├── Dockerfile
├── docker-compose.yml
├── go.mod
├── go.sum
└── README.md
```

The project uses a layered internal architecture:

- `config` loads and validates environment-based application settings.
- `handler` contains HTTP request parsing and response handling.
- `middleware` contains request authentication and login rate-limit enforcement.
- `models` defines database entities.
- `ratelimit` contains the Redis-backed login limiter implementation.
- `repository` contains database access.
- `service` contains application and authentication business logic.
- `server` wires routes and middleware.
- `cmd/api` is the application entry point and composition root.
- `docs/UAT` contains manual user-acceptance test evidence.

## Environment Configuration

Create a .env file in the project root:

```env
DB_HOST=localhost
DB_USER=your-postgres-user
DB_PASSWORD=your-postgres-password
DB_NAME=user_management
DB_PORT=5432
DB_SSL_MODE=disable
JWT_SECRET=replace-this-with-a-long-random-secret

REDIS_HOST=localhost
REDIS_PORT=6379
REDIS_PASSWORD=
REDIS_DATABASE=0

RATE_LIMIT_KEY_PREFIX=user-management:login
RATE_LIMIT_MAX_ATTEMPTS=10
RATE_LIMIT_WINDOW=5m
RATE_LIMIT_BLOCK_DURATION=5m
```

Database settings:

- `DB_SSL_MODE` controls PostgreSQL TLS behavior. Use `disable` for local development and a secure mode such as `require` or `verify-full` in production.
- `DB_MAX_OPEN_CONNS` sets the maximum number of open database connections. The default is `10`.
- `DB_MAX_IDLE_CONNS` sets the maximum number of idle connections. The default is `5`.
- `DB_CONN_MAX_LIFETIME` sets how long a database connection may remain open. The default is `1h`.
- `JWT_SECRET` is required for signing and validating JWTs.
- `REDIS_HOST`, `REDIS_PORT`, `REDIS_PASSWORD`, and `REDIS_DATABASE` configure the Redis connection. The local defaults are `localhost`, `6379`, an empty password, and database `0`.
- `RATE_LIMIT_KEY_PREFIX` sets the Redis key prefix. The default is `user-management:login`.
- `RATE_LIMIT_MAX_ATTEMPTS` sets the number of failed logins allowed within the counting window. The default is `10`.
- `RATE_LIMIT_WINDOW` sets the fixed counting window. The default is `5m`.
- `RATE_LIMIT_BLOCK_DURATION` sets how long an account is blocked after reaching the limit. The default is `5m`.

The following database pool values must be positive:

```text
DB_MAX_OPEN_CONNS > 0
DB_MAX_IDLE_CONNS > 0
DB_CONN_MAX_LIFETIME > 0
```

## Login Rate Limiting

Login attempts are counted per client IP in a fixed window. All usernames attempted from the same IP share one counter and block.

- Each login attempt is reserved atomically in Redis before password verification, so concurrent requests cannot all pass the limiter check.
- The limiter key is the client IP address, so reaching the limit blocks login attempts from that IP for all usernames. Other client IPs have independent counters.
- The failure that reaches `RATE_LIMIT_MAX_ATTEMPTS` returns the normal `401` invalid-credentials response and starts the block. The default is the 10th failure.
- From the next attempt onward, requests return `429 Too Many Requests`, including attempts with the correct password.
- Blocked requests do not extend the block.
- After the block expires, the IP starts again with zero reserved attempts.
- A successful login resets that IP's counter, which is shared across usernames.
- Redis is required by the current implementation. Redis errors during the pre-login check fail closed with a `500` response.
- Database failures return `500 FAILED_TO_LOGIN` and are not counted as failed login attempts.

The counting window and block duration are independent timers. The counting window starts at the first reserved login attempt and does not move afterward. The block timer starts when the maximum number of attempts is reserved.

When an account is blocked, the response includes `Retry-After` in seconds:

```http
HTTP/1.1 429 Too Many Requests
Retry-After: 287
Content-Type: application/json
```

```json
{
  "status": 429,
  "code": "TOO_MANY_REQUESTS",
  "message": "too many login attempts"
}
```

## Prerequisites

Before running the API, make sure you have:

- Go 1.26 or later
- Redis 7 or later running locally
- PostgreSQL running locally
- A PostgreSQL database named `user_management`

Create the database with:

```sql
CREATE DATABASE user_management;
```

## Installation

Clone the repository and enter the project directory:

```bash
git clone https://github.com/ieiskyler/user-management.git
cd user-management
```

Download the Go dependencies:

```bash
go mod download
```

## Running the API

Start the API with:

```bash
go run ./cmd/api
```

The server starts on:
```text
http://localhost:8080
```

The API base URL is:
```text
http://localhost:8080/api/v1
```

The application loads environment configuration, connects to PostgreSQL and Redis, and automatically creates or updates the `users` table using GORM.


## Running with Docker

The easiest way to run the full stack locally — API and PostgreSQL together — is with Docker Compose. You don't need Go or PostgreSQL installed on your machine; only Docker.

### Prerequisites

- Docker Desktop (or Docker Engine + Compose plugin) installed and running.

### Start the stack
```bash
docker compose up --build
```

This will:
1. Build the API image from the project's `Dockerfile` (a multi-stage build producing a small, statically linked binary).
2. Start a PostgreSQL 16 container and wait until it reports healthy before starting the API.
3. Run `AutoMigrate` automatically on startup, creating the required tables in a fresh database.

The API will be available at `http://localhost:8080`.

### Configuration

Environment variables for the containerized API are set in `docker-compose.yml` under the `api` service. Notably, `DB_HOST` is set to `postgres` — the Postgres container's service name — rather than `localhost`, since containers on the same Compose network reach each other by service name, not `localhost`.

To change the JWT secret or database credentials for local development, edit the `environment` blocks in `docker-compose.yml` directly.

### Stopping the stack

```bash
docker compose down
```

Add `-v` to also remove the Postgres data volume and start fresh next time:

```bash
docker compose down -v
```

### Running only the Docker image (without Compose)

If you already have a PostgreSQL instance running elsewhere and only want to run the API container:
```bash
docker build -t user-management:local .
```

```bash
docker run --rm -p 8080:8080 \
  -e DB_HOST=<your-postgres-host> \
  -e DB_USER=postgres \
  -e DB_PASSWORD=postgres \
  -e DB_NAME=user_management \
  -e DB_PORT=5432 \
  -e JWT_SECRET=your_very_secret_key \
  user-management:local
```

## API Endpoints

The API base URL is:

```text
http://localhost:8080/api/v1
```

### Register User

Creates a new user account.

```http
POST /api/v1/register
Content-Type: application/json
```

Request body:

```json
{
	"username": "johndoe",
	"email": "john@example.com",
	"password": "securepass123"
}
```

The username and email are required. The email must be valid and the password must contain at least 8 characters.

Successful response: `201 Created`

```json
{
	"id": "123e4567-e89b-12d3-a456-426614174000",
	"username": "johndoe",
	"email": "john@example.com",
	"created_at": "2026-09-04T00:00:00Z"
}
```

Duplicate username or email: `409 Conflict`

```json
{
	"status": 409,
	"code": "USER_ALREADY_EXISTS",
	"message": "user already exists"
}
```

Example:

```bash
curl -X POST http://localhost:8080/api/v1/register \
	-H "Content-Type: application/json" \
	-d '{
		"username": "johndoe",
		"email": "john@example.com",
		"password": "securepass123"
	}'
```

### Login

Authenticates an existing user and returns a JWT.

```http
POST /api/v1/login
Content-Type: application/json
```

Request body:

```json
{
	"username": "johndoe",
	"password": "securepass123"
}
```

Successful response: `200 OK`

```json
{
	"token": "eyJhbGciOiJIUzI1NiIs..."
}
```

Invalid credentials: `401 Unauthorized`

```json
{
	"status": 401,
	"code": "INVALID_CREDENTIALS",
	"message": "invalid credentials"
}
```

Example:

```bash
curl -X POST http://localhost:8080/api/v1/login \
	-H "Content-Type: application/json" \
	-d '{
		"username": "johndoe",
		"password": "securepass123"
	}'
```

### List Users

Returns a paginated list of registered users. This endpoint requires a valid JWT.

```http
GET /api/v1/users
Authorization: Bearer <token>
```


Query parameters (all optional):

| Parameter | Type | Default | Notes                                				  |
|-----------|------|---------|--------------------------------------------------------|
| `page`    | int  | `1`     | Must be `>= 1` if provided and `>= 1000000`.           |
| `limit`   | int  | `10`    | Must be between `1` and `100`.        				  |

Successful response: `200 OK`

```json
{
	"users": [
		{
			"id": "123e4567-e89b-12d3-a456-426614174000",
			"username": "johndoe",
			"email": "john@example.com",
			"created_at": "2026-09-04T00:00:00Z"
		}
	],
	"page": 1,
	"limit": 10,
	"total": 1,
	"total_pages": 1
}
```

Invalid pagination parameters (e.g. non-numeric `page`/`limit`, or `limit` outside `1–100`): `400 Bad Request`

```json
{
	"status": 400,
	"code": "INVALID_REQUEST",
	"message": "invalid pagination parameters"
}
```

Missing or invalid token: `401 Unauthorized`

```json
{
	"status": 401,
	"code": "INVALID_TOKEN",
	"message": "invalid or expired token"
}
```

Example:

```bash
curl "http://localhost:8080/api/v1/users?page=1&limit=10"
-H "Authorization: Bearer <token>"
```

## Testing

Run all unit and integration tests:

```bash
go test ./...
```

Run tests with coverage:

```bash
go test ./... -coverprofile=coverage.out
go tool cover -func=coverage.out
```
