package main

import (
	"context"
	_ "embed"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

//go:embed shopping/offers.js
var offersJS string

type offer struct {
	Ref       string `json:"offer_ref"`
	Mode      string `json:"mode"`
	Source    string `json:"source"`
	Gap       *int   `json:"gap_fen"`
	Threshold *int   `json:"threshold_fen"`
	Discount  *int   `json:"discount_fen"`
	Selected  *bool  `json:"selected"`
	Exclusion string `json:"exclusion,omitempty"`
	Expiry    string `json:"expiry,omitempty"`
}

type offerPanelView struct {
	Partial bool
	Rules   []offer
}

type offerPage struct {
	*shoppingPage
	QuoteRef string   `json:"quote_ref,omitempty"`
	Offers   []offer  `json:"offers"`
	Coverage string   `json:"coverage"`
	Missing  []string `json:"missing,omitempty"`
}

// Keep pricing evidence together. Only client-visible, session-local
// references are retained; estimates never replace later checkout readings.
type priceBasis struct {
	Captured time.Time
	Version  string
	Shop     shopView
	Address  string
	Mode     string
	Cart     cartView
	Offers   []offer
	Items    []menuItem
	QuoteRef string
}

func (s *shopping) offers(ctx context.Context, withAddons bool) (offerPage, catalog, error) {
	var panel offerPanelView
	var list catalog
	parts := []section{{offersJS, &panel}}
	if withAddons {
		parts = append(parts, section{menuJS + "return readMenu(addons);", &list})
	}
	page, err := s.observe(ctx, parts...)
	if err != nil {
		return offerPage{}, list, err
	}
	if page.Kind == "login" {
		return offerPage{}, list, shoppingError("human_confirmation_required")
	}
	if page.Kind != "restaurant" && page.Kind != "cart" {
		return offerPage{}, list, shoppingError("not_cart_page")
	}
	out := offerPage{shoppingPage: page, Coverage: "partial", Offers: []offer{}}
	for _, h := range page.Cart.Hints {
		out.Offers = append(out.Offers, offer{Source: "footer", Mode: h.Mode, Gap: new(h.Gap), Discount: new(h.Discount)})
	}
	out.Offers = append(out.Offers, panel.Rules...)
	if panel.Partial {
		out.Missing = append(out.Missing, "rules_incomplete")
	}
	if page.Version == "" {
		out.Missing = append(out.Missing, "cart_unverified")
	}
	if page.Cart.Estimated == nil {
		out.Missing = append(out.Missing, "estimate")
	}
	for i := range out.Offers {
		o := &out.Offers[i]
		if page.Version != "" {
			o.Ref = s.token("offer_rule", page.Version, i, o)
		}
	}
	// The page may omit eligible subtotals, stacking rules or time limits.
	// Missing conditions are not inferred from a matching sticker price.
	out.Missing = append(out.Missing, "eligibility_or_expiry_unverified")
	if !page.bound {
		return out, catalog{}, nil
	}
	s.identifyDishes(page.Shop.Ref, &list)
	list.OfferStamp = s.token("addon_context", page.Version, page.Cart, out.Offers, out.Missing)
	if page.Version != "" {
		b := priceBasis{Captured: page.Captured, Version: page.Version, Shop: page.Shop, Address: page.Address.Ref, Mode: page.Channel, Cart: page.Cart, Offers: out.Offers}
		for _, d := range list.Items {
			item := d.menuItem
			item.Groups = nil
			sku := s.token("sku", page.Shop.Ref, d.Key)
			for _, row := range page.Cart.Lines {
				if sku == row.sku && item.Ref != row.Ref {
					item.Incomplete = true // do not evade a limit via a different spec label
				}
			}
			b.Items = append(b.Items, item)
		}
		if page.Cart.Estimated != nil {
			b.QuoteRef = s.token("estimated", page.Snapshot, page.Version)
			out.QuoteRef = b.QuoteRef
			s.recordQuote(s.estimate(b))
		}
		s.bases[page.Snapshot] = b
	}
	return out, list, nil
}

func registerOffers(server *mcp.Server, s *shopping) {
	addShoppingTool(server, s, "promotions", "Read visible offer evidence for the current cart. Keep pickup, delivery, storefront labels and already selected vouchers distinct. Never claim or combine offers.", func(ctx context.Context, _ emptyArgs) (any, error) {
		out, _, err := s.offers(ctx, false)
		return out, err
	})
	addShoppingTool(server, s, "addons", "Read an already open add-on list by category, query or cursor. No automatic loading, one-click suggestions or cart changes.", func(ctx context.Context, q menuArgs) (any, error) {
		out, list, err := s.offers(ctx, true)
		if err != nil {
			return nil, err
		}
		r, err := s.paginate(out.shoppingPage, list, q, "addons")
		if err != nil {
			return nil, err
		}
		for _, item := range r.Items {
			s.disclose(out.shoppingPage, list.find(item.Ref))
		}
		return struct {
			menuPage
			Offers        []offer  `json:"offers"`
			Quote         string   `json:"quote_ref,omitempty"`
			OfferCoverage string   `json:"offer_coverage"`
			OfferMissing  []string `json:"offer_missing"`
		}{r, out.Offers, out.QuoteRef, out.Coverage, out.Missing}, nil
	})
}
