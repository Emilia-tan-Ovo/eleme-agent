package main

import (
	"context"
	"crypto/rand"
	_ "embed"
	"encoding/json"
	"strings"
	"time"
	"unicode/utf8"
)

//go:embed shopping/menu_focus.js
var menuFocusJS string

// This is a one-use *visual control*, not a shop, item, or cart identity.
// Keep only the exact requested labels, nonce and keyed comparison token.
type menuPick struct {
	args       observeArgs
	nonce, ref string
	at         time.Time
}

type menuProbe struct {
	Challenge bool
	Reason    string
	Name      string
	Category  string
	Unit      int
	Evidence  json.RawMessage
	Target    *targetInfo
	Ancestors []controlAncestor
}

func (m *menuPick) probe(click bool, out *menuProbe) section {
	script := "const request=" + literal(m.args) + ",nonce=" + literal(m.nonce) + ",click=" + literal(click) + ";"
	if !click {
		script += clearControlMarkers
	}
	inspect := strings.ReplaceAll(inspectTargetJS, "(SUBMIT)", "("+literal(submitLabelPattern)+")")
	return section{script + previewFieldsJS + previewJS + cartBoundaryJS + menuFocusJS +
		"function inspect(el){" + inspect + "}", out}
}

func (m *menuPick) key(s *shopping, p *shoppingPage, d menuProbe) string {
	return s.token("ui", m.nonce, p.tab, p.Kind, d.Name, d.Category, d.Unit, d.Evidence)
}

func (s *shopping) menuControl(ctx context.Context, a observeArgs) (any, error) {
	if strings.TrimSpace(a.ShopName) == "" || strings.TrimSpace(a.ItemName) == "" || a.ElementOffset != 0 {
		return nil, shoppingError("invalid_scope")
	}
	for _, v := range []string{a.ShopName, a.ItemName, a.Category} {
		if utf8.RuneCountInString(v) > 64 || v != strings.TrimSpace(v) {
			return nil, shoppingError("invalid_scope")
		}
	}
	pick := &menuPick{args: a, nonce: rand.Text()}
	var d menuProbe
	p, err := s.observe(ctx, pick.probe(false, &d))
	if err != nil {
		return nil, err
	}
	if d.Challenge || p.Kind == "login" {
		s.forget()
		return nil, shoppingError("human_confirmation_required")
	}
	if p.Control == "user" {
		return nil, shoppingError("user_active")
	}
	if p.Kind != "restaurant" || p.tab == "" {
		return nil, shoppingError("not_cart_page")
	}
	out := map[string]any{"page_kind": p.Kind, "scope": "menu", "text": d.Name, "interactive": []any{}}
	if d.Unit <= 0 || len(d.Evidence) == 0 || d.Name != a.ShopName {
		out["notice"] = "没有唯一且可确认的空车加购控件。请核对门店、分类、菜名与购物车，不要猜测加号。"
		if d.Reason != "" {
			out["reason"] = d.Reason
		}
		return out, nil
	}
	pick.at, pick.ref = p.Captured, pick.key(s, p, d)
	s.pick = pick
	out["interactive"] = []any{map[string]any{
		"ref": pick.ref, "role": "control", "label": "加购", "item_name": a.ItemName, "category": d.Category,
		"unit_fen": d.Unit, "cart_count": 0,
	}}
	return out, nil
}

func (s *shopping) clickMenuControl(ctx context.Context, ref string) (any, error) {
	pick := s.pick
	s.pick = nil // A failed or uncertain click must never be replayed.
	if pick == nil || pick.ref != ref || s.now().Sub(pick.at) > time.Minute {
		return nil, shoppingError("stale_ref")
	}
	var tab, document string
	var recipient [3]string
	var expectedPress int
	message, err := s.browser.clickObserved(ctx, ref, "restaurant", func() (*targetInfo, error) {
		var d menuProbe
		r, err := s.read(ctx, false, pick.probe(true, &d))
		if err != nil {
			s.forget()
			return nil, err
		}
		p := r.View
		if d.Challenge || p.Kind == "login" || (p.LoginRequired != nil && *p.LoginRequired) {
			s.forget()
			return nil, shoppingError("human_confirmation_required")
		}
		// The initial observation already cleared account state on an
		// anonymous page. Don't rotate its one-use key again for each hit test.
		if s.account != "" || r.Proof.Account != "" {
			s.observeAccount(r.Proof.Account)
		}
		if r.Proof.Busy {
			return nil, shoppingError("user_active")
		}
		if p.Kind != "restaurant" || p.Captured.Before(pick.at) || p.Captured.Sub(pick.at) > time.Minute ||
			serviceDay(p.Captured) != serviceDay(pick.at) || d.Target == nil || pick.key(s, p, d) != ref {
			return nil, shoppingError("stale_ref")
		}
		if submitClassRE.MatchString(d.Target.Class + " " + d.Target.HitClass) {
			return nil, shoppingError("human_confirmation_required")
		}
		if err := guardShoppingTarget(p.Kind, d.Target, d.Ancestors); err != nil {
			return nil, err
		}
		tab, document, recipient = p.tab, r.Proof.Document, r.Proof.recipient()
		// Allow just the primary mouse press we are about to dispatch.
		// Taking a baseline after clickObserved would miss earlier input.
		expectedPress = r.Proof.Sequence + 1
		return d.Target, nil
	})
	if err != nil {
		return nil, err
	}
	// Report only a re-observed count, never infer the SKU or a successful
	// change from dispatch. This is not a checkout or cart version.
	out := map[string]any{"ok": true, "message": message, "cart_count": nil, "effect": "unknown"}
	// The click may finish before the H5 basket updates. Use the same
	// bounded local read-back as cart_update, only while we still see
	// this empty cart. No menu scan, navigation, or second dispatch.
	err = readBack(ctx, func() (bool, error) {
		// An anonymous observation rotates the session key. Compare with
		// the key used by this read, without pinning the previous key.
		expected := s.token("recipient", recipient)
		p, e := s.browse(ctx, browseRequest{})
		if e != nil {
			return true, e
		}
		if p.Kind == "login" {
			return true, shoppingError("human_confirmation_required")
		}
		if !p.ReadOnly || p.Kind != "restaurant" || p.Shop.Name != pick.args.ShopName ||
			p.Captured.Before(pick.at) || serviceDay(p.Captured) != serviceDay(pick.at) ||
			p.tab != tab || p.document != document || p.recipient != expected || p.Channel != "delivery" ||
			p.mouseSequence != expectedPress {
			return true, nil
		}
		if p.Cart.Count != nil && *p.Cart.Count == 0 && p.Cart.Coverage == "empty" {
			return false, nil
		}
		out["cart_count"] = p.Cart.Count
		if p.Cart.Count != nil && *p.Cart.Count == 1 {
			out["effect"] = "count_increased"
		}
		return true, nil
	})
	if err != nil {
		switch code := shoppingCode(err); code {
		case "human_confirmation_required":
			return nil, &ActionError{Code: code, Message: "已点击一次加购，效果未核实。请本人检查页面并完成验证，不要重试加购。"}
		case "result_unknown":
			out["cart_count"] = 0 // only a continuously observed empty cart times out
		}
	}
	if out["effect"] == "unknown" {
		out["message"] = message + "未核实加购效果，请核对购物车，不要重试。"
	}
	return out, nil
}
