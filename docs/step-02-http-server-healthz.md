# Step 2: `http.ServeMux`, `GET /healthz`, aur `http.Server` Timeouts

## 1. Humne Kya Banaya Aur Production Backend Ko Iski Zaroorat Kyun Hai?

Is step mein humne `cmd/api/main.go` ko ek simple CLI print program se ek real HTTP web server mein upgrade kiya hai:

1. **`http.ServeMux` (Router)**: Go ka built-in HTTP request router banaya aur `GET /healthz` route register kiya.
2. **`GET /healthz` Endpoint**: Ek health-check handler likha jo `200 OK`, `Content-Type: application/json`, aur `{"status":"ok"}` JSON return karta hai.
3. **`http.Server` with Timeouts**: Default `http.ListenAndServe` use karne ke bajaye apna configured `&http.Server{...}` banaya jisme chaar timeouts set hain: `ReadHeaderTimeout`, `ReadTimeout`, `WriteTimeout`, aur `IdleTimeout`.

### Production backend ko iski zaroorat kyun hai?
- **Health checks (`GET /healthz`)**: Production mein Kubernetes, Docker, ya AWS/GCP Load Balancers har kuch seconds mein `/healthz` hit karke check karte hain ki aapka server zinda hai aur traffic lene ko ready hai. Agar `/healthz` fail ho jaaye, toh load balancer us container par traffic bhejna band kar deta hai ya use restart karta hai.
- **Timeouts (`http.Server`)**: Go mein agar aap seedha `http.ListenAndServe(":8080", mux)` call kar dein, toh uske default server mein **koi bhi timeout nahi hota** (`0` = infinite wait). Agar koi slow client ya attacker (**Slowloris attack**) connection khol kar data bhejna rok de, toh woh goroutine aur socket hamesha ke liye latka rahega aur server memory/file descriptors khatam hokar crash ho jayega. Timeouts server ko slow ya dead connections se bachate hain.

---

## 2. Changed File Ka Full Code Aur Line-by-Line Explanation

Is step mein sirf ek file change hui hai: `cmd/api/main.go`.

### Step 1 se Kya Change Hua?
- Step 1 mein `cmd/api/main.go` sirf `"fmt"` import karke `"expense-api starting"` print karta tha.
- Step 2 mein humne `"fmt"` hatakar `"log"`, `"net/http"`, aur `"time"` import kiye, `main()` ke andar `ServeMux` + `http.Server` wiring add ki, aur ek naya function `healthzHandler` banaya.

### Full Code: `cmd/api/main.go`

```go
package main

import (
	"log"
	"net/http"
	"time"
)

func main() {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", healthzHandler)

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
  - **What it does:** Is file ko executable `main` package ka hissa batata hai (Step 1 se unchanged).
  - **Syntax:** `package <identifier>`.
  - **Why it is written that way:** Go mein runnable server binary hamesha `package main` se hi start hoti hai.
- **Line 2:** *(blank line)*
  - **What it does:** `package` aur `import` section ko alag karta hai.
  - **Syntax:** Empty line.
  - **Why it is written that way:** Standard Go formatting (`gofmt`) readability convention.
- **Line 3:** `import (`
  - **What it does:** Grouped import block shuru karta hai (Step 1 ke single `import "fmt"` ko replace kiya).
  - **Syntax:** `import (` ... `)` — jab 1 se zyada packages import karne hon toh parentheses use hote hain.
  - **Why it is written that way:** Multiple `import "..."` lines likhne se clean aur idiomatic dikhta hai.
- **Line 4:** `	"log"`
  - **What it does:** Standard library ka `log` package import karta hai (timestamps ke saath terminal/stderr logs aur fatal exit ke liye).
  - **Syntax:** Tab-indented string literal `"log"` inside `import (...)`.
  - **Why it is written that way:** Server startup message aur errors ko timestamp ke saath print karne ke liye (`log/slog` structured logging Step 6 mein aayega).
- **Line 5:** `	"net/http"`
  - **What it does:** Go ka core HTTP client aur server package import karta hai.
  - **Syntax:** Import path `"net/http"` (`net` parent ke andar `http` package).
  - **Why it is written that way:** `http.NewServeMux`, `http.Server`, `http.ResponseWriter`, `*http.Request`, aur `http.StatusOK` sab isi package mein hain.
- **Line 6:** `	"time"`
  - **What it does:** Time aur durations (`time.Second`, `time.Duration`) ka package import karta hai.
  - **Syntax:** Standard package string `"time"`.
  - **Why it is written that way:** `http.Server` ke timeout fields `time.Duration` type expect karte hain (`5 * time.Second`). Notice ki lines 4–6 alphabetically sorted hain (`log`, `net/http`, `time`), jo Go convention hai.
- **Line 7:** `)`
  - **What it does:** `import` block ko close karta hai.
  - **Syntax:** Closing parenthesis `)`.
  - **Why it is written that way:** Grouped import syntax complete karne ke liye.
- **Line 8:** *(blank line)*
  - **What it does:** Imports aur `main()` function ke beech visual gap deta hai.
  - **Syntax:** Empty line.
  - **Why it is written that way:** `gofmt` style ke according clean separation.
- **Line 9:** `func main() {`
  - **What it does:** Program ka entry point `main()` start karta hai.
  - **Syntax:** `func main() {` (Step 1 se unchanged signature, andar ka body change hua hai).
  - **Why it is written that way:** Yahan server initialize hoga aur HTTP requests listen karega.
- **Line 10:** `	mux := http.NewServeMux()`
  - **What it does:** Ek naya empty HTTP request multiplexer (router) banata hai aur uska pointer `*http.ServeMux` variable `mux` mein store karta hai.
  - **Syntax:** Short variable declaration `:=` (type inference) calling exported constructor `http.NewServeMux()`.
  - **Why it is written that way:** Global default `http.DefaultServeMux` use karne ke bajaye apna isolated `mux` banana production mein safe hota hai (koi third-party package chhupke routes register nahi kar sakta).
- **Line 11:** `	mux.HandleFunc("GET /healthz", healthzHandler)`
  - **What it does:** `mux` ko batata hai ki jab koi `GET /healthz` request aaye, toh `healthzHandler` function chalao.
  - **Syntax:** Method call `<mux>.HandleFunc("<METHOD> <path>", <handlerFunc>)`. Notice `healthzHandler` ke aage `()` nahi lagaye kyunki hum function ko call nahi kar rahe, uska reference pass kar rahe hain.
  - **Why it is written that way:** Go 1.22+ mein `ServeMux` pattern mein HTTP method (`GET `) likh sakte hain. Isse agar koi `POST /healthz` bheje toh Go khud `405 Method Not Allowed` + `Allow: GET, HEAD` header return kar deta hai!
- **Line 12:** *(blank line)*
  - **What it does:** Router setup aur Server setup ko visually separate karta hai.
  - **Syntax:** Empty line.
  - **Why it is written that way:** Logical code blocks alag dikhein.
- **Line 13:** `	srv := &http.Server{`
  - **What it does:** Heap/memory mein ek `http.Server` struct banata hai aur uska pointer (`*http.Server`) variable `srv` mein store karta hai.
  - **Syntax:** Pointer struct literal `&StructType{ Field: value, ... }`.
  - **Why it is written that way:** `ListenAndServe()` aur future mein `Shutdown()` pointer receiver `(*http.Server)` par kaam karte hain, isliye pointer `&http.Server{...}` banana standard pattern hai.
- **Line 14:** `		Addr:              ":8080",`
  - **What it does:** Server ko port `8080` par saare network interfaces par listen karne ke liye set karta hai.
  - **Syntax:** Struct field assignment `FieldName: stringValue,` (Go multi-line structs mein last item par bhi trailing comma zaroori hota hai).
  - **Why it is written that way:** `":8080"` ka matlab host empty (all interfaces `0.0.0.0` / `::`) aur port `8080` hai, jo local development aur containers ke liye standard port hai.
- **Line 15:** `		Handler:           mux,`
  - **What it does:** Hamare router `mux` ko server ka main request handler assign karta hai.
  - **Syntax:** `Handler` field type `http.Handler` interface hai; `*http.ServeMux` is interface ko implement karta hai (`ServeHTTP` method ke through).
  - **Why it is written that way:** Har incoming HTTP request pehle `srv` receive karega aur phir `mux` ko forward karega.
- **Line 16:** `		ReadHeaderTimeout: 5 * time.Second,`
  - **What it does:** Client se HTTP request ke headers padhne ke liye maximum 5 seconds ka timeout set karta hai.
  - **Syntax:** `time.Duration` multiplication (`5 * time.Second`).
  - **Why it is written that way:** Slowloris attacks ko rokta hai jahan attacker headers byte-by-byte bahut dheere bhejta hai. `go vet` / security scanners (`gosec`) bhi `ReadHeaderTimeout` set karne ki salah dete hain.
- **Line 17:** `		ReadTimeout:       10 * time.Second,`
  - **What it does:** Connection accept hone se lekar poori request (headers + body) padhne tak ka total max time 10 seconds set karta hai.
  - **Syntax:** `ReadTimeout: 10 * time.Second,`.
  - **Why it is written that way:** Agar koi bada ya atka hua request body bheje, toh server 10 seconds se zyada wait nahi karega.
- **Line 18:** `		WriteTimeout:      10 * time.Second,`
  - **What it does:** Request headers read hone ke end se lekar response likh kar bhejne tak ka max time 10 seconds set karta hai.
  - **Syntax:** `WriteTimeout: 10 * time.Second,`.
  - **Why it is written that way:** Agar client slow ho ya handler response bhejne mein atak jaaye, toh socket 10 seconds mein timeout ho jaayega.
- **Line 19:** `		IdleTimeout:       60 * time.Second,`
  - **What it does:** HTTP Keep-Alive connection par agli request ke intezaar ka max time 60 seconds set karta hai.
  - **Syntax:** `IdleTimeout: 60 * time.Second,`.
  - **Why it is written that way:** Keep-Alive connections reuse hone se latency ghat-ti hai, lekin agar client 60 seconds tak kuch na bheje toh idle socket close kar diya jaata hai taaki resources free rahein.
- **Line 20:** `	}`
  - **What it does:** `http.Server` struct literal ko close karta hai.
  - **Syntax:** Closing brace `}`.
  - **Why it is written that way:** Struct initialization complete karne ke liye.
- **Line 21:** *(blank line)*
  - **What it does:** Server config aur server start logic ko alag karta hai.
  - **Syntax:** Empty line.
  - **Why it is written that way:** Readability ke liye.
- **Line 22:** `	log.Printf("expense-api listening on %s", srv.Addr)`
  - **What it does:** Terminal par log print karta hai ki server `:8080` par start ho raha hai.
  - **Syntax:** `log.Printf(formatString, args...)` (`%s` string placeholder hai).
  - **Why it is written that way:** Kyunki `srv.ListenAndServe()` successful start hone par block karta hai (return nahi karta), isliye usse pehle log likhna zaroori hai taaki developer ko pata chale server chal gaya hai.
- **Line 23:** `	if err := srv.ListenAndServe(); err != nil {`
  - **What it does:** TCP port `:8080` par server listen start karta hai aur incoming requests serve karta hai; agar koi error aaye toh check karta hai.
  - **Syntax:** Go `if` with init statement (`if err := expr; cond {`). `err` variable sirf is `if` block ke andar scoped rehta hai.
  - **Why it is written that way:** `ListenAndServe()` hamesha non-nil `error` return karta hai jab server band hota hai (e.g. port already in use). Go mein errors ko silently ignore karna bug mana jaata hai.
- **Line 24:** `		log.Fatalf("server stopped: %v", err)`
  - **What it does:** Error log karta hai aur program ko non-zero exit code (`1`) ke saath turant band kar deta hai.
  - **Syntax:** `log.Fatalf(format, args...)` (`%v` kisi bhi value/error ka default format print karta hai; `Fatalf` = `Printf` + `os.Exit(1)`).
  - **Why it is written that way:** Agar port `:8080` bind nahi ho paaya, toh server bina kaam ke chalta nahi reh sakta; fail-fast hokar clear error dikhana best practice hai.
- **Lines 25–26:** `	}` aur `}`
  - **What it does:** Line 25 `if` block ko band karta hai, aur Line 26 `main()` function ko band karta hai.
  - **Syntax:** Closing braces `}`.
  - **Why it is written that way:** Block scopes properly close karne ke liye.
- **Line 27:** *(blank line)*
  - **What it does:** `main()` aur `healthzHandler()` ke beech spacing deta hai.
  - **Syntax:** Empty line.
  - **Why it is written that way:** Functions ke beech clean visual separation.
- **Line 28:** `func healthzHandler(w http.ResponseWriter, r *http.Request) {`
  - **What it does:** `/healthz` endpoint ka HTTP handler function define karta hai.
  - **Syntax:** `func name(w http.ResponseWriter, r *http.Request) {`. Notice `w` interface value hai (no `*`), jabki `r` pointer `*http.Request` hai.
  - **Why it is written that way:** `mux.HandleFunc` ko exact isi signature wala function chahiye hota hai (`http.HandlerFunc`). `w` se response likhte hain aur `r` mein incoming request details hoti hain.
- **Line 29:** `	w.Header().Set("Content-Type", "application/json")`
  - **What it does:** Response ka HTTP header `Content-Type` set karta hai taaki client ko pata chale body JSON format mein hai.
  - **Syntax:** `w.Header()` ek `http.Header` map return karta hai; `.Set(key, value)` us header ko set/overwrite karta hai.
  - **Why it is written that way:** **Order matter karta hai!** Headers hamesha `w.WriteHeader(...)` aur `w.Write(...)` se PEHLE set karne hote hain, warna Go headers bhej chuka hoga aur baad ke `.Set()` calls ignore ho jayenge.
- **Line 30:** `	w.WriteHeader(http.StatusOK)`
  - **What it does:** HTTP response status code `200` (`OK`) bhejta hai.
  - **Syntax:** `w.WriteHeader(statusCode int)` — `http.StatusOK` Go constant hai jiski value `200` hai.
  - **Why it is written that way:** Magic number `200` likhne ke bajaye `http.StatusOK` padhne mein zyada clear aur bug-free hota hai, aur status code explicit rehta hai.
- **Line 31:** `	if _, err := w.Write([]byte(`{"status":"ok"}` + "\n")); err != nil {`
  - **What it does:** Response body mein `{"status":"ok"}` aur ek newline write karta hai, aur check karta hai ki write fail toh nahi hua.
  - **Syntax:** `w.Write(p []byte) (int, error)`. Humne blank identifier `_` se written bytes count ignore kiya aur `err` check kiya. Raw string `` `{"status":"ok"}` `` ko `"\n"` ke saath concatenate karke `[]byte(...)` mein convert kiya.
  - **Why it is written that way:** Raw backticks `` `...` `` mein JSON quotes `"` ko backslash se escape nahi karna padta (`\"` ki zaroorat nahi), aur `\n` lagane se `curl` output terminal mein clean nayi line par khatam hota hai.
- **Line 32:** `		log.Printf("healthz write error: %v", err)`
  - **What it does:** Agar response write karte waqt error aaye (jaise client ne beech mein connection kaat diya), toh error log karta hai.
  - **Syntax:** `log.Printf("...", err)`.
  - **Why it is written that way:** `w.WriteHeader(200)` pehle hi bheja ja chuka hai, isliye ab client ko HTTP 500 error nahi bhej sakte — sirf server logs mein record karna hi sahi tareeqa hai.
- **Lines 33–34:** `	}` aur `}`
  - **What it does:** Line 33 `if` block ko band karta hai, aur Line 34 `healthzHandler` function ko band karta hai.
  - **Syntax:** Closing braces `}`.
  - **Why it is written that way:** Function scope complete karne ke liye.

---

## 3. Naye Go Concepts (Chhote Separate Examples Ke Saath)

### Concept 1: `http.ServeMux` aur Go 1.22+ Method Routing
`http.ServeMux` incoming URL path aur HTTP method ko match karke sahi handler chalata hai. Go 1.22+ mein aap pattern mein seedha method likh sakte hain (`"GET /ping"`).
```go
package main

import (
	"fmt"
	"net/http"
)

func main() {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /ping", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintln(w, "pong")
	})
}
```

### Concept 2: `http.ResponseWriter` Call Order (`Header` -> `WriteHeader` -> `Write`)
HTTP response ek stream ki tarah bheja jaata hai: pehle headers, phir status code, aur aakhir mein body.
```go
func okHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/plain") // 1. Pehle headers
	w.WriteHeader(http.StatusCreated)            // 2. Phir status (201)
	_, _ = w.Write([]byte("created\n"))          // 3. Aakhir mein body
}
```

### Concept 3: `http.Server` aur `time.Duration` Timeouts
`time.Duration` nanosecond-based integer type hai. `5 * time.Second` ka matlab 5 seconds ka duration value banana hai.
```go
package main

import (
	"net/http"
	"time"
)

func newServer(h http.Handler) *http.Server {
	return &http.Server{
		Addr:              ":8080",
		Handler:           h,
		ReadHeaderTimeout: 5 * time.Second,
	}
}
```

### Concept 4: Raw String Literals (Backticks `` `...` ``) aur `[]byte`
Backticks ke andar likhi string raw hoti hai — usme `"` escape nahi karna padta, isliye chhote JSON literals likhne ke liye bahut clean hai. `w.Write` ko `[]byte` chahiye hota hai, isliye `[]byte(str)` type conversion karte hain.
```go
jsonBytes := []byte(`{"ok":true}` + "\n")
```

### Concept 5: Passing Function Values Without `()`
Go mein functions first-class values hote hain. `mux.HandleFunc("GET /healthz", healthzHandler)` mein hum `healthzHandler` ko call nahi kar rahe (no `()`), balki uska reference `mux` ko de rahe hain taaki `mux` har request par use call kar sake.
```go
func greet(name string) { println("Hi", name) }

fn := greet // Function value store kiya
fn("Go")    // Ab call kiya
```

---

## 4. Request Flow (Files Ke Beech Data Kaise Move Hota Hai)

Abhi poora HTTP server `cmd/api/main.go` ke andar wired hai:

```text
Client (curl http://localhost:8080/healthz)
   │
   ▼
1. srv (*http.Server on :8080) TCP connection accept karta hai
   - ReadHeaderTimeout (5s) aur ReadTimeout (10s) start hote hain
   │
   ▼
2. srv request ko srv.Handler (mux) ke paas bhejta hai
   │
   ▼
3. mux ("GET /healthz") check karta hai:
   - Agar GET /healthz hai -> healthzHandler(w, r) call hota hai
   - Agar POST /healthz hai -> Go automatically 405 Method Not Allowed deta hai
   - Agar /unknown hai -> Go automatically 404 page not found deta hai
   │
   ▼
4. healthzHandler(w, r):
   - w.Header().Set("Content-Type", "application/json")
   - w.WriteHeader(200)
   - w.Write([]byte(`{"status":"ok"}` + "\n"))   [WriteTimeout 10s applies]
   │
   ▼
5. Response client ko milta hai; IdleTimeout (60s) ke liye keep-alive socket khula rehta hai
```

---

## 5. Common Mistakes Aur Agar Important Line Hata Dein Toh Kya Tootega?

### Common Beginner Mistakes
1. **`w.Header().Set(...)` ko `w.WriteHeader(...)` ke BAAD likhna:**
   ```go
   w.WriteHeader(http.StatusOK)
   w.Header().Set("Content-Type", "application/json") // BUG: Too late, ignored!
   ```
   `WriteHeader` call hote hi headers lock ho jaate hain aur bhej diye jaate hain.
2. **`http.ListenAndServe(":8080", mux)` use kar lena:**
   Isse server toh chalta hai, par usme `ReadHeaderTimeout`, `ReadTimeout`, `WriteTimeout`, `IdleTimeout` **zero** hote hain — production mein dangerous hai.
3. **`mux.HandleFunc("get /healthz", ...)` lowercase method likhna:**
   HTTP methods uppercase hote hain (`GET`, `POST`). Lowercase `"get"` par normal `GET` request match nahi hogi!
4. **`Addr: "8080"` bina colon `:` likhna:**
   `":8080"` likhna zaroori hai; sirf `"8080"` invalid address error dega (`address 8080: missing port in address`).

### Agar Important Line Hata Dein Toh Kya Tootega?
- **`Handler: mux` hata dein (`cmd/api/main.go` line 15):**
  `Handler` nil reh jayega, toh server `http.DefaultServeMux` use karega jahan `/healthz` registered hi nahi hai — har request par **`404 page not found`** milega!
- **Lines 16–19 (`ReadHeaderTimeout`, `ReadTimeout`, `WriteTimeout`, `IdleTimeout`) hata dein:**
  Code compile hoga aur locally chalega bhi, par slow/stalled clients connections ko hamesha ke liye open rakh sakenge (Slowloris & resource exhaustion risk).
- **Line 29 (`w.Header().Set("Content-Type", "application/json")`) hata dein:**
  `w.Write` body dekh kar `http.DetectContentType` se guess karega aur header **`text/plain; charset=utf-8`** bhej dega, `application/json` nahi!
- **Line 11 (`mux.HandleFunc("GET /healthz", healthzHandler)`) hata dein:**
  Server listen karega par `/healthz` par **`404 page not found`** return karega.

---

## 6. Is Step Ko Test Karne Ke Commands Aur Expected Output

1. **Formatting aur static checks + tests:**
   ```bash
   gofmt -l .
   go vet ./...
   go test ./...
   ```
   **Expected output:**
   - `gofmt -l .`: *(kuch print nahi hoga, exit code 0)*
   - `go vet ./...`: *(kuch print nahi hoga, exit code 0)*
   - `go test ./...`:
     ```text
     ?   	github.com/Abhishekkumar122003/expense-api/cmd/api	[no test files]
     ```

2. **Server start karein (Terminal 1):**
   ```bash
   go run ./cmd/api
   ```
   **Expected output:**
   ```text
   2026/12/24 01:15:41 expense-api listening on :8080
   ```
   *(Timestamp aapke system time ke hisaab se hoga; server Ctrl+C dabane tak chalta rahega.)*

3. **Health endpoint test karein (Terminal 2):**
   ```bash
   curl -i http://localhost:8080/healthz
   ```
   **Expected output:**
   ```http
   HTTP/1.1 200 OK
   Content-Type: application/json
   Date: Wed, 23 Dec 2026 19:45:41 GMT
   Content-Length: 16

   {"status":"ok"}
   ```

4. **Galat HTTP method test karein (Terminal 2):**
   ```bash
   curl -i -X POST http://localhost:8080/healthz
   ```
   **Expected output:**
   ```http
   HTTP/1.1 405 Method Not Allowed
   Allow: GET, HEAD
   Content-Type: text/plain; charset=utf-8
   X-Content-Type-Options: nosniff
   Date: Wed, 23 Dec 2026 19:45:41 GMT
   Content-Length: 19

   Method Not Allowed
   ```

---

## 7. Teen Practice Questions (Answers Neeche Hain)

1. **Question 1:** Agar aap `healthzHandler` mein `w.WriteHeader(http.StatusOK)` ko line 29 par aur `w.Header().Set("Content-Type", "application/json")` ko line 30 par likh dein, toh response mein `Content-Type` header kya aayega aur kyun?
2. **Question 2:** `ReadHeaderTimeout` aur `ReadTimeout` ke beech kya farq hai? Dono kyun set karte hain?
3. **Question 3:** Humne route `"GET /healthz"` register kiya hai, `"HEAD /healthz"` nahi. Phir bhi `POST /healthz` karne par Go `Allow: GET, HEAD` kyun dikhata hai?

---

### Answers

1. **Answer 1:** `Content-Type` header `application/json` nahi aayega (Go body sniff karke `text/plain; charset=utf-8` bhej dega). Kyunki `w.WriteHeader(...)` call hote hi HTTP status aur headers wire par bhej diye jaate hain, isliye uske baad `w.Header().Set(...)` ka koi asar nahi hota.
2. **Answer 2:** `ReadHeaderTimeout` sirf HTTP request headers read karne ka max time limit karta hai (Slowloris attack se bachne ke liye), jabki `ReadTimeout` poori request (headers + body dono) read karne ka total max time limit karta hai.
3. **Answer 3:** Go 1.22+ ke `http.ServeMux` mein jab aap `"GET /path"` register karte hain, toh Go automatically us route ke liye `"HEAD"` requests bhi handle karta hai (RFC HTTP semantics ke hisaab se `HEAD` wahi headers deta hai jo `GET` deta hai, bina body ke).
