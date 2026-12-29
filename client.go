package cloudflarecache

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"go.laravel.com/httpclient"
)

// envelope is the common shape of Cloudflare API v4 answers.
type envelope struct {
	Success bool            `json:"success"`
	Errors  json.RawMessage `json:"errors"`
	Result  json.RawMessage `json:"result"`
}

// TokenStatus is the answer of GET /user/tokens/verify.
type TokenStatus struct {
	ID     string `json:"id"`
	Status string `json:"status"`
}

// Zone is the part of GET /zones/{zone} the verify command shows.
type Zone struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Status string `json:"status"`
	Plan   struct {
		Name string `json:"name"`
	} `json:"plan"`
}

// VerifyToken asks Cloudflare whether the API token is valid and active. An account
// owned token is checked at /accounts/{account_id}/tokens/verify instead and fails here.
func (c *Cache) VerifyToken(ctx context.Context) (TokenStatus, error) {
	var token TokenStatus
	answer, _, err := c.send(ctx, http.MethodGet, "/user/tokens/verify", nil)
	if err != nil {
		return token, err
	}
	_ = json.Unmarshal(answer.Result, &token)

	return token, nil
}

// Zone reads the configured zone, which checks that the token can see it.
func (c *Cache) Zone(ctx context.Context) (Zone, error) {
	var zone Zone
	answer, _, err := c.send(ctx, http.MethodGet, "/zones/{zone}", nil)
	if err != nil {
		return zone, err
	}
	_ = json.Unmarshal(answer.Result, &zone)

	return zone, nil
}

// purgeRequest sends POST /zones/{zone}/purge_cache with one body.
func (c *Cache) purgeRequest(ctx context.Context, body map[string]any) (string, []Message, error) {
	answer, messages, err := c.send(ctx, http.MethodPost, "/zones/{zone}/purge_cache", body)
	if err != nil {
		return "", nil, err
	}
	var result struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(answer.Result, &result)

	return result.ID, messages, nil
}

// send makes one API call with retries on connection errors, 429 and 5xx answers.
// The token is read from the configuration for each call and scrubbed from every error.
func (c *Cache) send(ctx context.Context, method, path string, body any) (envelope, []Message, error) {
	if !c.Configured() {
		return envelope{}, nil, ErrNotConfigured
	}
	if err := ctx.Err(); err != nil {
		return envelope{}, nil, unreachable(ctx, err, "")
	}
	cfg := c.cfg
	waits := []time.Duration{max(0, cfg.RetrySleep)}
	client := httpclient.BaseURL(strings.TrimRight(cfg.BaseURL, "/")).
		Token(cfg.APIToken).
		AcceptJSON().
		Timeout(cfg.Timeout).
		URLParameters("zone", cfg.ZoneID).
		CheckRedirect(func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }).
		Retry(max(0, cfg.Retries)+1, waits...).
		RetryWhen(func(err error, _ int) bool {
			var status *httpclient.StatusError
			if errors.As(err, &status) {
				return status.Response.Status == http.StatusTooManyRequests || status.Response.Status >= 500
			}
			var conn *httpclient.ConnectionError

			return errors.As(err, &conn) && ctx.Err() == nil
		})
	if body != nil {
		client = client.JSON(body)
	}

	res, err := client.Send(ctx, method, path)
	if err != nil {
		var status *httpclient.StatusError
		if !errors.As(err, &status) {
			return envelope{}, nil, unreachable(ctx, err, cfg.APIToken)
		}
		res = status.Response
	}

	var answer envelope
	decodeErr := json.Unmarshal(res.Body, &answer)
	messages := parseMessages(answer.Errors)
	if decodeErr != nil || !res.Successful() || !answer.Success {
		if decodeErr != nil {
			messages = nil
		}

		return envelope{}, nil, newAPIError(res.Status, messages, cfg.APIToken)
	}

	return answer, messages, nil
}

func unreachable(ctx context.Context, err error, secret string) error {
	reason := err.Error()
	var conn *httpclient.ConnectionError
	if errors.As(err, &conn) && conn.Err != nil {
		reason = conn.Err.Error()
	}
	var cause error
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		cause = context.DeadlineExceeded
	case errors.Is(err, context.Canceled) || ctx.Err() != nil:
		cause = context.Cause(ctx)
		if cause == nil {
			cause = context.Canceled
		}
	}

	return &UnreachableError{Reason: redact(reason, secret), err: cause}
}

// parseMessages reads Cloudflare's errors list leniently: codes may arrive as numbers or strings.
func parseMessages(raw json.RawMessage) []Message {
	var items []map[string]any
	if len(raw) == 0 || json.Unmarshal(raw, &items) != nil {
		return nil
	}
	out := make([]Message, 0, len(items))
	for _, item := range items {
		m := Message{}
		switch code := item["code"].(type) {
		case float64:
			m.Code = int(code)
		case string:
			var n json.Number = json.Number(code)
			if i, err := n.Int64(); err == nil {
				m.Code = int(i)
			}
		}
		switch msg := item["message"].(type) {
		case string:
			m.Message = msg
		case float64, bool:
			b, _ := json.Marshal(msg)
			m.Message = string(b)
		}
		out = append(out, m)
	}

	return out
}
