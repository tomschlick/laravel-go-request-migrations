// Package requestmigrations provides Stripe-style HTTP request and response
// migrations for API versioning in Laravel for Go applications.
package requestmigrations

import (
	"context"
	"sync/atomic"

	laravel "go.laravel.com"
)

type packageState struct {
	cfg      Config
	migrator *Migrator
}

// Package integrates API request and response migrations into a Laravel
// application. Install it in [laravel.Options.Packages] with [New].
type Package struct {
	configure []func(cfg *Config)
	state     atomic.Pointer[packageState]
}

// New returns a new request migrations [Package]. Each configure function runs
// during [Package.Register] after environment variables have been read.
func New(configure ...func(cfg *Config)) *Package {
	return &Package{configure: configure}
}

// Register implements [laravel.Package]. It reads environment defaults, applies
// configure callbacks, validates the resulting configuration eagerly, registers
// the package service, and appends [Middleware] to the API middleware stack
// unless [Config.DisableAutoMiddleware] is true.
//
// Register is idempotent and may be called multiple times on the same Package
// value without duplicating configuration or migrations.
func (p *Package) Register(app *laravel.Registrar) error {
	cfg := configFromEnv(app.Env())
	for _, change := range p.configure {
		if change != nil {
			change(&cfg)
		}
	}

	if err := cfg.validate(); err != nil {
		return err
	}

	if len(cfg.Versions) == 0 {
		cfg.Versions = map[string][]Migration{
			cfg.CurrentVersion: nil,
		}
	}

	finalCfg := cfg.clone()
	p.state.Store(&packageState{
		cfg:      finalCfg,
		migrator: newMigrator(finalCfg),
	})

	app.Services(p)
	if !finalCfg.DisableAutoMiddleware {
		app.Middleware(func(m *laravel.Middleware) {
			m.API.Append(Middleware{Package: p})
		})
	}

	return nil
}

// From returns the request migrations [Package] installed on ctx's application.
// It panics if the application did not register the package in
// [laravel.Options.Packages].
func From(ctx context.Context) *Package {
	return laravel.ServicesOf[*Package](ctx)
}

// Config returns a copy of the package's resolved configuration.
func (p *Package) Config() Config {
	return p.loadState().cfg.clone()
}

// Migrator returns the package's [Migrator].
func (p *Package) Migrator() *Migrator {
	return p.loadState().migrator
}

func (p *Package) loadState() *packageState {
	st := p.state.Load()
	if st == nil {
		panic("requestmigrations: package has not been registered with a Laravel application")
	}

	return st
}
