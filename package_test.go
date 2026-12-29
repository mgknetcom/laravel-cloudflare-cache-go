package cloudflarecache_test

import (
	"strings"
	"testing"
	"time"

	cloudflarecache "github.com/mgknetcom/laravel-cloudflare-cache-go"
	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/laraveltest"
)

func TestSettingsComeFromTheEnvironmentWithDefaults(t *testing.T) {
	client := newApp(t, appOptions{})
	cfg := cloudflarecache.From(client.Context()).Config()

	if !cfg.Enabled || cfg.ZoneID != zone || cfg.APIToken != "[redacted]" || cfg.BaseURL != cloudflarecache.DefaultBaseURL ||
		cfg.SiteURL != "https://www.example.com" || cfg.Timeout != 10*time.Second || cfg.Retries != 2 ||
		cfg.RetrySleep != 500*time.Millisecond || cfg.BatchSize != 30 || cfg.Debounce != time.Minute ||
		cfg.Queue.Tries != 5 || len(cfg.Queue.Backoff) != 3 || cfg.TagHeader != "Cache-Tag" || !cfg.TagOnlyCacheable {
		t.Errorf("defaults %+v", cfg)
	}
}

func TestEnvironmentSettingsAndApplicationCallbacks(t *testing.T) {
	client := newApp(t, appOptions{
		env: map[string]string{
			"CLOUDFLARE_CACHE_TIMEOUT":          "3",
			"CLOUDFLARE_CACHE_RETRIES":          "0",
			"CLOUDFLARE_CACHE_BATCH_SIZE":       "500",
			"CLOUDFLARE_CACHE_DEBOUNCE":         "0",
			"CLOUDFLARE_CACHE_QUEUE_CONNECTION": "sync",
		},
		configure: []func(*cloudflarecache.Config){func(cfg *cloudflarecache.Config) {
			cfg.BatchSize = 100
			cfg.SiteURL = "https://shop.example.com"
		}},
	})
	cfg := cloudflarecache.From(client.Context()).Config()

	if cfg.Timeout != 3*time.Second || cfg.Retries != 0 || cfg.BatchSize != 100 || cfg.Debounce != 0 ||
		cfg.Queue.Connection != "sync" || cfg.SiteURL != "https://shop.example.com" {
		t.Errorf("settings %+v", cfg)
	}
}

func TestBadSettingsStopTheApplication(t *testing.T) {
	for name, test := range map[string]struct {
		env       map[string]string
		configure func(*cloudflarecache.Config)
		want      string
	}{
		"a value that does not parse": {env: map[string]string{"CLOUDFLARE_CACHE_ENABLED": "perhaps"}, want: "CLOUDFLARE_CACHE_ENABLED"},
		"a batch size of 0":           {env: map[string]string{"CLOUDFLARE_CACHE_BATCH_SIZE": "0"}, want: "batch size"},
		"negative retries":            {env: map[string]string{"CLOUDFLARE_CACHE_RETRIES": "-1"}, want: "retries"},
		"no timeout":                  {env: map[string]string{"CLOUDFLARE_CACHE_TIMEOUT": "0"}, want: "timeout"},
		"no queue tries":              {env: map[string]string{"CLOUDFLARE_CACHE_QUEUE_TRIES": "0"}, want: "queue tries"},
		"a bad header name":           {configure: func(cfg *cloudflarecache.Config) { cfg.TagHeader = "Cache Tag" }, want: "header"},
	} {
		t.Run(name, func(t *testing.T) {
			var configure []func(*cloudflarecache.Config)
			if test.configure != nil {
				configure = append(configure, test.configure)
			}
			_, err := laravel.New(laravel.Options{
				Config:   laraveltest.Config(),
				Env:      config.NewEnv(test.env),
				Packages: []laravel.Package{cloudflarecache.New(configure...)},
			})
			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("got %v, want an error about %q", err, test.want)
			}
		})
	}
}

func TestThePackageCanBeReusedAcrossIsolatedApplications(t *testing.T) {
	pkg := cloudflarecache.New()
	first := laraveltest.New(t, laravel.Options{Packages: []laravel.Package{pkg}}, env(map[string]string{"CLOUDFLARE_CACHE_ZONE_ID": "first"}))
	second := laraveltest.New(t, laravel.Options{Packages: []laravel.Package{pkg}}, env(map[string]string{"CLOUDFLARE_CACHE_ZONE_ID": "second"}))

	if a, b := cloudflarecache.From(first.Context()).Config().ZoneID, cloudflarecache.From(second.Context()).Config().ZoneID; a != "first" || b != "second" {
		t.Errorf("zones %q and %q", a, b)
	}
}

func TestTheCommandsAreRegistered(t *testing.T) {
	client := newApp(t, appOptions{})

	client.Command("list").AssertSuccessful().
		AssertOutputContains("cloudflare-cache:purge").
		AssertOutputContains("cloudflare-cache:verify")
}
