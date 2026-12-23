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
