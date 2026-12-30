package main

import (
	"context"
	"maps"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type priceChangeInput struct {
	Ref   string `json:"item_ref"`
	Delta int    `json:"delta" jsonschema:"signed unit count, not money or final quantity"`
}

type pricingPlan struct {
	Changes   []priceChangeInput `json:"changes"`
	Rules     []string           `json:"offer_refs,omitempty"`
	Packaging *int               `json:"packaging_delta_fen,omitempty"`
	Fixed     bool               `json:"other_unchanged,omitempty" jsonschema:"explicitly assume unchanged delivery, eligibility, existing discounts, validity and other fees"`
}

type groupCap struct {
	Refs    []string `json:"item_refs"`
	Maximum int      `json:"max_quantity"`
}

type pricingConstraints struct {
	Budget  *int       `json:"budget_fen,omitempty"`
	Groups  []groupCap `json:"groups,omitempty"`
	Maximum int        `json:"max_candidates,omitempty"`
	Offset  int        `json:"offset,omitempty"`
}

type simulateArgs struct {
	Snapshot    string             `json:"snapshot" jsonschema:"pricing snapshot returned by eleme_addons or eleme_promotions"`
	Candidates  []pricingPlan      `json:"candidates"`
	Constraints pricingConstraints `json:"constraints,omitempty"`
}

// A supplied product is not a platform quote. No names, addresses, order
// numbers, or network access are needed to compare offline alternatives.
type providedPrice struct {
	Shop string `json:"shop_key"`
	Item string `json:"item_key"`
	Unit int    `json:"unit_fen"`
	Fees *int   `json:"fees_fen,omitempty"`
}

type compareArgs struct {
	Refs     []string        `json:"quote_refs,omitempty"`
	Provided []providedPrice `json:"provided,omitempty"`
	Budget   *int            `json:"budget_fen,omitempty"`
	Maximum  int             `json:"max_candidates,omitempty"`
	Offset   int             `json:"offset,omitempty"`
}

type pricedLine struct {
	Item     string `json:"item_ref"`
	Quantity int    `json:"quantity"`
	Unit     int    `json:"unit_fen"`
}

type quoteComparison struct {
	SameTerms  *bool `json:"same_context"`
	SameItems  bool  `json:"same_lines"`
	Difference *int  `json:"amount_delta_fen"`
}

type quote struct {
	VersusFirst  *quoteComparison `json:"versus_first,omitempty"`
	Ref          string           `json:"quote_ref,omitempty"`
	Source       string           `json:"source"`
	Basis        string           `json:"baseline,omitempty"`
	Shop         string           `json:"shop_ref"`
	Slot         string           `json:"delivery_time,omitempty"`
	Mode         string           `json:"delivery_mode,omitempty"`
	Captured     *time.Time       `json:"captured_at,omitempty"`
	Lines        []pricedLine     `json:"lines"`
	Amount       *int             `json:"amount_fen"`
	GoodsDelta   int              `json:"goods_delta_fen,omitempty"`
	Packaging    *int             `json:"packaging_delta_fen,omitempty"`
	Discount     int              `json:"extra_discount_fen,omitempty"`
	Gap          *int             `json:"gap_fen,omitempty"`
	Delta        *int             `json:"delta_fen,omitempty"`
	VersusBudget *int             `json:"budget_delta_fen,omitempty"`
	Reason       string           `json:"reason,omitempty"`
	Unverified   []string         `json:"unverified"`
	Conditions   []string         `json:"assumptions,omitempty"`
	Context      string           `json:"context_ref,omitempty"`
}

type priceReport struct {
	Scope      string  `json:"scope"`
	Examined   int     `json:"examined"`
	Shops      int     `json:"shops"`
	Exhaustive bool    `json:"exhaustive"`
	Next       *int    `json:"next_offset,omitempty"`
	Results    []quote `json:"results"`
}

func (r priceReport) page(offset int) (priceReport, error) {
	if offset < 0 || offset >= len(r.Results) {
		return priceReport{}, shoppingError("invalid_offset")
	}
	end := min(len(r.Results), offset+30)
	if end < len(r.Results) {
		r.Next = &end
	}
	r.Results = r.Results[offset:end]
	return r, nil
}

func (q *quote) budget(b *int) {
	if b != nil && q.Amount != nil {
		q.VersusBudget = new(*q.Amount - *b)
	}
}

func (s *shopping) estimate(b priceBasis) quote {
	q := quote{Ref: b.QuoteRef, Source: "estimated", Shop: b.Shop.Ref, Mode: b.Mode, Amount: b.Cart.Estimated, Captured: &b.Captured,
		Context:    s.token("terms", b.Shop.Ref, b.Address, b.Mode, b.Version, b.Offers, serviceDay(b.Captured)),
		Unverified: []string{"checkout", "offer_validity", "final_fees"}}
	for _, l := range b.Cart.Lines {
		q.Lines = append(q.Lines, pricedLine{l.Ref, *l.Quantity, *l.UnitFen})
	}
	return q
}

func (q quote) unavailable(code string) quote {
	q.Amount = nil
	q.Ref = ""
	if code != "fees_or_terms_unverified" && code != "missing_estimate" {
		q.GoodsDelta = 0
		q.Discount = 0
		q.Lines = nil
	}
	q.Reason = code
	q.Unverified = append(slices.Clone(q.Unverified), code)
	return q
}

func (s *shopping) simulateOne(b priceBasis, plan pricingPlan, limits []groupCap) quote {
	q := s.estimate(b)
	q.Source = "simulated"
	q.Basis = b.QuoteRef
	q.Ref = ""
	q.Amount = nil
	q.Packaging = plan.Packaging
	if len(plan.Changes) == 0 || len(plan.Changes) > 32 {
		return q.unavailable("invalid_changes")
	}
	if len(plan.Rules) > 1 {
		return q.unavailable("stacking_unverified")
	}
	items := map[string]menuItem{}
	for _, i := range b.Items {
		if i.Ref != "" {
			items[i.Ref] = i
		}
	}
	lines := map[string]pricedLine{}
	for _, l := range q.Lines {
		lines[l.Item] = l
	}
	seen := map[string]bool{}
	for _, change := range plan.Changes {
		ref, n := change.Ref, change.Delta
		if n == 0 || n > 20 || n < -20 || ref == "" || seen[ref] {
			return q.unavailable("invalid_changes")
		}
		seen[ref] = true
		old := lines[ref]
		if old.Quantity+n < 0 {
			return q.unavailable("negative_quantity")
		}
		if n > 0 {
			item, ok := items[ref]
			if !ok || item.Incomplete || item.Availability != "available" || item.Unit == nil || item.GroupCount != 0 {
				return q.unavailable("unverified_item")
			}
			if item.Limit != nil && old.Quantity+n > *item.Limit {
				return q.unavailable("limit_exceeded")
			}
			if old.Quantity > 0 && old.Unit != *item.Unit {
				return q.unavailable("price_changed")
			}
			if item.Exclusion != "" {
				return q.unavailable("exclusion")
			}
			if len(plan.Rules) > 0 && (item.Eligible == nil || !*item.Eligible) {
				return q.unavailable("eligibility_unverified")
			}
			old.Item, old.Unit = ref, *item.Unit
		} else if len(plan.Rules) > 0 {
			return q.unavailable("discount_loss_unknown")
		}
		old.Quantity += n
		q.GoodsDelta += n * old.Unit
		lines[ref] = old
	}
	q.Lines = nil
	for _, line := range lines {
		if line.Quantity > 0 {
			q.Lines = append(q.Lines, line)
		}
	}
	slices.SortFunc(q.Lines, func(a, b pricedLine) int { return strings.Compare(a.Item, b.Item) })
	if len(q.Lines) == 0 {
		return q.unavailable("empty_plan")
	}
	for _, limit := range limits {
		count := 0
		for _, ref := range limit.Refs {
			count += lines[ref].Quantity
		}
		if count > limit.Maximum {
			return q.unavailable("group_limit")
		}
	}
	return s.applyPlan(b, plan, q)
}

func (s *shopping) applyPlan(b priceBasis, plan pricingPlan, q quote) quote {
	if b.Cart.Estimated == nil {
		return q.unavailable("missing_estimate")
	}
	if plan.Packaging == nil || *plan.Packaging > 100000 || *plan.Packaging < -100000 || !plan.Fixed {
		return q.unavailable("fees_or_terms_unverified")
	}
	q.Conditions = []string{"unchanged_delivery_and_other_fees", "unchanged_existing_discounts", "unchanged_eligibility_and_validity"}
	if len(plan.Rules) == 1 {
		var selected *offer
		for i := range b.Offers {
			if b.Offers[i].Ref == plan.Rules[0] && plan.Rules[0] != "" {
				selected = &b.Offers[i]
				break
			}
		}
		if selected != nil && selected.Exclusion != "" {
			return q.unavailable("exclusive_offer")
		}
		if selected == nil || selected.Source != "footer" || selected.Mode == "unknown" || selected.Mode != b.Mode || selected.Gap == nil || selected.Discount == nil || *selected.Gap <= 0 {
			return q.unavailable("unverified_rule")
		}
		q.Gap = new(max(0, *selected.Gap-q.GoodsDelta))
		if *q.Gap == 0 {
			q.Discount = *selected.Discount
		}
		q.Conditions = append(q.Conditions, "only_one_additional_footer_discount")
	}
	delta := q.GoodsDelta + *plan.Packaging - q.Discount
	total := *b.Cart.Estimated + delta
	if total < 0 {
		return q.unavailable("negative_total")
	}
	q.Amount = &total
	q.Context = s.token("terms", q.Context, plan.Rules, plan.Packaging, plan.Fixed)
	q.Delta = &delta
	q.Ref = s.token("simulation", b.Version, q)
	return q
}

var serviceZone = time.FixedZone("Asia/Shanghai", 8*60*60)

func serviceDay(t time.Time) string { return t.In(serviceZone).Format("2006-01-02") }

func priceLimit(n, limit int, budget *int) (int, error) {
	if n <= 0 || n > 600 || limit < 0 || limit > 600 || (budget != nil && (*budget < 0 || *budget > 100000000)) {
		return 0, shoppingError("invalid_constraints")
	}
	if limit == 0 {
		return n, nil
	}
	return min(limit, n), nil
}

func (s *shopping) recordQuote(q quote) {
	if q.Ref == "" {
		return
	}
	if s.quotes == nil {
		s.quotes = map[string]quote{}
	}
	if _, exists := s.quotes[q.Ref]; exists {
		i := slices.Index(s.order, q.Ref)
		s.order = slices.Delete(s.order, i, i+1)
	}
	s.order = append(s.order, q.Ref)
	if len(s.order) > 640 {
		delete(s.quotes, s.order[0])
		s.order = s.order[1:]
	}
	s.quotes[q.Ref] = q
}

func (s *shopping) simulate(_ context.Context, in simulateArgs) (any, error) {
	b, ok := s.bases[in.Snapshot]
	now := s.now()
	if !ok || now.Before(b.Captured) || now.Sub(b.Captured) > 15*time.Minute || serviceDay(now) != serviceDay(b.Captured) {
		return nil, shoppingError("missing_snapshot")
	}
	n, err := priceLimit(len(in.Candidates), in.Constraints.Maximum, in.Constraints.Budget)
	if err != nil {
		return nil, err
	}
	if in.Constraints.Offset < 0 || in.Constraints.Offset >= n {
		return nil, shoppingError("invalid_offset")
	}
	if len(in.Constraints.Groups) > 16 {
		return nil, shoppingError("invalid_constraints")
	}
	for _, g := range in.Constraints.Groups {
		if len(g.Refs) == 0 || len(g.Refs) > 100 || g.Maximum < 0 {
			return nil, shoppingError("invalid_constraints")
		}
		seen := map[string]bool{}
		for _, ref := range g.Refs {
			if ref == "" || seen[ref] || b.Cart.line(ref) == nil && !slices.ContainsFunc(b.Items, func(i menuItem) bool { return i.Ref == ref }) {
				return nil, shoppingError("invalid_constraints")
			}
			seen[ref] = true
		}
	}
	out := priceReport{Scope: "supplied_candidates", Shops: 1, Examined: n, Exhaustive: len(in.Candidates) == n}
	// Refresh the baseline as well as each reissued quote. Capacity is
	// greater than one complete batch, including its baseline.
	s.recordQuote(s.estimate(b))
	for _, plan := range in.Candidates[:n] {
		q := s.simulateOne(b, plan, in.Constraints.Groups)
		s.recordQuote(q)
		q.budget(in.Constraints.Budget)
		out.Results = append(out.Results, q)
	}
	return out.page(in.Constraints.Offset)
}

var localKey = regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9_-]{0,19}$`)

func quantities(lines []pricedLine) map[string]int {
	out := make(map[string]int, len(lines))
	for _, l := range lines {
		out[l.Item] += l.Quantity
	}
	return out
}

func (s *shopping) compare(_ context.Context, in compareArgs) (any, error) {
	count := len(in.Refs) + len(in.Provided)
	n, err := priceLimit(count, in.Maximum, in.Budget)
	if err != nil {
		return nil, err
	}
	shops := map[string]bool{}
	out := priceReport{Scope: "supplied_candidates", Examined: n, Exhaustive: n == count}
	for i := range n {
		var q quote
		if i < len(in.Refs) {
			var ok bool
			q, ok = s.quotes[in.Refs[i]]
			if !ok {
				return nil, shoppingError("quote_unavailable")
			}
			now := s.now()
			stale := q.Source == "checkout" && (s.currentQuote != q.Ref || now.Sub(s.billSince) > 2*time.Minute)
			if stale || q.Captured != nil && (now.Before(*q.Captured) || now.Sub(*q.Captured) > 15*time.Minute || serviceDay(now) != serviceDay(*q.Captured)) {
				q.Unverified = append(slices.Clone(q.Unverified), "historical_snapshot")
			}
		} else {
			v := in.Provided[i-len(in.Refs)]
			if containsPhone(v.Shop) || containsPhone(v.Item) || !localKey.MatchString(v.Shop) || !localKey.MatchString(v.Item) || v.Unit < 0 || v.Unit > 100000000 ||
				v.Fees != nil && (*v.Fees < 0 || *v.Fees > 100000000) {
				return nil, shoppingError("invalid_provided_price")
			}
			q = quote{Source: "provided", Shop: v.Shop, Lines: []pricedLine{{v.Item, 1, v.Unit}}, Unverified: []string{"user_supplied", "checkout"}}
			if v.Fees == nil {
				q.Reason = "missing_fees"
				q.Unverified = append(q.Unverified, q.Reason)
			} else {
				q.Amount = new(v.Unit + *v.Fees)
			}
		}
		if i > 0 {
			first := out.Results[0]
			diff := &quoteComparison{SameItems: q.Shop == first.Shop && maps.Equal(quantities(q.Lines), quantities(first.Lines))}
			if q.Context != "" && first.Context != "" {
				diff.SameTerms = new(q.Context == first.Context)
			}
			if q.Amount != nil && first.Amount != nil {
				diff.Difference = new(*q.Amount - *first.Amount)
			}
			q.VersusFirst = diff
		}
		shops[q.Shop] = true
		q.budget(in.Budget)
		out.Results = append(out.Results, q)
	}
	out.Shops = len(shops)
	return out.page(in.Offset)
}

func registerPricing(server *mcp.Server, s *shopping) {
	addShoppingTool(server, s, "simulate", "Offline conditional estimates for supplied changes and at most one explicitly additional footer discount. Amounts and fees in integer fen. Never modifies the browser; missing terms produce null, not a quote.", s.simulate)
	addShoppingTool(server, s, "compare", "Compare recent local quote_refs or provided single-dish prices. No browsing or ranking; exhaustive means only the supplied candidates. Check sources, assumptions and differences in the lines or context.", s.compare)
}
