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
	store *Store //hey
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
