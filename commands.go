package cloudflarecache

import (
	"context"
	"flag"
	"fmt"
	"strings"

	"go.laravel.com/console"
)

// listFlag collects a repeatable option such as --url a --url b.
type listFlag []string

func (l *listFlag) String() string { return strings.Join(*l, ",") }

func (l *listFlag) Set(value string) error {
	*l = append(*l, value)

	return nil
}

type purgeCommand struct {
	all                       bool
	sync                      bool
	urls, tags, hosts, prefix listFlag
}

func (*purgeCommand) Name() string { return "cloudflare-cache:purge" }
func (*purgeCommand) Description() string {
	return "Purge the Cloudflare cache: everything, or URLs, tags, hosts and prefixes"
}

func (p *purgeCommand) Flags(f *flag.FlagSet) {
	p.urls, p.tags, p.hosts, p.prefix = nil, nil, nil, nil
	f.BoolVar(&p.all, "all", false, "Purge everything in the zone")
	f.Var(&p.urls, "url", "A full URL or a path such as /about (repeatable)")
	f.Var(&p.tags, "tag", "A cache tag (repeatable)")
	f.Var(&p.hosts, "host", "A host name (repeatable)")
	f.Var(&p.prefix, "prefix", "A prefix such as www.example.com/blog (repeatable)")
	f.BoolVar(&p.sync, "sync", false, "Send now instead of queueing")
}

func (p *purgeCommand) Run(ctx context.Context, c *console.Console) error {
	type target struct {
		typ   Type
		items []string
	}
	var targets []target
	for _, t := range []target{{URLs, p.urls}, {Tags, p.tags}, {Hosts, p.hosts}, {Prefixes, p.prefix}} {
		if len(t.items) > 0 {
			targets = append(targets, t)
		}
	}
	if p.all && len(targets) > 0 {
		c.Error("--all cannot be combined with --url, --tag, --host or --prefix.")

		return console.Exit(2)
	}
	if !p.all && len(targets) == 0 {
		c.Error("Give --all, or at least one --url, --tag, --host or --prefix.")

		return console.Exit(2)
	}

	cache := From(ctx)
	if !cache.Enabled() {
		c.Warn("Cloudflare cache is disabled or not configured (CLOUDFLARE_CACHE_ZONE_ID, CLOUDFLARE_CACHE_API_TOKEN). Nothing was sent.")

		return nil
	}
	if p.all {
		targets = []target{{typ: Everything}}
	}

	for _, t := range targets {
		what := "everything"
		if t.typ != Everything {
			normalized, err := cache.Normalize(t.typ, t.items...)
			if err != nil {
				return err
			}
			what = fmt.Sprintf("%d %s", len(normalized), t.typ)
		}

		if !p.sync {
			queued, err := cache.Queue().Dispatch(ctx, t.typ, t.items...)
			if err != nil {
				return err
			}
			if queued {
				c.Successf("Queued purge of %s.", what)
			} else {
				c.Infof("A purge of %s is already waiting in the queue.", what)
			}

			continue
		}

		result, err := cache.Purge(ctx, t.typ, t.items...)
		if err != nil {
			return err
		}
		ids := ""
		if len(result.IDs) > 0 {
			ids = " (id " + strings.Join(result.IDs, ", ") + ")"
		}
		c.Successf("Purged %s in %d request(s)%s.", what, result.Requests, ids)
	}

	return nil
}

type verifyCommand struct{}

func (*verifyCommand) Name() string { return "cloudflare-cache:verify" }
func (*verifyCommand) Description() string {
	return "Check that the Cloudflare API token is active and can read the configured zone"
}

func (*verifyCommand) Run(ctx context.Context, c *console.Console) error {
	cache := From(ctx)
	if cache.cfg.ZoneID == "" || cache.cfg.APIToken == "" {
		c.Error("Not configured: set CLOUDFLARE_CACHE_ZONE_ID and CLOUDFLARE_CACHE_API_TOKEN.")

		return console.Exit(1)
	}
	if !cache.cfg.Enabled {
		c.Warn("CLOUDFLARE_CACHE_ENABLED is false: purges are skipped until it is turned on.")
	}

	ok := true
	token, err := cache.VerifyToken(ctx)
	switch {
	case err != nil:
		c.Error("Token: " + err.Error())
		c.Line("An account owned token is checked at /accounts/{account_id}/tokens/verify instead; the zone check below still applies.")
		ok = false
	default:
		status := token.Status
		if status == "" {
			status = "unknown"
		}
		c.Info("Token: " + status)
		ok = status == "active"
	}

	zone, err := cache.Zone(ctx)
	if err != nil {
		c.Error("Zone: " + err.Error())
		ok = false
	} else {
		name, status, plan := zone.Name, zone.Status, ""
		if name == "" {
			name = cache.cfg.ZoneID
		}
		if status == "" {
			status = "unknown"
		}
		if zone.Plan.Name != "" {
			plan = ", plan " + zone.Plan.Name
		}
		c.Infof("Zone: %s (%s%s)", name, status, plan)
	}

	if !ok {
		return console.Exit(1)
	}

	return nil
}
