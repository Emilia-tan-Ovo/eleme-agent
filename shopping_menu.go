package main

import (
	"context"
	_ "embed"
	"reflect"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

//go:embed shopping/menu.js
var menuJS string

type menuArgs struct {
	Shop     string `json:"shop_ref,omitempty"`
	Query    string `json:"query,omitempty"`
	Category string `json:"category,omitempty"`
	Cursor   string `json:"cursor,omitempty"`
	Size     int    `json:"page_size,omitempty" jsonschema:"1 to 30 items already loaded; default 12"`
}

func (q *menuArgs) normalize() error {
	if q.Size == 0 {
		q.Size = 12
	}
	if q.Size < 1 || q.Size > 30 || len(q.Query) > 200 || len(q.Category) > 160 {
		return shoppingError("invalid_filter")
	}
	return nil
}

type itemArgs struct {
	Ref string `json:"item_ref"`
}

type optionGroup struct {
	Name     string       `json:"name"`
	Required *bool        `json:"required"`
	Options  []dishOption `json:"options"`
}

type dishOption struct {
	UnknownFee   bool   `json:"unknown_fee,omitempty"`
	Name         string `json:"name"`
	Availability string `json:"availability"`
	Selected     *bool  `json:"selected"`
	Extra        *int   `json:"extra_fen"`
}

type menuItem struct {
	CartQuantity   *int          `json:"cart_quantity,omitempty"`
	CouponMinimum  *int          `json:"coupon_minimum_fen,omitempty"`
	CouponEstimate *int          `json:"coupon_estimate_fen,omitempty"`
	Eligible       *bool         `json:"eligible"`
	Exclusion      string        `json:"exclusion,omitempty"`
	Addon          bool          `json:"addon,omitempty"`
	Ref            string        `json:"item_ref,omitempty"`
	Name           string        `json:"name"`
	Spec           string        `json:"spec,omitempty"`
	Category       string        `json:"category,omitempty"`
	Availability   string        `json:"availability"`
	Unit           *int          `json:"unit_fen"`
	Minimum        *int          `json:"minimum_fen"`
	Limit          *int          `json:"limit"`
	Groups         []optionGroup `json:"groups,omitempty"`
	GroupCount     int           `json:"group_count"`
	Incomplete     bool          `json:"incomplete"`
}

type rawDish struct {
	Key string
	menuItem
}

type catalog struct {
	Window     *addonWindow `json:",omitempty"`
	OfferStamp string
	Present    bool
	Complete   bool
	More       bool
	Truncated  bool
	Items      []rawDish
}

func menuSection(c *catalog) section {
	return section{menuJS + `const list=readMenu(menu);
 if(addons) list.items.push(...readMenu(addons).items);
 return list;`, c}
}

func (s *shopping) menuContext(ctx context.Context) (*shoppingPage, catalog, error) {
	var raw catalog
	p, err := s.observe(ctx, menuSection(&raw))
	return s.verifiedMenu(p, raw, err)
}

func (s *shopping) verifiedMenu(p *shoppingPage, raw catalog, err error) (*shoppingPage, catalog, error) {
	if err != nil {
		return nil, catalog{}, err
	}
	if p.Kind == "login" {
		return nil, catalog{}, shoppingError("human_confirmation_required")
	}
	if p.Kind != "restaurant" || p.Shop.Ref == "" || s.account == "" {
		return p, catalog{}, shoppingError("unverified_shop")
	}
	s.identifyDishes(p.Shop.Ref, &raw)
	return p, raw, nil
}

// Repeated cards at a virtual-list boundary can be identical. Never merge
// two conflicting descriptions of the same SKU or fall back to its name.
func (s *shopping) identifyDishes(shop string, c *catalog) {
	seen := map[string]int{}
	unique := make([]rawDish, 0, len(c.Items))
	for _, d := range c.Items {
		if d.Key != "" {
			if i, ok := seen[d.Key]; ok {
				if !reflect.DeepEqual(d, unique[i]) {
					unique[i] = rawDish{menuItem: menuItem{Incomplete: true, Availability: "unknown"}}
					c.Complete = false
				}
				continue
			}
			seen[d.Key] = len(unique)
		}
		unique = append(unique, d)
	}
	for i := range unique {
		d := &unique[i]
		d.GroupCount = len(d.Groups)
		if d.Key == "" || d.Name == "" || d.Incomplete {
			d.Incomplete = true
			c.Complete = false
			continue
		}
		d.Ref = s.token("item", shop, d.Key, d.Name, d.Spec)
	}
	c.Items = unique
}

func (c catalog) find(ref string) *rawDish {
	if ref != "" {
		for i := range c.Items {
			if c.Items[i].Ref == ref {
				return &c.Items[i]
			}
		}
	}
	return nil
}

type menuPage struct {
	ReadOnly bool       `json:"read_only,omitempty"`
	Shop     shopView   `json:"shop"`
	Source   string     `json:"source"`
	Captured time.Time  `json:"captured_at"`
	Snapshot string     `json:"snapshot"`
	Coverage string     `json:"coverage"`
	Loaded   int        `json:"loaded"`
	Items    []menuItem `json:"items"`
	Next     string     `json:"next_cursor,omitempty"`
	Missing  []string   `json:"missing,omitempty"`
}

func (s *shopping) paginate(page *shoppingPage, c catalog, q menuArgs, kind string) (menuPage, error) {
	var r menuPage
	if page.ReadOnly && q.Shop != "" {
		return r, shoppingError("shop_changed")
	}
	if page.ReadOnly && q.Cursor != "" {
		return r, shoppingError("stale_cursor")
	}
	if q.Shop != "" && page.Shop.Ref != q.Shop {
		known, found := s.stores[q.Shop]
		if !found || known.Store != page.Shop.Ref || known.Address != page.Address.Ref {
			return r, shoppingError("shop_changed")
		}
	}
	r = menuPage{Shop: page.Shop, Source: page.Source, Captured: page.Captured, Snapshot: page.Snapshot, Coverage: "unknown", Items: []menuItem{}}
	var matches []menuItem
	missingCategory := false
	for _, row := range c.Items {
		if kind == "menu" && row.Addon {
			continue
		}
		if q.Category != "" && row.Category == "" {
			missingCategory = true
		}
		if q.Category != "" && q.Category != row.Category {
			continue
		}
		if q.Query != "" && !strings.Contains(row.Name+" "+row.Spec, q.Query) {
			continue
		}
		item := row.menuItem
		item.Groups = nil // fetch detailed options with item, not for every match
		matches = append(matches, item)
	}
	r.Loaded = len(matches)
	if page.ReadOnly {
		r.ReadOnly = true
		r.Missing = append(r.Missing, "identity_unverified")
	}
	if missingCategory {
		c.Complete = false
		r.Missing = append(r.Missing, "category_unknown")
	}
	cursor := q.Cursor
	q.Cursor = ""
	version := s.token(kind, page.Shop.Ref, page.Address.Ref, page.mode, c, q)
	start := 0
	if cursor != "" {
		for start = q.Size; start < len(matches) && cursor != s.token("cursor", version, start); start += q.Size {
		}
		if start >= len(matches) {
			return r, shoppingError("stale_cursor")
		}
	}
	end := min(len(matches), start+q.Size)
	r.Items = append(r.Items, matches[start:end]...)
	if end < len(matches) && page.ReadOnly {
		r.Missing = append(r.Missing, "narrow_filter")
	} else if end < len(matches) {
		r.Next = s.token("cursor", version, end)
		r.Missing = append(r.Missing, "next_page")
	}
	if !c.Present {
		r.Missing = append(r.Missing, "not_visible")
	} else if !c.Complete || r.Next != "" {
		r.Coverage = "partial"
		if c.More {
			r.Missing = append(r.Missing, "end_not_seen")
		}
		if c.Truncated {
			r.Missing = append(r.Missing, "truncated")
		}
		if !c.Complete && !c.More && !c.Truncated {
			r.Missing = append(r.Missing, "incomplete_or_ambiguous")
		}
	} else {
		r.Coverage = "complete"
	}
	return r, nil
}

func (s *shopping) disclose(p *shoppingPage, d *rawDish) {
	if d == nil || d.Ref == "" {
		return
	}
	if len(s.disclosed) >= 600 {
		clear(s.disclosed)
	}
	s.disclosed[d.Ref] = s.token("offer", p.Address.Ref, p.mode, d)
}

func registerMenu(server *mcp.Server, s *shopping) {
	addShoppingTool(server, s, "menu", "Filter already rendered dishes without navigation. A cursor reads only the same loaded version. For read_only previews, filter by name/category; no item refs or cart actions. Coupon estimates are not checkout totals.", func(ctx context.Context, q menuArgs) (any, error) {
		if err := q.normalize(); err != nil {
			return nil, err
		}
		var c catalog
		p, err := s.browse(ctx, browseRequest{menu: &c})
		if err == nil && !p.ReadOnly {
			p, c, err = s.verifiedMenu(p, c, nil)
		}
		if err != nil {
			return nil, err
		}
		out, err := s.paginate(p, c, q, "menu")
		if err == nil && !p.ReadOnly {
			for _, item := range out.Items {
				s.disclose(p, c.find(item.Ref))
			}
		}
		return out, err
	})
	addShoppingTool(server, s, "item", "Resolve an item_ref in the current shop. Read visible specification groups, availability and prices; minimum_fen is not the price of a configured dish.", func(ctx context.Context, q itemArgs) (any, error) {
		p, c, err := s.menuContext(ctx)
		if err != nil {
			return nil, err
		}
		d := c.find(q.Ref)
		if d == nil {
			return nil, shoppingError("stale_item")
		}
		s.disclose(p, d)
		return map[string]any{"source": p.Source, "captured_at": p.Captured, "shop": p.Shop, "snapshot": p.Snapshot, "item": d.menuItem}, nil
	})
}
