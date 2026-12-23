# Step 7: Graceful Shutdown (`signal.NotifyContext` + 10s `srv.Shutdown`)

## 1. Humne Kya Banaya Aur Production Backend Ko Iski Zaroorat Kyun Hai?

Is step mein humne `cmd/api/main.go` mein **graceful shutdown** add kiya hai taaki server band hote waqt active HTTP requests beech mein na tootein:

1. **`signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)`**: Terminal ke `Ctrl+C` (`os.Interrupt` / `SIGINT`) aur container/orchestrator ke `SIGTERM` signal ko listen karta hai.
2. **Goroutine + Buffered Error Channel (`errCh`)**: `srv.ListenAndServe()` ko background goroutine mein chalaya aur `select` se listen errors aur shutdown signal dono wait kiye, `http.ErrServerClosed` ko planned shutdown maankar ignore kiya.
3. **`srv.Shutdown(shutdownCtx)` with 10s Timeout**: Signal aate hi fresh `context.WithTimeout(context.Background(), 10*time.Second)` banakar `srv.Shutdown` call kiya jo naye connections rokta hai aur chalu requests ko finish hone ke liye max 10 seconds deta hai.
4. **`run(logger) error` pattern**: `main()` se server logic `run()` mein nikala taaki `defer stop()` aur `defer cancel()` hamesha execute hon (`os.Exit` defers nahi chalata!).

### Production backend ko iski zaroorat kyun hai?
- **Zero-downtime deployments (Kubernetes / Docker / ECS)**: Jab aap naya code deploy karte ho, orchestrator purane container ko pehle `SIGTERM` bhejta hai aur phir kuch seconds baad force kill karta hai. Agar graceful shutdown na ho, toh jo user us waqt `POST /v1/expenses` bhej raha tha uska connection beech mein kat jayega (`502 Bad Gateway` / `connection reset by peer`)!
- **In-flight request safety**: `srv.Shutdown(shutdownCtx)` naye TCP connections lena turant band karta hai, idle keep-alive sockets close karta hai, aur jo requests abhi process ho rahi hain unhe 10 seconds tak cleanly complete hone ka mauka deta hai.

---

## 2. Changed File Ka Full Code Aur Line-by-Line Explanation

Is step mein sirf `cmd/api/main.go` change hui hai.

### Step 6 se Kya Change Hua?
- **New Imports (Lines 4–6, 10–11):** `"context"`, `"errors"`, `"fmt"`, `"os/signal"`, aur `"syscall"` add kiye.
- **`main()` refactored to call `run(logger)` (Lines 18–27):** Error aane par log karke `os.Exit(1)`, aur clean exit par `"server stopped cleanly"` log kiya.
- **New function `run(logger *slog.Logger) error` (Lines 29–70):** `signal.NotifyContext`, `errCh` goroutine, `select`, aur `srv.Shutdown` with 10s timeout add kiya.
- **`newHTTPHandler`, `newMux`, `healthzHandler` (Lines 72–100):** Step 6 se bilkul unchanged.

### Full Code: `cmd/api/main.go`

```go
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/Abhishekkumar122003/expense-api/internal/expense"
	"github.com/Abhishekkumar122003/expense-api/internal/httpx"
)

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	slog.SetDefault(logger)

	if err := run(logger); err != nil {
		logger.Error("server exited with error", slog.Any("error", err))
		os.Exit(1)
	}
	logger.Info("server stopped cleanly")
}

func run(logger *slog.Logger) error {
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

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	errCh := make(chan error, 1)
	go func() {
		logger.Info("expense-api listening", slog.String("addr", srv.Addr))
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
		close(errCh)
	}()

	select {
	case err := <-errCh:
		return err
	case <-ctx.Done():
		stop()
		logger.Info("shutdown signal received")

		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()

		if err := srv.Shutdown(shutdownCtx); err != nil {
			return fmt.Errorf("graceful shutdown: %w", err)
		}

		return <-errCh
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
- **Line 4:** `	"context"` *(Added in Step 7)*
  - **What it does:** `context.Background()` aur `context.WithTimeout` ke liye import karta hai.
  - **Syntax:** `"context"`.
  - **Why it is written that way:** Signal context aur 10-second shutdown deadline context dono `context` package se bante hain.
- **Line 5:** `	"errors"` *(Added in Step 7)*
  - **What it does:** `errors.Is(err, http.ErrServerClosed)` check ke liye import karta hai.
  - **Syntax:** `"errors"`.
  - **Why it is written that way:** `Shutdown()` ke baad `ListenAndServe` jo `http.ErrServerClosed` deta hai use actual crash error se alag pehchanne ke liye.
- **Line 6:** `	"fmt"` *(Added in Step 7)*
  - **What it does:** `fmt.Errorf("graceful shutdown: %w", err)` error wrapping ke liye import karta hai.
  - **Syntax:** `"fmt"`.
  - **Why it is written that way:** Error ke saath context add karne (`%w` preserves wrapped error for `errors.Is/As`).
- **Lines 7–9:** `"log/slog"`, `"net/http"`, `"os"` (unchanged from Step 6).
- **Line 10:** `	"os/signal"` *(Added in Step 7)*
  - **What it does:** Modern Go 1.16+ `signal.NotifyContext` ke liye import karta hai.
  - **Syntax:** `"os/signal"`.
  - **Why it is written that way:** Manual `chan os.Signal` + `signal.Notify` boilerplate ke bajaye clean context cancellation mil jaati hai.
- **Line 11:** `	"syscall"` *(Added in Step 7)*
  - **What it does:** POSIX `syscall.SIGTERM` constant ke liye import karta hai.
  - **Syntax:** `"syscall"`.
  - **Why it is written that way:** `os.Interrupt` portable `SIGINT` hai, jabki `SIGTERM` `syscall` package mein defined hota hai (Docker/Kubernetes yahi bhejte hain).
- **Lines 12–17:** `"time"`, blank line, `internal/expense`, `internal/httpx`, `)`, blank line (unchanged).
- **Line 18:** `func main() {` (unchanged).
- **Lines 19–20:** `logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))` aur `slog.SetDefault(logger)` (unchanged from Step 6).
- **Line 21:** *(blank line)* — Spacing.
- **Lines 22–25:** `if err := run(logger); err != nil { logger.Error("server exited with error", slog.Any("error", err)); os.Exit(1) }` *(Changed in Step 7)*
  - **What it does:** `run(logger)` chalata hai; agar error aaye toh log karke exit code `1` se program band karta hai.
  - **Syntax:** `if err := run(logger); err != nil { ... }`.
  - **Why it is written that way:** `run` ke andar ke saare `defer` cleanups pehle execute ho jaate hain, aur phir sirf `main()` mein `os.Exit(1)` call hota hai!
- **Line 26:** `	logger.Info("server stopped cleanly")` *(Added in Step 7)*
  - **What it does:** Clean shutdown complete hone par confirmation JSON log likhta hai.
  - **Syntax:** `logger.Info(...)`.
  - **Why it is written that way:** Ops/logs mein clearly dikhe ki shutdown cleanly complete hua.
- **Line 27:** `}` — Closes `main()`.
- **Line 28:** *(blank line)* — Separates `main()` and `run()`.
- **Line 29:** `func run(logger *slog.Logger) error {` *(Added in Step 7)*
  - **What it does:** Server lifecycle manage karne wala function define karta hai jo `error` return karta hai.
  - **Syntax:** `func run(logger *slog.Logger) error {`.
  - **Why it is written that way:** `error` return karne se `defer` statements reliably chalte hain aur logic testable rehta hai.
- **Lines 30–40:** `store := expense.NewStore()`, `handler := newHTTPHandler(store, logger)`, `srv := &http.Server{...}` *(Moved from `main()` into `run()` in Step 7)*.
- **Line 41:** *(blank line)* — Spacing.
- **Line 42:** `	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)` *(Added in Step 7)*
  - **What it does:** Ek context `ctx` banata hai jo `SIGINT` (`os.Interrupt`) ya `SIGTERM` aate hi automatically cancel ho jaata hai.
  - **Syntax:** `ctx, stop := signal.NotifyContext(parentCtx, signals...)`.
  - **Why it is written that way:** Go mein OS signals ko idiomatic `<-ctx.Done()` channel event mein convert karne ka sabse clean tareeqa.
- **Line 43:** `	defer stop()` *(Added in Step 7)*
  - **What it does:** `run()` exit hone par OS signal listener deregister aur resources free karta hai.
  - **Syntax:** `defer stop()`.
  - **Why it is written that way:** Agar server signal ke bajaye startup error se exit ho (e.g. port busy), toh signal watcher leak na ho.
- **Line 44:** *(blank line)* — Spacing.
- **Line 45:** `	errCh := make(chan error, 1)` *(Added in Step 7)*
  - **What it does:** Capacity `1` ka buffered error channel banata hai.
  - **Syntax:** `make(chan error, 1)`.
  - **Why it is written that way:** Buffered (`1`) rakhne se agar goroutine error send kare aur main goroutine select exit kar chuki ho, toh goroutine send par hamesha ke liye block/leak nahi hogi!
- **Line 46:** `	go func() {` *(Added in Step 7)*
  - **What it does:** HTTP server ko ek background goroutine mein launch karta hai.
  - **Syntax:** `go func() {`.
  - **Why it is written that way:** `srv.ListenAndServe()` blocking call hai; agar ise main goroutine par chalate toh neeche wala `select` (`ctx.Done()`) kabhi pahunch hi nahi paata!
- **Line 47:** `		logger.Info("expense-api listening", slog.String("addr", srv.Addr))` *(Moved inside goroutine in Step 7)*
  - **What it does:** Server listen start hone se theek pehle JSON startup log print karta hai.
  - **Syntax:** `logger.Info(...)`.
  - **Why it is written that way:** Startup visibility ke liye.
- **Line 48:** `		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {` *(Changed in Step 7)*
  - **What it does:** Server run karta hai aur sirf tabhi error report karta hai jab woh `http.ErrServerClosed` NA ho.
  - **Syntax:** `if err := ...; err != nil && !errors.Is(err, http.ErrServerClosed) {`.
  - **Why it is written that way:** Jab `srv.Shutdown` call hota hai, `ListenAndServe()` **hamesha** `http.ErrServerClosed` return karta hai — woh expected behavior hai, failure nahi!
- **Line 49:** `			errCh <- err` *(Added in Step 7)*
  - **What it does:** Unexpected server crash/bind error ko `errCh` channel par bhejta hai.
  - **Syntax:** Channel send `errCh <- err`.
  - **Why it is written that way:** Main goroutine ko error return karne ke liye.
- **Line 50:** `		}` — Closes `if`.
- **Line 51:** `		close(errCh)` *(Added in Step 7)*
  - **What it does:** `ListenAndServe` return hone ke baad `errCh` channel ko close karta hai.
  - **Syntax:** `close(errCh)`.
  - **Why it is written that way:** Step 68 par `return <-errCh` tabhi cleanly unblock hoga jab `errCh` close ho (normal shutdown par closed channel zero-value `nil` return karta hai!).
- **Line 52:** `	}()` *(Added in Step 7)*
  - **What it does:** Anonymous goroutine function band aur start karta hai.
  - **Syntax:** `}()`.
  - **Why it is written that way:** Immediately invoked goroutine syntax.
- **Line 53:** *(blank line)* — Spacing.
- **Line 54:** `	select {` *(Added in Step 7)*
  - **What it does:** Do channels (`errCh` ya `ctx.Done()`) mein se jo pehle ready ho uska wait karta hai.
  - **Syntax:** `select {`.
  - **Why it is written that way:** Ya toh server pehle fail hoga (`errCh`), ya user/OS pehle shutdown signal bhejega (`ctx.Done()`).
- **Line 55:** `	case err := <-errCh:` *(Added in Step 7)*
  - **What it does:** Agar server goroutine startup ya runtime par crash hokar error bheje (ya close ho), toh receive karta hai.
  - **Syntax:** `case err := <-errCh:`.
  - **Why it is written that way:** Port already in use jaise failures turant catch karne ke liye.
- **Line 56:** `		return err` *(Added in Step 7)*
  - **What it does:** Error caller (`main`) ko return karta hai.
  - **Syntax:** `return err`.
  - **Why it is written that way:** `defer stop()` chale aur `main()` exit code `1` se band ho.
- **Line 57:** `	case <-ctx.Done():` *(Added in Step 7)*
  - **What it does:** Jab `SIGINT` ya `SIGTERM` aane se `ctx` cancel hota hai, toh yeh branch trigger hoti hai.
  - **Syntax:** `case <-ctx.Done():`.
  - **Why it is written that way:** Graceful shutdown sequence shuru karne ka trigger.
- **Line 58:** `		stop()` *(Added in Step 7)*
  - **What it does:** Signal notification turant reset karta hai taaki agar shutdown ke dauran user dobara `Ctrl+C` dabaye, toh OS immediately process band kar sake.
  - **Syntax:** `stop()`.
  - **Why it is written that way:** Standard Go `signal.NotifyContext` best practice (stuck shutdown ko second `Ctrl+C` se force-exit karne dena).
- **Line 59:** `		logger.Info("shutdown signal received")` *(Added in Step 7)*
  - **What it does:** Logs mein record karta hai ki graceful shutdown shuru ho gaya hai.
  - **Syntax:** `logger.Info(...)`.
  - **Why it is written that way:** Deployment observability ke liye.
- **Line 60:** *(blank line)* — Spacing.
- **Line 61:** `		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)` *(Added in Step 7)*
  - **What it does:** **Naye `context.Background()`** se 10-second deadline wala `shutdownCtx` banata hai.
  - **Syntax:** `context.WithTimeout(context.Background(), 10*time.Second)`.
  - **Why it is written that way:** **Bahut zaroori:** Yahan `ctx` nahi balki `context.Background()` parent lena hai, kyunki `ctx` toh signal aate hi ALREADY cancelled ho chuka hai!
- **Line 62:** `		defer cancel()` *(Added in Step 7)*
  - **What it does:** `run` return hone par timer resources leak na hon isliye `cancel` defer karta hai.
  - **Syntax:** `defer cancel()`.
  - **Why it is written that way:** Agar shutdown 1ms mein finish ho jaaye, toh 10-second internal timer turant release ho jaata hai.
- **Line 63:** *(blank line)* — Spacing.
- **Line 64:** `		if err := srv.Shutdown(shutdownCtx); err != nil {` *(Added in Step 7)*
  - **What it does:** Server ka graceful shutdown chalata hai — naye connections band, idle connections closed, aur active requests ko max 10 seconds wait karta hai.
  - **Syntax:** `if err := srv.Shutdown(shutdownCtx); err != nil {`.
  - **Why it is written that way:** Agar 10 seconds mein koi request khatam na ho, toh `shutdownCtx` expire hokar `context.DeadlineExceeded` error return karega.
- **Line 65:** `			return fmt.Errorf("graceful shutdown: %w", err)` *(Added in Step 7)*
  - **What it does:** Shutdown failure (e.g. 10s timeout exceeded) ko wrap karke return karta hai.
  - **Syntax:** `return fmt.Errorf("...: %w", err)`.
  - **Why it is written that way:** Caller ko non-zero exit code `1` ke saath exact shutdown reason log ho.
- **Line 66:** `		}` — Closes `if err := srv.Shutdown(...)`.
- **Line 67:** *(blank line)* — Spacing.
- **Line 68:** `		return <-errCh` *(Added in Step 7)*
  - **What it does:** Server goroutine ke poori tarah exit aur `errCh` close hone ka wait karta hai, aur result (`nil` on clean shutdown) return karta hai.
  - **Syntax:** `return <-errCh`.
  - **Why it is written that way:** Guarantee karta hai ki `run()` return hone se pehle `ListenAndServe` goroutine 100% finish ho chuki hai.
- **Lines 69–70:** `	}` aur `}` — Line 69 `select` ko aur Line 70 `run()` ko band karta hai.
- **Lines 71–100:** Blank line + `newHTTPHandler`, `newMux`, `healthzHandler` (Step 6 se unchanged).

---

## 3. Naye Go Concepts (Chhote Separate Examples Ke Saath)

### Concept 1: `signal.NotifyContext`
OS signals (`os.Interrupt`, `syscall.SIGTERM`) ko `context.Context` cancellation mein badalta hai.
```go
ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
defer stop()
<-ctx.Done() // Blocks until Ctrl+C or SIGTERM
```

### Concept 2: `select` on Multiple Channels
`select` ek saath multiple channel operations par wait karta hai aur jo pehle ready ho use chalata hai.
```go
select {
case err := <-errCh:
	fmt.Println("error:", err)
case <-ctx.Done():
	fmt.Println("cancelled")
}
```

### Concept 3: Buffered Channel `make(chan error, 1)`
Capacity `1` hone se sender goroutine bina receiver ke wait kiye ek item bhej kar exit ho sakti hai (zero goroutine leak).
```go
ch := make(chan error, 1)
go func() {
	ch <- errors.New("boom") // Never blocks even if receiver stops listening
	close(ch)
}()
```

### Concept 4: `srv.Shutdown(ctx)` vs `srv.Close()`
- `srv.Close()` saare active connections ko **turant kaat deta hai** (users ko error milta hai).
- `srv.Shutdown(ctx)` naye connections rokta hai aur **chalu requests ko `ctx` deadline tak complete hone deta hai** (`ListenAndServe` `http.ErrServerClosed` return karta hai).

### Concept 5: Why `main()` Calls `run() error` (`os.Exit` Skips `defer`)
```go
func main() {
	if err := run(); err != nil {
		os.Exit(1) // Yahan run() ke saare defers pehle hi chal chuke hain!
	}
}
```

---

## 4. Lifecycle / Shutdown Flow

```text
1. main() -> run(logger)
   ├── signal.NotifyContext(..., os.Interrupt, syscall.SIGTERM) -> ctx, stop
   ├── Goroutine: srv.ListenAndServe() listens on :8080
   └── Main goroutine blocks on select { errCh | ctx.Done() }

2. User Ctrl+C (SIGINT) ya Docker/K8s (SIGTERM) bhejta hai
   └── ctx.Done() closes!

3. case <-ctx.Done():
   ├── stop() (resets signal handler so 2nd Ctrl+C force-exits)
   ├── logs "shutdown signal received"
   ├── shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
   └── srv.Shutdown(shutdownCtx):
         ├── Stops accepting new TCP connections
         ├── Closes idle keep-alive sockets
         ├── Waits up to 10s for active requests to finish
         └── Unblocks ListenAndServe() -> returns http.ErrServerClosed (ignored) -> close(errCh)

4. return <-errCh returns nil -> defer cancel() -> defer stop()
   └── main() logs "server stopped cleanly" -> exits with code 0
```

---

## 5. Common Mistakes Aur Agar Important Line Hata Dein Toh Kya Tootega?

### Common Beginner Mistakes
1. **BUG: `context.WithTimeout(ctx, 10*time.Second)` likh dena (`context.Background()` ki jagah):**
   `ctx` signal aane par ALREADY cancelled hai! Agar aap `ctx` ko parent banayenge, toh `shutdownCtx` ban-te hi instantly expired hoga aur `srv.Shutdown` active requests ko 0ms mein fail kar dega!
2. **`http.ErrServerClosed` ko fatal error maan lena:**
   `srv.Shutdown` call hone par `ListenAndServe` hamesha `http.ErrServerClosed` return karta hai. Agar `!errors.Is(err, http.ErrServerClosed)` check na ho, toh har clean shutdown fail (`exit 1`) dikhayega!
3. **`os.Exit(1)` ko `run()` ke andar likh dena:**
   `os.Exit` turant process kill karta hai bina `defer stop()` ya `defer cancel()` chalaye.
4. **Sirf `os.Interrupt` listen karna, `syscall.SIGTERM` bhool jaana:**
   Local `Ctrl+C` chalega par Docker/Kubernetes ke `SIGTERM` par server gracefully shutdown nahi hoga (30s baad `SIGKILL` khaayega).

### Agar Important Line Hata Dein Toh Kya Tootega?
- **Line 42 (`signal.NotifyContext(...)`) hata dein:**
  `SIGTERM` / `Ctrl+C` par process turant OS signal se terminate ho jayega bina active requests finish kiye (`srv.Shutdown` kabhi chalega hi nahi).
- **Line 48 (`&& !errors.Is(err, http.ErrServerClosed)`) hata dein:**
  `Shutdown` ke time `ListenAndServe()` `http.ErrServerClosed` `errCh` mein daal dega aur server clean shutdown ke bawajood error code `1` se exit karega!
- **Line 61 (`context.Background()`) badal kar `ctx` kar dein:**
  `srv.Shutdown(shutdownCtx)` turant `context.Canceled` error dega bina requests drain kiye!
- **Line 64 (`srv.Shutdown(shutdownCtx)`) hata dein:**
  Listeners close nahi honge aur `<-errCh` hamesha ke liye hang (deadlock) ho jayega!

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

2. **Manual Graceful Shutdown Test (`Ctrl+C` / `SIGINT`):**
   ```bash
   go run ./cmd/api
   ```
   *(Server start hone ke baad `Ctrl+C` dabayein)*
   **Expected output:**
   ```json
   {"time":"...","level":"INFO","msg":"expense-api listening","addr":":8080"}
   {"time":"...","level":"INFO","msg":"shutdown signal received"}
   {"time":"...","level":"INFO","msg":"server stopped cleanly"}
   ```
   Exit code check karne ke liye `echo $?` chalayein — `0` aana chahiye!

3. **`SIGTERM` Test (build karke):**
   ```bash
   go build -o /tmp/expense-api ./cmd/api
   /tmp/expense-api &
   PID=$!
   sleep 1
   kill -TERM $PID
   wait $PID
   echo "exit=$?"
   rm -f /tmp/expense-api
   ```
   **Expected output:** `shutdown signal received`, `server stopped cleanly`, aur `exit=0`.

---

## 7. Teen Practice Questions (Answers Neeche Hain)

1. **Question 1:** Line 61 mein `context.WithTimeout(context.Background(), 10*time.Second)` ki jagah agar galti se `context.WithTimeout(ctx, 10*time.Second)` likh dein, toh kya hoga aur kyun?
2. **Question 2:** `srv.ListenAndServe()` ko goroutine mein chalate waqt humne unbuffered `make(chan error)` ke bajaye buffered `make(chan error, 1)` kyun banaya?
3. **Question 3:** `case <-ctx.Done():` ke andar humne `defer stop()` hone ke bawajood `stop()` turant dobara kyun call kiya?

---

### Answers

1. **Answer 1:** `ctx` signal aane par pehle se hi cancelled hai. Cancelled context se child timeout context banane par woh turant cancelled state mein banta hai — isliye `srv.Shutdown(shutdownCtx)` bina 10 seconds wait kiye immediately `context.Canceled` error return kar dega!
2. **Answer 2:** Taaki agar server goroutine error bheje aur kisi reason se `select` dusri branch (`<-ctx.Done()`) par chala gaya ho, toh goroutine send par hamesha ke liye atak (leak) na jaaye; buffer `1` send ko non-blocking bana deta hai.
3. **Answer 3:** `stop()` OS signal listener ko reset karta hai. Ise turant call karne se agar graceful shutdown mein 10 seconds lag rahe hon aur user dobara `Ctrl+C` press kare, toh normal OS interrupt behavior se process turant band ho sakta hai.
