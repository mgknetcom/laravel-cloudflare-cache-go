package cloudflarecache

import (
	"encoding/json"
	"fmt"
)

// Type is what a purge removes from the Cloudflare cache.
type Type int

// The purge types. Each one is sent under its own key of the request body.
const (
	Everything Type = iota + 1
	URLs
	Tags
	Hosts
	Prefixes
)

var typeKeys = map[Type]string{
	Everything: "purge_everything",
	URLs:       "files",
	Tags:       "tags",
	Hosts:      "hosts",
	Prefixes:   "prefixes",
}

var typeLabels = map[Type]string{
	Everything: "everything",
	URLs:       "URLs",
	Tags:       "tags",
	Hosts:      "hosts",
	Prefixes:   "prefixes",
}

// Key returns the key of the Cloudflare request body, such as "files" for URLs.
func (t Type) Key() string { return typeKeys[t] }

// String returns a label for messages, such as "URLs".
func (t Type) String() string {
	if label, ok := typeLabels[t]; ok {
		return label
	}

	return fmt.Sprintf("Type(%d)", int(t))
}

// Valid reports whether t is one of the purge types.
func (t Type) Valid() bool {
	_, ok := typeKeys[t]

	return ok
}

// MarshalJSON stores the type by its request body key, so queued jobs stay readable.
func (t Type) MarshalJSON() ([]byte, error) {
	if !t.Valid() {
		return nil, fmt.Errorf("cloudflarecache: unknown purge type %d", int(t))
	}

	return json.Marshal(t.Key())
}

// UnmarshalJSON reads a type stored by MarshalJSON.
func (t *Type) UnmarshalJSON(data []byte) error {
	var key string
	if err := json.Unmarshal(data, &key); err != nil {
		return err
	}
	for typ, k := range typeKeys {
		if k == key {
			*t = typ

			return nil
		}
	}

	return fmt.Errorf("cloudflarecache: unknown purge type %q", key)
}

// Message is an error or a notice in a Cloudflare API answer.
type Message struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

// Result is the outcome of one purge call, which may have sent several requests.
//
// OK is true when Cloudflare accepted every request. Skipped is true when nothing was
// sent: the package is turned off or not configured, or the list was empty after
// normalisation. When a later batch fails, the purge returns an error together with a
// Result that holds the batches Cloudflare accepted before it.
type Result struct {
	// Type is what was purged.
	Type Type
	// Items are the normalised URLs, tags, hosts or prefixes.
	Items []string
	OK    bool
	// Skipped is true when no request was sent.
	Skipped bool
	// IDs are the purge request IDs Cloudflare returned.
	IDs []string
	// Messages are errors or notices Cloudflare sent with a successful answer.
	Messages []Message
	// Requests is the number of requests Cloudflare accepted.
	Requests int
}

func skipped(t Type, items []string) Result {
	return Result{Type: t, Items: items, Skipped: true}
}
