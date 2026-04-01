# Go Service — Student Report Microservice

A standalone Go microservice that sits alongside the Node.js backend and generates
downloadable **PDF reports** (and optionally raw **JSON**) for individual students.
It never connects to the database directly; all data is fetched through the existing
Node.js REST API.

---

## Table of Contents

1. [Architecture Overview](#architecture-overview)
2. [Project Structure](#project-structure)
3. [Package Breakdown](#package-breakdown)
4. [Authentication Flow](#authentication-flow)
5. [API Reference](#api-reference)
6. [Configuration](#configuration)
7. [How to Run](#how-to-run)
8. [Dependencies](#dependencies)

---

## Architecture Overview

```
┌─────────────────────────────────────────────────────────┐
│                    Client / Browser                      │
└────────────────────────┬────────────────────────────────┘
                         │  GET /api/v1/students/{id}/report
                         ▼
┌─────────────────────────────────────────────────────────┐
│              Go Microservice  (:8080)                    │
│                                                          │
│  chi Router                                              │
│   ├─ GET /health                   → health check        │
│   └─ GET /api/v1/students/{id}/report                    │
│         └─ ReportHandler                                 │
│               ├─ BackendClient.GetStudent(id)            │
│               │     ├─ lazy login (CSRF + session)       │
│               │     └─ GET /api/v1/students/:id          │
│               ├─ format=pdf  → pdf.GenerateStudentReport │
│               └─ format=json → json.Encode(student)      │
└───────────────────────┬─────────────────────────────────┘
                        │  HTTP (JSON + cookies)
                        ▼
┌─────────────────────────────────────────────────────────┐
│           Node.js Backend  (:5007)                       │
│   POST /api/v1/auth/login   → session + CSRF token       │
│   GET  /api/v1/students/:id → student JSON               │
└─────────────────────────────────────────────────────────┘
```

The two services are **completely decoupled at the data layer**:

- The Go service holds **no database credentials**.
- It authenticates as an admin user against the Node.js API and reuses the same
  secured endpoints that the frontend uses.
- This means all business rules, access control, and data validation defined in
  the Node.js layer are automatically respected.

---

## Project Structure

```
Go-service/
├── cmd/
│   └── server/
│       └── main.go          # Entry point — wires config, client, router, server
├── internal/
│   ├── client/
│   │   └── backend_client.go  # Thread-safe HTTP client for the Node.js API
│   ├── config/
│   │   └── config.go          # Env-var / .env file configuration loader
│   ├── handler/
│   │   └── report_handler.go  # HTTP handler for the report endpoint
│   ├── models/
│   │   └── student.go         # Student data model (mirrors the backend API shape)
│   └── pdf/
│       └── generator.go       # PDF rendering using gofpdf
├── .env.example               # Template for local environment variables
├── go.mod
└── go.sum
```

---

## Package Breakdown

### `cmd/server` — Entry Point

`main.go` is responsible for the full application lifecycle:

- Loads configuration via `config.Load()`.
- Constructs a `BackendClient` with the admin credentials.
- Builds a `chi` router and registers global middleware:
  `RequestID`, `RealIP`, `Logger`, `Recoverer`, `Timeout(30s)`.
- Starts the HTTP server in a goroutine.
- Blocks on `SIGINT` / `SIGTERM` and performs a **graceful shutdown** with a
  10-second drain timeout.

### `internal/config` — Configuration

`config.Load()` reads from a `.env` file first (via `godotenv`), then falls back
to real environment variables. Environment variables always win.

| Variable                | Default                    | Description                              |
|-------------------------|----------------------------|------------------------------------------|
| `GO_SERVICE_PORT`       | `8080`                     | Port this service listens on             |
| `BACKEND_BASE_URL`      | `http://localhost:5007`    | Base URL of the Node.js backend          |
| `BACKEND_ADMIN_EMAIL`   | `admin@school-admin.com`   | Admin account used for API auth          |
| `BACKEND_ADMIN_PASSWORD`| `3OU4zn3q6Zh9`             | Admin password used for API auth         |

### `internal/client` — Backend HTTP Client

`BackendClient` is a **thread-safe** HTTP client. Key design decisions:

- A `sync.Mutex` protects only short reads/writes to the shared `csrfToken` field.
  The mutex is **never held during outbound HTTP calls** to prevent deadlocks.
- A `cookiejar` persists `accessToken` and `refreshToken` session cookies across
  requests. Because the backend sets cookies with the `Secure` flag, cookies are
  parsed directly from `Set-Cookie` headers (bypassing the jar's Secure check) so
  the service works over plain HTTP on localhost.
- `GetStudent` performs **lazy authentication**: it logs in only on the first call.
- `doGet` implements a **401 retry cycle**: if the session expires mid-operation,
  it re-authenticates once and retries the original request automatically.

#### Locking discipline

| Method       | Holds `mu`? | Notes                                              |
|--------------|-------------|----------------------------------------------------|
| `login()`    | Write only  | Acquires lock briefly to write `csrfToken`         |
| `rawGet()`   | Read only   | Acquires lock briefly to read `csrfToken`          |
| `doGet()`    | Never       | Calls `rawGet` and `login`; must not hold lock     |
| `GetStudent` | Read only   | Acquires lock briefly to check `csrfToken == ""`   |

### `internal/handler` — HTTP Handler

`ReportHandler.GetStudentReport` handles `GET /api/v1/students/{id}/report`.

1. Validates the `{id}` path parameter.
2. Reads the optional `?format=` query parameter (`pdf` or `json`).
3. Calls `BackendClient.GetStudent(id)` to retrieve data.
4. Renders and streams the response in the chosen format.
5. Maps backend errors to appropriate HTTP status codes via `mapBackendError`.

### `internal/models` — Data Models

`Student` is a Go struct that mirrors the JSON shape returned by
`GET /api/v1/students/:id`. All optional fields use pointer types (`*string`,
`*int`) so that `null` API values are faithfully represented rather than
defaulting to empty strings or zero values.

### `internal/pdf` — PDF Generator

`GenerateStudentReport(w io.Writer, s *Student)` renders a multi-section A4 PDF
using `gofpdf` and streams it directly to the response writer (no temp files).

Sections rendered:

| Section                    | Fields                                                    |
|----------------------------|-----------------------------------------------------------|
| Header                     | School name, report title, student ID badge               |
| Personal Information       | Name, email, gender, date of birth, phone, system access  |
| Academic Information       | Class, section, roll, admission date, class teacher        |
| Address Information        | Current address, permanent address                        |
| Parent / Guardian          | Father, mother, guardian names, phones, relation          |
| Footer                     | Generation timestamp                                      |

---

## Authentication Flow

```
Go service starts
       │
       ▼
BackendClient created (no login yet)
       │
First GET /api/v1/students/{id}/report request
       │
       ├─ csrfToken == "" → POST /api/v1/auth/login
       │       │
       │       └─ Parses Set-Cookie headers:
       │             csrfToken  → stored in BackendClient.csrfToken
       │             accessToken, refreshToken → stored in cookie jar
       │
       └─ GET /api/v1/students/:id
             │  (X-CSRF-Token header + session cookies attached)
             │
             ├─ 200 OK  → parse student JSON → render report
             └─ 401     → re-login → retry GET → render report
```

---

## API Reference

### `GET /health`

Returns service liveness status. Suitable for container orchestration probes.

**Response `200 OK`**
```json
{"status": "ok"}
```

---

### `GET /api/v1/students/{id}/report`

Generates a report for the student with the given ID.

**Path parameters**

| Parameter | Type   | Description        |
|-----------|--------|--------------------|
| `id`      | string | Student user ID    |

**Query parameters**

| Parameter | Values          | Default | Description                                          |
|-----------|-----------------|---------|------------------------------------------------------|
| `format`  | `pdf` \| `json` | `pdf`   | `pdf` streams a downloadable PDF; `json` returns the raw student data as JSON |

**`format=pdf` response (default)**

| Header              | Value                                           |
|---------------------|-------------------------------------------------|
| `Content-Type`      | `application/pdf`                               |
| `Content-Disposition` | `attachment; filename="student_{id}_report.pdf"` |

Returns a binary PDF stream.

**`format=json` response**

| Header         | Value              |
|----------------|--------------------|
| `Content-Type` | `application/json` |

```json
{
  "id": 42,
  "name": "Jane Doe",
  "email": "jane@example.com",
  "systemAccess": true,
  "phone": "+1-555-0100",
  "gender": "Female",
  "dob": "2005-03-15",
  "class": "10",
  "section": "A",
  "roll": 7,
  "fatherName": "John Doe",
  "fatherPhone": "+1-555-0101",
  "motherName": "Mary Doe",
  "motherPhone": "+1-555-0102",
  "guardianName": null,
  "guardianPhone": null,
  "relationOfGuardian": null,
  "currentAddress": "123 Main St",
  "permanentAddress": "123 Main St",
  "admissionDate": "2020-06-01",
  "reporterName": "Mr. Smith"
}
```

**Error responses**

| Status | Condition                                      |
|--------|------------------------------------------------|
| `400`  | Missing or invalid `{id}`, unsupported format  |
| `401`  | Cannot authenticate with the backend           |
| `404`  | No student found with the given ID             |
| `500`  | Unexpected error (PDF generation, network, …)  |

---

## Configuration

Copy `.env.example` to `.env` and adjust values for your environment:

```bash
cp .env.example .env
```

`.env.example`:

```env
GO_SERVICE_PORT=8080
BACKEND_BASE_URL=http://localhost:5007
BACKEND_ADMIN_EMAIL=admin@school-admin.com
BACKEND_ADMIN_PASSWORD=3OU4zn3q6Zh9
```

Environment variables override `.env` file values, so in production you can
inject secrets directly without a file on disk.

---

## How to Run

**Prerequisites:** Go 1.21+ and the Node.js backend running and accessible.

```bash
# 1. Navigate to the service directory
cd Go-service

# 2. Copy and edit configuration
cp .env.example .env

# 3. Download dependencies
go mod download

# 4. Run the service
go run ./cmd/server

# 5. (Optional) Build a binary
go build -o go-service ./cmd/server
./go-service
```

The service starts on port `8080` by default:

```
# Download PDF report
curl -o report.pdf "http://localhost:8080/api/v1/students/42/report"

# Fetch raw JSON data
curl "http://localhost:8080/api/v1/students/42/report?format=json"

# Health check
curl "http://localhost:8080/health"
```

---

## Dependencies

| Package                      | Purpose                              |
|------------------------------|--------------------------------------|
| `github.com/go-chi/chi/v5`   | HTTP router and middleware stack     |
| `github.com/joho/godotenv`   | `.env` file loader                   |
| `github.com/jung-kurt/gofpdf`| PDF generation                       |

