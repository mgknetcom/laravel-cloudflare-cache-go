package cloudflarecache_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"reflect"
	"slices"
	"strings"
	"testing"

	cloudflarecache "github.com/mgknetcom/laravel-cloudflare-cache-go"
	"go.laravel.com/httpclienttest"
)

func TestPurgeEverythingSendsOnePostWithTheTokenAndAJSONBody(t *testing.T) {
	client := newApp(t, appOptions{})
	api := httpclienttest.New(client).Respond(purgeURL, ok("abc")).PreventStrayRequests()

	result, err := cloudflarecache.From(client.Context()).PurgeEverything(client.Context())
	if err != nil {
		t.Fatal(err)
	}
	if !result.OK || result.Skipped || result.Requests != 1 || !slices.Equal(result.IDs, []string{"abc"}) || result.Type != cloudflarecache.Everything {
		t.Errorf("unexpected result %+v", result)
	}
	api.AssertSentCount(1)
	api.AssertSent(func(req *httpclienttest.Request) bool {
		return req.Method == http.MethodPost && req.URL == purgeURL &&
			req.HasHeader("Authorization", "Bearer "+token) &&
			strings.HasPrefix(req.Header.Get("Content-Type"), "application/json") &&
			reflect.DeepEqual(req.Data(), map[string]any{"purge_everything": true})
	})
}

func TestPurgeURLsJoinsPathsAndRemovesDuplicates(t *testing.T) {
	client := newApp(t, appOptions{})
	api := httpclienttest.New(client).Respond(purgeURL, ok("x"))

	result, err := cloudflarecache.From(client.Context()).PurgeURLs(client.Context(), "/ads", "https://www.example.com/ads", "https://cdn.example.com/a.css")
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"https://www.example.com/ads", "https://cdn.example.com/a.css"}
	if !slices.Equal(result.Items, want) {
		t.Errorf("items %q, want %q", result.Items, want)
	}
	if got := bodies(t, api); !reflect.DeepEqual(got, []map[string][]string{{"files": want}}) {
		t.Errorf("bodies %v", got)
	}
}

func TestLongListsAreSplitIntoBatches(t *testing.T) {
	client := newApp(t, appOptions{})
	api := httpclienttest.New(client).Respond(purgeURL, ok("x"))

	var urls []string
	for i := 1; i <= 65; i++ {
		urls = append(urls, fmt.Sprintf("https://www.example.com/ad/%d", i))
	}
	result, err := cloudflarecache.From(client.Context()).PurgeURLs(client.Context(), urls...)
	if err != nil {
		t.Fatal(err)
	}
	if result.Requests != 3 || len(result.IDs) != 3 {
		t.Errorf("result %+v", result)
	}
	var sizes []int
	var sent []string
	for _, body := range bodies(t, api) {
		sizes = append(sizes, len(body["files"]))
		sent = append(sent, body["files"]...)
	}
	if !slices.Equal(sizes, []int{30, 30, 5}) || !slices.Equal(sent, urls) {
		t.Errorf("batch sizes %v", sizes)
	}
}

func TestEachTypeIsSentUnderItsOwnKeyWithACustomBatchSize(t *testing.T) {
	client := newApp(t, appOptions{env: map[string]string{"CLOUDFLARE_CACHE_BATCH_SIZE": "2"}})
	api := httpclienttest.New(client).Respond(purgeURL, ok("x"))
	ctx := client.Context()
	cache := cloudflarecache.From(ctx)

	for _, call := range []func() (cloudflarecache.Result, error){
		func() (cloudflarecache.Result, error) {
			return cache.PurgeHosts(ctx, "a.example.com", "https://B.example.com/x", "c.example.com")
		},
		func() (cloudflarecache.Result, error) {
			return cache.PurgePrefixes(ctx, "https://www.example.com/blog")
		},
		func() (cloudflarecache.Result, error) { return cache.PurgeTags(ctx, "Cat-45", "cat-45", "user-7") },
		func() (cloudflarecache.Result, error) { return cache.PurgeTags(ctx, "single") },
	} {
		if _, err := call(); err != nil {
			t.Fatal(err)
		}
	}

	want := []map[string][]string{
		{"hosts": {"a.example.com", "b.example.com"}},
		{"hosts": {"c.example.com"}},
		{"prefixes": {"www.example.com/blog"}},
		{"tags": {"Cat-45", "user-7"}},
		{"tags": {"single"}},
	}
	if got := bodies(t, api); !reflect.DeepEqual(got, want) {
		t.Errorf("bodies\n got %v\nwant %v", got, want)
	}
}

func TestNothingIsSentWhenTurnedOffOrNotConfigured(t *testing.T) {
	for name, vars := range map[string]map[string]string{
		"switched off": {"CLOUDFLARE_CACHE_ENABLED": "false"},
		"no zone":      {"CLOUDFLARE_CACHE_ZONE_ID": ""},
		"no token":     {"CLOUDFLARE_CACHE_API_TOKEN": "  "},
	} {
		t.Run(name, func(t *testing.T) {
			client := newApp(t, appOptions{env: vars})
			api := httpclienttest.New(client)
			cache := cloudflarecache.From(client.Context())

			result, err := cache.PurgeEverything(client.Context())
			if err != nil || !result.Skipped || result.OK || cache.Enabled() {
				t.Errorf("got %+v, %v, enabled %t", result, err, cache.Enabled())
			}
			api.AssertNothingSent()
		})
	}
}

func TestAnEmptyListSendsNothing(t *testing.T) {
	client := newApp(t, appOptions{})
	api := httpclienttest.New(client)

	result, err := cloudflarecache.From(client.Context()).PurgeURLs(client.Context(), "", " ")
	if err != nil || !result.Skipped {
		t.Errorf("got %+v, %v", result, err)
	}
	api.AssertNothingSent()
}

func TestInputIsValidatedEvenWhenTurnedOff(t *testing.T) {
	client := newApp(t, appOptions{env: map[string]string{"CLOUDFLARE_CACHE_ENABLED": "false"}})

	_, err := cloudflarecache.From(client.Context()).PurgeURLs(client.Context(), "not a url")
	if !errors.Is(err, cloudflarecache.ErrInvalidTarget) {
		t.Fatalf("got %v", err)
	}
}

func TestCloudflareErrorsBecomeATypedErrorWithoutTheToken(t *testing.T) {
	client := newApp(t, appOptions{})
	httpclienttest.New(client).Respond(purgeURL, failure(403,
		cloudflarecache.Message{Code: 1012, Message: `Request must contain one of "purge_everything", "files", "tags", "hosts" or "prefixes"`},
		cloudflarecache.Message{Code: 9109, Message: "Invalid access token " + token},
	))

	_, err := cloudflarecache.From(client.Context()).PurgeTags(client.Context(), "a")
	var apiErr *cloudflarecache.APIError
	if !errors.As(err, &apiErr) || !errors.Is(err, cloudflarecache.ErrAPI) {
		t.Fatalf("got %v, want an *APIError", err)
	}
	if apiErr.Status != 403 || !slices.Equal(apiErr.Codes(), []int{1012, 9109}) || !apiErr.HasCode(9109) || apiErr.HasCode(1) {
		t.Errorf("status %d codes %v", apiErr.Status, apiErr.Codes())
	}
	for _, text := range []string{"HTTP 403", "[1012]", "[9109]"} {
		if !strings.Contains(err.Error(), text) {
			t.Errorf("%q is missing %q", err, text)
		}
	}
	if strings.Contains(err.Error(), token) || strings.Contains(fmt.Sprintf("%+v %#v", apiErr, apiErr.Errors), token) {
		t.Errorf("the token leaked: %v", err)
	}
}

func TestErrorAnswersThatAreNotRetried(t *testing.T) {
	for name, test := range map[string]struct {
		answer httpclienttest.Response
		want   string
	}{
		"success false on HTTP 200":  {failure(200, cloudflarecache.Message{Code: 1134, Message: "Purge rate limited"}), "[1134] Purge rate limited"},
		"an answer that is not JSON": {httpclienttest.Text("<html>bad gateway</html>"), "no error details"},
		"a 4xx answer":               {failure(400, cloudflarecache.Message{Code: 1012, Message: "bad"}), "HTTP 400"},
		"codes sent as strings":      {httpclienttest.Text(`{"success":false,"errors":[{"code":"1015","message":"slow down"}]}`), "[1015] slow down"},
	} {
		t.Run(name, func(t *testing.T) {
			client := newApp(t, appOptions{})
			api := httpclienttest.New(client).Respond(purgeURL, test.answer)

			_, err := cloudflarecache.From(client.Context()).PurgeEverything(client.Context())
			if !errors.Is(err, cloudflarecache.ErrAPI) || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("got %v, want %q", err, test.want)
			}
			api.AssertSentCount(1)
		})
	}
}

func TestRetries5xxAnd429Answers(t *testing.T) {
	client := newApp(t, appOptions{})
	api := httpclienttest.New(client).Respond(purgeURL, httpclienttest.NewSequence(
		failure(502),
		failure(429, cloudflarecache.Message{Code: 10000, Message: "rate limited"}),
		ok("done"),
	))

	result, err := cloudflarecache.From(client.Context()).PurgeEverything(client.Context())
	if err != nil || !slices.Equal(result.IDs, []string{"done"}) {
		t.Fatalf("got %+v, %v", result, err)
	}
	api.AssertSentCount(3)
}

func TestGivesUpAfterTheConfiguredRetries(t *testing.T) {
	client := newApp(t, appOptions{env: map[string]string{"CLOUDFLARE_CACHE_RETRIES": "1"}})
	api := httpclienttest.New(client).Respond(purgeURL, failure(503))

	_, err := cloudflarecache.From(client.Context()).PurgeEverything(client.Context())
	if !errors.Is(err, cloudflarecache.ErrAPI) || !strings.Contains(err.Error(), "HTTP 503") {
		t.Fatalf("got %v", err)
	}
	api.AssertSentCount(2)
}

func TestConnectionErrorsAreRetriedAndReportedWithoutTheToken(t *testing.T) {
	client := newApp(t, appOptions{})
	api := httpclienttest.New(client).Respond(purgeURL, httpclienttest.FailedConnection())

	_, err := cloudflarecache.From(client.Context()).PurgeEverything(client.Context())
	var unreachable *cloudflarecache.UnreachableError
	if !errors.As(err, &unreachable) || !errors.Is(err, cloudflarecache.ErrUnreachable) {
		t.Fatalf("got %v, want an *UnreachableError", err)
	}
	if strings.Contains(err.Error(), token) || errors.Unwrap(err) != nil {
		t.Errorf("got %v", err)
	}
	api.AssertSentCount(3)
}

func TestACanceledContextStopsThePurge(t *testing.T) {
	client := newApp(t, appOptions{})
	httpclienttest.New(client).Respond(purgeURL, ok("x"))
	ctx, cancel := context.WithCancel(client.Context())
	cancel()

	_, err := cloudflarecache.From(ctx).PurgeEverything(ctx)
	if !errors.Is(err, context.Canceled) || !errors.Is(err, cloudflarecache.ErrUnreachable) {
		t.Fatalf("got %v, want a canceled UnreachableError", err)
	}
}

func TestACustomBaseURL(t *testing.T) {
	client := newApp(t, appOptions{env: map[string]string{"CLOUDFLARE_CACHE_BASE_URL": "https://cf.test/v4/"}})
	api := httpclienttest.New(client).Respond("https://cf.test/v4/zones/*", ok("x")).PreventStrayRequests()

	if _, err := cloudflarecache.From(client.Context()).PurgeEverything(client.Context()); err != nil {
		t.Fatal(err)
	}
	api.AssertSent(func(req *httpclienttest.Request) bool {
		return req.URL == "https://cf.test/v4/zones/zone-123/purge_cache"
	})
}

func TestTheZoneIDIsOneEncodedPathSegment(t *testing.T) {
	client := newApp(t, appOptions{env: map[string]string{"CLOUDFLARE_CACHE_ZONE_ID": "../user/x"}})
	api := httpclienttest.New(client).Respond("*", ok("x"))

	if _, err := cloudflarecache.From(client.Context()).PurgeEverything(client.Context()); err != nil {
		t.Fatal(err)
	}
	api.AssertSent(func(req *httpclienttest.Request) bool {
		return req.URL == "https://api.cloudflare.com/client/v4/zones/..%2Fuser%2Fx/purge_cache"
	})
}

func TestMessagesOfASuccessfulAnswerAreKept(t *testing.T) {
	client := newApp(t, appOptions{})
	httpclienttest.New(client).Respond(purgeURL, httpclienttest.JSON(map[string]any{
		"success": true, "errors": []any{map[string]any{"code": 1, "message": "note"}}, "result": map[string]any{"id": "x"},
	}))

	result, err := cloudflarecache.From(client.Context()).PurgeEverything(client.Context())
	if err != nil || !reflect.DeepEqual(result.Messages, []cloudflarecache.Message{{Code: 1, Message: "note"}}) {
		t.Fatalf("got %+v, %v", result, err)
	}
}

func TestStopsAtTheFirstFailedBatchAfterSendingTheEarlierOnes(t *testing.T) {
	client := newApp(t, appOptions{env: map[string]string{"CLOUDFLARE_CACHE_BATCH_SIZE": "2", "CLOUDFLARE_CACHE_RETRIES": "0"}})
	api := httpclienttest.New(client).Respond(purgeURL, httpclienttest.NewSequence(
		ok("one"),
		failure(400, cloudflarecache.Message{Code: 1015, Message: "rate limited"}),
	))

	result, err := cloudflarecache.From(client.Context()).PurgeURLs(client.Context(), "/a", "/b", "/c", "/d", "/e")
	if err == nil || !strings.Contains(err.Error(), "rate limited") {
		t.Fatalf("got %v", err)
	}
	if result.OK || result.Requests != 1 || !slices.Equal(result.IDs, []string{"one"}) || len(result.Items) != 5 {
		t.Errorf("partial result %+v", result)
	}
	api.AssertSentCount(2)
}

func TestTheTokenStaysOutOfFormattedValues(t *testing.T) {
	client := newApp(t, appOptions{})
	cache := cloudflarecache.From(client.Context())

	for _, text := range []string{fmt.Sprint(cache), fmt.Sprintf("%+v", cache), fmt.Sprintf("%#v", cache), fmt.Sprintf("%+v", cache.Config())} {
		if strings.Contains(text, token) {
			t.Errorf("the token leaked: %s", text)
		}
	}
	if cache.Config().ZoneID != zone {
		t.Errorf("config zone %q", cache.Config().ZoneID)
	}
}

func TestVerifyTokenAndZone(t *testing.T) {
	client := newApp(t, appOptions{})
	api := httpclienttest.New(client).
		Respond("*/user/tokens/verify", httpclienttest.JSON(map[string]any{"success": true, "result": map[string]any{"id": "t1", "status": "active"}})).
		Respond("*/zones/zone-123", httpclienttest.JSON(map[string]any{"success": true, "result": map[string]any{"id": zone, "name": "example.com", "status": "active", "plan": map[string]any{"name": "Free Website"}}})).
		PreventStrayRequests()
	ctx := client.Context()
	cache := cloudflarecache.From(ctx)

	status, err := cache.VerifyToken(ctx)
	if err != nil || status.Status != "active" || status.ID != "t1" {
		t.Errorf("token %+v, %v", status, err)
	}
	z, err := cache.Zone(ctx)
	if err != nil || z.Name != "example.com" || z.Plan.Name != "Free Website" {
		t.Errorf("zone %+v, %v", z, err)
	}
	api.AssertSent(func(req *httpclienttest.Request) bool { return req.Method == http.MethodGet })
}

func TestRequestsNeedAZoneAndAToken(t *testing.T) {
	client := newApp(t, appOptions{env: map[string]string{"CLOUDFLARE_CACHE_API_TOKEN": ""}})

	if _, err := cloudflarecache.From(client.Context()).VerifyToken(client.Context()); !errors.Is(err, cloudflarecache.ErrNotConfigured) {
		t.Fatalf("got %v", err)
	}
}
