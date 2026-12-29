package cloudflarecache

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"log/slog"
	"strings"
	"time"

	"go.laravel.com/queue"
)

// PurgeJob sends one purge from the queue. Its payload holds only the purge type, the
// normalised list and the retry settings; the API token is read from the application
// when the job runs.
//
// A list purge is unique while it waits or runs, so the same purge is not queued twice.
// "Purge everything" is debounced instead: it waits Config.Debounce, and dispatches in
// that time are merged into one request.
type PurgeJob struct {
	Type  Type     `json:"type"`
	Items []string `json:"items,omitempty"`
	// DebounceMS is the debounce of "purge everything" in milliseconds.
	DebounceMS int64 `json:"debounce_ms,omitempty"`
	// Tries are the job attempts.
	Tries int `json:"tries,omitempty"`
	// BackoffMS are the waits between attempts in milliseconds.
	BackoffMS []int64 `json:"backoff_ms,omitempty"`
}

// JobName keeps the queued name stable if the type moves.
func (PurgeJob) JobName() string { return "cloudflare-cache.purge" }

// JobOptions returns the retries, the queue and the uniqueness of the purge.
func (j PurgeJob) JobOptions() queue.Options {
	options := queue.Options{Tries: max(1, j.Tries)}
	for _, ms := range j.BackoffMS {
		options.Backoff = append(options.Backoff, time.Duration(ms)*time.Millisecond)
	}
	debounce := time.Duration(j.DebounceMS) * time.Millisecond
	if j.Type == Everything && debounce > 0 {
		options.DebounceFor = debounce
		options.MaxWait = debounce
	} else {
		options.UniqueFor = 5 * time.Minute
	}

	return options
}

// UniqueID tells list purges apart: the same type and list is one purge. Tags compare
// without case, as Cloudflare compares them.
func (j PurgeJob) UniqueID() string {
	key := strings.Join(j.Items, "\n")
	if j.Type == Tags {
		key = strings.ToLower(key)
	}
	sum := sha256.Sum256([]byte(key))

	return j.Type.Key() + ":" + hex.EncodeToString(sum[:16])
}

// DebounceID groups "purge everything" dispatches.
func (j PurgeJob) DebounceID() string { return j.Type.Key() }

// Handle sends the purge with the application's settings.
func (j PurgeJob) Handle(ctx context.Context) error {
	_, err := From(ctx).Purge(ctx, j.Type, j.Items...)

	return err
}

// Failed logs the final failure without the token.
func (j PurgeJob) Failed(ctx context.Context, err error) error {
	attrs := []any{"type", j.Type.String(), "count", len(j.Items)}
	if err != nil {
		attrs = append(attrs, "error", redact(err.Error(), From(ctx).cfg.APIToken))
	}
	var api *APIError
	if errors.As(err, &api) {
		attrs = append(attrs, "codes", api.Codes())
	}
	slog.WarnContext(ctx, "Cloudflare cache purge failed", attrs...)

	return nil
}

// PendingPurge queues purges. Input is validated at once, the request is sent by PurgeJob.
type PendingPurge struct {
	cache *Cache
}

// Queue returns the same purge methods, sent from a queued job.
func (c *Cache) Queue() *PendingPurge { return &PendingPurge{cache: c} }

// PurgeEverything queues a debounced purge of everything.
func (p *PendingPurge) PurgeEverything(ctx context.Context) (bool, error) {
	return p.Dispatch(ctx, Everything)
}

// PurgeURLs queues a purge of URLs.
func (p *PendingPurge) PurgeURLs(ctx context.Context, urls ...string) (bool, error) {
	return p.Dispatch(ctx, URLs, urls...)
}

// PurgeTags queues a purge of cache tags.
func (p *PendingPurge) PurgeTags(ctx context.Context, tags ...string) (bool, error) {
	return p.Dispatch(ctx, Tags, tags...)
}

// PurgeHosts queues a purge of hosts.
func (p *PendingPurge) PurgeHosts(ctx context.Context, hosts ...string) (bool, error) {
	return p.Dispatch(ctx, Hosts, hosts...)
}

// PurgePrefixes queues a purge of prefixes.
func (p *PendingPurge) PurgePrefixes(ctx context.Context, prefixes ...string) (bool, error) {
	return p.Dispatch(ctx, Prefixes, prefixes...)
}

// Dispatch validates the items and queues a PurgeJob. It returns false without an error
// when nothing was queued: the package is turned off or not configured, the list is
// empty, or the same list purge is already waiting. A debounced "purge everything"
// returns true and is merged with the other dispatches of its window by the queue.
func (p *PendingPurge) Dispatch(ctx context.Context, t Type, items ...string) (bool, error) {
	normalized, err := p.cache.Normalize(t, items...)
	if err != nil {
		return false, err
	}
	if (t != Everything && len(normalized) == 0) || !p.cache.Enabled() {
		return false, nil
	}
	cfg := p.cache.cfg
	job := PurgeJob{Type: t, Items: normalized, Tries: cfg.Queue.Tries}
	if t == Everything {
		job.DebounceMS = cfg.Debounce.Milliseconds()
	}
	for _, wait := range cfg.Queue.Backoff {
		job.BackoffMS = append(job.BackoffMS, wait.Milliseconds())
	}

	pending := queue.OnConnection(cfg.Queue.Connection)
	if cfg.Queue.Name != "" {
		pending = pending.OnQueue(cfg.Queue.Name)
	}
	id, err := pending.Dispatch(ctx, job)
	if err != nil {
		return false, err
	}

	return id != "", nil
}
