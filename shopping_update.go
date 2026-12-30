package main

import (
	"context"
	"encoding/hex"
	"reflect"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type quantityTarget struct {
	Ref      string `json:"item_ref"`
	Quantity int    `json:"quantity" jsonschema:"absolute target quantity (0 to 20), not a delta"`
	Remove   bool   `json:"remove,omitempty" jsonschema:"true only for explicit removal of this single line"`
}

type updateArgs struct {
	Version string           `json:"cart_version"`
	Targets []quantityTarget `json:"targets"`
}

type quantityResult struct {
	Ref      string `json:"item_ref"`
	Status   string `json:"status"`
	Before   *int   `json:"before,omitempty"`
	Verified *int   `json:"last_verified,omitempty"`
}

type updateResult struct {
	*shoppingPage
	Results []quantityResult `json:"results"`
	Reason  string           `json:"reason,omitempty"`
	Delta   *int             `json:"estimate_delta_fen"`
}

func registerCartUpdate(server *mcp.Server, s *shopping) {
	addShoppingTool(server, s, "cart_update", "Set absolute quantities for disclosed, fully specified menu items. Read back after each step. On conflict or unknown outcome stop and inspect, never replay or clear the cart.", s.updateCart)
}

func (c cartView) line(ref string) *cartLine {
	for i := range c.Lines {
		if c.Lines[i].Ref == ref {
			return &c.Lines[i]
		}
	}
	return nil
}

func (c cartView) quantity(ref string) int {
	if l := c.line(ref); l != nil && l.Quantity != nil {
		return *l.Quantity
	}
	return 0
}

func (s *shopping) checkDish(p *shoppingPage, d *rawDish, t quantityTarget) string {
	if d == nil || d.Ref == "" {
		return "item_missing"
	}
	for _, row := range p.Cart.Lines {
		if row.sku == s.token("sku", p.Shop.Ref, d.Key) && row.Ref != d.Ref {
			return "spec_conflict"
		}
	}
	if d.Availability != "available" || d.Unit == nil || d.Incomplete {
		return "not_available"
	}
	if s.disclosed[d.Ref] != s.token("offer", p.Address.Ref, p.mode, d) {
		return "item_changed"
	}
	if d.Limit != nil && t.Quantity > *d.Limit {
		return "over_limit"
	}
	if l := p.Cart.line(t.Ref); l != nil && *l.UnitFen != *d.Unit {
		return "price_changed"
	}
	if !concreteSKU(d) {
		return "specification_required"
	}
	if t.Quantity == 0 {
		if !t.Remove {
			return "remove_not_confirmed"
		}
		if p.Cart.Count == nil || (*p.Cart.Count > 0 && *p.Cart.Count <= p.Cart.quantity(t.Ref)) {
			return "would_clear_cart"
		}
	}
	return ""
}

// Do not open an options dialog or choose for the user. A grouped SKU can
// only be acted on if its displayed specification confirms every choice.
func concreteSKU(d *rawDish) bool {
	for _, g := range d.Groups {
		if g.Required == nil || len(g.Options) == 0 {
			return false
		}
		var selected []string
		for _, o := range g.Options {
			if o.Selected == nil {
				return false
			}
			if *o.Selected {
				if o.Availability != "available" || o.Name == "" || o.UnknownFee || o.Extra != nil && *o.Extra != 0 {
					return false
				}
				selected = append(selected, o.Name)
			}
		}
		if (*g.Required && len(selected) != 1) || len(selected) > 1 {
			return false
		}
		if len(selected) == 1 && d.Spec != selected[0] {
			return false
		}
	}
	return true
}

func quantityButton(key string, add bool) shoppingCommand {
	selector := menuJS + "const key=" + literal(key) + ";\n"
	if add {
		selector += `const rows=[...menuRows(menu),...menuRows(addons)].filter(n=>identity(n,'data-sku-id')===key);
 if(rows.length!==1 || busy(menu) || busy(addons))return null;
 const controls=quantityButtons(rows[0],true);`
	} else {
		selector += `const rows=all(drawer,cartRowSelector).filter(n=>identity(n,'data-sku-id')===key);
 if(rows.length!==1 || busy(drawer))return null;
 const controls=quantityButtons(rows[0],false);`
	}
	selector += `return controls.length===1 ? controls[0] : null;`
	return shoppingCommand{parts: []section{menuSection(nil)}, selectJS: selector}
}

func sameCartContext(a, b *shoppingPage) bool {
	return a != nil && b != nil && a.bound && b.bound && a.Shop.Ref == b.Shop.Ref && a.Address.Ref == b.Address.Ref && a.mode == b.mode
}

func changedOnly(before, after *shoppingPage, d *rawDish, want int) bool {
	if !sameCartContext(before, after) || after.Version == "" || after.Cart.quantity(d.Ref) != want {
		return false
	}
	for _, row := range before.Cart.Lines {
		if row.Ref != d.Ref && !reflect.DeepEqual(&row, after.Cart.line(row.Ref)) {
			return false
		}
	}
	for _, row := range after.Cart.Lines {
		if row.Ref != d.Ref && before.Cart.line(row.Ref) == nil {
			return false
		}
		if row.Ref == d.Ref && *row.UnitFen != *d.Unit {
			return false
		}
	}
	return true
}

func (s *shopping) updateCart(ctx context.Context, args updateArgs) (any, error) {
	if len(args.Targets) == 0 || len(args.Targets) > 10 || args.Version == "" {
		return nil, shoppingError("invalid_targets")
	}
	out := &updateResult{}
	seen := map[string]bool{}
	for _, t := range args.Targets {
		id, decodeErr := hex.DecodeString(strings.TrimPrefix(t.Ref, "item_"))
		if t.Quantity < 0 || t.Quantity > 20 || decodeErr != nil || len(id) != 12 || !strings.HasPrefix(t.Ref, "item_") || seen[t.Ref] || (t.Remove && t.Quantity != 0) {
			return nil, shoppingError("invalid_targets")
		}
		seen[t.Ref] = true
		out.Results = append(out.Results, quantityResult{Ref: t.Ref, Status: "not_attempted"})
	}
	p, c, err := s.menuContext(ctx)
	out.shoppingPage = p
	if err != nil {
		out.Reason = shoppingCode(err)
		return out, nil
	}
	if p.Version != args.Version {
		out.Reason = "cart_changed"
		return out, nil
	}
	baseline := p
	remaining := 20
	for i, t := range args.Targets {
		r := &out.Results[i]
		before := p.Cart.quantity(t.Ref)
		r.Before = &before
		for {
			d := c.find(t.Ref)
			if reason := s.checkDish(p, d, t); reason != "" {
				out.Reason = reason
				break
			}
			current := p.Cart.quantity(t.Ref)
			if current == t.Quantity {
				r.Verified = &current
				if current == before {
					r.Status = "unchanged"
				} else {
					r.Status = "verified"
				}
				break
			}
			if remaining == 0 {
				out.Reason = "step_limit"
				break
			}
			remaining--
			step := 1
			if t.Quantity < current {
				step = -1
			}
			attempted, err := s.act(ctx, p, quantityButton(d.Key, step > 0))
			if !attempted {
				out.Reason = shoppingCode(err)
				if out.Reason == "page_changed" {
					out.shoppingPage, _, _ = s.menuContext(ctx)
				}
				break
			}

			// Poll only for evidence, never retry the click. A changed cart on a
			// different branch or a user edit to any other line is not success.
			previous := p
			if err == nil {
				err = readBack(ctx, func() (bool, error) {
					var readErr error
					p, c, readErr = s.menuContext(ctx)
					return p != nil && p.Version != previous.Version, readErr
				})
			}
			if err != nil || !changedOnly(previous, p, d, current+step) {
				s.cartDigest = "" // force a new observation before any subsequent mutation
				out.shoppingPage = nil
				r.Status = "unknown"
				out.Reason = "reconcile_required"
				if err == nil && p != nil && p.Version != previous.Version {
					r.Status = "conflict"
					conflict := *p
					conflict.Version = ""
					out.shoppingPage = &conflict
				}
				return out, nil
			}
			out.shoppingPage = p
			r.Status = "partial"
			r.Verified = new(current + step)
			if previous.document != p.document || previous.gesture != p.gesture || p.Control == "user" {
				if current+step == t.Quantity {
					r.Status = "verified"
				}
				out.Reason = "page_or_control_changed"
				break
			}
			if current+step == t.Quantity {
				r.Status = "verified"
				break
			}
		}
		if out.Reason != "" {
			break
		}
	}
	if last := out.shoppingPage; sameCartContext(baseline, last) && baseline.Cart.Estimated != nil && last.Cart.Estimated != nil {
		out.Delta = new(*last.Cart.Estimated - *baseline.Cart.Estimated)
	}
	return out, nil
}
