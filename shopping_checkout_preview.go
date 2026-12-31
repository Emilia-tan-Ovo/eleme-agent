package main

import _ "embed"

//go:embed shopping/checkout_preview.js
var checkoutPreviewJS string

// A missing SKU must not hide a visible bill, and arithmetic must never
// create a quote. This type is only read during inspect, not by checkBill,
// handover, pricing, or a command's before/after probes.
type checkoutPreview struct {
	Challenge, Partial                    bool
	Name, Mode, Prompt, Notice, Tableware string
	Estimate, TablewareDefault            string
	Bill                                  shoppingBill
}

func (v *checkoutPreview) view(p *shoppingPage, conflict bool) *checkoutView {
	b := v.Bill
	b.Basis, b.Coverage, b.Card = "visible_lines", "partial", "unknown"
	b.Missing = []string{"identity_unverified", "extras_unverified"}
	count, goods := 0, 0
	for _, row := range b.Lines {
		if row.Name == "" || row.Quantity == nil || *row.Quantity != 1 || row.UnitFen == nil {
			v.Partial = true
			break
		}
		count++
		goods += *row.UnitFen
	}
	if !v.Partial && count > 0 {
		b.Count, b.Goods = &count, &goods
	} else {
		b.Missing = append(b.Missing, "items_unverified")
	}
	if b.Total == nil {
		b.Missing = append(b.Missing, "total_unverified")
	}
	if b.Packaging == nil || b.Delivery == nil || b.Store == nil || b.Voucher == nil {
		b.Missing = append(b.Missing, "fees_unverified")
	} else if b.Goods != nil {
		// Reconcile only the named rows. Do not infer an extra charge from
		// the difference or treat the price of an advertised option as a fee.
		net := goods - *b.Store - *b.Voucher
		if net < 0 {
			b.Missing = append(b.Missing, "goods_mismatch")
		} else {
			b.Calculated = new(net + *b.Packaging + *b.Delivery)
			if b.Total != nil {
				b.Difference = new(*b.Total - *b.Calculated)
				if *b.Difference != 0 {
					b.Missing = append(b.Missing, "unbalanced")
				}
			}
		}
	}
	r := &checkoutView{ReadOnly: true, Source: "checkout", Navigation: "none", Captured: p.Captured,
		Shop: shopView{Name: v.Name}, Mode: v.Mode, DeliveryPrompt: v.Prompt, DeliveryNotice: v.Notice,
		DeliveryEstimate: v.Estimate, TablewareDefault: v.TablewareDefault,
		Tableware: v.Tableware, Note: "unknown", Bill: b,
		Blockers: []string{"context_unverified", "cart_unverified", "delivery_unverified", "note_unknown"}}
	if conflict {
		r.Blockers = append(r.Blockers, "cart_changed")
	}
	if p.savedMismatch {
		r.Blockers = append(r.Blockers, "saved_address_unverified")
	}
	if p.Control == "user" {
		r.Blockers = append(r.Blockers, "user_active")
	}
	if r.Tableware == "unknown" {
		r.Blockers = append(r.Blockers, "tableware_unknown")
	}
	r.Blockers = append(r.Blockers, b.Missing...)
	return r
}
