# Step 8: `httptest` Automated Tests, Error Cases, aur 50 Concurrent POSTs (`go test -race ./...`)

## 1. Humne Kya Banaya Aur Production Backend Ko Iski Zaroorat Kyun Hai?

Is final step mein humne `cmd/api/main_test.go` banayi jo poori wired HTTP application (`newHTTPHandler`) ko end-to-end test karti hai using Go standard library `net/http/httptest`:

1. **`TestHealthz`**: `GET /healthz` (`200`, JSON, `X-Request-ID`) aur `POST /healthz` (`405 Method Not Allowed`).
2. **`TestExpenseCRUDFlow`**: Empty `GET /v1/expenses` (`[]`), `POST /v1/expenses` (`201`, `Location`), sorted `GET /v1/expenses` (`200`), `GET /v1/expenses/{id}` (`200` & `404`), aur `DELETE /v1/expenses/{id}` (`204` empty body & `404`).
3. **`TestCreateExpenseErrors`**: Table-driven 11 error cases — empty body, malformed JSON, wrong type, unknown field, extra trailing JSON, trailing garbage, empty title, whitespace title, zero amount, negative amount, aur `> 1 MB` payload (`413`) — sab par `X-Request-ID` aur `error.request_id` match check kiya.
4. **`TestMiddlewareRequestIDAndRecover`**: Custom `X-Request-ID` propagation, unsafe header sanitization, `AccessLog` JSON output, aur `Recover` middleware panic handling (`500` JSON + logs).
5. **`TestConcurrentCreateExpenses`**: Real `httptest.NewServer` ke upar **50 concurrent goroutines** se parallel `POST /v1/expenses` calls, unique IDs check, aur `GET /v1/expenses` se 50 sorted records verify kiye, aur poori suite ko **`go test -race ./...`** ke saath chalaya!

### Production backend ko iski zaroorat kyun hai?
- **Confidence on every change (`httptest`)**: Har baar manually `curl` chalane ke bajaye automated tests milliseconds mein saare happy paths aur edge cases (`400`, `404`, `405`, `413`, `500`) verify kar dete hain.
- **Real concurrency verification (`-race`)**: Normal tests ek ke baad ek request chalate hain, isliye mutex bhoolne ya shared buffer par race conditions chhup jaati hain. 50 parallel requests + `-race` detector kisi bhi subtle data race ko turant pakad leta hai!

---

## 2. Created File Ka Full Code Aur Line-by-Line Explanation

### File: `cmd/api/main_test.go`

```go
package main

import (
	"bytes"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Abhishekkumar122003/expense-api/internal/expense"
	"github.com/Abhishekkumar122003/expense-api/internal/httpx"
)

func newTestHandler(t *testing.T) (http.Handler, *bytes.Buffer) {
	t.Helper()
	var logBuf bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&logBuf, nil))
	return newHTTPHandler(expense.NewStore(), logger), &logBuf
}

func doRequest(t *testing.T, h http.Handler, method, target, body string, headers map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	var bodyReader io.Reader
	if body != "" {
		bodyReader = strings.NewReader(body)
	}
	req := httptest.NewRequest(method, target, bodyReader)
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func assertErrorResponse(t *testing.T, rec *httptest.ResponseRecorder, wantStatus int, wantCode string) {
	t.Helper()
	if rec.Code != wantStatus {
		t.Fatalf("status = %d, want %d; body = %s", rec.Code, wantStatus, rec.Body.String())
	}
	if ct := rec.Header().Get("Content-Type"); ct != "application/json" {
		t.Fatalf("Content-Type = %q, want application/json", ct)
	}

	reqID := rec.Header().Get(httpx.RequestIDHeader)
	if reqID == "" {
		t.Fatalf("expected non-empty %s response header", httpx.RequestIDHeader)
	}

	var errResp httpx.ErrorResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &errResp); err != nil {
		t.Fatalf("unmarshal error response: %v (body=%s)", err, rec.Body.String())
	}
	if errResp.Error.Code != wantCode {
		t.Fatalf("error.code = %q, want %q", errResp.Error.Code, wantCode)
	}
	if errResp.Error.Message == "" {
		t.Fatalf("expected non-empty error.message")
	}
	if errResp.Error.RequestID != reqID {
		t.Fatalf("error.request_id = %q, want header %q", errResp.Error.RequestID, reqID)
	}
}

func TestHealthz(t *testing.T) {
	h, _ := newTestHandler(t)

	rec := doRequest(t, h, http.MethodGet, "/healthz", "", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /healthz status = %d, want 200", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); ct != "application/json" {
		t.Fatalf("Content-Type = %q, want application/json", ct)
	}
	if rec.Header().Get(httpx.RequestIDHeader) == "" {
		t.Fatalf("expected X-Request-ID header on /healthz")
	}

	var payload map[string]string
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
		t.Fatalf("unmarshal /healthz: %v", err)
	}
	if payload["status"] != "ok" {
		t.Fatalf("status payload = %v, want ok", payload)
	}

	postRec := doRequest(t, h, http.MethodPost, "/healthz", "", nil)
	if postRec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("POST /healthz status = %d, want 405", postRec.Code)
	}
}

func TestExpenseCRUDFlow(t *testing.T) {
	h, _ := newTestHandler(t)

	// Empty list returns [] instead of null.
	emptyRec := doRequest(t, h, http.MethodGet, "/v1/expenses", "", nil)
	if emptyRec.Code != http.StatusOK {
		t.Fatalf("GET /v1/expenses status = %d, want 200", emptyRec.Code)
	}
	if strings.TrimSpace(emptyRec.Body.String()) != "[]" {
		t.Fatalf("empty list body = %q, want []", emptyRec.Body.String())
	}

	// Create first expense.
	rec1 := doRequest(t, h, http.MethodPost, "/v1/expenses", `{"title":"  Masala Chai ","amount":1500}`, nil)
	if rec1.Code != http.StatusCreated {
		t.Fatalf("POST /v1/expenses status = %d, want 201; body=%s", rec1.Code, rec1.Body.String())
	}
	var exp1 expense.Expense
	if err := json.Unmarshal(rec1.Body.Bytes(), &exp1); err != nil {
		t.Fatalf("unmarshal created expense: %v", err)
	}
	if exp1.ID == "" || exp1.Title != "Masala Chai" || exp1.Amount != 1500 || exp1.CreatedAt.IsZero() {
		t.Fatalf("unexpected created expense: %+v", exp1)
	}
	if loc := rec1.Header().Get("Location"); loc != "/v1/expenses/"+exp1.ID {
		t.Fatalf("Location = %q, want /v1/expenses/%s", loc, exp1.ID)
	}

	time.Sleep(2 * time.Millisecond)

	// Create second expense.
	rec2 := doRequest(t, h, http.MethodPost, "/v1/expenses", `{"title":"Metro Ticket","amount":4000}`, nil)
	if rec2.Code != http.StatusCreated {
		t.Fatalf("second POST status = %d, want 201", rec2.Code)
	}
	var exp2 expense.Expense
	if err := json.Unmarshal(rec2.Body.Bytes(), &exp2); err != nil {
		t.Fatalf("unmarshal second expense: %v", err)
	}

	// List returns expenses sorted by CreatedAt (oldest first).
	listRec := doRequest(t, h, http.MethodGet, "/v1/expenses", "", nil)
	if listRec.Code != http.StatusOK {
		t.Fatalf("GET /v1/expenses status = %d, want 200", listRec.Code)
	}
	var list []expense.Expense
	if err := json.Unmarshal(listRec.Body.Bytes(), &list); err != nil {
		t.Fatalf("unmarshal list: %v", err)
	}
	if len(list) != 2 || list[0].ID != exp1.ID || list[1].ID != exp2.ID {
		t.Fatalf("unexpected list order: %+v", list)
	}

	// Get by ID -> 200.
	getRec := doRequest(t, h, http.MethodGet, "/v1/expenses/"+exp1.ID, "", nil)
	if getRec.Code != http.StatusOK {
		t.Fatalf("GET /v1/expenses/{id} status = %d, want 200", getRec.Code)
	}
	var got expense.Expense
	if err := json.Unmarshal(getRec.Body.Bytes(), &got); err != nil {
		t.Fatalf("unmarshal get: %v", err)
	}
	if got.ID != exp1.ID || got.Title != "Masala Chai" || got.Amount != 1500 {
		t.Fatalf("unexpected get expense: %+v", got)
	}

	// Get missing ID -> 404.
	missingGet := doRequest(t, h, http.MethodGet, "/v1/expenses/does-not-exist", "", nil)
	assertErrorResponse(t, missingGet, http.StatusNotFound, "not_found")

	// Delete existing ID -> 204 with empty body.
	delRec := doRequest(t, h, http.MethodDelete, "/v1/expenses/"+exp1.ID, "", nil)
	if delRec.Code != http.StatusNoContent {
		t.Fatalf("DELETE /v1/expenses/{id} status = %d, want 204", delRec.Code)
	}
	if delRec.Body.Len() != 0 {
		t.Fatalf("DELETE 204 body = %q, want empty", delRec.Body.String())
	}
	if delRec.Header().Get(httpx.RequestIDHeader) == "" {
		t.Fatalf("expected X-Request-ID header on 204 DELETE")
	}

	// Get & Delete after deletion -> 404.
	assertErrorResponse(t, doRequest(t, h, http.MethodGet, "/v1/expenses/"+exp1.ID, "", nil), http.StatusNotFound, "not_found")
	assertErrorResponse(t, doRequest(t, h, http.MethodDelete, "/v1/expenses/"+exp1.ID, "", nil), http.StatusNotFound, "not_found")
}

func TestCreateExpenseErrors(t *testing.T) {
	h, _ := newTestHandler(t)

	cases := []struct {
		name       string
		body       string
		wantStatus int
		wantCode   string
	}{
		{
			name:       "empty body",
			body:       "",
			wantStatus: http.StatusBadRequest,
			wantCode:   "invalid_json",
		},
		{
			name:       "malformed json",
			body:       `{"title":"Tea"`,
			wantStatus: http.StatusBadRequest,
			wantCode:   "invalid_json",
		},
		{
			name:       "wrong field type",
			body:       `{"title":"Tea","amount":"hundred"}`,
			wantStatus: http.StatusBadRequest,
			wantCode:   "invalid_json",
		},
		{
			name:       "unknown field",
			body:       `{"title":"Tea","amount":1500,"extra":"nope"}`,
			wantStatus: http.StatusBadRequest,
			wantCode:   "invalid_json",
		},
		{
			name:       "extra trailing json",
			body:       `{"title":"Tea","amount":1500}{"title":"Coffee","amount":2000}`,
			wantStatus: http.StatusBadRequest,
			wantCode:   "invalid_json",
		},
		{
			name:       "trailing garbage",
			body:       `{"title":"Tea","amount":1500} garbage`,
			wantStatus: http.StatusBadRequest,
			wantCode:   "invalid_json",
		},
		{
			name:       "empty title",
			body:       `{"title":"","amount":1500}`,
			wantStatus: http.StatusBadRequest,
			wantCode:   "validation_error",
		},
		{
			name:       "whitespace title",
			body:       `{"title":"   ","amount":1500}`,
			wantStatus: http.StatusBadRequest,
			wantCode:   "validation_error",
		},
		{
			name:       "zero amount",
			body:       `{"title":"Tea","amount":0}`,
			wantStatus: http.StatusBadRequest,
			wantCode:   "validation_error",
		},
		{
			name:       "negative amount",
			body:       `{"title":"Tea","amount":-100}`,
			wantStatus: http.StatusBadRequest,
			wantCode:   "validation_error",
		},
		{
			name:       "payload too large over 1 MB",
			body:       `{"title":"` + strings.Repeat("a", 1<<20) + `","amount":100}`,
			wantStatus: http.StatusRequestEntityTooLarge,
			wantCode:   "payload_too_large",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := doRequest(t, h, http.MethodPost, "/v1/expenses", tc.body, nil)
			assertErrorResponse(t, rec, tc.wantStatus, tc.wantCode)
		})
	}
}

func TestMiddlewareRequestIDAndRecover(t *testing.T) {
	h, logBuf := newTestHandler(t)

	// Custom valid X-Request-ID is preserved across header, error JSON, and access log.
	rec := doRequest(t, h, http.MethodGet, "/v1/expenses/unknown", "", map[string]string{
		httpx.RequestIDHeader: "trace-custom-123",
	})
	assertErrorResponse(t, rec, http.StatusNotFound, "not_found")
	if rec.Header().Get(httpx.RequestIDHeader) != "trace-custom-123" {
		t.Fatalf("got X-Request-ID %q, want trace-custom-123", rec.Header().Get(httpx.RequestIDHeader))
	}
	logs := logBuf.String()
	if !strings.Contains(logs, `"request_id":"trace-custom-123"`) || !strings.Contains(logs, `"status":404`) {
		t.Fatalf("expected request_id and status in logs, got: %s", logs)
	}

	// Unsafe X-Request-ID with newline/space is replaced with generated ID.
	badIDRec := doRequest(t, h, http.MethodGet, "/healthz", "", map[string]string{
		httpx.RequestIDHeader: "bad\ninjection",
	})
	gotID := badIDRec.Header().Get(httpx.RequestIDHeader)
	if gotID == "" || strings.Contains(gotID, "bad") {
		t.Fatalf("expected sanitized replacement ID, got %q", gotID)
	}

	// Recover middleware catches panics, returns 500 JSON, and AccessLog logs status 500.
	var panicLogs bytes.Buffer
	panicLogger := slog.New(slog.NewJSONHandler(&panicLogs, nil))
	panicMux := http.NewServeMux()
	panicMux.HandleFunc("GET /panic", func(w http.ResponseWriter, r *http.Request) {
		panic("unexpected failure")
	})
	panicHandler := httpx.RequestID(
		httpx.AccessLog(panicLogger)(
			httpx.Recover(panicLogger)(panicMux),
		),
	)

	panicRec := doRequest(t, panicHandler, http.MethodGet, "/panic", "", map[string]string{
		httpx.RequestIDHeader: "panic-trace-9",
	})
	assertErrorResponse(t, panicRec, http.StatusInternalServerError, "internal_error")
	if !strings.Contains(panicLogs.String(), `"msg":"panic recovered"`) || !strings.Contains(panicLogs.String(), `"status":500`) {
		t.Fatalf("expected panic recovered and status 500 in logs, got: %s", panicLogs.String())
	}
}

func TestConcurrentCreateExpenses(t *testing.T) {
	logger := slog.New(slog.NewJSONHandler(io.Discard, nil))
	srv := httptest.NewServer(newHTTPHandler(expense.NewStore(), logger))
	defer srv.Close()

	const total = 50
	type result struct {
		exp expense.Expense
		err error
	}
	results := make([]result, total)

	var wg sync.WaitGroup
	for i := 0; i < total; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()

			body := strings.NewReader(`{"title":"Expense Item","amount":2500}`)
			resp, err := srv.Client().Post(srv.URL+"/v1/expenses", "application/json", body)
			if err != nil {
				results[idx] = result{err: err}
				return
			}
			defer resp.Body.Close()

			if resp.StatusCode != http.StatusCreated {
				t.Errorf("worker %d: status = %d, want 201", idx, resp.StatusCode)
				return
			}
			if resp.Header.Get(httpx.RequestIDHeader) == "" {
				t.Errorf("worker %d: missing X-Request-ID header", idx)
			}

			var exp expense.Expense
			if err := json.NewDecoder(resp.Body).Decode(&exp); err != nil {
				results[idx] = result{err: err}
				return
			}
			results[idx] = result{exp: exp}
		}(i)
	}
	wg.Wait()

	seenIDs := make(map[string]struct{}, total)
	for i, res := range results {
		if res.err != nil {
			t.Fatalf("worker %d error: %v", i, res.err)
		}
		if res.exp.ID == "" {
			t.Fatalf("worker %d returned empty ID", i)
		}
		if _, exists := seenIDs[res.exp.ID]; exists {
			t.Fatalf("duplicate ID generated: %s", res.exp.ID)
		}
		seenIDs[res.exp.ID] = struct{}{}
	}

	resp, err := srv.Client().Get(srv.URL + "/v1/expenses")
	if err != nil {
		t.Fatalf("GET /v1/expenses failed: %v", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /v1/expenses status = %d, want 200", resp.StatusCode)
	}
	var list []expense.Expense
	if err := json.NewDecoder(resp.Body).Decode(&list); err != nil {
		t.Fatalf("decode list failed: %v", err)
	}
	if len(list) != total {
		t.Fatalf("len(list) = %d, want %d", len(list), total)
	}
	for i := 1; i < len(list); i++ {
		if list[i].CreatedAt.Before(list[i-1].CreatedAt) {
			t.Fatalf("list not sorted at index %d: %v < %v", i, list[i].CreatedAt, list[i-1].CreatedAt)
		}
	}
}
```

#### Line-by-line Explanation (`cmd/api/main_test.go`)

- **Line 1:** `package main`
  - **What it does:** Test file ko same `main` package mein rakhta hai (white-box / internal test) taaki unexported `newHTTPHandler` directly call ho sake.
  - **Syntax:** `package main`.
  - **Why it is written that way:** `cmd/api/main.go` ke unexported `newHTTPHandler` ko bina extra export kiye test kar sakein.
- **Line 2:** *(blank line)*
  - **What it does:** Package aur imports ko separate karta hai.
  - **Syntax:** Empty line.
  - **Why it is written that way:** `gofmt` convention.
- **Line 3:** `import (`
  - **What it does:** Import block start karta hai.
  - **Syntax:** `import (`.
  - **Why it is written that way:** Multiple stdlib + internal imports group karne ke liye.
- **Lines 4–13:** `"bytes"`, `"encoding/json"`, `"io"`, `"log/slog"`, `"net/http"`, `"net/http/httptest"`, `"strings"`, `"sync"`, `"testing"`, `"time"`
  - **What it does:** Line 4 log buffer (`bytes.Buffer`); Line 5 JSON decode/unmarshal; Line 6 `io.Reader` & `io.Discard`; Line 7 `slog`; Line 8 HTTP methods/statuses; Line 9 `httptest.NewRequest`/`NewRecorder`/`NewServer`; Line 10 `strings.NewReader`/`Contains`/`Repeat`; Line 11 `sync.WaitGroup`; Line 12 `*testing.T`; Line 13 `time.Sleep` & `Millisecond`.
  - **Syntax:** Alphabetically sorted quoted stdlib import strings.
  - **Why it is written that way:** Standard library only testing toolkit (`AGENTS.md` rule).
- **Line 14:** *(blank line)*
  - **What it does:** Stdlib imports aur internal project imports separate karta hai.
  - **Syntax:** Empty line.
  - **Why it is written that way:** Go import grouping convention.
- **Lines 15–16:** `"github.com/Abhishekkumar122003/expense-api/internal/expense"` aur `"github.com/Abhishekkumar122003/expense-api/internal/httpx"`
  - **What it does:** Line 15 `expense.NewStore()` aur `expense.Expense` type import karta hai; Line 16 `httpx.ErrorResponse`, `RequestIDHeader`, aur middlewares import karta hai.
  - **Syntax:** Module-qualified internal import paths (`cmd/api` same module ke andar hai, isliye `internal/...` allow hai).
  - **Why it is written that way:** Real structs aur headers verify karne ke liye.
- **Line 17:** `)`
  - **What it does:** Import block band karta hai.
  - **Syntax:** Closing paren `)`.
  - **Why it is written that way:** Imports complete karne ke liye.
- **Line 18:** *(blank line)* — Spacing.
- **Line 19:** `func newTestHandler(t *testing.T) (http.Handler, *bytes.Buffer) {`
  - **What it does:** Har test ke liye ek fresh isolated `newHTTPHandler` (fresh `Store` + memory log buffer) banane wala helper define karta hai.
  - **Syntax:** Test helper function returning `(http.Handler, *bytes.Buffer)`.
  - **Why it is written that way:** Tests ek-doosre ka state share na karein (isolation) aur JSON logs inspect kiye ja sakein.
- **Line 20:** `	t.Helper()`
  - **What it does:** Go test runner ko batata hai ki yeh helper hai, toh failure line number helper ke andar nahi balki caller test mein dikhe.
  - **Syntax:** `t.Helper()`.
  - **Why it is written that way:** Test failure debugging fast banane ke liye.
- **Line 21:** `	var logBuf bytes.Buffer`
  - **What it does:** Memory mein JSON logs capture karne ke liye byte buffer banata hai.
  - **Syntax:** `var logBuf bytes.Buffer`.
  - **Why it is written that way:** Test terminal ko logs se ganda kiye bina logs assert kar sakein.
- **Line 22:** `	logger := slog.New(slog.NewJSONHandler(&logBuf, nil))`
  - **What it does:** `&logBuf` mein likhne wala JSON `slog.Logger` banata hai.
  - **Syntax:** `slog.New(slog.NewJSONHandler(&logBuf, nil))`.
  - **Why it is written that way:** Production jaisa JSON logger use karne ke liye.
- **Line 23:** `	return newHTTPHandler(expense.NewStore(), logger), &logBuf`
  - **What it does:** Fresh store aur logger ke saath full middleware + router handler return karta hai.
  - **Syntax:** Multiple return values.
  - **Why it is written that way:** Real `main.go` wiring ko direct test karne ke liye.
- **Line 24:** `}` — Closes `newTestHandler`.
- **Line 25:** *(blank line)* — Spacing.
- **Line 26:** `func doRequest(t *testing.T, h http.Handler, method, target, body string, headers map[string]string) *httptest.ResponseRecorder {`
  - **What it does:** Ek HTTP request simulate karke `ResponseRecorder` return karne wala helper define karta hai.
  - **Syntax:** Function signature with `headers map[string]string`.
  - **Why it is written that way:** Har test mein `NewRequest` + `NewRecorder` + `ServeHTTP` repeat na karna pade.
- **Line 27:** `	t.Helper()` — Marks `doRequest` as test helper.
- **Lines 28–31:** `var bodyReader io.Reader; if body != "" { bodyReader = strings.NewReader(body) }`
  - **What it does:** Line 28 `io.Reader` declare karta hai (`nil` by default); Lines 29–31 agar `body` non-empty ho toh `strings.NewReader(body)` banate hain (empty string par `nil` -> `http.NoBody`, 0-byte body).
  - **Syntax:** Conditional `io.Reader` assignment.
  - **Why it is written that way:** GET/DELETE aur empty-body POST cases dono cleanly handle ho sakein.
- **Line 32:** `	req := httptest.NewRequest(method, target, bodyReader)`
  - **What it does:** Synthetic `*http.Request` banata hai server tests ke liye (`NewRequest` client `NewRequest` se alag hai kyunki iska `RequestURI` set hota hai).
  - **Syntax:** `httptest.NewRequest(method, target, body)`.
  - **Why it is written that way:** Bina network socket khole fast in-memory handler execution ke liye.
- **Lines 33–35:** `for k, v := range headers { req.Header.Set(k, v) }`
  - **What it does:** Optional request headers (jaise `X-Request-ID`) request par set karta hai (`nil` map par `range` safely 0 iterations chalata hai!).
  - **Syntax:** `for k, v := range mapVar`.
  - **Why it is written that way:** Custom header tests clean rakhne ke liye.
- **Line 36:** `	rec := httptest.NewRecorder()`
  - **What it does:** `http.ResponseWriter` ka in-memory mock/recorder banata hai jo status, headers, aur body capture karta hai.
  - **Syntax:** `httptest.NewRecorder()`.
  - **Why it is written that way:** Handler ke likhe gaye response ko inspect karne ke liye.
- **Line 37:** `	h.ServeHTTP(rec, req)`
  - **What it does:** Hamare full middleware + mux stack ko synchronously call karta hai.
  - **Syntax:** `h.ServeHTTP(w, r)`.
  - **Why it is written that way:** Poori request pipeline chalane ke liye.
- **Line 38:** `	return rec` — Recorded response return karta hai.
- **Line 39:** `}` — Closes `doRequest`.
- **Line 40:** *(blank line)* — Spacing.
- **Line 41:** `func assertErrorResponse(t *testing.T, rec *httptest.ResponseRecorder, wantStatus int, wantCode string) {`
  - **What it does:** Standardized JSON error format (`status`, `Content-Type`, `X-Request-ID`, `error.code`, `error.message`, `error.request_id`) check karne wala shared helper define karta hai.
  - **Syntax:** Test assertion helper.
  - **Why it is written that way:** Sabhi `400`/`404`/`413`/`500` tests mein consistent strict assertions karne ke liye.
- **Line 42:** `	t.Helper()` — Marks `assertErrorResponse` as test helper.
- **Lines 43–48:** `if rec.Code != wantStatus { t.Fatalf(...) }`, `if ct := rec.Header().Get("Content-Type"); ct != "application/json" { t.Fatalf(...) }`
  - **What it does:** Lines 43–45 exact HTTP status code check karti hain; Lines 46–48 `Content-Type: application/json` check karti hain.
  - **Syntax:** `t.Fatalf(...)` stops current test/subtest immediately on assertion failure.
  - **Why it is written that way:** Galat status par aage JSON unmarshal karne ka koi matlab nahi.
- **Line 49:** *(blank line)* — Spacing.
- **Lines 50–53:** `reqID := rec.Header().Get(httpx.RequestIDHeader); if reqID == "" { t.Fatalf(...) }`
  - **What it does:** Verify karta hai ki `X-Request-ID` response header present aur non-empty hai.
  - **Syntax:** Header lookup + empty check.
  - **Why it is written that way:** Step 6 requirement verify karne ke liye.
- **Line 54:** *(blank line)* — Spacing.
- **Lines 55–58:** `var errResp httpx.ErrorResponse; if err := json.Unmarshal(rec.Body.Bytes(), &errResp); err != nil { t.Fatalf(...) }`
  - **What it does:** Response JSON ko `httpx.ErrorResponse` struct mein parse karta hai.
  - **Syntax:** `json.Unmarshal(bytes, &dst)`.
  - **Why it is written that way:** Exact error schema (`{"error":{"code":...,"message":...,"request_id":...}}`) verify karne ke liye.
- **Lines 59–67:** `if errResp.Error.Code != wantCode ...`, `if errResp.Error.Message == "" ...`, `if errResp.Error.RequestID != reqID ...`
  - **What it does:** Lines 59–61 error `code` check karti hain; Lines 62–64 `message` non-empty check karti hain; Lines 65–67 verify karti hain ki JSON body ka `request_id` HTTP header `X-Request-ID` se 100% match karta hai!
  - **Syntax:** Struct field assertions.
  - **Why it is written that way:** Step 4 + Step 6 end-to-end integration prove karne ke liye.
- **Line 68:** `}` — Closes `assertErrorResponse`.
- **Line 69:** *(blank line)* — Spacing.
- **Lines 70–95:** `func TestHealthz(t *testing.T) { ... }`
  - **What it does:** Line 70 `TestHealthz` start karta hai; Line 71 handler banata hai; Lines 73–82 `GET /healthz` par `200`, `Content-Type: application/json`, aur `X-Request-ID` verify karte hain; Lines 84–90 JSON decode karke `payload["status"] == "ok"` verify karte hain; Lines 92–94 `POST /healthz` par `405 Method Not Allowed` verify karte hain; Line 95 function close karta hai.
  - **Syntax:** Standard `func TestXxx(t *testing.T)` function.
  - **Why it is written that way:** Step 2 ka health endpoint aur Go 1.22+ method routing test karne ke liye.
- **Line 96:** *(blank line)* — Spacing.
- **Lines 97–180:** `func TestExpenseCRUDFlow(t *testing.T) { ... }`
  - **What it does:**
    - Lines 97–98: Test start + fresh handler.
    - Lines 100–107: Empty store par `GET /v1/expenses` -> `200` aur exact `[]` verify karta hai (not `null`).
    - Lines 109–123: `POST /v1/expenses` (`"  Masala Chai "`, `1500`) -> `201`, trimmed `"Masala Chai"`, non-empty `ID`, non-zero `CreatedAt`, aur `Location: /v1/expenses/<id>` verify karta hai.
    - Line 125: `time.Sleep(2 * time.Millisecond)` taaki second item ka `CreatedAt` clearly baad ka ho.
    - Lines 127–135: Second `POST` (`"Metro Ticket"`, `4000`) -> `201` decode karta hai.
    - Lines 137–148: `GET /v1/expenses` -> `200`, length `2`, aur chronological order (`list[0].ID == exp1.ID`, `list[1].ID == exp2.ID`) verify karta hai.
    - Lines 150–161: `GET /v1/expenses/{id}` -> `200` aur fields match check karta hai.
    - Lines 163–165: `GET /v1/expenses/does-not-exist` -> `404` (`not_found`) via `assertErrorResponse`.
    - Lines 167–176: `DELETE /v1/expenses/{id}` -> `204`, zero-byte empty body (`delRec.Body.Len() == 0`), aur `X-Request-ID` header verify karta hai.
    - Lines 178–180: Delete ke baad `GET` aur `DELETE` dono par `404` (`not_found`) verify karta hai aur function band karta hai.
  - **Syntax:** Sequential end-to-end integration test inside `TestExpenseCRUDFlow`.
  - **Why it is written that way:** Step 3 + Step 5 ke saare CRUD aur sorting behaviors verify karne ke liye.
- **Line 181:** *(blank line)* — Spacing.
- **Lines 182–268:** `func TestCreateExpenseErrors(t *testing.T) { ... }`
  - **What it does:**
    - Lines 182–183: Test start + fresh handler.
    - Lines 185–259: Anonymous struct slice `cases` banata hai jisme 11 invalid request payloads hain: empty body (`400`), malformed JSON (`400`), wrong field type (`400`), unknown field (`400`), extra trailing JSON (`400`), trailing garbage (`400`), empty title (`400`), whitespace title (`400`), zero amount (`400`), negative amount (`400`), aur `1<<20` se bada payload (`413 payload_too_large`).
    - Lines 261–267: `for _, tc := range cases` har case ko `t.Run(tc.name, ...)` subtest ke roop mein chalata hai aur `assertErrorResponse` call karta hai.
    - Line 268: Function close karta hai.
  - **Syntax:** Go table-driven test (`[]struct{...}` + `t.Run`).
  - **Why it is written that way:** 11 error cases bina repetitive boilerplate ke saaf, readable, aur isolated subtest reports ke saath test ho sakein.
- **Line 269:** *(blank line)* — Spacing.
- **Lines 270–315:** `func TestMiddlewareRequestIDAndRecover(t *testing.T) { ... }`
  - **What it does:**
    - Lines 270–271: Test start + `h, logBuf`.
    - Lines 273–284: Valid custom `X-Request-ID: trace-custom-123` bhej kar verify karta hai ki header, JSON `request_id`, aur `slog` access log teeno mein wahi ID + `status: 404` hai.
    - Lines 286–293: Newline wale unsafe header `"bad\ninjection"` bhej kar verify karta hai ki middleware ne use reject karke naya clean ID generate kiya.
    - Lines 295–315: Ek panicking route `GET /panic` banakar exact `RequestID(AccessLog(Recover(mux)))` chain se run karta hai aur verify karta hai ki `500` JSON (`internal_error`) mila, `"panic recovered"` stack log hua, aur `AccessLog` ne `"status":500` record kiya!
  - **Syntax:** `panic(...)` inside isolated `httptest` mux.
  - **Why it is written that way:** `Recover` + `AccessLog` + `RequestID` interaction real production flow ke bina crash kiye verify ho jaaye.
- **Line 316:** *(blank line)* — Spacing.
- **Lines 317–396:** `func TestConcurrentCreateExpenses(t *testing.T) { ... }`
  - **What it does:**
    - Line 317: Concurrency test start karta hai.
    - Line 318: `io.Discard` logger banata hai (taaki 50 goroutines shared non-mutex `bytes.Buffer` par race na karein).
    - Line 319: `httptest.NewServer(...)` se real local TCP HTTP server start karta hai ephemeral port par.
    - Line 320: `defer srv.Close()` ensures server aur idle connections test end par band hon.
    - Lines 322–327: `const total = 50`, `result` struct, aur pre-allocated `results := make([]result, total)` slice banata hai (har goroutine sirf apne index `results[idx]` par likhegi — zero shared slice append race!).
    - Lines 329–359: `var wg sync.WaitGroup` banakar 50 goroutines launch karta hai (`wg.Add(1)` loop mein launch se pehle, `defer wg.Done()` andar); har goroutine `srv.Client().Post(...)` se real HTTP `POST /v1/expenses` bhejti hai, `201` aur `X-Request-ID` check karti hai (`t.Errorf` use karke, `t.Fatalf` nahi!), aur response decode karke `results[idx]` mein rakhti hai; Line 359 `wg.Wait()` sab 50 goroutines complete hone ka wait karta hai.
    - Lines 361–373: Main test goroutine par saare 50 `results` check karta hai ki koi error nahi aaya, koi ID empty nahi, aur `seenIDs` map se confirm karta hai ki sabhi 50 IDs unique hain.
    - Lines 375–396: `srv.Client().Get(srv.URL + "/v1/expenses")` chalakar confirm karta hai ki `200 OK`, exactly `50` items hain, aur `CreatedAt` non-decreasing sorted order mein hai; Line 396 function band karta hai.
  - **Syntax:** `httptest.NewServer` + `sync.WaitGroup` + `go func(idx int)`.
  - **Why it is written that way:** Step 8 requirement: 50 concurrent POST requests real HTTP pipeline + mutex + ID generator + sort par under `go test -race ./...` verify karne ke liye.

---

## 3. Naye Go Concepts (Chhote Separate Examples Ke Saath)

### Concept 1: `httptest.NewRequest` & `httptest.NewRecorder`
Bina TCP port khole fast in-memory HTTP handler test karne ka tareeqa.
```go
req := httptest.NewRequest(http.MethodGet, "/healthz", nil)
rec := httptest.NewRecorder()
handler.ServeHTTP(rec, req)
// rec.Code, rec.Header(), rec.Body check kar sakte hain
```

### Concept 2: `httptest.NewServer`
Real local socket (`127.0.0.1:<random-port>`) par temporary test HTTP server chalata hai — real concurrent HTTP client tests ke liye best.
```go
srv := httptest.NewServer(handler)
defer srv.Close()
resp, err := srv.Client().Get(srv.URL + "/healthz")
```

### Concept 3: Table-Driven Tests + `t.Run` + `t.Helper()`
Ek slice mein saare input/expected cases rakh kar `t.Run` se named subtests chalate hain.
```go
tests := []struct{ in, want int }{{1, 2}, {2, 4}}
for _, tc := range tests {
	t.Run(fmt.Sprintf("%d", tc.in), func(t *testing.T) {
		if tc.in*2 != tc.want {
			t.Fatalf("got %d, want %d", tc.in*2, tc.want)
		}
	})
}
```

### Concept 4: `sync.WaitGroup` & Goroutine Test Rule (`t.Errorf`, Not `t.Fatalf`)
Background goroutine mein `t.Fatalf` call karne se sirf woh goroutine exit hoti hai (`go vet` warn karta hai); background mein `t.Errorf` ya error channel/slice use karte hain.
```go
var wg sync.WaitGroup
for i := 0; i < 10; i++ {
	wg.Add(1)
	go func() {
		defer wg.Done()
		// Safe work; error par t.Errorf use karein, t.Fatalf nahi
	}()
}
wg.Wait()
```

### Concept 5: Go Race Detector (`go test -race ./...`)
`-race` flag runtime par har shared memory read/write ko instrument karke concurrent data races pakadta hai (e.g., agar `Store` mein `sync.RWMutex` na ho toh `-race` turant `WARNING: DATA RACE` fail dega).

---

## 4. Test Execution Flow (In-Memory vs Real Concurrent Server)

```text
1. Unit/Integration Tests (httptest.NewRecorder):
   doRequest -> httptest.NewRequest -> newHTTPHandler(Store, logBuf)
     └── RequestID -> AccessLog(statusRecorder) -> Recover -> mux -> Handler -> Store
     └── ResponseRecorder captures status, headers (X-Request-ID, Location), body

2. Concurrent Load Test (httptest.NewServer + 50 Goroutines):
   TestConcurrentCreateExpenses
     ├── Starts httptest.NewServer(newHTTPHandler(Store, io.Discard))
     ├── Spawns 50 goroutines with wg.Add(1)
     │      └── Each goroutine sends real HTTP POST /v1/expenses via srv.Client()
     │      └── Store.mu.Lock() serializes map writes safely
     │      └── Writes decoded Expense to its own slot results[idx] (race-free!)
     ├── wg.Wait() waits for all 50 requests
     ├── Verifies 50 unique IDs
     └── Calls GET /v1/expenses -> verifies len == 50 and CreatedAt sorted
```

---

## 5. Common Mistakes Aur Agar Important Line Hata Dein Toh Kya Tootega?

### Common Beginner Mistakes
1. **Shared `bytes.Buffer` ko 50 concurrent goroutines ke test mein use kar lena:**
   `bytes.Buffer` thread-safe nahi hota! Agar `TestConcurrentCreateExpenses` mein `&logBuf` pass karte, toh `AccessLog` ke 50 parallel writes par `go test -race` fail ho jaata (`io.Discard` safe hai).
2. **Goroutine ke andar `t.Fatalf` call karna:**
   `t.Fatalf` internally `runtime.Goexit()` chalata hai — agar goroutine `defer wg.Done()` ke baad ya pehle galat jagah exit ho ya test state corrupt ho, `go vet` error dega; hamesha `results[idx]` ya `t.Errorf` use karein.
3. **`wg.Add(1)` ko `go func()` ke ANDAR likhna:**
   Agar `wg.Add(1)` goroutine ke andar likha ho, toh `wg.Wait()` pehle hi `0` dekh kar return ho sakta hai before goroutines even start!
4. **Concurrent goroutines se ek hi slice mein `append` karna bina mutex ke:**
   `results = append(results, ...)` race condition hai! Pre-allocated `results := make([]result, total)` mein `results[idx] = ...` likhna race-free hota hai.
5. **`defer srv.Close()` aur `defer resp.Body.Close()` bhool jaana:**
   File descriptors aur HTTP keep-alive connections leak hote hain (`-race` ya shutdown hang ho sakta hai).

### Agar Important Line Hata Dein Toh Kya Tootega?
- **Line 20 / 27 / 42 (`t.Helper()`) hata dein:**
  Test pass/fail toh hoga, par fail hone par terminal mein error line `main_test.go:44` (helper ke andar) dikhegi, caller test case ki exact line nahi.
- **Line 318 (`io.Discard`) badal kar `&logBuf` kar dein:**
  `go test -race ./...` **`WARNING: DATA RACE`** ke saath fail ho jayega kyunki 50 goroutines ek saath `bytes.Buffer` mein likhengi!
- **Line 320 (`defer srv.Close()`) hata dein:**
  Test binary open listening sockets aur idle HTTP goroutines leak karegi.
- **Line 359 (`wg.Wait()`) hata dein:**
  Loops 50 goroutines finish hone se pehle hi `seenIDs` aur `GET /v1/expenses` check kar lenge — tests randomly fail honge aur `results[idx]` par data race hogi!

---

## 6. Is Step Ko Test Karne Ke Commands Aur Expected Output

1. **Formatting check:**
   ```bash
   gofmt -l .
   ```
   **Expected output:** *(no output, exit code 0)*

2. **Static analysis:**
   ```bash
   go vet ./...
   ```
   **Expected output:** *(no output, exit code 0)*

3. **Normal tests:**
   ```bash
   go test ./...
   ```
   **Expected output:**
   ```text
   ok  	github.com/Abhishekkumar122003/expense-api/cmd/api	...
   ?   	github.com/Abhishekkumar122003/expense-api/internal/expense	[no test files]
   ?   	github.com/Abhishekkumar122003/expense-api/internal/httpx	[no test files]
   ```

4. **Race detector ke saath verbose tests:**
   ```bash
   go test -race -v ./...
   ```
   **Expected output:**
   ```text
   === RUN   TestHealthz
   --- PASS: TestHealthz (0.00s)
   === RUN   TestExpenseCRUDFlow
   --- PASS: TestExpenseCRUDFlow (0.00s)
   === RUN   TestCreateExpenseErrors
   ... (all 11 subtests PASS)
   === RUN   TestMiddlewareRequestIDAndRecover
   --- PASS: TestMiddlewareRequestIDAndRecover (0.00s)
   === RUN   TestConcurrentCreateExpenses
   --- PASS: TestConcurrentCreateExpenses (0.02s)
   PASS
   ok  	github.com/Abhishekkumar122003/expense-api/cmd/api	...
   ```

---

## 7. Teen Practice Questions (Answers Neeche Hain)

1. **Question 1:** `TestConcurrentCreateExpenses` mein humne logger ke liye `bytes.Buffer` ke bajaye `io.Discard` kyun pass kiya?
2. **Question 2:** Agar hum `TestConcurrentCreateExpenses` mein `results := make([]result, total)` ke bajaye `var results []result` aur goroutines ke andar `results = append(results, ...)` likh dein, toh `go test -race ./...` kya report karega?
3. **Question 3:** `TestCreateExpenseErrors` mein jab hum `1<<20` se bada JSON body bhejte hain, toh HTTP `400` ke bajaye `413` kyun aata hai, aur us response mein `request_id` kahan se aata hai?

---

### Answers

1. **Answer 1:** `bytes.Buffer` concurrent writes ke liye thread-safe nahi hai. 50 goroutines ek saath `AccessLog` chalati hain, isliye `bytes.Buffer` dene par `go test -race` data race pakad leta; `io.Discard` concurrent-safe hai.
2. **Answer 2:** `WARNING: DATA RACE`! Kyunki 50 goroutines ek hi slice header aur backing array par bina mutex ke concurrently write (`append`) karengi. Pre-allocated slice mein har goroutine alag index `results[idx]` par likhti hai, jo race-free hai.
3. **Answer 3:** `httpx.DecodeJSON` `http.MaxBytesReader` se 1 MB limit lagata hai aur limit cross hone par `*http.MaxBytesError` ko `413 Payload Too Large` (`*httpx.DecodeError`) mein map karta hai. Handler `writeAPIError` ke through `httpx.RequestIDFromContext(r.Context())` read karta hai jo outermost `RequestID` middleware ne context aur `X-Request-ID` header mein daala tha.
