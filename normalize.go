package cloudflarecache

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"golang.org/x/net/idna"
)

// MaxTagLength is the Cloudflare limit for one cache tag, in bytes.
const MaxTagLength = 1024

var (
	schemePrefix = regexp.MustCompile(`(?i)^[a-z][a-z0-9+.-]*://`)
	hostLabel    = regexp.MustCompile(`^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?$`)
)

// Normalize cleans purge input the way Cloudflare expects it: values are trimmed, empty
// ones dropped, the format checked and duplicates removed in the first order. A path
// that starts with "/" in a URL purge is joined to siteURL. Everything returns no items.
//
// An invalid value returns an *InvalidTargetError (errors.Is(err, ErrInvalidTarget)).
func Normalize(t Type, siteURL string, items ...string) ([]string, error) {
	switch t {
	case Everything:
		return nil, nil
	case URLs:
		return NormalizeURLs(siteURL, items...)
	case Tags:
		return NormalizeTags(items...)
	case Hosts:
		return NormalizeHosts(items...)
	case Prefixes:
		return NormalizePrefixes(items...)
	}

	return nil, &InvalidTargetError{Kind: "purge type", Value: t.String(), Reason: "unknown purge type"}
}

// NormalizeURLs returns full http(s) URLs in the form the cache sees: lower case scheme
// and host (international names in ASCII), non ASCII characters and spaces of the path
// and query percent encoded, no fragment and no user info. A path that starts with "/"
// is joined to siteURL, a protocol relative "//host/path" is refused.
func NormalizeURLs(siteURL string, items ...string) ([]string, error) {
	return unique(items, func(raw string) (string, string, error) {
		u := raw
		if strings.HasPrefix(u, "/") && !strings.HasPrefix(u, "//") {
			if siteURL == "" {
				return "", "", &InvalidTargetError{Kind: "URL", Value: raw, Reason: "a relative path needs the application URL (APP_URL or Config.SiteURL)"}
			}
			u = strings.TrimRight(siteURL, "/") + u
		}
		canonical, ok := canonicalURL(u)
		if !ok {
			return "", "", &InvalidTargetError{Kind: "URL", Value: raw, Reason: "expected a full http or https URL"}
		}

		return canonical, canonical, nil
	})
}

func canonicalURL(u string) (string, bool) {
	loc := schemePrefix.FindStringIndex(u)
	if loc == nil {
		return "", false
	}
	scheme := strings.ToLower(u[:loc[1]-3])
	if scheme != "http" && scheme != "https" {
		return "", false
	}
	rest := u[loc[1]:]
	end := strings.IndexAny(rest, "/?#")
	if end < 0 {
		end = len(rest)
	}
	authority, rest := rest[:end], rest[end:]
	if at := strings.LastIndex(authority, "@"); at >= 0 {
		authority = authority[at+1:]
	}
	host, port := authority, ""
	if colon := strings.LastIndex(authority, ":"); colon >= 0 {
		host, port = authority[:colon], authority[colon+1:]
		if port != "" {
			n, err := strconv.Atoi(port)
			if err != nil || n < 0 || n > 65535 || strings.ContainsAny(port, "+-") {
				return "", false
			}
			port = ":" + strconv.Itoa(n)
		}
	}
	host = asciiHost(host)
	if !validHost(host) {
		return "", false
	}
	if hash := strings.IndexByte(rest, '#'); hash >= 0 {
		rest = rest[:hash]
	}
	path, query, _ := strings.Cut(rest, "?")
	out := scheme + "://" + host + port + encodeNonASCII(path)
	if query != "" {
		out += "?" + encodeNonASCII(query)
	}

	return out, true
}

// NormalizeTags checks cache tags: printable ASCII and spaces only, no comma, at most
// MaxTagLength bytes. Cloudflare compares tags without case, so "Cat-1" and "cat-1"
// count as one and the first spelling is kept.
func NormalizeTags(items ...string) ([]string, error) {
	return unique(items, func(tag string) (string, string, error) {
		if strings.Contains(tag, ",") {
			return "", "", &InvalidTargetError{Kind: "tag", Value: tag, Reason: "a tag cannot contain a comma"}
		}
		for i := 0; i < len(tag); i++ {
			if tag[i] < 0x20 || tag[i] > 0x7e {
				return "", "", &InvalidTargetError{Kind: "tag", Value: tag, Reason: "use printable ASCII characters only"}
			}
		}
		if len(tag) > MaxTagLength {
			return "", "", &InvalidTargetError{Kind: "tag", Value: tag[:40] + "...", Reason: fmt.Sprintf("longer than %d characters", MaxTagLength)}
		}

		return strings.ToLower(tag), tag, nil
	})
}

// NormalizeHosts returns lower case host names. A URL is accepted and reduced to its host.
func NormalizeHosts(items ...string) ([]string, error) {
	return unique(items, func(value string) (string, string, error) {
		host, _, _ := strings.Cut(withoutScheme(value), "/")
		host = asciiHost(host)
		if !validHost(host) {
			return "", "", &InvalidTargetError{Kind: "host", Value: value, Reason: "expected a host name such as www.example.com"}
		}

		return host, host, nil
	})
}

// NormalizePrefixes returns "host/path" without a scheme, the form Cloudflare expects.
// Only the host is lowered, the path is kept as it is. A query string or a fragment is refused.
func NormalizePrefixes(items ...string) ([]string, error) {
	return unique(items, func(value string) (string, string, error) {
		prefix := withoutScheme(value)
		if strings.ContainsAny(prefix, "?#") {
			return "", "", &InvalidTargetError{Kind: "prefix", Value: value, Reason: "a prefix cannot have a query string or fragment"}
		}
		host, path, hasPath := strings.Cut(prefix, "/")
		host = asciiHost(host)
		if !validHost(host) {
			return "", "", &InvalidTargetError{Kind: "prefix", Value: value, Reason: "expected host/path such as www.example.com/blog"}
		}
		if hasPath {
			host += "/" + path
		}

		return host, host, nil
	})
}

// unique trims the items, drops empty ones and keeps the first value of each key.
func unique(items []string, normalize func(string) (key, value string, err error)) ([]string, error) {
	var out []string
	seen := make(map[string]bool, len(items))
	for _, item := range items {
		item = strings.TrimSpace(item)
		if item == "" {
			continue
		}
		key, value, err := normalize(item)
		if err != nil {
			return nil, err
		}
		if !seen[key] {
			seen[key] = true
			out = append(out, value)
		}
	}

	return out, nil
}

func withoutScheme(value string) string {
	return schemePrefix.ReplaceAllString(value, "")
}

// asciiHost lowers a host name and turns an international name into its ASCII (punycode) form.
func asciiHost(host string) string {
	host = strings.ToLower(host)
	for i := 0; i < len(host); i++ {
		if host[i] >= 0x80 {
			if ascii, err := idna.Lookup.ToASCII(host); err == nil {
				return ascii
			}

			return host
		}
	}

	return host
}

func validHost(host string) bool {
	if host == "" || len(host) > 253 {
		return false
	}
	for label := range strings.SplitSeq(host, ".") {
		if !hostLabel.MatchString(label) {
			return false
		}
	}

	return true
}

// encodeNonASCII percent encodes every byte outside the printable ASCII range, spaces included.
func encodeNonASCII(value string) string {
	const hex = "0123456789ABCDEF"
	var b strings.Builder
	for i := 0; i < len(value); i++ {
		c := value[i]
		if c < 0x21 || c > 0x7e {
			b.WriteByte('%')
			b.WriteByte(hex[c>>4])
			b.WriteByte(hex[c&15])

			continue
		}
		b.WriteByte(c)
	}

	return b.String()
}
