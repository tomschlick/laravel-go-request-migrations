package requestmigrations_test

import (
	"errors"
	"net/http"
	"net/url"
	"slices"
	"testing"

	"go.laravel.com/web"
	"go.laravel.com/webtest"

	requestmigrations "github.com/tomschlick/laravel-go-request-migrations"
)

func TestForwardJSONMigrationWithBind(t *testing.T) {
	t.Parallel()

	client := newApp(t, nil)

	res := client.
		WithHeader(requestmigrations.DefaultRequestVersionHeader, "2017-01-01").
		WithHeader(requestmigrations.DefaultResponseVersionHeader, "2017-04-04").
		PostJSON("/api/posts", map[string]any{
			"headline": "This is going to be an awesome article!",
			"content":  "Awesome content! I told you!",
		})

	res.AssertOK().
		AssertJSONPath("title", "This is going to be an awesome article!").
		AssertJSONPath("body", "Awesome content! I told you!").
		AssertHeader(requestmigrations.DefaultRequestVersionHeader, "2017-01-01").
		AssertHeader(requestmigrations.DefaultResponseVersionHeader, "2017-04-04").
		AssertHeader(requestmigrations.DefaultCurrentVersionHeader, "2017-04-04")
}

func TestForwardJSONMigrationWithValidate(t *testing.T) {
	t.Parallel()

	client := newApp(t, nil)

	client.
		WithHeader(requestmigrations.DefaultRequestVersionHeader, "2017-01-01").
		PostJSON("/api/posts/validate", map[string]any{
			"headline": "Validated Title",
			"content":  "Validated Body",
		}).
		AssertOK().
		AssertJSON(map[string]any{
			"title": "Validated Title",
			"body":  "Validated Body",
		})

	// Missing required "content" (migrated to "body") fails validation with 422.
	client.
		WithHeader(requestmigrations.DefaultRequestVersionHeader, "2017-01-01").
		PostJSON("/api/posts/validate", map[string]any{
			"headline": "Only Headline",
		}).
		AssertUnprocessable().
		AssertInvalid("body")
}

func TestForwardJSONMigrationWithJSON(t *testing.T) {
	t.Parallel()

	client := newApp(t, nil)

	client.
		WithHeader(requestmigrations.DefaultRequestVersionHeader, "2017-01-01").
		PostJSON("/api/posts/json", map[string]any{
			"headline": "Decoded via r.JSON",
			"content":  "Migrated JSON body",
		}).
		AssertOK().
		AssertExactJSON(map[string]any{
			"title": "Decoded via r.JSON",
			"body":  "Migrated JSON body",
		})
}

func TestForwardFormMigrationWithBindAndValidate(t *testing.T) {
	t.Parallel()

	client := newApp(t, nil)

	form := url.Values{
		"headline": {"Form Headline"},
		"content":  {"Form Content"},
	}

	client.
		WithHeader("Accept", "application/json").
		WithHeader(requestmigrations.DefaultRequestVersionHeader, "2017-01-01").
		Post("/api/posts", form).
		AssertOK().
		AssertJSONPath("title", "Form Headline").
		AssertJSONPath("body", "Form Content")

	client.
		WithHeader("Accept", "application/json").
		WithHeader(requestmigrations.DefaultRequestVersionHeader, "2017-01-01").
		Post("/api/posts/validate", form).
		AssertOK().
		AssertExactJSON(map[string]any{
			"title": "Form Headline",
			"body":  "Form Content",
		})
}

func TestForwardQueryAndHeaderMigrationWithQuery(t *testing.T) {
	t.Parallel()

	client := newApp(t, nil)

	client.
		WithHeader(requestmigrations.DefaultRequestVersionHeader, "2017-01-01").
		WithHeader("X-Legacy-Client", "ios-1.0").
		GetJSON("/api/search?q=beets").
		AssertOK().
		AssertExactJSON(map[string]any{
			"query":  "beets",
			"page":   1,
			"client": "ios-1.0",
		})
}

func TestRequestBodyUntouchedWhenNoMigrationsMatch(t *testing.T) {
	t.Parallel()

	client := newApp(t, nil)

	raw := []byte(`{  "headline" : "raw spacing preserved" , "content" : "untouched" }`)
	client.
		WithHeader("Accept", "application/json").
		WithHeader(requestmigrations.DefaultRequestVersionHeader, "2017-04-04").
		PostBody("/api/posts/raw", "application/json", raw).
		AssertOK().
		AssertJSONPath("raw", string(raw)).
		AssertJSONPath("content_length", len(raw))
}

type uploadQueryMigration struct {
	requestmigrations.BaseMigration
}

func (uploadQueryMigration) Paths() []string { return []string{"api/upload"} }

func (uploadQueryMigration) MigrateRequest(ctx *requestmigrations.RequestContext) error {
	// Attempting to read/write payload on a multipart request must not touch r.Body.
	if _, ok := ctx.Get("caption"); ok {
		return errors.New("expected multipart payload to remain unread")
	}
	ctx.Set("ignored", "value")
	q := ctx.Query()
	q.Set("tag", "migrated-query")

	return nil
}

func TestMultipartBodyLeftUntouched(t *testing.T) {
	t.Parallel()

	client := newApp(t, func(cfg *requestmigrations.Config) {
		cfg.CurrentVersion = "2020-02-01"
		cfg.Version("2020-01-01")
		cfg.Version("2020-02-01", uploadQueryMigration{})
	})

	client.
		WithHeader("Accept", "application/json").
		WithHeader(requestmigrations.DefaultRequestVersionHeader, "2020-01-01").
		Upload("/api/upload", url.Values{"caption": {"Team photo"}}, webtest.File{
			Field:   "avatar",
			Name:    "photo.txt",
			Content: []byte("hello upload"),
		}).
		AssertOK().
		AssertExactJSON(map[string]any{
			"caption": "Team photo",
			"file":    "photo.txt",
			"tag":     "migrated-query",
		}).
		AssertHeader(requestmigrations.DefaultRequestVersionHeader, "2020-01-01")
}

type stepRecorderMigration struct {
	requestmigrations.BaseMigration
	name  string
	paths []string
	log   *[]string
}

func (m stepRecorderMigration) Paths() []string { return m.paths }

func (m stepRecorderMigration) MigrateRequest(ctx *requestmigrations.RequestContext) error {
	*m.log = append(*m.log, "req:"+m.name)
	val, _ := ctx.Get("title")
	s, _ := val.(string)
	ctx.Set("title", s+"->"+m.name)

	return nil
}

func (m stepRecorderMigration) MigrateResponse(ctx *requestmigrations.ResponseContext) error {
	*m.log = append(*m.log, "res:"+m.name)
	val, _ := ctx.Get("title")
	s, _ := val.(string)
	ctx.Set("title", s+"<-"+m.name)

	return nil
}

func TestMultiVersionRequestChainingAndForwardOrder(t *testing.T) {
	t.Parallel()

	var order []string
	client := newApp(t, func(cfg *requestmigrations.Config) {
		cfg.CurrentVersion = "2020-03-01"
		cfg.Version("2020-01-01")
		cfg.Version("2020-02-01",
			stepRecorderMigration{name: "v2a", paths: []string{"api/posts"}, log: &order},
			stepRecorderMigration{name: "v2b", paths: []string{"api/posts"}, log: &order},
		)
		cfg.Version("2020-03-01",
			stepRecorderMigration{name: "v3a", paths: []string{"api/posts"}, log: &order},
			stepRecorderMigration{name: "v3b", paths: []string{"api/posts"}, log: &order},
		)
	})

	client.
		WithHeader(requestmigrations.DefaultRequestVersionHeader, "2020-01-01").
		WithHeader(requestmigrations.DefaultResponseVersionHeader, "2020-03-01").
		PostJSON("/api/posts", map[string]any{
			"title": "start",
			"body":  "ok",
		}).
		AssertOK().
		AssertJSONPath("title", "start->v2a->v2b->v3a->v3b")

	want := []string{"req:v2a", "req:v2b", "req:v3a", "req:v3b"}
	if !slices.Equal(order, want) {
		t.Fatalf("got execution order %v, want %v", order, want)
	}
}

type payloadHelpersRequestMigration struct {
	requestmigrations.BaseMigration
}

func (payloadHelpersRequestMigration) Paths() []string { return []string{"api/posts"} }

func (payloadHelpersRequestMigration) MigrateRequest(ctx *requestmigrations.RequestContext) error {
	// Exercise Get with dot path, Delete, Set, and SetPayload.
	if headline, ok := ctx.Get("meta.headline"); ok {
		ctx.Set("title", headline)
	}
	ctx.Delete("meta")

	if raw, ok := ctx.Payload().(map[string]any); ok {
		if c, exists := raw["raw_content"]; exists {
			raw["body"] = c
			delete(raw, "raw_content")
		}
		ctx.SetPayload(raw)
	}

	ctx.SetQuery(url.Values{"migrated": {"yes"}})

	return nil
}

func TestRequestContextPayloadAndSetQueryHelpers(t *testing.T) {
	t.Parallel()

	client := newApp(t, func(cfg *requestmigrations.Config) {
		cfg.CurrentVersion = "2020-02-01"
		cfg.Version("2020-01-01")
		cfg.Version("2020-02-01", payloadHelpersRequestMigration{})
	})

	res := client.
		WithHeader(requestmigrations.DefaultRequestVersionHeader, "2020-01-01").
		PostJSON("/api/posts", map[string]any{
			"meta":        map[string]any{"headline": "Nested Title"},
			"raw_content": "Payload Body",
		})

	res.AssertOK().
		AssertJSONPath("title", "Nested Title").
		AssertJSONPath("body", "Payload Body")

	if got := res.Request.URL.Query().Get("migrated"); got != "yes" {
		t.Fatalf("got query param migrated=%q, want %q", got, "yes")
	}
}

type failingRequestMigration struct {
	requestmigrations.BaseMigration
}

func (failingRequestMigration) Paths() []string { return []string{"api/posts"} }

func (failingRequestMigration) MigrateRequest(*requestmigrations.RequestContext) error {
	return &web.Error{Status: http.StatusUnprocessableEntity, Message: "cannot migrate legacy post"}
}

func TestRequestMigrationErrorShortCircuits(t *testing.T) {
	t.Parallel()

	client := newApp(t, func(cfg *requestmigrations.Config) {
		cfg.CurrentVersion = "2020-02-01"
		cfg.Version("2020-01-01")
		cfg.Version("2020-02-01", failingRequestMigration{})
	})

	client.
		WithHeader(requestmigrations.DefaultRequestVersionHeader, "2020-01-01").
		PostJSON("/api/posts", map[string]any{"title": "hi", "body": "there"}).
		AssertUnprocessable().
		AssertJSONPath("message", "cannot migrate legacy post")
}

type readOnlyInspectMigration struct {
	requestmigrations.BaseMigration
	seenHeadline *string
}

func (readOnlyInspectMigration) Paths() []string { return []string{"api/posts/raw"} }

func (m readOnlyInspectMigration) MigrateRequest(ctx *requestmigrations.RequestContext) error {
	if v, ok := ctx.Get("headline"); ok {
		*m.seenHeadline, _ = v.(string)
	}

	return nil
}

func TestReadOnlyRequestMigrationRestoresBodyAndHandlesMalformedJSON(t *testing.T) {
	t.Parallel()

	var seen string
	client := newApp(t, func(cfg *requestmigrations.Config) {
		cfg.CurrentVersion = "2020-02-01"
		cfg.Version("2020-01-01")
		cfg.Version("2020-02-01", readOnlyInspectMigration{seenHeadline: &seen})
	})

	raw := []byte(`{ "headline" : "keep exact bytes" }`)
	client.
		WithHeader("Accept", "application/json").
		WithHeader(requestmigrations.DefaultRequestVersionHeader, "2020-01-01").
		PostBody("/api/posts/raw", "application/json", raw).
		AssertOK().
		AssertJSONPath("raw", string(raw)).
		AssertJSONPath("content_length", len(raw))

	if seen != "keep exact bytes" {
		t.Fatalf("migration observed headline=%q, want %q", seen, "keep exact bytes")
	}

	// Malformed JSON body produces 400 Bad Request when migration inspects it.
	client.
		WithHeader("Accept", "application/json").
		WithHeader(requestmigrations.DefaultRequestVersionHeader, "2020-01-01").
		PostBody("/api/posts/raw", "application/json", []byte(`{"broken":`)).
		AssertBadRequest().
		AssertJSONPath("message", "The request body is not valid JSON.")
}

type nestedDotPathMigration struct {
	requestmigrations.BaseMigration
}

func (nestedDotPathMigration) Paths() []string { return []string{"api/posts"} }

func (nestedDotPathMigration) MigrateRequest(ctx *requestmigrations.RequestContext) error {
	if title, ok := ctx.Get("legacy.article.headline"); ok {
		ctx.Set("title", title)
	}
	ctx.Delete("legacy.article.headline")
	ctx.Set("body", "migrated-body")

	return nil
}

func (nestedDotPathMigration) MigrateResponse(ctx *requestmigrations.ResponseContext) error {
	ctx.Set("meta.nested.version", "v1")
	ctx.Delete("name.lastname")

	return nil
}

func TestNestedDotPathSetAndDelete(t *testing.T) {
	t.Parallel()

	client := newApp(t, func(cfg *requestmigrations.Config) {
		cfg.CurrentVersion = "2020-02-01"
		cfg.Version("2020-01-01")
		cfg.Version("2020-02-01", nestedDotPathMigration{})
	})

	client.
		WithHeader(requestmigrations.DefaultRequestVersionHeader, "2020-01-01").
		WithHeader(requestmigrations.DefaultResponseVersionHeader, "2020-01-01").
		PostJSON("/api/posts", map[string]any{
			"legacy": map[string]any{
				"article": map[string]any{
					"headline": "Deep Title",
				},
			},
		}).
		AssertOK().
		AssertJSONPath("title", "Deep Title").
		AssertJSONPath("body", "migrated-body").
		AssertJSONPath("meta.nested.version", "v1").
		AssertJSONPath("name.firstname", "Jim").
		AssertJSONMissingPath("name.lastname")
}
