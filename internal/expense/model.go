package expense

import "time"

// Expense represents a single expense entry.
type Expense struct {
	ID        string    `json:"id"`
	Title     string    `json:"title"`
	Amount    int64     `json:"amount"` // stored in paise
	CreatedAt time.Time `json:"created_at"`
}
