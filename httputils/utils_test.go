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

package httputils

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"uuid"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/relychan/goutils/httperror"
	"go.opentelemetry.io/otel/trace/noop"
)

func TestWriteResponseJSON(t *testing.T) {
	t.Run("write nil body", func(t *testing.T) {
		w := httptest.NewRecorder()
		err := WriteResponseJSON(w, http.StatusOK, nil)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if w.Code != http.StatusOK {
			t.Errorf("expected status 200, got %d", w.Code)
		}
	})

	t.Run("write json body", func(t *testing.T) {
		w := httptest.NewRecorder()
		body := map[string]string{"message": "hello"}
		err := WriteResponseJSON(w, http.StatusOK, body)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if w.Code != http.StatusOK {
			t.Errorf("expected status 200, got %d", w.Code)
		}

		var result map[string]string
		if err := json.NewDecoder(w.Body).Decode(&result); err != nil {
			t.Fatalf("failed to decode response: %v", err)
		}
		if result["message"] != "hello" {
			t.Errorf("expected message 'hello', got '%s'", result["message"])
		}
	})

	t.Run("write json with special characters", func(t *testing.T) {
		w := httptest.NewRecorder()
		body := map[string]string{"message": "<script>alert('xss')</script>"}
		err := WriteResponseJSON(w, http.StatusOK, body)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}

		// Check that HTML is not escaped
		bodyStr := w.Body.String()
		if !strings.Contains(bodyStr, "<script>") {
			t.Error("expected HTML not to be escaped")
		}
	})
}

func TestWriteResponseError(t *testing.T) {
	t.Run("write RFC9457 error", func(t *testing.T) {
		w := httptest.NewRecorder()
		rfcErr := &httperror.HTTPError{
			Type:   "about:blank",
			Title:  "Bad Request",
			Status: http.StatusBadRequest,
			Detail: "Invalid input",
		}
		err := WriteResponseError(w, rfcErr)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if w.Code != http.StatusBadRequest {
			t.Errorf("expected status 400, got %d", w.Code)
		}
	})

	t.Run("write generic error", func(t *testing.T) {
		w := httptest.NewRecorder()
		err := WriteResponseError(w, errors.New("something went wrong"))
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if w.Code != http.StatusInternalServerError {
			t.Errorf("expected status 500, got %d", w.Code)
		}
		if strings.Contains(w.Body.String(), "something went wrong") {
			t.Errorf("expected the error message not to be exposed, got %s", w.Body.String())
		}
	})
}

func TestWriteResponseJSONEncodeError(t *testing.T) {
	w := httptest.NewRecorder()

	err := WriteResponseJSON(w, http.StatusOK, map[string]any{"fn": func() {}})
	if err == nil {
		t.Fatal("expected an encoding error")
	}

	if w.Code != http.StatusInternalServerError {
		t.Errorf("expected status 500, got %d", w.Code)
	}

	var result map[string]any
	if err := json.NewDecoder(w.Body).Decode(&result); err != nil {
		t.Fatalf("expected a valid JSON fallback body: %v", err)
	}
}

func TestDecodeRequestBody(t *testing.T) {
	t.Run("decode valid json", func(t *testing.T) {
		body := `{"name": "test", "value": 123}`
		req := httptest.NewRequest("POST", "/test", strings.NewReader(body))
		w := httptest.NewRecorder()
		_, span := noop.NewTracerProvider().Tracer("test").Start(context.Background(), "test")

		type TestInput struct {
			Name  string `json:"name"`
			Value int    `json:"value"`
		}

		result, ok := DecodeRequestBody[TestInput](w, req, span)
		if !ok {
			t.Fatal("expected decode to succeed")
		}
		if result.Name != "test" {
			t.Errorf("expected name 'test', got '%s'", result.Name)
		}
		if result.Value != 123 {
			t.Errorf("expected value 123, got %d", result.Value)
		}
	})

	t.Run("decode with nil body", func(t *testing.T) {
		req := httptest.NewRequest("POST", "/test", nil)
		w := httptest.NewRecorder()
		_, span := noop.NewTracerProvider().Tracer("test").Start(context.Background(), "test")

		type TestInput struct {
			Name string `json:"name"`
		}

		result, ok := DecodeRequestBody[TestInput](w, req, span)
		if ok {
			t.Error("expected decode to fail with nil body")
		}
		if result != nil {
			t.Error("expected nil result")
		}
	})

	t.Run("decode with invalid json", func(t *testing.T) {
		body := `{"name": "test", invalid}`
		req := httptest.NewRequest("POST", "/test", strings.NewReader(body))
		w := httptest.NewRecorder()
		_, span := noop.NewTracerProvider().Tracer("test").Start(context.Background(), "test")

		type TestInput struct {
			Name string `json:"name"`
		}

		result, ok := DecodeRequestBody[TestInput](w, req, span)
		if ok {
			t.Error("expected decode to fail with invalid json")
		}
		if result != nil {
			t.Error("expected nil result")
		}
	})
}

func TestGetURLParamUUID(t *testing.T) {
	t.Run("valid uuid", func(t *testing.T) {
		validUUID := uuid.New()
		router := chi.NewRouter()
		router.Get("/test/{id}", func(w http.ResponseWriter, r *http.Request) {
			result, err := GetURLParamUUID(r, "id")
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if result != validUUID {
				t.Errorf("expected uuid %s, got %s", validUUID, result)
			}
		})

		req := httptest.NewRequest("GET", "/test/"+validUUID.String(), nil)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
	})

	t.Run("invalid uuid", func(t *testing.T) {
		router := chi.NewRouter()
		router.Get("/test/{id}", func(w http.ResponseWriter, r *http.Request) {
			_, err := GetURLParamUUID(r, "id")
			if err == nil {
				t.Error("expected error for invalid uuid")
			}
		})

		req := httptest.NewRequest("GET", "/test/invalid-uuid", nil)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
	})
}

func TestGetURLParamInt64(t *testing.T) {
	t.Run("valid integer", func(t *testing.T) {
		router := chi.NewRouter()
		router.Get("/test/{id}", func(w http.ResponseWriter, r *http.Request) {
			result, err := GetURLParamInt64(r, "id")
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if result != 12345 {
				t.Errorf("expected 12345, got %d", result)
			}
		})

		req := httptest.NewRequest("GET", "/test/12345", nil)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
	})

	t.Run("invalid integer", func(t *testing.T) {
		router := chi.NewRouter()
		router.Get("/test/{id}", func(w http.ResponseWriter, r *http.Request) {
			_, err := GetURLParamInt64(r, "id")
			if err == nil {
				t.Error("expected error for invalid integer")
			}
		})

		req := httptest.NewRequest("GET", "/test/not-a-number", nil)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
	})
}

func TestGetRequestLogger(t *testing.T) {
	t.Run("with x-request-id header", func(t *testing.T) {
		req := httptest.NewRequest("GET", "/test", nil)
		req.Header.Set("x-request-id", "test-request-id")

		logger := GetRequestLogger(req)
		if logger == nil {
			t.Error("expected logger to be created")
		}
	})

	t.Run("without x-request-id header", func(t *testing.T) {
		req := httptest.NewRequest("GET", "/test", nil)

		logger := GetRequestLogger(req)
		if logger == nil {
			t.Error("expected logger to be created")
		}
	})
}

func TestSetWriteResponseErrorAttribute(t *testing.T) {
	t.Run("set error attribute", func(t *testing.T) {
		_, span := noop.NewTracerProvider().Tracer("test").Start(context.Background(), "test")
		err := errors.New("test error")

		// This should not panic
		SetWriteResponseErrorAttribute(span, err)
	})
}

func TestDecodeRequestBodyTooLarge(t *testing.T) {
	w := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/test", strings.NewReader(`{"name": "`+strings.Repeat("a", 2048)+`"}`))
	req.Body = http.MaxBytesReader(w, req.Body, 1024)
	_, span := noop.NewTracerProvider().Tracer("test").Start(context.Background(), "test")

	result, ok := DecodeRequestBody[map[string]string](w, req, span)
	if ok || result != nil {
		t.Fatal("expected decoding to fail")
	}

	if w.Code != http.StatusRequestEntityTooLarge {
		t.Errorf("expected status 413, got %d", w.Code)
	}
}

func TestGetRequestID(t *testing.T) {
	t.Run("prefers the chi request ID", func(t *testing.T) {
		var got string

		handler := middleware.RequestID(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
			got = getRequestID(r)
		}))

		req := httptest.NewRequest("GET", "/test", nil)
		req.Header.Set("X-Request-ID", "from-header")
		handler.ServeHTTP(httptest.NewRecorder(), req)

		if got != "from-header" {
			t.Errorf("expected the ID chi took from the header, got %q", got)
		}
	})

	t.Run("is stable within a request", func(t *testing.T) {
		req := httptest.NewRequest("GET", "/test", nil)

		if first, second := getRequestID(req), getRequestID(req); first != second {
			t.Errorf("expected the same ID, got %q and %q", first, second)
		}
	})

	t.Run("is empty without any ID", func(t *testing.T) {
		req := httptest.NewRequest("GET", "/test", nil)

		if got := getRequestID(req); got != "" {
			t.Errorf("expected no ID, got %q", got)
		}
	})
}
