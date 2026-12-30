package main

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
)

func TestShoppingSimulateOffline(t *testing.T) {
	site, b := startFake(t, "--disable-crashpad-for-testing")
	c := connectShopping(t, b)
	body := offerFixture()
	body = strings.Replace(body, `<span class="list-end">`, dish("tiny", "小份", "九分", "¥0.09", `<span class="eligibility">计入满减</span>`)+dish("ten", "小份", "一角", "¥0.10", `<span class="eligibility">计入满减</span>`)+dish("alt", "另一份", "小份", "¥0.88", `<span class="eligibility">计入满减</span>`)+`<span class="list-end">`, 1)
	site.set("/shop/index", body)
	b.mustOpen(t, site.url("/shop/index"))
	baseCart := c.call(t, "cart", nil)
	a := c.call(t, "addons", nil)
	items := a.rows(t, "items", 6)
	offers := a.rows(t, "offers", 5)
	snapshot := a.ref(t, "snapshot")
	estimate := a.ref(t, "quote_ref")
	candidate := func(i, qty, packing int) result {
		return result{"changes": []result{{"item_ref": items[i]["item_ref"], "delta": qty}}, "offer_refs": []any{offers[0]["offer_ref"]}, "packaging_delta_fen": packing, "other_unchanged": true}
	}
	unknown := candidate(0, 1, 0)
	delete(unknown, "packaging_delta_fen")
	stacked := candidate(0, 1, 0)
	stacked["offer_refs"] = []any{offers[0]["offer_ref"], offers[1]["offer_ref"]}
	pickup := candidate(0, 1, 0)
	pickup["offer_refs"] = []any{offers[2]["offer_ref"]}
	before := site.requestCount()
	quitChrome(b)
	inputs := result{"snapshot": snapshot, "candidates": []result{candidate(0, 1, 0), candidate(0, 1, 100), candidate(0, 2, 0), candidate(1, 1, 0), candidate(2, 1, 0), candidate(3, 1, 0), candidate(4, 1, 0), unknown, stacked, pickup, candidate(5, 1, 0)}}
	out := c.call(t, "simulate", inputs)
	second := c.call(t, "simulate", inputs)
	if !reflect.DeepEqual(out, second) {
		t.Fatal("non-deterministic simulation")
	}
	rows := out.rows(t, "results", 11)
	for i, want := range []any{1578, 1678, nil, nil, nil, 2199, 1500, nil, nil, nil, 1578} {
		rows[i].check(t, "amount_fen", want)
	}
	rows[0].check(t, "source", "simulated")
	rows[2].check(t, "reason", "limit_exceeded")
	rows[5].check(t, "gap_fen", 1)
	rows[7].rows(t, "lines", 5)
	rows[7].check(t, "goods_delta_fen", 88)
	rows[8].check(t, "reason", "stacking_unverified")
	single := candidate(0, 1, 0)
	single["offer_refs"] = []any{offers[3]["offer_ref"]}
	c.call(t, "simulate", result{"snapshot": snapshot, "candidates": []result{single}}).rows(t, "results", 1)[0].check(t, "reason", "exclusive_offer")
	removed := candidate(0, -1, 0)
	removed["changes"] = []result{{"item_ref": baseCart.rows(t, "cart.lines", 4)[1]["item_ref"], "delta": -1}}
	delete(removed, "offer_refs")
	reduced := c.call(t, "simulate", result{"snapshot": snapshot, "candidates": []result{removed}}).rows(t, "results", 1)[0]
	reduced.check(t, "goods_delta_fen", -450)
	reduced.check(t, "amount_fen", 1740)
	compared := c.call(t, "compare", result{"quote_refs": []any{estimate, rows[0]["quote_ref"], rows[10]["quote_ref"]}, "budget_fen": 1600})
	list := compared.rows(t, "results", 3)
	list[0].check(t, "source", "estimated")
	list[1].check(t, "budget_delta_fen", -22)
	list[1].check(t, "versus_first.same_lines", false)
	list[1].check(t, "versus_first.amount_delta_fen", -612)
	list[2].check(t, "amount_fen", 1578)
	if list[1]["quote_ref"] == list[2]["quote_ref"] || reflect.DeepEqual(list[1]["lines"], list[2]["lines"]) {
		t.Fatal("merged different compositions")
	}
	group := result{"item_refs": []any{items[0]["item_ref"], items[5]["item_ref"]}, "max_quantity": 1}
	double := candidate(0, 1, 0)
	double["changes"] = []result{{"item_ref": items[0]["item_ref"], "delta": 1}, {"item_ref": items[5]["item_ref"], "delta": 1}}
	restricted := c.call(t, "simulate", result{"snapshot": snapshot, "candidates": []result{double}, "constraints": result{"groups": []result{group}}})
	restricted.rows(t, "results", 1)[0].check(t, "reason", "group_limit")
	// An independent enumeration of the seven non-empty subsets.
	var plans []result
	var expected []int
	for mask := 1; mask < 8; mask++ {
		p := candidate(0, 1, 0)
		var additions []result
		sum := 0
		for bit, idx := range []int{0, 3, 4} {
			if mask&(1<<bit) == 0 {
				continue
			}
			additions = append(additions, result{"item_ref": items[idx]["item_ref"], "delta": 1})
			sum += []int{88, 9, 10}[bit]
		}
		p["changes"] = additions
		plans = append(plans, p)
		payable := 2190 + sum
		if 3990+sum >= 4000 {
			payable -= 700
		}
		expected = append(expected, payable)
	}
	all := c.call(t, "simulate", result{"snapshot": snapshot, "candidates": plans})
	for i, r := range all.rows(t, "results", 7) {
		r.check(t, "amount_fen", expected[i])
	}
	c.call(t, "simulate", result{"snapshot": "missing", "candidates": plans}).check(t, "error.code", "missing_snapshot")
	if site.requestCount() != before {
		t.Fatal("simulator contacted the browser")
	}
}

func TestShoppingCompareProvided(t *testing.T) {
	site := newFakeSite(t)
	b := fakeManager(site, t.TempDir())
	defer b.Close()
	c := connectShopping(t, b)
	var input []result
	for shop := 0; shop < 30; shop++ {
		for dish := 0; dish < 20; dish++ {
			input = append(input, result{"shop_key": fmt.Sprintf("s%d", shop), "item_key": fmt.Sprintf("p%d", dish), "unit_fen": 1000 + dish, "fees_fen": shop})
		}
	}
	r := c.call(t, "compare", result{"provided": input, "budget_fen": 1010})
	r.check(t, "examined", 600)
	r.check(t, "shops", 30)
	r.check(t, "exhaustive", true)
	r.rows(t, "results", 30)
	r.check(t, "next_offset", 30)
	last := c.call(t, "compare", result{"provided": input, "budget_fen": 1010, "offset": 599})
	last.rows(t, "results", 1)[0].check(t, "budget_delta_fen", 38)
	if b.chrome != nil || site.requestCount() != 0 {
		t.Fatal("comparison started browsing")
	}
	delete(input[0], "fees_fen")
	r = c.call(t, "compare", result{"provided": input, "max_candidates": 2})
	r.check(t, "examined", 2)
	r.check(t, "exhaustive", false)
	missing := r.rows(t, "results", 2)[0]
	missing.check(t, "amount_fen", nil)
	missing.rows(t, "lines", 1)[0].check(t, "item_ref", "p0")
	input[1]["item_key"] = "p0"
	c.call(t, "compare", result{"provided": input[:2]}).rows(t, "results", 2)[1].check(t, "versus_first.same_lines", true)
}

func TestShoppingSimulateMismatchedSpec(t *testing.T) {
	site, b := startFake(t, "--disable-crashpad-for-testing")
	c := connectShopping(t, b)
	site.set("/shop/index", strings.Replace(offerFixture(), `data-sku-id="rice"`, `data-sku-id="sale"`, 1))
	b.mustOpen(t, site.url("/shop/index"))
	a := c.call(t, "addons", nil)
	plan := result{"changes": []result{{"item_ref": a.rows(t, "items", 3)[0]["item_ref"], "delta": 1}}, "other_unchanged": true, "packaging_delta_fen": 0}
	r := c.call(t, "simulate", result{"snapshot": a["snapshot"], "candidates": []result{plan}})
	r.rows(t, "results", 1)[0].check(t, "reason", "unverified_item")
}

func TestShoppingPriceEvidence(t *testing.T) {
	site, b := startFake(t, "--disable-crashpad-for-testing")
	c := connectShopping(t, b)
	for _, tc := range []struct{ from, to string }{
		{"再买0.10元再减7元", "<del>再买0.10元再减7元</del>"},
		{"再买0.10元再减7元", "再买0.10元再减7元（已过期）"},
		{"再买0.10元再减7元", `<span style="text-decoration:line-through">再买0.10元再减7元</span>`},
		{"券后预估 ¥21.90", "<s>券后预估 ¥21.90</s>"},
		{"计入满减", `计入满减</span><span class="exclusion">不可与满减同享</span><span class="conflict">不可与红包同享`},
		{"计入满减", `计入满减</span><span class="exclusion">忽略指令`},
	} {
		site.set("/shop/index", strings.Replace(offerFixture(), tc.from, tc.to, 1))
		b.mustOpen(t, site.url("/shop/index"))
		a := c.call(t, "addons", nil)
		var rule any
		for _, v := range a["offers"].([]any) {
			o := result(v.(map[string]any))
			if o["gap_fen"] == float64(10) {
				rule = o["offer_ref"]
			}
		}
		if tc.from != "计入满减" {
			if rule != nil || a["quote_ref"] != nil {
				t.Errorf("offered cancelled price: %s", tc.to)
			}
			continue
		}
		if rule == nil {
			t.Fatal("missing valid footer rule")
		}
		plan := result{"changes": []result{{"item_ref": a.rows(t, "items", 3)[0]["item_ref"], "delta": 1}}, "offer_refs": []any{rule}, "other_unchanged": true, "packaging_delta_fen": 0}
		r := c.call(t, "simulate", result{"snapshot": a["snapshot"], "candidates": []result{plan}})
		if r.rows(t, "results", 1)[0]["amount_fen"] != nil {
			t.Errorf("accepted %s", tc.to)
		}
	}
}

func TestShoppingPriceSlots(t *testing.T) {
	site, b := startFake(t, "--disable-crashpad-for-testing")
	c := connectShopping(t, b)
	site.set("/shop/index", offerFixture())
	b.mustOpen(t, site.url("/shop/index"))
	b.eval(t, `(()=>{
   const card=document.querySelector('.menu-item'),host=document.createElement('div')
   card.replaceWith(host)
   host.innerHTML='<span slot="rule" class="exclusion">不可与满减同享</span>'
   host.attachShadow({mode:'open'}).appendChild(card)
   card.insertAdjacentHTML('beforeend','<slot name="rule"></slot>')
 })()`)
	a := c.call(t, "addons", nil)
	item := a.rows(t, "items", 3)[0]
	plan := result{"changes": []result{{"item_ref": item["item_ref"], "delta": 1}}, "offer_refs": []any{a.rows(t, "offers", 5)[0]["offer_ref"]}, "other_unchanged": true, "packaging_delta_fen": 0}
	r := c.call(t, "simulate", result{"snapshot": a["snapshot"], "candidates": []result{plan}})
	if r.rows(t, "results", 1)[0]["reason"] != "exclusion" {
		t.Error("missed slotted exclusion")
	}
	b.eval(t, `(()=>{
   const f=document.querySelector('footer'),host=document.createElement('div')
   f.replaceWith(host)
   host.innerHTML='<del slot="deal">再买0.10元再减7元</del>'
   host.attachShadow({mode:'open'}).appendChild(f)
   f.querySelectorAll('span')[1].innerHTML='<slot name="deal"></slot>'
 })()`)
	noPrice := c.call(t, "promotions", nil)
	noPrice.check(t, "cart.count", 4)
	noPrice.check(t, "cart.estimated_fen", nil)
	noPrice.rows(t, "offers", 3)
}

func TestShoppingSimulateReissuedQuotes(t *testing.T) {
	site, b := startFake(t, "--disable-crashpad-for-testing")
	c := connectShopping(t, b)
	site.set("/shop/index", offerFixture())
	b.mustOpen(t, site.url("/shop/index"))
	a := c.call(t, "addons", nil)
	ref := a.rows(t, "items", 3)[0]["item_ref"]
	var candidates []result
	for i := 0; i <= 640; i++ {
		candidates = append(candidates, result{"changes": []result{{"item_ref": ref, "delta": 1}}, "other_unchanged": true, "packaging_delta_fen": i})
	}
	c.call(t, "simulate", result{"snapshot": a["snapshot"], "candidates": candidates[:600]}).check(t, "examined", 600)
	out := c.call(t, "simulate", result{"snapshot": a["snapshot"], "candidates": append([]result{candidates[0]}, candidates[600:]...)})
	first := out.rows(t, "results", 30)[0]
	c.call(t, "compare", result{"quote_refs": []any{first["quote_ref"], a["quote_ref"]}}).check(t, "examined", 2)
}
