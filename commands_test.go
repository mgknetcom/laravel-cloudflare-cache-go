package cloudflarecache_test

import (
	"reflect"
	"testing"

	cloudflarecache "github.com/mgknetcom/laravel-cloudflare-cache-go"
	"go.laravel.com/httpclienttest"
	"go.laravel.com/queuetest"
)

func TestThePurgeCommandSendsEverythingWithSync(t *testing.T) {
	client := newApp(t, appOptions{})
	api := httpclienttest.New(client).Respond(purgeURL, ok("abc"))

	client.Command("cloudflare-cache:purge --all --sync").
		AssertSuccessful().
		AssertErrorOutputContains("Purged everything in 1 request(s) (id abc).")
	api.AssertSentCount(1)
}

func TestThePurgeCommandQueuesByDefault(t *testing.T) {
	client := newApp(t, appOptions{})
	queued := queuetest.New(client)

	client.Command("cloudflare-cache:purge --url /a --url https://www.example.com/a --tag cat-1").
		AssertSuccessful().
		AssertErrorOutputContains("Queued purge of 1 URLs.").
		AssertErrorOutputContains("Queued purge of 1 tags.")
	queued.AssertPushedTimes[cloudflarecache.PurgeJob](2)
}

func TestThePurgeCommandSendsEachTypeWithSync(t *testing.T) {
	client := newApp(t, appOptions{})
	api := httpclienttest.New(client).Respond(purgeURL, ok("x"))

	client.Command("cloudflare-cache:purge --sync --url /a --tag cat-1 --host static.example.com --prefix www.example.com/blog").
		AssertSuccessful()
	want := []map[string][]string{
		{"files": {"https://www.example.com/a"}},
		{"tags": {"cat-1"}},
		{"hosts": {"static.example.com"}},
		{"prefixes": {"www.example.com/blog"}},
	}
	if got := bodies(t, api); !reflect.DeepEqual(got, want) {
		t.Errorf("bodies %v", got)
	}
}

func TestThePurgeCommandRefusesBadOptions(t *testing.T) {
	client := newApp(t, appOptions{})

	client.Command("cloudflare-cache:purge").AssertExitCode(2).AssertErrorOutputContains("Give --all")
	client.Command("cloudflare-cache:purge --all --tag a").AssertExitCode(2).AssertErrorOutputContains("cannot be combined")
	client.Command("cloudflare-cache:purge --sync --url ftp://example.com").AssertFailed().AssertErrorOutputContains("invalid URL")
}

func TestThePurgeCommandSendsNothingWhenNotConfigured(t *testing.T) {
	client := newApp(t, appOptions{env: map[string]string{"CLOUDFLARE_CACHE_ZONE_ID": ""}})
	api := httpclienttest.New(client)

	client.Command("cloudflare-cache:purge --all --sync").AssertSuccessful().AssertErrorOutputContains("Nothing was sent")
	api.AssertNothingSent()
}

func TestThePurgeCommandReportsCloudflareErrorsWithoutTheToken(t *testing.T) {
	client := newApp(t, appOptions{})
	httpclienttest.New(client).Respond(purgeURL, failure(403, cloudflarecache.Message{Code: 9109, Message: "Invalid token " + token}))

	client.Command("cloudflare-cache:purge --all --sync").
		AssertFailed().
		AssertErrorOutputContains("[9109]").
		AssertErrorOutputMissing(token)
}

func TestTheVerifyCommand(t *testing.T) {
	zoneAnswer := httpclienttest.JSON(map[string]any{"success": true, "result": map[string]any{"name": "example.com", "status": "active", "plan": map[string]any{"name": "Pro"}}})

	t.Run("an active token that reads the zone", func(t *testing.T) {
		client := newApp(t, appOptions{})
		httpclienttest.New(client).
			Respond("*/user/tokens/verify", httpclienttest.JSON(map[string]any{"success": true, "result": map[string]any{"status": "active"}})).
			Respond("*/zones/zone-123", zoneAnswer)

		client.Command("cloudflare-cache:verify").
			AssertSuccessful().
			AssertErrorOutputContains("Token: active").
			AssertErrorOutputContains("Zone: example.com (active, plan Pro)")
	})

	t.Run("a disabled token", func(t *testing.T) {
		client := newApp(t, appOptions{})
		httpclienttest.New(client).
			Respond("*/user/tokens/verify", httpclienttest.JSON(map[string]any{"success": true, "result": map[string]any{"status": "disabled"}})).
			Respond("*/zones/zone-123", zoneAnswer)

		client.Command("cloudflare-cache:verify").AssertExitCode(1).AssertErrorOutputContains("Token: disabled")
	})

	t.Run("an account token and a zone it cannot read", func(t *testing.T) {
		client := newApp(t, appOptions{env: map[string]string{"CLOUDFLARE_CACHE_ENABLED": "false"}})
		httpclienttest.New(client).
			Respond("*/user/tokens/verify", failure(401, cloudflarecache.Message{Code: 1000, Message: "Invalid API Token"})).
			Respond("*/zones/zone-123", failure(403, cloudflarecache.Message{Code: 9109, Message: "Unauthorized to access requested resource"}))

		client.Command("cloudflare-cache:verify").
			AssertExitCode(1).
			AssertErrorOutputContains("CLOUDFLARE_CACHE_ENABLED is false").
			AssertErrorOutputContains("[1000]").
			AssertOutputContains("account owned token").
			AssertErrorOutputContains("Zone: cloudflarecache: Cloudflare API request failed (HTTP 403)")
	})

	t.Run("not configured", func(t *testing.T) {
		client := newApp(t, appOptions{env: map[string]string{"CLOUDFLARE_CACHE_API_TOKEN": ""}})
		api := httpclienttest.New(client)

		client.Command("cloudflare-cache:verify").AssertExitCode(1).AssertErrorOutputContains("Not configured")
		api.AssertNothingSent()
	})
}
