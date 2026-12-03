package requestmigrations_test

import (
	"net/http"
	"slices"
	"testing"

	requestmigrations "github.com/tomschlick/laravel-go-request-migrations"
)

func TestDefaultCurrentVersionLeavesResponseUnchanged(t *testing.T) {
	t.Parallel()

	client := newApp(t, nil)

	client.GetJSON("/api/users/show").
		AssertOK().
		AssertJSON(map[string]any{
			"id": 123,
			"name": map[string]any{
				"firstname": "Dwight",
				"lastname":  "Schrute",
			},
			"title": "Assistant to the Regional Manager",
			"skills": []any{
				"bears",
				"beats",
				"battlestar galactica",
			},
			"versions": map[string]any{
				"request":  "2017-04-04",
				"response": "2017-04-04",
				"current":  "2017-04-04",
			},
		}).
		AssertHeader(requestmigrations.DefaultCurrentVersionHeader, "2017-04-04").
		AssertHeader(requestmigrations.DefaultRequestVersionHeader, "2017-04-04").
		AssertHeader(requestmigrations.DefaultResponseVersionHeader, "2017-04-04")
}

func TestReverseResponseMigrationDoesNotRunForRequestedVersion(t *testing.T) {
	t.Parallel()

	client := newApp(t, nil)

	client.
		WithHeader(requestmigrations.DefaultRequestVersionHeader, "2017-03-03").
		WithHeader(requestmigrations.DefaultResponseVersionHeader, "2017-03-03").
		GetJSON("/api/users/show").
		AssertOK().
		AssertJSON(map[string]any{
			"id": 123,
			"name": map[string]any{
				"firstname": "Dwight",
				"lastname":  "Schrute",
			},
			"position": "Assistant to the Regional Manager",
		}).
		AssertJSONMissingPath("title").
		AssertHeader(requestmigrations.DefaultCurrentVersionHeader, "2017-04-04").
		AssertHeader(requestmigrations.DefaultRequestVersionHeader, "2017-03-03").
		AssertHeader(requestmigrations.DefaultResponseVersionHeader, "2017-03-03")
}

func TestReverseResponseMigrationChainsMultipleVersions(t *testing.T) {
	t.Parallel()

	client := newApp(t, nil)

	client.
		WithHeader(requestmigrations.DefaultRequestVersionHeader, "2017-02-02").
		WithHeader(requestmigrations.DefaultResponseVersionHeader, "2017-02-02").
		GetJSON("/api/users/show").
		AssertOK().
		AssertJSON(map[string]any{
			"id":        123,
			"firstname": "Dwight",
			"lastname":  "Schrute",
			"position":  "Assistant to the Regional Manager",
		}).
		AssertJSONMissingPath("title").
		AssertJSONMissingPath("name").
		AssertHeader(requestmigrations.DefaultRequestVersionHeader, "2017-02-02").
		AssertHeader(requestmigrations.DefaultResponseVersionHeader, "2017-02-02")
}

func TestResponseIntraVersionReverseOrdering(t *testing.T) {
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
		WithHeader(requestmigrations.DefaultResponseVersionHeader, "2020-01-01").
		PostJSON("/api/posts", map[string]any{
			"title": "start",
			"body":  "ok",
		}).
		AssertOK().
		AssertJSONPath("title", "start->v2a->v2b->v3a->v3b<-v3b<-v3a<-v2b<-v2a")

	want := []string{
		"req:v2a", "req:v2b", "req:v3a", "req:v3b",
		"res:v3b", "res:v3a", "res:v2b", "res:v2a",
	}
	if !slices.Equal(order, want) {
		t.Fatalf("got execution order %v, want %v", order, want)
	}
}

func TestSplitRequestAndResponseVersionHeaders(t *testing.T) {
	t.Parallel()

	client := newApp(t, nil)

	// Old request version (migrates headline/content -> title/body), current response version (keeps nested name).
	client.
		WithHeader(requestmigrations.DefaultRequestVersionHeader, "2017-01-01").
		WithHeader(requestmigrations.DefaultResponseVersionHeader, "2017-04-04").
		PostJSON("/api/posts", map[string]any{
			"headline": "Split Headline",
			"content":  "Split Content",
		}).
		AssertOK().
		AssertJSONPath("title", "Split Headline").
		AssertJSONPath("body", "Split Content").
		AssertJSONPath("name.firstname", "Jim").
		AssertJSONMissingPath("firstname").
		AssertHeader(requestmigrations.DefaultRequestVersionHeader, "2017-01-01").
		AssertHeader(requestmigrations.DefaultResponseVersionHeader, "2017-04-04").
		AssertHeader(requestmigrations.DefaultCurrentVersionHeader, "2017-04-04")

	// Current request version (already title/body), old response version (flattens name).
	client.
		WithHeader(requestmigrations.DefaultRequestVersionHeader, "2017-04-04").
		WithHeader(requestmigrations.DefaultResponseVersionHeader, "2017-02-02").
		PostJSON("/api/posts", map[string]any{
			"title": "Modern Title",
			"body":  "Modern Body",
		}).
		AssertOK().
		AssertJSONPath("title", "Modern Title").
		AssertJSONPath("body", "Modern Body").
		AssertJSONPath("firstname", "Jim").
		AssertJSONPath("lastname", "Halpert").
		AssertJSONMissingPath("name").
		AssertHeader(requestmigrations.DefaultRequestVersionHeader, "2017-04-04").
		AssertHeader(requestmigrations.DefaultResponseVersionHeader, "2017-02-02").
		AssertHeader(requestmigrations.DefaultCurrentVersionHeader, "2017-04-04")
}

type statusAndHeaderResponseMigration struct {
	requestmigrations.BaseMigration
}

func (statusAndHeaderResponseMigration) Paths() []string { return []string{"api/health-status"} }

func (statusAndHeaderResponseMigration) MigrateResponse(ctx *requestmigrations.ResponseContext) error {
	if ctx.Status() == http.StatusAccepted {
		ctx.SetStatus(http.StatusOK)
	}
	ctx.Header().Set("X-Legacy-Migrated", "true")
	ctx.Set("legacy", true)

	return nil
}

type arrayWrapMigration struct {
	requestmigrations.BaseMigration
}

func (arrayWrapMigration) Paths() []string { return []string{"api/items"} }

func (arrayWrapMigration) MigrateResponse(ctx *requestmigrations.ResponseContext) error {
	items, _ := ctx.Payload().([]any)
	ctx.SetPayload(map[string]any{
		"data":  items,
		"count": len(items),
	})

	return nil
}

func TestResponseContextStatusHeaderAndArrayPayloadHelpers(t *testing.T) {
	t.Parallel()

	client := newApp(t, func(cfg *requestmigrations.Config) {
		cfg.CurrentVersion = "2020-02-01"
		cfg.Version("2020-01-01")
		cfg.Version("2020-02-01", statusAndHeaderResponseMigration{}, arrayWrapMigration{})
	})

	client.
		WithHeader(requestmigrations.DefaultResponseVersionHeader, "2020-01-01").
		GetJSON("/api/health-status").
		AssertOK().
		AssertHeader("X-Legacy-Migrated", "true").
		AssertJSONPath("status", "ok").
		AssertJSONPath("legacy", true)

	client.
		WithHeader(requestmigrations.DefaultResponseVersionHeader, "2020-01-01").
		GetJSON("/api/items").
		AssertOK().
		AssertJSONPath("count", 2).
		AssertJSONCount("data", 2)
}

type wildcardResponseMigration struct {
	requestmigrations.BaseMigration
	called *bool
}

func (wildcardResponseMigration) Paths() []string { return []string{"api/*"} }

func (m wildcardResponseMigration) MigrateResponse(ctx *requestmigrations.ResponseContext) error {
	if m.called != nil {
		*m.called = true
	}
	ctx.Set("migrated", true)

	return nil
}

func TestNonJSON204AndNilBodyResponsesPassThroughUntouched(t *testing.T) {
	t.Parallel()

	called := false
	client := newApp(t, func(cfg *requestmigrations.Config) {
		cfg.CurrentVersion = "2020-02-01"
		cfg.Version("2020-01-01")
		cfg.Version("2020-02-01", wildcardResponseMigration{called: &called})
	})

	// Non-JSON text/plain response is untouched.
	resText := client.
		WithHeader(requestmigrations.DefaultResponseVersionHeader, "2020-01-01").
		Get("/api/text").
		AssertOK().
		AssertHeader(requestmigrations.DefaultCurrentVersionHeader, "2020-02-01").
		AssertHeader(requestmigrations.DefaultResponseVersionHeader, "2020-01-01")
	if resText.Body != "plain text response" {
		t.Fatalf("got body %q, want %q", resText.Body, "plain text response")
	}

	// 204 No Content response is untouched.
	resNoContent := client.
		WithHeader(requestmigrations.DefaultResponseVersionHeader, "2020-01-01").
		DeleteJSON("/api/items/1").
		AssertNoContent().
		AssertHeader(requestmigrations.DefaultCurrentVersionHeader, "2020-02-01").
		AssertHeader(requestmigrations.DefaultResponseVersionHeader, "2020-01-01")
	if resNoContent.Body != "" {
		t.Fatalf("expected empty 204 body, got %q", resNoContent.Body)
	}

	// Streamed response (res.Body == nil) is untouched even with JSON Content-Type.
	resStream := client.
		WithHeader(requestmigrations.DefaultResponseVersionHeader, "2020-01-01").
		GetJSON("/api/stream").
		AssertOK().
		AssertHeader(requestmigrations.DefaultCurrentVersionHeader, "2020-02-01").
		AssertHeader(requestmigrations.DefaultResponseVersionHeader, "2020-01-01")
	if resStream.Body != "streamed bytes" {
		t.Fatalf("got streamed body %q, want %q", resStream.Body, "streamed bytes")
	}

	if called {
		t.Fatal("expected response migration not to run on non-JSON, 204, or streamed responses")
	}
}

type failingResponseMigration struct {
	requestmigrations.BaseMigration
}

func (failingResponseMigration) Paths() []string { return []string{"api/users/show"} }

func (failingResponseMigration) MigrateResponse(*requestmigrations.ResponseContext) error {
	return &requestmigrations.InvalidVersionError{Kind: "response", Version: "bad"}
}

func TestResponseMigrationErrorFailsResponse(t *testing.T) {
	t.Parallel()

	client := newApp(t, func(cfg *requestmigrations.Config) {
		cfg.CurrentVersion = "2020-02-01"
		cfg.Version("2020-01-01")
		cfg.Version("2020-02-01", failingResponseMigration{})
	})

	client.
		WithHeader(requestmigrations.DefaultResponseVersionHeader, "2020-01-01").
		GetJSON("/api/users/show").
		AssertBadRequest().
		AssertJSONPath("message", "The response version is invalid")
}
