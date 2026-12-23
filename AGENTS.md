# Project: expense-api

## Goal
A production-style REST API in Go that I am building to LEARN backend
development. Clear code and teaching matter more than speed.

## Stack
- Go 1.22 or newer, standard library only (net/http, log/slog, sync, httptest)
- Module path: github.com/Abhishekkumar122003/expense-api
- In-memory storage, no database, no web framework

## Layout
cmd/api/main.go        server start and wiring
internal/expense/      model, store, handlers
internal/httpx/        JSON helpers, error format, middleware
docs/                  learning notes

## Working rules
1. Do ONLY one step at a time. After it, STOP and wait until I type "next".
2. Before coding a step, show a short plan.
3. After coding, run gofmt, go vet ./... and go test ./... and show the real
   output. Never claim something passed without running it.
4. Do not commit or push unless I ask.

## Documentation rules (required for every step)
Create docs/step-NN-name.md in simple Hinglish containing:
1. What we built and why a production backend needs it.
2. For every file created or changed: the full code, then an explanation of
   EVERY line in order (imports and braces included; group only closing braces).
   For each line: what it does, its Go syntax, and why it is written that way.
3. New Go concepts, each with a tiny separate example.
4. Request flow: how data moves through the files.
5. Common mistakes, and what breaks if an important line is removed.
6. Commands to test this step, with expected output.
7. Three practice questions, with answers at the end.
If a later step changes a file, explain the changed lines in the new doc.
A step is not complete until its doc exists.
