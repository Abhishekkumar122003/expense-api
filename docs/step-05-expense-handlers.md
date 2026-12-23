# Step 5: Expense CRUD HTTP Endpoints (`POST`, `GET`, `DELETE`)

## 1. Humne Kya Banaya Aur Production Backend Ko Iski Zaroorat Kyun Hai?

Is step mein humne Step 3 ke `Store` aur Step 4 ke `httpx` helpers ko jodd kar char real REST endpoints banaye aur wire kiye:

1. **`POST /v1/expenses`**: JSON decode karta hai, validate karta hai (`Title` empty na ho, `Amount > 0`), store mein save karta hai, `Location` header set karta hai, aur `201 Created` ke saath saved `Expense` return karta hai.
2. **`GET /v1/expenses`**: Store se sorted list lekar `200 OK` ke saath JSON array return karta hai (empty ho toh `[]`).
3. **`GET /v1/expenses/{id}`**: URL se `id` nikal kar expense dhoondhta hai — milne par `200 OK`, na milne par `404 Not Found`.
4. **`DELETE /v1/expenses/{id}`**: Expense delete karta hai — milne par `204 No Content` (empty body), na milne par `404 Not Found`.

### Production backend ko iski zaroorat kyun hai?
- **Separation of Concerns (Handler vs Store)**: HTTP handler sirf HTTP protocol ka kaam karta hai (JSON parse, input validate, status code aur headers decide karna). Storage logic `Store` ke andar rehti hai. Kal agar in-memory map ki jagah PostgreSQL lagana ho, toh handlers almost unchanged rahenge.
- **Input DTO (`createExpenseRequest`)**: User se direct `Expense` struct decode karne ke bajaye chhota request struct lene se user apni taraf se fake `id` ya `created_at` inject nahi kar sakta (Mass Assignment protection).
- **Clear REST semantics (`201`, `200`, `204`, `400`, `404`, `413`)**: Clients, gateways, aur tests exact HTTP status codes par rely karte hain — create par `201 + Location`, empty delete par `204` (bina body), missing resource par `404`.
- **Route versioning (`/v1/...`)**: Kal ko v2 API laani ho bina purane mobile apps tode, toh `/v1/` prefix pehle se ready rehta hai.

---

## 2. Har File Ka Full Code Aur Line-by-Line Explanation

### File 1 (Created): `internal/expense/handler.go`

```go
package expense

import (
	"errors"
	"log"
	"net/http"
	"strings"

	"github.com/Abhishekkumar122003/expense-api/internal/httpx"
)

// Handler serves HTTP endpoints for managing expenses.
type Handler struct {
	store *Store
}

type createExpenseRequest struct {
	Title  string `json:"title"`
	Amount int64  `json:"amount"`
}

// NewHandler creates a Handler backed by the given Store.
func NewHandler(store *Store) *Handler {
	return &Handler{store: store}
}

// RegisterRoutes registers all expense endpoints on mux.
func (h *Handler) RegisterRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /v1/expenses", h.Create)
	mux.HandleFunc("GET /v1/expenses", h.List)
	mux.HandleFunc("GET /v1/expenses/{id}", h.Get)
	mux.HandleFunc("DELETE /v1/expenses/{id}", h.Delete)
}

// Create handles POST /v1/expenses.
func (h *Handler) Create(w http.ResponseWriter, r *http.Request) {
	var req createExpenseRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		var de *httpx.DecodeError
		if errors.As(err, &de) {
			writeAPIError(w, r, de.Status, de.Code, de.Message)
			return
		}
		writeAPIError(w, r, http.StatusBadRequest, "invalid_json", "invalid request body")
		return
	}

	title := strings.TrimSpace(req.Title)
	if title == "" {
		writeAPIError(w, r, http.StatusBadRequest, "validation_error", "title must not be empty")
		return
	}
	if req.Amount <= 0 {
		writeAPIError(w, r, http.StatusBadRequest, "validation_error", "amount must be greater than 0")
		return
	}

	exp, err := h.store.Create(title, req.Amount)
	if err != nil {
		log.Printf("create expense: %v", err)
		writeAPIError(w, r, http.StatusInternalServerError, "internal_error", "failed to create expense")
		return
	}

	w.Header().Set("Location", "/v1/expenses/"+exp.ID)
	if err := httpx.WriteJSON(w, http.StatusCreated, exp); err != nil {
		log.Printf("write create expense response: %v", err)
	}
}

// List handles GET /v1/expenses.
func (h *Handler) List(w http.ResponseWriter, r *http.Request) {
	items := h.store.List()
	if err := httpx.WriteJSON(w, http.StatusOK, items); err != nil {
		log.Printf("write list expenses response: %v", err)
	}
}

// Get handles GET /v1/expenses/{id}.
func (h *Handler) Get(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if id == "" {
		writeAPIError(w, r, http.StatusBadRequest, "invalid_id", "expense id is required")
		return
	}

	exp, err := h.store.Get(id)
	if err != nil {
		handleLookupError(w, r, "get", id, err)
		return
	}

	if err := httpx.WriteJSON(w, http.StatusOK, exp); err != nil {
		log.Printf("write get expense response: %v", err)
	}
}

// Delete handles DELETE /v1/expenses/{id}.
func (h *Handler) Delete(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if id == "" {
		writeAPIError(w, r, http.StatusBadRequest, "invalid_id", "expense id is required")
		return
	}

	if err := h.store.Delete(id); err != nil {
		handleLookupError(w, r, "delete", id, err)
		return
	}

	w.WriteHeader(http.StatusNoContent)
}

func handleLookupError(w http.ResponseWriter, r *http.Request, action, id string, err error) {
	if errors.Is(err, ErrNotFound) {
		writeAPIError(w, r, http.StatusNotFound, "not_found", "expense not found")
		return
	}
	log.Printf("%s expense %q: %v", action, id, err)
	writeAPIError(w, r, http.StatusInternalServerError, "internal_error", "failed to "+action+" expense")
}

func writeAPIError(w http.ResponseWriter, _ *http.Request, status int, code, message string) {
	httpx.WriteError(w, status, code, message, "")
}
```

#### Line-by-line Explanation (`internal/expense/handler.go`)

- **Line 1:** `package expense`
  - **What it does:** Is file ko `expense` package mein rakhta hai (isliye `Store`, `Expense`, aur `ErrNotFound` seedha use ho sakte hain).
  - **Syntax:** `package expense`.
  - **Why it is written that way:** Domain ke model, store, aur handlers ek hi cohesive package `internal/expense` mein rehte hain.
- **Line 2:** *(blank line)*
  - **What it does:** Package declaration aur imports ko separate karta hai.
  - **Syntax:** Empty line.
  - **Why it is written that way:** `gofmt` convention.
- **Line 3:** `import (`
  - **What it does:** Import block start karta hai.
  - **Syntax:** `import (`.
  - **Why it is written that way:** Multiple imports group karne ke liye.
- **Line 4:** `	"errors"`
  - **What it does:** `errors.As` aur `errors.Is` ke liye `errors` package import karta hai.
  - **Syntax:** `"errors"`.
  - **Why it is written that way:** `*httpx.DecodeError` aur `ErrNotFound` ko safely detect karne ke liye.
- **Line 5:** `	"log"`
  - **What it does:** Internal failures aur response-write errors log karne ke liye `log` import karta hai.
  - **Syntax:** `"log"`.
  - **Why it is written that way:** Unexpected errors silent na rahein (Step 6 mein structured logging middleware bhi judega).
- **Line 6:** `	"net/http"`
  - **What it does:** HTTP types (`http.ResponseWriter`, `*http.Request`, `*http.ServeMux`) aur status constants import karta hai.
  - **Syntax:** `"net/http"`.
  - **Why it is written that way:** HTTP handlers aur route registration ke liye.
- **Line 7:** `	"strings"`
  - **What it does:** `strings.TrimSpace` ke liye `strings` package import karta hai.
  - **Syntax:** `"strings"`.
  - **Why it is written that way:** Sirf spaces wali string `"   "` ko empty title maan kar reject karne ke liye.
- **Line 8:** *(blank line)*
  - **What it does:** Standard library imports ko hamare internal module imports se alag karta hai.
  - **Syntax:** Empty line inside `import (...)`.
  - **Why it is written that way:** Go community ka standard convention hai ki stdlib imports upar, blank line, aur apne module imports neeche rakhe jaate hain.
- **Line 9:** `	"github.com/Abhishekkumar122003/expense-api/internal/httpx"`
  - **What it does:** Hamare Step 4 mein banaye `httpx` package ko import karta hai.
  - **Syntax:** Full module-qualified import path.
  - **Why it is written that way:** `httpx.DecodeJSON`, `httpx.WriteJSON`, `httpx.WriteError`, aur `*httpx.DecodeError` reuse karne ke liye.
- **Line 10:** `)`
  - **What it does:** Import block close karta hai.
  - **Syntax:** Closing parenthesis `)`.
  - **Why it is written that way:** Imports complete karne ke liye.
- **Line 11:** *(blank line)*
  - **What it does:** Imports aur structs ko separate karta hai.
  - **Syntax:** Empty line.
  - **Why it is written that way:** Visual clarity.
- **Line 12:** `// Handler serves HTTP endpoints for managing expenses.`
  - **What it does:** `Handler` struct ka doc comment.
  - **Syntax:** `// Handler ...`.
  - **Why it is written that way:** Go doc standard.
- **Line 13:** `type Handler struct {`
  - **What it does:** Exported `Handler` struct define karta hai jo expense HTTP handlers ko hold karega.
  - **Syntax:** `type Handler struct {`.
  - **Why it is written that way:** Global variables use karne ke bajaye `store` dependency ko struct field mein inject karna clean aur testable hota hai.
- **Line 14:** `	store *Store`
  - **What it does:** Unexported `*Store` pointer field rakhta hai.
  - **Syntax:** `store *Store`.
  - **Why it is written that way:** Sabhi handler methods (`Create`, `List`, `Get`, `Delete`) isi shared `Store` par kaam karenge.
- **Line 15:** `}`
  - **What it does:** `Handler` struct band karta hai.
  - **Syntax:** Closing brace `}`.
  - **Why it is written that way:** Struct definition close karne ke liye.
- **Line 16:** *(blank line)*
  - **What it does:** `Handler` aur `createExpenseRequest` ko alag karta hai.
  - **Syntax:** Empty line.
  - **Why it is written that way:** Readability.
- **Line 17:** `type createExpenseRequest struct {`
  - **What it does:** `POST /v1/expenses` ke JSON input body ke liye unexported request struct define karta hai.
  - **Syntax:** `type createExpenseRequest struct {`.
  - **Why it is written that way:** Client sirf `title` aur `amount` bhej sake; agar user payload mein `"id"` ya `"created_at"` bheje toh `DisallowUnknownFields` turant reject kar de!
- **Line 18:** `` 	Title  string `json:"title"` ``
  - **What it does:** JSON key `"title"` ko string field `Title` mein decode karne ke liye define karta hai.
  - **Syntax:** Struct field with JSON tag.
  - **Why it is written that way:** Input contract explicit rakhne ke liye.
- **Line 19:** `` 	Amount int64  `json:"amount"` ``
  - **What it does:** JSON key `"amount"` ko `int64` (paise) field `Amount` mein decode karne ke liye define karta hai.
  - **Syntax:** Struct field with JSON tag.
  - **Why it is written that way:** Integer paise validate aur store karne ke liye.
- **Line 20:** `}`
  - **What it does:** `createExpenseRequest` struct band karta hai.
  - **Syntax:** Closing brace `}`.
  - **Why it is written that way:** Struct complete karne ke liye.
- **Line 21:** *(blank line)*
  - **What it does:** Structs aur constructor ko separate karta hai.
  - **Syntax:** Empty line.
  - **Why it is written that way:** Clean spacing.
- **Line 22:** `// NewHandler creates a Handler backed by the given Store.`
  - **What it does:** `NewHandler` constructor ka doc comment.
  - **Syntax:** `// NewHandler ...`.
  - **Why it is written that way:** Go doc standard.
- **Line 23:** `func NewHandler(store *Store) *Handler {`
  - **What it does:** `store *Store` dependency lekar initialized `*Handler` return karta hai.
  - **Syntax:** `func NewHandler(store *Store) *Handler {`.
  - **Why it is written that way:** `cmd/api/main.go` aur tests cleanly `Handler` instantiate kar sakein.
- **Line 24:** `	return &Handler{store: store}`
  - **What it does:** `store` field populate karke `*Handler` pointer return karta hai.
  - **Syntax:** `return &Handler{store: store}`.
  - **Why it is written that way:** Compact single-line struct pointer return.
- **Line 25:** `}`
  - **What it does:** `NewHandler` band karta hai.
  - **Syntax:** Closing brace `}`.
  - **Why it is written that way:** Function end karne ke liye.
- **Line 26:** *(blank line)*
  - **What it does:** Constructor aur `RegisterRoutes` ko separate karta hai.
  - **Syntax:** Empty line.
  - **Why it is written that way:** Visual separation.
- **Line 27:** `// RegisterRoutes registers all expense endpoints on mux.`
  - **What it does:** `RegisterRoutes` ka doc comment.
  - **Syntax:** `// RegisterRoutes ...`.
  - **Why it is written that way:** Route wiring document karne ke liye.
- **Line 28:** `func (h *Handler) RegisterRoutes(mux *http.ServeMux) {`
  - **What it does:** `*Handler` ke saare routes ek `http.ServeMux` par register karta hai.
  - **Syntax:** Method `func (h *Handler) RegisterRoutes(mux *http.ServeMux) {`.
  - **Why it is written that way:** `main.go` ko har individual route manually wire nahi karna padta — route patterns `expense` package ke paas hi encapsulated rehte hain.
- **Line 29:** `	mux.HandleFunc("POST /v1/expenses", h.Create)`
  - **What it does:** `POST /v1/expenses` ko `h.Create` method value se bind karta hai.
  - **Syntax:** Go 1.22+ method+path pattern + method value `h.Create`.
  - **Why it is written that way:** Sirf `POST` method allow karne ke liye (`PUT /v1/expenses` par Go `405` dega).
- **Line 30:** `	mux.HandleFunc("GET /v1/expenses", h.List)`
  - **What it does:** `GET /v1/expenses` ko `h.List` par map karta hai.
  - **Syntax:** `mux.HandleFunc("GET /v1/expenses", h.List)`.
  - **Why it is written that way:** Sabhi expenses list karne ke liye.
- **Line 31:** `	mux.HandleFunc("GET /v1/expenses/{id}", h.Get)`
  - **What it does:** Dynamic path segment `{id}` wale `GET` route ko `h.Get` par map karta hai.
  - **Syntax:** Go 1.22+ wildcard segment `{id}`.
  - **Why it is written that way:** `/v1/expenses/abc123` jaisi URLs se `id` extract karne ke liye.
- **Line 32:** `	mux.HandleFunc("DELETE /v1/expenses/{id}", h.Delete)`
  - **What it does:** Dynamic path segment `{id}` wale `DELETE` route ko `h.Delete` par map karta hai.
  - **Syntax:** `mux.HandleFunc("DELETE /v1/expenses/{id}", h.Delete)`.
  - **Why it is written that way:** Specific expense delete karne ke liye.
- **Line 33:** `}`
  - **What it does:** `RegisterRoutes` band karta hai.
  - **Syntax:** Closing brace `}`.
  - **Why it is written that way:** Method end karne ke liye.
- **Line 34:** *(blank line)*
  - **What it does:** Route registration aur handler methods ko separate karta hai.
  - **Syntax:** Empty line.
  - **Why it is written that way:** Readability.
- **Line 35:** `// Create handles POST /v1/expenses.`
  - **What it does:** `Create` method ka doc comment.
  - **Syntax:** `// Create ...`.
  - **Why it is written that way:** Go doc standard.
- **Line 36:** `func (h *Handler) Create(w http.ResponseWriter, r *http.Request) {`
  - **What it does:** `POST /v1/expenses` ka HTTP handler method define karta hai.
  - **Syntax:** `http.HandlerFunc`-compatible method signature.
  - **Why it is written that way:** `mux.HandleFunc` mein seedha `h.Create` pass kar sakein.
- **Line 37:** `	var req createExpenseRequest`
  - **What it does:** Decoded JSON store karne ke liye local struct variable `req` banata hai.
  - **Syntax:** `var req createExpenseRequest`.
  - **Why it is written that way:** Zero-initialized struct mein `DecodeJSON` pointer `&req` pass karne ke liye.
- **Line 38:** `	if err := httpx.DecodeJSON(w, r, &req); err != nil {`
  - **What it does:** Step 4 ke `DecodeJSON` se `r.Body` decode karta hai (1 MB limit, no unknown fields, no extra trailing data) aur error check karta hai.
  - **Syntax:** `if err := httpx.DecodeJSON(w, r, &req); err != nil {`.
  - **Why it is written that way:** Har endpoint mein duplicate JSON parsing logic likhne se bachne ke liye.
- **Line 39:** `		var de *httpx.DecodeError`
  - **What it does:** `*httpx.DecodeError` match karne ke liye target pointer declare karta hai.
  - **Syntax:** `var de *httpx.DecodeError`.
  - **Why it is written that way:** `400` (bad JSON/unknown key) aur `413` (payload > 1 MB) status codes extract karne ke liye.
- **Line 40:** `		if errors.As(err, &de) {`
  - **What it does:** Check karta hai ki decode error `*httpx.DecodeError` hai kya.
  - **Syntax:** `if errors.As(err, &de) {`.
  - **Why it is written that way:** Sahi HTTP status (`400` ya `413`) aur message client ko bhejne ke liye.
- **Line 41:** `			writeAPIError(w, r, de.Status, de.Code, de.Message)`
  - **What it does:** `DecodeError` ke status, code, aur message se standardized JSON error bhejta hai.
  - **Syntax:** Helper call `writeAPIError(...)`.
  - **Why it is written that way:** `writeAPIError` use karne se Step 6 mein jab `RequestID` middleware aayega, tab sirf ek hi jagah `request_id` wire karna padega.
- **Line 42:** `			return`
  - **What it does:** Handler execution yahin stop karta hai taaki aage store write na ho.
  - **Syntax:** `return`.
  - **Why it is written that way:** Error response bhejne ke baad handler turant exit hona chahiye.
- **Line 43:** `		}`
  - **What it does:** `if errors.As` block band karta hai.
  - **Syntax:** Closing brace `}`.
  - **Why it is written that way:** Block end karne ke liye.
- **Line 44:** `		writeAPIError(w, r, http.StatusBadRequest, "invalid_json", "invalid request body")`
  - **What it does:** Agar koi rare non-`DecodeError` decode failure ho, toh generic safe `400` error bhejta hai.
  - **Syntax:** `writeAPIError(...)`.
  - **Why it is written that way:** Internal read errors client ko raw expose na hon.
- **Line 45:** `		return`
  - **What it does:** Handler exit karta hai.
  - **Syntax:** `return`.
  - **Why it is written that way:** Invalid request aage na badhe.
- **Line 46:** `	}`
  - **What it does:** `DecodeJSON` error `if` block band karta hai.
  - **Syntax:** Closing brace `}`.
  - **Why it is written that way:** Block end karne ke liye.
- **Line 47:** *(blank line)*
  - **What it does:** JSON decoding aur business validation ko separate karta hai.
  - **Syntax:** Empty line.
  - **Why it is written that way:** Clean step-by-step readability.
- **Line 48:** `	title := strings.TrimSpace(req.Title)`
  - **What it does:** `req.Title` ke aage-peeche ke spaces/tabs/newlines hatata hai.
  - **Syntax:** `title := strings.TrimSpace(req.Title)`.
  - **Why it is written that way:** Agar koi `"   "` (sirf spaces) bheje toh woh blank mana jaaye, aur valid titles mein extra whitespace clean ho jaaye.
- **Line 49:** `	if title == "" {`
  - **What it does:** Validate karta hai ki trimmed `title` empty toh nahi hai.
  - **Syntax:** `if title == "" {`.
  - **Why it is written that way:** Step 5 requirement: `Title not empty`.
- **Line 50:** `		writeAPIError(w, r, http.StatusBadRequest, "validation_error", "title must not be empty")`
  - **What it does:** Empty title par `400 Bad Request` + `"validation_error"` JSON bhejta hai.
  - **Syntax:** `writeAPIError(...)`.
  - **Why it is written that way:** Clear error code aur message dene ke liye.
- **Line 51:** `		return`
  - **What it does:** Handler yahin return karta hai.
  - **Syntax:** `return`.
  - **Why it is written that way:** Invalid expense store mein save na ho.
- **Line 52:** `	}`
  - **What it does:** Title check `if` block band karta hai.
  - **Syntax:** Closing brace `}`.
  - **Why it is written that way:** Block end karne ke liye.
- **Line 53:** `	if req.Amount <= 0 {`
  - **What it does:** Validate karta hai ki `Amount` zero ya negative toh nahi hai.
  - **Syntax:** `if req.Amount <= 0 {`.
  - **Why it is written that way:** Step 5 requirement: `Amount > 0` (0 ya negative paise ka expense valid nahi hota).
- **Line 54:** `		writeAPIError(w, r, http.StatusBadRequest, "validation_error", "amount must be greater than 0")`
  - **What it does:** Invalid amount par `400 Bad Request` + `"validation_error"` JSON bhejta hai.
  - **Syntax:** `writeAPIError(...)`.
  - **Why it is written that way:** Clear validation feedback.
- **Line 55:** `		return`
  - **What it does:** Handler return karta hai.
  - **Syntax:** `return`.
  - **Why it is written that way:** Store write skip karne ke liye.
- **Line 56:** `	}`
  - **What it does:** Amount check `if` block band karta hai.
  - **Syntax:** Closing brace `}`.
  - **Why it is written that way:** Block end karne ke liye.
- **Line 57:** *(blank line)*
  - **What it does:** Validation aur store creation ko alag karta hai.
  - **Syntax:** Empty line.
  - **Why it is written that way:** Visual clarity.
- **Line 58:** `	exp, err := h.store.Create(title, req.Amount)`
  - **What it does:** Validated `title` aur `req.Amount` ko `Store.Create` mein save karta hai.
  - **Syntax:** `exp, err := h.store.Create(title, req.Amount)`.
  - **Why it is written that way:** Thread-safe storage, ID generation, aur UTC timestamp creation `Store` handle karta hai.
- **Line 59:** `	if err != nil {`
  - **What it does:** Check karta hai ki store write/ID generation mein internal error toh nahi aaya.
  - **Syntax:** `if err != nil {`.
  - **Why it is written that way:** Error hone par `201` ke bajaye `500` bhejne ke liye.
- **Line 60:** `		log.Printf("create expense: %v", err)`
  - **What it does:** Internal error server logs mein record karta hai.
  - **Syntax:** `log.Printf("...", err)`.
  - **Why it is written that way:** Root cause developers logs mein dekh sakein bina client ko internal details dikhaye.
- **Line 61:** `		writeAPIError(w, r, http.StatusInternalServerError, "internal_error", "failed to create expense")`
  - **What it does:** Client ko safe `500 Internal Server Error` JSON response bhejta hai.
  - **Syntax:** `writeAPIError(...)`.
  - **Why it is written that way:** Internal details hide karte hue standard error format return karna.
- **Line 62:** `		return`
  - **What it does:** Handler exit karta hai.
  - **Syntax:** `return`.
  - **Why it is written that way:** Success response na bheja jaaye.
- **Line 63:** `	}`
  - **What it does:** Store error block close karta hai.
  - **Syntax:** Closing brace `}`.
  - **Why it is written that way:** Block end karne ke liye.
- **Line 64:** *(blank line)*
  - **What it does:** Store step aur response step ko separate karta hai.
  - **Syntax:** Empty line.
  - **Why it is written that way:** Readability.
- **Line 65:** `	w.Header().Set("Location", "/v1/expenses/"+exp.ID)`
  - **What it does:** `201 Created` response ke saath `Location` header set karta hai jisme naye resource ka URI path hota hai.
  - **Syntax:** `w.Header().Set("Location", ...)` — `WriteJSON` (jo `WriteHeader` call karta hai) se PEHLE set kiya gaya hai!
  - **Why it is written that way:** HTTP REST standard (RFC 9110) ke mutabik `201 Created` par `Location` header batata hai ki naya resource kis URL par milega.
- **Line 66:** `	if err := httpx.WriteJSON(w, http.StatusCreated, exp); err != nil {`
  - **What it does:** Created `exp` ko `201 Created` status ke saath JSON mein bhejta hai.
  - **Syntax:** `if err := httpx.WriteJSON(w, http.StatusCreated, exp); err != nil {`.
  - **Why it is written that way:** Step 5 requirement (`201`) aur `WriteJSON` error check karne ke liye.
- **Line 67:** `		log.Printf("write create expense response: %v", err)`
  - **What it does:** Response write fail hone par log karta hai.
  - **Syntax:** `log.Printf(...)`.
  - **Why it is written that way:** Write error silent na chhoote.
- **Lines 68–69:** `	}` aur `}`
  - **What it does:** Line 68 `if` block ko aur Line 69 `Create` method ko band karta hai.
  - **Syntax:** Closing braces `}`.
  - **Why it is written that way:** Method end karne ke liye.
- **Line 70:** *(blank line)*
  - **What it does:** `Create` aur `List` methods ko alag karta hai.
  - **Syntax:** Empty line.
  - **Why it is written that way:** Visual clarity.
- **Line 71:** `// List handles GET /v1/expenses.`
  - **What it does:** `List` method ka doc comment.
  - **Syntax:** `// List ...`.
  - **Why it is written that way:** Go doc standard.
- **Line 72:** `func (h *Handler) List(w http.ResponseWriter, r *http.Request) {`
  - **What it does:** `GET /v1/expenses` ka HTTP handler method define karta hai.
  - **Syntax:** `http.HandlerFunc` signature.
  - **Why it is written that way:** Saare stored expenses sorted JSON array mein return karne ke liye.
- **Line 73:** `	items := h.store.List()`
  - **What it does:** Store se `CreatedAt`-sorted slice `[]Expense` leta hai.
  - **Syntax:** `items := h.store.List()`.
  - **Why it is written that way:** Store already non-nil empty slice aur deterministic sort handle karta hai.
- **Line 74:** `	if err := httpx.WriteJSON(w, http.StatusOK, items); err != nil {`
  - **What it does:** `items` ko `200 OK` status ke saath JSON array (`[]` ya `[{...}]`) mein likhta hai.
  - **Syntax:** `if err := httpx.WriteJSON(w, http.StatusOK, items); err != nil {`.
  - **Why it is written that way:** Step 5 requirement: `GET /v1/expenses (200)`.
- **Line 75:** `		log.Printf("write list expenses response: %v", err)`
  - **What it does:** Write error log karta hai.
  - **Syntax:** `log.Printf(...)`.
  - **Why it is written that way:** Debugging visibility.
- **Lines 76–77:** `	}` aur `}`
  - **What it does:** Line 76 `if` block ko aur Line 77 `List` method ko band karta hai.
  - **Syntax:** Closing braces `}`.
  - **Why it is written that way:** Method end karne ke liye.
- **Line 78:** *(blank line)*
  - **What it does:** `List` aur `Get` ke beech separation.
  - **Syntax:** Empty line.
  - **Why it is written that way:** Visual clarity.
- **Line 79:** `// Get handles GET /v1/expenses/{id}.`
  - **What it does:** `Get` method ka doc comment.
  - **Syntax:** `// Get ...`.
  - **Why it is written that way:** Go doc standard.
- **Line 80:** `func (h *Handler) Get(w http.ResponseWriter, r *http.Request) {`
  - **What it does:** Single expense fetch endpoint ka handler define karta hai.
  - **Syntax:** `http.HandlerFunc` signature.
  - **Why it is written that way:** `GET /v1/expenses/{id}` serve karne ke liye.
- **Line 81:** `	id := r.PathValue("id")`
  - **What it does:** Go 1.22+ `ServeMux` dwara match kiye gaye `{id}` path segment ki value nikalta hai.
  - **Syntax:** `r.PathValue("id")`.
  - **Why it is written that way:** Ab string splitting (`strings.TrimPrefix(r.URL.Path, ...)`) ki zaroorat nahi — stdlib seedha named path parameter deta hai!
- **Line 82:** `	if id == "" {`
  - **What it does:** Defensive guard ki agar handler directly test kiya jaaye bina `ServeMux` path value set kiye, toh empty ID reject ho.
  - **Syntax:** `if id == "" {`.
  - **Why it is written that way:** Extra safety.
- **Line 83:** `		writeAPIError(w, r, http.StatusBadRequest, "invalid_id", "expense id is required")`
  - **What it does:** Missing ID par `400` JSON error bhejta hai.
  - **Syntax:** `writeAPIError(...)`.
  - **Why it is written that way:** Clear validation message.
- **Line 84:** `		return`
  - **What it does:** Handler return karta hai.
  - **Syntax:** `return`.
  - **Why it is written that way:** Store lookup skip karne ke liye.
- **Line 85:** `	}`
  - **What it does:** `if id == ""` block band karta hai.
  - **Syntax:** Closing brace `}`.
  - **Why it is written that way:** Block end karne ke liye.
- **Line 86:** *(blank line)*
  - **What it does:** Path extraction aur store lookup ko separate karta hai.
  - **Syntax:** Empty line.
  - **Why it is written that way:** Readability.
- **Line 87:** `	exp, err := h.store.Get(id)`
  - **What it does:** Store se `id` ke corresponding expense fetch karta hai.
  - **Syntax:** `exp, err := h.store.Get(id)`.
  - **Why it is written that way:** Thread-safe read lookup.
- **Line 88:** `	if err != nil {`
  - **What it does:** Check karta hai ki lookup fail toh nahi hua (`ErrNotFound` ya unexpected error).
  - **Syntax:** `if err != nil {`.
  - **Why it is written that way:** `404` vs `500` map karne ke liye.
- **Line 89:** `		handleLookupError(w, r, "get", id, err)`
  - **What it does:** Shared helper `handleLookupError` ko call karta hai jo `ErrNotFound` par `404` aur baaki errors par `500` bhejta hai.
  - **Syntax:** `handleLookupError(...)`.
  - **Why it is written that way:** `Get` aur `Delete` mein same error-mapping logic duplicate na ho.
- **Line 90:** `		return`
  - **What it does:** Handler return karta hai.
  - **Syntax:** `return`.
  - **Why it is written that way:** Error ke baad `200 OK` na likha jaaye.
- **Line 91:** `	}`
  - **What it does:** Error block band karta hai.
  - **Syntax:** Closing brace `}`.
  - **Why it is written that way:** Block end karne ke liye.
- **Line 92:** *(blank line)*
  - **What it does:** Lookup aur response write ko separate karta hai.
  - **Syntax:** Empty line.
  - **Why it is written that way:** Clean formatting.
- **Line 93:** `	if err := httpx.WriteJSON(w, http.StatusOK, exp); err != nil {`
  - **What it does:** Mila hua `Expense` `200 OK` ke saath JSON response mein bhejta hai.
  - **Syntax:** `if err := httpx.WriteJSON(w, http.StatusOK, exp); err != nil {`.
  - **Why it is written that way:** Step 5 requirement: `GET /v1/expenses/{id} (200 or 404)`.
- **Line 94:** `		log.Printf("write get expense response: %v", err)`
  - **What it does:** Write error log karta hai.
  - **Syntax:** `log.Printf(...)`.
  - **Why it is written that way:** Error visibility.
- **Lines 95–96:** `	}` aur `}`
  - **What it does:** Line 95 `if` block ko aur Line 96 `Get` method ko band karta hai.
  - **Syntax:** Closing braces `}`.
  - **Why it is written that way:** Method end karne ke liye.
- **Line 97:** *(blank line)*
  - **What it does:** `Get` aur `Delete` ko alag karta hai.
  - **Syntax:** Empty line.
  - **Why it is written that way:** Visual clarity.
- **Line 98:** `// Delete handles DELETE /v1/expenses/{id}.`
  - **What it does:** `Delete` method ka doc comment.
  - **Syntax:** `// Delete ...`.
  - **Why it is written that way:** Go doc standard.
- **Line 99:** `func (h *Handler) Delete(w http.ResponseWriter, r *http.Request) {`
  - **What it does:** `DELETE /v1/expenses/{id}` handler define karta hai.
  - **Syntax:** `http.HandlerFunc` signature.
  - **Why it is written that way:** Resource delete karne ke liye.
- **Line 100:** `	id := r.PathValue("id")`
  - **What it does:** URL path se `{id}` parameter padhta hai.
  - **Syntax:** `r.PathValue("id")`.
  - **Why it is written that way:** Target expense ID nikalne ke liye.
- **Line 101:** `	if id == "" {`
  - **What it does:** Defensive empty-ID check.
  - **Syntax:** `if id == "" {`.
  - **Why it is written that way:** Direct handler test invocations mein safe rehne ke liye.
- **Line 102:** `		writeAPIError(w, r, http.StatusBadRequest, "invalid_id", "expense id is required")`
  - **What it does:** `400` error bhejta hai.
  - **Syntax:** `writeAPIError(...)`.
  - **Why it is written that way:** Consistent error format.
- **Line 103:** `		return`
  - **What it does:** Handler return karta hai.
  - **Syntax:** `return`.
  - **Why it is written that way:** Early exit.
- **Line 104:** `	}`
  - **What it does:** `if id == ""` block band karta hai.
  - **Syntax:** Closing brace `}`.
  - **Why it is written that way:** Block end karne ke liye.
- **Line 105:** *(blank line)*
  - **What it does:** ID extraction aur store delete ko separate karta hai.
  - **Syntax:** Empty line.
  - **Why it is written that way:** Readability.
- **Line 106:** `	if err := h.store.Delete(id); err != nil {`
  - **What it does:** Store se `id` delete karta hai aur error check karta hai.
  - **Syntax:** `if err := h.store.Delete(id); err != nil {`.
  - **Why it is written that way:** Missing ID par `ErrNotFound` handle karne ke liye.
- **Line 107:** `		handleLookupError(w, r, "delete", id, err)`
  - **What it does:** `ErrNotFound` par `404` aur baaki errors par `500` bhejta hai.
  - **Syntax:** `handleLookupError(...)`.
  - **Why it is written that way:** Shared lookup-error helper reuse karne ke liye.
- **Line 108:** `		return`
  - **What it does:** Handler exit karta hai.
  - **Syntax:** `return`.
  - **Why it is written that way:** Error ke baad `204` na bheja jaaye.
- **Line 109:** `	}`
  - **What it does:** Delete error `if` block band karta hai.
  - **Syntax:** Closing brace `}`.
  - **Why it is written that way:** Block end karne ke liye.
- **Line 110:** *(blank line)*
  - **What it does:** Error handling aur success status ko separate karta hai.
  - **Syntax:** Empty line.
  - **Why it is written that way:** Clarity.
- **Line 111:** `	w.WriteHeader(http.StatusNoContent)`
  - **What it does:** HTTP `204 No Content` status bhejta hai **bina kisi response body ke**.
  - **Syntax:** `w.WriteHeader(http.StatusNoContent)`.
  - **Why it is written that way:** HTTP spec ke mutabik `204` response mein body nahi honi chahiye, isliye yahan `WriteJSON` call nahi karte.
- **Line 112:** `}`
  - **What it does:** `Delete` method band karta hai.
  - **Syntax:** Closing brace `}`.
  - **Why it is written that way:** Method end karne ke liye.
- **Line 113:** *(blank line)*
  - **What it does:** Public handlers aur unexported helpers ko alag karta hai.
  - **Syntax:** Empty line.
  - **Why it is written that way:** Clean file structure.
- **Line 114:** `func handleLookupError(w http.ResponseWriter, r *http.Request, action, id string, err error) {`
  - **What it does:** `Get` aur `Delete` ke common lookup error mapping ko ek helper mein rakhta hai.
  - **Syntax:** Unexported helper function.
  - **Why it is written that way:** DRY principle — `ErrNotFound` -> `404` mapping do baar duplicate na ho.
- **Line 115:** `	if errors.Is(err, ErrNotFound) {`
  - **What it does:** Check karta hai ki error `ErrNotFound` hai ya usse wrapped hai.
  - **Syntax:** `if errors.Is(err, ErrNotFound) {`.
  - **Why it is written that way:** `ErrNotFound` sentinel error match karne ka idiomatic Go tareeqa.
- **Line 116:** `		writeAPIError(w, r, http.StatusNotFound, "not_found", "expense not found")`
  - **What it does:** `404 Not Found` JSON error response bhejta hai.
  - **Syntax:** `writeAPIError(...)`.
  - **Why it is written that way:** Step 5 requirement: `404` when expense does not exist.
- **Line 117:** `		return`
  - **What it does:** Helper return karta hai.
  - **Syntax:** `return`.
  - **Why it is written that way:** Taaki neeche wala `500` block na chale.
- **Line 118:** `	}`
  - **What it does:** `if errors.Is` block band karta hai.
  - **Syntax:** Closing brace `}`.
  - **Why it is written that way:** Block end karne ke liye.
- **Line 119:** `	log.Printf("%s expense %q: %v", action, id, err)`
  - **What it does:** Unexpected internal error ko action (`"get"`/`"delete"`) aur ID ke saath log karta hai.
  - **Syntax:** `log.Printf(...)`.
  - **Why it is written that way:** Production debugging mein context mil sake.
- **Line 120:** `	writeAPIError(w, r, http.StatusInternalServerError, "internal_error", "failed to "+action+" expense")`
  - **What it does:** Safe `500 Internal Server Error` JSON response bhejta hai.
  - **Syntax:** `writeAPIError(...)`.
  - **Why it is written that way:** Unexpected errors par standardized `500` envelope dene ke liye.
- **Line 121:** `}`
  - **What it does:** `handleLookupError` band karta hai.
  - **Syntax:** Closing brace `}`.
  - **Why it is written that way:** Function end karne ke liye.
- **Line 122:** *(blank line)*
  - **What it does:** Helpers ke beech spacing.
  - **Syntax:** Empty line.
  - **Why it is written that way:** Readability.
- **Line 123:** `func writeAPIError(w http.ResponseWriter, _ *http.Request, status int, code, message string) {`
  - **What it does:** `httpx.WriteError` ko call karne wala single wrapper point banata hai.
  - **Syntax:** Function accepting `_ *http.Request` (abhi unused).
  - **Why it is written that way:** Step 6 mein jab `RequestID` middleware `r.Context()` mein request ID daalega, tab humein sirf is ek line ko update karna padega (`httpx.RequestIDFromContext(r.Context())`) — poore `handler.go` ko chhedna nahi padega!
- **Line 124:** `	httpx.WriteError(w, status, code, message, "")`
  - **What it does:** `httpx.WriteError` call karta hai with empty `request_id` (`""` kyunki Step 6 ka `RequestID` middleware abhi nahi bana hai).
  - **Syntax:** `httpx.WriteError(...)`.
  - **Why it is written that way:** Step 4 ke `{"error":{"code":"","message":"","request_id":""}}` contract ko cleanly satisfy karta hai.
- **Line 125:** `}`
  - **What it does:** `writeAPIError` band karta hai.
  - **Syntax:** Closing brace `}`.
  - **Why it is written that way:** File complete karne ke liye.

---

### File 2 (Changed): `cmd/api/main.go`

#### Step 2 se Kya Change Hua?
- **Line 8 added:** `"github.com/Abhishekkumar122003/expense-api/internal/expense"` import kiya.
- **Lines 12–13 replaced old lines 10–11:** `main()` ke andar ab `store := expense.NewStore()` aur `mux := newMux(store)` call hota hai (pehle `mux` directly `main()` mein banta tha).
- **Lines 30–38 added:** Naya function `newMux(store *expense.Store) *http.ServeMux` banaya jo `/healthz` aur `expense.NewHandler(store).RegisterRoutes(mux)` dono ko register karta hai.
- Baaki server timeouts (`Lines 15–22`), `ListenAndServe` (`Lines 24–27`), aur `healthzHandler` (`Lines 40–46`) Step 2 jaise hi hain.

#### Full Code: `cmd/api/main.go`

```go
package main

import (
	"log"
	"net/http"
	"time"

	"github.com/Abhishekkumar122003/expense-api/internal/expense"
)

func main() {
	store := expense.NewStore()
	mux := newMux(store)

	srv := &http.Server{
		Addr:              ":8080",
		Handler:           mux,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      10 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	log.Printf("expense-api listening on %s", srv.Addr)
	if err := srv.ListenAndServe(); err != nil {
		log.Fatalf("server stopped: %v", err)
	}
}

func newMux(store *expense.Store) *http.ServeMux {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", healthzHandler)

	expenseHandler := expense.NewHandler(store)
	expenseHandler.RegisterRoutes(mux)

	return mux
}

func healthzHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	if _, err := w.Write([]byte(`{"status":"ok"}` + "\n")); err != nil {
		log.Printf("healthz write error: %v", err)
	}
}
```

#### Line-by-line Explanation (`cmd/api/main.go`)

- **Line 1:** `package main`
  - **What it does:** Executable entry package declare karta hai (Step 2 se unchanged).
  - **Syntax:** `package main`.
  - **Why it is written that way:** Runnable binary banane ke liye.
- **Line 2:** *(blank line)*
  - **What it does:** Package aur imports separate karta hai.
  - **Syntax:** Empty line.
  - **Why it is written that way:** `gofmt` style.
- **Line 3:** `import (`
  - **What it does:** Grouped imports start karta hai.
  - **Syntax:** `import (`.
  - **Why it is written that way:** Multiple packages import karne ke liye.
- **Lines 4–6:** `"log"`, `"net/http"`, `"time"`
  - **What it does:** Logging, HTTP server, aur duration timeouts import karte hain (Step 2 se unchanged).
  - **Syntax:** Quoted stdlib import paths.
  - **Why it is written that way:** Server startup aur timeouts ke liye.
- **Line 7:** *(blank line)* *(Changed in Step 5)*
  - **What it does:** Standard library imports aur internal module import ke beech group gap banata hai.
  - **Syntax:** Empty line inside `import (...)`.
  - **Why it is written that way:** Standard Go import grouping (`stdlib`, then blank line, then project packages).
- **Line 8:** `	"github.com/Abhishekkumar122003/expense-api/internal/expense"` *(Added in Step 5)*
  - **What it does:** Hamare `internal/expense` package ko `cmd/api` mein import karta hai.
  - **Syntax:** Full Go module path import.
  - **Why it is written that way:** `cmd/api` wiring layer hai jo `expense.NewStore()` aur `expense.NewHandler()` ko connect karti hai.
- **Line 9:** `)`
  - **What it does:** Import block band karta hai.
  - **Syntax:** Closing parenthesis `)`.
  - **Why it is written that way:** Imports complete karne ke liye.
- **Line 10:** *(blank line)*
  - **What it does:** Imports aur `main()` ko separate karta hai.
  - **Syntax:** Empty line.
  - **Why it is written that way:** Visual clarity.
- **Line 11:** `func main() {`
  - **What it does:** Entry point function start karta hai.
  - **Syntax:** `func main() {`.
  - **Why it is written that way:** Program yahin se start hota hai.
- **Line 12:** `	store := expense.NewStore()` *(Added in Step 5)*
  - **What it does:** Initialized in-memory expense store banata hai.
  - **Syntax:** `store := expense.NewStore()`.
  - **Why it is written that way:** Ek single shared `store` saari requests serve karega; ise `main()` mein banana dependency injection ko explicit banata hai.
- **Line 13:** `	mux := newMux(store)` *(Changed in Step 5)*
  - **What it does:** `newMux` helper call karke saare routes configured `*http.ServeMux` banata hai.
  - **Syntax:** `mux := newMux(store)`.
  - **Why it is written that way:** Router wiring ek alag function mein hone se `main()` chhota rehta hai aur Step 6 mein middleware wrap karna aur Step 8 mein test karna bahut aasaan ho jaata hai.
- **Line 14:** *(blank line)*
  - **What it does:** Wiring aur server config ko separate karta hai.
  - **Syntax:** Empty line.
  - **Why it is written that way:** Clean readability.
- **Lines 15–22:** `srv := &http.Server{ ... }`
  - **What it does:** Port `:8080`, `Handler: mux`, aur chaar timeouts (`ReadHeaderTimeout: 5s`, `ReadTimeout: 10s`, `WriteTimeout: 10s`, `IdleTimeout: 60s`) set karta hai (Step 2 se unchanged).
  - **Syntax:** Struct pointer literal `&http.Server{...}`.
  - **Why it is written that way:** Slow/hung connections se protection ke liye.
- **Line 23:** *(blank line)*
  - **What it does:** Server config aur start log ke beech gap.
  - **Syntax:** Empty line.
  - **Why it is written that way:** Visual clarity.
- **Lines 24–28:** `log.Printf(...)`, `if err := srv.ListenAndServe(); err != nil { log.Fatalf(...) } }`
  - **What it does:** Startup log print karke port `:8080` par HTTP server run karta hai, aur `main()` band karta hai (Step 2 se unchanged).
  - **Syntax:** `if err := ...; err != nil { ... }`.
  - **Why it is written that way:** Server start aur fatal error reporting.
- **Line 29:** *(blank line)*
  - **What it does:** `main()` aur `newMux()` ko alag karta hai.
  - **Syntax:** Empty line.
  - **Why it is written that way:** Readability.
- **Line 30:** `func newMux(store *expense.Store) *http.ServeMux {` *(Added in Step 5)*
  - **What it does:** Saare application routes assemble karne wala helper function define karta hai.
  - **Syntax:** `func newMux(store *expense.Store) *http.ServeMux {`.
  - **Why it is written that way:** Routing setup ek single jagah centralize rahe.
- **Line 31:** `	mux := http.NewServeMux()` *(Moved from `main` in Step 5)*
  - **What it does:** Naya isolated `http.ServeMux` router create karta hai.
  - **Syntax:** `mux := http.NewServeMux()`.
  - **Why it is written that way:** Global `DefaultServeMux` avoid karne ke liye.
- **Line 32:** `	mux.HandleFunc("GET /healthz", healthzHandler)` *(Moved from `main` in Step 5)*
  - **What it does:** Health-check route register karta hai.
  - **Syntax:** `mux.HandleFunc("GET /healthz", healthzHandler)`.
  - **Why it is written that way:** Health endpoint preserve karne ke liye.
- **Line 33:** *(blank line)* *(Added in Step 5)*
  - **What it does:** Health route aur expense routes wiring ko alag karta hai.
  - **Syntax:** Empty line.
  - **Why it is written that way:** Readability.
- **Line 34:** `	expenseHandler := expense.NewHandler(store)` *(Added in Step 5)*
  - **What it does:** `store` pass karke `expense.Handler` construct karta hai.
  - **Syntax:** `expenseHandler := expense.NewHandler(store)`.
  - **Why it is written that way:** Handler ko storage dependency dene ke liye.
- **Line 35:** `	expenseHandler.RegisterRoutes(mux)` *(Added in Step 5)*
  - **What it does:** Chaaro `/v1/expenses` routes `mux` par register karwata hai.
  - **Syntax:** Method call `expenseHandler.RegisterRoutes(mux)`.
  - **Why it is written that way:** Clean modular registration.
- **Line 36:** *(blank line)* *(Added in Step 5)*
  - **What it does:** Registration aur return ke beech spacing.
  - **Syntax:** Empty line.
  - **Why it is written that way:** Clean layout.
- **Line 37:** `	return mux` *(Added in Step 5)*
  - **What it does:** Fully configured `*http.ServeMux` return karta hai.
  - **Syntax:** `return mux`.
  - **Why it is written that way:** `main()` ise `srv.Handler` mein assign kar sake.
- **Line 38:** `}` *(Added in Step 5)*
  - **What it does:** `newMux` function band karta hai.
  - **Syntax:** Closing brace `}`.
  - **Why it is written that way:** Function end karne ke liye.
- **Line 39:** *(blank line)*
  - **What it does:** `newMux()` aur `healthzHandler()` ko alag karta hai.
  - **Syntax:** Empty line.
  - **Why it is written that way:** Separation.
- **Lines 40–46:** `func healthzHandler(w http.ResponseWriter, r *http.Request) { ... }`
  - **What it does:** `GET /healthz` par `200 OK` aur `{"status":"ok"}` return karta hai (Step 2 se unchanged).
  - **Syntax:** `http.HandlerFunc` signature.
  - **Why it is written that way:** Health check endpoint ke liye.

---

## 3. Naye Go Concepts (Chhote Separate Examples Ke Saath)

### Concept 1: Dependency Injection via Constructor (`NewHandler`)
Global variables ke bajaye dependencies constructor ke through struct mein pass karte hain.
```go
type Service struct{ db *Store }

func NewService(db *Store) *Service {
	return &Service{db: db}
}
```

### Concept 2: Separate Input DTO (`createExpenseRequest`) vs Output Model (`Expense`)
Input JSON ke liye alag struct rakhne se client server-generated fields (`id`, `created_at`) overwrite nahi kar sakta.
```go
type createInput struct {
	Title string `json:"title"`
}
// Agar client {"title":"Tea","id":"hack"} bheje, DisallowUnknownFields reject kar dega!
```

### Concept 3: Go 1.22+ Path Parameters (`{id}` + `r.PathValue`)
Go 1.22+ ke `ServeMux` mein `{name}` wildcard routes aur `r.PathValue("name")` built-in aate hain.
```go
mux.HandleFunc("GET /users/{id}", func(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	fmt.Fprintln(w, "user:", id)
})
```

### Concept 4: `strings.TrimSpace` Validation
Sirf spaces wali string `""` ke barabar nahi hoti, isliye empty-check se pehle `strings.TrimSpace` chalana zaroori hota hai.
```go
title := strings.TrimSpace("   ") // ""
if title == "" {
	// Reject blank input
}
```

### Concept 5: `201 Created` (`Location`) vs `204 No Content` (No Body)
- `201 Created`: Naya resource bana — `Location` header aur created resource JSON body bhejte hain.
- `204 No Content`: Success par koi body nahi bhejte (`w.WriteHeader(http.StatusNoContent)`).
```go
// Delete success:
w.WriteHeader(http.StatusNoContent) // Body bilkul empty rehti hai
```

---

## 4. Request Flow (Files Ke Beech Data Kaise Move Hota Hai)

```text
1. POST /v1/expenses  {"title":"Masala Chai","amount":1500}
   cmd/api/main.go (srv -> mux)
     └──► expense.Handler.Create (internal/expense/handler.go)
            ├──► httpx.DecodeJSON(w, r, &req)     (1 MB limit, no extra fields/data)
            ├──► TrimSpace + validate Title != "" && Amount > 0
            ├──► h.store.Create(title, amount)    (internal/expense/store.go)
            └──► Location header + httpx.WriteJSON(w, 201, exp) (internal/httpx/json.go)

2. GET /v1/expenses
   cmd/api/main.go (srv -> mux)
     └──► expense.Handler.List
            ├──► h.store.List()                   (sorted by CreatedAt)
            └──► httpx.WriteJSON(w, 200, items)

3. GET /v1/expenses/{id}
   cmd/api/main.go (srv -> mux)
     └──► expense.Handler.Get
            ├──► r.PathValue("id")
            ├──► h.store.Get(id)
            │      ├── ErrNotFound -> httpx.WriteError(..., 404, "not_found", ...)
            │      └── Found       -> httpx.WriteJSON(w, 200, exp)

4. DELETE /v1/expenses/{id}
   cmd/api/main.go (srv -> mux)
     └──► expense.Handler.Delete
            ├──► r.PathValue("id")
            └──► h.store.Delete(id)
                   ├── ErrNotFound -> httpx.WriteError(..., 404, "not_found", ...)
                   └── nil         -> w.WriteHeader(204)
```

---

## 5. Common Mistakes Aur Agar Important Line Hata Dein Toh Kya Tootega?

### Common Beginner Mistakes
1. **`Create` mein direct `Expense` struct decode kar lena:**
   Agar `var exp Expense` mein decode karte, toh client `"id": "custom"` ya `"created_at": "..."` bhej sakta aur `DisallowUnknownFields` unhe block nahi karta!
2. **`204 No Content` ke baad `WriteJSON` call kar dena:**
   RFC 9110 ke mutabik `204` response mein body nahi honi chahiye — `net/http` `http: request method or response status code does not allow body` error de sakta hai.
3. **`Title != ""` check karna bina `strings.TrimSpace` ke:**
   `"   "` empty check pass kar jaata aur blank title database/store mein chala jaata.
4. **`w.Header().Set("Location", ...)` ko `httpx.WriteJSON` ke BAAD likhna:**
   `WriteJSON` andar `w.WriteHeader(201)` call kar chuka hota hai, toh baad mein `Location` header send nahi hota!

### Agar Important Line Hata Dein Toh Kya Tootega?
- **`handler.go` Lines 48–56 (`title == ""` / `req.Amount <= 0` checks) hata dein:**
  Empty title ya `-500` amount wale invalid expenses `201 Created` ke saath save ho jayenge!
- **`handler.go` Line 89 / 107 (`handleLookupError` -> `errors.Is(err, ErrNotFound)`) hata dein:**
  Non-existent ID par `404 Not Found` ke bajaye `500 Internal Server Error` milega!
- **`handler.go` Line 111 (`w.WriteHeader(http.StatusNoContent)`) hata dein:**
  Go default status `200 OK` bhejega, `204 No Content` nahi!
- **`main.go` Line 35 (`expenseHandler.RegisterRoutes(mux)`) hata dein:**
  Server toh start hoga par har `/v1/expenses` request par `404 page not found` aayega!

---

## 6. Is Step Ko Test Karne Ke Commands Aur Expected Output

1. **Formatting, vet, tests:**
   ```bash
   gofmt -l .
   go vet ./...
   go test ./...
   ```
   **Expected output:**
   - `gofmt -l .`: *(no output, exit code 0)*
   - `go vet ./...`: *(no output, exit code 0)*
   - `go test ./...`:
     ```text
     ?   	github.com/Abhishekkumar122003/expense-api/cmd/api	[no test files]
     ?   	github.com/Abhishekkumar122003/expense-api/internal/expense	[no test files]
     ?   	github.com/Abhishekkumar122003/expense-api/internal/httpx	[no test files]
     ```

2. **Server chalayein (Terminal 1):**
   ```bash
   go run ./cmd/api
   ```

3. **Saare endpoints test karein (Terminal 2):**
   - **Empty list:**
     ```bash
     curl -i http://localhost:8080/v1/expenses
     ```
     Expected: `200 OK` aur `[]`

   - **Create expense (`201`):**
     ```bash
     curl -i -X POST http://localhost:8080/v1/expenses \
       -H "Content-Type: application/json" \
       -d '{"title":"Masala Chai","amount":1500}'
     ```
     Expected: `201 Created`, `Location: /v1/expenses/<id>`, JSON with `id`, `title`, `amount`, `created_at`.

   - **Invalid input (`400`):**
     ```bash
     curl -i -X POST http://localhost:8080/v1/expenses \
       -H "Content-Type: application/json" \
       -d '{"title":"  ","amount":0}'
     ```
     Expected: `400 Bad Request` aur `{"error":{"code":"validation_error","message":"title must not be empty","request_id":""}}`.

   - **Get by ID (`200` vs `404`):**
     ```bash
     curl -i http://localhost:8080/v1/expenses/<id>
     curl -i http://localhost:8080/v1/expenses/missing-id
     ```
     Expected: `200 OK` for real ID, `404 Not Found` with `"code":"not_found"` for `missing-id`.

   - **Delete (`204` vs `404`):**
     ```bash
     curl -i -X DELETE http://localhost:8080/v1/expenses/<id>
     curl -i -X DELETE http://localhost:8080/v1/expenses/<id>
     ```
     Expected: First call `204 No Content` (empty body), second call `404 Not Found`.

---

## 7. Teen Practice Questions (Answers Neeche Hain)

1. **Question 1:** `POST /v1/expenses` mein humne `Expense` struct ke bajaye alag `createExpenseRequest` struct kyun banaya?
2. **Question 2:** Agar `Create` handler mein koi client `{"title":"Chai","amount":-100}` bheje toh `DecodeJSON` error dega ya validation `if req.Amount <= 0`? Kyun?
3. **Question 3:** `Delete` handler mein success par `httpx.WriteJSON(w, http.StatusNoContent, nil)` call karne ke bajaye humne seedha `w.WriteHeader(http.StatusNoContent)` kyun likha?

---

### Answers

1. **Answer 1:** Taaki client sirf `title` aur `amount` hi bhej sake. Agar hum direct `Expense` mein decode karte, toh user request body mein apna `id` ya `created_at` bhej sakta tha; `createExpenseRequest` + `DisallowUnknownFields` aise extra fields ko `400` par block kar deta hai.
2. **Answer 2:** Validation `if req.Amount <= 0` error dega (`validation_error`), `DecodeJSON` nahi! Kyunki `-100` syntactically valid JSON hai aur `int64` type mein fit baithta hai — JSON parsing aur business rule validation do alag steps hain.
3. **Answer 3:** HTTP `204 No Content` ka matlab hi hai ki response body bilkul empty hogi. `WriteJSON(..., nil)` `"null\n"` body aur `Content-Type: application/json` likh deta, jo `204` spec ke khilaf hai.
