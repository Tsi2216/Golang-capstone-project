package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/tsion/addis-eats-api/internal/complaint"
	"github.com/tsion/addis-eats-api/internal/menu"
	"github.com/tsion/addis-eats-api/internal/order"
	"github.com/tsion/addis-eats-api/internal/user"
	"github.com/tsion/addis-eats-api/internal/validator"
)

type envelope map[string]any

// pageMeta computes consistent pagination metadata across every list endpoint.
type pageMeta struct {
	Page       int `json:"page"`
	Limit      int `json:"limit"`
	Total      int `json:"total"`
	TotalPages int `json:"total_pages"`
}

func newPageMeta(page, limit, total int) pageMeta {
	totalPages := 0
	if total > 0 && limit > 0 {
		totalPages = (total + limit - 1) / limit
	}
	return pageMeta{
		Page:       page,
		Limit:      limit,
		Total:      total,
		TotalPages: totalPages,
	}
}

func (app *application) writeJSON(w http.ResponseWriter, status int, data any, headers http.Header) {
	js, err := json.Marshal(data)
	if err != nil {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte(`{"error":{"message":"the server encountered a problem and could not process your request"}}`))
		return
	}
	js = append(js, '\n')

	for k, v := range headers {
		w.Header()[k] = v
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write(js)
}

const maxJSONBodyBytes = 1 << 20 // 1 MiB

func (app *application) decodeJSON(w http.ResponseWriter, r *http.Request, dst any) error {
	r.Body = http.MaxBytesReader(w, r.Body, maxJSONBodyBytes)

	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()

	err := dec.Decode(dst)
	if err != nil {
		var syntaxErr *json.SyntaxError
		var unmarshalErr *json.UnmarshalTypeError
		var maxBytesErr *http.MaxBytesError

		switch {
		case errors.As(err, &syntaxErr):
			return fmt.Errorf("body contains badly-formed JSON (at character %d)", syntaxErr.Offset)
		case errors.Is(err, io.ErrUnexpectedEOF):
			return errors.New("body contains badly-formed JSON")
		case errors.As(err, &unmarshalErr):
			if unmarshalErr.Field != "" {
				return fmt.Errorf("body contains incorrect JSON type for field %q", unmarshalErr.Field)
			}
			return fmt.Errorf("body contains incorrect JSON type (at character %d)", unmarshalErr.Offset)
		case errors.Is(err, io.EOF):
			return errors.New("body must not be empty")
		case strings.HasPrefix(err.Error(), "json: unknown field "):
			fieldName := strings.TrimPrefix(err.Error(), "json: unknown field ")
			return fmt.Errorf("body contains unknown key %s", fieldName)
		case errors.As(err, &maxBytesErr):
			return fmt.Errorf("body must not be larger than %d bytes", maxBytesErr.Limit)
		default:
			return errors.New("body could not be decoded")
		}
	}

	if err := dec.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return errors.New("body must contain a single JSON value")
	}
	return nil
}

func (app *application) errorResponse(w http.ResponseWriter, status int, message string, fields map[string]string, headers http.Header) {
	errObj := map[string]any{"message": message}
	if len(fields) > 0 {
		errObj["fields"] = fields
	}
	app.writeJSON(w, status, envelope{"error": errObj}, headers)
}

func (app *application) badRequest(w http.ResponseWriter, message string) {
	app.errorResponse(w, http.StatusBadRequest, message, nil, nil)
}

func (app *application) unauthorized(w http.ResponseWriter) {
	app.errorResponse(w, http.StatusUnauthorized, "authentication required", nil, http.Header{
		"WWW-Authenticate": []string{"Bearer"},
	})
}

func (app *application) invalidCredentials(w http.ResponseWriter) {
	app.errorResponse(w, http.StatusUnauthorized, "invalid credentials", nil, nil)
}

func (app *application) forbidden(w http.ResponseWriter) {
	app.errorResponse(w, http.StatusForbidden, "you do not have permission to access this resource", nil, nil)
}

func (app *application) notFound(w http.ResponseWriter, message string) {
	if message == "" {
		message = "the requested resource could not be found"
	}
	app.errorResponse(w, http.StatusNotFound, message, nil, nil)
}

func (app *application) failedValidation(w http.ResponseWriter, fields map[string]string) {
	app.errorResponse(w, http.StatusUnprocessableEntity, "validation failed", fields, nil)
}

func (app *application) rateLimitExceeded(w http.ResponseWriter, retryAfterSec int) {
	if retryAfterSec < 1 {
		retryAfterSec = 1
	}
	app.errorResponse(w, http.StatusTooManyRequests, "rate limit exceeded", nil, http.Header{
		"Retry-After": []string{strconv.Itoa(retryAfterSec)},
	})
}

func (app *application) serverError(w http.ResponseWriter, r *http.Request, err error) {
	app.logger.Error("internal server error",
		"request_id", requestIDFrom(r),
		"method", r.Method,
		"path", r.URL.Path,
		"err", err.Error(),
	)
	app.errorResponse(w, http.StatusInternalServerError, "the server encountered a problem and could not process your request", nil, nil)
}

func (app *application) handleError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, menu.ErrNotFound),
		errors.Is(err, order.ErrNotFound),
		errors.Is(err, user.ErrNotFound),
		errors.Is(err, complaint.ErrNotFound):
		app.notFound(w, err.Error())
	default:
		app.serverError(w, r, err)
	}
}

func readInt(qs url.Values, key string, defaultVal int, v *validator.Validator) int {
	raw := strings.TrimSpace(qs.Get(key))
	if raw == "" {
		return defaultVal
	}
	n, err := strconv.Atoi(raw)
	if err != nil {
		v.AddError(key, "must be an integer value")
		return defaultVal
	}
	return n
}

func readOptionalBool(qs url.Values, key string, v *validator.Validator) *bool {
	raw := strings.TrimSpace(qs.Get(key))
	if raw == "" {
		return nil
	}
	b, err := strconv.ParseBool(raw)
	if err != nil {
		v.AddError(key, "must be true or false")
		return nil
	}
	return &b
}

func readOptionalStatus(qs url.Values, key string, v *validator.Validator) *order.Status {
	raw := strings.TrimSpace(qs.Get(key))
	if raw == "" {
		return nil
	}
	s := order.Status(raw)
	if !order.IsValidStatus(s) {
		v.AddError(key, "unsupported order status")
		return nil
	}
	return &s
}

func clamp(val, minVal, maxVal int) int {
	if val < minVal {
		return minVal
	}
	if val > maxVal {
		return maxVal
	}
	return val
}
