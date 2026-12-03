package requestmigrations

import (
	"bytes"
	"encoding/json/v2"
	"fmt"
	"maps"
	"net/http"
	"slices"

	"go.laravel.com/event"
	"go.laravel.com/web"
)

type migrationStep struct {
	version   string
	migration Migration
}

// Migrator resolves and executes request and response migrations across
// configured API versions.
type Migrator struct {
	currentVersion string
	versions       map[string][]Migration
	sortedVersions []string
}

func newMigrator(cfg Config) *Migrator {
	versions := make(map[string][]Migration, len(cfg.Versions))
	for v, list := range cfg.Versions {
		versions[v] = slices.Clone(list)
	}
	sorted := slices.Sorted(maps.Keys(versions))

	return &Migrator{
		currentVersion: cfg.CurrentVersion,
		versions:       versions,
		sortedVersions: sorted,
	}
}

// CurrentVersion returns the configured current API version.
func (m *Migrator) CurrentVersion() string {
	return m.currentVersion
}

// Versions returns all configured API version keys in ascending order.
func (m *Migrator) Versions() []string {
	return slices.Clone(m.sortedVersions)
}

// HasVersion reports whether version is registered in the migrator.
func (m *Migrator) HasVersion(version string) bool {
	_, ok := m.versions[version]

	return ok
}

// NeededMigrations returns the migrations required to bridge targetVersion and
// the current version for r, matched via [web.Request.Is]. Migrations are
// returned in forward execution order (oldest needed version to newest, and in
// registration order within each version).
func (m *Migrator) NeededMigrations(targetVersion string, r *web.Request) []Migration {
	steps := m.neededSteps(targetVersion, r)
	if len(steps) == 0 {
		return nil
	}
	out := make([]Migration, len(steps))
	for i, step := range steps {
		out[i] = step.migration
	}

	return out
}

func (m *Migrator) neededSteps(targetVersion string, r *web.Request) []migrationStep {
	var steps []migrationStep
	for _, version := range m.sortedVersions {
		if version <= targetVersion || version > m.currentVersion {
			continue
		}
		for _, migration := range m.versions[version] {
			if paths := migration.Paths(); len(paths) > 0 && r.Is(paths...) {
				steps = append(steps, migrationStep{
					version:   version,
					migration: migration,
				})
			}
		}
	}

	return steps
}

// MigrateRequest applies all needed request migrations for targetVersion to r
// in forward order (oldest needed version to newest, in registration order
// within each version). It dispatches [RequestIsMigrating] and
// [RequestHasMigrated] around each migration and rewrites r.Body,
// r.ContentLength, and r.URL.RawQuery before returning.
func (m *Migrator) MigrateRequest(r *web.Request, targetVersion string) error {
	steps := m.neededSteps(targetVersion, r)
	if len(steps) == 0 {
		return nil
	}

	ctx := newRequestContext(r)
	for _, step := range steps {
		if err := event.Dispatch(r, RequestIsMigrating{
			Migration: step.migration,
			Version:   step.version,
			Request:   r,
		}); err != nil {
			return err
		}

		if err := step.migration.MigrateRequest(ctx); err != nil {
			return err
		}
		if ctx.bodyErr != nil {
			return ctx.bodyErr
		}

		if err := event.Dispatch(r, RequestHasMigrated{
			Migration: step.migration,
			Version:   step.version,
			Request:   r,
		}); err != nil {
			return err
		}
	}

	return ctx.commit()
}

// MigrateResponse applies all needed response migrations for targetVersion to
// res in reverse order (newest version to oldest needed, and in reverse
// registration order within each version). Non-JSON, 204 No Content, and
// nil-body (streamed/file) responses are left untouched.
func (m *Migrator) MigrateResponse(r *web.Request, res *web.Response, targetVersion string) error {
	steps := m.neededSteps(targetVersion, r)
	if len(steps) == 0 || !isMigratableJSONResponse(res) {
		return nil
	}

	var payload any
	if err := json.Unmarshal(res.Body, &payload); err != nil {
		return nil
	}

	ctx := newResponseContext(r, res, payload)
	for _, step := range slices.Backward(steps) {
		if err := event.Dispatch(r, ResponseIsMigrating{
			Migration: step.migration,
			Version:   step.version,
			Request:   r,
			Response:  res,
		}); err != nil {
			return err
		}

		if err := step.migration.MigrateResponse(ctx); err != nil {
			return err
		}

		if err := event.Dispatch(r, ResponseHasMigrated{
			Migration: step.migration,
			Version:   step.version,
			Request:   r,
			Response:  res,
		}); err != nil {
			return err
		}
	}

	if ctx.payloadDirty {
		encoded, err := json.Marshal(ctx.payload)
		if err != nil {
			return fmt.Errorf("requestmigrations: encoding migrated JSON response body: %w", err)
		}
		res.Body = encoded
		if res.Header != nil {
			res.Header.Del("Content-Length")
		}
	}

	return nil
}

func isMigratableJSONResponse(res *web.Response) bool {
	if res == nil || res.Body == nil || res.Status == http.StatusNoContent || res.Status == http.StatusNotModified {
		return false
	}
	if !isJSONContentType(res.Header.Get("Content-Type")) {
		return false
	}

	return len(bytes.TrimSpace(res.Body)) > 0
}
