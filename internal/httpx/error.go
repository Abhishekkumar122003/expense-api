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
