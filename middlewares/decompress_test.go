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

package middlewares

import (
	"bytes"
	"compress/flate"
	"compress/gzip"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestDecompress(t *testing.T) {
	t.Run("decompress gzip body", func(t *testing.T) {
		// Create gzip compressed body
		var buf bytes.Buffer
		gw := gzip.NewWriter(&buf)
		gw.Write([]byte("Hello, World!"))
		gw.Close()

		handler := Decompress(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			body, err := io.ReadAll(r.Body)
			if err != nil {
				t.Fatalf("failed to read body: %v", err)
			}
			if string(body) != "Hello, World!" {
				t.Errorf("expected 'Hello, World!', got '%s'", string(body))
			}
			w.WriteHeader(http.StatusOK)
		}))

		req := httptest.NewRequest("POST", "/test", &buf)
		req.Header.Set("Content-Encoding", "gzip")
		w := httptest.NewRecorder()

		handler.ServeHTTP(w, req)

		if w.Code != http.StatusOK {
			t.Errorf("expected status 200, got %d", w.Code)
		}
	})

	t.Run("no decompression without content-encoding", func(t *testing.T) {
		handler := Decompress(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			body, err := io.ReadAll(r.Body)
			if err != nil {
				t.Fatalf("failed to read body: %v", err)
			}
			if string(body) != "Hello, World!" {
				t.Errorf("expected 'Hello, World!', got '%s'", string(body))
			}
			w.WriteHeader(http.StatusOK)
		}))

		req := httptest.NewRequest("POST", "/test", bytes.NewReader([]byte("Hello, World!")))
		req.ContentLength = 13
		w := httptest.NewRecorder()

		handler.ServeHTTP(w, req)

		if w.Code != http.StatusOK {
			t.Errorf("expected status 200, got %d", w.Code)
		}
	})

	t.Run("skip decompression for nil body", func(t *testing.T) {
		handler := Decompress(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusOK)
		}))

		req := httptest.NewRequest("GET", "/test", nil)
		req.Header.Set("Content-Encoding", "gzip")
		w := httptest.NewRecorder()

		handler.ServeHTTP(w, req)

		if w.Code != http.StatusOK {
			t.Errorf("expected status 200, got %d", w.Code)
		}
	})

	t.Run("skip decompression for empty content length", func(t *testing.T) {
		handler := Decompress(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusOK)
		}))

		req := httptest.NewRequest("POST", "/test", bytes.NewReader([]byte{}))
		req.Header.Set("Content-Encoding", "gzip")
		req.ContentLength = 0
		w := httptest.NewRecorder()

		handler.ServeHTTP(w, req)

		if w.Code != http.StatusOK {
			t.Errorf("expected status 200, got %d", w.Code)
		}
	})

	t.Run("unsupported encoding returns 415", func(t *testing.T) {
		handler := Decompress(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusOK)
		}))

		req := httptest.NewRequest("POST", "/test", bytes.NewReader([]byte("Hello, World!")))
		req.Header.Set("Content-Encoding", "unsupported-encoding")
		req.ContentLength = 13
		w := httptest.NewRecorder()

		handler.ServeHTTP(w, req)

		if w.Code != http.StatusUnsupportedMediaType {
			t.Errorf("expected status 415, got %d", w.Code)
		}
	})

	t.Run("invalid gzip data returns error", func(t *testing.T) {
		handler := Decompress(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusOK)
		}))

		req := httptest.NewRequest("POST", "/test", bytes.NewReader([]byte("not gzip data")))
		req.Header.Set("Content-Encoding", "gzip")
		req.ContentLength = 13
		w := httptest.NewRecorder()

		handler.ServeHTTP(w, req)

		if w.Code != http.StatusBadRequest {
			t.Errorf("expected status 400, got %d", w.Code)
		}
	})

	t.Run("stacked encodings in one header are removed in reverse order", func(t *testing.T) {
		const want = "Hello, Stacked Encodings!"

		handler := Decompress(expectBody(t, want))

		// gzip first, then deflate: "Content-Encoding: gzip, deflate".
		req := httptest.NewRequest("POST", "/test", bytes.NewReader(deflateBytes(t, gzipBytes(t, []byte(want)))))
		req.Header.Set("Content-Encoding", "gzip, deflate")
		w := httptest.NewRecorder()

		handler.ServeHTTP(w, req)

		if w.Code != http.StatusOK {
			t.Errorf("expected status 200, got %d: %s", w.Code, w.Body.String())
		}
	})

	t.Run("stacked encodings in multiple headers are removed in reverse order", func(t *testing.T) {
		const want = "Hello, Multiple Headers!"

		handler := Decompress(expectBody(t, want))

		req := httptest.NewRequest("POST", "/test", bytes.NewReader(deflateBytes(t, gzipBytes(t, []byte(want)))))
		req.Header.Add("Content-Encoding", "gzip")
		req.Header.Add("Content-Encoding", "deflate")
		w := httptest.NewRecorder()

		handler.ServeHTTP(w, req)

		if w.Code != http.StatusOK {
			t.Errorf("expected status 200, got %d: %s", w.Code, w.Body.String())
		}
	})

	t.Run("body encoded once but declared twice returns 400", func(t *testing.T) {
		handler := Decompress(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			// The handler may run if the outer decoder is lazy: reading must then fail.
			_, err := io.ReadAll(r.Body)
			if err == nil {
				t.Error("expected a decoding error")
			}

			w.WriteHeader(http.StatusBadRequest)
		}))

		req := httptest.NewRequest("POST", "/test", bytes.NewReader(gzipBytes(t, []byte("only gzipped"))))
		req.Header.Add("Content-Encoding", "gzip")
		req.Header.Add("Content-Encoding", "deflate")
		w := httptest.NewRecorder()

		handler.ServeHTTP(w, req)

		if w.Code != http.StatusBadRequest {
			t.Errorf("expected status 400, got %d", w.Code)
		}
	})

	t.Run("any unsupported encoding returns 415", func(t *testing.T) {
		handler := Decompress(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			t.Error("handler must not be called")
		}))

		req := httptest.NewRequest("POST", "/test", bytes.NewReader(gzipBytes(t, []byte("Hello"))))
		req.Header.Add("Content-Encoding", "unsupported1")
		req.Header.Add("Content-Encoding", "gzip")
		w := httptest.NewRecorder()

		handler.ServeHTTP(w, req)

		if w.Code != http.StatusUnsupportedMediaType {
			t.Errorf("expected status 415, got %d", w.Code)
		}
	})

	t.Run("too many encoding layers returns 400", func(t *testing.T) {
		handler := Decompress(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			t.Error("handler must not be called")
		}))

		req := httptest.NewRequest("POST", "/test", bytes.NewReader([]byte("data")))
		req.Header.Set("Content-Encoding", "gzip, gzip, gzip, gzip, gzip, gzip")
		w := httptest.NewRecorder()

		handler.ServeHTTP(w, req)

		if w.Code != http.StatusBadRequest {
			t.Errorf("expected status 400, got %d", w.Code)
		}
	})

	t.Run("identity encoding passes the body through", func(t *testing.T) {
		handler := Decompress(expectBody(t, "plain"))

		req := httptest.NewRequest("POST", "/test", bytes.NewReader([]byte("plain")))
		req.Header.Set("Content-Encoding", "identity")
		w := httptest.NewRecorder()

		handler.ServeHTTP(w, req)

		if w.Code != http.StatusOK {
			t.Errorf("expected status 200, got %d", w.Code)
		}
	})

	t.Run("decoded request has no Content-Encoding and unknown length", func(t *testing.T) {
		handler := Decompress(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if got := r.Header.Get("Content-Encoding"); got != "" {
				t.Errorf("expected no Content-Encoding, got %q", got)
			}

			if r.ContentLength != -1 {
				t.Errorf("expected ContentLength -1, got %d", r.ContentLength)
			}

			w.WriteHeader(http.StatusOK)
		}))

		req := httptest.NewRequest("POST", "/test", bytes.NewReader(gzipBytes(t, []byte("Hello"))))
		req.Header.Set("Content-Encoding", "gzip")
		w := httptest.NewRecorder()

		handler.ServeHTTP(w, req)

		if w.Code != http.StatusOK {
			t.Errorf("expected status 200, got %d", w.Code)
		}
	})
}

func expectBody(t *testing.T, want string) http.Handler {
	t.Helper()

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Fatalf("failed to read body: %v", err)
		}

		if string(body) != want {
			t.Errorf("expected %q, got %q", want, string(body))
		}

		w.WriteHeader(http.StatusOK)
	})
}

func gzipBytes(t *testing.T, data []byte) []byte {
	t.Helper()

	var buf bytes.Buffer

	gw := gzip.NewWriter(&buf)

	if _, err := gw.Write(data); err != nil {
		t.Fatal(err)
	}

	if err := gw.Close(); err != nil {
		t.Fatal(err)
	}

	return buf.Bytes()
}

func deflateBytes(t *testing.T, data []byte) []byte {
	t.Helper()

	var buf bytes.Buffer

	fw, err := flate.NewWriter(&buf, flate.DefaultCompression)
	if err != nil {
		t.Fatal(err)
	}

	if _, err := fw.Write(data); err != nil {
		t.Fatal(err)
	}

	if err := fw.Close(); err != nil {
		t.Fatal(err)
	}

	return buf.Bytes()
}
