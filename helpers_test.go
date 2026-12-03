package requestmigrations_test

import (
	"io"
	"net/http"
	"testing"

	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/laraveltest"
	"go.laravel.com/routing"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	requestmigrations "github.com/tomschlick/laravel-go-request-migrations"
)

type postBodyMigration struct {
	requestmigrations.BaseMigration
}

func (postBodyMigration) Paths() []string {
	return []string{"api/posts", "api/posts/*"}
}

func (postBodyMigration) MigrateRequest(ctx *requestmigrations.RequestContext) error {
	ctx.Rename("content", "body")

	return nil
}

type postTitleMigration struct {
	requestmigrations.BaseMigration
}

func (postTitleMigration) Paths() []string {
	return []string{"api/posts", "api/posts/*"}
}

func (postTitleMigration) MigrateRequest(ctx *requestmigrations.RequestContext) error {
	ctx.Rename("headline", "title")

	return nil
}

type groupNameMigration struct {
	requestmigrations.BaseMigration
}

func (groupNameMigration) Paths() []string {
	return []string{"api/users/show", "api/posts"}
}

func (groupNameMigration) MigrateResponse(ctx *requestmigrations.ResponseContext) error {
	if first, ok := ctx.Get("name.firstname"); ok {
		ctx.Set("firstname", first)
	}
	if last, ok := ctx.Get("name.lastname"); ok {
		ctx.Set("lastname", last)
	}
	ctx.Delete("name")

	return nil
}

type titleMigration struct {
	requestmigrations.BaseMigration
}

func (titleMigration) Paths() []string {
	return []string{"api/users/show"}
}

func (titleMigration) MigrateResponse(ctx *requestmigrations.ResponseContext) error {
	ctx.Rename("title", "position")

	return nil
}

type queryAndHeaderMigration struct {
	requestmigrations.BaseMigration
}

func (queryAndHeaderMigration) Paths() []string {
	return []string{"api/search", "api/search/*"}
}

func (queryAndHeaderMigration) MigrateRequest(ctx *requestmigrations.RequestContext) error {
	q := ctx.Query()
	if legacy := q.Get("q"); legacy != "" {
		q.Set("query", legacy)
		q.Del("q")
	}
	if q.Get("page") == "" {
		q.Set("page", "1")
	}

	if client := ctx.Header().Get("X-Legacy-Client"); client != "" {
		ctx.Header().Set("X-Client-Name", client)
		ctx.Header().Del("X-Legacy-Client")
	}

	return nil
}

type createPostInput struct {
	Title string `json:"title"`
	Body  string `json:"body"`
}

func (f *createPostInput) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Title, rule.Required),
		rule.Field(&f.Body, rule.Required),
	)
}

type searchQuery struct {
	Query string `json:"query"`
	Page  int    `json:"page"`
}

func (q *searchQuery) Rules() validation.Rules {
	return validation.For(q,
		rule.Field(&q.Query, rule.Required),
	)
}

type uploadInput struct {
	Caption string      `json:"caption"`
	Avatar  *web.Upload `json:"avatar"`
}

func defaultConfig(cfg *requestmigrations.Config) {
	cfg.CurrentVersion = "2017-04-04"
	cfg.Version("2017-01-01")
	cfg.Version("2017-02-02", postBodyMigration{})
	cfg.Version("2017-03-03", groupNameMigration{}, postTitleMigration{}, queryAndHeaderMigration{})
	cfg.Version("2017-04-04", titleMigration{})
}

func newApp(t testing.TB, configure func(cfg *requestmigrations.Config), with ...laraveltest.Option) *laraveltest.Client {
	t.Helper()

	if configure == nil {
		configure = defaultConfig
	}

	return laraveltest.New(t, laravel.Options{
		Packages: []laravel.Package{
			requestmigrations.New(configure),
		},
		Routes: laravel.Routes{
			API: registerAPIRoutes,
		},
	}, with...)
}

func registerAPIRoutes(route *routing.Router, _ *config.Config) {
	route.Get("/users/show", func(r *web.Request) *web.Response {
		return web.JSON(map[string]any{
			"id": 123,
			"name": map[string]any{
				"firstname": "Dwight",
				"lastname":  "Schrute",
			},
			"title": "Assistant to the Regional Manager",
			"skills": []string{
				"bears",
				"beats",
				"battlestar galactica",
			},
			"versions": map[string]string{
				"request":  requestmigrations.RequestVersion(r),
				"response": requestmigrations.ResponseVersion(r),
				"current":  requestmigrations.CurrentVersion(r),
			},
		})
	})

	route.Post("/posts", func(r *web.Request) *web.Response {
		input, err := r.Bind[createPostInput]()
		if err != nil {
			return web.Fail(err)
		}

		return web.JSON(map[string]any{
			"title": input.Title,
			"body":  input.Body,
			"name": map[string]any{
				"firstname": "Jim",
				"lastname":  "Halpert",
			},
		})
	})

	route.Post("/posts/validate", func(r *web.Request) *web.Response {
		input, err := r.Validate[createPostInput]()
		if err != nil {
			return web.Fail(err)
		}

		return web.JSON(map[string]any{
			"title": input.Title,
			"body":  input.Body,
		})
	})

	route.Post("/posts/json", func(r *web.Request) *web.Response {
		input, err := r.JSON[createPostInput]()
		if err != nil {
			return web.Fail(err)
		}

		return web.JSON(map[string]any{
			"title": input.Title,
			"body":  input.Body,
		})
	})

	route.Post("/posts/raw", func(r *web.Request) *web.Response {
		raw, err := io.ReadAll(r.Body)
		if err != nil {
			return web.Fail(err)
		}

		return web.JSON(map[string]any{
			"raw":            string(raw),
			"content_length": r.ContentLength,
		})
	})

	route.Get("/search", func(r *web.Request) *web.Response {
		q, err := r.Query[searchQuery]()
		if err != nil {
			return web.Fail(err)
		}

		return web.JSON(map[string]any{
			"query":  q.Query,
			"page":   q.Page,
			"client": r.Header.Get("X-Client-Name"),
		})
	})

	route.Post("/upload", func(r *web.Request) *web.Response {
		input, err := r.Bind[uploadInput]()
		if err != nil {
			return web.Fail(err)
		}
		fileName := ""
		if input.Avatar != nil {
			fileName = input.Avatar.Name
		}

		return web.JSON(map[string]any{
			"caption": input.Caption,
			"file":    fileName,
			"tag":     r.URL.Query().Get("tag"),
		})
	})

	route.Get("/text", func(*web.Request) *web.Response {
		return web.Text("plain text response")
	})

	route.Delete("/items/{id}", func(*web.Request) *web.Response {
		return web.NoContent()
	})

	route.Get("/stream", func(*web.Request) *web.Response {
		return web.Stream(func(w io.Writer) error {
			_, err := w.Write([]byte("streamed bytes"))
			return err
		}).WithHeader("Content-Type", "application/json")
	})

	route.Get("/items", func(*web.Request) *web.Response {
		return web.JSON([]map[string]any{
			{"id": 1, "label": "first"},
			{"id": 2, "label": "second"},
		})
	})

	route.Get("/health-status", func(*web.Request) *web.Response {
		return web.JSON(map[string]any{"status": "ok"}).WithStatus(http.StatusAccepted)
	})
}
