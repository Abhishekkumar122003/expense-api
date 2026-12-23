# Step 3: `Expense` Model aur In-Memory `Store` (`sync.RWMutex` + Map)

## 1. Humne Kya Banaya Aur Production Backend Ko Iski Zaroorat Kyun Hai?

Is step mein humne `internal/expense/` package ke andar apne API ka data model aur concurrent-safe in-memory storage layer banaya hai:

1. **`internal/expense/model.go`**: `Expense` struct define kiya with `ID string`, `Title string`, `Amount int64` (paise mein), aur `CreatedAt time.Time`, saath mein JSON struct tags.
2. **`internal/expense/store.go`**: `Store` struct banaya jo `sync.RWMutex` aur `map[string]Expense` use karta hai, aur 4 core operations provide karta hai:
   - `Create(title, amount)`: unique random ID aur UTC timestamp ke saath expense save karta hai.
   - `Get(id)`: ek expense return karta hai, ya `ErrNotFound`.
   - `List()`: saare expenses return karta hai sorted by `CreatedAt` (oldest first).
   - `Delete(id)`: expense delete karta hai, ya `ErrNotFound`.

### Production backend ko iski zaroorat kyun hai?
- **Money as `int64` (Paise) instead of `float64`**: Floating-point numbers binary mein exact decimal store nahi kar paate (e.g., `0.1 + 0.2` in float `0.30000000000000004` ban jaata hai). Paiso ke calculation mein integer paise (`10050` = ₹100.50) use karna production fintech standard hai taaki rounding bugs kabhi na aayein.
- **Concurrency safety (`sync.RWMutex`)**: Go ka `net/http` server har incoming request ko ek alag goroutine mein chalata hai. Normal Go `map` concurrent read/write ke liye safe nahi hota — agar ek request likh rahi ho aur doosri padh rahi ho, toh poora program crash ho jaata hai (`fatal error: concurrent map read and map write`). `sync.RWMutex` multiple readers ko ek saath allow karta hai, aur writer ko exclusive lock deta hai.
- **Deterministic sorting (`List`)**: Go mein `map` iteration order jaan-bujhkar randomized hota hai. Agar aap map seedha loop karke return kar dein, toh har refresh par list ka order badal jayega. `CreatedAt` se sort karne par API response predictable rehta hai.

---

## 2. Har File Ka Full Code Aur Line-by-Line Explanation

### File 1: `internal/expense/model.go`

```go
package expense

import "time"

// Expense represents a single expense entry.
type Expense struct {
	ID        string    `json:"id"`
	Title     string    `json:"title"`
	Amount    int64     `json:"amount"` // stored in paise
	CreatedAt time.Time `json:"created_at"`
}
```

#### Line-by-line Explanation (`internal/expense/model.go`)

- **Line 1:** `package expense`
  - **What it does:** Is file ko `expense` package ka hissa declare karta hai.
  - **Syntax:** `package <directory-name>`.
  - **Why it is written that way:** Go convention ke hisaab se `internal/expense/` directory ke andar ki files ka package name `expense` hota hai.
- **Line 2:** *(blank line)*
  - **What it does:** `package` aur `import` ko separate karta hai.
  - **Syntax:** Empty line.
  - **Why it is written that way:** Clean `gofmt` formatting ke liye.
- **Line 3:** `import "time"`
  - **What it does:** `time.Time` type use karne ke liye standard library ka `time` package import karta hai.
  - **Syntax:** `import "<pkg>"`.
  - **Why it is written that way:** Sirf ek import hai isliye single-line import bina parentheses use kiya.
- **Line 4:** *(blank line)*
  - **What it does:** Import aur comment/type declaration ko alag karta hai.
  - **Syntax:** Empty line.
  - **Why it is written that way:** Visual spacing ke liye.
- **Line 5:** `// Expense represents a single expense entry.`
  - **What it does:** `Expense` struct ka Go doc comment hai.
  - **Syntax:** `// <IdentifierName> ...`.
  - **Why it is written that way:** Go doc convention ke mutabik exported type ka comment uske naam (`Expense`) se shuru hona chahiye taaki `go doc` tools clean documentation dikha sakein.
- **Line 6:** `type Expense struct {`
  - **What it does:** `Expense` naam ka naya struct type define karna shuru karta hai.
  - **Syntax:** `type <Name> struct {`. Capital `E` matlab yeh struct doosre packages (jaise `cmd/api`) se accessible/exported hai.
  - **Why it is written that way:** Ek expense ke saare fields ko ek structured record mein group karne ke liye.
- **Line 7:** `	ID        string    `json:"id"``
  - **What it does:** `ID` field (`string` type) define karta hai aur JSON key `"id"` set karta hai.
  - **Syntax:** `<FieldName> <Type> `<tag>`` (`gofmt` columns ko spaces se align karta hai).
  - **Why it is written that way:** Go struct fields JSON export karne ke liye Capital (`ID`) hote hain, par JSON APIs lowercase `"id"` key use karti hain — struct tag woh mapping deta hai.
- **Line 8:** `	Title     string    `json:"title"``
  - **What it does:** Expense ka description/title field (`string`) aur JSON key `"title"` set karta hai.
  - **Syntax:** Struct field with JSON tag.
  - **Why it is written that way:** API consumers ko snake_case/lowercase JSON fields dene ke liye.
- **Line 9:** `	Amount    int64     `json:"amount"` // stored in paise`
  - **What it does:** Expense amount paise mein store karne ke liye 64-bit integer field (`int64`) aur inline comment define karta hai.
  - **Syntax:** `FieldName int64 `tag` // inline comment`.
  - **Why it is written that way:** `float64` mein decimal rounding bugs aate hain aur `int32` bade amounts par overflow ho sakta hai; `int64` paise store karne ke liye accurate aur safe hai.
- **Line 10:** `	CreatedAt time.Time `json:"created_at"``
  - **What it does:** Expense creation timestamp (`time.Time`) aur JSON key `"created_at"` set karta hai.
  - **Syntax:** Package-qualified struct type `time.Time` with JSON tag.
  - **Why it is written that way:** `encoding/json` `time.Time` ko automatically RFC 3339 format (jaise `"2026-12-24T01:20:00Z"`) mein serialize karta hai, aur `created_at` snake_case REST convention follow karta hai.
- **Line 11:** `}`
  - **What it does:** `Expense` struct definition ko band karta hai.
  - **Syntax:** Closing brace `}`.
  - **Why it is written that way:** Struct block complete karne ke liye.

---

### File 2: `internal/expense/store.go`

```go
package expense

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"slices"
	"strings"
	"sync"
	"time"
)

// ErrNotFound is returned when an expense with the given ID does not exist.
var ErrNotFound = errors.New("expense not found")

// Store keeps expenses in memory and is safe for concurrent use.
type Store struct {
	mu    sync.RWMutex
	items map[string]Expense
}

// NewStore creates an initialized in-memory expense Store.
func NewStore() *Store {
	return &Store{
		items: make(map[string]Expense),
	}
}

// Create generates a unique ID and timestamp, stores the new expense, and returns it.
func (s *Store) Create(title string, amount int64) (Expense, error) {
	id, err := newID()
	if err != nil {
		return Expense{}, err
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	exp := Expense{
		ID:        id,
		Title:     title,
		Amount:    amount,
		CreatedAt: time.Now().UTC(),
	}
	s.items[exp.ID] = exp
	return exp, nil
}

// Get returns a single expense by ID, or ErrNotFound if it does not exist.
func (s *Store) Get(id string) (Expense, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	exp, ok := s.items[id]
	if !ok {
		return Expense{}, ErrNotFound
	}
	return exp, nil
}

// List returns all stored expenses sorted by CreatedAt (oldest first).
func (s *Store) List() []Expense {
	s.mu.RLock()
	items := make([]Expense, 0, len(s.items))
	for _, exp := range s.items {
		items = append(items, exp)
	}
	s.mu.RUnlock()

	slices.SortFunc(items, func(a, b Expense) int {
		if c := a.CreatedAt.Compare(b.CreatedAt); c != 0 {
			return c
		}
		return strings.Compare(a.ID, b.ID)
	})
	return items
}

// Delete removes an expense by ID, or returns ErrNotFound if it does not exist.
func (s *Store) Delete(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if _, ok := s.items[id]; !ok {
		return ErrNotFound
	}
	delete(s.items, id)
	return nil
}

func newID() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(b[:]), nil
}
```

#### Line-by-line Explanation (`internal/expense/store.go`)

- **Line 1:** `package expense`
  - **What it does:** Is file ko `expense` package mein rakhta hai (isliye `model.go` ke `Expense` type ko seedha bina prefix use kar sakta hai).
  - **Syntax:** `package <name>`.
  - **Why it is written that way:** Same folder ke andar saari `.go` files ka package name identical hona zaroori hai.
- **Line 2:** *(blank line)*
  - **What it does:** Package declaration aur imports ko separate karta hai.
  - **Syntax:** Empty line.
  - **Why it is written that way:** Standard Go layout.
- **Line 3:** `import (`
  - **What it does:** Multi-package import block start karta hai.
  - **Syntax:** `import (`.
  - **Why it is written that way:** 7 standard packages cleanly group karne ke liye.
- **Line 4:** `	"crypto/rand"`
  - **What it does:** Cryptographically secure random bytes generator import karta hai.
  - **Syntax:** Import path string `"crypto/rand"`.
  - **Why it is written that way:** Concurrent requests par bina collision aur bina guessable sequence ke unique IDs banane ke liye (`math/rand` predictable hota hai, `crypto/rand` unpredictable).
- **Line 5:** `	"encoding/hex"`
  - **What it does:** Raw random bytes ko URL-safe hexadecimal string (`0-9a-f`) mein convert karne ka package import karta hai.
  - **Syntax:** Import path `"encoding/hex"`.
  - **Why it is written that way:** Raw binary bytes URLs (`/v1/expenses/{id}`) aur JSON mein valid strings nahi hote; hex encoding clean ASCII ID banata hai.
- **Line 6:** `	"errors"`
  - **What it does:** Sentinel errors (`errors.New`) banane ka package import karta hai.
  - **Syntax:** Import path `"errors"`.
  - **Why it is written that way:** `ErrNotFound` define karne ke liye taaki callers `errors.Is(err, expense.ErrNotFound)` check kar sakein.
- **Line 7:** `	"slices"`
  - **What it does:** Go 1.21+ ka generic slice sorting package import karta hai.
  - **Syntax:** Import path `"slices"`.
  - **Why it is written that way:** `slices.SortFunc` type-safe aur `sort.Slice` se zyada fast hai (no `reflect` overhead).
- **Line 8:** `	"strings"`
  - **What it does:** String comparison helper (`strings.Compare`) ke liye package import karta hai.
  - **Syntax:** Import path `"strings"`.
  - **Why it is written that way:** Agar do expenses ka `CreatedAt` exact same nanosecond par aaye, toh `ID` se deterministic tie-breaking karne ke liye.
- **Line 9:** `	"sync"`
  - **What it does:** Synchronization primitives (`sync.RWMutex`) import karta hai.
  - **Syntax:** Import path `"sync"`.
  - **Why it is written that way:** Map ko concurrent goroutines se protect karne ke liye.
- **Line 10:** `	"time"`
  - **What it does:** Timestamp generation aur comparison ke liye `time` package import karta hai.
  - **Syntax:** Import path `"time"`.
  - **Why it is written that way:** `time.Now().UTC()` aur `a.CreatedAt.Compare(b.CreatedAt)` use karne ke liye.
- **Line 11:** `)`
  - **What it does:** Import block close karta hai.
  - **Syntax:** Closing parenthesis `)`.
  - **Why it is written that way:** Import block complete karne ke liye.
- **Line 12:** *(blank line)*
  - **What it does:** Imports aur package-level variables ko alag karta hai.
  - **Syntax:** Empty line.
  - **Why it is written that way:** Visual clarity.
- **Line 13:** `// ErrNotFound is returned when an expense with the given ID does not exist.`
  - **What it does:** `ErrNotFound` variable ka doc comment.
  - **Syntax:** `// ErrNotFound ...`.
  - **Why it is written that way:** Callers ko clear documentation dene ke liye.
- **Line 14:** `var ErrNotFound = errors.New("expense not found")`
  - **What it does:** Ek exported sentinel error value banata hai jab requested expense ID map mein nahi milti.
  - **Syntax:** `var <Name> = errors.New("<lowercase message>")`.
  - **Why it is written that way:** Step 5 ke handlers `errors.Is(err, expense.ErrNotFound)` check karke easily decide kar payenge ki `404 Not Found` bhejna hai ya `500 Internal Server Error`.
- **Line 15:** *(blank line)*
  - **What it does:** Error var aur `Store` struct ke beech spacing.
  - **Syntax:** Empty line.
  - **Why it is written that way:** Readability ke liye.
- **Line 16:** `// Store keeps expenses in memory and is safe for concurrent use.`
  - **What it does:** `Store` struct ka doc comment.
  - **Syntax:** `// Store ...`.
  - **Why it is written that way:** Thread-safety contract document karne ke liye.
- **Line 17:** `type Store struct {`
  - **What it does:** Exported `Store` struct define karta hai.
  - **Syntax:** `type Store struct {`.
  - **Why it is written that way:** Mutex aur map ko ek saath encapsulate karne ke liye taaki bahar ka code bina lock ke map access na kar sake.
- **Line 18:** `	mu    sync.RWMutex`
  - **What it does:** Unexported read-write mutex field `mu` declare karta hai.
  - **Syntax:** `<fieldName> sync.RWMutex` (small `m` matlab package-private).
  - **Why it is written that way:** `sync.RWMutex` ka zero value valid (unlocked) hota hai aur yeh `items` map ko race conditions se bachata hai.
- **Line 19:** `	items map[string]Expense`
  - **What it does:** Unexported map field declare karta hai jo expense ID (`string`) ko `Expense` value par map karta hai.
  - **Syntax:** `map[<KeyType>]<ValueType>`.
  - **Why it is written that way:** `*Expense` pointer rakhne ke bajaye `Expense` value rakhne se caller ko copy milti hai, toh caller lock ke bahar data mutate karke race condition create nahi kar sakta!
- **Line 20:** `}`
  - **What it does:** `Store` struct definition close karta hai.
  - **Syntax:** Closing brace `}`.
  - **Why it is written that way:** Struct block end karne ke liye.
- **Line 21:** *(blank line)*
  - **What it does:** Struct aur constructor function ko separate karta hai.
  - **Syntax:** Empty line.
  - **Why it is written that way:** Clean structure.
- **Line 22:** `// NewStore creates an initialized in-memory expense Store.`
  - **What it does:** `NewStore` function ka doc comment.
  - **Syntax:** `// NewStore ...`.
  - **Why it is written that way:** Go doc standard.
- **Line 23:** `func NewStore() *Store {`
  - **What it does:** `Store` ka constructor function declare karta hai jo initialized `*Store` pointer return karta hai.
  - **Syntax:** `func NewStore() *Store {`.
  - **Why it is written that way:** Go mein `Store` mein `sync.RWMutex` hai (jise copy nahi karna chahiye) aur `items` map initialize hona zaroori hai — `*Store` pointer return karna idiomatic hai.
- **Line 24:** `	return &Store{`
  - **What it does:** Heap par naya `Store` struct banakar uska address (`*Store`) return karna shuru karta hai.
  - **Syntax:** `return &StructType{`.
  - **Why it is written that way:** Ek single shared `Store` instance ko saare HTTP handlers use karenge.
- **Line 25:** `		items: make(map[string]Expense),`
  - **What it does:** `items` map ko empty initialized map banata hai (`nil` nahi).
  - **Syntax:** `make(map[K]V)`.
  - **Why it is written that way:** Go mein `nil` map par write (`s.items[id] = exp`) runtime panic deta hai! `make` use karne se map ready-to-write rehta hai.
- **Lines 26–27:** `	}` aur `}`
  - **What it does:** Line 26 `&Store{...}` literal ko aur Line 27 `NewStore` function ko band karta hai.
  - **Syntax:** Closing braces `}`.
  - **Why it is written that way:** Composite literal aur function close karne ke liye.
- **Line 28:** *(blank line)*
  - **What it does:** `NewStore` aur `Create` ke beech gap deta hai.
  - **Syntax:** Empty line.
  - **Why it is written that way:** Visual separation.
- **Line 29:** `// Create generates a unique ID and timestamp, stores the new expense, and returns it.`
  - **What it does:** `Create` method ka doc comment.
  - **Syntax:** `// Create ...`.
  - **Why it is written that way:** Method behavior clear karne ke liye.
- **Line 30:** `func (s *Store) Create(title string, amount int64) (Expense, error) {`
  - **What it does:** `*Store` par `Create` method define karta hai jo `title` aur `amount` lekar `(Expense, error)` return karta hai.
  - **Syntax:** Pointer receiver method `func (receiver *Type) MethodName(params) (returns) {`.
  - **Why it is written that way:** Pointer receiver `(s *Store)` zaroori hai kyunki hum `s.mu` lock use kar rahe hain (`sync.RWMutex` ko kabhi value se copy nahi karna chahiye).
- **Line 31:** `	id, err := newID()`
  - **What it does:** Lock lene se pehle ek unique random ID generate karta hai.
  - **Syntax:** Multiple return assignment `id, err := newID()`.
  - **Why it is written that way:** Random bytes generate karna lock ke bahar karne se write lock ka hold time kam rehta hai (better concurrency).
- **Line 32:** `	if err != nil {`
  - **What it does:** Check karta hai ki ID generation mein error toh nahi aaya.
  - **Syntax:** Standard Go error check `if err != nil {`.
  - **Why it is written that way:** Fail safely: agar entropy read fail ho toh map mein corrupt data nahi daalte.
- **Line 33:** `		return Expense{}, err`
  - **What it does:** Zero-value `Expense{}` aur error caller ko return karta hai.
  - **Syntax:** `return StructType{}, err`.
  - **Why it is written that way:** Go convention ke hisaab se error case mein valid value ki jagah zero value (`Expense{}`) return karte hain.
- **Line 34:** `	}`
  - **What it does:** Error `if` block band karta hai.
  - **Syntax:** Closing brace `}`.
  - **Why it is written that way:** Block close karne ke liye.
- **Line 35:** *(blank line)*
  - **What it does:** ID generation aur critical section (lock) ke beech separation deta hai.
  - **Syntax:** Empty line.
  - **Why it is written that way:** Readability ke liye.
- **Line 36:** `	s.mu.Lock()`
  - **What it does:** Exclusive write lock acquire karta hai; jab tak yeh locked hai koi aur reader ya writer map access nahi kar sakta.
  - **Syntax:** Method call `s.mu.Lock()`.
  - **Why it is written that way:** Map mein likhne ja rahe hain, isliye `RLock()` nahi balki exclusive `Lock()` chahiye.
- **Line 37:** `	defer s.mu.Unlock()`
  - **What it does:** Schedule karta hai ki `Create` return hone se theek pehle `s.mu.Unlock()` zaroor chale.
  - **Syntax:** `defer <call>`.
  - **Why it is written that way:** `Lock()` ke theek neeche `defer Unlock()` likhne se future edits mein koi early return ya panic hone par bhi lock stuck (deadlock) nahi hota.
- **Line 38:** *(blank line)*
  - **What it does:** Lock setup aur expense creation logic ko alag karta hai.
  - **Syntax:** Empty line.
  - **Why it is written that way:** Clean layout.
- **Line 39:** `	exp := Expense{`
  - **What it does:** Naya `Expense` struct value construct karna shuru karta hai.
  - **Syntax:** Short declaration `exp := Expense{`.
  - **Why it is written that way:** Named fields use karne se code readable aur future field additions ke liye safe rehta hai.
- **Line 40:** `		ID:        id,`
  - **What it does:** Generated `id` assign karta hai.
  - **Syntax:** Struct field assignment `ID: id,`.
  - **Why it is written that way:** Har expense ki unique key set karne ke liye.
- **Line 41:** `		Title:     title,`
  - **What it does:** Input `title` assign karta hai.
  - **Syntax:** `Title: title,`.
  - **Why it is written that way:** User ka diya hua expense title store karne ke liye.
- **Line 42:** `		Amount:    amount,`
  - **What it does:** Input `amount` (paise) assign karta hai.
  - **Syntax:** `Amount: amount,`.
  - **Why it is written that way:** Exact integer paise store karne ke liye.
- **Line 43:** `		CreatedAt: time.Now().UTC(),`
  - **What it does:** Current server time ko UTC timezone mein capture karke `CreatedAt` mein rakhta hai.
  - **Syntax:** Chained call `time.Now().UTC()`.
  - **Why it is written that way:** Server chahe India (IST) mein chale ya US mein, backends hamesha timestamps UTC mein store karte hain taaki timezone bugs aur sorting mismatches na hon. Aur lock ke andar `time.Now()` lene se concurrent creates ka timestamp order consistent rehta hai.
- **Line 44:** `	}`
  - **What it does:** `Expense` struct literal close karta hai.
  - **Syntax:** Closing brace `}`.
  - **Why it is written that way:** Struct creation complete karne ke liye.
- **Line 45:** `	s.items[exp.ID] = exp`
  - **What it does:** Map mein `exp.ID` key par `exp` store karta hai.
  - **Syntax:** Map write `m[key] = value`.
  - **Why it is written that way:** O(1) lookup aur delete support karne ke liye ID key use ki hai.
- **Line 46:** `	return exp, nil`
  - **What it does:** Created `Expense` copy aur `nil` error return karta hai (aur `defer s.mu.Unlock()` lock release kar deta hai).
  - **Syntax:** `return val, nil`.
  - **Why it is written that way:** Caller ko server-generated `ID` aur `CreatedAt` ke saath complete record mil sake.
- **Line 47:** `}`
  - **What it does:** `Create` method ko band karta hai.
  - **Syntax:** Closing brace `}`.
  - **Why it is written that way:** Method end karne ke liye.
- **Line 48:** *(blank line)*
  - **What it does:** `Create` aur `Get` ke beech gap deta hai.
  - **Syntax:** Empty line.
  - **Why it is written that way:** Visual clarity.
- **Line 49:** `// Get returns a single expense by ID, or ErrNotFound if it does not exist.`
  - **What it does:** `Get` method ka doc comment.
  - **Syntax:** `// Get ...`.
  - **Why it is written that way:** Contract explain karne ke liye.
- **Line 50:** `func (s *Store) Get(id string) (Expense, error) {`
  - **What it does:** `id` ke base par single expense read karne ka method define karta hai.
  - **Syntax:** Pointer receiver method returning `(Expense, error)`.
  - **Why it is written that way:** Missing ID aur found ID ko cleanly separate karne ke liye `(Expense, error)` pattern use hota hai.
- **Line 51:** `	s.mu.RLock()`
  - **What it does:** Shared read lock acquire karta hai.
  - **Syntax:** `s.mu.RLock()`.
  - **Why it is written that way:** `Get` sirf map read karta hai, likhta nahi — `RLock()` ek saath kai `Get`/`List` requests ko parallel chalne deta hai, bas `Create`/`Delete` ke time wait karta hai.
- **Line 52:** `	defer s.mu.RUnlock()`
  - **What it does:** Method exit hote waqt read lock release karna ensure karta hai.
  - **Syntax:** `defer s.mu.RUnlock()`.
  - **Why it is written that way:** Dono return paths (found aur not-found) par automatic unlock ke liye.
- **Line 53:** *(blank line)*
  - **What it does:** Lock setup aur map lookup ko separate karta hai.
  - **Syntax:** Empty line.
  - **Why it is written that way:** Readability.
- **Line 54:** `	exp, ok := s.items[id]`
  - **What it does:** Map se `id` lookup karta hai aur `ok` boolean mein batata hai ki key mili ya nahi.
  - **Syntax:** Go "comma-ok" idiom: `val, ok := m[key]`.
  - **Why it is written that way:** Agar sirf `exp := s.items[id]` likhte, toh key na milne par bhi Go zero-value `Expense{}` de deta aur error pata nahi chalta. `ok` unambiguously batata hai ki key exist karti hai ya nahi.
- **Line 55:** `	if !ok {`
  - **What it does:** Check karta hai ki expense map mein nahi mila (`ok == false`).
  - **Syntax:** `if !ok {`.
  - **Why it is written that way:** Missing item par error return karne ke liye.
- **Line 56:** `		return Expense{}, ErrNotFound`
  - **What it does:** Empty `Expense{}` aur `ErrNotFound` return karta hai.
  - **Syntax:** `return Expense{}, ErrNotFound`.
  - **Why it is written that way:** Handler `errors.Is(err, expense.ErrNotFound)` se `404` bhej sake.
- **Line 57:** `	}`
  - **What it does:** `if !ok` block band karta hai.
  - **Syntax:** Closing brace `}`.
  - **Why it is written that way:** Block end karne ke liye.
- **Line 58:** `	return exp, nil`
  - **What it does:** Mila hua `Expense` value aur `nil` error return karta hai.
  - **Syntax:** `return exp, nil`.
  - **Why it is written that way:** Happy-path result return karne ke liye.
- **Line 59:** `}`
  - **What it does:** `Get` method band karta hai.
  - **Syntax:** Closing brace `}`.
  - **Why it is written that way:** Method end karne ke liye.
- **Line 60:** *(blank line)*
  - **What it does:** `Get` aur `List` ke beech separation.
  - **Syntax:** Empty line.
  - **Why it is written that way:** Visual clarity.
- **Line 61:** `// List returns all stored expenses sorted by CreatedAt (oldest first).`
  - **What it does:** `List` method ka doc comment (sorting order explicitly batata hai).
  - **Syntax:** `// List ...`.
  - **Why it is written that way:** Caller ko pata rahe ki list ascending `CreatedAt` order mein aayegi.
- **Line 62:** `func (s *Store) List() []Expense {`
  - **What it does:** Saare expenses ka slice return karne wala method define karta hai.
  - **Syntax:** `func (s *Store) List() []Expense {`.
  - **Why it is written that way:** In-memory read fail nahi hoti, isliye error return ki zaroorat nahi hai — bas slice `[]Expense` return hota hai.
- **Line 63:** `	s.mu.RLock()`
  - **What it does:** Map iterate karne ke liye read lock leta hai.
  - **Syntax:** `s.mu.RLock()`.
  - **Why it is written that way:** Iteration ke dauran koi writer map modify na kare.
- **Line 64:** `	items := make([]Expense, 0, len(s.items))`
  - **What it does:** Length `0` aur capacity `len(s.items)` ke saath ek pre-allocated non-nil slice banata hai.
  - **Syntax:** `make([]T, len, cap)`.
  - **Why it is written that way:** Do bade fayde: (1) exact capacity dene se `append` ke dauran baar-baar memory reallocate nahi hoti, aur (2) agar store empty ho (`len == 0`), toh `items` ek empty slice (`[]Expense{}`) rehta hai, `nil` nahi — jo JSON mein `null` ke bajaye `[]` serialize hota hai!
- **Line 65:** `	for _, exp := range s.items {`
  - **What it does:** Map ke har expense par loop chalata hai (key `_` ignore karke sirf value `exp` leta hai).
  - **Syntax:** `for _, val := range mapVar {`.
  - **Why it is written that way:** Saare stored expenses ko slice mein copy karne ke liye.
- **Line 66:** `		items = append(items, exp)`
  - **What it does:** Har `exp` copy ko `items` slice ke end mein add karta hai.
  - **Syntax:** Built-in `append(slice, elem)`.
  - **Why it is written that way:** Map ka snapshot slice mein collect karne ke liye.
- **Line 67:** `	}`
  - **What it does:** `for range` loop band karta hai.
  - **Syntax:** Closing brace `}`.
  - **Why it is written that way:** Loop end karne ke liye.
- **Line 68:** `	s.mu.RUnlock()`
  - **What it does:** Map copy hote hi read lock turant release kar deta hai (sorting se pehle!).
  - **Syntax:** `s.mu.RUnlock()`.
  - **Why it is written that way:** `items` ab hamari local slice copy hai jise koi aur goroutine touch nahi kar sakti. Sorting lock ke bahar karne se `Create`/`Delete` requests ko sort complete hone ka wait nahi karna padta!
- **Line 69:** *(blank line)*
  - **What it does:** Snapshot copy section aur sorting section ko separate karta hai.
  - **Syntax:** Empty line.
  - **Why it is written that way:** Readability ke liye.
- **Line 70:** `	slices.SortFunc(items, func(a, b Expense) int {`
  - **What it does:** `items` slice ko custom comparator function ke base par sort karta hai (`negative` = `a` before `b`, `0` = equal, `positive` = `a` after `b`).
  - **Syntax:** `slices.SortFunc(slice, func(a, b T) int { ... })`.
  - **Why it is written that way:** `CreatedAt` ke base par chronological order (oldest first) guarantee karne ke liye.
- **Line 71:** `		if c := a.CreatedAt.Compare(b.CreatedAt); c != 0 {`
  - **What it does:** `a.CreatedAt` aur `b.CreatedAt` ko compare karta hai (`-1`, `0`, ya `+1`) aur agar barabar nahi hain (`c != 0`) toh block mein jaata hai.
  - **Syntax:** `if init; cond {` calling `time.Time.Compare`.
  - **Why it is written that way:** `time.Time` ko direct `<` se compare nahi kar sakte, aur `a.CreatedAt.Compare(b.CreatedAt)` monotonic clock differences aur timezones ko safely handle karta hai.
- **Line 72:** `			return c`
  - **What it does:** Timestamp comparison result (`-1` ya `+1`) comparator se return karta hai.
  - **Syntax:** `return c`.
  - **Why it is written that way:** Jab timestamps alag hon, toh purana expense pehle aaye (`a < b` par `-1`).
- **Line 73:** `		}`
  - **What it does:** `if c != 0` block band karta hai.
  - **Syntax:** Closing brace `}`.
  - **Why it is written that way:** Block end karne ke liye.
- **Line 74:** `		return strings.Compare(a.ID, b.ID)`
  - **What it does:** Agar dono expenses ka `CreatedAt` bilkul same nanosecond par ho (`c == 0`), toh unki `ID` compare karke order fix karta hai.
  - **Syntax:** `return strings.Compare(a.ID, b.ID)`.
  - **Why it is written that way:** High concurrency mein (jaise Step 8 ke 50 parallel POSTs) do creates ko same timestamp mil sakta hai; tie-breaker se `List()` output hamesha deterministic rehta hai.
- **Line 75:** `	})`
  - **What it does:** Anonymous comparator function aur `slices.SortFunc(...)` call ko band karta hai.
  - **Syntax:** `})` (closing brace of func literal + closing paren of `SortFunc`).
  - **Why it is written that way:** Sort call complete karne ke liye.
- **Line 76:** `	return items`
  - **What it does:** Sorted `items` slice return karta hai.
  - **Syntax:** `return items`.
  - **Why it is written that way:** Caller ko sorted snapshot dene ke liye.
- **Line 77:** `}`
  - **What it does:** `List` method band karta hai.
  - **Syntax:** Closing brace `}`.
  - **Why it is written that way:** Method end karne ke liye.
- **Line 78:** *(blank line)*
  - **What it does:** `List` aur `Delete` ke beech spacing.
  - **Syntax:** Empty line.
  - **Why it is written that way:** Clean layout.
- **Line 79:** `// Delete removes an expense by ID, or returns ErrNotFound if it does not exist.`
  - **What it does:** `Delete` method ka doc comment.
  - **Syntax:** `// Delete ...`.
  - **Why it is written that way:** Return behavior document karne ke liye.
- **Line 80:** `func (s *Store) Delete(id string) error {`
  - **What it does:** `id` wale expense ko delete karne ka method define karta hai; `error` return karta hai.
  - **Syntax:** `func (s *Store) Delete(id string) error {`.
  - **Why it is written that way:** Step 5 ke `DELETE /v1/expenses/{id}` handler ko pata hona chahiye ki item delete hua (`204`) ya mila hi nahi (`404`).
- **Line 81:** `	s.mu.Lock()`
  - **What it does:** Exclusive write lock leta hai.
  - **Syntax:** `s.mu.Lock()`.
  - **Why it is written that way:** `delete(...)` map ko modify karta hai, isliye write lock zaroori hai.
- **Line 82:** `	defer s.mu.Unlock()`
  - **What it does:** Return hone se pehle write lock unlock karta hai.
  - **Syntax:** `defer s.mu.Unlock()`.
  - **Why it is written that way:** `ErrNotFound` aur `nil` dono return paths par lock release ho jaaye.
- **Line 83:** *(blank line)*
  - **What it does:** Lock setup aur existence check ko separate karta hai.
  - **Syntax:** Empty line.
  - **Why it is written that way:** Readability.
- **Line 84:** `	if _, ok := s.items[id]; !ok {`
  - **What it does:** Check karta hai ki `id` map mein exist karti hai ya nahi (value `_` ignore karke sirf `ok` check kiya).
  - **Syntax:** `if _, ok := m[key]; !ok {`.
  - **Why it is written that way:** Go ka built-in `delete(m, id)` missing key par silent no-op hota hai (kuch return nahi karta). REST API mein missing ID par `404` dene ke liye pehle check karna zaroori hai.
- **Line 85:** `		return ErrNotFound`
  - **What it does:** Agar key nahi mili toh `ErrNotFound` return karta hai.
  - **Syntax:** `return ErrNotFound`.
  - **Why it is written that way:** Handler `404 Not Found` bhej sake.
- **Line 86:** `	}`
  - **What it does:** `if` block band karta hai.
  - **Syntax:** Closing brace `}`.
  - **Why it is written that way:** Block end karne ke liye.
- **Line 87:** `	delete(s.items, id)`
  - **What it does:** Built-in `delete` function se `s.items` map mein se `id` entry hata deta hai.
  - **Syntax:** `delete(map, key)`.
  - **Why it is written that way:** Go map se key remove karne ka standard built-in tareeqa.
- **Line 88:** `	return nil`
  - **What it does:** Success indicate karne ke liye `nil` error return karta hai.
  - **Syntax:** `return nil`.
  - **Why it is written that way:** Delete safal raha.
- **Line 89:** `}`
  - **What it does:** `Delete` method band karta hai.
  - **Syntax:** Closing brace `}`.
  - **Why it is written that way:** Method end karne ke liye.
- **Line 90:** *(blank line)*
  - **What it does:** Exported methods aur private helper `newID` ke beech gap deta hai.
  - **Syntax:** Empty line.
  - **Why it is written that way:** File organization clear rahe.
- **Line 91:** `func newID() (string, error) {`
  - **What it does:** Unexported helper function `newID` declare karta hai jo random hex ID string banata hai.
  - **Syntax:** `func newID() (string, error) {` (lowercase `n` matlab package-private).
  - **Why it is written that way:** ID generation logic ek chhote single-purpose helper mein alag rakhne se `Create` clean rehta hai.
- **Line 92:** `	var b [16]byte`
  - **What it does:** Stack par 16 bytes (128 bits) ka fixed-size array `b` allocate karta hai.
  - **Syntax:** `var <name> [<size>]<type>`.
  - **Why it is written that way:** 16 bytes (128 bits) UUID-level uniqueness dete hain aur fixed array stack par fast allocate hota hai.
- **Line 93:** `	if _, err := rand.Read(b[:]); err != nil {`
  - **What it does:** Array `b` ko slice view `b[:]` banakar `crypto/rand.Read` se 16 cryptographically random bytes se bharta hai.
  - **Syntax:** `b[:]` array ko `[]byte` slice mein convert karta hai kyunki `rand.Read` slice expect karta hai.
  - **Why it is written that way:** OS entropy pool se unpredictable random bytes padhne ke liye, aur rare system error check karne ke liye.
- **Line 94:** `		return "", err`
  - **What it does:** Error aane par empty string aur error return karta hai.
  - **Syntax:** `return "", err`.
  - **Why it is written that way:** Caller (`Create`) ko error propagate karne ke liye.
- **Line 95:** `	}`
  - **What it does:** `if` block band karta hai.
  - **Syntax:** Closing brace `}`.
  - **Why it is written that way:** Block close karne ke liye.
- **Line 96:** `	return hex.EncodeToString(b[:]), nil`
  - **What it does:** 16 random bytes ko 32-character hexadecimal string mein convert karke `nil` error ke saath return karta hai.
  - **Syntax:** `hex.EncodeToString(src []byte) string`.
  - **Why it is written that way:** URL-friendly aur printable ASCII ID dene ke liye (jaise `"9f2c8b..."`).
- **Line 97:** `}`
  - **What it does:** `newID` function ko band karta hai.
  - **Syntax:** Closing brace `}`.
  - **Why it is written that way:** Function complete karne ke liye.

---

## 3. Naye Go Concepts (Chhote Separate Examples Ke Saath)

### Concept 1: Struct Tags (`json:"..."`)
Struct tags backticks mein likhi metadata strings hoti hain jinhe `encoding/json` jaise packages reflection se padhkar JSON field names decide karte hain.
```go
type User struct {
	FullName string `json:"full_name"` // JSON mein "full_name" banega
}
```

### Concept 2: Money as `int64` (Paise), Not `float64`
Floating-point numbers binary fractions hote hain jo exact decimal paise nahi dikha paate; integer paise exact hote hain.
```go
var a float64 = 0.1 + 0.2      // 0.30000000000000004 (approx!)
var paise int64 = 10 + 20      // 30 exact paise
```

### Concept 3: `sync.RWMutex` (`RLock` vs `Lock`) aur `defer`
`RWMutex` mein multiple `RLock()` ek saath chal sakte hain, par `Lock()` akele exclusive chalta hai. `defer` function return hone se theek pehle unlock chalana guarantee karta hai.
```go
type Counter struct {
	mu sync.RWMutex
	n  int
}

func (c *Counter) Inc() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.n++
}

func (c *Counter) Value() int {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.n
}
```

### Concept 4: `make(map[K]V)` aur Comma-Ok Lookup (`val, ok`)
Go mein uninitialized map `nil` hota hai — uspar read safe hai, par write karne par panic hota hai! `make` se initialize karna zaroori hai.
```go
m := make(map[string]int)
m["tea"] = 1500

price, ok := m["coffee"] // price = 0, ok = false
if !ok {
	println("coffee not found")
}
```

### Concept 5: Sentinel Errors (`errors.New`) aur `errors.Is`
Fixed error values package level par define karke callers ko clean branch logic dene diya jaata hai.
```go
var ErrEmpty = errors.New("empty")

func check(s string) error {
	if s == "" {
		return ErrEmpty
	}
	return nil
}
// Caller: if errors.Is(err, ErrEmpty) { ... }
```

### Concept 6: `slices.SortFunc` aur `time.Time.Compare`
`slices.SortFunc` custom comparator function se slice ko in-place sort karta hai (`< 0` matlab `a` pehle aayega).
```go
nums := []int{30, 10, 20}
slices.SortFunc(nums, func(a, b int) int {
	return cmp.Compare(a, b) // [10, 20, 30]
})
```

---

## 4. Data / Execution Flow (Package Ke Andar Data Kaise Move Hota Hai)

Abhi Step 3 mein `internal/expense` standalone package hai (Step 5 mein HTTP handlers isse connect honge):

```text
Caller -> store := expense.NewStore()
   │      (allocates initialized map[string]Expense inside Store)
   │
   ├──► store.Create("Chai", 1500)
   │       1. newID() generates 32-char hex string (outside lock)
   │       2. s.mu.Lock() acquires exclusive write lock
   │       3. Expense{ID, Title, Amount, CreatedAt: UTC} saved in s.items[id]
   │       4. s.mu.Unlock() via defer -> returns Expense copy
   │
   ├──► store.Get(id)
   │       1. s.mu.RLock() acquires shared read lock
   │       2. exp, ok := s.items[id]
   │       3. Missing -> ErrNotFound | Found -> copy of Expense
   │       4. s.mu.RUnlock() via defer
   │
   ├──► store.List()
   │       1. s.mu.RLock() -> pre-allocates []Expense -> copies map values
   │       2. s.mu.RUnlock() IMMEDIATELY before sorting!
   │       3. slices.SortFunc sorts by CreatedAt (tie-break by ID)
   │       4. Returns sorted []Expense (empty []Expense{} if store empty)
   │
   └──► store.Delete(id)
           1. s.mu.Lock() acquires exclusive write lock
           2. Checks ok := s.items[id]; missing -> ErrNotFound
           3. delete(s.items, id) -> s.mu.Unlock() via defer -> returns nil
```

---

## 5. Common Mistakes Aur Agar Important Line Hata Dein Toh Kya Tootega?

### Common Beginner Mistakes
1. **`NewStore()` ke bajaye `&Store{}` use kar lena:**
   Agar `items: make(map[string]Expense)` initialize nahi hua, toh pehle `Create` par hi program crash hoga: `panic: assignment to entry in nil map`.
2. **Mutex ko value receiver `(s Store)` par use karna:**
   `func (s Store) Create(...)` likhne par Go har call par `Store` (aur uske andar ke `sync.RWMutex`) ki **copy** banata hai — locking bilkul kaam nahi karegi aur `go vet` error dega (`call of Create copies lock value`).
3. **`var items []Expense` (nil slice) return karna `List()` se:**
   Empty store par `var items []Expense` JSON mein `null` ban jaata hai (`null`), jabki `make([]Expense, 0, len(s.items))` JSON mein clean `[]` banata hai!
4. **Concurrent requests bina mutex ke chalana:**
   Locally ek-ek `curl` par sab theek lagta hai, par load aate hi server crash hota hai (`fatal error: concurrent map read and map write`).

### Agar Important Line Hata Dein Toh Kya Tootega?
- **Line 25 (`items: make(map[string]Expense)`) hata dein:**
  `NewStore().Create(...)` line 45 par turant panic karega (`assignment to entry in nil map`).
- **Lines 36–37 (`s.mu.Lock()` / `defer s.mu.Unlock()`) ya Lines 51–52 (`RLock`) hata dein:**
  Concurrent `Create` + `Get` + `List` par data race hogi (`go test -race` fail karega aur runtime par concurrent map panic aa sakta hai).
- **Line 68 (`s.mu.RUnlock()`) hata dein (bina `defer` ke):**
  `List()` lock release hi nahi karega, aur agla `Create()` ya `Delete()` hamesha ke liye freeze (**deadlock**) ho jayega!
- **Lines 70–75 (`slices.SortFunc(...)`) hata dein:**
  `List()` har call par random order mein expenses return karega kyunki Go map iteration order intentionally randomized hota hai.
- **Lines 84–86 (`if _, ok := s.items[id]; !ok { return ErrNotFound }`) hata dein:**
  Non-existent ID delete karne par `Delete` silently `nil` return kar dega, aur Step 5 ka `DELETE /v1/expenses/{id}` `404` ke bajaye galat `204` bhej dega!

---

## 6. Is Step Ko Test Karne Ke Commands Aur Expected Output

1. **Formatting check:**
   ```bash
   gofmt -l .
   ```
   **Expected output:** *(kuch print nahi hoga, exit code 0)*

2. **Static analysis (`go vet` lock copying aur bugs check karta hai):**
   ```bash
   go vet ./...
   ```
   **Expected output:** *(kuch print nahi hoga, exit code 0)*

3. **Full module compile aur test check:**
   ```bash
   go build ./...
   go test ./...
   ```
   **Expected output (`go test ./...`):**
   ```text
   ?   	github.com/Abhishekkumar122003/expense-api/cmd/api	[no test files]
   ?   	github.com/Abhishekkumar122003/expense-api/internal/expense	[no test files]
   ```
   *(Abhi Step 3 mein koi `_test.go` file nahi hai — full `httptest` + `-race` tests Step 8 mein likhenge; yahan `go test ./...` confirm karta hai ki `internal/expense` cleanly compile hota hai.)*

4. **Package documentation inspect karein (`go doc`):**
   ```bash
   go doc ./internal/expense
   ```
   **Expected output:** `Expense`, `ErrNotFound`, `Store`, `NewStore`, `Create`, `Get`, `List`, aur `Delete` ki exported signatures aur comments dikhenge.

---

## 7. Teen Practice Questions (Answers Neeche Hain)

1. **Question 1:** Agar `List()` mein hum `items := make([]Expense, 0, len(s.items))` ki jagah `var items []Expense` likh dein, toh empty store ko JSON mein serialize karne par kya output aayega aur frontend ke liye kya problem ho sakti hai?
2. **Question 2:** `Store` ke method receiver `(s *Store)` mein `*` (pointer) hatakar `(s Store)` kar dein toh `go vet ./...` kya warning/error dega aur kyun?
3. **Question 3:** `Store.items` ka type `map[string]Expense` hai, `map[string]*Expense` kyun nahi? Concurrency ke hisaab se kya farq padta hai?

---

### Answers

1. **Answer 1:** `var items []Expense` ki value `nil` hoti hai, jise `encoding/json` JSON `null` mein convert karta hai (`null`), jabki `make([]Expense, 0, len(s.items))` ek empty non-nil slice hai jo JSON `[]` banata hai. Frontend apps array methods (jaise `.map()` ya `.length`) lagate waqt `null` par crash ho sakti hain.
2. **Answer 2:** `go vet` error dega (`passes lock by value: Store contains sync.RWMutex`). Kyunki value receiver par method call karte waqt poora `Store` struct aur uska mutex copy ho jaata hai, jisse lock alag copy par lagta hai aur original map protect nahi hota.
3. **Answer 3:** `map[string]Expense` value store karne se `Get` aur `List` caller ko `Expense` ki ek independent copy dete hain. Agar pointer `*Expense` return karte, toh caller bina `s.mu.Lock()` liye map ke andar stored struct fields modify kar sakta tha, jo data race create karta.
