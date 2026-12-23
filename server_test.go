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

package gohttps

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"testing"
	"time"

	"github.com/relychan/gohttps/middlewares"
	"github.com/relychan/goutils"
)

func TestNewRouter(t *testing.T) {
	t.Run("with nil config", func(t *testing.T) {
		router := NewRouter(nil, slog.Default())
		if router == nil {
			t.Fatal("expected router to be created")
		}
	})

	t.Run("with basic config", func(t *testing.T) {
		config := &ServerConfig{
			Port: 8080,
		}
		router := NewRouter(config, slog.Default())
		if router == nil {
			t.Fatal("expected router to be created")
		}
	})

	t.Run("with compression level", func(t *testing.T) {
		level := 5
		config := &ServerConfig{
			Port:             8080,
			CompressionLevel: &level,
		}
		router := NewRouter(config, slog.Default())
		if router == nil {
			t.Fatal("expected router to be created")
		}
	})

	t.Run("with request timeout", func(t *testing.T) {
		config := &ServerConfig{
			Port:           8080,
			RequestTimeout: goutils.Duration(5 * time.Second),
		}
		router := NewRouter(config, slog.Default())
		if router == nil {
			t.Fatal("expected router to be created")
		}
	})

	t.Run("with max body size", func(t *testing.T) {
		config := &ServerConfig{
			Port:             8080,
			MaxBodyKilobytes: 1024,
		}
		router := NewRouter(config, slog.Default())
		if router == nil {
			t.Fatal("expected router to be created")
		}
	})

	t.Run("with CORS config", func(t *testing.T) {
		config := &ServerConfig{
			Port: 8080,
			CORS: &CORSConfig{
				AllowedOrigins: []string{"http://localhost:3000"},
				AllowedMethods: []string{"GET", "POST"},
				AllowedHeaders: []string{"Content-Type"},
				MaxAge:         3600,
			},
		}
		router := NewRouter(config, slog.Default())
		if router == nil {
			t.Fatal("expected router to be created")
		}
	})
}

func TestNewRouterMiddlewares(t *testing.T) {
	t.Run("healthz endpoint is added", func(t *testing.T) {
		config := &ServerConfig{
			Port: 8080,
		}
		router := NewRouter(config, slog.Default())

		// Add a test route
		router.Get("/test", func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusOK)
		})

		req := httptest.NewRequest("GET", "/test", nil)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)

		if w.Code != http.StatusOK {
			t.Errorf("expected status 200, got %d", w.Code)
		}
	})
}

func TestCreatePrometheusServer(t *testing.T) {
	t.Run("prometheus disabled", func(t *testing.T) {
		os.Unsetenv("OTEL_METRICS_EXPORTER")
		os.Unsetenv("OTEL_EXPORTER_PROMETHEUS_PORT")

		router := NewRouter(&ServerConfig{Port: 8080}, slog.Default())
		server, err := CreatePrometheusServer(router, 8080)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if server != nil {
			t.Error("expected nil server when prometheus is disabled")
		}
	})

	t.Run("prometheus enabled with same port", func(t *testing.T) {
		os.Setenv("OTEL_METRICS_EXPORTER", "prometheus")
		os.Setenv("OTEL_EXPORTER_PROMETHEUS_PORT", "8080")
		defer os.Unsetenv("OTEL_METRICS_EXPORTER")
		defer os.Unsetenv("OTEL_EXPORTER_PROMETHEUS_PORT")

		router := NewRouter(&ServerConfig{Port: 8080}, slog.Default())
		server, err := CreatePrometheusServer(router, 8080)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if server != nil {
			t.Error("expected nil server when using same port")
		}
	})

	t.Run("prometheus enabled with different port", func(t *testing.T) {
		os.Setenv("OTEL_METRICS_EXPORTER", "prometheus")
		os.Setenv("OTEL_EXPORTER_PROMETHEUS_PORT", "9090")
		defer os.Unsetenv("OTEL_METRICS_EXPORTER")
		defer os.Unsetenv("OTEL_EXPORTER_PROMETHEUS_PORT")

		router := NewRouter(&ServerConfig{Port: 8080}, slog.Default())
		server, err := CreatePrometheusServer(router, 8080)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if server == nil {
			t.Error("expected server to be created")
		}
	})

	t.Run("prometheus enabled with invalid port", func(t *testing.T) {
		os.Setenv("OTEL_METRICS_EXPORTER", "prometheus")
		os.Setenv("OTEL_EXPORTER_PROMETHEUS_PORT", "invalid")
		defer os.Unsetenv("OTEL_METRICS_EXPORTER")
		defer os.Unsetenv("OTEL_EXPORTER_PROMETHEUS_PORT")

		router := NewRouter(&ServerConfig{Port: 8080}, slog.Default())
		_, err := CreatePrometheusServer(router, 8080)
		if err == nil {
			t.Error("expected error for invalid port")
		}
	})
}

func TestListenAndServe(t *testing.T) {
	t.Run("nil config returns error", func(t *testing.T) {
		router := NewRouter(nil, slog.Default())
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()

		err := ListenAndServe(ctx, router, nil)
		if err != errServerConfigRequired {
			t.Errorf("expected errServerConfigRequired, got %v", err)
		}
	})

	t.Run("server starts and stops with context cancellation", func(t *testing.T) {
		config := &ServerConfig{
			Port: 0, // Use random available port
		}
		router := NewRouter(config, slog.Default())
		router.Get("/test", func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusOK)
		})

		ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
		defer cancel()

		err := ListenAndServe(ctx, router, config)
		if err != nil && err != http.ErrServerClosed {
			t.Errorf("unexpected error: %v", err)
		}
	})
}

func TestListenAndServeGracefulShutdown(t *testing.T) {
	t.Run("in-flight request finishes with a live context", func(t *testing.T) {
		config := &ServerConfig{Port: freePort(t)}
		router := NewRouter(config, slog.Default())
		started := make(chan struct{})

		router.Get("/slow", func(w http.ResponseWriter, r *http.Request) {
			close(started)
			time.Sleep(200 * time.Millisecond)

			if err := r.Context().Err(); err != nil {
				w.WriteHeader(http.StatusServiceUnavailable)

				return
			}

			w.WriteHeader(http.StatusOK)
		})

		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()

		serveErr := make(chan error, 1)

		go func() { serveErr <- ListenAndServe(ctx, router, config) }()

		baseURL := "http://127.0.0.1:" + strconv.Itoa(config.Port)
		waitHealthy(t, baseURL)

		respCh := make(chan *http.Response, 1)

		go func() {
			resp, err := http.Get(baseURL + "/slow")
			if err != nil {
				t.Errorf("request failed: %v", err)
				respCh <- nil

				return
			}

			respCh <- resp
		}()

		<-started
		cancel()

		resp := <-respCh
		if resp != nil {
			resp.Body.Close()

			if resp.StatusCode != http.StatusOK {
				t.Errorf("expected status 200, got %d", resp.StatusCode)
			}
		}

		if err := <-serveErr; err != nil {
			t.Errorf("expected a clean shutdown, got %v", err)
		}
	})

	t.Run("shutdown timeout closes stuck requests", func(t *testing.T) {
		config := &ServerConfig{
			Port:            freePort(t),
			ShutdownTimeout: goutils.Duration(50 * time.Millisecond),
		}
		router := NewRouter(config, slog.Default())
		started := make(chan struct{})
		release := make(chan struct{})

		defer close(release)

		router.Get("/stuck", func(w http.ResponseWriter, r *http.Request) {
			close(started)
			<-release
		})

		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()

		serveErr := make(chan error, 1)

		go func() { serveErr <- ListenAndServe(ctx, router, config) }()

		baseURL := "http://127.0.0.1:" + strconv.Itoa(config.Port)
		waitHealthy(t, baseURL)

		go func() {
			resp, err := http.Get(baseURL + "/stuck")
			if err == nil {
				resp.Body.Close()
			}
		}()

		<-started
		cancel()

		select {
		case err := <-serveErr:
			if !errors.Is(err, context.DeadlineExceeded) {
				t.Errorf("expected a deadline exceeded error, got %v", err)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("ListenAndServe did not return after the shutdown timeout")
		}
	})
}

func TestGetShutdownTimeout(t *testing.T) {
	if got := (ServerConfig{}).GetShutdownTimeout(); got != defaultShutdownTimeout {
		t.Errorf("expected default %s, got %s", defaultShutdownTimeout, got)
	}

	if got := (ServerConfig{ShutdownTimeout: goutils.Duration(time.Second)}).GetShutdownTimeout(); got != time.Second {
		t.Errorf("expected 1s, got %s", got)
	}

	if got := (ServerConfig{ShutdownTimeout: goutils.Duration(-1)}).GetShutdownTimeout(); got != 0 {
		t.Errorf("expected no limit, got %s", got)
	}
}

func freePort(t *testing.T) int {
	t.Helper()

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}

	port := listener.Addr().(*net.TCPAddr).Port

	if err := listener.Close(); err != nil {
		t.Fatal(err)
	}

	return port
}

func waitHealthy(t *testing.T, baseURL string) {
	t.Helper()

	deadline := time.Now().Add(5 * time.Second)

	for time.Now().Before(deadline) {
		resp, err := http.Get(baseURL + "/healthz")
		if err == nil {
			resp.Body.Close()

			if resp.StatusCode == http.StatusOK {
				return
			}
		}

		time.Sleep(20 * time.Millisecond)
	}

	t.Fatal("server did not become healthy")
}

func TestServerConfigValidate(t *testing.T) {
	tests := []struct {
		name    string
		config  ServerConfig
		wantErr error
	}{
		{name: "empty config is valid", config: ServerConfig{}},
		{name: "valid port", config: ServerConfig{Port: 8080}},
		{name: "port below range", config: ServerConfig{Port: 80}, wantErr: errInvalidPort},
		{name: "port above range", config: ServerConfig{Port: 70000}, wantErr: errInvalidPort},
		{name: "cert without key", config: ServerConfig{TLSCertFile: "cert.pem"}, wantErr: errTLSCertKeyPairRequired},
		{name: "key without cert", config: ServerConfig{TLSKeyFile: "key.pem"}, wantErr: errTLSCertKeyPairRequired},
		{name: "cert and key", config: ServerConfig{TLSCertFile: "cert.pem", TLSKeyFile: "key.pem"}},
		{
			name: "invalid client IP config",
			config: ServerConfig{ClientIP: &middlewares.ClientIPConfig{
				Type:              middlewares.ClientIPFromXForwardedFor,
				TrustedIPPrefixes: []string{"not-a-cidr"},
			}},
			wantErr: errAny,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			err := tc.config.Validate()

			switch {
			case tc.wantErr == nil && err != nil:
				t.Errorf("unexpected error: %v", err)
			case tc.wantErr == errAny && err == nil:
				t.Error("expected an error")
			case tc.wantErr != nil && tc.wantErr != errAny && !errors.Is(err, tc.wantErr):
				t.Errorf("expected %v, got %v", tc.wantErr, err)
			}
		})
	}
}

var errAny = errors.New("any error")

func TestListenAndServeValidatesConfig(t *testing.T) {
	config := &ServerConfig{Port: 80}

	err := ListenAndServe(context.Background(), NewRouter(config, slog.Default()), config)
	if !errors.Is(err, errInvalidPort) {
		t.Errorf("expected errInvalidPort, got %v", err)
	}
}

func TestGetReadHeaderTimeout(t *testing.T) {
	tests := []struct {
		name   string
		config ServerConfig
		want   time.Duration
	}{
		{name: "default", config: ServerConfig{}, want: defaultReadHeaderTimeout},
		{name: "explicit", config: ServerConfig{ReadHeaderTimeout: goutils.Duration(time.Second)}, want: time.Second},
		{name: "falls back to read timeout", config: ServerConfig{ReadTimeout: goutils.Duration(time.Minute)}, want: time.Minute},
		{name: "negative disables", config: ServerConfig{ReadHeaderTimeout: goutils.Duration(-1)}, want: 0},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.config.GetReadHeaderTimeout(); got != tc.want {
				t.Errorf("expected %s, got %s", tc.want, got)
			}
		})
	}
}
