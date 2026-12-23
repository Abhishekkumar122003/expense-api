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
