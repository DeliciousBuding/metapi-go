package proxyhandler

import (
	"context"
	"strings"
	"sync"
	"time"

	"github.com/deliciousbuding/metapi-go/config"
	"github.com/deliciousbuding/metapi-go/platform"
	"github.com/deliciousbuding/metapi-go/proxy"
	"github.com/deliciousbuding/metapi-go/routing"
	"github.com/deliciousbuding/metapi-go/service"
	"golang.org/x/sync/semaphore"
)

const (
	sub2APILookupBudget = 500 * time.Millisecond
	sub2APIRecheckDelay = 150 * time.Millisecond
	sub2APIClockSkew    = 15 * time.Second
	sub2APIWorkers      = 8
)

// The last successful HTTP attempt can outlive its relay, including when
// Responses projects the HTTP result onto a WebSocket turn. Keep no request,
// response body or downstream writer in the observation.
type sub2APIBilling struct {
	cfg              *UpstreamConfig
	selected         *routing.SelectedChannel
	entry            proxy.ProxyLogEntry
	usage            ParsedUsage
	end              time.Time
	clientID, model  string
	stream, needsEOF bool
}

func (reply endpointReply) sub2APIBilling(ctx context.Context, usage ParsedUsage) *sub2APIBilling {
	s := reply.selected
	if s.Direct != nil || !service.IsSub2ApiPlatform(s.Site.Platform) || ctx.Err() != nil || usage.invalidForUserBudget {
		return nil
	}
	// Sub2API generates this on the response. The ingress request ID is
	// client-controlled and two concurrent requests can have identical usage.
	ids := reply.response.Header.Values("X-Client-Request-ID")
	if len(ids) != 1 || safeExternalRequestID(ids[0]) == nil || strings.ContainsAny(ids[0], " ,") {
		return nil
	}
	if s.Account.SiteID != s.Site.ID || s.TokenValue == "" || !service.HasSessionToken(s.Account.AccessToken) || s.Account.AccessToken == s.TokenValue ||
		strings.TrimSpace(reply.upstreamModel) == "" || service.IsMaskedTokenValue(s.TokenValue) ||
		service.IsAPIKeyConnection(&s.Account) || service.IsMaskedTokenValue(s.Account.AccessToken) {
		return nil
	}
	if service.IsForbiddenSiteTargetURL(s.Site.URL) {
		return nil
	}
	return &sub2APIBilling{cfg: reply.cfg, selected: s, usage: usage, end: time.Now(),
		clientID: ids[0], model: reply.upstreamModel, stream: reply.effectiveStream, needsEOF: reply.effectiveStream}
}

var sub2APISlots = semaphore.NewWeighted(sub2APIWorkers)

// Lifecycle completion has frozen gateway timing and settled the user budget.
// HTTP chunked and HTTP/2 responses still require ServeHTTP to return for EOF.
// Never queue work when saturated. Use the existing estimate immediately.
func (b *sub2APIBilling) finish(ctx context.Context, completed, httpRequest bool) {
	lookup := completed && ctx.Err() == nil
	if lookup && httpRequest && b.needsEOF {
		if sub2APISlots.TryAcquire(1) {
			// Keep the DB needed by the synchronous writer without retaining
			// an HTTP request context or router objects recycled after return.
			scope := proxyRequestScope{db: proxyScopeFromContext(ctx).db}
			go func() {
				defer sub2APISlots.Release(1)
				b.record(context.WithValue(context.Background(), proxyScopeKey{}, scope), true)
			}()
			return
		}
		lookup = false
	}
	b.record(ctx, lookup)
}

func (b *sub2APIBilling) record(ctx context.Context, lookup bool) {
	if lookup {
		if charge := b.charge(ctx); charge != nil {
			applySub2APICharge(&b.entry, charge)
		}
	}
	writeCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), time.Second)
	defer cancel()
	recordChannelSuccess(writeCtx, b.cfg, b.selected, b.model, b.entry.LatencyMs, b.entry.EstimatedCost)
	persistProxyLog(ctx, b.cfg, b.entry)
}

func (b *sub2APIBilling) charge(ctx context.Context) *platform.Sub2APICharge {
	s := b.selected
	// Management credentials use the account/site route, never a downstream
	// key's proxy override. Share one cancellation/deadline across both reads.
	ctx, cancel := context.WithTimeout(ctx, sub2APILookupBudget)
	defer cancel()
	deadline, _ := ctx.Deadline()
	pc := service.BuildPlatformProxyConfig(config.GetSafe(), &s.Account, &s.Site)
	for attempt := 0; ; attempt++ {
		charge, err := platform.FindSub2APICharge(ctx, s.Site.URL, s.Account.AccessToken, s.TokenValue, b.model, b.clientID, pc)
		if err != nil || ctx.Err() != nil {
			return nil
		}
		if charge != nil {
			if !matchesSub2APIUsage(charge, b.usage, b.end) || !claimSub2APICharge(charge.Panel, b.clientID, charge.ID) {
				return nil
			}
			return charge
		}
		if !b.stream || attempt != 0 || time.Until(deadline) <= sub2APIRecheckDelay {
			return nil
		}
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(sub2APIRecheckDelay):
		}
	}
}

func matchesSub2APIUsage(c *platform.Sub2APICharge, usage ParsedUsage, end time.Time) bool {
	if end.Sub(c.CreatedAt).Abs() > sub2APIClockSkew {
		return false
	}
	if (usage.cacheReadReported || usage.CacheReadTokens != 0) && usage.CacheReadTokens != c.CacheRead ||
		(usage.cacheCreationReported || usage.CacheCreationTokens != 0) && usage.CacheCreationTokens != c.CacheCreation {
		return false
	}
	if !usage.Found {
		return true
	}
	// ParsedUsage includes read and written cache tokens in the prompt.
	// Sub2API reports these separately. Some responses omit cache details.
	prompt := c.Input + c.CacheRead + c.CacheCreation
	return usage.PromptTokens == prompt && usage.CompletionTokens == c.Output && usage.TotalTokens == prompt+c.Output
}

// Do not retain API keys or response bodies. Claim both identities atomically
// for the full interval in which a row could pass the completion-time check.
type sub2APIClaim struct {
	panel, clientID string
	rowID           int64
}

var sub2APIClaims = struct {
	sync.Mutex
	until map[sub2APIClaim]time.Time
	sweep time.Time
}{until: make(map[sub2APIClaim]time.Time)}

func claimSub2APICharge(panel, clientID string, rowID int64) bool {
	claims := &sub2APIClaims
	claims.Lock()
	defer claims.Unlock()
	now := time.Now()
	if !now.Before(claims.sweep) {
		for id, until := range claims.until {
			if !now.Before(until) {
				delete(claims.until, id)
			}
		}
		claims.sweep = now.Add(time.Second)
	}
	row, request := sub2APIClaim{panel: panel, rowID: rowID}, sub2APIClaim{panel: panel, clientID: clientID}
	if len(claims.until) >= 16384 || now.Before(claims.until[row]) || now.Before(claims.until[request]) {
		return false
	}
	until := now.Add(2*sub2APIClockSkew + sub2APILookupBudget)
	claims.until[row], claims.until[request] = until, until
	return true
}

func applySub2APICharge(entry *proxy.ProxyLogEntry, charge *platform.Sub2APICharge) {
	prompt := charge.Input + charge.CacheRead + charge.CacheCreation
	total := prompt + charge.Output
	if entry.TotalTokens == nil {
		entry.PromptTokens, entry.CompletionTokens, entry.TotalTokens = &prompt, int64Ptr(charge.Output), &total
		entry.UsageSource = "self-log"
	}
	// Do not combine estimated component prices with an observed total.
	entry.BillingDetails = map[string]any{
		"quota_type": 0, "usage_source": entry.UsageSource,
		"usage": map[string]any{
			"prompt_tokens": prompt, "completion_tokens": charge.Output, "total_tokens": total,
			"billable_prompt_tokens": charge.Input, "prompt_tokens_include_cache": true,
			"cache_read_tokens": charge.CacheRead, "cache_creation_tokens": charge.CacheCreation,
		},
		"pricing":   map[string]any{"source": "sub2api_actual_cost", "platform": "sub2api", "model": *entry.ModelActual},
		"breakdown": map[string]any{"total_cost": charge.ActualCost, "fallback_total_cost": entry.EstimatedCost},
	}
	entry.EstimatedCost = charge.ActualCost
}
