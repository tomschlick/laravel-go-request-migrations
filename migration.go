package requestmigrations

import (
	"bytes"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"maps"
	"mime"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"go.laravel.com/web"
)

// Migration transforms incoming requests forward from an older API version to
// a newer version, and outgoing responses backward from a newer version to an
// older version. Embed [BaseMigration] to implement only one direction.
type Migration interface {
	// Paths returns the URL path patterns this migration applies to, matched
	// against the incoming request via [web.Request.Is] (where "*" matches any
	// sequence of characters including slashes).
	Paths() []string
	// MigrateRequest upgrades an incoming request to this migration's version.
	MigrateRequest(ctx *RequestContext) error
	// MigrateResponse downgrades an outgoing response from this migration's
	// version to the previous version.
	MigrateResponse(ctx *ResponseContext) error
}

// BaseMigration provides no-op implementations of [Migration.MigrateRequest]
// and [Migration.MigrateResponse] for one-way migrations.
type BaseMigration struct{}

// MigrateRequest is a no-op default.
func (BaseMigration) MigrateRequest(*RequestContext) error { return nil }

// MigrateResponse is a no-op default.
func (BaseMigration) MigrateResponse(*ResponseContext) error { return nil }

type bodyKind uint8

const (
	bodyKindOther bodyKind = iota
	bodyKindJSON
	bodyKindForm
)

// RequestContext provides structured access to an incoming request's payload,
// query parameters, and headers during forward request migrations.
type RequestContext struct {
	// Request is the underlying Laravel HTTP request.
	Request *web.Request

	kind          bodyKind
	bodyLoaded    bool
	bodyRead      bool
	rawBody       []byte
	bodyErr       error
	payload       any
	payloadDirty  bool
	queryLoaded   bool
	queryDirty    bool
	query         url.Values
	originalQuery url.Values
}

func newRequestContext(r *web.Request) *RequestContext {
	return &RequestContext{
		Request: r,
		kind:    detectRequestBodyKind(r.Header.Get("Content-Type")),
	}
}

func detectRequestBodyKind(contentType string) bodyKind {
	if isJSONContentType(contentType) {
		return bodyKindJSON
	}
	if isFormContentType(contentType) {
		return bodyKindForm
	}

	return bodyKindOther
}

func isJSONContentType(contentType string) bool {
	mediaType, _, err := mime.ParseMediaType(contentType)
	if err != nil {
		return false
	}

	return mediaType == "application/json" || strings.HasSuffix(mediaType, "+json")
}

func isFormContentType(contentType string) bool {
	mediaType, _, err := mime.ParseMediaType(contentType)
	if err != nil {
		return false
	}

	return mediaType == "application/x-www-form-urlencoded"
}

func (c *RequestContext) loadBody() {
	if c.bodyLoaded {
		return
	}
	c.bodyLoaded = true

	if c.kind == bodyKindOther {
		return
	}
	if c.Request.Body == nil || c.Request.Body == http.NoBody {
		return
	}

	raw, err := io.ReadAll(c.Request.Body)
	if err != nil {
		if _, ok := errors.AsType[*web.Error](err); ok {
			c.bodyErr = err
		} else {
			c.bodyErr = &web.Error{
				Status:  http.StatusBadRequest,
				Message: "The request body could not be read.",
				Err:     err,
			}
		}
		return
	}
	c.bodyRead = true
	c.rawBody = raw

	if len(bytes.TrimSpace(raw)) == 0 {
		return
	}

	switch c.kind {
	case bodyKindJSON:
		var value any
		if err := json.Unmarshal(raw, &value); err != nil {
			c.bodyErr = &web.Error{
				Status:  http.StatusBadRequest,
				Message: "The request body is not valid JSON.",
				Err:     err,
			}
			return
		}
		c.payload = value
	case bodyKindForm:
		values, err := url.ParseQuery(string(raw))
		if err != nil {
			c.bodyErr = &web.Error{
				Status:  http.StatusBadRequest,
				Message: "The request body is not a valid form.",
				Err:     err,
			}
			return
		}
		c.payload = formValuesToMap(values)
	}
}

func (c *RequestContext) ensureObject() map[string]any {
	c.loadBody()
	if c.kind == bodyKindOther || c.bodyErr != nil {
		return nil
	}
	if c.payload == nil {
		obj := map[string]any{}
		c.payload = obj
		return obj
	}
	obj, _ := c.payload.(map[string]any)

	return obj
}

// Payload returns the decoded request body (typically map[string]any for JSON
// objects and form bodies, or []any for JSON arrays), or nil when the request
// has no JSON/form body. Mutating the returned map or slice in place is
// persisted back to the request body.
func (c *RequestContext) Payload() any {
	c.loadBody()
	if c.payload != nil && c.kind != bodyKindOther {
		c.payloadDirty = true
	}

	return c.payload
}

// SetPayload replaces the decoded request payload for JSON or form bodies.
func (c *RequestContext) SetPayload(value any) {
	c.loadBody()
	if c.kind == bodyKindOther {
		return
	}
	c.payload = value
	c.payloadDirty = true
}

// Get retrieves the value at path (supporting dot notation such as
// "name.firstname") from the request's JSON object or form payload.
func (c *RequestContext) Get(path string) (any, bool) {
	c.loadBody()
	obj, ok := c.payload.(map[string]any)
	if !ok {
		return nil, false
	}

	return getPath(obj, path)
}

// Set writes value at path (supporting dot notation, creating intermediate
// objects as needed) in the request's JSON object or form payload.
func (c *RequestContext) Set(path string, value any) {
	if path == "" {
		return
	}
	obj := c.ensureObject()
	if obj == nil {
		return
	}
	setPath(obj, path, value)
	c.payloadDirty = true
}

// Delete removes the key at path (supporting dot notation) from the request's
// JSON object or form payload.
func (c *RequestContext) Delete(path string) {
	if path == "" {
		return
	}
	c.loadBody()
	obj, ok := c.payload.(map[string]any)
	if !ok {
		return
	}
	if deletePath(obj, path) {
		c.payloadDirty = true
	}
}

// Rename moves the value at from to to (both supporting dot notation) in the
// request's JSON object or form payload. It returns true if from existed.
func (c *RequestContext) Rename(from, to string) bool {
	if from == "" || to == "" {
		return false
	}
	c.loadBody()
	obj, ok := c.payload.(map[string]any)
	if !ok {
		return false
	}
	if renamePath(obj, from, to) {
		c.payloadDirty = true
		return true
	}

	return false
}

// Query returns the mutable query parameters of the request. Any changes made
// to the returned url.Values are written back to r.URL.RawQuery before the
// handler runs.
func (c *RequestContext) Query() url.Values {
	if !c.queryLoaded {
		c.queryLoaded = true
		c.query = c.Request.URL.Query()
		c.originalQuery = cloneValues(c.query)
	}

	return c.query
}

// SetQuery replaces the request's query parameters immediately.
func (c *RequestContext) SetQuery(values url.Values) {
	c.queryLoaded = true
	c.queryDirty = true
	if values == nil {
		values = url.Values{}
	}
	c.query = values
	c.Request.URL.RawQuery = values.Encode()
}

// Header returns the incoming request's mutable HTTP headers.
func (c *RequestContext) Header() http.Header {
	if c.Request.Header == nil {
		c.Request.Header = http.Header{}
	}

	return c.Request.Header
}

func (c *RequestContext) commit() error {
	if c.bodyErr != nil {
		return c.bodyErr
	}

	if c.queryLoaded && (c.queryDirty || !equalValues(c.query, c.originalQuery)) {
		c.Request.URL.RawQuery = c.query.Encode()
	}

	if c.payloadDirty {
		var encoded []byte
		var err error
		switch c.kind {
		case bodyKindJSON:
			encoded, err = json.Marshal(c.payload)
			if err != nil {
				return fmt.Errorf("requestmigrations: encoding migrated JSON request body: %w", err)
			}
		case bodyKindForm:
			values := mapToFormValues(c.payload)
			encoded = []byte(values.Encode())
		default:
			return nil
		}

		c.Request.Body = io.NopCloser(bytes.NewReader(encoded))
		c.Request.ContentLength = int64(len(encoded))
		c.Request.GetBody = func() (io.ReadCloser, error) {
			return io.NopCloser(bytes.NewReader(encoded)), nil
		}

		return nil
	}

	if c.bodyRead {
		raw := c.rawBody
		c.Request.Body = io.NopCloser(bytes.NewReader(raw))
		c.Request.ContentLength = int64(len(raw))
		c.Request.GetBody = func() (io.ReadCloser, error) {
			return io.NopCloser(bytes.NewReader(raw)), nil
		}
	}

	return nil
}

// ResponseContext provides structured access to an outgoing response's JSON
// payload, HTTP status code, and headers during reverse response migrations.
type ResponseContext struct {
	// Request is the originating Laravel HTTP request.
	Request *web.Request
	// Response is the underlying Laravel HTTP response.
	Response *web.Response

	payload      any
	payloadDirty bool
}

func newResponseContext(r *web.Request, res *web.Response, payload any) *ResponseContext {
	return &ResponseContext{
		Request:  r,
		Response: res,
		payload:  payload,
	}
}

// Payload returns the decoded JSON response body (typically map[string]any or
// []any). Mutating the returned map or slice in place is persisted back to
// Response.Body.
func (c *ResponseContext) Payload() any {
	if c.payload != nil {
		c.payloadDirty = true
	}

	return c.payload
}

// SetPayload replaces the decoded JSON response payload.
func (c *ResponseContext) SetPayload(value any) {
	c.payload = value
	c.payloadDirty = true
}

// Get retrieves the value at path (supporting dot notation) from the response's
// JSON object payload.
func (c *ResponseContext) Get(path string) (any, bool) {
	obj, ok := c.payload.(map[string]any)
	if !ok {
		return nil, false
	}

	return getPath(obj, path)
}

// Set writes value at path (supporting dot notation, creating intermediate
// objects as needed) in the response's JSON object payload.
func (c *ResponseContext) Set(path string, value any) {
	if path == "" {
		return
	}
	if c.payload == nil {
		c.payload = map[string]any{}
	}
	obj, ok := c.payload.(map[string]any)
	if !ok {
		return
	}
	setPath(obj, path, value)
	c.payloadDirty = true
}

// Delete removes the key at path (supporting dot notation) from the response's
// JSON object payload.
func (c *ResponseContext) Delete(path string) {
	if path == "" {
		return
	}
	obj, ok := c.payload.(map[string]any)
	if !ok {
		return
	}
	if deletePath(obj, path) {
		c.payloadDirty = true
	}
}

// Rename moves the value at from to to (both supporting dot notation) in the
// response's JSON object payload. It returns true if from existed.
func (c *ResponseContext) Rename(from, to string) bool {
	if from == "" || to == "" {
		return false
	}
	obj, ok := c.payload.(map[string]any)
	if !ok {
		return false
	}
	if renamePath(obj, from, to) {
		c.payloadDirty = true
		return true
	}

	return false
}

// Status returns the HTTP status code of the response, defaulting to 200 OK
// when unset.
func (c *ResponseContext) Status() int {
	if c.Response.Status == 0 {
		return http.StatusOK
	}

	return c.Response.Status
}

// SetStatus sets the HTTP status code of the response.
func (c *ResponseContext) SetStatus(status int) {
	c.Response.Status = status
}

// Header returns the response's mutable HTTP headers.
func (c *ResponseContext) Header() http.Header {
	if c.Response.Header == nil {
		c.Response.Header = http.Header{}
	}

	return c.Response.Header
}

func getPath(obj map[string]any, path string) (any, bool) {
	if obj == nil || path == "" {
		return nil, false
	}
	if val, ok := obj[path]; ok {
		return val, true
	}
	parts := strings.Split(path, ".")
	var current any = obj
	for _, part := range parts {
		m, ok := current.(map[string]any)
		if !ok {
			return nil, false
		}
		val, exists := m[part]
		if !exists {
			return nil, false
		}
		current = val
	}

	return current, true
}

func setPath(obj map[string]any, path string, value any) {
	parts := strings.Split(path, ".")
	current := obj
	for _, part := range parts[:len(parts)-1] {
		next, ok := current[part].(map[string]any)
		if !ok {
			next = map[string]any{}
			current[part] = next
		}
		current = next
	}
	current[parts[len(parts)-1]] = value
}

func deletePath(obj map[string]any, path string) bool {
	if obj == nil || path == "" {
		return false
	}
	if _, ok := obj[path]; ok {
		delete(obj, path)
		return true
	}
	parts := strings.Split(path, ".")
	current := obj
	for _, part := range parts[:len(parts)-1] {
		next, ok := current[part].(map[string]any)
		if !ok {
			return false
		}
		current = next
	}
	last := parts[len(parts)-1]
	if _, ok := current[last]; !ok {
		return false
	}
	delete(current, last)

	return true
}

func renamePath(obj map[string]any, from, to string) bool {
	val, ok := getPath(obj, from)
	if !ok {
		return false
	}
	if from == to {
		return true
	}
	deletePath(obj, from)
	setPath(obj, to, val)

	return true
}

func formValuesToMap(values url.Values) map[string]any {
	out := make(map[string]any, len(values))
	for k, vals := range values {
		switch len(vals) {
		case 0:
			out[k] = ""
		case 1:
			out[k] = vals[0]
		default:
			out[k] = slices.Clone(vals)
		}
	}

	return out
}

func mapToFormValues(payload any) url.Values {
	values := url.Values{}
	obj, ok := payload.(map[string]any)
	if !ok {
		return values
	}
	writeFormMap(values, "", obj)

	return values
}

func writeFormMap(values url.Values, prefix string, obj map[string]any) {
	for _, key := range slices.Sorted(maps.Keys(obj)) {
		fullKey := key
		if prefix != "" {
			fullKey = prefix + "[" + key + "]"
		}
		writeFormValue(values, fullKey, obj[key])
	}
}

func writeFormValue(values url.Values, key string, value any) {
	switch v := value.(type) {
	case nil:
		return
	case string:
		values.Add(key, v)
	case []string:
		for _, item := range v {
			values.Add(key, item)
		}
	case []any:
		listKey := key
		if !strings.HasSuffix(listKey, "[]") {
			listKey += "[]"
		}
		for _, item := range v {
			if item != nil {
				values.Add(listKey, fmt.Sprint(item))
			}
		}
	case map[string]any:
		writeFormMap(values, key, v)
	default:
		values.Add(key, fmt.Sprint(v))
	}
}

func cloneValues(values url.Values) url.Values {
	cloned := make(url.Values, len(values))
	for k, v := range values {
		cloned[k] = slices.Clone(v)
	}

	return cloned
}

func equalValues(a, b url.Values) bool {
	if len(a) != len(b) {
		return false
	}
	for k, va := range a {
		vb, ok := b[k]
		if !ok || !slices.Equal(va, vb) {
			return false
		}
	}

	return true
}
