package main

import (
	"context"
	"encoding/json"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// Only an omitted argument selects legacy tracking. Reject null in the
// schema, and treat even an explicitly empty target as a strict request.
func strictTarget(req *mcp.CallToolRequest, ref string) bool {
	if ref != "" {
		return true
	}
	var fields struct {
		Ref json.RawMessage `json:"order_ref"`
	}
	raw := req.Params.Arguments
	return len(raw) != 0 && (json.Unmarshal(raw, &fields) != nil || fields.Ref != nil)
}

// Enabled legacy handlers enter with the same lock as the checked tools.
// Keep it for each read, not the idle seconds between reads. A handover
// (even one that has already ended) invalidates a sleeping caller.
func (s *shopping) pauseFor(req *mcp.CallToolRequest, name string) func(context.Context, time.Duration) error {
	if s.origin == "" {
		return pausePolling
	}
	return func(ctx context.Context, d time.Duration) error {
		epoch := s.authority
		s.mu.Unlock()
		err := pausePolling(ctx, d)
		s.mu.Lock()
		if err != nil {
			return err
		}
		if !s.allowed(name, req.Session) {
			return shoppingError("user_in_control")
		}
		if epoch != s.authority {
			return shoppingError("session_changed")
		}
		return nil
	}
}

// Disposable, account-scoped event memory. No full order IDs or page
// contents; never evict a prior alert to make another one appear new.
type trackCursor struct {
	at     time.Time
	status string
	stage  int
	sent   map[string]bool
}

// A completed transaction belongs in history but does not necessarily
// mean a rider delivered it (for example, the user collected the order).
func reportsDelivery(status string) bool {
	switch status {
	case "已送达", "已送到指定位置", "已送至指定", "已送到", "已完成配送", "配送完成", "已签收":
		return true
	}
	return false
}

func (prev trackCursor) rejects(next orderSummary, at time.Time) bool {
	if at.Before(prev.at) || at.Equal(prev.at) && next.Status != prev.status {
		return true
	}
	switch prev.status {
	case "refunded":
		return next.Status != "refunded"
	case "delivered", "cancelled":
		return next.Status != prev.status && next.Status != "refunded"
	default:
		return !next.finished() && next.stage < prev.stage
	}
}

func statusTime(value string) time.Time {
	const layout = "2006-01-02 15:04:05"
	at, err := time.ParseInLocation(layout, value, serviceZone)
	if err != nil || at.Format(layout) != value {
		return time.Time{}
	}
	return at
}

func (prev *trackCursor) observe(row orderSummary, captured time.Time) string {
	switch {
	case row.Stale:
		return "stale"
	case row.Status == "unknown" || row.Status == "delivered" && !row.deliveryConfirmed:
		return "status_unverified"
	case row.updated.IsZero():
		return "freshness_unverified"
	case row.Placed == nil || row.updated.Before(*row.Placed) || row.updated.After(captured) ||
		captured.Sub(row.updated) > time.Minute || prev.rejects(row, row.updated):
		return "stale"
	}
	prev.at, prev.status, prev.stage = row.updated, row.Status, row.stage
	return ""
}

// Every checked list or detail read establishes a lower bound for later
// progress. Seeing a status outside a tracking call never consumes its event.
func (s *shopping) rememberProgress(row orderSummary, captured time.Time) string {
	prev, seen := s.tracks[row.Ref]
	if issue := prev.observe(row, captured); issue != "" {
		return issue
	}
	if !seen && len(s.tracks) >= 300 {
		return "tracking_limit"
	}
	if s.tracks == nil {
		s.tracks = map[string]trackCursor{}
	}
	s.tracks[row.Ref] = prev
	return ""
}

type strictProgress struct {
	Source   string     `json:"source"`
	Captured time.Time  `json:"captured_at"`
	Updated  *time.Time `json:"status_updated_at,omitempty"`
	Ref      string     `json:"order_ref,omitempty"`
	Matched  bool       `json:"target_matched"`
	Reason   string     `json:"reason"`
	Status   string     `json:"status_key,omitempty"`
	Stage    *int       `json:"stage,omitempty"`
	Picked   *bool      `json:"picked_up"`
	Distance *int       `json:"distance_m,omitempty"`
	Event    string     `json:"event,omitempty"`
	New      bool       `json:"new_event"`
}

func (s *shopping) sampleOrder(ctx context.Context, ref string, within int) *strictProgress {
	r := &strictProgress{Source: "rendered", Captured: s.now().UTC(), Reason: "target_lost"}
	book, err := s.readOrders(ctx)
	if err != nil {
		switch shoppingCode(err) {
		case "orders_unavailable": // wrong page or missing evidence
		case "human_confirmation_required":
			r.Reason = "human_confirmation_required"
		default:
			r.Reason = "interrupted"
		}
		return r
	}
	r.Source, r.Captured = book.page.Kind, book.page.Captured
	row, _, ok := book.find(ref)
	if !ok {
		return r
	}
	r.Ref, r.Matched = ref, true
	if !row.updated.IsZero() {
		r.Updated = &row.updated
	}
	if row.progressIssue != "" {
		r.Reason = row.progressIssue
		return r
	}
	prev := s.tracks[ref]
	r.Status, r.Stage, r.Reason = row.Status, &row.stage, "tracking"
	var event string
	if row.finished() {
		event = row.Status
	} else if row.Status == "pending_payment" {
		r.Reason = "pending_payment"
	} else {
		r.Picked = new(row.stage >= 3)
		r.Distance = row.distance
		if *r.Picked && within > 0 && row.distance != nil && *row.distance <= within {
			event = eventNear
		}
	}
	if event != "" {
		r.Reason = event
		if !prev.sent[event] {
			r.Event, r.New = event, true
			if prev.sent == nil {
				prev.sent = make(map[string]bool)
			}
			prev.sent[event] = true
		}
	}
	s.tracks[ref] = prev
	return r
}

// Strict mode never uses keepOrderOpen, the first active card or the
// legacy last-four display string. Losing the target ends this call.
func (s *shopping) trackExact(ctx context.Context, req *mcp.CallToolRequest, ref string, within int, limit time.Duration, progress func()) (*mcp.CallToolResult, any, error) {
	if s.origin == "" {
		return toolError(shoppingError("authorization_required")), nil, nil
	}
	if within < 0 || within > 5000 {
		return toolError(shoppingError("invalid_alert_distance")), nil, nil
	}
	if ref == "" || s.client != req.Session {
		return textToolResult(strictProgress{Source: "session", Reason: "target_lost", Captured: s.now().UTC()}), nil, nil
	}
	deadline := time.Now().Add(limit)
	pause := s.pauseFor(req, "wait_until")
	for {
		r := s.sampleOrder(ctx, ref, within)
		if ctx.Err() != nil {
			return toolError(ctx.Err()), nil, nil
		}
		if limit == 0 || r.Reason != "tracking" {
			return textToolResult(r), nil, nil
		}
		if progress != nil {
			progress()
		}
		next := min(time.Until(deadline), 5*time.Second)
		if next > 0 {
			if err := pause(ctx, next); err != nil {
				return toolError(err), nil, nil
			}
		}
		if !time.Now().Before(deadline) {
			r.Reason = eventTimeout
			return textToolResult(r), nil, nil
		}
	}
}
