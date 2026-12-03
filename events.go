package requestmigrations

import "go.laravel.com/web"

// RequestIsMigrating is dispatched via [go.laravel.com/event.Dispatch]
// immediately before a [Migration] transforms an incoming request.
type RequestIsMigrating struct {
	Migration Migration
	Version   string
	Request   *web.Request
}

// RequestHasMigrated is dispatched via [go.laravel.com/event.Dispatch]
// immediately after a [Migration] transforms an incoming request.
type RequestHasMigrated struct {
	Migration Migration
	Version   string
	Request   *web.Request
}

// ResponseIsMigrating is dispatched via [go.laravel.com/event.Dispatch]
// immediately before a [Migration] transforms an outgoing response.
type ResponseIsMigrating struct {
	Migration Migration
	Version   string
	Request   *web.Request
	Response  *web.Response
}

// ResponseHasMigrated is dispatched via [go.laravel.com/event.Dispatch]
// immediately after a [Migration] transforms an outgoing response.
type ResponseHasMigrated struct {
	Migration Migration
	Version   string
	Request   *web.Request
	Response  *web.Response
}
