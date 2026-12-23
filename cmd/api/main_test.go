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
