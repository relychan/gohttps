// Copyright 2026 RelyChan Pte. Ltd
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

// Package httputils defines common functions to manipulate the HTTP server.
package httputils

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"uuid"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/relychan/goutils/httperror"
	"github.com/relychan/goutils/httpheader"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"
)

// WriteResponseJSON encodes body as JSON and writes it with the status code.
// The body is encoded before anything is written, so if encoding fails the client
// receives a 500 Internal Server Error instead of statusCode, and the encoding error is returned.
func WriteResponseJSON(w http.ResponseWriter, statusCode int, body any) error {
	if body == nil {
		w.WriteHeader(statusCode)

		return nil
	}

	var buf bytes.Buffer

	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)

	w.Header().Set(httpheader.ContentType, httpheader.ContentTypeJSON)

	err := enc.Encode(body)
	if err != nil {
		w.WriteHeader(http.StatusInternalServerError)

		_, wErr := fmt.Fprintf(
			w,
			`{"status":%d,"title":%q}`,
			http.StatusInternalServerError,
			http.StatusText(http.StatusInternalServerError),
		)

		return errors.Join(err, wErr)
	}

	w.WriteHeader(statusCode)

	_, err = w.Write(buf.Bytes())

	return err
}

// WriteResponseError responds the error to the client.
//
// An *httperror.HTTPError is written as is. Any other error is written as a
// generic 500 Internal Server Error, without its message, which may contain
// internal details. The caller is responsible for logging err.
func WriteResponseError(w http.ResponseWriter, err error) error {
	var httpError *httperror.HTTPError

	statusCode := http.StatusInternalServerError

	if errors.As(err, &httpError) && httpError != nil {
		if httpError.Status > 0 {
			statusCode = httpError.Status
		}

		return WriteResponseJSON(w, statusCode, httpError)
	}

	httpError = new(httperror.HTTPError)
	httpError.Status = statusCode
	httpError.Title = http.StatusText(statusCode)

	return WriteResponseJSON(w, statusCode, httpError)
}

// DecodeRequestBody attempts to decode the HTTP request body into a value of type T.
//
// Type Parameters:
//
//	T - The type into which the request body should be decoded. Typically a struct matching the expected JSON payload.
//
// Parameters:
//
//	w    - The http.ResponseWriter used to write error responses if decoding fails.
//	r    - The *http.Request containing the body to decode.
//	span - The trace.Span used for recording tracing information and errors.
//
// Returns:
//
//	*T    - Pointer to the decoded value of type T, or nil if decoding fails.
//	bool  - True if decoding was successful, false otherwise.
//
// Behavior:
//   - If the request body is missing (nil or http.NoBody), the function writes an HTTP error response
//     (status 400 Bad Request) with message "Request body is required".
//   - If the request body is larger than the limit of an http.MaxBytesReader (see middlewares.MaxBodySize),
//     the function writes an HTTP error response (status 413 Request Entity Too Large).
//   - If the request body cannot be decoded as JSON into type T, the function writes an HTTP error response
//     (status 400 Bad Request) with message "Malformed JSON".
//   - In all error cases, sets the span status to error and returns (nil, false).
//   - On success, returns a pointer to the decoded value and true.
//   - The function may write HTTP responses in case of error, but does not write on success.
func DecodeRequestBody[T any](
	w http.ResponseWriter,
	r *http.Request,
	span trace.Span,
) (*T, bool) {
	if r.Body == nil || r.Body == http.NoBody {
		message := "Request body is required"
		span.SetStatus(codes.Error, message)

		respError := httperror.NewBadRequestError()
		respError.Detail = message

		wErr := WriteResponseJSON(w, respError.Status, respError)
		if wErr != nil {
			logger := GetRequestLogger(r)
			logger.Error("failed to write response", slog.String("error", wErr.Error()))
			SetWriteResponseErrorAttribute(span, wErr)
		}

		return nil, false
	}

	var input T

	err := json.NewDecoder(r.Body).Decode(&input)
	if err != nil {
		span.SetStatus(codes.Error, "failed to decode JSON")
		span.RecordError(err)

		logger := GetRequestLogger(r)
		logger.Debug("failed to decode JSON", slog.String("error", err.Error()))

		var respError *httperror.HTTPError

		if maxBytesErr, ok := errors.AsType[*http.MaxBytesError](err); ok {
			respError = NewRequestEntityTooLargeError(maxBytesErr.Limit)
			respError.Instance = r.URL.Path
		} else {
			respError = httperror.NewBadRequestError()
			respError.Detail = "Malformed JSON"
		}

		wErr := WriteResponseJSON(w, respError.Status, respError)
		if wErr != nil {
			logger.Error("failed to write response", slog.String("error", wErr.Error()))
			SetWriteResponseErrorAttribute(span, wErr)
		}

		return nil, false
	}

	return &input, true
}

// NewRequestEntityTooLargeError creates a 413 Request Entity Too Large error
// for a request body larger than limitBytes.
func NewRequestEntityTooLargeError(limitBytes int64) *httperror.HTTPError {
	statusCode := http.StatusRequestEntityTooLarge

	return &httperror.HTTPError{
		Type:   "about:blank",
		Title:  http.StatusText(statusCode),
		Detail: fmt.Sprintf("Request body size exceeded %d KB", limitBytes/kilobyte),
		Status: statusCode,
		Code:   "413-01",
	}
}

const kilobyte = 1024

// SetWriteResponseErrorAttribute sets the error that happens when writing the HTTP response.
func SetWriteResponseErrorAttribute(span trace.Span, err error) {
	span.SetAttributes(attribute.String("http.response.write_error", err.Error()))
}

// GetURLParamUUID gets a URL parameter and parses it as UUID.
func GetURLParamUUID(r *http.Request, param string) (uuid.UUID, error) {
	rawValue := chi.URLParam(r, param)

	value, err := uuid.Parse(rawValue)
	if err != nil {
		respError := httperror.NewInvalidRequestParameterFormatError(httperror.ValidationError{
			Detail:    "Invalid UUID format",
			Parameter: param,
		})
		respError.Instance = r.URL.Path

		return value, respError
	}

	return value, nil
}

// GetURLParamInt64 gets a URL parameter and parses it as integer.
func GetURLParamInt64(r *http.Request, param string) (int64, error) {
	rawValue := chi.URLParam(r, param)

	value, err := strconv.ParseInt(rawValue, 10, 64)
	if err != nil {
		respError := httperror.NewInvalidRequestParameterFormatError(httperror.ValidationError{
			Detail:    "Invalid integer format",
			Parameter: param,
		})
		respError.Instance = r.URL.Path

		return value, respError
	}

	return value, nil
}

type loggerContextKey struct{}

// ContextWithLogger returns a copy of ctx that carries the logger, for GetRequestLogger.
func ContextWithLogger(ctx context.Context, logger *slog.Logger) context.Context {
	return context.WithValue(ctx, loggerContextKey{}, logger)
}

// GetRequestLogger gets the logger from request with request_id.
// The logger is the one stored by ContextWithLogger (gohttps.NewRouter does it), else slog.Default().
// The request ID is the one set by chi's middleware.RequestID, else the X-Request-ID header,
// else the trace ID. If there is none, the logger has no request_id, so that every log line
// of one request carries the same ID or none.
func GetRequestLogger(r *http.Request) *slog.Logger {
	logger, ok := r.Context().Value(loggerContextKey{}).(*slog.Logger)
	if !ok || logger == nil {
		logger = slog.Default()
	}

	requestID := getRequestID(r)
	if requestID == "" {
		return logger
	}

	return logger.With(slog.String("request_id", requestID))
}

func getRequestID(r *http.Request) string {
	requestID := middleware.GetReqID(r.Context())
	if requestID != "" {
		return requestID
	}

	requestID = r.Header.Get(middleware.RequestIDHeader)
	if requestID != "" {
		return requestID
	}

	spanContext := trace.SpanContextFromContext(r.Context())
	if spanContext.HasTraceID() {
		return spanContext.TraceID().String()
	}

	return ""
}
