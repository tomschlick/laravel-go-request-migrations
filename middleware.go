package requestmigrations

import (
	"net/http"
	"strings"

	"go.laravel.com/web"
)

// Middleware migrates incoming requests forward to the application's current
// API version before the handler runs, migrates outgoing JSON responses
// backward to the requested response version, and attaches API version headers
// to every response.
//
// [Package.Register] appends Middleware to the API middleware stack by default.
// You may also attach Middleware{} directly to any middleware stack or route
// group, in which case it resolves the installed [*Package] from the request
// context via [From].
type Middleware struct {
	// Package is the request migrations package instance. When nil, Handle
	// resolves it from the request context with [From].
	Package *Package
}

// Handle implements [web.Middleware].
func (m Middleware) Handle(r *web.Request, next web.Next) *web.Response {
	pkg := m.Package
	if pkg == nil {
		pkg = From(r)
	}

	st := pkg.loadState()
	cfg := st.cfg
	migrator := st.migrator

	reqVer, resVer := resolveVersions(r, cfg)

	if !migrator.HasVersion(reqVer) {
		err := &InvalidVersionError{Kind: "request", Version: reqVer}
		return web.Fail(&web.Error{
			Status:  http.StatusBadRequest,
			Message: err.Error(),
			Err:     err,
		})
	}

	if !migrator.HasVersion(resVer) {
		err := &InvalidVersionError{Kind: "response", Version: resVer}
		return web.Fail(&web.Error{
			Status:  http.StatusBadRequest,
			Message: err.Error(),
			Err:     err,
		})
	}

	r = r.WithContext(withResolvedVersions(r.Context(), resolvedVersions{
		request:  reqVer,
		response: resVer,
		current:  cfg.CurrentVersion,
	}))

	if err := migrator.MigrateRequest(r, reqVer); err != nil {
		return web.Fail(err)
	}

	res := next(r)
	if res == nil {
		res = web.NoContent()
	}

	if err := migrator.MigrateResponse(r, res, resVer); err != nil {
		return web.Fail(err)
	}

	if res.Header == nil {
		res.Header = http.Header{}
	}
	res.Header.Set(cfg.Headers.CurrentVersion, cfg.CurrentVersion)
	res.Header.Set(cfg.Headers.RequestVersion, reqVer)
	res.Header.Set(cfg.Headers.ResponseVersion, resVer)

	return res
}

func resolveVersions(r *web.Request, cfg Config) (reqVer, resVer string) {
	reqOverride, hasReqOverride := requestVersionOverride(r.Context())
	resOverride, hasResOverride := responseVersionOverride(r.Context())

	var resolvedReq, resolvedRes string
	if cfg.VersionResolver != nil && (!hasReqOverride || reqOverride == "" || !hasResOverride || resOverride == "") {
		resolvedReq, resolvedRes = cfg.VersionResolver(r)
	}

	reqVer = firstNonEmpty(
		reqOverride,
		resolvedReq,
		strings.TrimSpace(r.Header.Get(cfg.Headers.RequestVersion)),
		cfg.CurrentVersion,
	)

	resVer = firstNonEmpty(
		resOverride,
		resolvedRes,
		strings.TrimSpace(r.Header.Get(cfg.Headers.ResponseVersion)),
		cfg.CurrentVersion,
	)

	return reqVer, resVer
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}

	return ""
}
