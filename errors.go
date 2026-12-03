package requestmigrations

import (
	"fmt"
	"net/http"
)

// InvalidVersionError is returned when an incoming request specifies an
// unrecognized API request or response version. It implements StatusCode() int
// so Laravel renders it as HTTP 400 Bad Request.
type InvalidVersionError struct {
	// Kind is either "request" or "response".
	Kind string
	// Version is the unrecognized version value supplied for the request.
	Version string
}

// Error returns a client-safe message describing the invalid version.
func (e *InvalidVersionError) Error() string {
	if e.Kind == "response" {
		return "The response version is invalid"
	}

	return "The request version is invalid"
}

// StatusCode returns [http.StatusBadRequest] (400).
func (*InvalidVersionError) StatusCode() int {
	return http.StatusBadRequest
}

// InvalidConfigError is returned by [Package.Register] when the package
// configuration is invalid, preventing the application from starting with a
// misconfigured version or header setting.
type InvalidConfigError struct {
	// Field identifies the invalid configuration field or setting.
	Field string
	// Message describes why the value is invalid.
	Message string
}

// Error formats the configuration error with its field name when available.
func (e *InvalidConfigError) Error() string {
	if e.Field == "" {
		return fmt.Sprintf("requestmigrations: invalid configuration: %s", e.Message)
	}

	return fmt.Sprintf("requestmigrations: invalid configuration (%s): %s", e.Field, e.Message)
}
