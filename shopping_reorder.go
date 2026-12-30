package main

import (
	"context"
	_ "embed"
	"slices"
	"strconv"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

//go:embed shopping/reorder.js
var reorderJS string

type reorderArgs struct {
	Ref string `json:"order_ref" jsonschema:"exact delivered order_ref from the loaded history; not a last-four hint"`
}

type repeatEvidence struct {
	Reason string
	Count  *int
	Ledger rawLedger
}

type reorderResult struct {
	Status   string     `json:"status"`
	Reason   string     `json:"reason,omitempty"`
	Source   string     `json:"source"`
	Captured time.Time  `json:"captured_at"`
	Order    string     `json:"order_ref,omitempty"`
	Before   *int       `json:"before_count"`
	Original []cartLine `json:"original,omitempty"`
	Paid     *int       `json:"previous_paid_fen"`
	Subtotal *int       `json:"original_subtotal_fen"`
	Match    *bool      `json:"matches_items"`
	Delta    *int       `json:"subtotal_delta_fen"`
	Version  string     `json:"cart_version,omitempty"`
	Cart     *cartView  `json:"cart,omitempty"`
}

func destinationPart(dst *string) section {
	return section{shopsJS + ordersJS + reorderJS + "return destinationIssue();", dst}
}

func (p *orderPage) reorderBlocker() string {
	uncertain := !p.complete || p.detail
	for _, other := range p.rows {
		if other.Status == "pending_payment" {
			return "pending_payment"
		}
		if other.Ref == "" || other.Status == "unknown" {
			uncertain = true
		}
	}
	if uncertain {
		return "pending_unverified"
	}
	return ""
}

// The history card is a price record, not a quote for a new purchase.
// A confirmed, empty cart and a single explicit cart-only action are
// required; there is no fallback to menu searches, clears or replacements.
func (s *shopping) reorder(ctx context.Context, a reorderArgs) (any, error) {
	out := &reorderResult{Status: "not_attempted", Source: "history", Captured: s.now().UTC()}
	stop := func(reason string) (any, error) { out.Reason = reason; return out, nil }
	if version, seen := s.reorders[a.Ref]; seen {
		var issue string
		p, e := s.observe(ctx, destinationPart(&issue))
		if e != nil {
			return stop("reconcile_required")
		}
		if version == "" || p.Version != version || issue != "" {
			return stop("already_attempted")
		}
		out.Source, out.Captured, out.Order = p.Source, p.Captured, a.Ref
		out.Status, out.Match, out.Cart, out.Version = "unchanged", new(true), &p.Cart, p.Version
		return out, nil
	}

	first, err := s.readOrders(ctx)
	if err != nil {
		return stop(shoppingCode(err))
	}
	row, index, ok := first.find(a.Ref)
	if !ok || row.Status != "delivered" {
		return stop("order_unverified")
	}
	out.Order = row.Ref
	if code := first.reorderBlocker(); code != "" {
		return stop(code)
	}
	if len(s.reorders) >= 32 {
		return stop("attempt_limit")
	}
	// First locate the order by identity, then collect just its panel.
	// Both the index and the identity must survive this second read.
	pos := strconv.Itoa(index)
	var panel *repeatEvidence
	part := section{ordersJS + ledgerJS + reorderJS + "return readReorder(" + pos + ");", &panel}
	book, err := s.readOrders(ctx, part)
	if err != nil {
		return stop(shoppingCode(err))
	}
	current, i, found := book.find(a.Ref)
	p := book.page
	out.Captured = p.Captured
	if !found || i != index || p.document != first.page.document || current.Status != "delivered" || panel == nil {
		return stop("order_changed")
	}
	if p.Address.Ref == "" || p.Address.Ref != first.page.Address.Ref {
		return stop("address_changed")
	}
	if p.gesture != first.page.gesture || first.page.Control == "user" {
		return stop("user_active")
	}
	if code := book.reorderBlocker(); code != "" {
		return stop(code)
	}
	out.Before = panel.Count
	if panel.Reason != "" {
		return stop(panel.Reason)
	}
	if panel.Count == nil || *panel.Count != 0 {
		return stop("cart_unverified")
	}
	if last := s.lastCart; last != nil && last.Shop.Ref == row.Shop.Ref && last.Cart.Coverage != "empty" {
		return stop("cart_conflict")
	}
	// Viewing another branch does not reconcile this branch's cart.
	for i := len(s.history) - 1; i >= 0; i-- {
		seen := s.history[i]
		if seen.Shop.Ref == row.Shop.Ref && (seen.Kind == "restaurant" || seen.Kind == "cart") {
			if seen.Version == "" || seen.Cart.Coverage != "empty" || seen.Address.Ref != p.Address.Ref {
				return stop("cart_conflict")
			}
			break
		}
	}
	bill := s.readBill(row.Shop.Ref, panel.Ledger)
	if slices.Contains(bill.Missing, "items_unverified") {
		return stop("items_unverified")
	}
	out.Original, out.Paid = bill.Lines, bill.Total
	subtotal := 0
	for _, line := range bill.Lines {
		subtotal += *line.Quantity * *line.UnitFen
	}
	out.Subtotal = &subtotal
	cmd := shoppingCommand{parts: []section{ordersPart(nil), part}, selectJS: ordersJS + reorderJS + "return reorderButton(" + pos + ");"}
	clicked, err := s.act(ctx, p, cmd)
	if !clicked {
		return stop(shoppingCode(err))
	}
	// A dropped reply can still mean that the cart changed.
	if s.reorders == nil {
		s.reorders = make(map[string]string)
	}
	s.reorders[row.Ref] = ""
	out.Status = "unknown"
	if err != nil {
		return stop("reconcile_required")
	}

	err = readBack(ctx, func() (bool, error) {
		var issue string
		next, e := s.observe(ctx, destinationPart(&issue))
		if e != nil {
			return true, e
		}
		if next.Kind == "orders" {
			return false, nil
		}
		out.Status = "conflict"
		out.Captured = next.Captured
		if next.Kind != "restaurant" && next.Kind != "cart" || !next.bound || next.Shop.Ref != row.Shop.Ref || next.Address.Ref != p.Address.Ref {
			out.Reason = "destination_changed"
			return true, nil
		}
		out.Source, out.Cart = next.Source, &next.Cart
		if next.Control == "user" {
			out.Reason = "user_active"
			return true, nil
		}
		if issue != "" {
			out.Reason = issue
			return true, nil
		}
		if next.Version == "" || next.Cart.Subtotal == nil || next.Channel != "delivery" {
			out.Reason = "cart_unverified"
			return true, nil
		}
		out.Delta = new(*next.Cart.Subtotal - subtotal)
		out.Match = new(sameItems(bill.Lines, next.Cart.Lines))
		if !*out.Match {
			out.Reason = "items_changed"
			return true, nil
		}
		out.Status, out.Version = "verified", next.Version
		s.reorders[row.Ref] = next.Version
		return true, nil
	})
	if err != nil {
		return stop("reconcile_required")
	}
	return out, nil
}

func registerReorder(server *mcp.Server, s *shopping) {
	addShoppingTool(server, s, "reorder", "Restore only one explicitly selected delivered order into that branch's empty cart, at most once. Requires a complete visible list, no pending payments, confirmed stock and a cart-only action. Compare items and current prices in fen. Never submits or pays. Stop and reconcile conflicts or unknown outcomes.", s.reorder)
}
