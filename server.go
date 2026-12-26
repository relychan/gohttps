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

// Package gohttps includes reusable functions to create HTTP servers in Go.
package gohttps

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"strconv"
	"sync/atomic"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/go-chi/cors"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	"github.com/relychan/gohttps/httputils"
	"github.com/relychan/gohttps/middlewares"
)

// NewRouter creates a new router with default middlewares.
// A nil config uses the default configuration and a nil logger uses slog.Default().
// Returns an error if the configuration is invalid, see ServerConfig.Validate.
//
// The logger is stored in each request's context: read it with httputils.GetRequestLogger.
func NewRouter(config *ServerConfig, logger *slog.Logger) (*chi.Mux, error) {
	if config == nil {
		config = &ServerConfig{}
	}

	if logger == nil {
		logger = slog.Default()
	}

	err := config.Validate()
	if err != nil {
		return nil, err
	}

	router := chi.NewRouter()

	// First, so that every following middleware logs with the same request ID.
	router.Use(middleware.RequestID)
	router.Use(requestLogger(logger))
	router.Use(middlewares.Decompress)

	if config.ClientIP != nil {
		router.Use(middlewares.ClientIP(config.ClientIP))
	}

	if config.RequestTimeout > 0 {
		router.Use(middleware.Timeout(time.Duration(config.RequestTimeout)))
	}

	compressionLevel := 1

	if config.CompressionLevel != nil {
		compressionLevel = *config.CompressionLevel
	}

	// Only apply compression if level is -1 or between 1 and 9 (skip if 0 or invalid)
	if compressionLevel == -1 || (compressionLevel >= 1 && compressionLevel <= 9) {
		router.Use(middlewares.Compress(compressionLevel))
	}

	if config.MaxBodyKilobytes > 0 {
		router.Use(middlewares.MaxBodySize(config.MaxBodyKilobytes))
	}

	if config.CORS != nil && len(config.CORS.AllowedOrigins) > 0 {
		router.Use(cors.Handler(cors.Options{
			AllowedOrigins:     config.CORS.AllowedOrigins,
			AllowedMethods:     config.CORS.AllowedMethods,
			AllowedHeaders:     config.CORS.AllowedHeaders,
			ExposedHeaders:     config.CORS.ExposedHeaders,
			AllowCredentials:   config.CORS.AllowCredentials,
			MaxAge:             config.CORS.MaxAge,
			OptionsPassthrough: config.CORS.OptionsPassthrough,
			Debug:              logger.Enabled(context.Background(), slog.LevelDebug),
		}))
	}

	return router, nil
}

// requestLogger stores the logger in the request context for httputils.GetRequestLogger.
func requestLogger(logger *slog.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			next.ServeHTTP(w, r.WithContext(httputils.ContextWithLogger(r.Context(), logger)))
		})
	}
}

// ListenAndServe listens and serves the HTTP server.
func ListenAndServe(ctx context.Context, router *chi.Mux, config *ServerConfig) error {
	if config == nil {
		return errServerConfigRequired
	}

	err := config.Validate()
	if err != nil {
		return err
	}

	var shuttingDown atomic.Bool

	router.Get(pathHealthz, healthzHandler(&shuttingDown))

	// One slot per server goroutine, so that neither blocks forever on send.
	serverErr := make(chan error, 2)

	// setup prometheus handler if enabled
	promServer, err := CreatePrometheusServer(router, config.GetPort())
	if err != nil {
		return err
	}

	shutdownTimeout := config.GetShutdownTimeout()

	if promServer != nil {
		defer func() { //nolint:contextcheck
			err := shutdownServer(promServer, shutdownTimeout)
			if err != nil {
				slog.Warn("failed to shutdown prometheus server: " + err.Error())
			}
		}()

		go func() {
			err := promServer.ListenAndServe()
			if !errors.Is(err, http.ErrServerClosed) {
				serverErr <- err
			}
		}()
	}

	server := newHTTPServer(ctx, router, config)

	go func() {
		var err error

		if config.TLSCertFile != "" || config.TLSKeyFile != "" {
			slog.Info("Listening server and serving TLS on " + server.Addr)
			err = server.ListenAndServeTLS(config.TLSCertFile, config.TLSKeyFile)
		} else {
			slog.Info("Listening server on " + server.Addr)
			err = server.ListenAndServe()
		}

		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			serverErr <- err
		}
	}()

	// Wait for interruption.
	select {
	case err := <-serverErr:
		// One of the servers failed: stop the other one too.
		return errors.Join(err, shutdownServer(server, shutdownTimeout)) //nolint:contextcheck
	case <-ctx.Done():
		slog.Info("received the quit signal, exiting...")

		// Fail health checks while still serving, so that load balancers stop
		// sending new requests before the listener closes.
		shuttingDown.Store(true)

		if delay := time.Duration(config.ShutdownDelay); delay > 0 {
			slog.Info("waiting " + delay.String() + " before shutting down")
			time.Sleep(delay)
		}

		// When Shutdown is called, ListenAndServe immediately returns ErrServerClosed.
		return shutdownServer(server, shutdownTimeout) //nolint:contextcheck
	}
}

// healthzHandler responds OK, or 503 Service Unavailable once the server is shutting down.
func healthzHandler(shuttingDown *atomic.Bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		statusCode, body := http.StatusOK, "OK"

		if shuttingDown.Load() {
			statusCode, body = http.StatusServiceUnavailable, "Shutting down"
		}

		w.WriteHeader(statusCode)

		_, err := w.Write([]byte(body))
		if err != nil {
			httputils.GetRequestLogger(r).Error("failed to write response: " + err.Error())
		}
	}
}

// newHTTPServer creates the HTTP server from the config.
func newHTTPServer(ctx context.Context, router http.Handler, config *ServerConfig) *http.Server {
	maxHeaderBytes := http.DefaultMaxHeaderBytes

	if config.MaxHeaderKilobytes > 0 {
		maxHeaderBytes = config.MaxHeaderKilobytes * kilobyte
	}

	return &http.Server{
		Addr: ":" + strconv.Itoa(config.GetPort()),
		// Request contexts keep ctx's values but not its cancellation: ctx is canceled
		// when shutdown starts, and in-flight requests must be allowed to finish.
		BaseContext: func(_ net.Listener) context.Context {
			return context.WithoutCancel(ctx)
		},
		Handler:           router,
		ReadTimeout:       time.Duration(config.ReadTimeout),
		ReadHeaderTimeout: config.GetReadHeaderTimeout(),
		WriteTimeout:      time.Duration(config.WriteTimeout),
		IdleTimeout:       time.Duration(config.IdleTimeout),
		MaxHeaderBytes:    maxHeaderBytes,
	}
}

// shutdownServer gracefully shuts down the server, waiting at most timeout for
// in-flight requests to finish, then closes the remaining connections.
// A timeout of zero or less means no limit.
func shutdownServer(server *http.Server, timeout time.Duration) error {
	ctx := context.Background()

	if timeout > 0 {
		var cancel context.CancelFunc

		ctx, cancel = context.WithTimeout(ctx, timeout)
		defer cancel()
	}

	err := server.Shutdown(ctx)
	if err == nil || errors.Is(err, http.ErrServerClosed) {
		return nil
	}

	return errors.Join(
		fmt.Errorf("graceful shutdown did not complete: %w", err),
		server.Close(),
	)
}

// CreatePrometheusServer creates a Prometheus HTTP server from config.
func CreatePrometheusServer(router *chi.Mux, currentPort int) (*http.Server, error) {
	// setup prometheus handler if enabled
	prometheusEnabled := os.Getenv("OTEL_METRICS_EXPORTER") == "prometheus"
	prometheusPortEnv := os.Getenv("OTEL_EXPORTER_PROMETHEUS_PORT")

	if prometheusEnabled && prometheusPortEnv != "" {
		prometheusPort, err := strconv.Atoi(prometheusPortEnv)
		if err != nil {
			return nil, fmt.Errorf("%w: %s", errPrometheusInvalidPort, prometheusPortEnv)
		}

		if prometheusPort == currentPort {
			router.Handle(pathMetrics, promhttp.Handler())

			return nil, nil
		}

		promServer := createPrometheusServerInternal(prometheusPort)

		slog.Info(
			"Listening prometheus server on " + strconv.Itoa(prometheusPort),
		)

		return promServer, nil
	}

	return nil, nil
}

func createPrometheusServerInternal(port int) *http.Server {
	mux := http.NewServeMux()
	mux.Handle(pathMetrics, promhttp.Handler())

	return &http.Server{
		Addr:              ":" + strconv.Itoa(port),
		Handler:           mux,
		ReadHeaderTimeout: 30 * time.Second,
	}
}
