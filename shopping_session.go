package main

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"slices"
	"strings"
	"time"
)

type sinceArgs struct {
	Since string `json:"since,omitempty" jsonschema:"snapshot from this session. Without one, report only the current baseline"`
}

type addressView struct {
	Alias string `json:"alias,omitempty"`
	Ref   string `json:"address_ref,omitempty"`
}

type pageProof struct {
	Document    string
	Gesture     float64
	Sequence    int
	Mouse       bool
	Busy        bool
	Account     string
	AddressText string
	Address     string
	Shop        string
	Mode        string
	Rows        []string
}

// For comparison within a single in-flight interaction only. Session
// memory and MCP responses must never retain these cleartext fields.
func (p pageProof) recipient() [3]string {
	return [3]string{p.Account, p.Address, p.AddressText}
}

type observation struct {
	View    *shoppingPage
	Proof   pageProof
	Details []json.RawMessage
}

type cartChanges struct {
	Prices     []priceChange    `json:"prices,omitempty"`
	Comparable bool             `json:"comparable"`
	Reason     string           `json:"reason,omitempty"`
	Changed    *bool            `json:"changed,omitempty"`
	Kept       []cartLine       `json:"kept,omitempty"`
	Added      []cartLine       `json:"added,omitempty"`
	Removed    []cartLine       `json:"removed,omitempty"`
	Quantity   []quantityChange `json:"quantity,omitempty"`
	Delta      *int             `json:"estimate_delta_fen"`
}

type priceChange struct {
	Line   cartLine `json:"line"`
	Before int      `json:"before_fen"`
	After  int      `json:"after_fen"`
}

type quantityChange struct {
	Line   cartLine `json:"line"`
	Before int      `json:"before"`
	After  int      `json:"after"`
}

// Nothing retained here contains the merchant's IDs or raw account/address
// data. The key is regenerated at each session or observed account boundary.
type shoppingMemory struct {
	pick          *menuPick
	targets       map[string]string
	tracks        map[string]trackCursor
	reorders      map[string]string
	detailAttempt string
	stores        map[string]knownBranch
	shopAttempt   string
	cartConflict  bool
	handoff       *handoff
	noteScope     string
	noteIntent    string
	optionAttempt string
	uncertainSlot string
	currentQuote  string
	lastCart      *shoppingPage
	enteredCart   string
	billDigest    string
	billRevision  uint64
	billSince     time.Time
	quotes        map[string]quote
	order         []string
	bases         map[string]priceBasis
	key           [32]byte
	history       []*shoppingPage
	account       string
	serial        uint64
	cartDigest    string
	cartRevision  uint64
	cartSince     time.Time
	disclosed     map[string]string
}

func (s *shopping) forget() {
	s.authority++
	s.shoppingMemory = shoppingMemory{disclosed: make(map[string]string), bases: make(map[string]priceBasis)}
	rand.Read(s.key[:])
}

func (s *shopping) token(kind string, fields ...any) string {
	hash := hmac.New(sha256.New, s.key[:])
	_ = json.NewEncoder(hash).Encode([]any{kind, fields})
	return kind + "_" + hex.EncodeToString(hash.Sum(nil)[:12])
}

func (s *shopping) observe(ctx context.Context, parts ...section) (*shoppingPage, error) {
	return s.observePage(ctx, false, parts...)
}

// An observed account boundary also retires offline quotes. This applies
// even when a pre-click probe rejects the target and no click happens.
func (s *shopping) observeAccount(id string) {
	if id == "" || (s.account != "" && s.account != s.token("account", id)) {
		s.forget()
	}
	if id != "" {
		s.account = s.token("account", id)
	}
}

func (s *shopping) observePage(ctx context.Context, controlsOnly bool, parts ...section) (*shoppingPage, error) {
	// Only a balanced, freshly observed checkout can reaffirm its quote.
	s.currentQuote = ""
	r, err := s.read(ctx, controlsOnly, parts...)
	if err != nil {
		s.forget()
		return nil, err
	}
	p, proof := r.View, r.Proof
	p.Control = "unknown"
	if proof.Busy {
		p.Control = "user"
	}
	p.document = proof.Document
	p.gesture = proof.Gesture
	if proof.Mouse {
		p.mouseSequence = proof.Sequence
	}
	if p.LoginRequired != nil && *p.LoginRequired {
		s.forget()
		return &shoppingPage{Source: p.Source, Kind: "login", LoginRequired: new(true), Control: "user", Captured: p.Captured}, nil
	}
	s.observeAccount(proof.Account)
	// Footer navigation invalidates stale quotes and account state, but
	// must not turn an intentionally omitted cart into a new baseline.
	if controlsOnly {
		return p, nil
	}
	if proof.Shop != "" && p.Shop.Name != "" {
		p.Shop.Ref = s.token("shop", proof.Shop, p.Shop.Name)
	}
	if proof.Address != "" && proof.AddressText != "" {
		p.Address.Ref = s.token("address", proof.Address, proof.AddressText)
	}
	p.mode = s.token("mode", proof.Mode)
	// A parent list ID or a key shared by two differently named lines is
	// not evidence of a SKU. A name must never disambiguate it.
	occurrences := map[string]int{}
	for _, key := range proof.Rows {
		occurrences[key]++
	}
	for i := range p.Cart.Lines {
		l := &p.Cart.Lines[i]
		if i < len(proof.Rows) && proof.Rows[i] != "" && occurrences[proof.Rows[i]] == 1 && p.Shop.Ref != "" && l.Name != "" {
			l.Ref = s.token("item", p.Shop.Ref, proof.Rows[i], l.Name, l.Spec)
			l.sku = s.token("sku", p.Shop.Ref, proof.Rows[i])
		}
	}
	if p.Kind != "restaurant" && p.Kind != "cart" {
		p.Cart = cartView{Coverage: "unknown", CheckoutEntry: "unknown"}
	}
	s.serial++
	p.Snapshot = s.token("snapshot", s.serial)
	p.bound = s.account != "" && p.Address.Ref != "" && p.Shop.Ref != ""
	if p.bound && completeCart(p.Cart) {
		lines := slices.Clone(p.Cart.Lines)
		slices.SortFunc(lines, func(a, b cartLine) int { return strings.Compare(a.Ref, b.Ref) })
		p.cartDigest = s.token("contents", p.Shop.Ref, p.Address.Ref, p.mode, serviceDay(p.Captured), lines, p.Cart.Estimated, p.Cart.Hints)
		if p.cartDigest != s.cartDigest || p.Captured.Before(s.cartSince) || p.Captured.Sub(s.cartSince) > 2*time.Minute {
			s.cartSince = p.Captured
			s.cartRevision++
		}
		p.Version = s.token("cart", s.cartRevision, p.cartDigest, p.document)
	}
	s.cartDigest = p.cartDigest
	if p.Kind == "restaurant" || p.Kind == "cart" {
		s.cartConflict = false
		s.lastCart = p
	}
	if p.Kind != "checkout" {
		s.billDigest = ""
		s.noteScope, s.noteIntent = "", ""
	} else if saved := s.browser.SavedAddressPreference(); saved != nil {
		title := normalizeForCompare(saved.Title)
		p.savedMismatch = title == "" || !strings.Contains(normalizeForCompare(proof.AddressText), title)
	}
	s.history = append(s.history, p)
	if len(s.history) > 32 {
		delete(s.bases, s.history[0].Snapshot)
		s.history[0] = nil
		s.history = s.history[1:]
	}
	return p, nil
}

func completeCart(c cartView) bool {
	if c.Coverage != "empty" && c.Coverage != "complete" {
		return false
	}
	seen := map[string]bool{}
	for _, l := range c.Lines {
		if l.Ref == "" || seen[l.Ref] || l.Quantity == nil || l.UnitFen == nil {
			return false
		}
		seen[l.Ref] = true
	}
	return true
}

func (s *shopping) compareCart(current *shoppingPage, since string) cartChanges {
	if since == "" {
		return cartChanges{Reason: "no_baseline"}
	}
	var old *shoppingPage
	for _, p := range s.history {
		if p.Snapshot == since {
			old = p
			break
		}
	}
	switch {
	case old == nil:
		return cartChanges{Reason: "session_invalidated"}
	case current.Captured.Sub(old.Captured) > 15*time.Minute:
		return cartChanges{Reason: "expired"}
	case !current.bound || !old.bound:
		return cartChanges{Reason: "unverified_context"}
	case current.Shop.Ref != old.Shop.Ref:
		return cartChanges{Reason: "shop_changed"}
	case current.Address.Ref != old.Address.Ref:
		return cartChanges{Reason: "address_changed"}
	case current.mode != old.mode:
		return cartChanges{Reason: "delivery_mode_changed"}
	case current.Version == "" || old.Version == "":
		return cartChanges{Reason: "incomplete_cart"}
	}
	changed := current.cartDigest != old.cartDigest
	d := cartChanges{Comparable: true, Changed: &changed}
	if current.Cart.Estimated != nil && old.Cart.Estimated != nil {
		delta := *current.Cart.Estimated - *old.Cart.Estimated
		d.Delta = &delta
	}
	before := map[string]cartLine{}
	for _, l := range old.Cart.Lines {
		before[l.Ref] = l
	}
	for _, l := range current.Cart.Lines {
		prev, ok := before[l.Ref]
		if ok && *prev.UnitFen != *l.UnitFen {
			d.Prices = append(d.Prices, priceChange{l, *prev.UnitFen, *l.UnitFen})
		}
		switch {
		case !ok:
			d.Added = append(d.Added, l)
		case *prev.Quantity != *l.Quantity:
			d.Quantity = append(d.Quantity, quantityChange{l, *prev.Quantity, *l.Quantity})
		default:
			d.Kept = append(d.Kept, l)
		}
		delete(before, l.Ref)
	}
	for _, l := range old.Cart.Lines {
		if _, ok := before[l.Ref]; ok {
			d.Removed = append(d.Removed, l)
		}
	}
	return d
}
