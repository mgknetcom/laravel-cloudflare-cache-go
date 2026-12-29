package cloudflarecache

import (
	"context"
	"net/http"
	"strings"
	"sync"

	"go.laravel.com/web"
)

// MaxTagHeaderBytes is how much of the Cache-Tag header Cloudflare reads.
const MaxTagHeaderBytes = 16 * 1024

type tagsKey struct{}

type tagCollector struct {
	mu   sync.Mutex
	tags []string
}

// Tag adds cache tags to the response of the request that ctx belongs to. The
// AddCacheTags middleware writes them into the tag header. Invalid tags return an
// *InvalidTargetError. Outside AddCacheTags (or WithTags) the tags have nowhere to go
// and are ignored after validation.
func Tag(ctx context.Context, tags ...string) error {
	valid, err := NormalizeTags(tags...)
	if err != nil {
		return err
	}
	collector, ok := ctx.Value(tagsKey{}).(*tagCollector)
	if !ok {
		return nil
	}
	collector.mu.Lock()
	defer collector.mu.Unlock()
	collector.tags, _ = NormalizeTags(append(collector.tags, valid...)...)

	return nil
}

// TagsOf returns the tags collected so far for the request that ctx belongs to.
func TagsOf(ctx context.Context) []string {
	collector, ok := ctx.Value(tagsKey{}).(*tagCollector)
	if !ok {
		return nil
	}
	collector.mu.Lock()
	defer collector.mu.Unlock()

	return append([]string(nil), collector.tags...)
}

// WithTags returns a context that collects tags, for code that runs outside AddCacheTags.
func WithTags(ctx context.Context) context.Context {
	return context.WithValue(ctx, tagsKey{}, &tagCollector{})
}

// AddCacheTags writes the collected cache tags, and the fixed Tags of the middleware,
// into the tag header of successful GET and HEAD responses:
//
//	route.Get("/", home.Show).Middleware(cloudflarecache.AddCacheTags{Tags: []string{"home"}})
//
// Tags already in the header are kept. With Config.TagOnlyCacheable, responses with
// "private" or "no-store" in Cache-Control get no header. The header stays within the
// 16 KB that Cloudflare reads.
type AddCacheTags struct {
	Tags []string
}

// Handle runs the middleware.
func (m AddCacheTags) Handle(r *web.Request, next web.Next) *web.Response {
	fixed, err := NormalizeTags(m.Tags...)
	if err != nil {
		return web.Fail(err)
	}
	ctx := context.WithValue(r.Context(), tagsKey{}, &tagCollector{})
	res := next(r.WithContext(ctx))
	collected := TagsOf(ctx)
	if res == nil || (r.Method != http.MethodGet && r.Method != http.MethodHead) {
		return res
	}
	status := res.Status
	if status == 0 {
		status = http.StatusOK
	}
	if status < 200 || status > 299 {
		return res
	}
	cfg := From(r).cfg
	if res.Header == nil {
		res.Header = http.Header{}
	}
	if cfg.TagOnlyCacheable && !sharedCacheable(res.Header.Get("Cache-Control")) {
		return res
	}

	var all []string
	for existing := range strings.SplitSeq(res.Header.Get(cfg.TagHeader), ",") {
		if tags, err := NormalizeTags(existing); err == nil {
			all = append(all, tags...)
		}
	}
	all, _ = NormalizeTags(append(append(all, collected...), fixed...)...)
	if len(all) == 0 {
		return res
	}
	res.Header.Set(cfg.TagHeader, fitTags(all))

	return res
}

func sharedCacheable(cacheControl string) bool {
	cacheControl = strings.ToLower(cacheControl)

	return !strings.Contains(cacheControl, "private") && !strings.Contains(cacheControl, "no-store")
}

// fitTags joins as many tags as fit in the header limit, in the order they were added.
func fitTags(tags []string) string {
	var b strings.Builder
	for _, tag := range tags {
		extra := len(tag)
		if b.Len() > 0 {
			extra++
		}
		if b.Len()+extra > MaxTagHeaderBytes {
			break
		}
		if b.Len() > 0 {
			b.WriteByte(',')
		}
		b.WriteString(tag)
	}

	return b.String()
}
