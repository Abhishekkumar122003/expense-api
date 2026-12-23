# Step 1: Project Setup (Go Module, Folder Layout, Minimal `main.go`, `.gitignore`, `README.md`)

## 1. Humne Kya Banaya Aur Production Backend Ko Iski Zaroorat Kyun Hai?

Is step mein humne `expense-api` project ki neev (foundation) rakhi hai:

1. **`go.mod` (`go mod init`)**: Hamare project ko ek official Go module banaya (`github.com/Abhishekkumar122003/expense-api`).
2. **Standard Go Folder Layout**:
   - `cmd/api/`: Executable server binary ka entry point (`main.go`).
   - `internal/expense/`: Expense business logic (model, store, handlers) — future steps ke liye.
   - `internal/httpx/`: Shared HTTP helpers (JSON encode/decode, error format, middleware) — future steps ke liye.
   - `docs/`: Step-by-step learning notes.
3. **`cmd/api/main.go`**: Sabse chhota, compile aur run hone wala Go program.
4. **`.gitignore`**: Git ko bataya ki compiled binaries, test artifacts aur local secret/OS files track na kare.
5. **`README.md`**: Project ka intro, tech stack, folder structure aur basic commands.

### Production backend ko iski zaroorat kyun hai?
- **Clean boundaries (`cmd/` vs `internal/`)**: Production apps mein ek hi repo mein multiple binaries ho sakti hain (jaise `cmd/api`, `cmd/worker`, `cmd/migrate`), aur core code `internal/` mein rehta hai. Go compiler khud guarantee deta hai ki `internal/` ke packages koi bahari project import na kar sake — isse accidental coupling nahi hoti.
- **Reproducible builds (`go.mod`)**: Har developer aur CI/CD pipeline ko pata hota hai ki module ka naam kya hai aur minimum/target Go toolchain version kya hai.
- **Clean Git history (`.gitignore`)**: Agar galti se 20 MB ka compiled binary ya `.env` secrets commit ho jayein, toh repo heavy aur unsafe ho jaata hai.
- **Team onboarding (`README.md`)**: Naya engineer repo clone karke 30 seconds mein samajh sakta hai ki project kya karta hai aur ise kaise run/test karna hai.

---

## 2. Har File Ka Full Code Aur Line-by-Line Explanation

### File 1: `go.mod`

```go
module github.com/Abhishekkumar122003/expense-api

go 1.26.10
```

#### Line-by-line Explanation (`go.mod`)

- **Line 1:** `module github.com/Abhishekkumar122003/expense-api`
  - **What it does:** Is project ke Go module ka root import path set karta hai.
  - **Syntax:** `module <module-path>` (yeh Go module directive hai, regular `.go` code nahi).
  - **Why it is written that way:** Jab hum `internal/expense` ya `internal/httpx` packages ko `cmd/api/main.go` mein import karenge, toh full path `github.com/Abhishekkumar122003/expense-api/internal/expense` hoga. GitHub URL-style path Go ecosystem ka standard hai taaki module path globally unique rahe.
- **Line 2:** *(blank line)*
  - **What it does:** `module` directive aur `go` version directive ke beech visual separation deta hai.
  - **Syntax:** Empty line (whitespace).
  - **Why it is written that way:** `go mod init` automatically directives ko readable rakhne ke liye blank line daalta hai.
- **Line 3:** `go 1.26.10`
  - **What it does:** Batata hai ki yeh module Go `1.26.10` language/toolchain semantics ke saath initialized aur compatible hai.
  - **Syntax:** `go <major>.<minor>[.<patch>]` directive.
  - **Why it is written that way:** `go mod init` command system mein installed Go version (`1.26.10`) automatically `go.mod` mein likh deta hai, jisse Go compiler ko pata rehta hai ki kaunse language features (jaise Go 1.22+ HTTP method routing) allowed hain.

---

### File 2: `cmd/api/main.go`

```go
package main

import "fmt"

func main() {
	fmt.Println("expense-api starting")
}
```

#### Line-by-line Explanation (`cmd/api/main.go`)

- **Line 1:** `package main`
  - **What it does:** Compiler ko batata hai ki yeh file ek executable program ka hissa hai, library ka nahi.
  - **Syntax:** `package <identifier>` — har Go source file ki pehli non-comment line `package` declaration hoti hai.
  - **Why it is written that way:** Go mein sirf `package main` se hi runnable binary banti hai. Agar package ka naam `api` hota, toh `go run` ya `go build` se executable program nahi banta.
- **Line 2:** *(blank line)*
  - **What it does:** `package` declaration aur `import` statement ko alag karta hai.
  - **Syntax:** Empty line (Go syntax mein optional, `gofmt` style ke liye helpful).
  - **Why it is written that way:** Har Go codebase mein package, imports, aur code blocks ke beech ek blank line rakhna clean readability standard hai.
- **Line 3:** `import "fmt"`
  - **What it does:** Go standard library ka `fmt` (formatting aur printing) package load karta hai.
  - **Syntax:** `import "<package-path>"` — single package import ke liye parentheses zaroori nahi hote.
  - **Why it is written that way:** Humein abhi sirf ek standard package (`fmt`) chahiye taaki verify kar sakein ki program compile aur run hota hai. Step 2 mein jab multiple packages honge, tab hum grouped `import (...)` use karenge.
- **Line 4:** *(blank line)*
  - **What it does:** Imports aur function definitions ke beech space deta hai.
  - **Syntax:** Empty line.
  - **Why it is written that way:** Visual separation ke liye; Go mein standard formatting convention hai.
- **Line 5:** `func main() {`
  - **What it does:** Executable program ka entry-point function `main` declare aur start karta hai.
  - **Syntax:** `func <name>(<params>) {` — `main` na koi arguments leta hai aur na kuch return karta hai. Opening brace `{` usi line par hona zaroori hai (next line par error aata hai kyunki Go automatic semicolon insertion karta hai).
  - **Why it is written that way:** `package main` ke andar Go runtime hamesha `func main()` ko sabse pehle call karta hai jab program start hota hai.
- **Line 6:** `	fmt.Println("expense-api starting")`
  - **What it does:** Standard output (terminal) par `"expense-api starting"` aur uske baad ek newline print karta hai.
  - **Syntax:** Tab-indented statement: `<package>.<ExportedFunction>(<string-literal>)`. Notice `Println` capital `P` se shuru hota hai kyunki Go mein sirf capital letter se shuru hone wale identifiers exported (public) hote hain.
  - **Why it is written that way:** Step 1 mein hum minimal compilable proof chahte hain bina HTTP server ya logger add kiye (HTTP server Step 2 mein aur `log/slog` Step 6 mein aayega).
- **Line 7:** `}`
  - **What it does:** `main()` function ke scope aur execution block ko band karta hai.
  - **Syntax:** Closing brace `}`.
  - **Why it is written that way:** `main()` khatam hone par program cleanly exit code `0` ke saath terminate ho jaata hai.

---

### File 3: `.gitignore`

```gitignore
# Compiled binaries
/bin/
/api
/expense-api
*.exe

# Test and coverage files
*.test
*.out

# Local environment and OS files
.env
.DS_Store
```

#### Line-by-line Explanation (`.gitignore`)

- **Line 1:** `# Compiled binaries`
  - **What it does:** Human reader ke liye comment hai; Git is line ko ignore karta hai.
  - **Syntax:** `.gitignore` mein `#` se shuru hone wali line comment hoti hai.
  - **Why it is written that way:** Related ignore rules ko group karne se `.gitignore` maintain karna aasaan rehta hai.
- **Line 2:** `/bin/`
  - **What it does:** Repo root mein agar `bin/` folder bane (jahan built binaries rakhi jaati hain), toh uske poore content ko Git se ignore karta hai.
  - **Syntax:** Leading `/` ka matlab repo root se match karo; trailing `/` ka matlab directory match karo.
  - **Why it is written that way:** Leading `/` lagane se sirf root ka `/bin/` ignore hota hai, galti se kisi deep subfolder ka `bin` file ignore nahi hota.
- **Line 3:** `/api`
  - **What it does:** Repo root par banne wale `api` binary file ko ignore karta hai.
  - **Syntax:** Exact root-anchored filename pattern `/api`.
  - **Why it is written that way:** Jab aap root folder se `go build ./cmd/api` chalate ho, toh Go default binary ka naam folder ke naam (`api`) par rakhta hai. Isliye `./api` ko ignore karna zaroori hai.
- **Line 4:** `/expense-api`
  - **What it does:** Repo root par custom naam se banne wali binary (`go build -o expense-api ./cmd/api`) ko ignore karta hai.
  - **Syntax:** Root-anchored filename pattern `/expense-api`.
  - **Why it is written that way:** Project ke naam se local binary build karna common hai; Git mein binary track nahi honi chahiye.
- **Line 5:** `*.exe`
  - **What it does:** Kisi bhi folder mein `.exe` extension wali Windows binaries ko ignore karta hai.
  - **Syntax:** Wildcard `*` kisi bhi character sequence ko match karta hai.
  - **Why it is written that way:** Cross-compilation (`GOOS=windows go build ...`) ya Windows contributors ke binaries repo mein na aayein.
- **Line 6:** *(blank line)*
  - **What it does:** Sections ke beech visual gap deta hai; Git blank lines ignore karta hai.
  - **Syntax:** Empty line.
  - **Why it is written that way:** Readability ke liye.
- **Line 7:** `# Test and coverage files`
  - **What it does:** Next section ke liye comment header.
  - **Syntax:** `# <comment>`.
  - **Why it is written that way:** Test artifacts ko build binaries se alag dikhane ke liye.
- **Line 8:** `*.test`
  - **What it does:** `go test -c` se banne wale compiled test binaries (`*.test`) ko ignore karta hai.
  - **Syntax:** Wildcard extension pattern `*.test`.
  - **Why it is written that way:** Debug ya benchmark ke liye test binary generate karte waqt woh untracked na dikhe.
- **Line 9:** `*.out`
  - **What it does:** Coverage profiles jaise `coverage.out` ko ignore karta hai.
  - **Syntax:** Wildcard extension pattern `*.out`.
  - **Why it is written that way:** `go test -coverprofile=coverage.out ./...` chalane par output file generate hoti hai jo local artifact hai, source code nahi.
- **Line 10:** *(blank line)*
  - **What it does:** Sections ke beech visual separation.
  - **Syntax:** Empty line.
  - **Why it is written that way:** Clean formatting ke liye.
- **Line 11:** `# Local environment and OS files`
  - **What it does:** Environment aur OS-specific files ke section ka comment.
  - **Syntax:** `# <comment>`.
  - **Why it is written that way:** Clear grouping ke liye.
- **Line 12:** `.env`
  - **What it does:** Local environment variables file `.env` ko ignore karta hai.
  - **Syntax:** Exact filename match `.env` (har directory mein apply hota hai).
  - **Why it is written that way:** `.env` files mein local ports, API keys ya secrets hote hain jo kabhi Git mein commit nahi karne chahiye.
- **Line 13:** `.DS_Store`
  - **What it does:** macOS Finder dwara banayi jaane wali metadata file `.DS_Store` ko ignore karta hai.
  - **Syntax:** Exact filename match `.DS_Store`.
  - **Why it is written that way:** Agar project macOS par open ho toh OS ki hidden metadata files PRs ya commits ko ganda na karein.

---

### File 4: `README.md`

````markdown
# expense-api

A production-style REST API built in Go using only the standard library, designed step-by-step for learning backend development.

## Tech Stack

- **Language:** Go 1.22+ (standard library only: `net/http`, `log/slog`, `sync`, `net/http/httptest`)
- **Storage:** In-memory (no external database)
- **Module:** `github.com/Abhishekkumar122003/expense-api`

## Project Layout

```text
cmd/api/main.go        Server entrypoint and wiring
internal/expense/      Expense model, store, and HTTP handlers
internal/httpx/        JSON helpers, error format, and middleware
docs/                  Step-by-step Hinglish learning notes
```

## Getting Started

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
````

#### Line-by-line Explanation (`README.md`)

- **Line 1:** `# expense-api`
  - **What it does:** Document ka main H1 heading (project ka naam) dikhata hai.
  - **Syntax:** Markdown H1 (`# <title>`).
  - **Why it is written that way:** GitHub/GitLab repo kholte hi top par project title clearly dikhe.
- **Line 2:** *(blank line)*
  - **What it does:** Heading aur paragraph ke beech space deta hai.
  - **Syntax:** Empty line.
  - **Why it is written that way:** Markdown formatting best practice.
- **Line 3:** `A production-style REST API built in Go using only the standard library, designed step-by-step for learning backend development.`
  - **What it does:** Ek line mein project ka goal aur scope explain karta hai.
  - **Syntax:** Plain Markdown paragraph text.
  - **Why it is written that way:** Reader ko turant samajh aata hai ki yeh pure Go standard library backend learning project hai.
- **Line 4:** *(blank line)*
  - **What it does:** Intro paragraph ko next section se alag karta hai.
  - **Syntax:** Empty line.
  - **Why it is written that way:** Markdown section separation.
- **Line 5:** `## Tech Stack`
  - **What it does:** Tech stack section ka H2 heading banata hai.
  - **Syntax:** Markdown H2 (`## <heading>`).
  - **Why it is written that way:** Scannable structure dene ke liye.
- **Line 6:** *(blank line)*
  - **What it does:** Heading aur bullet list ke beech space deta hai.
  - **Syntax:** Empty line.
  - **Why it is written that way:** Consistent Markdown parsing across renderers.
- **Line 7:** ``- **Language:** Go 1.22+ (standard library only: `net/http`, `log/slog`, `sync`, `net/http/httptest`)``
  - **What it does:** Batata hai ki Go 1.22+ aur sirf standard library packages use honge.
  - **Syntax:** Bullet item (`-`), bold (`**...**`), aur inline code (`` `...` ``).
  - **Why it is written that way:** Clarify karta hai ki koi third-party framework (Gin, Echo, Fiber) use nahi ho raha.
- **Line 8:** `- **Storage:** In-memory (no external database)`
  - **What it does:** Storage strategy (in-memory, no DB) document karta hai.
  - **Syntax:** Bullet item with bold label.
  - **Why it is written that way:** Setup karte waqt kisi ko Postgres/MySQL install karne ki zaroorat nahi hai.
- **Line 9:** ``- **Module:** `github.com/Abhishekkumar122003/expense-api` ``
  - **What it does:** Project ka exact Go module path mention karta hai.
  - **Syntax:** Bullet item with inline code.
  - **Why it is written that way:** `go.mod` ke saath exact consistency dikhane ke liye.
- **Line 10:** *(blank line)*
  - **What it does:** List aur next heading ko separate karta hai.
  - **Syntax:** Empty line.
  - **Why it is written that way:** Clean Markdown spacing.
- **Line 11:** `## Project Layout`
  - **What it does:** Directory structure section shuru karta hai.
  - **Syntax:** Markdown H2.
  - **Why it is written that way:** Contributors ko har folder ka role batane ke liye.
- **Line 12:** *(blank line)*
  - **What it does:** Heading aur code block ke beech gap deta hai.
  - **Syntax:** Empty line.
  - **Why it is written that way:** Clean rendering.
- **Line 13:** ```` ```text ````
  - **What it does:** Plain-text fenced code block start karta hai.
  - **Syntax:** Triple backticks with `text` language hint.
  - **Why it is written that way:** Fixed-width font mein directory columns aligned dikhne ke liye.
- **Line 14:** `cmd/api/main.go        Server entrypoint and wiring`
  - **What it does:** `cmd/api/main.go` ka role explain karta hai.
  - **Syntax:** Plain text inside code fence.
  - **Why it is written that way:** Batata hai ki executable startup code `cmd/api` mein hai.
- **Line 15:** `internal/expense/      Expense model, store, and HTTP handlers`
  - **What it does:** `internal/expense/` directory ka purpose batata hai.
  - **Syntax:** Plain text inside code fence.
  - **Why it is written that way:** Domain logic kahan rahega yeh pehle se clear ho.
- **Line 16:** `internal/httpx/        JSON helpers, error format, and middleware`
  - **What it does:** `internal/httpx/` directory ka purpose batata hai.
  - **Syntax:** Plain text inside code fence.
  - **Why it is written that way:** HTTP infrastructure helpers aur business domain alag dikhe.
- **Line 17:** `docs/                  Step-by-step Hinglish learning notes`
  - **What it does:** `docs/` directory ka role batata hai.
  - **Syntax:** Plain text inside code fence.
  - **Why it is written that way:** Learning notes ki location highlight karne ke liye.
- **Line 18:** ```` ``` ````
  - **What it does:** Fenced code block close karta hai.
  - **Syntax:** Triple backticks.
  - **Why it is written that way:** `text` block end karne ke liye.
- **Line 19:** *(blank line)*
  - **What it does:** Code block aur next section ke beech spacing.
  - **Syntax:** Empty line.
  - **Why it is written that way:** Readability ke liye.
- **Line 20:** `## Getting Started`
  - **What it does:** App run aur verify karne wala section shuru karta hai.
  - **Syntax:** Markdown H2.
  - **Why it is written that way:** Practical commands ek jagah mil sakein.
- **Line 21:** *(blank line)*
  - **What it does:** Heading aur text ke beech gap.
  - **Syntax:** Empty line.
  - **Why it is written that way:** Standard Markdown formatting.
- **Line 22:** `Run the application:`
  - **What it does:** Next command block ko introduce karta hai.
  - **Syntax:** Plain text line.
  - **Why it is written that way:** Reader ko batata hai ki neeche wala command app chalane ke liye hai.
- **Line 23:** *(blank line)*
  - **What it does:** Text aur bash code block ke beech spacing.
  - **Syntax:** Empty line.
  - **Why it is written that way:** Clean Markdown layout.
- **Line 24:** ```` ```bash ````
  - **What it does:** Shell/bash syntax-highlighted code block start karta hai.
  - **Syntax:** Triple backticks with `bash` language tag.
  - **Why it is written that way:** Terminal commands clearly highlight hon aur copy-paste easy ho.
- **Line 25:** `go run ./cmd/api`
  - **What it does:** App ko compile aur run karne ka command dikhata hai.
  - **Syntax:** Go CLI invocation targeting local package path `./cmd/api`.
  - **Why it is written that way:** `./` prefix Go ko batata hai ki yeh local filesystem path hai, remote URL nahi.
- **Line 26:** ```` ``` ````
  - **What it does:** Bash code block close karta hai.
  - **Syntax:** Triple backticks.
  - **Why it is written that way:** Code fence end karne ke liye.
- **Line 27:** *(blank line)*
  - **What it does:** Pehle command block aur doosre text ke beech spacing.
  - **Syntax:** Empty line.
  - **Why it is written that way:** Visual clarity.
- **Line 28:** `Check formatting, static analysis, and tests:`
  - **What it does:** Verification commands block ko introduce karta hai.
  - **Syntax:** Plain text line.
  - **Why it is written that way:** Batata hai ki neeche teen quality checks hain.
- **Line 29:** *(blank line)*
  - **What it does:** Text aur code block ke beech spacing.
  - **Syntax:** Empty line.
  - **Why it is written that way:** Clean Markdown layout.
- **Line 30:** ```` ```bash ````
  - **What it does:** Verification commands ke liye bash code block start karta hai.
  - **Syntax:** Triple backticks with `bash`.
  - **Why it is written that way:** Syntax highlighting aur copy button ke liye.
- **Line 31:** `gofmt -l .`
  - **What it does:** Check karta hai ki koi `.go` file unformatted toh nahi hai.
  - **Syntax:** `gofmt -l <path>` (`-l` = list files whose formatting differs).
  - **Why it is written that way:** Go code ki consistent formatting verify karne ke liye.
- **Line 32:** `go vet ./...`
  - **What it does:** Module ke saare packages par static bug checks chalata hai.
  - **Syntax:** `go vet ./...` (`...` wildcard saare subpackages cover karta hai).
  - **Why it is written that way:** Common subtle mistakes (jaise wrong `Printf` format verbs) compile ke baad bhi pakad lene ke liye.
- **Line 33:** `go test ./...`
  - **What it does:** Module ke saare packages ke unit tests chalata hai.
  - **Syntax:** `go test ./...`.
  - **Why it is written that way:** Regression-free backend workflow maintain karne ke liye.
- **Line 34:** ```` ``` ````
  - **What it does:** Bash code block close karta hai.
  - **Syntax:** Triple backticks.
  - **Why it is written that way:** Code fence end karne ke liye.
- **Line 35:** *(blank line)*
  - **What it does:** Code block aur last section ke beech gap.
  - **Syntax:** Empty line.
  - **Why it is written that way:** Readability ke liye.
- **Line 36:** `## Learning Notes`
  - **What it does:** Documentation section ka heading dikhata hai.
  - **Syntax:** Markdown H2.
  - **Why it is written that way:** Learning notes ka direct pointer dene ke liye.
- **Line 37:** *(blank line)*
  - **What it does:** Heading aur paragraph ke beech space.
  - **Syntax:** Empty line.
  - **Why it is written that way:** Clean formatting.
- **Line 38:** ``Step-by-step documentation lives in [`docs/`](docs/).``
  - **What it does:** `docs/` folder ka clickable Markdown link deta hai.
  - **Syntax:** Markdown link `[label](relative-path)` with inline code inside label.
  - **Why it is written that way:** Repo browse karne wala seedha `docs/` folder khol sake.

---

## 3. Naye Go Concepts (Chhote Separate Examples Ke Saath)

### Concept 1: Go Module (`go.mod`)
Go module ek project root hai jo batata hai ki aapke local packages ka import path kis prefix se shuru hoga aur kaunse Go version aur dependencies use ho rahi hain.
```go
// go.mod file ke andar:
module example.com/hello

go 1.22
```
Ab agar aap `internal/greet` folder banate ho, toh uska import path ban jaata hai `"example.com/hello/internal/greet"`.

### Concept 2: `cmd/` aur `internal/` Convention
Go compiler mein `internal` directory name special hota hai: `internal/` ke andar ke packages sirf uske parent directory tree ke andar wale code hi import kar sakte hain, koi external repo nahi. `cmd/<app-name>/main.go` mein sirf wiring aur startup code rehta hai.
```text
my-app/
├── go.mod                  # module example.com/myapp
├── cmd/api/main.go         # CAN import example.com/myapp/internal/auth
└── internal/auth/auth.go   # External repos CANNOT import this package
```

### Concept 3: `package main` aur `func main()`
Go mein do tarah ke packages hote hain: library packages (jaise `fmt`, `expense`) aur executable package (`main`). Jab bhi executable banana ho, package ka naam `main` aur uske andar ek `func main()` hona mandatory hai.
```go
package main

func main() {
	// Program execution yahin se start hota hai
}
```

### Concept 4: `import` Statement aur Exported Identifiers
Doosre packages ka code use karne ke liye `import` likhte hain. Go mein visibility rule bahut simple hai: jo naam **Capital letter** se start hota hai (jaise `fmt.Println`) woh exported/public hai; jo **small letter** se start hota hai woh package-private hai.
```go
package main

import "fmt"

func main() {
	fmt.Println("Capital P = Exported from fmt package")
}
```

### Concept 5: Go Tooling (`gofmt`, `go vet`, `go test`)
Go mein formatter (`gofmt`), static analyzer (`go vet`), aur test runner (`go test`) language toolchain ke saath built-in aate hain — alag ESLint/Prettier setup ki zaroorat nahi padti.
```go
package main

import "fmt"

func main() {
	name := "Go"
	// Galat format verb (%d integer ke liye hota hai, string ke liye nahi)
	// go vet is bug ko pakad lega:
	fmt.Printf("Hello %d\n", name)
}
```

---

## 4. Execution / Request Flow (Files Ke Beech Data Kaise Move Hota Hai)

Step 1 mein abhi HTTP server ya endpoints nahi hain (woh Step 2 se aayenge), isliye abhi hum **startup execution flow** dekhte hain jab aap terminal mein `go run ./cmd/api` chalate ho:

```text
Terminal: go run ./cmd/api
   │
   ▼
1. Go CLI current folder mein go.mod dhundhta hai
   (module: github.com/Abhishekkumar122003/expense-api)
   │
   ▼
2. ./cmd/api folder mein package main ko compile karta hai
   │
   ▼
3. cmd/api/main.go ke import "fmt" ko standard library se link karta hai
   │
   ▼
4. Go runtime func main() ko call karta hai
   │
   ▼
5. fmt.Println("expense-api starting") stdout par line likhta hai
   │
   ▼
6. main() return hota hai -> process exit code 0 ke saath band hota hai
```

Aage ke steps mein (Step 2 se Step 7), request flow aise build hoga:
`Client HTTP Request` -> `cmd/api/main.go` (server + router) -> `internal/httpx` (middlewares + JSON helpers) -> `internal/expense` (handlers + store).

---

## 5. Common Mistakes Aur Agar Important Line Hata Dein Toh Kya Tootega?

### Common Beginner Mistakes
1. **`go mod init` kiye bina code likhna:** Bina `go.mod` ke `go test ./...` ya local `internal/...` imports sahi se resolve nahi hote (`go: go.mod file not found in current directory or any parent directory`).
2. **`cmd/api/main.go` mein `package api` likh dena:** Folder ka naam `api` hai, toh kuch log `package api` likh dete hain. Usse executable run nahi hota (`package command-line-arguments is not a main package`).
3. **Unused import chhod dena:** Go mein agar aapne `import "os"` likha aur use nahi kiya, toh code compile hi nahi hota (Go unused imports ko warning nahi, hard error maanta hai).
4. **Opening brace `{` next line par likhna:** `func main()` ke baad new line par `{` likhne par syntax error aata hai (`unexpected semicolon or newline before {`).
5. **`go run cmd/api` bina `./` ke likhna:** `./cmd/api` likhna zaroori hai; sirf `cmd/api` likhne par Go use module/standard-library path samajh sakta hai (`package cmd/api is not in std`).

### Agar Important Line Hata Dein Toh Kya Tootega?
- **`go.mod` se `module ...` line hata dein:**
  `go vet ./...` aur `go test ./...` turant fail ho jayenge error ke saath: `go.mod has no module statement`.
- **`cmd/api/main.go` se `package main` hata dein:**
  Compiler error dega: `expected 'package', found 'import'`.
- **`cmd/api/main.go` se `import "fmt"` hata dein:**
  Line 6 par compile error aayega: `undefined: fmt`.
- **`cmd/api/main.go` se `func main()` hata dein (ya naam `Main` kar dein):**
  `go run ./cmd/api` fail hoga: `runtime.main_main·f: function main is undeclared in the main package`.
- **`.gitignore` se `/api` aur `/expense-api` hata dein:**
  Jab bhi aap `go build ./cmd/api` chalayenge, `git status` binary file ko untracked dikhayega aur `git add .` use commit kar sakta hai.

---

## 6. Is Step Ko Test Karne Ke Commands Aur Expected Output

1. **Formatting check (`gofmt -l .`)**:
   ```bash
   gofmt -l .
   ```
   **Expected output:** *(kuch print nahi hoga, exit code 0)* — iska matlab saari `.go` files properly formatted hain.

2. **Static analysis (`go vet ./...`)**:
   ```bash
   go vet ./...
   ```
   **Expected output:** *(kuch print nahi hoga, exit code 0)* — koi suspicious code nahi mila.

3. **Tests check (`go test ./...`)**:
   ```bash
   go test ./...
   ```
   **Expected output:**
   ```text
   ?   	github.com/Abhishekkumar122003/expense-api/cmd/api	[no test files]
   ```
   (`?` aur `[no test files]` normal hai kyunki abhi Step 1 mein koi `_test.go` file nahi hai; tests Step 8 mein add honge.)

4. **Program run (`go run ./cmd/api`)**:
   ```bash
   go run ./cmd/api
   ```
   **Expected output:**
   ```text
   expense-api starting
   ```

---

## 7. Teen Practice Questions (Answers Neeche Hain)

1. **Question 1:** Agar koi doosra developer ek naye GitHub repo se hamare package `github.com/Abhishekkumar122003/expense-api/internal/expense` ko `import` karne ki koshish kare, toh kya hoga aur kyun?
2. **Question 2:** Agar hum `cmd/api/main.go` mein `package main` ki jagah `package api` likh dein aur `go run ./cmd/api` chalayein, toh kya program chalega? Kyun?
3. **Question 3:** Jab aap root folder mein `go build ./cmd/api` chalate ho, toh Go output binary ka naam kya rakhta hai, aur humne `.gitignore` mein iske liye kya rule daala hai?

---

### Answers

1. **Answer 1:** Woh compile nahi hoga (Go compiler error dega: `use of internal package ... not allowed`). Kyunki Go mein `internal` folder ke andar ke packages sirf usi module/tree ke andar import kiye ja sakte hain jo `internal` ka parent hai.
2. **Answer 2:** Nahi chalega (`cannot run non-main package` error aayega). Go mein sirf `package main` ke andar `func main()` hi executable entry point ban sakta hai.
3. **Answer 3:** Go binary ka naam target directory ke naam par `api` rakhta hai (repo root mein `./api` file banti hai). Isliye humne `.gitignore` mein `/api` rule daala hai taaki woh binary Git mein commit na ho.
