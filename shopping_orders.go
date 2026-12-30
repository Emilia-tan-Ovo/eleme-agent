package main

import (
	"context"
	_ "embed"
	"slices"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

//go:embed shopping/orders.js
var ordersJS string

type ordersArgs struct {
	Cursor string `json:"cursor,omitempty"`
	Size   int    `json:"page_size,omitempty"`
}

type detailArgs struct {
	Ref  string `json:"order_ref" jsonschema:"opaque order_ref from orders or history, never a tail or a merchant name"`
	Mode string `json:"mode,omitempty" jsonschema:"inspect by default; only explicit open may enter the selected detail from the list"`
}

// Transient renderer output only. Never return or retain these keys.
type orderEvidence struct {
	Position                                  *int
	Stale                                     bool
	Updated                                   string
	Distance                                  *int
	PayButton                                 bool
	Key, ShopKey, Name, Placed, Status, Entry string
}

type renderedOrders struct {
	Login                       bool
	Account                     string
	Rows                        []orderEvidence
	Detail, Complete, Truncated bool
}

type orderSummary struct {
	Stale             bool `json:"stale,omitempty"`
	updated           time.Time
	progressIssue     string
	distance          *int
	stage             int
	deliveryConfirmed bool
	PaymentConflict   bool       `json:"payment_conflict,omitempty"`
	Ref               string     `json:"order_ref,omitempty"`
	Tail              string     `json:"tail,omitempty"`
	Shop              shopView   `json:"shop"`
	Status            string     `json:"status"`
	Placed            *time.Time `json:"placed_at,omitempty"`
	Entry             string     `json:"detail_entry"`
}

// Do not match a substring in a disclaimer or a negated status.
func exactStatus(text string) statusRule {
	if text == "未取餐" || text == "骑手未取餐" || text == "骑手还未取餐" {
		return statusRule{key: "awaiting_pickup", label: "未取餐", stage: 2}
	}
	if text == "已完成" {
		return statusRules[0]
	}
	for _, rule := range statusRules {
		if rule.label == text || slices.Contains(rule.needle, text) {
			return rule
		}
	}
	return statusRule{key: "unknown"}
}

func (o orderSummary) finished() bool {
	return o.Status == "delivered" || o.Status == "cancelled" || o.Status == "refunded"
}

func (row orderEvidence) summary(at time.Time) orderSummary {
	status := exactStatus(row.Status)
	out := orderSummary{Shop: shopView{Name: row.Name}, Entry: row.Entry, Status: status.key,
		stage: status.stage, updated: statusTime(row.Updated), distance: row.Distance, deliveryConfirmed: reportsDelivery(row.Status)}
	if row.PayButton && out.Status != "pending_payment" {
		out.Status = "unknown"
		out.PaymentConflict = true
	}
	out.Stale = row.Stale
	const layout = "2006-01-02 15:04"
	placed, err := time.ParseInLocation(layout, row.Placed, serviceZone)
	if err != nil || placed.After(at) || placed.Format(layout) != row.Placed {
		return out
	}
	out.Placed = &placed
	return out
}

func (s *shopping) identifyOrder(row orderEvidence, at time.Time, account string) orderSummary {
	out := row.summary(at)
	key := row.targetKey(s.origin, account)
	if s.account == "" || out.Placed == nil || key == "" {
		return out
	}
	out.Shop.Ref = s.token("shop", row.ShopKey, row.Name)
	out.Ref = s.token("order", s.account, row.Key, out.Shop.Ref, row.Placed)
	out.Tail = row.Key[len(row.Key)-4:]
	if s.targets == nil {
		s.targets = make(map[string]string)
	}
	if len(s.targets) < 300 {
		s.targets[out.Ref] = key
	}
	return out
}

type orderPage struct {
	page      *shoppingPage
	detail    bool
	complete  bool
	truncated bool
	rows      []orderSummary
}

func ordersPart(out **renderedOrders) section {
	return section{ordersJS + "return readOrders();", out}
}

func (s *shopping) readOrders(ctx context.Context, extras ...section) (*orderPage, error) {
	var raw *renderedOrders
	page, err := s.observe(ctx, append([]section{ordersPart(&raw)}, extras...)...)
	if err != nil {
		return nil, err
	}
	if page.Kind == "login" {
		return nil, shoppingError("human_confirmation_required")
	}
	if raw == nil || page.Kind != "orders" && page.Kind != "order_detail" || raw.Detail != (page.Kind == "order_detail") {
		return nil, shoppingError("orders_unavailable")
	}
	out := &orderPage{page: page, detail: raw.Detail, complete: raw.Complete, truncated: raw.Truncated}
	for _, r := range raw.Rows {
		row := s.identifyOrder(r, page.Captured, raw.Account)
		if row.Ref != "" {
			row.progressIssue = s.rememberProgress(row, page.Captured)
		}
		out.rows = append(out.rows, row)
	}
	return out, nil
}

func (p *orderPage) find(ref string) (orderSummary, int, bool) {
	if ref != "" {
		for i, row := range p.rows {
			if row.Ref == ref {
				return row, i, true
			}
		}
	}
	return orderSummary{}, -1, false
}

type orderListView struct {
	Source   string         `json:"source"`
	Captured time.Time      `json:"captured_at"`
	Orders   []orderSummary `json:"orders"`
	Pending  *bool          `json:"pending_payment"`
	Confirm  bool           `json:"needs_confirmation"`
	Next     string         `json:"next_cursor,omitempty"`
	Coverage string         `json:"coverage"`
	Missing  []string       `json:"missing,omitempty"`
}

func (s *shopping) orders(ctx context.Context, a ordersArgs, history bool) (any, error) {
	if a.Size == 0 {
		a.Size = 12
	}
	if a.Size < 1 || a.Size > 30 {
		return nil, shoppingError("invalid_filter")
	}
	book, err := s.readOrders(ctx)
	if err != nil {
		return nil, err
	}
	p := book.page
	out := orderListView{Source: p.Kind, Captured: p.Captured, Coverage: "partial", Orders: []orderSummary{}}
	var matches []orderSummary
	// Scan all loaded records for pending payments, not just the page
	// or category asked for. A partial list cannot rule one out.
	switch {
	case book.detail:
		out.Missing = append(out.Missing, "detail_only")
	case book.truncated:
		out.Missing = append(out.Missing, "list_truncated")
	case !book.complete:
		out.Missing = append(out.Missing, "end_unverified")
	}
	for _, row := range book.rows {
		if row.Status == "pending_payment" {
			out.Pending = new(true)
		}
		if (row.Status == "unknown" || row.Ref == "") && !slices.Contains(out.Missing, "order_unverified") {
			out.Missing = append(out.Missing, "order_unverified")
		}
		if row.finished() == history {
			matches = append(matches, row)
		}
	}
	complete := len(out.Missing) == 0
	if out.Pending == nil && complete {
		out.Pending = new(false)
	}
	out.Confirm = !complete || len(matches) > 1
	version := s.token("orders", p.document, book.rows, history, a.Size, book.complete)
	start := 0
	if a.Cursor != "" {
		for start = a.Size; start < len(matches) && a.Cursor != s.token("cursor", version, start); start += a.Size {
		}
		if start >= len(matches) {
			return nil, shoppingError("stale_cursor")
		}
	}
	end := min(len(matches), start+a.Size)
	out.Orders = append(out.Orders, matches[start:end]...)
	if end < len(matches) {
		out.Next = s.token("cursor", version, end)
		out.Missing = append(out.Missing, "more_results")
	} else if complete {
		out.Coverage = "complete"
	}
	return out, nil
}

func registerOrders(server *mcp.Server, s *shopping) {
	addShoppingTool(server, s, "orders", "Read only loaded active, unpaid and uncertain orders. A pending payment may be an older order. Identify by shop and placement time, never by position or tail alone. No navigation.", func(ctx context.Context, a ordersArgs) (any, error) { return s.orders(ctx, a, false) })
	addShoppingTool(server, s, "history", "Read only loaded finished orders. Check pending_payment separately. A partial page cannot exclude older unpaid orders. No navigation or reordering.", func(ctx context.Context, a ordersArgs) (any, error) { return s.orders(ctx, a, true) })
	addShoppingTool(server, s, "order_detail", "Inspect a specific order and compare verified paid amounts in fen with the last matching handover. Only explicit open may visit this order. Never infer the actor, submit or pay.", s.orderDetail)
}
