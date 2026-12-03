# laravel-go-request-migrations

Stripe-style HTTP request and response migrations for API versioning in [Laravel for Go](https://go.laravel.com) — a native Go port of [tomschlick/request-migrations](https://github.com/tomschlick/request-migrations).

Instead of maintaining duplicate controllers and handlers for every historical API version, write your application against the **latest** API schema and define small, composable migrations for each breaking change:

- **Incoming requests** from older clients are migrated **forward** (oldest needed version → current version) *before* your handlers run, so `r.Bind[T]()`, `r.Validate[T]()`, `r.JSON[T]()`, and `r.Query[T]()` transparently receive the latest schema.
- **Outgoing JSON responses** are migrated **backward** (current version → requested response version, in reverse registration order within each version) so older clients receive the exact payload shape they expect.

## Requirements

- Go 1.27+ (uses `encoding/json/v2`)
- `go.laravel.com`

## Installation

```shell
go get github.com/tomschlick/laravel-go-request-migrations
```

Register the package in `bootstrap/app.go`:

```go
package bootstrap

import (
	laravel "go.laravel.com"

	requestmigrations "github.com/tomschlick/laravel-go-request-migrations"
)

func Options() laravel.Options {
	return laravel.Options{
		Packages: []laravel.Package{
			requestmigrations.New(func(cfg *requestmigrations.Config) {
				cfg.CurrentVersion = "2026-03-01"
				cfg.Version("2026-01-01")
				cfg.Version("2026-02-01", PostBodyMigration{})
				cfg.Version("2026-03-01", GroupNameMigration{}, PostTitleMigration{})
			}),
		},
		// ...
	}
}
```

By default, `Package.Register` appends `requestmigrations.Middleware` to the application's API middleware stack (`m.API`) and validates your configuration eagerly at startup.

## Writing Migrations

Implement the `Migration` interface. Embed `requestmigrations.BaseMigration` when a migration only needs to transform one direction (request-only or response-only).

### Request Migration

```go
package migrations

import requestmigrations "github.com/tomschlick/laravel-go-request-migrations"

type PostTitleMigration struct {
	requestmigrations.BaseMigration
}

func (PostTitleMigration) Paths() []string {
	return []string{"api/posts", "api/posts/*"}
}

func (PostTitleMigration) MigrateRequest(ctx *requestmigrations.RequestContext) error {
	ctx.Rename("headline", "title")
	return nil
}
```

### Response Migration

```go
package migrations

import requestmigrations "github.com/tomschlick/laravel-go-request-migrations"

type GroupNameMigration struct {
	requestmigrations.BaseMigration
}

func (GroupNameMigration) Paths() []string {
	return []string{"api/users/*"}
}

func (GroupNameMigration) MigrateResponse(ctx *requestmigrations.ResponseContext) error {
	if first, ok := ctx.Get("name.firstname"); ok {
		ctx.Set("firstname", first)
	}
	if last, ok := ctx.Get("name.lastname"); ok {
		ctx.Set("lastname", last)
	}
	ctx.Delete("name")

	return nil
}
```

### Context Helpers

`RequestContext` exposes:
- `Request *web.Request`
- JSON / form payload helpers (supporting dot notation like `"name.firstname"`): `Payload()`, `SetPayload(v)`, `Get(path)`, `Set(path, v)`, `Delete(path)`, `Rename(from, to)`
- Query helpers: `Query()`, `SetQuery(values)`
- Header helper: `Header()`

`ResponseContext` exposes:
- `Request *web.Request` and `Response *web.Response`
- JSON payload helpers (supporting dot notation): `Payload()`, `SetPayload(v)`, `Get(path)`, `Set(path, v)`, `Delete(path)`, `Rename(from, to)`
- Status and header helpers: `Status()`, `SetStatus(code)`, `Header()`

### Body & Response Passthrough Behavior

- **Requests**: JSON (`application/json`, `*+json`) and `application/x-www-form-urlencoded` bodies are decoded lazily and rewritten (`r.Body` and `r.ContentLength`) before `next(r)` executes so `r.Bind[T]()`, `r.Validate[T]()`, `r.JSON[T]()`, and `r.Query[T]()` see migrated data transparently. `r.Body` is left untouched when no request migrations match or for `multipart/form-data` and other content types.
- **Responses**: Streamed/file responses (`res.Body == nil`), `204 No Content`, and non-JSON responses are left untouched while still receiving the API version headers.

## Configuration & Environment Variables

| Environment Variable | Config Field | Default |
| --- | --- | --- |
| `REQUEST_MIGRATIONS_CURRENT_VERSION` | `Config.CurrentVersion` | `""` (required) |
| `REQUEST_MIGRATIONS_CURRENT_VERSION_HEADER` | `Config.Headers.CurrentVersion` | `X-Api-Current-Version` |
| `REQUEST_MIGRATIONS_REQUEST_VERSION_HEADER` | `Config.Headers.RequestVersion` | `X-Api-Request-Version` |
| `REQUEST_MIGRATIONS_RESPONSE_VERSION_HEADER` | `Config.Headers.ResponseVersion` | `X-Api-Response-Version` |
| `REQUEST_MIGRATIONS_AUTO_MIDDLEWARE` | `!Config.DisableAutoMiddleware` | `true` |

If `CurrentVersion` is empty, not present in `Versions`, or any header name/version value is invalid for HTTP headers, `Package.Register` returns an `*InvalidConfigError` and prevents the application from booting.

## Version Resolution Precedence

For each incoming request, request and response versions are resolved independently in the following order:

1. **Per-request context override**: `WithVersion(ctx, v)`, `WithRequestVersion(ctx, v)`, or `WithResponseVersion(ctx, v)`
2. **Custom `VersionResolver`**: `cfg.VersionResolver = func(r *web.Request) (reqVer, resVer string) { ... }` (for example, pinning a version to an authenticated account)
3. **Request headers**: `X-Api-Request-Version` and `X-Api-Response-Version`
4. **Default**: `Config.CurrentVersion`

Unrecognized request or response versions fail immediately with HTTP `400 Bad Request` (`*InvalidVersionError` wrapped in `*web.Error`).

Inside handlers and downstream code, inspect active versions with:

```go
reqVer := requestmigrations.RequestVersion(r)
resVer := requestmigrations.ResponseVersion(r)
curVer := requestmigrations.CurrentVersion(r)
```

### Pinning a Version in Middleware

```go
func PinAccountVersion(r *web.Request, next web.Next) *web.Response {
	if user := r.User[models.User](); user != nil && user.APIVersion != "" {
		r = r.WithContext(requestmigrations.WithVersion(r, user.APIVersion))
	}

	return next(r)
}
```

### Manual Middleware Placement

To attach the middleware to specific routes or the global stack instead of `m.API`, set `cfg.DisableAutoMiddleware = true` (or remove it with `m.Remove(requestmigrations.Middleware{})`) and attach `requestmigrations.Middleware{}` wherever needed:

```go
route.Prefix("/v1").Middleware(requestmigrations.Middleware{}).Group(func(route *routing.Router) {
	route.Post("/posts", posts.Store)
})
```

## Events

Each executed migration dispatches Laravel events via `event.Dispatch(r, ...)`:

- `requestmigrations.RequestIsMigrating`
- `requestmigrations.RequestHasMigrated`
- `requestmigrations.ResponseIsMigrating`
- `requestmigrations.ResponseHasMigrated`

These can be observed with standard Laravel listeners or asserted in tests with `go.laravel.com/eventtest`.

## Testing

```shell
test -z "$(gofmt -l .)"
go vet ./...
go test -race ./...
```

## License

The MIT License (MIT). Please see [LICENSE](LICENSE) for more information.
