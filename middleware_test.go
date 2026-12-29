package cloudflarecache_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"

	cloudflarecache "github.com/mgknetcom/laravel-cloudflare-cache-go"
	"go.laravel.com/config"
	"go.laravel.com/routing"
	"go.laravel.com/web"
)

func taggedRoutes(route *routing.Router, _ *config.Config) {
	public := func(res *web.Response) *web.Response { return res.WithHeader("Cache-Control", "public, max-age=60") }
	tagged := route.Middleware(cloudflarecache.AddCacheTags{Tags: []string{"home"}})

	tagged.Get("/public", func(r *web.Request) *web.Response {
		if err := cloudflarecache.Tag(r, "cat-45", "user-7", "CAT-45"); err != nil {
			return web.Fail(err)
		}

		return public(web.Text("ok"))
	})
	tagged.Get("/private", func(r *web.Request) *web.Response {
		_ = cloudflarecache.Tag(r, "cat-45")

		return web.Text("ok").WithHeader("Cache-Control", "private, max-age=0")
	})
	tagged.Get("/no-store", func(r *web.Request) *web.Response {
		return web.Text("ok").WithHeader("Cache-Control", "no-store")
	})
	tagged.Post("/public", func(r *web.Request) *web.Response { return public(web.Text("ok")) })
	tagged.Get("/missing", func(r *web.Request) *web.Response {
		return public(web.Text("no")).WithStatus(http.StatusNotFound)
	})
	tagged.Get("/existing", func(r *web.Request) *web.Response {
		return public(web.Text("ok")).WithHeader("Cache-Tag", "old,home")
	})
	tagged.Get("/many", func(r *web.Request) *web.Response {
		tags := make([]string, 0, 2000)
		for i := 1; i <= 2000; i++ {
			tags = append(tags, fmt.Sprintf("tag-%015d", i))
		}
		_ = cloudflarecache.Tag(r, tags...)

		return public(web.Text("ok"))
	})
	tagged.Get("/bad", func(r *web.Request) *web.Response {
		if err := cloudflarecache.Tag(r, "a,b"); !errors.Is(err, cloudflarecache.ErrInvalidTarget) {
			return web.Text("accepted")
		}

		return web.Text("refused")
	})
	tagged.Get("/tags", func(r *web.Request) *web.Response {
		_ = cloudflarecache.Tag(r, "x")

		return web.Text(strings.Join(cloudflarecache.TagsOf(r), ","))
	})
	route.Get("/untagged", func(r *web.Request) *web.Response {
		return public(web.Text("ok"))
	}).Middleware(cloudflarecache.AddCacheTags{})
	route.Get("/broken", func(r *web.Request) *web.Response { return web.Text("ok") }).
		Middleware(cloudflarecache.AddCacheTags{Tags: []string{"bad,tag"}})
}

func TestTheMiddlewareWritesCollectedAndFixedTags(t *testing.T) {
	client := newApp(t, appOptions{routes: taggedRoutes})

	client.Get("/public").AssertOK().AssertHeader("Cache-Tag", "cat-45,user-7,home")
	client.Get("/existing").AssertOK().AssertHeader("Cache-Tag", "old,home")
	client.Get("/untagged").AssertOK().AssertHeaderMissing("Cache-Tag")
	client.Get("/tags").AssertOK().AssertSee("x")
	client.Get("/bad").AssertOK().AssertSee("refused")
}

func TestTheMiddlewareSkipsResponsesASharedCacheMayNotStore(t *testing.T) {
	client := newApp(t, appOptions{routes: taggedRoutes})

	client.Get("/private").AssertOK().AssertHeaderMissing("Cache-Tag")
	client.Get("/no-store").AssertOK().AssertHeaderMissing("Cache-Tag")
	client.Post("/public", nil).AssertHeaderMissing("Cache-Tag")
	client.Get("/missing").AssertNotFound().AssertHeaderMissing("Cache-Tag")
}

func TestPrivateResponsesCanBeTaggedWhenACacheRuleOverridesTheOrigin(t *testing.T) {
	client := newApp(t, appOptions{
		routes:    taggedRoutes,
		configure: []func(*cloudflarecache.Config){func(cfg *cloudflarecache.Config) { cfg.TagOnlyCacheable = false }},
	})

	client.Get("/private").AssertOK().AssertHeader("Cache-Tag", "cat-45,home")
}

func TestTheHeaderNameCanBeChanged(t *testing.T) {
	client := newApp(t, appOptions{
		routes:    taggedRoutes,
		configure: []func(*cloudflarecache.Config){func(cfg *cloudflarecache.Config) { cfg.TagHeader = "Edge-Cache-Tag" }},
	})

	client.Get("/public").AssertOK().AssertHeader("Edge-Cache-Tag", "cat-45,user-7,home").AssertHeaderMissing("Cache-Tag")
}

func TestTheHeaderStaysWithinTheCloudflareLimit(t *testing.T) {
	client := newApp(t, appOptions{routes: taggedRoutes})

	header := client.Get("/many").AssertOK().Header.Get("Cache-Tag")
	if len(header) > cloudflarecache.MaxTagHeaderBytes || !strings.HasPrefix(header, "tag-000000000000001,") || strings.Contains(header, ",,") {
		t.Errorf("header of %d bytes starts %.40q", len(header), header)
	}
}

func TestInvalidFixedTagsFailTheRequest(t *testing.T) {
	client := newApp(t, appOptions{routes: taggedRoutes})

	client.Get("/broken").AssertStatus(http.StatusInternalServerError)
}

func TestTagsOutsideTheMiddleware(t *testing.T) {
	ctx := context.Background()
	if err := cloudflarecache.Tag(ctx, "a"); err != nil || cloudflarecache.TagsOf(ctx) != nil {
		t.Errorf("without a collector: %v, %v", err, cloudflarecache.TagsOf(ctx))
	}

	ctx = cloudflarecache.WithTags(ctx)
	_ = cloudflarecache.Tag(ctx, "a", "b")
	_ = cloudflarecache.Tag(ctx, "A")
	if got := cloudflarecache.TagsOf(ctx); !slices.Equal(got, []string{"a", "b"}) {
		t.Errorf("got %v", got)
	}
}
