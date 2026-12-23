# Step 4: `internal/httpx` — `WriteJSON`, `DecodeJSON`, aur `WriteError`

## 1. Humne Kya Banaya Aur Production Backend Ko Iski Zaroorat Kyun Hai?

Is step mein humne `internal/httpx/` package ke andar apne API ke reusable JSON aur error-handling helpers banaye hain:

1. **`WriteJSON(w, status, data)`** (`internal/httpx/json.go`): Kisi bhi Go struct/slice/map ko JSON mein encode karke `Content-Type: application/json` aur sahi HTTP status ke saath response bhejta hai.
2. **`DecodeJSON(w, r, dst)`** (`internal/httpx/json.go`): Incoming JSON request body ko safely parse karta hai with strict guards:
   - **1 MB max body size** (`http.MaxBytesReader` -> exceed hone par **413 Payload Too Large**).
   - **Unknown fields reject** (`DisallowUnknownFields`).
   - **Extra trailing data reject** (JSON object ke baad koi doosra JSON ya garbage text na ho).
   - **Clear client errors** (`*DecodeError` with `400` / `413`).
3. **`WriteError(w, status, code, message, requestID)`** (`internal/httpx/error.go`): Har error response ko ek uniform JSON shape mein bhejta hai:
   `{"error":{"code":"","message":"","request_id":""}}`.

### Production backend ko iski zaroorat kyun hai?
- **Memory DoS protection (`1 MB limit`)**: Agar request body par size limit na ho, toh koi attacker 500 MB ya 2 GB ka JSON bhej kar server ki RAM exhaust kar sakta hai (OOM crash). `http.MaxBytesReader` 1 MB cross hote hi stream padhna rok deta hai aur `413` return karwata hai.
- **Typo & schema protection (`DisallowUnknownFields`)**: Agar client `"title"` ki jagah `"tittle"` bhej de, toh default Go decoder silently ignore karke empty string accept kar leta hai! `DisallowUnknownFields` aisi typos turant `400` par pakad leta hai.
- **Trailing data / parser smuggling prevention**: Default `json.NewDecoder(r.Body).Decode(&dst)` sirf pehla JSON object padh kar ruk jaata hai aur peeche bache garbage ko ignore kar deta hai. Second `Decode` check ensure karta hai ki body mein exactly ek hi JSON value ho.
- **Marshal-before-WriteHeader (`WriteJSON`)**: Agar `WriteHeader(200)` pehle call kar dein aur baad mein JSON encoding fail ho jaaye, toh client ko broken response milta hai. Pehle `json.Marshal` karne se agar error aaye toh headers abhi tak bheje nahi gaye hote.
- **Consistent API error contract (`WriteError`)**: Mobile/web clients aur debugging logs ke liye har error ek predictable structure (`error.code`, `error.message`, `error.request_id`) follow karta hai.

---

## 2. Har File Ka Full Code Aur Line-by-Line Explanation

### File 1: `internal/httpx/json.go`

```go
package httpx

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
)

const maxJSONBodyBytes int64 = 1 << 20 // 1 MB

// DecodeError represents a client JSON decoding error mapped to an HTTP status code.
type DecodeError struct {
	Status  int
	Code    string
	Message string
}

// Error returns the human-readable error message.
func (e *DecodeError) Error() string {
	return e.Message
}

// WriteJSON encodes data as JSON and writes it with the given HTTP status code.
func WriteJSON(w http.ResponseWriter, status int, data any) error {
	b, err := json.Marshal(data)
	if err != nil {
		return err
	}
	b = append(b, '\n')

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, err = w.Write(b)
	return err
}

// DecodeJSON decodes a single JSON value (up to 1 MB) from r.Body into dst.
func DecodeJSON(w http.ResponseWriter, r *http.Request, dst any) error {
	if r.Body == nil {
		return badJSONError("request body must not be empty")
	}

	r.Body = http.MaxBytesReader(w, r.Body, maxJSONBodyBytes)

	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()

	if err := dec.Decode(dst); err != nil {
		return mapDecodeError(err)
	}

	var extra any
	if err := dec.Decode(&extra); !errors.Is(err, io.EOF) {
		var maxBytesErr *http.MaxBytesError
		if errors.As(err, &maxBytesErr) {
			return payloadTooLargeError()
		}
		return badJSONError("request body must only contain a single JSON value")
	}

	return nil
}

func mapDecodeError(err error) error {
	var syntaxErr *json.SyntaxError
	var unmarshalTypeErr *json.UnmarshalTypeError
	var maxBytesErr *http.MaxBytesError

	switch {
	case errors.As(err, &maxBytesErr):
		return payloadTooLargeError()
	case errors.As(err, &syntaxErr):
		return badJSONError(fmt.Sprintf("request body contains badly-formed JSON (at character %d)", syntaxErr.Offset))
	case errors.Is(err, io.ErrUnexpectedEOF):
		return badJSONError("request body contains badly-formed JSON")
	case errors.As(err, &unmarshalTypeErr):
		if unmarshalTypeErr.Field != "" {
			return badJSONError(fmt.Sprintf("request body contains incorrect JSON type for field %q", unmarshalTypeErr.Field))
		}
		return badJSONError(fmt.Sprintf("request body contains incorrect JSON type (at character %d)", unmarshalTypeErr.Offset))
	case errors.Is(err, io.EOF):
		return badJSONError("request body must not be empty")
	case strings.HasPrefix(err.Error(), "json: unknown field "):
		fieldName := strings.TrimPrefix(err.Error(), "json: unknown field ")
		return badJSONError(fmt.Sprintf("request body contains unknown key %s", fieldName))
	default:
		return err
	}
}

func badJSONError(msg string) *DecodeError {
	return &DecodeError{
		Status:  http.StatusBadRequest,
		Code:    "invalid_json",
		Message: msg,
	}
}

func payloadTooLargeError() *DecodeError {
	return &DecodeError{
		Status:  http.StatusRequestEntityTooLarge,
		Code:    "payload_too_large",
		Message: "request body must not be larger than 1 MB",
	}
}
```

#### Line-by-line Explanation (`internal/httpx/json.go`)

- **Line 1:** `package httpx`
  - **What it does:** Is file ko `httpx` package ka hissa banata hai.
  - **Syntax:** `package <name>`.
  - **Why it is written that way:** `internal/httpx/` ke andar saare HTTP infrastructure helpers (`json.go`, `error.go`, aur Step 6 mein middleware) same package mein rehte hain.
- **Line 2:** *(blank line)*
  - **What it does:** `package` aur `import` ko separate karta hai.
  - **Syntax:** Empty line.
  - **Why it is written that way:** `gofmt` readability standard.
- **Line 3:** `import (`
  - **What it does:** Grouped import block start karta hai.
  - **Syntax:** `import (`.
  - **Why it is written that way:** 6 standard library imports ko clean block mein rakhne ke liye.
- **Line 4:** `	"encoding/json"`
  - **What it does:** Go ka JSON marshaler (`json.Marshal`) aur streaming decoder (`json.NewDecoder`) import karta hai.
  - **Syntax:** Import path `"encoding/json"`.
  - **Why it is written that way:** Standard library JSON processing ke liye.
- **Line 5:** `	"errors"`
  - **What it does:** Error inspection functions `errors.Is` aur `errors.As` ke liye import karta hai.
  - **Syntax:** Import path `"errors"`.
  - **Why it is written that way:** Wrapped errors (`io.EOF`, `*http.MaxBytesError`, `*json.SyntaxError`) ko safely unwrap aur match karne ke liye.
- **Line 6:** `	"fmt"`
  - **What it does:** Formatted error messages (`fmt.Sprintf`) banane ke liye import karta hai.
  - **Syntax:** Import path `"fmt"`.
  - **Why it is written that way:** Client ko exact character offset ya offending field name batane ke liye.
- **Line 7:** `	"io"`
  - **What it does:** Standard I/O sentinel errors `io.EOF` aur `io.ErrUnexpectedEOF` ke liye import karta hai.
  - **Syntax:** Import path `"io"`.
  - **Why it is written that way:** Empty body (`io.EOF`), truncated JSON (`io.ErrUnexpectedEOF`), aur extra data check ke liye.
- **Line 8:** `	"net/http"`
  - **What it does:** `http.ResponseWriter`, `*http.Request`, `http.MaxBytesReader`, `*http.MaxBytesError`, aur HTTP status constants import karta hai.
  - **Syntax:** Import path `"net/http"`.
  - **Why it is written that way:** HTTP request/response aur size limiting primitives ke liye.
- **Line 9:** `	"strings"`
  - **What it does:** String helpers `strings.HasPrefix` aur `strings.TrimPrefix` ke liye import karta hai.
  - **Syntax:** Import path `"strings"`.
  - **Why it is written that way:** Go's `DisallowUnknownFields` unknown field ke liye koi typed error nahi deta — sirf `"json: unknown field ..."` prefix wali error string deta hai, jise parse karne ke liye `strings` zaroori hai.
- **Line 10:** `)`
  - **What it does:** Import block close karta hai.
  - **Syntax:** Closing parenthesis `)`.
  - **Why it is written that way:** Imports complete karne ke liye.
- **Line 11:** *(blank line)*
  - **What it does:** Imports aur constants ke beech gap deta hai.
  - **Syntax:** Empty line.
  - **Why it is written that way:** Visual clarity.
- **Line 12:** `const maxJSONBodyBytes int64 = 1 << 20 // 1 MB`
  - **What it does:** Compile-time constant `maxJSONBodyBytes` ko `1048576` bytes (1 MiB / 1 MB) par set karta hai.
  - **Syntax:** `const <name> <type> = <expr>` (`1 << 20` matlab 1 ko 20 bits left-shift karna = $2^{20} = 1,048,576$).
  - **Why it is written that way:** `http.MaxBytesReader` ko `int64` limit chahiye hoti hai; magic number `1048576` likhne se zyada readable `1 << 20` hai aur named constant hone se intent turant samajh aata hai.
- **Line 13:** *(blank line)*
  - **What it does:** Constant aur `DecodeError` type ko separate karta hai.
  - **Syntax:** Empty line.
  - **Why it is written that way:** Clean layout.
- **Line 14:** `// DecodeError represents a client JSON decoding error mapped to an HTTP status code.`
  - **What it does:** `DecodeError` ka doc comment hai.
  - **Syntax:** `// DecodeError ...`.
  - **Why it is written that way:** Go doc standard.
- **Line 15:** `type DecodeError struct {`
  - **What it does:** Exported custom error struct `DecodeError` declare karta hai.
  - **Syntax:** `type DecodeError struct {`.
  - **Why it is written that way:** `DecodeJSON` caller ko sirf string nahi balki exact HTTP `Status` (`400` ya `413`), machine-readable `Code`, aur safe `Message` return kar sake.
- **Line 16:** `	Status  int`
  - **What it does:** Recommended HTTP status code (`400` ya `413`) store karta hai.
  - **Syntax:** Struct field `Status int`.
  - **Why it is written that way:** Handler bina error string parse kiye seedha `de.Status` se `WriteError` call kar sakta hai.
- **Line 17:** `	Code    string`
  - **What it does:** Short machine-readable error code (e.g. `"invalid_json"`, `"payload_too_large"`) store karta hai.
  - **Syntax:** Struct field `Code string`.
  - **Why it is written that way:** Hamare standardized JSON error envelope ke `"code"` field ke liye.
- **Line 18:** `	Message string`
  - **What it does:** Safe, human-readable error message store karta hai.
  - **Syntax:** Struct field `Message string`.
  - **Why it is written that way:** Raw Go internal error messages (jaise struct names) expose karne ke bajaye clean client message dene ke liye.
- **Line 19:** `}`
  - **What it does:** `DecodeError` struct ko band karta hai.
  - **Syntax:** Closing brace `}`.
  - **Why it is written that way:** Struct definition close karne ke liye.
- **Line 20:** *(blank line)*
  - **What it does:** Struct aur uske `Error()` method ke beech space deta hai.
  - **Syntax:** Empty line.
  - **Why it is written that way:** Readability.
- **Line 21:** `// Error returns the human-readable error message.`
  - **What it does:** `Error` method ka doc comment hai.
  - **Syntax:** `// Error ...`.
  - **Why it is written that way:** Go doc convention.
- **Line 22:** `func (e *DecodeError) Error() string {`
  - **What it does:** `*DecodeError` par `Error() string` method implement karta hai, jisse `*DecodeError` Go ka built-in `error` interface satisfy karta hai.
  - **Syntax:** Pointer receiver method matching `type error interface { Error() string }`.
  - **Why it is written that way:** Iske bina `DecodeJSON` `DecodeError` ko `error` return type mein return nahi kar sakta, aur `errors.As(err, &de)` kaam nahi karega.
- **Line 23:** `	return e.Message`
  - **What it does:** `DecodeError` ka message string return karta hai.
  - **Syntax:** `return e.Message`.
  - **Why it is written that way:** Logs ya generic error handling mein clean description dikhane ke liye.
- **Line 24:** `}`
  - **What it does:** `Error` method band karta hai.
  - **Syntax:** Closing brace `}`.
  - **Why it is written that way:** Method end karne ke liye.
- **Line 25:** *(blank line)*
  - **What it does:** `DecodeError` aur `WriteJSON` ko alag karta hai.
  - **Syntax:** Empty line.
  - **Why it is written that way:** Visual clarity.
- **Line 26:** `// WriteJSON encodes data as JSON and writes it with the given HTTP status code.`
  - **What it does:** `WriteJSON` ka doc comment hai.
  - **Syntax:** `// WriteJSON ...`.
  - **Why it is written that way:** Function contract document karne ke liye.
- **Line 27:** `func WriteJSON(w http.ResponseWriter, status int, data any) error {`
  - **What it does:** Exported helper `WriteJSON` define karta hai jo kisi bhi value (`any`) ko JSON response ke roop mein likhta hai.
  - **Syntax:** `func WriteJSON(w http.ResponseWriter, status int, data any) error {` (`any` Go 1.18+ mein `interface{}` ka alias hai).
  - **Why it is written that way:** `any` accept karne se yeh ek hi helper `Expense`, `[]Expense`, `ErrorResponse`, ya kisi bhi response struct ke liye reuse ho sakta hai.
- **Line 28:** `	b, err := json.Marshal(data)`
  - **What it does:** `data` ko memory buffer `[]byte` mein JSON encode karta hai, bina abhi `w` par kuch likhe.
  - **Syntax:** `b, err := json.Marshal(data)`.
  - **Why it is written that way:** Agar encoding fail ho toh `WriteHeader` call hone se pehle hi clean error return ho jaaye — partial/corrupt HTTP response client tak na pahuche!
- **Line 29:** `	if err != nil {`
  - **What it does:** Check karta hai ki JSON marshaling fail toh nahi hui.
  - **Syntax:** `if err != nil {`.
  - **Why it is written that way:** Error hone par response headers/status bhejne se rokne ke liye.
- **Line 30:** `		return err`
  - **What it does:** Marshal error caller ko wapas deta hai (tab tak `w` untouched hai).
  - **Syntax:** `return err`.
  - **Why it is written that way:** Caller ab safely `500` error response bhej sakta hai.
- **Line 31:** `	}`
  - **What it does:** `if err != nil` block close karta hai.
  - **Syntax:** Closing brace `}`.
  - **Why it is written that way:** Block end karne ke liye.
- **Line 32:** `	b = append(b, '\n')`
  - **What it does:** JSON bytes ke end mein ek newline character `'\n'` add karta hai.
  - **Syntax:** `append(slice, byteLiteral)`.
  - **Why it is written that way:** `curl` aur CLI tools mein output clean line par dikhta hai aur JSON parsers ke liye trailing newline 100% valid whitespace hoti hai.
- **Line 33:** *(blank line)*
  - **What it does:** Encoding step aur HTTP write step ko separate karta hai.
  - **Syntax:** Empty line.
  - **Why it is written that way:** Readability ke liye.
- **Line 34:** `	w.Header().Set("Content-Type", "application/json")`
  - **What it does:** Response header `Content-Type` ko `"application/json"` set karta hai.
  - **Syntax:** `w.Header().Set(key, val)`.
  - **Why it is written that way:** `w.WriteHeader` se PEHLE header set karna mandatory hota hai taaki clients response ko JSON samjhein.
- **Line 35:** `	w.WriteHeader(status)`
  - **What it does:** HTTP status code (`200`, `201`, `400`, `404`, `413`, etc.) write karta hai.
  - **Syntax:** `w.WriteHeader(status)`.
  - **Why it is written that way:** Caller har endpoint ke hisaab se exact HTTP status code pass kar sake.
- **Line 36:** `	_, err = w.Write(b)`
  - **What it does:** Marshaled JSON bytes ko HTTP response stream par likhta hai aur error capture karta hai.
  - **Syntax:** `_, err = w.Write(b)`.
  - **Why it is written that way:** Byte count `_` ki zaroorat nahi hai, par write error return karne se caller broken connections log kar sakta hai.
- **Line 37:** `	return err`
  - **What it does:** `w.Write` ka error (ya success par `nil`) return karta hai.
  - **Syntax:** `return err`.
  - **Why it is written that way:** Clean error propagation.
- **Line 38:** `}`
  - **What it does:** `WriteJSON` function band karta hai.
  - **Syntax:** Closing brace `}`.
  - **Why it is written that way:** Function end karne ke liye.
- **Line 39:** *(blank line)*
  - **What it does:** `WriteJSON` aur `DecodeJSON` ko alag karta hai.
  - **Syntax:** Empty line.
  - **Why it is written that way:** Visual clarity.
- **Line 40:** `// DecodeJSON decodes a single JSON value (up to 1 MB) from r.Body into dst.`
  - **What it does:** `DecodeJSON` ka doc comment hai.
  - **Syntax:** `// DecodeJSON ...`.
  - **Why it is written that way:** 1 MB limit aur single JSON rule document karne ke liye.
- **Line 41:** `func DecodeJSON(w http.ResponseWriter, r *http.Request, dst any) error {`
  - **What it does:** `r.Body` se JSON decode karke pointer `dst` mein bharta hai.
  - **Syntax:** `func DecodeJSON(w http.ResponseWriter, r *http.Request, dst any) error {`.
  - **Why it is written that way:** `w` parameter `http.MaxBytesReader` ke liye chahiye hota hai, aur `dst` pointer (`&req`) ke roop mein pass hota hai taaki decoder caller ke variable ko populate kar sake.
- **Line 42:** `	if r.Body == nil {`
  - **What it does:** Guard check ki kahin `r.Body` `nil` toh nahi hai (jaise kuch synthetic test requests mein).
  - **Syntax:** `if r.Body == nil {`.
  - **Why it is written that way:** Defensive programming — nil body par clean `400` `"request body must not be empty"` error dene ke liye.
- **Line 43:** `		return badJSONError("request body must not be empty")`
  - **What it does:** Empty body ke liye `400` `*DecodeError` return karta hai.
  - **Syntax:** `return badJSONError(...)`.
  - **Why it is written that way:** Consistent error format ke liye.
- **Line 44:** `	}`
  - **What it does:** `if r.Body == nil` block band karta hai.
  - **Syntax:** Closing brace `}`.
  - **Why it is written that way:** Block end karne ke liye.
- **Line 45:** *(blank line)*
  - **What it does:** Nil guard aur reader wrapping ko alag karta hai.
  - **Syntax:** Empty line.
  - **Why it is written that way:** Clean readability.
- **Line 46:** `	r.Body = http.MaxBytesReader(w, r.Body, maxJSONBodyBytes)`
  - **What it does:** `r.Body` ko `http.MaxBytesReader` wrapper mein wrap karta hai jo maximum `1 MB` bytes read karne dega.
  - **Syntax:** `r.Body = http.MaxBytesReader(w, r.Body, limit)`.
  - **Why it is written that way:** Agar body 1 MB se badi ho, toh `MaxBytesReader` read stop karke `*http.MaxBytesError` deta hai aur HTTP server ko signal karta hai ki client ko aur data bhejne se roke (keep-alive connection close karke).
- **Line 47:** *(blank line)*
  - **What it does:** Size limit setup aur decoder setup ko separate karta hai.
  - **Syntax:** Empty line.
  - **Why it is written that way:** Visual spacing.
- **Line 48:** `	dec := json.NewDecoder(r.Body)`
  - **What it does:** `r.Body` stream par kaam karne wala ek `json.Decoder` banata hai.
  - **Syntax:** `dec := json.NewDecoder(reader)`.
  - **Why it is written that way:** `json.Unmarshal` ke bajaye `json.NewDecoder` use karne se hum `DisallowUnknownFields()` aur second `Decode` (trailing data check) use kar paate hain, aur poori body ko pehle alag `io.ReadAll` se memory mein duplicate nahi karna padta.
- **Line 49:** `	dec.DisallowUnknownFields()`
  - **What it does:** Decoder ko strict mode mein daalta hai — agar JSON mein koi aisi key aaye jo `dst` struct mein nahi hai, toh error return kare.
  - **Syntax:** Method call `dec.DisallowUnknownFields()`.
  - **Why it is written that way:** Client typos aur unexpected payload fields ko silently ignore hone se rokne ke liye.
- **Line 50:** *(blank line)*
  - **What it does:** Decoder setup aur decoding call ko separate karta hai.
  - **Syntax:** Empty line.
  - **Why it is written that way:** Readability.
- **Line 51:** `	if err := dec.Decode(dst); err != nil {`
  - **What it does:** Pehli JSON value ko `dst` mein decode karta hai aur agar error aaye toh handle karta hai.
  - **Syntax:** `if err := dec.Decode(dst); err != nil {`.
  - **Why it is written that way:** JSON syntax, type mismatch, unknown field, empty body, ya >1 MB body errors ko turant pakadne ke liye.
- **Line 52:** `		return mapDecodeError(err)`
  - **What it does:** Raw `encoding/json` / `net/http` errors ko clean `*DecodeError` (`400` ya `413`) mein translate karke return karta hai.
  - **Syntax:** `return mapDecodeError(err)`.
  - **Why it is written that way:** Error mapping ko alag helper mein rakhne se `DecodeJSON` chhota aur readable rehta hai.
- **Line 53:** `	}`
  - **What it does:** First decode error block close karta hai.
  - **Syntax:** Closing brace `}`.
  - **Why it is written that way:** Block end karne ke liye.
- **Line 54:** *(blank line)*
  - **What it does:** First decode aur trailing-data check ko alag karta hai.
  - **Syntax:** Empty line.
  - **Why it is written that way:** Visual clarity.
- **Line 55:** `	var extra any`
  - **What it does:** Trailing data check ke liye ek temporary `any` variable declare karta hai.
  - **Syntax:** `var extra any`.
  - **Why it is written that way:** Agar body mein pehle JSON ke baad kuch aur data (`{}`, `123`, `"abc"`) ho, toh `dec.Decode(&extra)` use padhkar `nil` error dega; agar sirf whitespace ho toh `io.EOF` dega.
- **Line 56:** `	if err := dec.Decode(&extra); !errors.Is(err, io.EOF) {`
  - **What it does:** Stream se doosri baar decode try karta hai; agar result `io.EOF` NAHI hai (`!errors.Is(err, io.EOF)`), matlab body mein extra data ya garbage bacha hai!
  - **Syntax:** `if err := ...; !errors.Is(err, io.EOF) {`.
  - **Why it is written that way:** `dec.Decode(dst)` sirf pehli JSON value par ruk jaata hai; bina is second check ke `{}{}` ya `{"title":"Tea"} garbage` silently pass ho jaata!
- **Line 57:** `		var maxBytesErr *http.MaxBytesError`
  - **What it does:** `*http.MaxBytesError` pointer variable declare karta hai `errors.As` match karne ke liye.
  - **Syntax:** `var maxBytesErr *http.MaxBytesError`.
  - **Why it is written that way:** Agar trailing extra data ki wajah se body 1 MB limit cross kar jaaye, toh humein `400` ke bajaye `413` return karna chahiye.
- **Line 58:** `		if errors.As(err, &maxBytesErr) {`
  - **What it does:** Check karta hai ki second `Decode` ka error size-limit cross karne se aaya kya.
  - **Syntax:** `if errors.As(err, &target) {`.
  - **Why it is written that way:** Oversized trailing payload par accurate `413` status bhejne ke liye.
- **Line 59:** `			return payloadTooLargeError()`
  - **What it does:** `413` `*DecodeError` return karta hai.
  - **Syntax:** `return payloadTooLargeError()`.
  - **Why it is written that way:** Shared helper se duplicate struct code avoid hota hai.
- **Line 60:** `		}`
  - **What it does:** `if errors.As(...)` block band karta hai.
  - **Syntax:** Closing brace `}`.
  - **Why it is written that way:** Block end karne ke liye.
- **Line 61:** `		return badJSONError("request body must only contain a single JSON value")`
  - **What it does:** Trailing second JSON value ya trailing garbage text ke liye `400` error return karta hai.
  - **Syntax:** `return badJSONError(...)`.
  - **Why it is written that way:** Clear batata hai ki request body mein sirf ek JSON value allowed hai.
- **Line 62:** `	}`
  - **What it does:** Trailing-data `if` block band karta hai.
  - **Syntax:** Closing brace `}`.
  - **Why it is written that way:** Block end karne ke liye.
- **Line 63:** *(blank line)*
  - **What it does:** Logic aur final return ko separate karta hai.
  - **Syntax:** Empty line.
  - **Why it is written that way:** Readability.
- **Line 64:** `	return nil`
  - **What it does:** Success signal karta hai (`dst` successfully decode ho gaya aur koi extra data nahi tha).
  - **Syntax:** `return nil`.
  - **Why it is written that way:** Clean happy-path exit.
- **Line 65:** `}`
  - **What it does:** `DecodeJSON` function band karta hai.
  - **Syntax:** Closing brace `}`.
  - **Why it is written that way:** Function end karne ke liye.
- **Line 66:** *(blank line)*
  - **What it does:** `DecodeJSON` aur `mapDecodeError` helper ko alag karta hai.
  - **Syntax:** Empty line.
  - **Why it is written that way:** File organization.
- **Line 67:** `func mapDecodeError(err error) error {`
  - **What it does:** Unexported helper `mapDecodeError` define karta hai jo Go ke low-level decode errors ko clean `*DecodeError` mein convert karta hai.
  - **Syntax:** `func mapDecodeError(err error) error {`.
  - **Why it is written that way:** `DecodeJSON` ka flow chhota aur readable rakhne ke liye.
- **Line 68:** `	var syntaxErr *json.SyntaxError`
  - **What it does:** JSON syntax error match karne ke liye target pointer declare karta hai.
  - **Syntax:** `var syntaxErr *json.SyntaxError`.
  - **Why it is written that way:** `*json.SyntaxError` humein `Offset` batata hai ki JSON kahan toota.
- **Line 69:** `	var unmarshalTypeErr *json.UnmarshalTypeError`
  - **What it does:** Wrong-type error (jaise number field mein string bhejna) match karne ke liye target pointer declare karta hai.
  - **Syntax:** `var unmarshalTypeErr *json.UnmarshalTypeError`.
  - **Why it is written that way:** `*json.UnmarshalTypeError` exact `.Field` name deta hai jahan type galat thi.
- **Line 70:** `	var maxBytesErr *http.MaxBytesError`
  - **What it does:** 1 MB limit exceed error match karne ke liye target pointer declare karta hai.
  - **Syntax:** `var maxBytesErr *http.MaxBytesError`.
  - **Why it is written that way:** Go 1.19+ mein `http.MaxBytesReader` limit cross hone par `*http.MaxBytesError` return karta hai, jise `errors.As` se safely detect karte hain.
- **Line 71:** *(blank line)*
  - **What it does:** Target variable declarations aur `switch` block ko alag karta hai.
  - **Syntax:** Empty line.
  - **Why it is written that way:** Clean formatting.
- **Line 72:** `	switch {`
  - **What it does:** Tagless `switch` start karta hai (ordered `if / else if` chain ka clean Go alternative).
  - **Syntax:** `switch {` (har `case` ek boolean expression hota hai).
  - **Why it is written that way:** 6 alag error cases `if ... else if ...` se zyada saaf dikhte hain.
- **Line 73:** `	case errors.As(err, &maxBytesErr):`
  - **What it does:** Check karta hai ki error `*http.MaxBytesError` hai ya wrap kiya hua hai.
  - **Syntax:** `case errors.As(err, &maxBytesErr):`.
  - **Why it is written that way:** **Size limit sabse pehle check karte hain** taaki oversized body hamesha `413` de (chahe woh malformed JSON hi kyun na ho).
- **Line 74:** `		return payloadTooLargeError()`
  - **What it does:** `413` (`payload_too_large`) `*DecodeError` return karta hai.
  - **Syntax:** `return payloadTooLargeError()`.
  - **Why it is written that way:** Step 4 requirement: `413 if too large`.
- **Line 75:** `	case errors.As(err, &syntaxErr):`
  - **What it does:** Malformed JSON syntax errors ko match karta hai.
  - **Syntax:** `case errors.As(err, &syntaxErr):`.
  - **Why it is written that way:** Client ko exact character position batane ke liye jahan syntax galat hai.
- **Line 76:** `		return badJSONError(fmt.Sprintf("request body contains badly-formed JSON (at character %d)", syntaxErr.Offset))`
  - **What it does:** Syntax offset ke saath `400` error banata hai.
  - **Syntax:** `fmt.Sprintf("... %d)", syntaxErr.Offset)`.
  - **Why it is written that way:** Helpful debug message bina internal server info leak kiye.
- **Line 77:** `	case errors.Is(err, io.ErrUnexpectedEOF):`
  - **What it does:** Adhoore / cut-off JSON (jaise `{"title":"Tea"`) par aane wale `io.ErrUnexpectedEOF` ko match karta hai.
  - **Syntax:** `case errors.Is(err, io.ErrUnexpectedEOF):`.
  - **Why it is written that way:** `encoding/json` ka ek famous quirk hai ki truncated JSON par kabhi-kabhi `*json.SyntaxError` ke bajaye `io.ErrUnexpectedEOF` aata hai.
- **Line 78:** `		return badJSONError("request body contains badly-formed JSON")`
  - **What it does:** Clean `400` error return karta hai.
  - **Syntax:** `return badJSONError(...)`.
  - **Why it is written that way:** Client ko clean syntax error mile.
- **Line 79:** `	case errors.As(err, &unmarshalTypeErr):`
  - **What it does:** Type mismatch errors (e.g. `"amount": "fifty"` jab Go `int64` expect karta hai) match karta hai.
  - **Syntax:** `case errors.As(err, &unmarshalTypeErr):`.
  - **Why it is written that way:** Client ko batane ke liye ki kaunse field ka JSON type galat hai.
- **Line 80:** `		if unmarshalTypeErr.Field != "" {`
  - **What it does:** Check karta hai ki type error kisi specific struct field par aaya hai ya root JSON par (jaise object ki jagah array bhej dena).
  - **Syntax:** `if unmarshalTypeErr.Field != "" {`.
  - **Why it is written that way:** Root mismatch par `Field` empty string hota hai, us case mein generic offset message zyada accurate hota hai.
- **Line 81:** `			return badJSONError(fmt.Sprintf("request body contains incorrect JSON type for field %q", unmarshalTypeErr.Field))`
  - **What it does:** Quoted field name (`%q`) ke saath `400` error return karta hai.
  - **Syntax:** `fmt.Sprintf("... %q", field)`.
  - **Why it is written that way:** Clear feedback (e.g. `incorrect JSON type for field "amount"`).
- **Line 82:** `		}`
  - **What it does:** `if unmarshalTypeErr.Field != ""` block band karta hai.
  - **Syntax:** Closing brace `}`.
  - **Why it is written that way:** Block end karne ke liye.
- **Line 83:** `		return badJSONError(fmt.Sprintf("request body contains incorrect JSON type (at character %d)", unmarshalTypeErr.Offset))`
  - **What it does:** Root-level wrong JSON type (e.g. `[1,2]` instead of `{...}`) par offset message ke saath `400` deta hai.
  - **Syntax:** `return badJSONError(...)`.
  - **Why it is written that way:** Empty `%q` dikhane se bachne ke liye.
- **Line 84:** `	case errors.Is(err, io.EOF):`
  - **What it does:** Completely empty request body (0 bytes ya sirf whitespace) par `io.EOF` match karta hai.
  - **Syntax:** `case errors.Is(err, io.EOF):`.
  - **Why it is written that way:** Empty body par generic decode error ke bajaye clear `"request body must not be empty"` message dene ke liye.
- **Line 85:** `		return badJSONError("request body must not be empty")`
  - **What it does:** `400` empty-body error return karta hai.
  - **Syntax:** `return badJSONError(...)`.
  - **Why it is written that way:** Actionable error message for client.
- **Line 86:** `	case strings.HasPrefix(err.Error(), "json: unknown field "):`
  - **What it does:** `DisallowUnknownFields()` dwara reject kiye gaye unknown JSON keys ko detect karta hai.
  - **Syntax:** `strings.HasPrefix(s, prefix)`.
  - **Why it is written that way:** Go standard library mein unknown field ke liye koi exported error struct nahi hai, isliye string prefix check canonical Go idiom hai.
- **Line 87:** `		fieldName := strings.TrimPrefix(err.Error(), "json: unknown field ")`
  - **What it does:** Error string ke aage se `"json: unknown field "` hatakar unknown field ka naam (e.g. `"foo"`) nikalta hai.
  - **Syntax:** `strings.TrimPrefix(s, prefix)`.
  - **Why it is written that way:** Client ko exact unknown key name dikhane ke liye.
- **Line 88:** `		return badJSONError(fmt.Sprintf("request body contains unknown key %s", fieldName))`
  - **What it does:** Unknown key ke naam ke saath `400` error return karta hai.
  - **Syntax:** `return badJSONError(fmt.Sprintf(...))`.
  - **Why it is written that way:** Client turant samajh jaaye kaunsi extra/typo key hataani hai.
- **Line 89:** `	default:`
  - **What it does:** Koi unexpected error (jaise programmer ne non-pointer `dst` pass kar diya ya read error) handle karta hai.
  - **Syntax:** `default:`.
  - **Why it is written that way:** Har `switch` mein unexpected errors ko chupke se `400` na maan kar original error propagate karna safe rehta hai.
- **Line 90:** `		return err`
  - **What it does:** Unrecognized error ko jyon ka tyon caller ko return karta hai.
  - **Syntax:** `return err`.
  - **Why it is written that way:** Internal/programmer errors ko client JSON syntax errors se alag rakhne ke liye.
- **Lines 91–92:** `	}` aur `}`
  - **What it does:** Line 91 `switch` block ko aur Line 92 `mapDecodeError` function ko band karta hai.
  - **Syntax:** Closing braces `}`.
  - **Why it is written that way:** Scope close karne ke liye.
- **Line 93:** *(blank line)*
  - **What it does:** `mapDecodeError` aur `badJSONError` ko separate karta hai.
  - **Syntax:** Empty line.
  - **Why it is written that way:** Readability.
- **Line 94:** `func badJSONError(msg string) *DecodeError {`
  - **What it does:** `400 Bad Request` (`"invalid_json"`) `*DecodeError` banane ka chhota helper define karta hai.
  - **Syntax:** `func badJSONError(msg string) *DecodeError {`.
  - **Why it is written that way:** Baar-baar wahi `&DecodeError{Status: 400, Code: "invalid_json", ...}` struct repeat hone se bachane (DRY) ke liye.
- **Lines 95–99:** `return &DecodeError{ Status: http.StatusBadRequest, Code: "invalid_json", Message: msg, }`
  - **What it does:** Line 95 pointer literal start karta hai; Line 96 `Status` ko `400` (`http.StatusBadRequest`) set karta hai; Line 97 `Code` ko `"invalid_json"` set karta hai; Line 98 `Message` ko `msg` set karta hai; Line 99 literal close karta hai.
  - **Syntax:** Composite struct pointer literal `&DecodeError{...}`.
  - **Why it is written that way:** Sabhi 400 JSON decode errors mein uniform status aur error code guarantee karne ke liye.
- **Line 100:** `}`
  - **What it does:** `badJSONError` function band karta hai.
  - **Syntax:** Closing brace `}`.
  - **Why it is written that way:** Function end karne ke liye.
- **Line 101:** *(blank line)*
  - **What it does:** Dono small helper functions ko separate karta hai.
  - **Syntax:** Empty line.
  - **Why it is written that way:** Visual spacing.
- **Line 102:** `func payloadTooLargeError() *DecodeError {`
  - **What it does:** `413 Payload Too Large` `*DecodeError` banane ka shared helper define karta hai.
  - **Syntax:** `func payloadTooLargeError() *DecodeError {`.
  - **Why it is written that way:** Yeh error `DecodeJSON` (line 59) aur `mapDecodeError` (line 74) dono jagah se return hota hai — helper se duplication khatam hoti hai.
- **Lines 103–107:** `return &DecodeError{ Status: http.StatusRequestEntityTooLarge, Code: "payload_too_large", Message: "request body must not be larger than 1 MB", }`
  - **What it does:** Line 103 literal start karta hai; Line 104 `Status` ko `413` (`http.StatusRequestEntityTooLarge`) set karta hai; Line 105 `Code` ko `"payload_too_large"` set karta hai; Line 106 `Message` set karta hai; Line 107 literal close karta hai.
  - **Syntax:** Struct pointer literal returning `*DecodeError`.
  - **Why it is written that way:** Step 4 rule ke hisaab se >1 MB body par exact HTTP `413` status code aur clear message dene ke liye.
- **Line 108:** `}`
  - **What it does:** `payloadTooLargeError` function band karta hai.
  - **Syntax:** Closing brace `}`.
  - **Why it is written that way:** File ka last function close karne ke liye.

---

### File 2: `internal/httpx/error.go`

```go
package httpx

import (
	"log"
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
		log.Printf("write error response: %v", err)
	}
}
```

#### Line-by-line Explanation (`internal/httpx/error.go`)

- **Line 1:** `package httpx`
  - **What it does:** Is file ko bhi `httpx` package mein rakhta hai taaki yeh `json.go` ke `WriteJSON` ko seedha call kar sake.
  - **Syntax:** `package httpx`.
  - **Why it is written that way:** JSON aur error helpers ek hi cohesive HTTP helper package mein rehte hain.
- **Line 2:** *(blank line)*
  - **What it does:** Package aur imports ko separate karta hai.
  - **Syntax:** Empty line.
  - **Why it is written that way:** `gofmt` style.
- **Line 3:** `import (`
  - **What it does:** Grouped import block start karta hai.
  - **Syntax:** `import (`.
  - **Why it is written that way:** 2 standard packages import karne ke liye.
- **Line 4:** `	"log"`
  - **What it does:** `log.Printf` ke liye standard `log` package import karta hai.
  - **Syntax:** `"log"`.
  - **Why it is written that way:** Agar response write karte waqt network failure ho toh error silently ignore karne ke bajaye log kar sakein.
- **Line 5:** `	"net/http"`
  - **What it does:** `http.ResponseWriter` type ke liye `net/http` import karta hai.
  - **Syntax:** `"net/http"`.
  - **Why it is written that way:** `WriteError` parameter type `http.ResponseWriter` chahiye.
- **Line 6:** `)`
  - **What it does:** Import block close karta hai.
  - **Syntax:** Closing parenthesis `)`.
  - **Why it is written that way:** Imports complete karne ke liye.
- **Line 7:** *(blank line)*
  - **What it does:** Imports aur structs ko separate karta hai.
  - **Syntax:** Empty line.
  - **Why it is written that way:** Readability.
- **Line 8:** `// ErrorDetail describes a structured API error for JSON responses.`
  - **What it does:** `ErrorDetail` ka doc comment hai.
  - **Syntax:** `// ErrorDetail ...`.
  - **Why it is written that way:** Go doc standard.
- **Line 9:** `type ErrorDetail struct {`
  - **What it does:** Inner error object (`{"code":"","message":"","request_id":""}`) ko represent karne wala struct define karta hai.
  - **Syntax:** `type ErrorDetail struct {`.
  - **Why it is written that way:** Nested JSON object ko strongly-typed Go struct se model karna clean aur zero-typo rehta hai.
- **Line 10:** `` 	Code      string `json:"code"` ``
  - **What it does:** Error code string field aur JSON key `"code"` define karta hai.
  - **Syntax:** Struct field with JSON tag.
  - **Why it is written that way:** Notice ki yahan `omitempty` nahi lagaya — taaki empty hone par bhi `"code":""` JSON mein maujood rahe.
- **Line 11:** `` 	Message   string `json:"message"` ``
  - **What it does:** Human-readable message field aur JSON key `"message"` define karta hai.
  - **Syntax:** Struct field with JSON tag.
  - **Why it is written that way:** Exact error schema match karne ke liye.
- **Line 12:** `` 	RequestID string `json:"request_id"` ``
  - **What it does:** Request trace ID field aur JSON key `"request_id"` define karta hai.
  - **Syntax:** Struct field with JSON tag.
  - **Why it is written that way:** Step 6 mein `RequestID` middleware aane par user support/debugging ke liye response mein exact `request_id` dikhega, aur abhi empty hone par `"request_id":""` dikhega (no `omitempty`).
- **Line 13:** `}`
  - **What it does:** `ErrorDetail` struct close karta hai.
  - **Syntax:** Closing brace `}`.
  - **Why it is written that way:** Struct definition complete karne ke liye.
- **Line 14:** *(blank line)*
  - **What it does:** `ErrorDetail` aur `ErrorResponse` ko separate karta hai.
  - **Syntax:** Empty line.
  - **Why it is written that way:** Visual clarity.
- **Line 15:** `// ErrorResponse wraps ErrorDetail under the top-level "error" key.`
  - **What it does:** `ErrorResponse` ka doc comment hai.
  - **Syntax:** `// ErrorResponse ...`.
  - **Why it is written that way:** Wrapper struct ka purpose batane ke liye.
- **Line 16:** `type ErrorResponse struct {`
  - **What it does:** Top-level JSON envelope struct define karta hai.
  - **Syntax:** `type ErrorResponse struct {`.
  - **Why it is written that way:** Required format `{"error":{"code":"","message":"","request_id":""}}` mein outer `"error"` key chahiye.
- **Line 17:** `` 	Error ErrorDetail `json:"error"` ``
  - **What it does:** `ErrorDetail` ko `"error"` JSON key ke andar embed/nest karta hai.
  - **Syntax:** Nested struct field with `` `json:"error"` `` tag.
  - **Why it is written that way:** Exact `{"error": {...}}` JSON structure produce karne ke liye.
- **Line 18:** `}`
  - **What it does:** `ErrorResponse` struct close karta hai.
  - **Syntax:** Closing brace `}`.
  - **Why it is written that way:** Struct complete karne ke liye.
- **Line 19:** *(blank line)*
  - **What it does:** Types aur `WriteError` function ko alag karta hai.
  - **Syntax:** Empty line.
  - **Why it is written that way:** Clean spacing.
- **Line 20:** `// WriteError writes a standardized JSON error response with the given HTTP status.`
  - **What it does:** `WriteError` ka doc comment hai.
  - **Syntax:** `// WriteError ...`.
  - **Why it is written that way:** Function documentation.
- **Line 21:** `func WriteError(w http.ResponseWriter, status int, code, message, requestID string) {`
  - **What it does:** Standardized JSON error response bhejne wala helper function define karta hai.
  - **Syntax:** `func WriteError(w http.ResponseWriter, status int, code, message, requestID string) {` (`code, message, requestID string` shorthand syntax teeno ko `string` type deta hai).
  - **Why it is written that way:** Sabhi handlers ek single consistent call se uniform error format return kar sakein.
- **Line 22:** `	payload := ErrorResponse{`
  - **What it does:** `ErrorResponse` payload build karna start karta hai.
  - **Syntax:** `payload := ErrorResponse{`.
  - **Why it is written that way:** Required nested envelope banana.
- **Line 23:** `		Error: ErrorDetail{`
  - **What it does:** Outer `Error` field ke andar `ErrorDetail` literal start karta hai.
  - **Syntax:** Nested struct literal `Error: ErrorDetail{`.
  - **Why it is written that way:** Struct composition.
- **Line 24:** `			Code:      code,`
  - **What it does:** `code` argument assign karta hai.
  - **Syntax:** `Code: code,`.
  - **Why it is written that way:** Error category populate karne ke liye.
- **Line 25:** `			Message:   message,`
  - **What it does:** `message` argument assign karta hai.
  - **Syntax:** `Message: message,`.
  - **Why it is written that way:** Human-readable detail dene ke liye.
- **Line 26:** `			RequestID: requestID,`
  - **What it does:** `requestID` argument assign karta hai.
  - **Syntax:** `RequestID: requestID,`.
  - **Why it is written that way:** Request tracing ke liye.
- **Lines 27–28:** `		}` aur `	}`
  - **What it does:** Line 27 `ErrorDetail` ko aur Line 28 `ErrorResponse` literal ko band karta hai.
  - **Syntax:** Closing braces `}`.
  - **Why it is written that way:** Nested literals close karne ke liye.
- **Line 29:** `	if err := WriteJSON(w, status, payload); err != nil {`
  - **What it does:** Hamare hi `WriteJSON` helper ko reuse karke status aur JSON response likhta hai, aur error check karta hai.
  - **Syntax:** `if err := WriteJSON(...); err != nil {`.
  - **Why it is written that way:** Header setting, marshaling, aur writing logic duplicate na ho — `WriteJSON` ek hi source of truth rahe.
- **Line 30:** `		log.Printf("write error response: %v", err)`
  - **What it does:** Agar network write fail ho toh error log karta hai.
  - **Syntax:** `log.Printf("...", err)`.
  - **Why it is written that way:** `WriteJSON` ne `WriteHeader(status)` call kar diya hoga before `w.Write`, toh dobara `http.Error` call karna galat hota; log karna safe fallback hai.
- **Lines 31–32:** `	}` aur `}`
  - **What it does:** Line 31 `if` block ko aur Line 32 `WriteError` function ko band karta hai.
  - **Syntax:** Closing braces `}`.
  - **Why it is written that way:** Function complete karne ke liye.

---

## 3. Naye Go Concepts (Chhote Separate Examples Ke Saath)

### Concept 1: `any` (`interface{}`) aur `json.Marshal` Before `WriteHeader`
`any` kisi bhi Go type ko accept karta hai. Pehle `json.Marshal` karne se error aane par broken headers bhejne se bach jaate hain.
```go
b, err := json.Marshal(map[string]string{"ok": "yes"})
if err != nil {
	http.Error(w, "encode failed", http.StatusInternalServerError)
	return
}
w.Header().Set("Content-Type", "application/json")
w.WriteHeader(http.StatusOK)
_, _ = w.Write(b)
```

### Concept 2: Bit-Shift Constant (`1 << 20` = 1 MB)
Binary left-shift `1 << 20` ka matlab $1 \times 2^{20} = 1,048,576$ bytes (1 MiB) hota hai — Go mein buffer/body limits ke liye classic idiom.
```go
const (
	KB = 1 << 10 // 1024 bytes
	MB = 1 << 20 // 1048576 bytes
)
```

### Concept 3: `http.MaxBytesReader` aur `*http.MaxBytesError`
`http.MaxBytesReader` read bytes count karta hai aur limit cross hone par `*http.MaxBytesError` return karta hai.
```go
r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
var maxErr *http.MaxBytesError
if errors.As(err, &maxErr) {
	// Return HTTP 413 Payload Too Large
}
```

### Concept 4: `json.NewDecoder` + `DisallowUnknownFields()`
Default `json.Unmarshal` unknown JSON fields ignore karta hai; `dec.DisallowUnknownFields()` unhe reject kar deta hai.
```go
type Input struct {
	Title string `json:"title"`
}
dec := json.NewDecoder(strings.NewReader(`{"title":"Tea","extra":1}`))
dec.DisallowUnknownFields()
err := dec.Decode(&Input{}) // err != nil: json: unknown field "extra"
```

### Concept 5: Trailing Data Reject Karna (`dec.Decode(&extra)` vs `io.EOF`)
Pehle `Decode` ke baad ek aur `Decode(&extra)` karne par sirf valid trailing whitespace par `io.EOF` milta hai; koi bhi extra JSON/garbage reject ho jaata hai.
```go
dec := json.NewDecoder(strings.NewReader(`{"a":1}{"b":2}`))
var first, extra any
_ = dec.Decode(&first)         // nil (parses {"a":1})
err := dec.Decode(&extra)      // nil! (Not io.EOF -> extra JSON present!)
```

### Concept 6: Custom Error Type + `errors.As`
`errors.Is` exact value compare karta hai (jaise `io.EOF`); `errors.As` error chain mein se specific struct/pointer type (`*DecodeError`, `*json.SyntaxError`) nikalta hai.
```go
var de *httpx.DecodeError
if errors.As(err, &de) {
	// Ab de.Status (400 ya 413), de.Code, aur de.Message access kar sakte hain
}
```

---

## 4. Data / Request Flow (Helpers Ke Through Data Kaise Move Hota Hai)

Step 5 mein jab HTTP handlers `internal/httpx` use karenge, toh data flow aisa hoga:

```text
Incoming Request (w, r)
   │
   ▼
httpx.DecodeJSON(w, r, &req)
   ├── r.Body == nil                  ──► *DecodeError (400, "invalid_json")
   ├── Wrap r.Body in MaxBytesReader (1 MB)
   ├── dec.DisallowUnknownFields()
   ├── dec.Decode(&req) fails:
   │      ├── *http.MaxBytesError     ──► *DecodeError (413, "payload_too_large")
   │      ├── *json.SyntaxError       ──► *DecodeError (400, "invalid_json")
   │      ├── io.ErrUnexpectedEOF     ──► *DecodeError (400, "invalid_json")
   │      ├── *json.UnmarshalTypeError──► *DecodeError (400, "invalid_json")
   │      ├── io.EOF                  ──► *DecodeError (400, "invalid_json")
   │      └── "json: unknown field "  ──► *DecodeError (400, "invalid_json")
   └── Second dec.Decode(&extra) != io.EOF:
          ├── *http.MaxBytesError     ──► *DecodeError (413, "payload_too_large")
          └── anything else           ──► *DecodeError (400, "invalid_json")
   │
   ├── Error case -> httpx.WriteError(w, de.Status, de.Code, de.Message, reqID)
   │                    └── wraps in ErrorResponse -> calls WriteJSON ->
   │                        {"error":{"code":"...","message":"...","request_id":"..."}}
   │
   └── Success case -> Handler processes -> httpx.WriteJSON(w, 201, expense)
                         └── json.Marshal -> Content-Type: application/json -> WriteHeader -> Write
```

---

## 5. Common Mistakes Aur Agar Important Line Hata Dein Toh Kya Tootega?

### Common Beginner Mistakes
1. **Sirf `json.NewDecoder(r.Body).Decode(&dst)` likh dena bina `MaxBytesReader`, `DisallowUnknownFields`, aur second `Decode` ke:**
   Isse server 1 GB bodies par crash ho sakta hai, typo fields silently ignore ho jaati hain, aur `{"title":"Tea"} garbage` pass ho jaata hai.
2. **Error envelope fields par `omitempty` laga dena (`json:"request_id,omitempty"`):**
   Step 4 ka format `{"error":{"code":"","message":"","request_id":""}}` require karta hai. `omitempty` lagane par empty `request_id` JSON se gayab ho jayega!
3. **`http.MaxBytesReader` mein `w` ki jagah `nil` pass karna:**
   `w` pass karne se HTTP server oversized stream par connection properly band kar paata hai.
4. **Second check ke liye `dec.More()` use karna:**
   `dec.More()` array/object elements ke liye hota hai, woh `{"a":1}{"b":2}` ya `{"a":1} xyz` nahi pakadta! Second `dec.Decode(&extra)` + `io.EOF` check zaroori hai.

### Agar Important Line Hata Dein Toh Kya Tootega?
- **Line 28 (`b, err := json.Marshal(data)`) ke bajaye `w.WriteHeader` pehle karke `json.NewEncoder(w).Encode` use karein:**
  Agar encoding beech mein fail ho jaaye, client ko `200 OK` ke saath toot-phoota aadha JSON milega.
- **Line 46 (`r.Body = http.MaxBytesReader(w, r.Body, maxJSONBodyBytes)`) hata dein:**
  1 MB limit khatam ho jayegi aur oversized requests par `413` kabhi nahi aayega.
- **Line 49 (`dec.DisallowUnknownFields()`) hata dein:**
  `{"title":"Chai","amount":1500,"hack":true}` bina error ke accept ho jayega.
- **Lines 55–62 (second `dec.Decode(&extra)` check) hata dein:**
  `{"title":"Chai","amount":1500}{"extra":1}` ya `{"title":"Chai","amount":1500} trailing_junk` silently success de dega!
- **Lines 57–60 ya Line 73 (`*http.MaxBytesError` check) hata dein:**
  1 MB se badi request `413` ke bajaye `400` ya `500` error mein chali jayegi!

---

## 6. Is Step Ko Test Karne Ke Commands Aur Expected Output

1. **Formatting check:**
   ```bash
   gofmt -l .
   ```
   **Expected output:** *(kuch print nahi hoga, exit code 0)*

2. **Static analysis:**
   ```bash
   go vet ./...
   ```
   **Expected output:** *(kuch print nahi hoga, exit code 0)*

3. **Full build & package check:**
   ```bash
   go build ./...
   go test ./...
   ```
   **Expected output (`go test ./...`):**
   ```text
   ?   	github.com/Abhishekkumar122003/expense-api/cmd/api	[no test files]
   ?   	github.com/Abhishekkumar122003/expense-api/internal/expense	[no test files]
   ?   	github.com/Abhishekkumar122003/expense-api/internal/httpx	[no test files]
   ```

4. **Package signatures inspect karein:**
   ```bash
   go doc ./internal/httpx
   ```
   **Expected output:** `DecodeError`, `ErrorDetail`, `ErrorResponse`, `DecodeJSON`, `WriteError`, aur `WriteJSON` ki exported definitions dikhengi.

---

## 7. Teen Practice Questions (Answers Neeche Hain)

1. **Question 1:** Agar koi client body mein `{"title":"Chai","amount":1500}   ` (sirf spaces/newlines baad mein) bheje, toh `DecodeJSON` ise accept karega ya reject? Kyun?
2. **Question 2:** `WriteJSON` mein humne `w.Header().Set("Content-Type", "application/json")` aur `w.WriteHeader(status)` se PEHLE `json.Marshal(data)` kyun call kiya?
3. **Question 3:** Agar koi attacker 1.5 MB ka **invalid/malformed** JSON bhejta hai, toh `mapDecodeError` `413` return karega ya `400`, aur hamare code mein iski wajah kya hai?

---

### Answers

1. **Answer 1:** Accept karega (`return nil`). Kyunki JSON mein trailing whitespace valid hoti hai aur second `dec.Decode(&extra)` whitespace skip karke seedha `io.EOF` return karta hai (`!errors.Is(io.EOF, io.EOF)` false hota hai).
2. **Answer 2:** Taaki agar `json.Marshal` fail ho jaaye, toh abhi tak client ko koi HTTP status ya headers nahi gaye hote — caller ab cleanly `500` error response bhej sakta hai.
3. **Answer 3:** `413 Payload Too Large` return karega. Pehli baat `MaxBytesReader` 1 MB cross hote hi stream rok kar `*http.MaxBytesError` deta hai, aur `mapDecodeError` ke `switch` mein `case errors.As(err, &maxBytesErr)` sabse upar rakha gaya hai.
