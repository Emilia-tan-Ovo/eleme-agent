package main

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type checkoutArgs struct {
	Mode     string `json:"mode,omitempty" jsonschema:"inspect (default) or prepare. Only prepare may navigate"`
	Expected string `json:"expected_cart_version,omitempty" jsonschema:"required to enter from a verified cart"`
}

type checkoutFields struct {
	EntryRisk bool
	Ledger    rawLedger
	Note      string
	NoteKnown bool
	Tableware string
	Slot      string
	Blocked   bool
}

type checkoutView struct {
	nonDelivery      string
	ReadOnly         bool         `json:"read_only,omitempty"`
	DeliveryPrompt   string       `json:"delivery_prompt,omitempty"`
	DeliveryNotice   string       `json:"delivery_notice,omitempty"`
	DeliveryEstimate string       `json:"delivery_estimate,omitempty"`
	TablewareDefault string       `json:"tableware_default,omitempty"`
	Source           string       `json:"source"`
	Captured         time.Time    `json:"captured_at"`
	Navigation       string       `json:"navigation"`
	Version          string       `json:"checkout_version,omitempty"`
	Quote            string       `json:"quote_ref,omitempty"`
	PreviousExpired  bool         `json:"previous_quote_expired,omitempty"`
	Shop             shopView     `json:"shop"`
	Address          addressView  `json:"address"`
	AddressMatch     *bool        `json:"address_match"`
	CartMatch        *bool        `json:"cart_match"`
	Mode             string       `json:"delivery_mode"`
	Slot             string       `json:"delivery_time,omitempty"`
	Tableware        string       `json:"tableware"`
	Note             string       `json:"note"`
	Bill             shoppingBill `json:"bill"`
	Blockers         []string     `json:"blockers"`
	Ready            bool         `json:"ready_for_review"`
}

func ledgerPart(dst *checkoutFields) section {
	return section{ledgerJS + "return readCheckout();", dst}
}

func deliveryWindow(slot string) (time.Time, time.Time, bool) {
	day, interval, ok := strings.Cut(slot, " ")
	if !ok {
		return time.Time{}, time.Time{}, false
	}
	left, right, ok := strings.Cut(interval, "–")
	const layout = "2006-01-02 15:04"
	start, e1 := time.ParseInLocation(layout, day+" "+left, serviceZone)
	end, e2 := time.ParseInLocation(layout, day+" "+right, serviceZone)
	return start, end, ok && e1 == nil && e2 == nil && start.Before(end) && start.Format(layout)+"–"+end.Format("15:04") == slot
}

// Compare only the actual note field, not marketing text or a dish name.
// The note itself must not appear in a quote or the session history.
func (s *shopping) checkNote(p *shoppingPage, f checkoutFields) string {
	if !f.NoteKnown {
		return "unknown"
	}
	prefs, err := s.browser.prefs.Load()
	if err != nil {
		return "unknown"
	}
	shown := strings.Join(strings.Fields(f.Note), " ")
	if s.noteScope == s.noteKey(p) && s.noteIntent != "" {
		if shown == "" {
			return "missing"
		}
		if s.noteIntent == s.token("note", prefs.OrderNote, shown) {
			return "matched"
		}
		return "conflict"
	}
	if prefs.OrderNote == "" {
		if shown == "" {
			return "empty"
		}
		return "present"
	}
	if shown == "" {
		return "missing"
	}
	if shown != prefs.OrderNote {
		return "conflict"
	}
	return "matched"
}

func (r *checkoutView) matchCart(p, base *shoppingPage) {
	if !p.bound {
		r.Blockers = append(r.Blockers, "context_unverified")
	}
	if base == nil || base.Version == "" || !base.bound || !p.bound {
		r.Blockers = append(r.Blockers, "cart_unverified")
		return
	}
	if p.Captured.Before(base.Captured) || p.Captured.Sub(base.Captured) > 15*time.Minute {
		r.Blockers = append(r.Blockers, "cart_expired")
	}
	r.AddressMatch = new(p.Address.Ref == base.Address.Ref)
	if !*r.AddressMatch {
		r.Blockers = append(r.Blockers, "address_changed")
	}
	if p.Shop.Ref != base.Shop.Ref {
		r.Blockers = append(r.Blockers, "shop_changed")
	}
	if base.Channel != p.Channel {
		r.Blockers = append(r.Blockers, "delivery_mode_changed")
	}
	if slices.Contains(r.Bill.Missing, "items_unverified") {
		return
	}
	r.CartMatch = new(sameItems(r.Bill.Lines, base.Cart.Lines))
	if !*r.CartMatch {
		r.Blockers = append(r.Blockers, "items_changed")
	}
}

func (s *shopping) checkBill(p *shoppingPage, f checkoutFields, expected string) *checkoutView {
	s.checkedCheckout = true
	r := &checkoutView{Source: "checkout", Captured: p.Captured, Navigation: "none",
		Shop: p.Shop, Address: p.Address, Mode: p.Channel, Slot: f.Slot, Tableware: f.Tableware, Note: s.checkNote(p, f),
		Bill: s.readBill(p.Shop.Ref, f.Ledger)}
	r.nonDelivery = s.nonDeliveryTerms(f)
	r.matchCart(p, s.lastCart)
	// An explicit mismatch must not silently become editable when the
	// next call omits the cart version. Reconcile it or read the cart.
	if expected != "" {
		s.cartConflict = s.lastCart == nil || s.lastCart.Version != expected
	}
	if s.cartConflict {
		r.Blockers = append(r.Blockers, "cart_changed")
	}
	if p.savedMismatch {
		r.Blockers = append(r.Blockers, "saved_address_unverified")
	}
	r.Blockers = append(r.Blockers, r.Bill.Missing...)
	if start, _, valid := deliveryWindow(f.Slot); p.Channel == "unknown" || !valid && f.Slot != "尽快送达" {
		r.Slot = ""
		r.Blockers = append(r.Blockers, "delivery_unverified")
	} else if valid && !start.After(p.Captured) {
		r.Blockers = append(r.Blockers, "delivery_elapsed")
	}
	if f.Tableware == "required" || f.Tableware == "unknown" {
		r.Blockers = append(r.Blockers, "tableware_"+f.Tableware)
	}
	if r.Note == "missing" || r.Note == "conflict" || r.Note == "unknown" {
		r.Blockers = append(r.Blockers, "note_"+r.Note)
	}
	if f.Blocked {
		r.Blockers = append(r.Blockers, "required_fields")
	}
	if p.Control == "user" {
		r.Blockers = append(r.Blockers, "user_active")
	}
	r.Ready = len(r.Blockers) == 0
	terms := s.token("terms", p.Shop.Ref, p.Address.Ref, p.mode, serviceDay(p.Captured), f.Slot, f.Ledger.Fees, f.Ledger.Card)
	digest := s.token("checkout_state", p.document, terms, f, r.Note, s.cartConflict, p.savedMismatch)
	changed := digest != s.billDigest || p.Captured.Before(s.billSince) || p.Captured.Sub(s.billSince) > 2*time.Minute
	if changed {
		r.PreviousExpired = s.billDigest != ""
		s.billRevision++
		s.billSince = p.Captured
		s.billDigest = digest
	}
	if !p.bound || r.Bill.Coverage != "complete" || s.cartConflict {
		return r
	}
	r.Version = s.token("checkout", s.billRevision, digest)
	r.Quote = s.token("checkout_quote", r.Version)
	s.currentQuote = r.Quote
	s.recordQuote(quote{Source: "checkout", Ref: r.Quote, Shop: p.Shop.Ref, Context: terms, Slot: r.Slot, Mode: r.Mode,
		Captured: &r.Captured, Lines: pricedLines(r.Bill.Lines), Amount: r.Bill.Total, Unverified: append([]string{"payment"}, r.Blockers...)})
	return r
}

// A change of delivery time can legitimately change delivery price and
// the total, not a user's selections or unrelated charges.
func (s *shopping) nonDeliveryTerms(f checkoutFields) string {
	f.Slot = ""
	f.Ledger.Total = nil
	fees := f.Ledger.Fees
	f.Ledger.Fees = nil
	for _, fee := range fees {
		if fee.Type != "配送费" && fee.Type != "实际配送费" {
			f.Ledger.Fees = append(f.Ledger.Fees, fee)
		}
	}
	return s.token("non_delivery", f)
}

func (s *shopping) checkout(ctx context.Context, a checkoutArgs) (any, error) {
	if a.Mode != "" && a.Mode != "inspect" && a.Mode != "prepare" {
		return nil, shoppingError("invalid_mode")
	}
	var f checkoutFields
	parts := []section{ledgerPart(&f)}
	var preview *checkoutPreview
	if a.Mode != "prepare" && a.Expected == "" {
		parts = append(parts, section{previewFieldsJS + checkoutPreviewJS, &preview})
	}
	p, err := s.observe(ctx, parts...)
	if err != nil {
		return nil, err
	}
	if preview != nil && preview.Challenge {
		s.forget()
		return nil, shoppingError("human_confirmation_required")
	}
	if p.Kind == "checkout" {
		if preview != nil && !p.bound && p.Shop.Ref == "" && f.Ledger.Total == nil && len(f.Ledger.Rows) == 0 {
			s.checkedCheckout = true
			return preview.view(p, s.cartConflict), nil
		}
		return s.checkBill(p, f, a.Expected), nil
	}
	if p.Kind == "login" {
		return nil, shoppingError("human_confirmation_required")
	}
	if a.Mode != "prepare" || p.Kind != "restaurant" && p.Kind != "cart" {
		return nil, shoppingError("not_checkout")
	}
	if p.Version == "" || p.Version != a.Expected || len(p.Cart.Lines) == 0 {
		return nil, shoppingError("cart_changed")
	}
	if p.Channel == "unknown" || p.Cart.CheckoutEntry != "enabled" {
		return nil, shoppingError("entry_unverified")
	}
	if s.enteredCart == p.Version {
		return nil, shoppingError("reconcile_required")
	}
	if f.EntryRisk {
		return nil, shoppingError("human_confirmation_required")
	}
	clicked, err := s.act(ctx, p, shoppingCommand{parts: parts, selectJS: `if(entry.length!==1||elemeSquash(text(entry[0]))!=='去结算')return null;
 const el=entry[0];
 if(/购卡|买卡|续费|会员|买券|开通|充值|自动扣款/.test(elemeSquash(elemeAttr(el,'title')+elemeAttr(el,'aria-label')+text(footer))))return null;
 return el;`})
	if !clicked {
		return nil, err
	}
	s.enteredCart = p.Version
	if err != nil {
		return nil, shoppingError("reconcile_required")
	}
	var checkout *checkoutView
	err = readBack(ctx, func() (bool, error) {
		var after checkoutFields
		current, e := s.observe(ctx, ledgerPart(&after))
		if e != nil {
			return true, e
		}
		if current.Kind == "checkout" {
			checkout = s.checkBill(current, after, a.Expected)
			checkout.Navigation = "entered"
			return true, nil
		}
		return current.Kind != p.Kind, nil
	})
	if err != nil || checkout == nil {
		return nil, shoppingError("reconcile_required")
	}
	return checkout, nil
}

func registerCheckout(server *mcp.Server, s *shopping) {
	addShoppingTool(server, s, "checkout", "Inspect the current bill in integer fen. In a read_only H5 preview total_fen is the displayed amount due, never proof of payment or a verified quote. Only prepare + expected_cart_version may enter once from a verified cart. Never submits, pays, or accepts extras.", s.checkout)
}
