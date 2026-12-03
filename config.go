package requestmigrations

import (
	"fmt"
	"net/http"
	"slices"
	"strings"

	"go.laravel.com/config"
	"go.laravel.com/web"
)

const (
	// DefaultCurrentVersionHeader is the default response header reporting the
	// application's current (latest) API version.
	DefaultCurrentVersionHeader = "X-Api-Current-Version"
	// DefaultRequestVersionHeader is the default header carrying the requested
	// API version for incoming request payloads.
	DefaultRequestVersionHeader = "X-Api-Request-Version"
	// DefaultResponseVersionHeader is the default header carrying the requested
	// API version for outgoing response payloads.
	DefaultResponseVersionHeader = "X-Api-Response-Version"
)

// HeaderConfig configures the HTTP header names used to read and report API
// versions.
type HeaderConfig struct {
	// CurrentVersion is the response header reporting the application's latest
	// API version. Defaults to [DefaultCurrentVersionHeader]
	// (env: REQUEST_MIGRATIONS_CURRENT_VERSION_HEADER).
	CurrentVersion string
	// RequestVersion is the header used to read and report the request version.
	// Defaults to [DefaultRequestVersionHeader]
	// (env: REQUEST_MIGRATIONS_REQUEST_VERSION_HEADER).
	RequestVersion string
	// ResponseVersion is the header used to read and report the response
	// version. Defaults to [DefaultResponseVersionHeader]
	// (env: REQUEST_MIGRATIONS_RESPONSE_VERSION_HEADER).
	ResponseVersion string
}

// Config holds the settings for the request migrations [Package].
type Config struct {
	// CurrentVersion is the latest API version implemented by the application
	// (for example, "2026-03-01"). Set via REQUEST_MIGRATIONS_CURRENT_VERSION
	// or a configure callback passed to [New].
	CurrentVersion string

	// Headers configures the HTTP headers for reading and writing API versions.
	Headers HeaderConfig

	// Versions maps each supported API version (typically "YYYY-MM-DD", ordered
	// lexicographically) to the migrations introduced in that version. Use
	// [Config.Version] for fluent registration.
	Versions map[string][]Migration

	// VersionResolver optionally resolves the request and response versions for
	// an incoming request (for example, from an authenticated user's pinned API
	// version). Non-empty values returned by VersionResolver take precedence
	// over request headers and CurrentVersion, while per-request context
	// overrides ([WithVersion], [WithRequestVersion], [WithResponseVersion])
	// always take highest precedence.
	VersionResolver func(r *web.Request) (reqVer, resVer string)

	// DisableAutoMiddleware prevents [Package.Register] from automatically
	// appending [Middleware] to the application's API middleware stack. When
	// true, attach [Middleware] manually to a middleware stack or route group.
	// Controlled by REQUEST_MIGRATIONS_AUTO_MIDDLEWARE (default: true).
	DisableAutoMiddleware bool
}

// Version registers a supported API version and any migrations introduced in
// that version. Calling Version multiple times for the same version appends
// migrations in registration order. It returns c for fluent chaining.
func (c *Config) Version(version string, migrations ...Migration) *Config {
	if c.Versions == nil {
		c.Versions = map[string][]Migration{}
	}
	if _, exists := c.Versions[version]; !exists {
		c.Versions[version] = nil
	}
	if len(migrations) > 0 {
		c.Versions[version] = append(c.Versions[version], migrations...)
	}

	return c
}

func configFromEnv(env *config.Env) Config {
	return Config{
		CurrentVersion: env.String("REQUEST_MIGRATIONS_CURRENT_VERSION", ""),
		Headers: HeaderConfig{
			CurrentVersion:  env.String("REQUEST_MIGRATIONS_CURRENT_VERSION_HEADER", DefaultCurrentVersionHeader),
			RequestVersion:  env.String("REQUEST_MIGRATIONS_REQUEST_VERSION_HEADER", DefaultRequestVersionHeader),
			ResponseVersion: env.String("REQUEST_MIGRATIONS_RESPONSE_VERSION_HEADER", DefaultResponseVersionHeader),
		},
		Versions:              map[string][]Migration{},
		DisableAutoMiddleware: !env.Bool("REQUEST_MIGRATIONS_AUTO_MIDDLEWARE", true),
	}
}

func (c Config) clone() Config {
	cloned := c
	if c.Versions != nil {
		cloned.Versions = make(map[string][]Migration, len(c.Versions))
		for version, list := range c.Versions {
			cloned.Versions[version] = slices.Clone(list)
		}
	}

	return cloned
}

func (c Config) validate() error {
	if c.CurrentVersion == "" {
		return &InvalidConfigError{
			Field:   "CurrentVersion",
			Message: "current version must not be empty",
		}
	}
	if !isValidHeaderValue(c.CurrentVersion) {
		return &InvalidConfigError{
			Field:   "CurrentVersion",
			Message: fmt.Sprintf("current version %q is not a valid HTTP header value", c.CurrentVersion),
		}
	}

	headers := []struct {
		field string
		value string
	}{
		{"Headers.CurrentVersion", c.Headers.CurrentVersion},
		{"Headers.RequestVersion", c.Headers.RequestVersion},
		{"Headers.ResponseVersion", c.Headers.ResponseVersion},
	}
	seenHeaders := make(map[string]string, len(headers))
	for _, h := range headers {
		if !isValidHeaderName(h.value) {
			return &InvalidConfigError{
				Field:   h.field,
				Message: fmt.Sprintf("header name %q is not a valid HTTP header token", h.value),
			}
		}
		canonical := http.CanonicalHeaderKey(h.value)
		if prev, exists := seenHeaders[canonical]; exists {
			return &InvalidConfigError{
				Field:   h.field,
				Message: fmt.Sprintf("header name %q duplicates %s", h.value, prev),
			}
		}
		seenHeaders[canonical] = h.field
	}

	if len(c.Versions) > 0 {
		for version, migrations := range c.Versions {
			if !isValidHeaderValue(version) {
				return &InvalidConfigError{
					Field:   "Versions",
					Message: fmt.Sprintf("version %q is not a valid HTTP header value", version),
				}
			}
			for i, m := range migrations {
				if m == nil {
					return &InvalidConfigError{
						Field:   fmt.Sprintf("Versions[%q][%d]", version, i),
						Message: "migration must not be nil",
					}
				}
			}
		}
		if _, ok := c.Versions[c.CurrentVersion]; !ok {
			return &InvalidConfigError{
				Field:   "CurrentVersion",
				Message: fmt.Sprintf("current version %q is not registered in Versions", c.CurrentVersion),
			}
		}
	}

	return nil
}

// isValidHeaderName checks whether name is a non-empty RFC 7230 token.
func isValidHeaderName(name string) bool {
	if name == "" {
		return false
	}
	for i := range len(name) {
		if !isTokenChar(name[i]) {
			return false
		}
	}

	return true
}

func isTokenChar(b byte) bool {
	if b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z' || b >= '0' && b <= '9' {
		return true
	}
	switch b {
	case '!', '#', '$', '%', '&', '\'', '*', '+', '-', '.', '^', '_', '`', '|', '~':
		return true
	}

	return false
}

// isValidHeaderValue checks whether value is non-empty, has no leading or
// trailing whitespace, and contains only printable ASCII characters safe for
// HTTP header values.
func isValidHeaderValue(value string) bool {
	if value == "" || strings.TrimSpace(value) != value {
		return false
	}
	for i := range len(value) {
		b := value[i]
		if b < 0x20 || b > 0x7e {
			return false
		}
	}

	return true
}
