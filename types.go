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
	"errors"
	"fmt"
	"time"

	"github.com/relychan/gohttps/middlewares"
	"github.com/relychan/goutils"
)

const (
	pathMetrics = "/metrics"
	pathHealthz = "/healthz"
)

const (
	kilobyte                 = 1024
	defaultShutdownTimeout   = 30 * time.Second
	defaultReadHeaderTimeout = 10 * time.Second
	defaultPort              = 8080
	minPort                  = 1000
	maxPort                  = 65535
)

var (
	errPrometheusInvalidPort  = errors.New("invalid prometheus port")
	errServerConfigRequired   = errors.New("server config is required")
	errInvalidPort            = errors.New("invalid port")
	errTLSCertKeyPairRequired = errors.New("tlsCertFile and tlsKeyFile must be set together")
)

// ServerConfig holds information of required environment variables.
type ServerConfig struct {
	// The port where the server is listening to.
	Port int `env:"PORT" json:"port,omitempty" yaml:"port,omitempty" jsonschema:"default=8080,minimum=1000,maximum=65535"`
	// Level of the logger.
	LogLevel string `env:"LOG_LEVEL" json:"logLevel,omitempty" yaml:"logLevel,omitempty" jsonschema:"enum=INFO,enum=DEBUG,enum=WARN,enum=ERROR,default=INFO"`
	// Level which the server uses to compress response bodies: -1 for the encoder's default,
	// or 1 (fastest) to 9 (best compression). 0 disables response compression. Default is 1.
	CompressionLevel *int `env:"SERVER_COMPRESSION_LEVEL" json:"compressionLevel,omitempty" yaml:"compressionLevel,omitempty" jsonschema:"minimum=-1,maximum=9"`
	// The default timeout of every request. The request context is canceled when it expires,
	// and if the handler then returns without writing a response, the client gets a 504 Gateway Timeout.
	// Handlers that ignore the context are not interrupted.
	RequestTimeout goutils.Duration `env:"SERVER_REQUEST_TIMEOUT" json:"requestTimeout,omitempty" yaml:"requestTimeout,omitempty"`
	// The maximum duration for reading the entire request, including the body.
	// A zero or negative value means there will be no timeout.
	ReadTimeout goutils.Duration `env:"SERVER_READ_TIMEOUT" json:"readTimeout,omitempty" yaml:"readTimeout,omitempty"`
	// The amount of time allowed to read request headers.
	// The connection's read deadline is reset after reading the headers and the Handler can decide what is considered too slow for the body.
	// If zero, the value of ReadTimeout is used, or 10s if ReadTimeout is zero or negative. If negative, there is no timeout.
	ReadHeaderTimeout goutils.Duration `env:"SERVER_READ_HEADER_TIMEOUT" json:"readHeaderTimeout,omitempty" yaml:"readHeaderTimeout,omitempty"`
	// The maximum duration before timing out writes of the response. It is reset whenever a new request's header is read.
	// Like ReadTimeout, it does not let Handlers make decisions on a per-request basis.
	// A zero or negative value means there will be no timeout.
	WriteTimeout goutils.Duration `env:"SERVER_WRITE_TIMEOUT" json:"writeTimeout,omitempty" yaml:"writeTimeout,omitempty"`
	// The maximum amount of time to wait for the next request when keep-alives are enabled.
	// If zero, the value of ReadTimeout is used.
	// If negative, or if zero and ReadTimeout is zero or negative, there is no timeout.
	IdleTimeout goutils.Duration `env:"SERVER_IDLE_TIMEOUT" json:"idleTimeout,omitempty" yaml:"idleTimeout,omitempty"`
	// The maximum amount of time to wait for in-flight requests to finish when the server shuts down.
	// Connections still open after it are closed forcibly. Default is 30s.
	// A negative value means waiting with no limit.
	ShutdownTimeout goutils.Duration `env:"SERVER_SHUTDOWN_TIMEOUT" json:"shutdownTimeout,omitempty" yaml:"shutdownTimeout,omitempty"`
	// How long to keep serving after the quit signal before shutting down, while /healthz returns 503,
	// so that load balancers stop sending new requests first. Default is 0: shut down immediately.
	ShutdownDelay goutils.Duration `env:"SERVER_SHUTDOWN_DELAY" json:"shutdownDelay,omitempty" yaml:"shutdownDelay,omitempty"`
	// The maximum number of bytes the server will read parsing the request header's keys and values, including the request line.
	// It does not limit the size of the request body. If zero, DefaultMaxHeaderBytes is used.
	MaxHeaderKilobytes int `env:"SERVER_MAX_HEADER_KILOBYTES" json:"maxHeaderKilobytes,omitempty" yaml:"maxHeaderKilobytes,omitempty"`
	// The maximum number of bytes the server will read parsing the request body.
	// A zero or negative value means there will be no limit.
	MaxBodyKilobytes int `env:"SERVER_MAX_BODY_KILOBYTES" json:"maxBodyKilobytes,omitempty" yaml:"maxBodyKilobytes,omitempty"`
	// The TLS certificate file to enable TLS connections.
	TLSCertFile string `env:"SERVER_TLS_CERT_FILE" json:"tlsCertFile,omitempty" yaml:"tlsCertFile,omitempty"`
	// The TLS key file to enable TLS connections.
	TLSKeyFile string `env:"SERVER_TLS_KEY_FILE" json:"tlsKeyFile,omitempty" yaml:"tlsKeyFile,omitempty"`
	// The configuration container to setup the CORS middleware.
	CORS *CORSConfig `json:"cors,omitempty" yaml:"cors,omitempty"`
	// The configuration container to setup the client IP middleware.
	ClientIP *middlewares.ClientIPConfig `json:"clientIp,omitempty" yaml:"clientIp,omitempty"`
}

// Validate checks if the configuration is valid.
// NewRouter panics on an invalid client IP configuration: call Validate before it.
func (sc ServerConfig) Validate() error {
	if sc.Port != 0 && (sc.Port < minPort || sc.Port > maxPort) {
		return fmt.Errorf(
			"%w: %d, must be between %d and %d",
			errInvalidPort,
			sc.Port,
			minPort,
			maxPort,
		)
	}

	if (sc.TLSCertFile == "") != (sc.TLSKeyFile == "") {
		return errTLSCertKeyPairRequired
	}

	if sc.ClientIP != nil {
		err := sc.ClientIP.Validate()
		if err != nil {
			return fmt.Errorf("invalid client IP config: %w", err)
		}
	}

	return nil
}

// GetPort returns the port of server. Default is 8080.
func (sc ServerConfig) GetPort() int {
	if sc.Port >= minPort && sc.Port <= maxPort {
		return sc.Port
	}

	return defaultPort
}

// GetShutdownTimeout returns the graceful shutdown timeout. Default is 30s.
// Zero or less means no limit.
func (sc ServerConfig) GetShutdownTimeout() time.Duration {
	switch {
	case sc.ShutdownTimeout > 0:
		return time.Duration(sc.ShutdownTimeout)
	case sc.ShutdownTimeout < 0:
		return 0
	default:
		return defaultShutdownTimeout
	}
}

// GetReadHeaderTimeout returns the timeout to read request headers.
// If zero, ReadTimeout is used, or 10s if ReadTimeout is not positive, so that
// slow clients cannot hold connections open by sending headers slowly.
// A negative value means no timeout.
func (sc ServerConfig) GetReadHeaderTimeout() time.Duration {
	switch {
	case sc.ReadHeaderTimeout > 0:
		return time.Duration(sc.ReadHeaderTimeout)
	case sc.ReadHeaderTimeout < 0:
		return 0
	case sc.ReadTimeout > 0:
		return time.Duration(sc.ReadTimeout)
	default:
		return defaultReadHeaderTimeout
	}
}

// GetLogLevel returns the log level. Default is INFO.
func (sc ServerConfig) GetLogLevel() string {
	if sc.LogLevel != "" {
		return sc.LogLevel
	}

	return "INFO"
}

// CORSConfig represents configurations of CORS.
type CORSConfig struct {
	// AllowedOrigins is a list of origins a cross-domain request can be executed from.
	// If the special "*" value is present in the list, all origins will be allowed.
	// An origin may contain a wildcard (*) to replace 0 or more characters
	// (i.e.: http://*.domain.com). Usage of wildcards implies a small performance penalty.
	// Only one wildcard can be used per origin.
	// CORS is disabled if empty.
	AllowedOrigins []string `env:"SERVER_CORS_ALLOWED_ORIGINS" json:"allowedOrigins,omitempty" yaml:"allowedOrigins,omitempty"`
	// AllowedMethods is a list of methods the client is allowed to use with cross-domain requests.
	// Default value is simple methods (HEAD, GET and POST).
	AllowedMethods []string `env:"SERVER_CORS_ALLOWED_METHODS" json:"allowedMethods,omitempty" yaml:"allowedMethods,omitempty"`
	// AllowedHeaders is list of non simple headers the client is allowed to use with cross-domain requests.
	// If the special "*" value is present in the list, all headers will be allowed.
	// Default value is [] but "Origin" is always appended to the list.
	AllowedHeaders []string `env:"SERVER_CORS_ALLOWED_HEADERS" json:"allowedHeaders,omitempty" yaml:"allowedHeaders,omitempty"`
	// ExposedHeaders indicates which headers are safe to expose to the API of a CORS API specification
	ExposedHeaders []string `env:"SERVER_CORS_EXPOSED_HEADERS" json:"exposedHeaders,omitempty" yaml:"exposedHeaders,omitempty"`
	// MaxAge indicates how long (in seconds) the results of a preflight request can be cached
	MaxAge int `env:"SERVER_CORS_MAX_AGE" json:"maxAge,omitempty" yaml:"maxAge,omitempty" jsonschema:"minimum=0"`
	// AllowCredentials indicates whether the request can include user credentials like cookies,
	// HTTP authentication or client side SSL certificates.
	AllowCredentials bool `env:"SERVER_CORS_ALLOW_CREDENTIALS" json:"allowCredentials,omitempty" yaml:"allowCredentials"`
	// OptionsPassthrough instructs preflight to let other potential next handlers to process the OPTIONS method.
	// Turn this on if your application handles OPTIONS.
	OptionsPassthrough bool `env:"SERVER_CORS_OPTIONS_PASSTHROUGH" json:"optionsPassthrough,omitempty" yaml:"optionsPassthrough,omitempty"`
}
