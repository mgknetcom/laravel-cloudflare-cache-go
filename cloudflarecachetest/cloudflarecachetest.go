// Package cloudflarecachetest records Cloudflare cache purges in tests instead of
// sending them.
//
//	client := tests.New(t)
//	purges := cloudflarecachetest.New(t, client)
//
//	client.Post("/ads/7", form).AssertRedirect("/ads/7")
//
//	purges.AssertPurgedURLs("/ad/7")
//	purges.AssertPurgedTags("ad-7")
package cloudflarecachetest

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"

	cloudflarecache "github.com/mgknetcom/laravel-cloudflare-cache-go"
)

// Purge is one recorded purge call.
type Purge struct {
	Type  cloudflarecache.Type
	Items []string
}

// Fake records purges. Input is still validated by the package, so a bad URL or tag
// fails the code under test. Queued purges are recorded when their job runs, which in
// tests is at once unless the queue is faked. It is safe for concurrent use.
type Fake struct {
	t       testing.TB
	siteURL string
	mu      sync.Mutex
	purges  []Purge
	err     error
}

// New installs a Fake in the application that client tests and returns it. The package
// counts as enabled and configured while the fake is installed, unless
// CLOUDFLARE_CACHE_ENABLED is false.
func New(t testing.TB, client interface{ Context() context.Context }) *Fake {
	t.Helper()
	cache := cloudflarecache.From(client.Context())
	f := &Fake{t: t, siteURL: cache.Config().SiteURL}
	cache.UsePurger(f)
	t.Cleanup(func() { cache.UsePurger(nil) })

	return f
}

// NewPurger returns a Fake that is not installed anywhere, for cloudflarecache.Config.Purger.
// siteURL joins relative paths in the assertions.
func NewPurger(t testing.TB, siteURL string) *Fake {
	return &Fake{t: t, siteURL: siteURL}
}

// Purge records a purge. It implements cloudflarecache.Purger.
func (f *Fake) Purge(_ context.Context, t cloudflarecache.Type, items []string) (cloudflarecache.Result, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return cloudflarecache.Result{Type: t, Items: items}, f.err
	}
	f.purges = append(f.purges, Purge{Type: t, Items: slices.Clone(items)})

	return cloudflarecache.Result{
		Type:  t,
		Items: items,
		OK:    true,
		IDs:   []string{fmt.Sprintf("fake-%d", len(f.purges))},
	}, nil
}

// FailWith makes every later purge return err without recording it. Nil records again.
func (f *Fake) FailWith(err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.err = err
}

// Purges returns the recorded purges in order.
func (f *Fake) Purges() []Purge {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]Purge, len(f.purges))
	for i, p := range f.purges {
		out[i] = Purge{Type: p.Type, Items: slices.Clone(p.Items)}
	}

	return out
}

// Reset forgets the recorded purges.
func (f *Fake) Reset() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.purges = nil
}

// AssertPurgedEverything fails the test unless everything was purged.
func (f *Fake) AssertPurgedEverything() {
	f.t.Helper()
	for _, p := range f.Purges() {
		if p.Type == cloudflarecache.Everything {
			return
		}
	}
	f.t.Errorf("cloudflarecachetest: expected a purge of everything, but there was none")
}

// AssertPurgedURLs fails the test unless every URL was purged (in any purge call).
// Paths starting with "/" are joined to the site URL.
func (f *Fake) AssertPurgedURLs(urls ...string) {
	f.t.Helper()
	f.AssertPurged(cloudflarecache.URLs, urls...)
}

// AssertPurgedTags fails the test unless every tag was purged. Tags compare without case.
func (f *Fake) AssertPurgedTags(tags ...string) {
	f.t.Helper()
	f.AssertPurged(cloudflarecache.Tags, tags...)
}

// AssertPurgedHosts fails the test unless every host was purged.
func (f *Fake) AssertPurgedHosts(hosts ...string) {
	f.t.Helper()
	f.AssertPurged(cloudflarecache.Hosts, hosts...)
}

// AssertPurgedPrefixes fails the test unless every prefix was purged.
func (f *Fake) AssertPurgedPrefixes(prefixes ...string) {
	f.t.Helper()
	f.AssertPurged(cloudflarecache.Prefixes, prefixes...)
}

// AssertNothingPurged fails the test when any purge was recorded.
func (f *Fake) AssertNothingPurged() {
	f.t.Helper()
	if purges := f.Purges(); len(purges) > 0 {
		f.t.Errorf("cloudflarecachetest: expected no purges, but %d were recorded: %v", len(purges), purges)
	}
}

// AssertPurged fails the test unless every value was purged with that type. The
// expected values are normalised as the package normalises purges.
func (f *Fake) AssertPurged(t cloudflarecache.Type, expected ...string) {
	f.t.Helper()
	want, err := cloudflarecache.Normalize(t, f.siteURL, expected...)
	if err != nil {
		f.t.Errorf("cloudflarecachetest: %v", err)

		return
	}
	var purged []string
	for _, p := range f.Purges() {
		if p.Type == t {
			purged = append(purged, p.Items...)
		}
	}
	var missing []string
	for _, w := range want {
		found := slices.ContainsFunc(purged, func(p string) bool {
			if t == cloudflarecache.Tags {
				return strings.EqualFold(p, w)
			}

			return p == w
		})
		if !found {
			missing = append(missing, w)
		}
	}
	if len(missing) > 0 {
		f.t.Errorf("cloudflarecachetest: these %s were not purged: %s (purged: %s)", t, strings.Join(missing, ", "), strings.Join(purged, ", "))
	}
}

var _ cloudflarecache.Purger = (*Fake)(nil)
