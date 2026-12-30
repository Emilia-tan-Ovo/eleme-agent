package main

import (
	"context"
	_ "embed"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

//go:embed shopping/shops.js
var shopsJS string

type searchArgs struct {
	Query  string `json:"query,omitempty"`
	Cursor string `json:"cursor,omitempty"`
	Size   int    `json:"page_size,omitempty"`
}

type shopArgs struct {
	Ref  string `json:"shop_ref"`
	Mode string `json:"mode,omitempty" jsonschema:"summary by default, or open to navigate to this exact listed branch"`
}

type featuredDish struct {
	Name string `json:"name"`
}

type shopSummary struct {
	shopView
	Status          string         `json:"status"`
	Distance        *int           `json:"distance_m"`
	Sales           *string        `json:"monthly_sales"`
	Rating          *string        `json:"rating"`
	ETA             *int           `json:"eta_minutes"`
	Minimum         *int           `json:"minimum_fen"`
	Delivery        *int           `json:"delivery_fen"`
	Packaging       *int           `json:"packaging_fen"`
	Reservable      *bool          `json:"reservable"`
	Featured        []featuredDish `json:"featured"`
	FeaturedPartial bool           `json:"featured_partial,omitempty"`
	Entry           string         `json:"entry"`
	Captured        time.Time      `json:"captured_at"`
}

type directoryCard struct {
	shopSummary
	Key       string
	Ambiguous bool
}

type directory struct {
	Items     []directoryCard
	Complete  bool
	Truncated bool
}

type searchView struct {
	Captured time.Time     `json:"captured_at"`
	Source   string        `json:"source"`
	Address  addressView   `json:"address"`
	Shops    []shopSummary `json:"shops"`
	Loaded   int           `json:"loaded"`
	Next     string        `json:"next_cursor,omitempty"`
	Coverage string        `json:"coverage"`
	Missing  []string      `json:"missing,omitempty"`
}

type knownBranch struct {
	Store, Identity, Address string
	Card                     shopSummary
}

// A navigation reference binds both the branch and the delivery address.
// The underlying platform key is never returned or retained.
func (s *shopping) branch(p *shoppingPage, card directoryCard) knownBranch {
	d := knownBranch{Card: card.shopSummary, Address: p.Address.Ref}
	d.Card.Captured = p.Captured
	if card.Key == "" || card.Name == "" || card.Ambiguous || d.Address == "" || s.account == "" {
		return d
	}
	d.Store = s.token("shop", card.Key, card.Name)
	d.Identity = s.token("listing_id", card.Key)
	d.Card.Ref = s.token("branch", d.Store, d.Address)
	return d
}

func (s *shopping) rememberShop(d knownBranch) {
	if d.Card.Ref == "" {
		return
	}
	if s.stores == nil {
		s.stores = map[string]knownBranch{}
	}
	if _, ok := s.stores[d.Card.Ref]; !ok && len(s.stores) >= 300 {
		var oldest string
		for k, v := range s.stores {
			if oldest == "" || v.Card.Captured.Before(s.stores[oldest].Card.Captured) {
				oldest = k
			}
		}
		delete(s.stores, oldest)
	}
	s.stores[d.Card.Ref] = d
}

func shopsPart(d **directory) section { return section{shopsJS + "return readShops();", d} }

func (s *shopping) search(ctx context.Context, a searchArgs) (any, error) {
	if a.Size == 0 {
		a.Size = 12
	}
	if a.Size < 1 || a.Size > 30 || len(a.Query) > 200 {
		return nil, shoppingError("invalid_filter")
	}
	var d *directory
	p, err := s.observe(ctx, shopsPart(&d))
	if err != nil {
		return nil, err
	}
	if p.Kind == "login" {
		return nil, shoppingError("human_confirmation_required")
	}
	if (p.Kind != "home" && p.Kind != "search") || d == nil {
		return nil, shoppingError("directory_unavailable")
	}
	out := searchView{Source: p.Source, Address: p.Address, Captured: p.Captured, Coverage: "partial", Shops: []shopSummary{}}
	var matches []knownBranch
	if !d.Complete {
		out.Missing = append(out.Missing, "end_unverified")
	}
	if d.Truncated {
		out.Missing = append(out.Missing, "list_truncated")
	}
	uncertain := false
	for _, card := range d.Items {
		entry := s.branch(p, card)
		if entry.Card.Ref == "" {
			uncertain = true
		}
		if strings.Contains(card.Name, a.Query) {
			matches = append(matches, entry)
		}
	}
	out.Loaded = len(matches)
	if uncertain {
		out.Missing = append(out.Missing, "identity_unverified")
	}
	version := s.token("search", p.Address.Ref, p.document, d, a.Query, a.Size)
	start := 0
	if a.Cursor != "" {
		for start = a.Size; start < len(matches) && a.Cursor != s.token("cursor", version, start); start += a.Size {
		}
		if start >= len(matches) {
			return nil, shoppingError("stale_cursor")
		}
	}
	end := min(len(matches), start+a.Size)
	for _, item := range matches[start:end] {
		s.rememberShop(item)
		out.Shops = append(out.Shops, item.Card)
	}
	if end < len(matches) {
		out.Next = s.token("cursor", version, end)
		out.Missing = append(out.Missing, "more_results")
	} else if len(out.Missing) == 0 {
		out.Coverage = "complete"
	}
	return out, nil
}

type shopResult struct {
	Source   string       `json:"source"`
	Captured time.Time    `json:"captured_at"`
	Status   string       `json:"status"`
	Reason   string       `json:"reason,omitempty"`
	Last     *shopSummary `json:"last_known,omitempty"`
	Current  *shopSummary `json:"current,omitempty"`
	*shoppingPage
}

func closedPart(dst *bool) section {
	return section{shopsJS + "return closedDestination();", dst}
}

func (s *shopping) openShop(ctx context.Context, a shopArgs) (any, error) {
	if a.Mode != "" && a.Mode != "summary" && a.Mode != "open" {
		return nil, shoppingError("invalid_mode")
	}
	var list *directory
	var closed bool
	p, err := s.observe(ctx, shopsPart(&list), closedPart(&closed))
	if err != nil {
		return nil, err
	}
	known, found := s.stores[a.Ref]
	if !found {
		return nil, shoppingError("shop_unavailable")
	}
	out := &shopResult{Source: p.Source, Captured: p.Captured, Status: "not_opened", Last: &known.Card}
	stop := func(code string) (any, error) { out.Reason = code; return out, nil }
	if p.Address.Ref != known.Address {
		return stop("address_changed")
	}
	if p.Kind == "restaurant" && p.Shop.Ref == known.Store {
		if closed {
			return stop("shop_closed")
		}
		out.Status = "already_here"
		out.shoppingPage = p
		return out, nil
	}
	if p.Kind != "search" && p.Kind != "home" || list == nil {
		return stop("directory_unavailable")
	}
	var key string
	for _, row := range list.Items {
		if s.token("listing_id", row.Key) != known.Identity {
			continue
		}
		d := s.branch(p, row)
		if row.Ambiguous || d.Card.Ref != a.Ref || key != "" {
			return stop("ambiguous_shop")
		}
		key = row.Key
		out.Current = &d.Card
	}
	if key == "" {
		return stop("not_visible")
	}
	if a.Mode != "open" {
		out.Status = "summary"
		known.Card = *out.Current
		s.rememberShop(known)
		return out, nil
	}
	if out.Current.Status == "closed" {
		return stop("shop_closed")
	}
	if out.Current.Status != "open" || out.Current.Entry != "enabled" {
		return stop("not_actionable")
	}
	if known.Card.Captured.After(p.Captured) || p.Captured.Sub(known.Card.Captured) > 15*time.Minute {
		return stop("listing_expired")
	}
	// One unresolved navigation freezes this document, not just one
	// branch. Another button cannot reconcile the first attempt.
	attempt := s.token("visit", p.document)
	if s.shopAttempt == attempt {
		return stop("reconcile_required")
	}
	attempted, err := s.act(ctx, p, shoppingCommand{parts: []section{shopsPart(nil), closedPart(nil)}, selectJS: shopsJS +
		"const cards=shopCards.filter(c=>identity(c,'data-shop-id')===" + literal(key) + ");return cards.length===1?shopButton(cards[0]):null;"})
	if !attempted {
		return stop(shoppingCode(err))
	}
	s.shopAttempt = attempt
	out.Status = "unknown"
	if err != nil {
		return stop("reconcile_required")
	}
	err = readBack(ctx, func() (bool, error) {
		var closed bool
		current, e := s.observe(ctx, closedPart(&closed))
		if e != nil {
			return true, e
		}
		if current.Kind == p.Kind {
			return false, nil
		}
		if current.Kind != "restaurant" || current.Control == "user" || current.Address.Ref != known.Address ||
			current.Shop.Ref != known.Store || !current.bound {
			return true, shoppingError("destination_changed")
		}
		if closed {
			return true, shoppingError("shop_closed")
		}
		out.shoppingPage = current
		s.shopAttempt = ""
		out.Status = "opened"
		out.Captured = current.Captured
		return true, nil
	})
	if err != nil {
		return stop(shoppingCode(err))
	}
	return out, nil
}

func registerDirectory(server *mcp.Server, s *shopping) {
	addShoppingTool(server, s, "search", "Filter only loaded home/search restaurant cards by branch name. No network search, sorting, per-store fetch or navigation; fees in fen. Null is unknown.", s.search)
	addShoppingTool(server, s, "shop", "Reidentify one address-bound search result; summary by default. Only explicit open may enter the exact same branch, without restoring a prior cart.", s.openShop)
}
