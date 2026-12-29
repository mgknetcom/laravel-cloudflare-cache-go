package cloudflarecache_test

import (
	"encoding/json"
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	cloudflarecache "github.com/mgknetcom/laravel-cloudflare-cache-go"
	"go.laravel.com/httpclienttest"
	"go.laravel.com/queue"
	"go.laravel.com/queuetest"
)

func TestQueueingPushesAJobWithTheNormalisedList(t *testing.T) {
	client := newApp(t, appOptions{})
	queued := queuetest.New(client)

	ok, err := cloudflarecache.From(client.Context()).Queue().PurgeURLs(client.Context(), "/ads", "/ads", "/ad/1")
	if err != nil || !ok {
		t.Fatalf("got %t, %v", ok, err)
	}
	queued.AssertPushedTimes[cloudflarecache.PurgeJob](1)
	queued.AssertPushed(func(job queuetest.Job[cloudflarecache.PurgeJob]) bool {
		return job.Job.Type == cloudflarecache.URLs &&
			slices.Equal(job.Job.Items, []string{"https://www.example.com/ads", "https://www.example.com/ad/1"}) &&
			job.Job.Tries == 5 && job.Delay == 0
	})
}

func TestQueuesTagsHostsAndPrefixes(t *testing.T) {
	client := newApp(t, appOptions{})
	queued := queuetest.New(client)
	ctx := client.Context()
	pending := cloudflarecache.From(ctx).Queue()

	for _, dispatch := range []func() (bool, error){
		func() (bool, error) { return pending.PurgeTags(ctx, "cat-1") },
		func() (bool, error) { return pending.PurgeHosts(ctx, "www.example.com") },
		func() (bool, error) { return pending.PurgePrefixes(ctx, "www.example.com/blog") },
	} {
		if ok, err := dispatch(); !ok || err != nil {
			t.Fatalf("got %t, %v", ok, err)
		}
	}
	queued.AssertPushedTimes[cloudflarecache.PurgeJob](3)
}

func TestTheQueuedPayloadHoldsNoSecrets(t *testing.T) {
	client := newApp(t, appOptions{})
	queued := queuetest.New(client)

	if _, err := cloudflarecache.From(client.Context()).Queue().PurgeTags(client.Context(), "cat-1"); err != nil {
		t.Fatal(err)
	}
	for _, job := range queued.Pushed[cloudflarecache.PurgeJob]() {
		payload, err := json.Marshal(job.Job)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(payload), token) || strings.Contains(string(payload), zone) {
			t.Errorf("payload %s holds a secret", payload)
		}
	}
}

func TestAQueuedPurgeIsSentWhenTheJobRuns(t *testing.T) {
	client := newApp(t, appOptions{})
	api := httpclienttest.New(client).Respond(purgeURL, ok("x"))

	if _, err := cloudflarecache.From(client.Context()).Queue().PurgeTags(client.Context(), "cat-1", "user-7"); err != nil {
		t.Fatal(err)
	}
	if got := bodies(t, api); !reflect.DeepEqual(got, []map[string][]string{{"tags": {"cat-1", "user-7"}}}) {
		t.Errorf("bodies %v", got)
	}
}

func TestNothingIsQueuedWhenTurnedOffOrEmpty(t *testing.T) {
	client := newApp(t, appOptions{env: map[string]string{"CLOUDFLARE_CACHE_API_TOKEN": ""}})
	queued := queuetest.New(client)
	pending := cloudflarecache.From(client.Context()).Queue()

	if ok, err := pending.PurgeURLs(client.Context()); ok || err != nil {
		t.Errorf("empty: %t, %v", ok, err)
	}
	if ok, err := pending.PurgeEverything(client.Context()); ok || err != nil {
		t.Errorf("not configured: %t, %v", ok, err)
	}
	if _, err := pending.PurgeURLs(client.Context(), "ftp://example.com"); !errors.Is(err, cloudflarecache.ErrInvalidTarget) {
		t.Errorf("bad input: %v", err)
	}
	queued.AssertNothingPushed()
}

func TestPurgeEverythingIsDebounced(t *testing.T) {
	client := newApp(t, appOptions{})
	queued := queuetest.New(client)

	if ok, err := cloudflarecache.From(client.Context()).Queue().PurgeEverything(client.Context()); !ok || err != nil {
		t.Fatalf("got %t, %v", ok, err)
	}
	jobs := queued.Pushed[cloudflarecache.PurgeJob]()
	if len(jobs) != 1 {
		t.Fatalf("pushed %d jobs", len(jobs))
	}
	options := jobs[0].Job.JobOptions()
	if options.DebounceFor != time.Minute || options.MaxWait != time.Minute || options.Unique || options.UniqueFor != 0 {
		t.Errorf("options %+v", options)
	}
	if jobs[0].Job.DebounceID() != "purge_everything" {
		t.Errorf("debounce id %q", jobs[0].Job.DebounceID())
	}
}

func TestADebounceOfZeroMakesPurgeEverythingUniqueInstead(t *testing.T) {
	job := cloudflarecache.PurgeJob{Type: cloudflarecache.Everything, Tries: 3, BackoffMS: []int64{1000}}
	options := job.JobOptions()
	if options.DebounceFor != 0 || options.UniqueFor != 5*time.Minute || options.Tries != 3 || !slices.Equal(options.Backoff, []time.Duration{time.Second}) {
		t.Errorf("options %+v", options)
	}
}

func TestListJobsAreUniquePerTypeAndList(t *testing.T) {
	a := cloudflarecache.PurgeJob{Type: cloudflarecache.Tags, Items: []string{"a", "b"}}
	b := cloudflarecache.PurgeJob{Type: cloudflarecache.Hosts, Items: []string{"a", "b"}}
	c := cloudflarecache.PurgeJob{Type: cloudflarecache.Tags, Items: []string{"a"}}
	if a.UniqueID() == b.UniqueID() || a.UniqueID() == c.UniqueID() || a.UniqueID() != (cloudflarecache.PurgeJob{Type: cloudflarecache.Tags, Items: []string{"a", "b"}}).UniqueID() {
		t.Error("unique IDs do not tell purges apart")
	}
	upper := cloudflarecache.PurgeJob{Type: cloudflarecache.Tags, Items: []string{"A", "B"}}
	if upper.UniqueID() != a.UniqueID() {
		t.Error("tags that differ only in case are not one purge")
	}
	if a.JobOptions().DebounceFor != 0 || a.JobOptions().UniqueFor == 0 {
		t.Errorf("options %+v", a.JobOptions())
	}
}

func TestQueueSettingsComeFromTheEnvironment(t *testing.T) {
	client := newApp(t, appOptions{env: map[string]string{"CLOUDFLARE_CACHE_QUEUE": "cdn", "CLOUDFLARE_CACHE_QUEUE_TRIES": "2", "CLOUDFLARE_CACHE_DEBOUNCE": "5"}})
	queued := queuetest.New(client)

	if _, err := cloudflarecache.From(client.Context()).Queue().PurgeEverything(client.Context()); err != nil {
		t.Fatal(err)
	}
	queued.AssertPushed(func(job queuetest.Job[cloudflarecache.PurgeJob]) bool {
		return job.Queue == "cdn" && job.Job.Tries == 2 && job.Job.JobOptions().DebounceFor == 5*time.Second
	})
}

func TestARetriedJobSendsEveryBatchAgain(t *testing.T) {
	client := newApp(t, appOptions{env: map[string]string{"CLOUDFLARE_CACHE_BATCH_SIZE": "2", "CLOUDFLARE_CACHE_RETRIES": "0"}})
	api := httpclienttest.New(client).Respond(purgeURL, httpclienttest.NewSequence(
		ok("one"),
		failure(400, cloudflarecache.Message{Code: 10000, Message: "temporary"}),
		ok("two"),
		ok("three"),
	))
	job := cloudflarecache.PurgeJob{Type: cloudflarecache.URLs, Items: []string{"https://www.example.com/a", "https://www.example.com/b", "https://www.example.com/c"}}

	client.Attempt(job).AssertFailedWith(cloudflarecache.ErrAPI)
	client.Attempt(job).AssertSucceeded()

	var got [][]string
	for _, body := range bodies(t, api) {
		got = append(got, body["files"])
	}
	want := [][]string{
		{"https://www.example.com/a", "https://www.example.com/b"},
		{"https://www.example.com/c"},
		{"https://www.example.com/a", "https://www.example.com/b"},
		{"https://www.example.com/c"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v", got)
	}
}

func TestTheJobRoundTripsThroughJSON(t *testing.T) {
	job := cloudflarecache.PurgeJob{Type: cloudflarecache.Prefixes, Items: []string{"example.com/a"}, Tries: 5}
	data, err := json.Marshal(job)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), `"type":"prefixes"`) {
		t.Errorf("payload %s", data)
	}
	var back cloudflarecache.PurgeJob
	if err := json.Unmarshal(data, &back); err != nil || !reflect.DeepEqual(back, job) {
		t.Errorf("got %+v, %v", back, err)
	}
	if err := json.Unmarshal([]byte(`{"type":"nope"}`), &back); err == nil {
		t.Error("an unknown type was accepted")
	}
	if job.JobName() != "cloudflare-cache.purge" {
		t.Errorf("job name %q", job.JobName())
	}
}

var _ interface{ JobOptions() queue.Options } = cloudflarecache.PurgeJob{}
