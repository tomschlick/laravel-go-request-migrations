package requestmigrations_test

import (
	"slices"
	"testing"

	"go.laravel.com/eventtest"

	requestmigrations "github.com/tomschlick/laravel-go-request-migrations"
)

func TestAllFourMigrationEventsDispatched(t *testing.T) {
	t.Parallel()

	client := newApp(t, nil)
	events := eventtest.New(client)

	client.
		WithHeader(requestmigrations.DefaultRequestVersionHeader, "2017-01-01").
		WithHeader(requestmigrations.DefaultResponseVersionHeader, "2017-01-01").
		PostJSON("/api/posts", map[string]any{
			"headline": "This is going to be an awesome article!",
			"content":  "Awesome content! I told you!",
		}).
		AssertOK().
		AssertJSONPath("title", "This is going to be an awesome article!").
		AssertJSONPath("body", "Awesome content! I told you!").
		AssertJSONPath("firstname", "Jim").
		AssertJSONPath("lastname", "Halpert")

	// For /api/posts from 2017-01-01:
	// 2017-02-02: postBodyMigration
	// 2017-03-03: groupNameMigration, postTitleMigration
	events.AssertDispatchedTimes[requestmigrations.RequestIsMigrating](3)
	events.AssertDispatchedTimes[requestmigrations.RequestHasMigrated](3)
	events.AssertDispatchedTimes[requestmigrations.ResponseIsMigrating](3)
	events.AssertDispatchedTimes[requestmigrations.ResponseHasMigrated](3)

	reqStart := events.Dispatched[requestmigrations.RequestIsMigrating]()
	var reqVersions []string
	for _, e := range reqStart {
		reqVersions = append(reqVersions, e.Version)
		if e.Request == nil {
			t.Fatal("expected non-nil Request on RequestIsMigrating event")
		}
	}
	wantReqVersions := []string{"2017-02-02", "2017-03-03", "2017-03-03"}
	if !slices.Equal(reqVersions, wantReqVersions) {
		t.Fatalf("RequestIsMigrating versions = %v, want %v", reqVersions, wantReqVersions)
	}
	if _, ok := reqStart[0].Migration.(postBodyMigration); !ok {
		t.Fatalf("reqStart[0] = %T, want postBodyMigration", reqStart[0].Migration)
	}
	if _, ok := reqStart[1].Migration.(groupNameMigration); !ok {
		t.Fatalf("reqStart[1] = %T, want groupNameMigration", reqStart[1].Migration)
	}
	if _, ok := reqStart[2].Migration.(postTitleMigration); !ok {
		t.Fatalf("reqStart[2] = %T, want postTitleMigration", reqStart[2].Migration)
	}

	// Response events fire in reverse order (including intra-version reverse order).
	resStart := events.Dispatched[requestmigrations.ResponseIsMigrating]()
	var resVersions []string
	for _, e := range resStart {
		resVersions = append(resVersions, e.Version)
		if e.Request == nil || e.Response == nil {
			t.Fatal("expected non-nil Request and Response on ResponseIsMigrating event")
		}
	}
	wantResVersions := []string{"2017-03-03", "2017-03-03", "2017-02-02"}
	if !slices.Equal(resVersions, wantResVersions) {
		t.Fatalf("ResponseIsMigrating versions = %v, want %v", resVersions, wantResVersions)
	}
	if _, ok := resStart[0].Migration.(postTitleMigration); !ok {
		t.Fatalf("resStart[0] = %T, want postTitleMigration", resStart[0].Migration)
	}
	if _, ok := resStart[1].Migration.(groupNameMigration); !ok {
		t.Fatalf("resStart[1] = %T, want groupNameMigration", resStart[1].Migration)
	}
	if _, ok := resStart[2].Migration.(postBodyMigration); !ok {
		t.Fatalf("resStart[2] = %T, want postBodyMigration", resStart[2].Migration)
	}

	events.AssertDispatched(func(e requestmigrations.RequestHasMigrated) bool {
		_, ok := e.Migration.(postBodyMigration)
		return ok && e.Version == "2017-02-02" && e.Request != nil
	})
	events.AssertDispatched(func(e requestmigrations.ResponseHasMigrated) bool {
		_, ok := e.Migration.(groupNameMigration)
		return ok && e.Version == "2017-03-03" && e.Response != nil
	})
}

func TestNoEventsDispatchedOnCurrentVersion(t *testing.T) {
	t.Parallel()

	client := newApp(t, nil)
	events := eventtest.New(client)

	client.GetJSON("/api/users/show").AssertOK()

	events.AssertNothingDispatched()
}

func TestNoEventsDispatchedWhenPathDoesNotMatch(t *testing.T) {
	t.Parallel()

	client := newApp(t, nil)
	events := eventtest.New(client)

	client.
		WithHeader(requestmigrations.DefaultRequestVersionHeader, "2017-01-01").
		WithHeader(requestmigrations.DefaultResponseVersionHeader, "2017-01-01").
		GetJSON("/api/items").
		AssertOK()

	events.AssertNothingDispatched()
}

func TestNoResponseEventsForNonJSONOrNoContent(t *testing.T) {
	t.Parallel()

	client := newApp(t, func(cfg *requestmigrations.Config) {
		cfg.CurrentVersion = "2020-02-01"
		cfg.Version("2020-01-01")
		cfg.Version("2020-02-01", wildcardResponseMigration{})
	})
	events := eventtest.New(client)

	client.
		WithHeader(requestmigrations.DefaultRequestVersionHeader, "2020-02-01").
		WithHeader(requestmigrations.DefaultResponseVersionHeader, "2020-01-01").
		Get("/api/text").
		AssertOK()

	client.
		WithHeader(requestmigrations.DefaultRequestVersionHeader, "2020-02-01").
		WithHeader(requestmigrations.DefaultResponseVersionHeader, "2020-01-01").
		DeleteJSON("/api/items/1").
		AssertNoContent()

	events.AssertNotDispatched[requestmigrations.ResponseIsMigrating]()
	events.AssertNotDispatched[requestmigrations.ResponseHasMigrated]()
}
