package cloudflarecachetest_test

import (
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"

	cloudflarecache "github.com/mgknetcom/laravel-cloudflare-cache-go"
	"github.com/mgknetcom/laravel-cloudflare-cache-go/cloudflarecachetest"
	laravel "go.laravel.com"
	"go.laravel.com/httpclienttest"
	"go.laravel.com/laraveltest"
)

func newApp(t testing.TB, vars map[string]string, configure ...func(*cloudflarecache.Config)) *laraveltest.Client {
	t.Helper()
	env := map[string]string{"APP_URL": "https://www.example.com"}
	for k, v := range vars {
		env[k] = v
	}

	return laraveltest.New(t, laravel.Options{
		Packages: []laravel.Package{cloudflarecache.New(configure...)},
	}, laraveltest.Env(env))
}

// recorder is a testing.TB that keeps failures instead of failing the test.
type recorder struct {
	testing.TB
	mu     sync.Mutex
	errors []string
}

func (r *recorder) Helper() {}

func (r *recorder) Errorf(format string, args ...any) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.errors = append(r.errors, fmt.Sprintf(format, args...))
}

func TestTheFakeRecordsPurgesWithoutCredentialsOrRequests(t *testing.T) {
	client := newApp(t, nil)
	api := httpclienttest.New(client)
	fake := cloudflarecachetest.New(t, client)
	ctx := client.Context()
	cache := cloudflarecache.From(ctx)

	if !cache.Enabled() {
		t.Fatal("the fake should count as configured")
	}
	result, err := cache.PurgeURLs(ctx, "/ads", "/ads")
	if err != nil || !result.OK || result.IDs[0] != "fake-1" {
		t.Fatalf("got %+v, %v", result, err)
	}
	_, _ = cache.PurgeTags(ctx, "Cat-1")
	_, _ = cache.PurgeHosts(ctx, "static.example.com")
	_, _ = cache.PurgePrefixes(ctx, "www.example.com/blog")
	_, _ = cache.PurgeEverything(ctx)

	fake.AssertPurgedURLs("/ads", "https://www.example.com/ads")
	fake.AssertPurgedTags("cat-1")
	fake.AssertPurgedHosts("https://static.example.com/x")
	fake.AssertPurgedPrefixes("www.example.com/blog")
	fake.AssertPurgedEverything()
	if got := len(fake.Purges()); got != 5 {
		t.Errorf("recorded %d purges", got)
	}
	api.AssertNothingSent()
}

func TestTheFakeStillValidatesInput(t *testing.T) {
	client := newApp(t, nil)
	fake := cloudflarecachetest.New(t, client)

	if _, err := cloudflarecache.From(client.Context()).PurgeTags(client.Context(), "a,b"); !errors.Is(err, cloudflarecache.ErrInvalidTarget) {
		t.Fatalf("got %v", err)
	}
	fake.AssertNothingPurged()
}

func TestQueuedPurgesAreRecordedWhenTheJobRuns(t *testing.T) {
	client := newApp(t, nil)
	fake := cloudflarecachetest.New(t, client)

	if ok, err := cloudflarecache.From(client.Context()).Queue().PurgeTags(client.Context(), "cat-1"); !ok || err != nil {
		t.Fatalf("got %t, %v", ok, err)
	}
	fake.AssertPurgedTags("cat-1")
}

func TestTheSwitchStillTurnsPurgesOff(t *testing.T) {
	client := newApp(t, map[string]string{"CLOUDFLARE_CACHE_ENABLED": "false"})
	fake := cloudflarecachetest.New(t, client)

	result, err := cloudflarecache.From(client.Context()).PurgeEverything(client.Context())
	if err != nil || !result.Skipped {
		t.Fatalf("got %+v, %v", result, err)
	}
	fake.AssertNothingPurged()
}

func TestFailedAssertionsReportWhatIsMissing(t *testing.T) {
	client := newApp(t, nil)
	r := &recorder{TB: t}
	fake := cloudflarecachetest.New(r, client)
	_, _ = cloudflarecache.From(client.Context()).PurgeURLs(client.Context(), "/a")

	fake.AssertPurgedURLs("/a", "/b")
	fake.AssertPurgedEverything()
	fake.AssertNothingPurged()
	fake.AssertPurgedTags("not,valid")

	if len(r.errors) != 4 || !strings.Contains(r.errors[0], "https://www.example.com/b") || strings.Contains(r.errors[0], "example.com/a,") {
		t.Errorf("failures %q", r.errors)
	}
}

func TestFailWithAndReset(t *testing.T) {
	client := newApp(t, nil)
	fake := cloudflarecachetest.New(t, client)
	cache := cloudflarecache.From(client.Context())
	boom := errors.New("boom")

	fake.FailWith(boom)
	if _, err := cache.PurgeEverything(client.Context()); !errors.Is(err, boom) {
		t.Fatalf("got %v", err)
	}
	fake.AssertNothingPurged()

	fake.FailWith(nil)
	_, _ = cache.PurgeEverything(client.Context())
	fake.AssertPurgedEverything()
	fake.Reset()
	fake.AssertNothingPurged()
}

func TestAFakeCanBeTheConfiguredPurger(t *testing.T) {
	fake := cloudflarecachetest.NewPurger(t, "https://www.example.com")
	client := newApp(t, map[string]string{"CLOUDFLARE_CACHE_ZONE_ID": ""}, func(cfg *cloudflarecache.Config) { cfg.Purger = fake })

	if _, err := cloudflarecache.From(client.Context()).PurgeURLs(client.Context(), "/a"); err != nil {
		t.Fatal(err)
	}
	fake.AssertPurgedURLs("/a")
}

func TestTheFakeIsSafeForConcurrentUse(t *testing.T) {
	client := newApp(t, nil)
	fake := cloudflarecachetest.New(t, client)
	cache := cloudflarecache.From(client.Context())

	var wg sync.WaitGroup
	for i := range 20 {
		wg.Go(func() {
			_, _ = cache.PurgeTags(client.Context(), fmt.Sprintf("tag-%d", i))
			_ = fake.Purges()
		})
	}
	wg.Wait()
	if got := len(fake.Purges()); got != 20 {
		t.Errorf("recorded %d purges", got)
	}
}

func ExampleNew() {
	// In a test:
	//
	//	client := tests.New(t)
	//	purges := cloudflarecachetest.New(t, client)
	//
	//	client.Put("/ads/7", form).AssertRedirect("/ads/7")
	//
	//	purges.AssertPurgedURLs("/ad/7")
	//	purges.AssertPurgedTags("ad-7")
}
