package requestmigrations_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"

	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/laraveltest"
	"go.laravel.com/routing"
	"go.laravel.com/web"

	requestmigrations "github.com/tomschlick/laravel-go-request-migrations"
)

func TestInvalidRequestVersionReturnsBadRequest(t *testing.T) {
	t.Parallel()

	client := newApp(t, nil)

	res := client.
		WithHeader(requestmigrations.DefaultRequestVersionHeader, "2016-03-03").
		GetJSON("/api/users/show")

	res.AssertBadRequest().
		AssertJSONPath("message", "The request version is invalid").
		AssertErrorWhere(func(err *requestmigrations.InvalidVersionError) bool {
			return err.Kind == "request" && err.Version == "2016-03-03" && err.StatusCode() == http.StatusBadRequest
		})
}

func TestInvalidResponseVersionReturnsBadRequest(t *testing.T) {
	t.Parallel()

	client := newApp(t, nil)

	res := client.
		WithHeader(requestmigrations.DefaultResponseVersionHeader, "2016-03-03").
		GetJSON("/api/users/show")

	res.AssertBadRequest().
		AssertJSONPath("message", "The response version is invalid").
		AssertErrorWhere(func(err *requestmigrations.InvalidVersionError) bool {
			return err.Kind == "response" && err.Version == "2016-03-03" && err.StatusCode() == http.StatusBadRequest
		})
}

type wildcardPathMigration struct {
	requestmigrations.BaseMigration
	patterns []string
}

func (m wildcardPathMigration) Paths() []string { return m.patterns }

func (wildcardPathMigration) MigrateResponse(ctx *requestmigrations.ResponseContext) error {
	ctx.Set("wildcard_matched", true)

	return nil
}

func TestWildcardPathMatching(t *testing.T) {
	t.Parallel()

	client := newApp(t, func(cfg *requestmigrations.Config) {
		cfg.CurrentVersion = "2020-02-01"
		cfg.Version("2020-01-01")
		cfg.Version("2020-02-01", wildcardPathMigration{patterns: []string{"/api/users/*"}})
	})

	client.
		WithHeader(requestmigrations.DefaultResponseVersionHeader, "2020-01-01").
		GetJSON("/api/users/show").
		AssertOK().
		AssertJSONPath("wildcard_matched", true)

	client.
		WithHeader(requestmigrations.DefaultResponseVersionHeader, "2020-01-01").
		PostJSON("/api/posts", map[string]any{"title": "T", "body": "B"}).
		AssertOK().
		AssertJSONMissingPath("wildcard_matched")
}

func TestContextVersionOverridesAndHelpers(t *testing.T) {
	t.Parallel()

	client := newApp(t, func(cfg *requestmigrations.Config) {
		defaultConfig(cfg)
		cfg.VersionResolver = func(*web.Request) (string, string) {
			return "2017-03-03", "2017-03-03"
		}
	})

	// WithVersion overrides both VersionResolver and request headers.
	client.
		WithContext(func(ctx context.Context) context.Context {
			return requestmigrations.WithVersion(ctx, "2017-01-01")
		}).
		WithHeader(requestmigrations.DefaultRequestVersionHeader, "2017-04-04").
		WithHeader(requestmigrations.DefaultResponseVersionHeader, "2017-04-04").
		GetJSON("/api/users/show").
		AssertOK().
		AssertJSONPath("firstname", "Dwight").
		AssertJSONPath("lastname", "Schrute").
		AssertJSONPath("position", "Assistant to the Regional Manager").
		AssertJSONPath("versions.request", "2017-01-01").
		AssertJSONPath("versions.response", "2017-01-01").
		AssertJSONPath("versions.current", "2017-04-04").
		AssertHeader(requestmigrations.DefaultRequestVersionHeader, "2017-01-01").
		AssertHeader(requestmigrations.DefaultResponseVersionHeader, "2017-01-01")

	// WithRequestVersion and WithResponseVersion can be set independently.
	client.
		WithContext(func(ctx context.Context) context.Context {
			ctx = requestmigrations.WithRequestVersion(ctx, "2017-01-01")
			return requestmigrations.WithResponseVersion(ctx, "2017-04-04")
		}).
		WithHeader(requestmigrations.DefaultRequestVersionHeader, "2017-04-04").
		WithHeader(requestmigrations.DefaultResponseVersionHeader, "2017-01-01").
		GetJSON("/api/users/show").
		AssertOK().
		AssertJSONPath("name.firstname", "Dwight").
		AssertJSONPath("title", "Assistant to the Regional Manager").
		AssertJSONPath("versions.request", "2017-01-01").
		AssertJSONPath("versions.response", "2017-04-04").
		AssertHeader(requestmigrations.DefaultRequestVersionHeader, "2017-01-01").
		AssertHeader(requestmigrations.DefaultResponseVersionHeader, "2017-04-04")

	// Pre-middleware context helper reads on plain contexts.
	ctx := requestmigrations.WithRequestVersion(context.Background(), "2017-02-02")
	ctx = requestmigrations.WithResponseVersion(ctx, "2017-03-03")
	if got := requestmigrations.RequestVersion(ctx); got != "2017-02-02" {
		t.Fatalf("RequestVersion(ctx) = %q, want %q", got, "2017-02-02")
	}
	if got := requestmigrations.ResponseVersion(ctx); got != "2017-03-03" {
		t.Fatalf("ResponseVersion(ctx) = %q, want %q", got, "2017-03-03")
	}
	if got := requestmigrations.CurrentVersion(context.Background()); got != "" {
		t.Fatalf("CurrentVersion(bg) = %q, want empty", got)
	}
}

func TestVersionResolverPrecedenceAndFallback(t *testing.T) {
	t.Parallel()

	client := newApp(t, func(cfg *requestmigrations.Config) {
		defaultConfig(cfg)
		cfg.VersionResolver = func(r *web.Request) (string, string) {
			if pinned := r.Header.Get("X-Account-Version"); pinned != "" {
				// Pin response version only; leave request version empty to fall back to header.
				return "", pinned
			}
			return "", ""
		}
	})

	// Response comes from VersionResolver ("2017-02-02"), request falls back to header ("2017-01-01").
	client.
		WithHeader("X-Account-Version", "2017-02-02").
		WithHeader(requestmigrations.DefaultRequestVersionHeader, "2017-01-01").
		WithHeader(requestmigrations.DefaultResponseVersionHeader, "2017-04-04").
		PostJSON("/api/posts", map[string]any{
			"headline": "Resolver Headline",
			"content":  "Resolver Content",
		}).
		AssertOK().
		AssertJSONPath("title", "Resolver Headline").
		AssertJSONPath("body", "Resolver Content").
		AssertJSONPath("firstname", "Jim").
		AssertHeader(requestmigrations.DefaultRequestVersionHeader, "2017-01-01").
		AssertHeader(requestmigrations.DefaultResponseVersionHeader, "2017-02-02")

	// Invalid version returned by VersionResolver produces HTTP 400.
	client.
		WithHeader("X-Account-Version", "1999-01-01").
		GetJSON("/api/users/show").
		AssertBadRequest().
		AssertJSONPath("message", "The response version is invalid")
}

func TestCustomHeaderNamesViaEnv(t *testing.T) {
	t.Parallel()

	client := newApp(t, func(cfg *requestmigrations.Config) {
		cfg.Version("2017-01-01")
		cfg.Version("2017-04-04", titleMigration{})
	}, laraveltest.Env(map[string]string{
		"REQUEST_MIGRATIONS_CURRENT_VERSION":         "2017-04-04",
		"REQUEST_MIGRATIONS_CURRENT_VERSION_HEADER":  "X-Custom-Current",
		"REQUEST_MIGRATIONS_REQUEST_VERSION_HEADER":  "X-Custom-Request",
		"REQUEST_MIGRATIONS_RESPONSE_VERSION_HEADER": "X-Custom-Response",
	}))

	client.
		WithHeader("X-Custom-Request", "2017-01-01").
		WithHeader("X-Custom-Response", "2017-01-01").
		GetJSON("/api/users/show").
		AssertOK().
		AssertJSONPath("position", "Assistant to the Regional Manager").
		AssertHeader("X-Custom-Current", "2017-04-04").
		AssertHeader("X-Custom-Request", "2017-01-01").
		AssertHeader("X-Custom-Response", "2017-01-01")
}

func TestStartupValidationFailures(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name      string
		configure func(cfg *requestmigrations.Config)
	}{
		{
			name:      "empty current version",
			configure: func(cfg *requestmigrations.Config) {},
		},
		{
			name: "current version with control character",
			configure: func(cfg *requestmigrations.Config) {
				cfg.CurrentVersion = "2020-01-01\r\nX-Bad: 1"
			},
		},
		{
			name: "current version missing from registered versions",
			configure: func(cfg *requestmigrations.Config) {
				cfg.CurrentVersion = "2020-02-01"
				cfg.Version("2020-01-01")
			},
		},
		{
			name: "empty header name",
			configure: func(cfg *requestmigrations.Config) {
				cfg.CurrentVersion = "2020-01-01"
				cfg.Headers.CurrentVersion = ""
			},
		},
		{
			name: "invalid header name with spaces",
			configure: func(cfg *requestmigrations.Config) {
				cfg.CurrentVersion = "2020-01-01"
				cfg.Headers.RequestVersion = "X Bad Header"
			},
		},
		{
			name: "duplicate header names case-insensitive",
			configure: func(cfg *requestmigrations.Config) {
				cfg.CurrentVersion = "2020-01-01"
				cfg.Headers.RequestVersion = "x-same-header"
				cfg.Headers.ResponseVersion = "X-Same-Header"
			},
		},
		{
			name: "invalid version key in Versions",
			configure: func(cfg *requestmigrations.Config) {
				cfg.CurrentVersion = "2020-01-01"
				cfg.Version("2020-01-01")
				cfg.Version("bad\nversion")
			},
		},
		{
			name: "nil migration in Versions",
			configure: func(cfg *requestmigrations.Config) {
				cfg.CurrentVersion = "2020-01-01"
				cfg.Version("2020-01-01", nil)
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			_, err := laravel.New(laravel.Options{
				Config: laraveltest.Config(),
				Env:    config.NewEnv(nil),
				Packages: []laravel.Package{
					requestmigrations.New(tc.configure),
				},
			})
			if err == nil {
				t.Fatalf("expected startup error for %s, got nil", tc.name)
			}
			var cfgErr *requestmigrations.InvalidConfigError
			if !errors.As(err, &cfgErr) {
				t.Fatalf("expected *InvalidConfigError for %s, got %T: %v", tc.name, err, err)
			}
		})
	}
}

func TestRegisterIdempotencyAndSortedVersions(t *testing.T) {
	t.Parallel()

	pkg := requestmigrations.New(func(cfg *requestmigrations.Config) {
		cfg.CurrentVersion = "2020-03-01"
		// Register deliberately out of order.
		cfg.Version("2020-03-01", titleMigration{})
		cfg.Version("2020-01-01")
		cfg.Version("2020-02-01", postBodyMigration{})
	})

	for i := range 3 {
		app, err := laravel.New(laravel.Options{
			Config:   laraveltest.Config(),
			Env:      config.NewEnv(nil),
			Packages: []laravel.Package{pkg},
		})
		if err != nil {
			t.Fatalf("register pass %d failed: %v", i+1, err)
		}

		installed := requestmigrations.From(app.Context(t.Context()))
		if installed != pkg {
			t.Fatalf("pass %d: From(ctx) returned unexpected package pointer", i+1)
		}

		wantVersions := []string{"2020-01-01", "2020-02-01", "2020-03-01"}
		if got := installed.Migrator().Versions(); !slices.Equal(got, wantVersions) {
			t.Fatalf("pass %d: Versions() = %v, want %v", i+1, got, wantVersions)
		}

		req := web.NewRequest(httptest.NewRequest(http.MethodPost, "/api/posts", nil))
		needed := installed.Migrator().NeededMigrations("2020-01-01", req)
		if len(needed) != 1 {
			t.Fatalf("pass %d: NeededMigrations len = %d, want 1", i+1, len(needed))
		}

		_ = app.Close()
	}
}

func TestManualMiddlewareAttachmentAndRemoval(t *testing.T) {
	t.Parallel()

	// DisableAutoMiddleware + attach Middleware{} manually to a single route.
	client := laraveltest.New(t, laravel.Options{
		Packages: []laravel.Package{
			requestmigrations.New(func(cfg *requestmigrations.Config) {
				defaultConfig(cfg)
				cfg.DisableAutoMiddleware = true
			}),
		},
		Routes: laravel.Routes{
			API: func(route *routing.Router, _ *config.Config) {
				route.Get("/users/show", func(*web.Request) *web.Response {
					return web.JSON(map[string]any{"title": "Manager"})
				}).Middleware(requestmigrations.Middleware{})

				route.Get("/unversioned", func(*web.Request) *web.Response {
					return web.JSON(map[string]any{"ok": true})
				})
			},
		},
	})

	client.
		WithHeader(requestmigrations.DefaultResponseVersionHeader, "2017-03-03").
		GetJSON("/api/users/show").
		AssertOK().
		AssertJSONPath("position", "Manager").
		AssertHeader(requestmigrations.DefaultCurrentVersionHeader, "2017-04-04")

	client.
		GetJSON("/api/unversioned").
		AssertOK().
		AssertHeaderMissing(requestmigrations.DefaultCurrentVersionHeader)

	// An application can also remove the auto-registered middleware with m.Remove.
	removedClient := newApp(t, nil, laraveltest.OptionFunc(func(_ testing.TB, options *laravel.Options) {
		options.Middleware = func(m *laravel.Middleware, _ *config.Config) {
			m.Remove(requestmigrations.Middleware{})
		}
	}))

	removedClient.
		GetJSON("/api/users/show").
		AssertOK().
		AssertHeaderMissing(requestmigrations.DefaultCurrentVersionHeader)
}

func TestEnvOnlyCurrentVersionAndPackageAccessors(t *testing.T) {
	t.Parallel()

	client := laraveltest.New(t, laravel.Options{
		Packages: []laravel.Package{requestmigrations.New()},
		Routes: laravel.Routes{
			API: registerAPIRoutes,
		},
	}, laraveltest.Env(map[string]string{
		"REQUEST_MIGRATIONS_CURRENT_VERSION": "2026-01-01",
	}))

	pkg := requestmigrations.From(client.Context())
	if got := pkg.Config().CurrentVersion; got != "2026-01-01" {
		t.Fatalf("pkg.Config().CurrentVersion = %q, want %q", got, "2026-01-01")
	}
	if got := pkg.Migrator().CurrentVersion(); got != "2026-01-01" {
		t.Fatalf("pkg.Migrator().CurrentVersion() = %q, want %q", got, "2026-01-01")
	}

	client.GetJSON("/api/users/show").
		AssertOK().
		AssertHeader(requestmigrations.DefaultCurrentVersionHeader, "2026-01-01").
		AssertHeader(requestmigrations.DefaultRequestVersionHeader, "2026-01-01").
		AssertHeader(requestmigrations.DefaultResponseVersionHeader, "2026-01-01")
}
