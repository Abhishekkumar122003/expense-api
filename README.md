# expense-api

A production-style REST API built in Go using only the standard library, designed step-by-step for learning Golang in backend development.

## Tech Stack

- **Language:** Go 1.22+ (standard library only: `net/http`, `log/slog`, `sync`, `net/http/httptest`)
- **Storage:** In-memory (no external database)
- **Repository:** https://github.com/Abhishekkumar122003/expense-api.git
- **Go Module:** `github.com/Abhishekkumar122003/expense-api`

## Project Layout

```text
cmd/api/main.go        Server entrypoint and wiring
internal/expense/      Expense model, store, and HTTP handlers
internal/httpx/        JSON helpers, error format, and middleware
docs/                  Step-by-step Hinglish learning notes
```

## Getting Started

Clone the repository (if setting up fresh) and enter the directory:

```bash
git clone https://github.com/Abhishekkumar122003/expense-api.git
cd expense-api
```

Run the application:

```bash
go run ./cmd/api
```

Check formatting, static analysis, and tests:

```bash
gofmt -l .
go vet ./...
go test ./...
```

## Learning Notes

Step-by-step documentation lives in [`docs/`](docs/).
