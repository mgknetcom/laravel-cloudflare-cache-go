package cloudflarecache_test

import (
	"encoding/json"
	"maps"
	"testing"

	cloudflarecache "github.com/mgknetcom/laravel-cloudflare-cache-go"
	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/httpclienttest"
	"go.laravel.com/laraveltest"
	"go.laravel.com/routing"
)

const (
	zone     = "zone-123"
	token    = "cf-secret-token-0123456789"
	purgeURL = "https://api.cloudflare.com/client/v4/zones/zone-123/purge_cache"
)

// env returns the test environment with changes; an empty value clears a variable.
func env(changes map[string]string) laraveltest.Option {
	vars := map[string]string{
		"APP_URL":                    "https://www.example.com",
		"CLOUDFLARE_CACHE_ZONE_ID":   zone,
		"CLOUDFLARE_CACHE_API_TOKEN": token,
	}
	maps.Copy(vars, changes)

	return laraveltest.Env(vars)
}

type appOptions struct {
	configure []func(*cloudflarecache.Config)
	routes    func(route *routing.Router, cfg *config.Config)
	env       map[string]string
}

func newApp(t testing.TB, o appOptions, with ...laraveltest.Option) *laraveltest.Client {
	t.Helper()
	options := laravel.Options{
		Packages: []laravel.Package{cloudflarecache.New(o.configure...)},
	}
	if o.routes != nil {
		options.Routes = laravel.Routes{Bare: o.routes}
	}

	return laraveltest.New(t, options, append([]laraveltest.Option{env(o.env)}, with...)...)
}

func ok(id string) httpclienttest.Response {
	return httpclienttest.JSON(map[string]any{"success": true, "errors": []any{}, "messages": []any{}, "result": map[string]any{"id": id}})
}

func failure(status int, errs ...cloudflarecache.Message) httpclienttest.Response {
	if errs == nil {
		errs = []cloudflarecache.Message{}
	}

	return httpclienttest.JSON(map[string]any{"success": false, "errors": errs, "messages": []any{}, "result": nil}).WithStatus(status)
}

// bodies decodes the JSON body of every request that was sent.
func bodies(t testing.TB, fake *httpclienttest.Fake) []map[string][]string {
	t.Helper()
	var out []map[string][]string
	for _, req := range fake.Sent() {
		var raw map[string]json.RawMessage
		if err := json.Unmarshal(req.Body, &raw); err != nil {
			t.Fatalf("body %q is not JSON: %v", req.Body, err)
		}
		body := map[string][]string{}
		for key, value := range raw {
			var list []string
			if json.Unmarshal(value, &list) != nil {
				list = []string{string(value)}
			}
			body[key] = list
		}
		out = append(out, body)
	}

	return out
}
