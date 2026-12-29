// Package cloudflarecache purges the Cloudflare cache of one zone from a Laravel Go
// application: everything, URLs, cache tags, hosts or prefixes. Purges can be sent now
// or from the queue, where "purge everything" is debounced. The AddCacheTags middleware
// writes the Cache-Tag header, and the cloudflare-cache:purge and cloudflare-cache:verify
// commands work from the console.
package cloudflarecache

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync/atomic"
	"time"

	laravel "go.laravel.com"
)

// DefaultBaseURL is the Cloudflare API v4 base URL.
const DefaultBaseURL = "https://api.cloudflare.com/client/v4"

// Config holds the package settings. Register fills it from the environment, then
// applies the callbacks given to New.
type Config struct {
	// Enabled is the master switch. Purges are also skipped while ZoneID or APIToken
	// is empty, so local and test environments without keys never send a request.
	// CLOUDFLARE_CACHE_ENABLED, default true.
	Enabled bool
	// ZoneID is the zone to purge. CLOUDFLARE_CACHE_ZONE_ID.
	ZoneID string
	// APIToken needs "Zone > Cache Purge" (and "Zone > Zone > Read" for the verify
	// command) on this one zone. It is never put in jobs, logs or error messages.
	// CLOUDFLARE_CACHE_API_TOKEN.
	APIToken string
	// BaseURL is the API base URL. CLOUDFLARE_CACHE_BASE_URL.
	BaseURL string
	// SiteURL is joined to URL purges that start with "/". It defaults to APP_URL.
	SiteURL string
	// Timeout is the limit for one HTTP request. CLOUDFLARE_CACHE_TIMEOUT in seconds, default 10.
	Timeout time.Duration
	// Retries are extra HTTP attempts on connection errors, 429 and 5xx answers.
	// CLOUDFLARE_CACHE_RETRIES, default 2.
	Retries int
	// RetrySleep is the pause between attempts. CLOUDFLARE_CACHE_RETRY_SLEEP_MS, default 500.
	RetrySleep time.Duration
	// BatchSize is how many URLs, tags, hosts or prefixes go in one request. 30 is the
	// limit on most plans. CLOUDFLARE_CACHE_BATCH_SIZE, default 30.
	BatchSize int
	// Debounce is how long a queued "purge everything" waits. Every other dispatch in
	// that time is merged into it, so many triggers send one request. 0 sends it at
	// once (still de-duplicated while it waits). CLOUDFLARE_CACHE_DEBOUNCE in seconds, default 60.
	Debounce time.Duration
	// Queue says where queued purges go and how they are retried.
	Queue QueueConfig
	// TagHeader is the response header for cache tags. Cloudflare reads "Cache-Tag"
	// and removes it before the response reaches the visitor.
	TagHeader string
	// TagOnlyCacheable writes the tag header only on responses a shared cache may
	// store (no "private" or "no-store" in Cache-Control). Default true.
	TagOnlyCacheable bool
	// Purger replaces the Cloudflare API, for example with a fake in tests. While it is
	// set, Enabled alone decides whether purges are sent; the zone and token are not needed.
	Purger Purger
}

// QueueConfig controls queued purges.
type QueueConfig struct {
	// Connection is the queue connection; empty means the application default.
	// CLOUDFLARE_CACHE_QUEUE_CONNECTION.
	Connection string
	// Name is the queue name; empty means the connection default. CLOUDFLARE_CACHE_QUEUE.
	Name string
	// Tries are the job attempts. CLOUDFLARE_CACHE_QUEUE_TRIES, default 5.
	Tries int
	// Backoff are the waits between job attempts. Default 10s, 1m, 5m.
	Backoff []time.Duration
}

// Purger sends purges whose items are already normalised. The Cloudflare API is the
// default; cloudflarecachetest.Fake records purges instead.
type Purger interface {
	Purge(ctx context.Context, t Type, items []string) (Result, error)
}

// Package registers the service, the queued job and the console commands.
type Package struct {
	configure []func(*Config)
}

// New returns the package. Each configure function changes the settings after they
// were read from the environment.
func New(configure ...func(*Config)) *Package {
	return &Package{configure: configure}
}

// Register installs a fresh service each time the application is built.
func (p *Package) Register(app *laravel.Registrar) error {
	env := app.Env()
	cfg := Config{
		Enabled:          env.Bool("CLOUDFLARE_CACHE_ENABLED", true),
		ZoneID:           strings.TrimSpace(env.String("CLOUDFLARE_CACHE_ZONE_ID", "")),
		APIToken:         strings.TrimSpace(env.String("CLOUDFLARE_CACHE_API_TOKEN", "")),
		BaseURL:          env.String("CLOUDFLARE_CACHE_BASE_URL", DefaultBaseURL),
		Timeout:          time.Duration(env.Int("CLOUDFLARE_CACHE_TIMEOUT", 10)) * time.Second,
		Retries:          env.Int("CLOUDFLARE_CACHE_RETRIES", 2),
		RetrySleep:       time.Duration(env.Int("CLOUDFLARE_CACHE_RETRY_SLEEP_MS", 500)) * time.Millisecond,
		BatchSize:        env.Int("CLOUDFLARE_CACHE_BATCH_SIZE", 30),
		Debounce:         time.Duration(env.Int("CLOUDFLARE_CACHE_DEBOUNCE", 60)) * time.Second,
		TagHeader:        "Cache-Tag",
		TagOnlyCacheable: true,
		Queue: QueueConfig{
			Connection: env.String("CLOUDFLARE_CACHE_QUEUE_CONNECTION", ""),
			Name:       env.String("CLOUDFLARE_CACHE_QUEUE", ""),
			Tries:      env.Int("CLOUDFLARE_CACHE_QUEUE_TRIES", 5),
			Backoff:    []time.Duration{10 * time.Second, time.Minute, 5 * time.Minute},
		},
	}
	if conf := app.Config(); conf != nil {
		cfg.SiteURL = conf.App.URL
	}
	for _, change := range p.configure {
		change(&cfg)
	}
	cfg.Queue.Backoff = append([]time.Duration(nil), cfg.Queue.Backoff...)
	if cfg.BaseURL == "" {
		cfg.BaseURL = DefaultBaseURL
	}
	if err := cfg.validate(); err != nil {
		return err
	}

	app.Services(&Cache{cfg: cfg})
	app.Jobs(PurgeJob{})
	app.Commands(&purgeCommand{}, &verifyCommand{})

	return nil
}

func (cfg Config) validate() error {
	var problems []string
	if cfg.Timeout <= 0 {
		problems = append(problems, "the timeout must be positive (CLOUDFLARE_CACHE_TIMEOUT)")
	}
	if cfg.Retries < 0 || cfg.RetrySleep < 0 {
		problems = append(problems, "retries and the retry sleep cannot be negative (CLOUDFLARE_CACHE_RETRIES, CLOUDFLARE_CACHE_RETRY_SLEEP_MS)")
	}
	if cfg.BatchSize < 1 {
		problems = append(problems, "the batch size must be at least 1 (CLOUDFLARE_CACHE_BATCH_SIZE)")
	}
	if cfg.Debounce < 0 {
		problems = append(problems, "the debounce cannot be negative (CLOUDFLARE_CACHE_DEBOUNCE)")
	}
	if cfg.Queue.Tries < 1 {
		problems = append(problems, "the queue tries must be at least 1 (CLOUDFLARE_CACHE_QUEUE_TRIES)")
	}
	if !validHeaderName(cfg.TagHeader) {
		problems = append(problems, fmt.Sprintf("the tag header %q is not a valid header name", cfg.TagHeader))
	}
	if len(problems) > 0 {
		return errors.New("cloudflarecache: " + strings.Join(problems, "; "))
	}

	return nil
}

func validHeaderName(name string) bool {
	if name == "" {
		return false
	}
	for i := 0; i < len(name); i++ {
		c := name[i]
		if c <= ' ' || c >= 0x7f || strings.IndexByte(`"(),/:;<=>?@[\]{}`, c) >= 0 {
			return false
		}
	}

	return http.CanonicalHeaderKey(name) != ""
}

// From returns the Cache service of the application ctx carries: a handler's request,
// or the ctx of a job, listener or command. It panics when the package is not installed.
func From(ctx context.Context) *Cache {
	return laravel.ServicesOf[*Cache](ctx)
}

// Cache purges the Cloudflare cache of one zone. It is safe for concurrent use.
type Cache struct {
	cfg    Config
	purger atomic.Pointer[purgerBox]
}

type purgerBox struct{ p Purger }

// Format keeps the API token out of fmt output such as %v and %+v.
func (c *Cache) Format(f fmt.State, _ rune) {
	_, _ = fmt.Fprintf(f, "cloudflarecache.Cache{zone: %q, token: [redacted], enabled: %t}", c.cfg.ZoneID, c.Enabled())
}

// Config returns a copy of the settings with the API token removed.
func (c *Cache) Config() Config {
	cfg := c.cfg
	if cfg.APIToken != "" {
		cfg.APIToken = "[redacted]"
	}
	cfg.Queue.Backoff = append([]time.Duration(nil), cfg.Queue.Backoff...)
	cfg.Purger = c.activePurger()

	return cfg
}

// UsePurger replaces how purges are sent, for example with a fake in tests. Nil goes
// back to the Cloudflare API (or to Config.Purger).
func (c *Cache) UsePurger(p Purger) {
	if p == nil {
		c.purger.Store(nil)

		return
	}
	c.purger.Store(&purgerBox{p: p})
}

func (c *Cache) activePurger() Purger {
	if box := c.purger.Load(); box != nil {
		return box.p
	}

	return c.cfg.Purger
}

// Configured reports whether a zone ID and an API token are set, or a Purger replaces the API.
func (c *Cache) Configured() bool {
	return (c.cfg.ZoneID != "" && c.cfg.APIToken != "") || c.activePurger() != nil
}

// Enabled reports whether purges are sent: the switch is on and the package is configured.
func (c *Cache) Enabled() bool {
	return c.cfg.Enabled && c.Configured()
}

// Normalize validates and cleans purge input as a purge would, see the package Normalize.
func (c *Cache) Normalize(t Type, items ...string) ([]string, error) {
	return Normalize(t, c.cfg.SiteURL, items...)
}

// PurgeEverything purges every file of the zone.
func (c *Cache) PurgeEverything(ctx context.Context) (Result, error) {
	return c.Purge(ctx, Everything)
}

// PurgeURLs purges full URLs, or paths starting with "/" that are joined to the site URL.
func (c *Cache) PurgeURLs(ctx context.Context, urls ...string) (Result, error) {
	return c.Purge(ctx, URLs, urls...)
}

// PurgeTags purges every response carrying one of the cache tags.
func (c *Cache) PurgeTags(ctx context.Context, tags ...string) (Result, error) {
	return c.Purge(ctx, Tags, tags...)
}

// PurgeHosts purges every file of the host names.
func (c *Cache) PurgeHosts(ctx context.Context, hosts ...string) (Result, error) {
	return c.Purge(ctx, Hosts, hosts...)
}

// PurgePrefixes purges every URL that starts with "host/path" (a scheme is removed).
func (c *Cache) PurgePrefixes(ctx context.Context, prefixes ...string) (Result, error) {
	return c.Purge(ctx, Prefixes, prefixes...)
}

// Purge validates and sends at once. Bad input returns an *InvalidTargetError even
// when the package is turned off. Nothing is sent (Result.Skipped) when the package is
// turned off or not configured, or when the list is empty after normalisation.
func (c *Cache) Purge(ctx context.Context, t Type, items ...string) (Result, error) {
	normalized, err := c.Normalize(t, items...)
	if err != nil {
		return Result{Type: t}, err
	}
	if (t != Everything && len(normalized) == 0) || !c.Enabled() {
		return skipped(t, normalized), nil
	}
	if p := c.activePurger(); p != nil {
		return p.Purge(ctx, t, normalized)
	}

	return c.sendPurge(ctx, t, normalized)
}

// sendPurge splits the items into requests of BatchSize and stops at the first failed
// one. Run again, it sends every batch again, so a retried purge is never half done.
func (c *Cache) sendPurge(ctx context.Context, t Type, items []string) (Result, error) {
	var bodies []map[string]any
	if t == Everything {
		bodies = []map[string]any{{"purge_everything": true}}
	} else {
		for start := 0; start < len(items); start += c.cfg.BatchSize {
			end := min(start+c.cfg.BatchSize, len(items))
			bodies = append(bodies, map[string]any{t.Key(): items[start:end]})
		}
	}

	result := Result{Type: t, Items: items}
	for _, body := range bodies {
		id, messages, err := c.purgeRequest(ctx, body)
		if err != nil {
			return result, err
		}
		if id != "" {
			result.IDs = append(result.IDs, id)
		}
		result.Messages = append(result.Messages, messages...)
		result.Requests++
	}
	result.OK = true

	return result, nil
}

var _ laravel.Package = (*Package)(nil)
