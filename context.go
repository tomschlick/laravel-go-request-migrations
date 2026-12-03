package requestmigrations

import "context"

type (
	requestVersionOverrideKey  struct{}
	responseVersionOverrideKey struct{}
	resolvedVersionsKey        struct{}
)

type resolvedVersions struct {
	request  string
	response string
	current  string
}

// WithVersion returns a copy of ctx with both the request and response API
// versions overridden to version.
func WithVersion(ctx context.Context, version string) context.Context {
	ctx = WithRequestVersion(ctx, version)

	return WithResponseVersion(ctx, version)
}

// WithRequestVersion returns a copy of ctx with the request API version
// overridden to version.
func WithRequestVersion(ctx context.Context, version string) context.Context {
	return context.WithValue(ctx, requestVersionOverrideKey{}, version)
}

// WithResponseVersion returns a copy of ctx with the response API version
// overridden to version.
func WithResponseVersion(ctx context.Context, version string) context.Context {
	return context.WithValue(ctx, responseVersionOverrideKey{}, version)
}

// RequestVersion returns the active request API version from ctx, or "" if no
// version has been resolved or overridden on ctx.
func RequestVersion(ctx context.Context) string {
	if ctx == nil {
		return ""
	}
	if resolved, ok := ctx.Value(resolvedVersionsKey{}).(resolvedVersions); ok {
		return resolved.request
	}
	if override, ok := ctx.Value(requestVersionOverrideKey{}).(string); ok {
		return override
	}

	return ""
}

// ResponseVersion returns the active response API version from ctx, or "" if no
// version has been resolved or overridden on ctx.
func ResponseVersion(ctx context.Context) string {
	if ctx == nil {
		return ""
	}
	if resolved, ok := ctx.Value(resolvedVersionsKey{}).(resolvedVersions); ok {
		return resolved.response
	}
	if override, ok := ctx.Value(responseVersionOverrideKey{}).(string); ok {
		return override
	}

	return ""
}

// CurrentVersion returns the application's configured current API version from
// ctx, or "" if middleware has not attached version metadata to ctx.
func CurrentVersion(ctx context.Context) string {
	if ctx == nil {
		return ""
	}
	if resolved, ok := ctx.Value(resolvedVersionsKey{}).(resolvedVersions); ok {
		return resolved.current
	}

	return ""
}

func requestVersionOverride(ctx context.Context) (string, bool) {
	if ctx == nil {
		return "", false
	}
	v, ok := ctx.Value(requestVersionOverrideKey{}).(string)

	return v, ok
}

func responseVersionOverride(ctx context.Context) (string, bool) {
	if ctx == nil {
		return "", false
	}
	v, ok := ctx.Value(responseVersionOverrideKey{}).(string)

	return v, ok
}

func withResolvedVersions(ctx context.Context, versions resolvedVersions) context.Context {
	return context.WithValue(ctx, resolvedVersionsKey{}, versions)
}
