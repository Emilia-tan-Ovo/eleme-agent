package main

import (
	_ "embed"
	"maps"
)

//go:embed shopping/ledger.js
var ledgerJS string

type rawFee struct {
	Type     string
	OfferKey string
	Value    *int
	Negative bool
}

type rawLedger struct {
	Count        *int
	Rows         []cartLine
	Keys         []string
	ItemsPartial bool
	Fees         []rawFee
	Expanded     bool
	Total        *int
	Card         string
}

// Always return the displayed total separately. Unknown fields stay null.
// A difference is displayed minus calculated, not a guessed fee.
type shoppingBill struct {
	Lines      []cartLine `json:"lines"`
	Count      *int       `json:"count"`
	Goods      *int       `json:"goods_fen"`
	Net        *int       `json:"net_goods_fen"`
	Basis      string     `json:"basis"`
	Packaging  *int       `json:"packaging_fen"`
	Delivery   *int       `json:"delivery_fen"`
	Store      *int       `json:"store_discount_fen"`
	Voucher    *int       `json:"voucher_fen"`
	Extras     *int       `json:"extras_fen"`
	Card       string     `json:"card"`
	Calculated *int       `json:"calculated_fen"`
	Total      *int       `json:"total_fen"`
	Difference *int       `json:"difference_fen"`
	Coverage   string     `json:"coverage"`
	Missing    []string   `json:"missing,omitempty"`
}

func (s *shopping) readBill(shop string, raw rawLedger) shoppingBill {
	bill := shoppingBill{Lines: raw.Rows, Count: raw.Count, Total: raw.Total, Coverage: "partial", Card: raw.Card, Basis: "unknown"}
	count, subtotal := 0, 0
	seen := map[string]bool{}
	valid := shop != "" && !raw.ItemsPartial && len(raw.Rows) > 0 && len(raw.Keys) == len(raw.Rows)
	for i := range bill.Lines {
		line := &bill.Lines[i]
		if i >= len(raw.Keys) || raw.Keys[i] == "" || seen[raw.Keys[i]] || line.Name == "" || line.Quantity == nil || *line.Quantity <= 0 || line.UnitFen == nil {
			valid = false
			continue
		}
		seen[raw.Keys[i]] = true
		if shop != "" {
			line.Ref = s.token("item", shop, raw.Keys[i], line.Name, line.Spec)
		}
		count += *line.Quantity
		subtotal += (*line.Quantity) * (*line.UnitFen)
	}
	if !valid || raw.Count == nil || count != *raw.Count {
		bill.Missing = append(bill.Missing, "items_unverified")
	}
	if !bill.fees(raw) {
		bill.Missing = append(bill.Missing, "fees_unverified")
	}
	if bill.Total == nil {
		bill.Missing = append(bill.Missing, "total_unverified")
	}
	if len(bill.Missing) > 0 {
		return bill
	}
	// Net goods already include store discounts and vouchers. If both
	// representations exist they must agree, not be subtracted twice.
	net := 0
	if bill.Net != nil {
		net = *bill.Net
		bill.Basis = "net"
	}
	if bill.Goods != nil {
		net = *bill.Goods - *bill.Store - *bill.Voucher
		bill.Basis = "gross"
	}
	gross := net + *bill.Store + *bill.Voucher
	if net < 0 || bill.Net != nil && *bill.Net != net || subtotal != gross && (bill.Net == nil || subtotal != net) {
		bill.Missing = append(bill.Missing, "goods_mismatch")
		return bill
	}
	bill.Calculated = new(net + *bill.Packaging + *bill.Delivery + *bill.Extras)
	bill.Difference = new(*bill.Total - *bill.Calculated)
	if *bill.Difference != 0 {
		bill.Missing = append(bill.Missing, "unbalanced")
		return bill
	}
	bill.Coverage = "complete"
	return bill
}

func (b *shoppingBill) fees(raw rawLedger) bool {
	if !raw.Expanded || raw.Card == "unknown" {
		return false
	}
	for _, row := range raw.Fees {
		var field **int
		discount := false
		switch row.Type {
		case "商品小计", "商品原价合计":
			field = &b.Goods
		case "商品到手合计", "商品优惠后合计":
			field = &b.Net
		case "打包费", "包装费":
			field = &b.Packaging
		case "配送费", "实际配送费":
			field = &b.Delivery
		case "店铺满减", "店减":
			field = &b.Store
			discount = true
		case "红包", "平台红包":
			field = &b.Voucher
			discount = true
		case "购卡费用", "购卡费":
			field = &b.Extras
		default:
			return false
		}
		if *field != nil || row.Value == nil || *row.Value != 0 && discount != row.Negative {
			return false
		}
		*field = row.Value
	}
	// Absence only rules out a card charge in an expanded fee breakdown
	// with no selected card. A promotional banner is not a charge.
	if b.Extras == nil {
		if raw.Card == "selected" {
			return false
		}
		b.Extras = new(0)
	} else {
		if raw.Card == "advertised" {
			return false
		}
		b.Card = "charged"
	}
	return (b.Goods != nil || b.Net != nil) && b.Packaging != nil && b.Delivery != nil && b.Store != nil && b.Voucher != nil
}

func pricedLines(lines []cartLine) []pricedLine {
	var out []pricedLine
	for _, l := range lines {
		if l.Quantity == nil || l.UnitFen == nil || l.Ref == "" {
			return nil
		}
		out = append(out, pricedLine{l.Ref, *l.Quantity, *l.UnitFen})
	}
	return out
}

func sameItems(a, b []cartLine) bool {
	x, y := pricedLines(a), pricedLines(b)
	return len(x) > 0 && len(y) > 0 && maps.Equal(quantities(x), quantities(y))
}
