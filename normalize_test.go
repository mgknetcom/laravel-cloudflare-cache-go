package cloudflarecache_test

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	cloudflarecache "github.com/mgknetcom/laravel-cloudflare-cache-go"
)

func TestNormalizeURLs(t *testing.T) {
	for _, test := range []struct {
		name string
		site string
		in   []string
		want []string
	}{
		{"trims, drops empty values and removes duplicates", "", []string{" https://example.com/a ", "", "https://example.com/a", "https://example.com/b", "  "}, []string{"https://example.com/a", "https://example.com/b"}},
		{"joins a path to the site URL", "https://www.example.com/", []string{"/ads", "/ads?page=2"}, []string{"https://www.example.com/ads", "https://www.example.com/ads?page=2"}},
		{"joins a path to a site URL with a path of its own", "https://example.com/shop/", []string{"/ads"}, []string{"https://example.com/shop/ads"}},
		{"lowers the scheme and host but keeps the path", "", []string{"HTTPS://WWW.Example.COM/Ads/Phones", "https://www.example.com/Ads/Phones"}, []string{"https://www.example.com/Ads/Phones"}},
		{"drops the fragment", "", []string{"https://example.com/blog#top", "https://example.com/blog"}, []string{"https://example.com/blog"}},
		{"keeps the query string and the port", "", []string{"https://example.com:8443/ads?page=2"}, []string{"https://example.com:8443/ads?page=2"}},
		{"drops an empty query", "", []string{"https://example.com/a?"}, []string{"https://example.com/a"}},
		{"drops user info", "", []string{"https://user:pass@Example.com/a"}, []string{"https://example.com/a"}},
		{"keeps a URL without a path as it is", "", []string{"https://Example.com"}, []string{"https://example.com"}},
		{"keeps percent signs that are not escapes", "", []string{"https://example.com/100%"}, []string{"https://example.com/100%"}},
		{"encodes spaces and non ASCII bytes of path and query", "", []string{"https://example.com/a b?q=ж"}, []string{"https://example.com/a%20b?q=%D0%B6"}},
		{
			"turns an international domain and path into the ASCII form a browser sends", "",
			[]string{"https://магазин.bg/обяви", "https://xn--80aairftm.bg/%D0%BE%D0%B1%D1%8F%D0%B2%D0%B8"},
			[]string{"https://xn--80aairftm.bg/%D0%BE%D0%B1%D1%8F%D0%B2%D0%B8"},
		},
		{"nothing for nothing", "", nil, nil},
	} {
		t.Run(test.name, func(t *testing.T) {
			got, err := cloudflarecache.NormalizeURLs(test.site, test.in...)
			if err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(got, test.want) {
				t.Errorf("got %q, want %q", got, test.want)
			}
		})
	}
}

func TestNormalizeRefusesBadURLs(t *testing.T) {
	for _, in := range []string{"ftp://example.com/a", "example.com/a", "https://", "//example.com/a", "https:/example.com", "https://exa mple.com/", "https://example.com:99999/", "https://example.com:x/", "https://[::1]/", "https://-bad.example.com/"} {
		t.Run(in, func(t *testing.T) {
			_, err := cloudflarecache.NormalizeURLs("https://example.com", in)
			var target *cloudflarecache.InvalidTargetError
			if !errors.As(err, &target) || target.Kind != "URL" || !errors.Is(err, cloudflarecache.ErrInvalidTarget) {
				t.Fatalf("got %v, want an invalid URL error", err)
			}
		})
	}
}

func TestNormalizeRefusesARelativePathWithoutASiteURL(t *testing.T) {
	_, err := cloudflarecache.NormalizeURLs("", "/ads")
	if err == nil || !strings.Contains(err.Error(), "APP_URL") {
		t.Fatalf("got %v, want an error that names APP_URL", err)
	}
}

func TestNormalizeTags(t *testing.T) {
	got, err := cloudflarecache.NormalizeTags("Cat-45", "cat-45", " user-7 ", "CAT-45", "with space")
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"Cat-45", "user-7", "with space"}; !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}

	longest := strings.Repeat("a", cloudflarecache.MaxTagLength)
	if got, err := cloudflarecache.NormalizeTags(longest); err != nil || len(got) != 1 {
		t.Errorf("a tag of exactly %d bytes: got %v, %v", cloudflarecache.MaxTagLength, got, err)
	}

	for name, tag := range map[string]string{
		"comma":             "a,b",
		"non ascii":         "категория",
		"control character": "a\tb",
		"delete character":  "a\x7fb",
		"too long":          longest + "a",
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := cloudflarecache.NormalizeTags(tag); !errors.Is(err, cloudflarecache.ErrInvalidTarget) {
				t.Fatalf("got %v, want ErrInvalidTarget", err)
			}
		})
	}
}

func TestATooLongTagIsShortenedInTheError(t *testing.T) {
	_, err := cloudflarecache.NormalizeTags(strings.Repeat("b", 2000))
	if err == nil || len(err.Error()) > 200 || !strings.Contains(err.Error(), "longer than 1024") {
		t.Fatalf("got %v", err)
	}
}

func TestNormalizeHosts(t *testing.T) {
	got, err := cloudflarecache.NormalizeHosts("https://WWW.Example.com/path", "www.example.com", "static.example.com", "Магазин.bg")
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"www.example.com", "static.example.com", "xn--80aairftm.bg"}; !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}

	for _, host := range []string{"not a host", strings.Repeat("a", 64) + ".com", "www..example.com", "-bad.example.com", "bad-.example.com", "example.com:8080", strings.Repeat("a.", 127) + "com"} {
		t.Run(host, func(t *testing.T) {
			if _, err := cloudflarecache.NormalizeHosts(host); !errors.Is(err, cloudflarecache.ErrInvalidTarget) {
				t.Fatalf("got %v, want ErrInvalidTarget", err)
			}
		})
	}
}

func TestNormalizePrefixes(t *testing.T) {
	got, err := cloudflarecache.NormalizePrefixes("https://WWW.example.com/Blog", "www.example.com/Blog", "example.com", "магазин.bg/blog")
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"www.example.com/Blog", "example.com", "xn--80aairftm.bg/blog"}; !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}

	for _, prefix := range []string{"www.example.com/a?b=1", "www.example.com/a#top", "/blog", "not a host/blog"} {
		t.Run(prefix, func(t *testing.T) {
			if _, err := cloudflarecache.NormalizePrefixes(prefix); !errors.Is(err, cloudflarecache.ErrInvalidTarget) {
				t.Fatalf("got %v, want ErrInvalidTarget", err)
			}
		})
	}
}

func TestNormalizeEverythingAndUnknownTypes(t *testing.T) {
	if got, err := cloudflarecache.Normalize(cloudflarecache.Everything, "", "x"); err != nil || got != nil {
		t.Errorf("everything: got %v, %v", got, err)
	}
	if _, err := cloudflarecache.Normalize(cloudflarecache.Type(99), "", "x"); !errors.Is(err, cloudflarecache.ErrInvalidTarget) {
		t.Errorf("unknown type: got %v", err)
	}
}

func ExampleNormalizeURLs() {
	urls, err := cloudflarecache.NormalizeURLs("https://www.example.com",
		"/ads", "HTTPS://WWW.Example.com/ads#top", "https://магазин.bg/обяви")
	if err != nil {
		panic(err)
	}
	for _, u := range urls {
		fmt.Println(u)
	}
	// Output:
	// https://www.example.com/ads
	// https://xn--80aairftm.bg/%D0%BE%D0%B1%D1%8F%D0%B2%D0%B8
}
