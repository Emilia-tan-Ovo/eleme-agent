package main

import (
	"context"
	"strconv"
	"time"
)

type rawReceipt struct {
	Ledger     rawLedger
	Address    bool
	Slot, Mode string
}

func receiptPart(dst **rawReceipt) section {
	return section{ordersJS + ledgerJS + "return readReceipt();", dst}
}

type receiptChanges struct {
	Quote      string `json:"checkout_quote_ref"`
	Before     int    `json:"before_fen"`
	Amount     int    `json:"total_delta_fen"`
	Goods      *int   `json:"goods_delta_fen"`
	Packaging  int    `json:"packaging_delta_fen"`
	Delivery   int    `json:"delivery_delta_fen"`
	Extras     int    `json:"extras_delta_fen"`
	Store      int    `json:"store_discount_delta_fen"`
	Voucher    int    `json:"voucher_delta_fen"`
	BeforeTime string `json:"before_time,omitempty"`
	Shift      *int   `json:"shift_minutes"`
}

type orderReceipt struct {
	orderSummary
	Source       string          `json:"source"`
	Captured     time.Time       `json:"captured_at"`
	Navigation   string          `json:"navigation"`
	Payment      string          `json:"payment"`
	Quote        string          `json:"quote_ref,omitempty"`
	Address      addressView     `json:"address"`
	AddressMatch *bool           `json:"address_match"`
	Bill         shoppingBill    `json:"bill"`
	Mode         string          `json:"delivery_mode"`
	Slot         string          `json:"delivery_time,omitempty"`
	Comparison   string          `json:"comparison"`
	Changes      *receiptChanges `json:"changes,omitempty"`
}

// Positive discount deltas mean greater savings. Compare the selected
// receipt with the pre-submit snapshot, not with a simulation. A matching
// context is not proof of who changed the options.
func (r *orderReceipt) compareHandoff(h *handoff) string {
	if h == nil {
		return "no_baseline"
	}
	if r.Address.Ref != "" {
		r.AddressMatch = new(h.Address == r.Address.Ref)
	}
	switch {
	case r.Payment != "paid":
		return "payment_unverified"
	case r.Shop.Ref != h.Shop:
		return "shop_changed"
	case r.AddressMatch == nil || !*r.AddressMatch:
		return "address_unverified"
	case r.Placed == nil || r.Placed.Before(h.At.Truncate(time.Minute)) || r.Placed.Sub(h.At) > 30*time.Minute:
		return "time_mismatch"
	case h.Mode == "unknown" || r.Mode != h.Mode:
		return "delivery_mode_unverified"
	case !sameItems(h.Bill.Lines, r.Bill.Lines):
		return "items_changed"
	}
	a, b := h.Bill, r.Bill
	d := &receiptChanges{Quote: h.Quote, Before: *a.Total, Amount: *b.Total - *a.Total, BeforeTime: h.Slot,
		Packaging: *b.Packaging - *a.Packaging, Delivery: *b.Delivery - *a.Delivery, Extras: *b.Extras - *a.Extras,
		Store: *b.Store - *a.Store, Voucher: *b.Voucher - *a.Voucher}
	x, y, ok := deliveryWindow(h.Slot)
	if a.Goods != nil && b.Goods != nil {
		d.Goods = new(*b.Goods - *a.Goods)
	}
	u, v, valid := deliveryWindow(r.Slot)
	if ok && valid && u.Sub(x) == v.Sub(y) {
		d.Shift = new(int(u.Sub(x) / time.Minute))
	}
	r.Changes = d
	return "same_context"
}

func (s *shopping) receipt(p *shoppingPage, row orderSummary, raw *rawReceipt, navigation string) *orderReceipt {
	r := &orderReceipt{orderSummary: row, Source: "order_detail", Captured: p.Captured, Navigation: navigation,
		Bill: s.readBill(row.Shop.Ref, raw.Ledger), Mode: raw.Mode, Payment: "unverified"}
	if raw.Address {
		r.Address = p.Address
	}
	if start, _, ok := deliveryWindow(raw.Slot); raw.Slot == "尽快送达" || ok && !start.Before(*row.Placed) {
		r.Slot = raw.Slot
	}
	// A checkout total, a user report, and a sum on a pending, cancelled
	// or refunded order are not evidence of a completed payment.
	if r.Bill.Coverage == "complete" && !row.Stale {
		switch row.Status {
		case "merchant_accepted", "preparing", "rider_assigned", "awaiting_pickup", "picking_up", "picked_up", "delivering", "arriving", "delivered":
			r.Payment = "paid"
			terms := s.token("terms", r.Shop.Ref, r.Address.Ref, p.mode, serviceDay(p.Captured), r.Slot, raw.Ledger.Fees, raw.Ledger.Card)
			r.Quote = s.token("paid_quote", row.Ref, terms, r.Bill)
			s.recordQuote(quote{Ref: r.Quote, Source: "paid", Shop: row.Shop.Ref, Captured: &r.Captured,
				Context: terms, Slot: r.Slot, Mode: r.Mode, Lines: pricedLines(r.Bill.Lines), Amount: r.Bill.Total})
		}
	}
	r.Comparison = r.compareHandoff(s.handoff)
	return r
}

func (s *shopping) orderDetail(ctx context.Context, a detailArgs) (any, error) {
	if a.Mode != "" && a.Mode != "inspect" && a.Mode != "open" {
		return nil, shoppingError("invalid_mode")
	}
	var raw *rawReceipt
	book, err := s.readOrders(ctx, receiptPart(&raw))
	if err != nil {
		return nil, err
	}
	row, index, ok := book.find(a.Ref)
	if !ok {
		return nil, shoppingError("order_unverified")
	}
	if book.detail && raw != nil {
		return s.receipt(book.page, row, raw, "none"), nil
	}
	if book.detail || a.Mode != "open" {
		return nil, shoppingError("detail_not_visible")
	}
	if row.Entry != "enabled" || row.Status == "unknown" || row.Stale {
		return nil, shoppingError("not_actionable")
	}
	attempt := s.token("detail", book.page.document)
	if attempt == s.detailAttempt {
		return nil, shoppingError("reconcile_required")
	}
	// The full list, identities and destination control are checked again
	// in both action probes. No full order number is injected into code.
	cmd := shoppingCommand{parts: []section{ordersPart(nil), receiptPart(nil)}, selectJS: ordersJS +
		"return orderButton(orderCards[" + strconv.Itoa(index) + "],'.order-detail-btn','查看详情');"}
	attempted, err := s.act(ctx, book.page, cmd)
	if !attempted {
		return nil, err
	}
	s.detailAttempt = attempt
	if err != nil {
		return nil, shoppingError("reconcile_required")
	}
	var r *orderReceipt
	err = readBack(ctx, func() (bool, error) {
		var fields *rawReceipt
		next, e := s.readOrders(ctx, receiptPart(&fields))
		if e != nil {
			return true, e
		}
		if !next.detail {
			return false, nil
		}
		selected, _, found := next.find(a.Ref)
		if !found || fields == nil {
			return true, shoppingError("order_unverified")
		}
		r = s.receipt(next.page, selected, fields, "opened")
		return true, nil
	})
	if err != nil || r == nil {
		if shoppingCode(err) == "order_unverified" {
			return nil, err
		}
		return nil, shoppingError("reconcile_required")
	}
	s.detailAttempt = ""
	return r, nil
}
