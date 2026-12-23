# Step 6: Middleware Stack (`RequestID` -> `AccessLog` -> `Recover` -> `mux`) aur `log/slog`

## 1. Humne Kya Banaya Aur Production Backend Ko Iski Zaroorat Kyun Hai?

Is step mein humne apne HTTP server ke chaaron taraf 3 production middlewares lagaye (exact outermost-first order mein) aur poori app ko Go ke structured logger **`log/slog`** par shift kiya:

1. **`RequestID`** (outermost): Har request ko ek unique request ID deta hai (agar client ne safe `X-Request-ID` bheja ho toh woh use karta hai, warna naya 32-char random hex ID banata hai), use `r.Context()` mein rakhta hai, aur response header `X-Request-ID` bhejta hai.
2. **`AccessLog`** (middle): Response writer ko wrap karke HTTP status code aur bytes count capture karta hai, request latency measure karta hai, aur `log/slog` se structured JSON access log print karta hai.
3. **`Recover`** (innermost middleware, `mux` ke theek bahar): Downstream handler mein kisi bhi unexpected `panic` ko catch karta hai, stack trace `slog.Error` se log karta hai, aur server crash hone se bachakar HTTP `500` JSON error return karta hai.
4. **End-to-end `request_id` wiring**: Ab `handler.go` ke saare error responses (`400`, `404`, `413`, `500`) aur `Recover` ka `500` error response `{"error":{"code":"...","message":"...","request_id":"..."}}` mein wahi exact `request_id` bhejte hain jo `X-Request-ID` header aur access log mein hota hai!

### Production backend ko iski zaroorat aur yeh EXACT order kyun chahiye?
- **Middleware order (`RequestID` -> `AccessLog` -> `Recover` -> `mux`) bahut critical hai:**
  - **`RequestID` sabse bahar** isliye hai kyunki `AccessLog`, `Recover`, aur handlers sabko `request_id` chahiye! Agar `AccessLog` bahar hota, toh access logs mein `request_id` empty aata.
  - **`AccessLog`, `Recover` ke bahar** isliye hai kyunki agar handler panic kare, toh `Recover` use catch karke `500` likhega aur normal return karega — tab `AccessLog` us failed request ko bhi `status: 500` ke saath log karega! Agar `Recover` bahar hota, toh panic `AccessLog` ko bypass kar jaata aur woh request logs se gayab ho jaati.
  - **`Recover`, `mux` ke theek bahar** isliye hai taaki routes/handlers ke kisi bhi bug (jaise nil pointer dereference) se poora server process crash na ho aur baaki users ki requests chalti rahein.
- **Structured logging (`log/slog`)**: Plain text logs (`log.Printf`) grep karna mushkil hota hai; `slog.NewJSONHandler` machine-readable JSON logs deta hai jinhe Datadog, Grafana Loki, CloudWatch, ya `jq` easily query kar sakte hain by `request_id`, `status`, ya `duration`.

---

## 2. Har Created Aur Changed File Ka Full Code Aur Line-by-Line Explanation

### File 1 (Created): `internal/httpx/middleware.go`

```go
package httpx

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"log/slog"
	"net/http"
	"runtime/debug"
	"strconv"
	"strings"
	"time"
)

type contextKey string

const requestIDContextKey contextKey = "request_id"

// RequestIDHeader is the HTTP header used to propagate request IDs.
const RequestIDHeader = "X-Request-ID"

// RequestIDFromContext returns the request ID stored in ctx, or empty string if absent.
func RequestIDFromContext(ctx context.Context) string {
	if ctx == nil {
		return ""
	}
	id, _ := ctx.Value(requestIDContextKey).(string)
	return id
}

// RequestID ensures every request has a request ID in its context and X-Request-ID response header.
func RequestID(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := sanitizeRequestID(r.Header.Get(RequestIDHeader))
		if id == "" {
			id = newRequestID()
		}

		ctx := context.WithValue(r.Context(), requestIDContextKey, id)
		w.Header().Set(RequestIDHeader, id)

		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// AccessLog logs each completed HTTP request using logger.
func AccessLog(logger *slog.Logger) func(http.Handler) http.Handler {
	if logger == nil {
		logger = slog.Default()
	}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			start := time.Now()
			rec := &statusRecorder{
				ResponseWriter: w,
				status:         http.StatusOK,
			}

			next.ServeHTTP(rec, r)

			logger.Info("http request",
				slog.String("request_id", RequestIDFromContext(r.Context())),
				slog.String("method", r.Method),
				slog.String("path", r.URL.Path),
				slog.Int("status", rec.status),
				slog.Int("bytes", rec.bytes),
				slog.Duration("duration", time.Since(start)),
			)
		})
	}
}

// Recover catches panics in downstream handlers, logs the stack trace, and returns HTTP 500 JSON.
func Recover(logger *slog.Logger) func(http.Handler) http.Handler {
	if logger == nil {
		logger = slog.Default()
	}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			defer func() {
				if rec := recover(); rec != nil {
					if rec == http.ErrAbortHandler {
						panic(rec)
					}
					logger.Error("panic recovered",
						slog.String("request_id", RequestIDFromContext(r.Context())),
						slog.String("method", r.Method),
						slog.String("path", r.URL.Path),
						slog.Any("panic", rec),
						slog.String("stack", string(debug.Stack())),
					)
					WriteError(w, http.StatusInternalServerError, "internal_error", "internal server error", RequestIDFromContext(r.Context()))
				}
			}()

			next.ServeHTTP(w, r)
		})
	}
}

type statusRecorder struct {
	http.ResponseWriter
	status      int
	wroteHeader bool
	bytes       int
}

func (sr *statusRecorder) WriteHeader(code int) {
	if sr.wroteHeader {
		return
	}
	sr.status = code
	sr.wroteHeader = true
	sr.ResponseWriter.WriteHeader(code)
}

func (sr *statusRecorder) Write(p []byte) (int, error) {
	if !sr.wroteHeader {
		sr.WriteHeader(http.StatusOK)
	}
	n, err := sr.ResponseWriter.Write(p)
	sr.bytes += n
	return n, err
}

func (sr *statusRecorder) Unwrap() http.ResponseWriter {
	return sr.ResponseWriter
}

func sanitizeRequestID(raw string) string {
	id := strings.TrimSpace(raw)
	if id == "" || len(id) > 128 {
		return ""
	}
	for i := 0; i < len(id); i++ {
		if id[i] < 0x21 || id[i] > 0x7e {
			return ""
		}
	}
	return id
}

func newRequestID() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return strconv.FormatInt(time.Now().UnixNano(), 16)
	}
	return hex.EncodeToString(b[:])
}
```

#### Line-by-line Explanation (`internal/httpx/middleware.go`)

- **Line 1:** `package httpx`
  - **What it does:** Is file ko `httpx` package ka hissa banata hai.
  - **Syntax:** `package httpx`.
  - **Why it is written that way:** `json.go`, `error.go`, aur `middleware.go` sab `internal/httpx/` mein ek saath rehte hain.
- **Line 2:** *(blank line)*
  - **What it does:** `package` aur `import` separate karta hai.
  - **Syntax:** Empty line.
  - **Why it is written that way:** `gofmt` standard.
- **Line 3:** `import (`
  - **What it does:** Import block start karta hai.
  - **Syntax:** `import (`.
  - **Why it is written that way:** Multiple stdlib packages group karne ke liye.
- **Line 4:** `	"context"`
  - **What it does:** Request-scoped values (`context.WithValue`) store aur read karne ke liye `context` package import karta hai.
  - **Syntax:** `"context"`.
  - **Why it is written that way:** Go mein request ID jaise metadata ko `http.Request` ke context ke through pass kiya jaata hai.
- **Line 5:** `	"crypto/rand"`
  - **What it does:** Random request IDs ke liye cryptographically secure random bytes import karta hai.
  - **Syntax:** `"crypto/rand"`.
  - **Why it is written that way:** Concurrent requests par unique, unpredictable IDs banane ke liye.
- **Line 6:** `	"encoding/hex"`
  - **What it does:** Random bytes ko hexadecimal string mein convert karne ke liye import karta hai.
  - **Syntax:** `"encoding/hex"`.
  - **Why it is written that way:** Clean ASCII header value dene ke liye.
- **Line 7:** `	"log/slog"`
  - **What it does:** Go 1.21+ ka structured logging package import karta hai.
  - **Syntax:** `"log/slog"`.
  - **Why it is written that way:** Step 6 requirement: `Use log/slog`.
- **Line 8:** `	"net/http"`
  - **What it does:** `http.Handler`, `http.HandlerFunc`, `http.ResponseWriter`, `*http.Request`, aur `http.ErrAbortHandler` ke liye import karta hai.
  - **Syntax:** `"net/http"`.
  - **Why it is written that way:** Middleware interfaces aur status codes ke liye.
- **Line 9:** `	"runtime/debug"`
  - **What it does:** Panic recovery mein full goroutine stack trace (`debug.Stack()`) nikalne ke liye import karta hai.
  - **Syntax:** `"runtime/debug"`.
  - **Why it is written that way:** Sirf panic value print karne se bug ki line number nahi milti — stack trace batata hai panic kis file aur line par hua!
- **Line 10:** `	"strconv"`
  - **What it does:** Rare fallback case (`strconv.FormatInt`) mein integer ko hex string banane ke liye import karta hai.
  - **Syntax:** `"strconv"`.
  - **Why it is written that way:** `newRequestID()` fallback ke liye.
- **Line 11:** `	"strings"`
  - **What it does:** `strings.TrimSpace` ke liye import karta hai.
  - **Syntax:** `"strings"`.
  - **Why it is written that way:** Incoming `X-Request-ID` header trim aur sanitize karne ke liye.
- **Line 12:** `	"time"`
  - **What it does:** Request duration (`time.Now()`, `time.Since`) measure karne ke liye import karta hai.
  - **Syntax:** `"time"`.
  - **Why it is written that way:** Latency monitoring har production access log ka core field hota hai.
- **Line 13:** `)`
  - **What it does:** Import block close karta hai.
  - **Syntax:** `)`.
  - **Why it is written that way:** Imports complete karne ke liye.
- **Line 14:** *(blank line)*
  - **What it does:** Imports aur context key types ko separate karta hai.
  - **Syntax:** Empty line.
  - **Why it is written that way:** Visual clarity.
- **Line 15:** `type contextKey string`
  - **What it does:** Unexported custom type `contextKey` define karta hai.
  - **Syntax:** `type contextKey string`.
  - **Why it is written that way:** Go `context.WithValue` docs ke mutabik context keys kabhi built-in `string` type ki nahi honi chahiye, warna koi doosra package same `"request_id"` string se aapki value overwrite kar sakta hai! Unexported type collision impossible bana deta hai.
- **Line 16:** *(blank line)*
  - **What it does:** Type aur constant ke beech spacing.
  - **Syntax:** Empty line.
  - **Why it is written that way:** Readability.
- **Line 17:** `const requestIDContextKey contextKey = "request_id"`
  - **What it does:** Context mein request ID store/fetch karne ki unique key banata hai.
  - **Syntax:** `const <name> <customType> = <value>`.
  - **Why it is written that way:** Ek single shared key constant taaki `RequestID` aur `RequestIDFromContext` mein mismatch na ho.
- **Line 18:** *(blank line)*
  - **What it does:** Unexported constant aur exported header constant ko separate karta hai.
  - **Syntax:** Empty line.
  - **Why it is written that way:** Clarity.
- **Line 19:** `// RequestIDHeader is the HTTP header used to propagate request IDs.`
  - **What it does:** `RequestIDHeader` ka doc comment.
  - **Syntax:** `// RequestIDHeader ...`.
  - **Why it is written that way:** Go doc standard.
- **Line 20:** `const RequestIDHeader = "X-Request-ID"`
  - **What it does:** Header name `"X-Request-ID"` ek exported constant mein store karta hai.
  - **Syntax:** `const RequestIDHeader = "X-Request-ID"`.
  - **Why it is written that way:** Header name code aur tests mein repeat hone par typo na ho.
- **Line 21:** *(blank line)*
  - **What it does:** Constant aur helper function ko separate karta hai.
  - **Syntax:** Empty line.
  - **Why it is written that way:** Clean spacing.
- **Line 22:** `// RequestIDFromContext returns the request ID stored in ctx, or empty string if absent.`
  - **What it does:** `RequestIDFromContext` ka doc comment.
  - **Syntax:** `// RequestIDFromContext ...`.
  - **Why it is written that way:** Behavior clear karne ke liye.
- **Line 23:** `func RequestIDFromContext(ctx context.Context) string {`
  - **What it does:** Context se request ID nikalne wala exported helper define karta hai.
  - **Syntax:** `func RequestIDFromContext(ctx context.Context) string {`.
  - **Why it is written that way:** Unexported `requestIDContextKey` bahar expose kiye bina doosre packages (`expense`, `main`) safely request ID read kar sakein.
- **Line 24:** `	if ctx == nil {`
  - **What it does:** Guard check ki kahin `nil` context toh pass nahi hua.
  - **Syntax:** `if ctx == nil {`.
  - **Why it is written that way:** `nil.Value(...)` panic karega; guard return `""` safe banata hai.
- **Line 25:** `		return ""`
  - **What it does:** Nil context par empty string return karta hai.
  - **Syntax:** `return ""`.
  - **Why it is written that way:** Graceful fallback.
- **Line 26:** `	}`
  - **What it does:** Nil guard band karta hai.
  - **Syntax:** `}`.
  - **Why it is written that way:** Block end karne ke liye.
- **Line 27:** `	id, _ := ctx.Value(requestIDContextKey).(string)`
  - **What it does:** Context value read karke comma-ok type assertion `.(string)` se string nikalta hai (absent hone par `""`).
  - **Syntax:** Type assertion `val, _ := iface.(string)`.
  - **Why it is written that way:** Comma-ok form use karne se agar context mein key missing (`nil`) ho toh panic nahi hota, `id` safely `""` ban jaata hai.
- **Line 28:** `	return id`
  - **What it does:** Extracted ID (ya `""`) return karta hai.
  - **Syntax:** `return id`.
  - **Why it is written that way:** Caller ko ID dene ke liye.
- **Line 29:** `}`
  - **What it does:** `RequestIDFromContext` band karta hai.
  - **Syntax:** `}`.
  - **Why it is written that way:** Function end karne ke liye.
- **Line 30:** *(blank line)*
  - **What it does:** Helper aur `RequestID` middleware ko separate karta hai.
  - **Syntax:** Empty line.
  - **Why it is written that way:** Readability.
- **Line 31:** `// RequestID ensures every request has a request ID in its context and X-Request-ID response header.`
  - **What it does:** `RequestID` ka doc comment.
  - **Syntax:** `// RequestID ...`.
  - **Why it is written that way:** Middleware responsibility clear karne ke liye.
- **Line 32:** `func RequestID(next http.Handler) http.Handler {`
  - **What it does:** Standard Go middleware signature — ek `http.Handler` lekar naya wrapped `http.Handler` return karta hai.
  - **Syntax:** `func RequestID(next http.Handler) http.Handler {`.
  - **Why it is written that way:** Is signature se middlewares ko chain karna (`RequestID(AccessLog(...))`) aasaan hota hai.
- **Line 33:** `	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {`
  - **What it does:** Ek anonymous function ko `http.HandlerFunc` adapter se `http.Handler` interface mein convert karke return karta hai.
  - **Syntax:** `http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { ... })`.
  - **Why it is written that way:** `http.HandlerFunc` function type par `ServeHTTP` method define karta hai, toh alag struct banaye bina `http.Handler` ban jaata hai.
- **Line 34:** `		id := sanitizeRequestID(r.Header.Get(RequestIDHeader))`
  - **What it does:** Check karta hai ki client/gateway ne valid `X-Request-ID` header bheja hai ya nahi.
  - **Syntax:** `r.Header.Get(key)` + helper call.
  - **Why it is written that way:** Distributed tracing ke liye upstream proxy ka safe request ID preserve ho sake, par unsafe/newline injection reject ho.
- **Line 35:** `		if id == "" {`
  - **What it does:** Check karta hai ki incoming request ID empty ya invalid toh nahi tha.
  - **Syntax:** `if id == "" {`.
  - **Why it is written that way:** Har request ke paas non-empty ID guarantee karne ke liye.
- **Line 36:** `			id = newRequestID()`
  - **What it does:** Naya 32-character random hex request ID generate karta hai.
  - **Syntax:** `id = newRequestID()`.
  - **Why it is written that way:** Normal browser/curl clients jo `X-Request-ID` nahi bhejte unhe automatic unique ID mil jaaye.
- **Line 37:** `		}`
  - **What it does:** `if id == ""` block band karta hai.
  - **Syntax:** `}`.
  - **Why it is written that way:** Block end karne ke liye.
- **Line 38:** *(blank line)*
  - **What it does:** ID generation aur context/header propagation ko alag karta hai.
  - **Syntax:** Empty line.
  - **Why it is written that way:** Clarity.
- **Line 39:** `		ctx := context.WithValue(r.Context(), requestIDContextKey, id)`
  - **What it does:** Existing request context ke upar ek derived child context banata hai jisme `id` stored hai.
  - **Syntax:** `context.WithValue(parentCtx, key, val)`.
  - **Why it is written that way:** Go contexts immutable hote hain — yeh naya context `r.WithContext(ctx)` se downstream middlewares aur handlers ko milega.
- **Line 40:** `		w.Header().Set(RequestIDHeader, id)`
  - **What it does:** Response headers mein `X-Request-ID` set karta hai **downstream handler chalne se pehle**.
  - **Syntax:** `w.Header().Set(key, val)`.
  - **Why it is written that way:** Downstream handler `w.WriteHeader` call kare usse pehle hi header set hona zaroori hai, warna response jaane ke baad header set nahi ho payega!
- **Line 41:** *(blank line)*
  - **What it does:** Setup aur `next.ServeHTTP` call ko separate karta hai.
  - **Syntax:** Empty line.
  - **Why it is written that way:** Readability.
- **Line 42:** `		next.ServeHTTP(w, r.WithContext(ctx))`
  - **What it does:** Updated context wali request `r.WithContext(ctx)` ke saath agle middleware (`AccessLog`) ko call karta hai.
  - **Syntax:** `next.ServeHTTP(w, r.WithContext(ctx))`.
  - **Why it is written that way:** Request chain aage badhane ke liye (`r.WithContext` naya `*http.Request` shallow-copy return karta hai updated context ke saath).
- **Lines 43–44:** `	})` aur `}`
  - **What it does:** Line 43 `http.HandlerFunc(...)` ko aur Line 44 `RequestID` function ko band karta hai.
  - **Syntax:** Closing parens/braces.
  - **Why it is written that way:** Middleware function complete karne ke liye.
- **Line 45:** *(blank line)*
  - **What it does:** `RequestID` aur `AccessLog` ko separate karta hai.
  - **Syntax:** Empty line.
  - **Why it is written that way:** Visual clarity.
- **Line 46:** `// AccessLog logs each completed HTTP request using logger.`
  - **What it does:** `AccessLog` ka doc comment.
  - **Syntax:** `// AccessLog ...`.
  - **Why it is written that way:** Go doc standard.
- **Line 47:** `func AccessLog(logger *slog.Logger) func(http.Handler) http.Handler {`
  - **What it does:** Logger dependency accept karke ek middleware constructor `func(http.Handler) http.Handler` return karta hai.
  - **Syntax:** Higher-order function returning middleware wrapper.
  - **Why it is written that way:** Dependency injection — `main.go` aur tests apna custom `*slog.Logger` pass kar sakein.
- **Line 48:** `	if logger == nil {`
  - **What it does:** Guard check ki agar caller `nil` logger pass kare toh panic na ho.
  - **Syntax:** `if logger == nil {`.
  - **Why it is written that way:** Defensive safety.
- **Line 49:** `		logger = slog.Default()`
  - **What it does:** Default global `slog` logger fallback set karta hai.
  - **Syntax:** `logger = slog.Default()`.
  - **Why it is written that way:** Nil pointer dereference rokne ke liye.
- **Line 50:** `	}`
  - **What it does:** Nil guard band karta hai.
  - **Syntax:** `}`.
  - **Why it is written that way:** Block end karne ke liye.
- **Line 51:** `	return func(next http.Handler) http.Handler {`
  - **What it does:** Actual middleware wrapper function return karta hai.
  - **Syntax:** Closure capturing `logger`.
  - **Why it is written that way:** `AccessLog(logger)(nextHandler)` pattern support karne ke liye.
- **Line 52:** `		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {`
  - **What it does:** Har request par chalne wala HTTP handler wrap karta hai.
  - **Syntax:** `http.HandlerFunc(...)`.
  - **Why it is written that way:** Request start time record karke downstream execute karne aur baad mein log karne ke liye.
- **Line 53:** `			start := time.Now()`
  - **What it does:** Request processing start hone ka exact timestamp record karta hai.
  - **Syntax:** `start := time.Now()`.
  - **Why it is written that way:** End par `time.Since(start)` se monotonic elapsed duration nikalne ke liye.
- **Line 54:** `			rec := &statusRecorder{`
  - **What it does:** Original `w` ko wrap karne wala `&statusRecorder` banata hai.
  - **Syntax:** Struct pointer literal.
  - **Why it is written that way:** Go ka `http.ResponseWriter` interface likhe gaye status code ko read karne ka koi getter nahi deta — wrapper lagakar `WriteHeader` aur `Write` intercept karna padta hai.
- **Line 55:** `				ResponseWriter: w,`
  - **What it does:** Underlying `http.ResponseWriter` ko embedded field mein set karta hai.
  - **Syntax:** `ResponseWriter: w,`.
  - **Why it is written that way:** Embedding ke karan `rec` automatically `http.ResponseWriter` ke saare methods (`Header()`, `WriteHeader()`, `Write()`) inherit kar leta hai.
- **Line 56:** `				status:         http.StatusOK,`
  - **What it does:** Default status code `200` set karta hai.
  - **Syntax:** `status: http.StatusOK,`.
  - **Why it is written that way:** Agar koi handler bina `WriteHeader` call kiye return ho jaaye, toh HTTP default status `200` hi hota hai.
- **Line 57:** `			}`
  - **What it does:** `statusRecorder` literal band karta hai.
  - **Syntax:** `}`.
  - **Why it is written that way:** Initialization complete karne ke liye.
- **Line 58:** *(blank line)*
  - **What it does:** Setup aur downstream execution ko separate karta hai.
  - **Syntax:** Empty line.
  - **Why it is written that way:** Readability.
- **Line 59:** `			next.ServeHTTP(rec, r)`
  - **What it does:** Original `w` ke bajaye wrapper `rec` pass karke `Recover` -> `mux` chalata hai.
  - **Syntax:** `next.ServeHTTP(rec, r)`.
  - **Why it is written that way:** Jab `mux` ya handler ya `Recover` `WriteHeader`/`Write` call karenge, toh `rec.status` aur `rec.bytes` automatically record ho jayenge.
- **Line 60:** *(blank line)*
  - **What it does:** Execution aur structured logging ko separate karta hai.
  - **Syntax:** Empty line.
  - **Why it is written that way:** Clarity.
- **Lines 61–68:** `logger.Info("http request", slog.String("request_id", ...), slog.String("method", r.Method), slog.String("path", r.URL.Path), slog.Int("status", rec.status), slog.Int("bytes", rec.bytes), slog.Duration("duration", time.Since(start)))`
  - **What it does:** Line 61 `INFO` level log `"http request"` start karta hai; Line 62 context se `request_id` add karta hai; Line 63 HTTP `method` add karta hai; Line 64 URL `path` add karta hai; Line 65 recorded `status` add karta hai; Line 66 response `bytes` add karta hai; Line 67 elapsed `duration` calculate karke add karta hai; Line 68 `logger.Info(...)` call close karta hai.
  - **Syntax:** Strongly-typed `slog.Attr` constructors (`slog.String`, `slog.Int`, `slog.Duration`).
  - **Why it is written that way:** Typed attributes (`slog.String`, `slog.Int`) plain key-value pairs se zyada fast (zero reflection/allocation) aur type-safe hote hain.
- **Lines 69–71:** `		})` , `	}` , `}`
  - **What it does:** Line 69 `http.HandlerFunc`, Line 70 returned closure, aur Line 71 `AccessLog` function ko band karte hain.
  - **Syntax:** Closing parens/braces.
  - **Why it is written that way:** Scopes close karne ke liye.
- **Line 72:** *(blank line)*
  - **What it does:** `AccessLog` aur `Recover` ko separate karta hai.
  - **Syntax:** Empty line.
  - **Why it is written that way:** Visual clarity.
- **Line 73:** `// Recover catches panics in downstream handlers, logs the stack trace, and returns HTTP 500 JSON.`
  - **What it does:** `Recover` ka doc comment.
  - **Syntax:** `// Recover ...`.
  - **Why it is written that way:** Go doc standard.
- **Line 74:** `func Recover(logger *slog.Logger) func(http.Handler) http.Handler {`
  - **What it does:** Logger accept karke panic-recovery middleware return karta hai.
  - **Syntax:** Middleware constructor signature.
  - **Why it is written that way:** Same uniform style as `AccessLog(logger)`.
- **Lines 75–77:** `if logger == nil { logger = slog.Default() }`
  - **What it does:** Nil logger guard set karta hai.
  - **Syntax:** `if` block.
  - **Why it is written that way:** Safety against nil logger.
- **Line 78:** `	return func(next http.Handler) http.Handler {`
  - **What it does:** Middleware wrapper return karta hai.
  - **Syntax:** Closure function.
  - **Why it is written that way:** Chaining ke liye.
- **Line 79:** `		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {`
  - **What it does:** Per-request wrapper handler define karta hai.
  - **Syntax:** `http.HandlerFunc(...)`.
  - **Why it is written that way:** Har request goroutine mein apna `defer recover()` register karne ke liye (Go mein `recover()` sirf usi goroutine ke panics catch karta hai jisme woh defer hua ho!).
- **Line 80:** `			defer func() {`
  - **What it does:** Deferred anonymous function register karta hai jo normal exit par bhi aur panic unwind hone par bhi chalega.
  - **Syntax:** `defer func() {`.
  - **Why it is written that way:** Go mein `recover()` sirf `defer` kiye gaye function ke andar direct call karne par hi kaam karta hai.
- **Line 81:** `				if rec := recover(); rec != nil {`
  - **What it does:** Check karta hai ki downstream execution mein koi panic hua hai ya nahi.
  - **Syntax:** `if rec := recover(); rec != nil {`.
  - **Why it is written that way:** Normal requests par `recover()` `nil` deta hai (zero overhead); panic par panic value `rec` milti hai.
- **Line 82:** `					if rec == http.ErrAbortHandler {`
  - **What it does:** Check karta hai ki panic Go ka special sentinel `http.ErrAbortHandler` toh nahi hai.
  - **Syntax:** `if rec == http.ErrAbortHandler {`.
  - **Why it is written that way:** `net/http` docs ke mutabik `http.ErrAbortHandler` intentional connection abort signal hota hai — middlewares ko ise swallow nahi karna chahiye.
- **Line 83:** `						panic(rec)`
  - **What it does:** `http.ErrAbortHandler` ko re-panic karke `net/http` server tak pahunchata hai.
  - **Syntax:** `panic(rec)`.
  - **Why it is written that way:** Standard Go HTTP server contract follow karne ke liye.
- **Line 84:** `					}`
  - **What it does:** `ErrAbortHandler` check band karta hai.
  - **Syntax:** `}`.
  - **Why it is written that way:** Block end karne ke liye.
- **Lines 85–91:** `logger.Error("panic recovered", slog.String("request_id", ...), slog.String("method", r.Method), slog.String("path", r.URL.Path), slog.Any("panic", rec), slog.String("stack", string(debug.Stack())))`
  - **What it does:** Line 85 `ERROR` log start karta hai; Lines 86–88 `request_id`, `method`, `path` add karte hain; Line 89 panic value log karta hai (`slog.Any`); Line 90 `debug.Stack()` se poora stack trace string format mein log karta hai; Line 91 call close karta hai.
  - **Syntax:** `logger.Error(...)` with `slog` attributes and `debug.Stack()`.
  - **Why it is written that way:** Stack trace sirf server logs mein jaata hai taaki engineers bug fix kar sakein, client ko kabhi internal stack trace leak na ho!
- **Line 92:** `					WriteError(w, http.StatusInternalServerError, "internal_error", "internal server error", RequestIDFromContext(r.Context()))`
  - **What it does:** Client ko generic safe `500 Internal Server Error` JSON response bhejta hai matching `request_id` ke saath.
  - **Syntax:** `WriteError(...)`.
  - **Why it is written that way:** Uniform JSON error contract maintain hota hai aur response `statusRecorder` ko `500` record karwata hai.
- **Line 93:** `				}`
  - **What it does:** `if rec := recover(); rec != nil` block band karta hai.
  - **Syntax:** `}`.
  - **Why it is written that way:** Block end karne ke liye.
- **Line 94:** `			}()`
  - **What it does:** Deferred anonymous function ko close aur invoke karta hai (`()`).
  - **Syntax:** `}()` (required for `defer func() { ... }()`).
  - **Why it is written that way:** `defer` ko function call chahiye hota hai, function definition nahi.
- **Line 95:** *(blank line)*
  - **What it does:** Defer setup aur `next.ServeHTTP` ko separate karta hai.
  - **Syntax:** Empty line.
  - **Why it is written that way:** Readability.
- **Line 96:** `			next.ServeHTTP(w, r)`
  - **What it does:** Downstream `mux` aur handlers ko chalata hai.
  - **Syntax:** `next.ServeHTTP(w, r)`.
  - **Why it is written that way:** Agar yahan koi panic ho, toh upar wala `defer` turant catch kar lega.
- **Lines 97–99:** `		})` , `	}` , `}`
  - **What it does:** Line 97 `http.HandlerFunc`, Line 98 closure, aur Line 99 `Recover` function band karte hain.
  - **Syntax:** Closing parens/braces.
  - **Why it is written that way:** Function complete karne ke liye.
- **Line 100:** *(blank line)*
  - **What it does:** Public middlewares aur unexported `statusRecorder` helper ko separate karta hai.
  - **Syntax:** Empty line.
  - **Why it is written that way:** Clean file layout.
- **Lines 101–106:** `type statusRecorder struct { http.ResponseWriter; status int; wroteHeader bool; bytes int }`
  - **What it does:** Line 101 struct start karta hai; Line 102 `http.ResponseWriter` ko embed karta hai; Line 103 `status` field; Line 104 `wroteHeader` boolean guard; Line 105 `bytes` counter; Line 106 struct close karta hai.
  - **Syntax:** Struct embedding `http.ResponseWriter` + fields.
  - **Why it is written that way:** `AccessLog` ke liye exact HTTP status aur response size record karne ke liye.
- **Line 107:** *(blank line)*
  - **What it does:** Struct aur methods ko alag karta hai.
  - **Syntax:** Empty line.
  - **Why it is written that way:** Readability.
- **Lines 108–115:** `func (sr *statusRecorder) WriteHeader(code int) { if sr.wroteHeader { return }; sr.status = code; sr.wroteHeader = true; sr.ResponseWriter.WriteHeader(code) }`
  - **What it does:** Line 108 `WriteHeader` override start karta hai; Lines 109–111 check karte hain ki header pehle se toh nahi likha gaya (`wroteHeader` true ho toh duplicate call ignore); Line 112 `sr.status` save karta hai; Line 113 `wroteHeader = true` mark karta hai; Line 114 underlying `ResponseWriter.WriteHeader(code)` forward karta hai; Line 115 method band karta hai.
  - **Syntax:** Pointer receiver method overriding embedded `WriteHeader`.
  - **Why it is written that way:** First status code capture karne ke liye aur double `WriteHeader` calls par safe rehne ke liye.
- **Line 116:** *(blank line)*
  - **What it does:** Methods separate karta hai.
  - **Syntax:** Empty line.
  - **Why it is written that way:** Readability.
- **Lines 117–124:** `func (sr *statusRecorder) Write(p []byte) (int, error) { if !sr.wroteHeader { sr.WriteHeader(http.StatusOK) }; n, err := sr.ResponseWriter.Write(p); sr.bytes += n; return n, err }`
  - **What it does:** Line 117 `Write` override start karta hai; Lines 118–120 ensure karte hain ki agar handler ne bina `WriteHeader` ke seedha `Write` call kiya (jaise `200 OK`), toh `sr.status` properly `200` mark ho jaaye; Line 121 underlying `Write` call karta hai; Line 122 likhe gaye bytes `sr.bytes` mein add karta hai; Line 123 result return karta hai; Line 124 method band karta hai.
  - **Syntax:** Method overriding embedded `Write`.
  - **Why it is written that way:** Response bytes count karne aur implicit `200` capture karne ke liye.
- **Line 125:** *(blank line)*
  - **What it does:** Methods separate karta hai.
  - **Syntax:** Empty line.
  - **Why it is written that way:** Readability.
- **Lines 126–128:** `func (sr *statusRecorder) Unwrap() http.ResponseWriter { return sr.ResponseWriter }`
  - **What it does:** Line 126 `Unwrap` method declare karta hai; Line 127 underlying `ResponseWriter` return karta hai; Line 128 method band karta hai.
  - **Syntax:** Go 1.20+ `http.ResponseController` unwrap convention.
  - **Why it is written that way:** Isse `http.MaxBytesReader` ya `http.ResponseController` wrapper ke peeche asli `http.ResponseWriter` access kar paate hain.
- **Line 129:** *(blank line)*
  - **What it does:** `statusRecorder` aur request ID helpers ko separate karta hai.
  - **Syntax:** Empty line.
  - **Why it is written that way:** Visual organization.
- **Lines 130–141:** `func sanitizeRequestID(raw string) string { ... }`
  - **What it does:** Line 130 helper start karta hai; Line 131 `strings.TrimSpace` karta hai; Lines 132–134 empty ya >128 char ID reject karte hain; Lines 135–139 loop mein check karte hain ki har byte printable non-space ASCII (`0x21` `!` se `0x7e` `~`) ho, warna `""` return karta hai; Line 140 clean `id` return karta hai; Line 141 function band karta hai.
  - **Syntax:** Byte loop check over ASCII range.
  - **Why it is written that way:** Client agar malicious header (newlines/control chars) bheje toh log injection ya header smuggling na ho.
- **Line 142:** *(blank line)*
  - **What it does:** Helpers ko separate karta hai.
  - **Syntax:** Empty line.
  - **Why it is written that way:** Clean spacing.
- **Lines 143–149:** `func newRequestID() string { ... }`
  - **What it does:** Line 143 helper start karta hai; Line 144 16-byte array `b` banata hai; Lines 145–147 `rand.Read` fail hone par timestamp hex fallback dete hain; Line 148 32-char hex string return karta hai; Line 149 function band karta hai.
  - **Syntax:** `crypto/rand` + `encoding/hex`.
  - **Why it is written that way:** Har request ko zero-collision random ID dene ke liye.

---

### File 2 (Changed): `cmd/api/main.go`

#### Step 5 se Kya Change Hua?
- **Imports changed (Lines 4, 6, 10):** `"log"` ko `"log/slog"` se replace kiya, `"os"` (`os.Stdout`, `os.Exit`) add kiya, aur `"github.com/Abhishekkumar122003/expense-api/internal/httpx"` import kiya.
- **Logger + Middleware stack added (Lines 14–18, 36–43):** `slog.NewJSONHandler(os.Stdout, nil)` banaya, `slog.SetDefault(logger)` set kiya, aur naya function `newHTTPHandler(store, logger)` banaya jo exact order **`httpx.RequestID` -> `httpx.AccessLog` -> `httpx.Recover` -> `mux`** wrap karta hai.
- **Structured server & healthz logs (Lines 29–33, 59–62):** `log.Printf`/`log.Fatalf` ko `logger.Info`, `logger.Error` + `os.Exit(1)`, aur `slog.Error` se replace kiya.

#### Full Code: `cmd/api/main.go`

```go
package main

import (
	"log/slog"
	"net/http"
	"os"
	"time"

	"github.com/Abhishekkumar122003/expense-api/internal/expense"
	"github.com/Abhishekkumar122003/expense-api/internal/httpx"
)

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	slog.SetDefault(logger)

	store := expense.NewStore()
	handler := newHTTPHandler(store, logger)

	srv := &http.Server{
		Addr:              ":8080",
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      10 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	logger.Info("expense-api listening", slog.String("addr", srv.Addr))
	if err := srv.ListenAndServe(); err != nil {
		logger.Error("server stopped", slog.Any("error", err))
		os.Exit(1)
	}
}

func newHTTPHandler(store *expense.Store, logger *slog.Logger) http.Handler {
	mux := newMux(store)
	return httpx.RequestID(
		httpx.AccessLog(logger)(
			httpx.Recover(logger)(mux),
		),
	)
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
		slog.Error("healthz write error",
			slog.String("request_id", httpx.RequestIDFromContext(r.Context())),
			slog.Any("error", err),
		)
	}
}
```

#### Line-by-line Explanation (`cmd/api/main.go`)

- **Lines 1–3:** `package main`, blank line, `import (` (unchanged).
- **Line 4:** `	"log/slog"` *(Changed in Step 6)* — **What it does:** Structured logger import karta hai. **Syntax:** `"log/slog"`. **Why:** Old `"log"` ki jagah JSON logs ke liye.
- **Line 5:** `	"net/http"` (unchanged).
- **Line 6:** `	"os"` *(Added in Step 6)* — **What it does:** `os.Stdout` aur `os.Exit(1)` ke liye import karta hai. **Syntax:** `"os"`. **Why:** JSON logs stdout par bhejne aur fatal exit ke liye.
- **Lines 7–9:** `"time"`, blank line, `"github.com/Abhishekkumar122003/expense-api/internal/expense"` (unchanged).
- **Line 10:** `	"github.com/Abhishekkumar122003/expense-api/internal/httpx"` *(Added in Step 6)* — **What it does:** `httpx` middlewares aur `RequestIDFromContext` import karta hai. **Syntax:** Module import path. **Why:** `mux` ko middlewares se wrap karne ke liye.
- **Lines 11–13:** `)`, blank line, `func main() {` (unchanged).
- **Line 14:** `	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))` *(Added in Step 6)* — **What it does:** Ek structured JSON logger banata hai jo `os.Stdout` par JSON lines likhta hai (`nil` = default handler options). **Syntax:** `slog.New(handler)`. **Why:** Production containers stdout se JSON logs collect karte hain.
- **Line 15:** `	slog.SetDefault(logger)` *(Added in Step 6)* — **What it does:** Is JSON logger ko package-level default `slog` logger bana deta hai. **Syntax:** `slog.SetDefault(logger)`. **Why:** Taaki `slog.Error(...)` calls bhi wahi JSON format use karein, plain text nahi.
- **Line 16:** *(blank line)* — **What it does:** Logger setup aur wiring separate karta hai. **Syntax:** Empty line. **Why:** Clarity.
- **Line 17:** `	store := expense.NewStore()` (unchanged).
- **Line 18:** `	handler := newHTTPHandler(store, logger)` *(Changed in Step 6)* — **What it does:** `mux` ke bajaye full middleware-wrapped `http.Handler` banata hai. **Syntax:** `handler := newHTTPHandler(store, logger)`. **Why:** Har request middlewares se guzre.
- **Lines 19–27:** blank line + `srv := &http.Server{ Addr: ":8080", Handler: handler, ... }` — **Line 22 changed (`Handler: handler` instead of `mux`)** so requests enter via `RequestID` first.
- **Line 28:** *(blank line)* — Spacing.
- **Line 29:** `	logger.Info("expense-api listening", slog.String("addr", srv.Addr))` *(Changed in Step 6)* — **What it does:** Structured JSON startup log likhta hai. **Syntax:** `logger.Info(msg, attrs...)`. **Why:** `log.Printf` ki jagah consistent JSON logs.
- **Lines 30–33:** `if err := srv.ListenAndServe(); err != nil { logger.Error("server stopped", slog.Any("error", err)); os.Exit(1) }` *(Changed in Step 6)* — **What it does:** Error log karke exit code `1` se band karta hai. **Syntax:** `logger.Error` + `os.Exit(1)` (kyunki `slog` mein `Fatal` function nahi hota — yeh intentional Go design hai taaki defers ya cleanup explicit rahein). **Why:** Clean structured error reporting.
- **Lines 34–35:** `}`, blank line — Close `main()`.
- **Lines 36–43:** `func newHTTPHandler(store *expense.Store, logger *slog.Logger) http.Handler { mux := newMux(store); return httpx.RequestID(httpx.AccessLog(logger)(httpx.Recover(logger)(mux))) }` *(Added in Step 6)* — **What it does:** Line 36 function start karta hai; Line 37 `mux` banata hai; Lines 38–42 exact outermost-first chain banate hain (`RequestID` bahar -> `AccessLog` beech mein -> `Recover` andar -> `mux` sabse andar); Line 43 band karta hai. **Syntax:** Nested function calls returning `http.Handler`. **Why:** Exact Step 6 middleware order enforce aur Step 8 tests mein reuse karne ke liye.
- **Lines 44–54:** blank line + `newMux(store)` (unchanged from Step 5).
- **Lines 55–64:** `healthzHandler` — **Lines 59–62 changed in Step 6** (`slog.Error("healthz write error", slog.String("request_id", httpx.RequestIDFromContext(r.Context())), slog.Any("error", err))`) taaki error log mein `request_id` aur JSON format mile.

---

### File 3 (Changed): `internal/httpx/error.go`

#### Step 4 se Kya Change Hua?
- **Line 4:** `"log"` -> `"log/slog"`.
- **Line 30:** `log.Printf(...)` -> `slog.Error("write error response", slog.Any("error", err))`.

#### Full Code: `internal/httpx/error.go`

```go
package httpx

import (
	"log/slog"
	"net/http"
)

// ErrorDetail describes a structured API error for JSON responses.
type ErrorDetail struct {
	Code      string `json:"code"`
	Message   string `json:"message"`
	RequestID string `json:"request_id"`
}

// ErrorResponse wraps ErrorDetail under the top-level "error" key.
type ErrorResponse struct {
	Error ErrorDetail `json:"error"`
}

// WriteError writes a standardized JSON error response with the given HTTP status.
func WriteError(w http.ResponseWriter, status int, code, message, requestID string) {
	payload := ErrorResponse{
		Error: ErrorDetail{
			Code:      code,
			Message:   message,
			RequestID: requestID,
		},
	}
	if err := WriteJSON(w, status, payload); err != nil {
		slog.Error("write error response", slog.Any("error", err))
	}
}
```

#### Line-by-line Explanation (`internal/httpx/error.go` — Changed Lines Highlighted)
- **Lines 1–3:** `package httpx`, blank line, `import (` (unchanged).
- **Line 4:** `	"log/slog"` *(Changed in Step 6)* — **What it does:** Structured `slog` package import karta hai. **Syntax:** `"log/slog"`. **Why:** Poore app mein consistent structured JSON logs ke liye.
- **Lines 5–29:** `"net/http"`, `)`, `ErrorDetail`, `ErrorResponse`, `WriteError` payload build + `WriteJSON` call (Step 4 se unchanged).
- **Line 30:** `		slog.Error("write error response", slog.Any("error", err))` *(Changed in Step 6)* — **What it does:** Response write failure ko structured `ERROR` log mein likhta hai. **Syntax:** `slog.Error(msg, slog.Any("error", err))`. **Why:** `log.Printf` hatakar `slog` standardize karne ke liye.
- **Lines 31–32:** `	}`, `}` (unchanged).

---

### File 4 (Changed): `internal/expense/handler.go`

#### Step 5 se Kya Change Hua?
- **Line 5:** `"log"` -> `"log/slog"`.
- **Lines 60–63, 70–73, 81–84, 103–106, 131–136:** `log.Printf(...)` calls ko `slog.Error(...)` with `slog.String("request_id", httpx.RequestIDFromContext(r.Context()))` se replace kiya.
- **Lines 140–142:** `writeAPIError` ab `_ *http.Request` ke bajaye `r *http.Request` use karke `httpx.RequestIDFromContext(r.Context())` pass karta hai!

#### Full Code: `internal/expense/handler.go`

```go
package expense

import (
	"errors"
	"log/slog"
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
		slog.Error("create expense failed",
			slog.String("request_id", httpx.RequestIDFromContext(r.Context())),
			slog.Any("error", err),
		)
		writeAPIError(w, r, http.StatusInternalServerError, "internal_error", "failed to create expense")
		return
	}

	w.Header().Set("Location", "/v1/expenses/"+exp.ID)
	if err := httpx.WriteJSON(w, http.StatusCreated, exp); err != nil {
		slog.Error("write create expense response failed",
			slog.String("request_id", httpx.RequestIDFromContext(r.Context())),
			slog.Any("error", err),
		)
	}
}

// List handles GET /v1/expenses.
func (h *Handler) List(w http.ResponseWriter, r *http.Request) {
	items := h.store.List()
	if err := httpx.WriteJSON(w, http.StatusOK, items); err != nil {
		slog.Error("write list expenses response failed",
			slog.String("request_id", httpx.RequestIDFromContext(r.Context())),
			slog.Any("error", err),
		)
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
		slog.Error("write get expense response failed",
			slog.String("request_id", httpx.RequestIDFromContext(r.Context())),
			slog.Any("error", err),
		)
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
	slog.Error("expense lookup failed",
		slog.String("action", action),
		slog.String("expense_id", id),
		slog.String("request_id", httpx.RequestIDFromContext(r.Context())),
		slog.Any("error", err),
	)
	writeAPIError(w, r, http.StatusInternalServerError, "internal_error", "failed to "+action+" expense")
}

func writeAPIError(w http.ResponseWriter, r *http.Request, status int, code, message string) {
	httpx.WriteError(w, status, code, message, httpx.RequestIDFromContext(r.Context()))
}
```

#### Line-by-line Explanation of Changed Parts (`internal/expense/handler.go`)
- **Lines 1–4:** `package expense`, blank line, `import (`, `"errors"` (unchanged from Step 5).
- **Line 5:** `	"log/slog"` *(Changed in Step 6)* — **What it does:** `"log"` ki jagah `"log/slog"` import karta hai. **Syntax:** `"log/slog"`. **Why:** Structured JSON error logging.
- **Lines 6–59:** `Handler`, `createExpenseRequest`, `NewHandler`, `RegisterRoutes`, `Create` decode & validation, `h.store.Create(...)` (unchanged from Step 5).
- **Lines 60–63:** `slog.Error("create expense failed", slog.String("request_id", httpx.RequestIDFromContext(r.Context())), slog.Any("error", err))` *(Changed in Step 6)* — **What it does:** Store create failure ko `request_id` ke saath structured log karta hai. **Syntax:** `slog.Error(msg, attrs...)`. **Why:** Specific request ke log aur error trace correlate ho sakein.
- **Lines 64–69:** `return`, `Location` header, `httpx.WriteJSON` (unchanged).
- **Lines 70–73:** `slog.Error("write create expense response failed", ...)` *(Changed in Step 6)* — **What it does:** Response write error `request_id` ke saath log karta hai. **Syntax:** `slog.Error(...)`. **Why:** `slog` consistency.
- **Lines 74–80:** Close `Create`, `List` start, `h.store.List()`, `httpx.WriteJSON` (unchanged).
- **Lines 81–84:** `slog.Error("write list expenses response failed", ...)` *(Changed in Step 6)* — **What it does:** List response write error `request_id` ke saath log karta hai. **Syntax:** `slog.Error(...)`. **Why:** `slog` consistency.
- **Lines 85–102:** Close `List`, `Get` body, `httpx.WriteJSON` (unchanged).
- **Lines 103–106:** `slog.Error("write get expense response failed", ...)` *(Changed in Step 6)* — **What it does:** Get response write error `request_id` ke saath log karta hai. **Syntax:** `slog.Error(...)`. **Why:** `slog` consistency.
- **Lines 107–130:** Close `Get`, `Delete` body, `handleLookupError` `ErrNotFound` branch (unchanged).
- **Lines 131–136:** `slog.Error("expense lookup failed", slog.String("action", action), slog.String("expense_id", id), slog.String("request_id", httpx.RequestIDFromContext(r.Context())), slog.Any("error", err))` *(Changed in Step 6)* — **What it does:** Lookup error ke saath `action`, `expense_id`, `request_id`, aur `error` fields structured log karta hai. **Syntax:** `slog.Error(...)`. **Why:** Structured debugging attributes.
- **Lines 137–139:** `writeAPIError(...)`, close `handleLookupError`, blank line (unchanged).
- **Line 140:** `func writeAPIError(w http.ResponseWriter, r *http.Request, status int, code, message string) {` *(Changed in Step 6)* — **What it does:** Ab `_` ke bajaye parameter `r` ko active use karta hai. **Syntax:** Named parameter `r *http.Request`. **Why:** `r.Context()` se request ID padhne ke liye.
- **Line 141:** `	httpx.WriteError(w, status, code, message, httpx.RequestIDFromContext(r.Context()))` *(Changed in Step 6)* — **What it does:** Empty `""` ki jagah real request ID JSON error body mein bhejta hai! **Syntax:** `httpx.WriteError(..., httpx.RequestIDFromContext(r.Context()))`. **Why:** Ab client ke error JSON mein `"request_id"` match karega `X-Request-ID` header se!
- **Line 142:** `}` (unchanged).

---

## 3. Naye Go Concepts (Chhote Separate Examples Ke Saath)

### Concept 1: Middleware Pattern (`func(http.Handler) http.Handler`)
Middleware ek function hai jo `http.Handler` leta hai aur uske aage-peeche apna logic laga kar ek naya `http.Handler` return karta hai.
```go
func AddHeader(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-App", "expense-api") // Before handler
		next.ServeHTTP(w, r)                    // Run next handler
	})
}
```

### Concept 2: `context.Context` & Unexported `contextKey`
Context keys ke liye hamesha unexported custom type banate hain taaki koi doosra package accidentally same key overwrite na kar de.
```go
type ctxKey string
const userKey ctxKey = "user"

ctx := context.WithValue(r.Context(), userKey, "abhishek")
name, _ := ctx.Value(userKey).(string)
```

### Concept 3: Wrapping `http.ResponseWriter` (`statusRecorder` + `Unwrap`)
`http.ResponseWriter` status code wapas padhne nahi deta, isliye struct embedding se `WriteHeader` aur `Write` intercept karte hain, aur `Unwrap()` se modern Go tools (`ResponseController`) ko asli writer access dete hain.
```go
type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (sr *statusRecorder) WriteHeader(code int) {
	sr.status = code
	sr.ResponseWriter.WriteHeader(code)
}
```

### Concept 4: `log/slog` Structured JSON Logging
`slog.NewJSONHandler` JSON lines output karta hai jisme typed fields (`slog.String`, `slog.Int`, `slog.Duration`) hote hain.
```go
logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))
logger.Info("request done", slog.String("method", "GET"), slog.Int("status", 200))
// Output: {"time":"...","level":"INFO","msg":"request done","method":"GET","status":200}
```

### Concept 5: Panic Recovery (`defer` + `recover()` + `debug.Stack()`)
`defer` ke andar `recover()` kisi unhandled panic ko pakad kar server crash hone se bacha leta hai.
```go
func safeRun() {
	defer func() {
		if r := recover(); r != nil {
			fmt.Println("caught panic:", r)
		}
	}()
	panic("something broke")
}
```

---

## 4. Request Flow (Outermost-First Middleware Chain)

```text
Incoming HTTP Request
   │
   ▼
1. httpx.RequestID (outermost)
   - Incoming X-Request-ID sanitize karta hai (ya naya 32-hex ID banata hai)
   - Context mein ID rakhta hai + response header "X-Request-ID" set karta hai
   │
   ▼
2. httpx.AccessLog(logger)
   - start := time.Now()
   - w ko &statusRecorder{ResponseWriter: w, status: 200} mein wrap karta hai
   │
   ▼
3. httpx.Recover(logger)
   - defer recover() lagata hai
   │
   ▼
4. mux (http.ServeMux) -> Handler (e.g. GET /v1/expenses/missing)
   ├── Normal/Error case (404):
   │     writeAPIError -> httpx.WriteError(..., RequestIDFromContext(r.Context()))
   │     rec.WriteHeader(404) & rec.Write(json) -> bytes & status=404 recorded!
   └── Panic case (unexpected bug):
         Recover catches panic -> slog.Error with debug.Stack()
         WriteError(..., 500, "internal_error", ..., reqID) -> status=500 recorded!
   │
   ▼
5. Control AccessLog mein wapas aata hai:
   - logger.Info("http request", request_id, method, path, status, bytes, duration)
   │
   ▼
Client receives Response with header `X-Request-ID: <id>` (+ matching `request_id` in JSON errors)
```

---

## 5. Common Mistakes Aur Agar Important Line Hata Dein Toh Kya Tootega?

### Common Beginner Mistakes
1. **Middleware order ulta kar dena (`Recover` bahar, `RequestID` andar):**
   Agar `RequestID` andar hoga, toh `AccessLog` aur `Recover` ke logs mein `request_id` empty `""` aayega! Agar `AccessLog` andar aur `Recover` bahar ho, toh panic wali requests access log mein record hi nahi hongi!
2. **`w.Header().Set("X-Request-ID", id)` ko `next.ServeHTTP` ke BAAD likhna:**
   `next.ServeHTTP` ke andar handler `WriteHeader` + body bhej chuka hota hai — baad mein header set karne ka koi asar nahi hota aur client ko `X-Request-ID` header nahi milega!
3. **`statusRecorder.Write` mein `if !sr.wroteHeader { sr.WriteHeader(http.StatusOK) }` bhool jaana:**
   Agar koi handler bina `WriteHeader` call kiye sirf `w.Write(...)` kare aur `wroteHeader` flag update na ho, toh `WriteHeader` ki logic miss ho sakti hai.
4. **Client ke `X-Request-ID` ko bina sanitize kiye log/header mein daal dena:**
   Bina validation ke newline ya oversized header bhejne par logs corrupt ho sakte hain.

### Agar Important Line Hata Dein Toh Kya Tootega?
- **`middleware.go` Line 40 (`w.Header().Set(RequestIDHeader, id)`) hata dein:**
  `request_id` context aur JSON errors mein toh milega, par HTTP response header `X-Request-ID` gayab ho jayega (`200`/`201`/`204` responses par client ko trace ID nahi milega)!
- **`middleware.go` Line 39 (`ctx := context.WithValue(...)`) ya Line 42 (`r.WithContext(ctx)`) hata dein:**
  `RequestIDFromContext(r.Context())` hamesha `""` return karega — `AccessLog`, `Recover`, aur JSON error payloads mein `request_id` blank ho jayega!
- **`middleware.go` Lines 80–94 (`defer func() { recover() ... }()`) hata dein:**
  Kisi bhi route mein ek nil-pointer panic aane par poora server process crash ho kar band ho jayega!
- **`handler.go` Line 141 mein `httpx.RequestIDFromContext(r.Context())` hata kar `""` kar dein:**
  `X-Request-ID` header mein ID dikhegi, par error JSON body mein `"request_id":""` empty reh jayega!

---

## 6. Is Step Ko Test Karne Ke Commands Aur Expected Output

1. **Formatting, static analysis, aur build check:**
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
   **Expected JSON log on startup:**
   ```json
   {"time":"...","level":"INFO","msg":"expense-api listening","addr":":8080"}
   ```

3. **Request ID auto-generation aur matching error body test karein (Terminal 2):**
   ```bash
   curl -i http://localhost:8080/v1/expenses/missing
   ```
   **Expected output:**
   ```http
   HTTP/1.1 404 Not Found
   Content-Type: application/json
   X-Request-Id: <32-hex-id>
   ...

   {"error":{"code":"not_found","message":"expense not found","request_id":"<same-32-hex-id>"}}
   ```

4. **Custom `X-Request-ID` propagation test karein (Terminal 2):**
   ```bash
   curl -i -H "X-Request-ID: trace-42" http://localhost:8080/v1/expenses/missing
   ```
   **Expected output:** Header `X-Request-Id: trace-42`, JSON `"request_id":"trace-42"`, aur Terminal 1 par `slog` JSON access log:
   ```json
   {"time":"...","level":"INFO","msg":"http request","request_id":"trace-42","method":"GET","path":"/v1/expenses/missing","status":404,"bytes":85,"duration":35759}
   ```

---

## 7. Teen Practice Questions (Answers Neeche Hain)

1. **Question 1:** Agar hum middleware order `AccessLog -> RequestID -> Recover -> mux` kar dein (i.e. `AccessLog` ko `RequestID` ke bahar rakhein), toh kya problem hogi?
2. **Question 2:** `AccessLog` aur `Recover` ke order mein `AccessLog` ko `Recover` ke bahar rakhne ka kya fayda hai?
3. **Question 3:** Humne `context.WithValue` ke liye plain `"request_id"` string ke bajaye unexported `type contextKey string` kyun banaya?

---

### Answers

1. **Answer 1:** Jab `AccessLog` chalega aur `next.ServeHTTP` return hone par `RequestIDFromContext(r.Context())` read karega, toh uske `r` mein original context hai (jisme abhi `request_id` tha hi nahi, kyunki `RequestID` ne `r.WithContext(ctx)` sirf apne neeche wale handlers ko pass kiya tha!). Isliye access logs mein `request_id` empty `""` aayega.
2. **Answer 2:** Jab kisi handler mein panic hota hai, toh `Recover` use catch karke `500` response likhta hai aur panic ko aage nahi badhne deta. Kyunki `AccessLog` `Recover` ke bahar hai, control cleanly `AccessLog` par laut-ta hai aur `AccessLog` us panicking request ko bhi `status: 500` aur duration ke saath log karta hai.
3. **Answer 3:** Go mein `context.WithValue` key ki type AND value dono compare karta hai. Agar koi third-party ya doosra package bhi plain string `"request_id"` use kare toh values collide/overwrite ho sakti hain. Unexported `contextKey` type rakhne se sirf `httpx` package hi woh exact key create kar sakta hai.
