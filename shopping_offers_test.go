package main

import (
	"fmt"
	"strings"
	"testing"
)

const deliveryMode = `<span class="current-delivery-mode">外送</span>`
const offerPanel = `<section class="promotions">
 <div class="promotion"><span class="scope">仅自取</span><span class="rule">满20减5</span></div>
 <div class="voucher" aria-checked="false"><span class="scope">外送</span><span class="rule">满40减2</span><span class="exclusion">不可与店减同享</span></div>
 <div class="shop-promo"><span class="rule">满30减3</span></div>
 </section>`

func offerFixture() string {
	sale := dish("sale", "特惠豆干", "小份", "¥0.88", `<span class="limit">限购1份</span><span class="eligibility">计入满减</span>`)
	regular := dish("plain", "豆干", "原味", "¥2", "")
	other := dish("other", "小菜", "小份", "¥4", `<span class="exclusion">不可与红包叠加</span><span class="eligibility">不计入满减</span>`)
	return shopContext + deliveryMode + offerPanel + `<aside class="addons"><button onclick="window.taps++">一键凑</button>` + sale + regular + other +
		`<span class="list-end">没有更多了</span></aside>` + cartHTML(4, fourLines) + `<script>window.taps=0;document.addEventListener('click',()=>window.taps++)</script>`
}

func TestShoppingOffers(t *testing.T) {
	site, b := startFake(t, "--disable-crashpad-for-testing")
	c := connectShopping(t, b)
	const path = "/shop/index"
	site.set(path, offerFixture())
	b.mustOpen(t, site.url(path))
	before := site.requestCount()
	r := c.call(t, "promotions", nil)
	r.check(t, "cart.subtotal_fen", 3990)
	r.check(t, "cart.estimated_fen", 2190)
	offers := r.rows(t, "offers", 5)
	for i, m := range []int{10, 810} {
		offers[i].check(t, "gap_fen", m)
		offers[i].check(t, "mode", "delivery")
		offers[i].check(t, "source", "footer")
		offers[i].ref(t, "offer_ref")
	}
	offers[0].check(t, "discount_fen", 700)
	offers[1].check(t, "discount_fen", 1000)
	offers[2].check(t, "mode", "pickup")
	offers[2].check(t, "threshold_fen", 2000)
	offers[3].check(t, "selected", false)
	offers[3].check(t, "exclusion", "不可与店减同享")
	offers[4].check(t, "selected", nil)
	offers[4].check(t, "source", "shop_label")
	r.ref(t, "quote_ref")
	a := c.call(t, "addons", result{"page_size": 2})
	list := a.rows(t, "items", 2)
	list[0].check(t, "unit_fen", 88)
	list[0].check(t, "limit", 1)
	list[0].check(t, "eligible", true)
	list[1].check(t, "unit_fen", 200)
	list[1].check(t, "eligible", nil)
	if list[0].ref(t, "item_ref") == list[1].ref(t, "item_ref") {
		t.Fatal("merged discounts")
	}
	c.call(t, "item", result{"item_ref": list[0]["item_ref"]}).check(t, "item.unit_fen", 88)
	more := c.call(t, "addons", result{"page_size": 2, "cursor": a["next_cursor"]})
	other := more.rows(t, "items", 1)[0]
	other.check(t, "eligible", false)
	other.check(t, "exclusion", "不可与红包叠加")
	if b.eval(t, "window.taps") != "0" || site.requestCount() != before {
		t.Fatal("read performed an action")
	}
	b.eval(t, `document.querySelector('.addons').hidden=true`)
	closed := c.call(t, "addons", nil)
	closed.check(t, "coverage", "unknown")
	closed.rows(t, "items", 0)
	c.call(t, "addons", result{"page_size": 2, "cursor": a["next_cursor"]}).check(t, "error.code", "stale_cursor")
	if b.eval(t, "window.taps") != "0" {
		t.Fatal("one-click add-on")
	}
	mixed := strings.Replace(offerFixture(), "再买0.10", "仅限自取 再买0.10", 1)
	site.set(path, mixed)
	b.mustOpen(t, site.url(path))
	r = c.call(t, "promotions", nil)
	if r.rows(t, "offers", 5)[0]["mode"] == "delivery" {
		t.Fatal(fmt.Sprint("mixed delivery/pickup:", r))
	}
}

func TestShoppingAddonUpdate(t *testing.T) {
	site, b := startFake(t, "--disable-crashpad-for-testing")
	c := connectShopping(t, b)
	body := offerFixture() + strings.ReplaceAll(strings.ReplaceAll(cartHandlers, "3.50", "0.88"), "3.5", "0.88")
	site.set("/shop/index", body)
	b.mustOpen(t, site.url("/shop/index"))
	loaded := c.call(t, "addons", nil)
	sale := loaded.rows(t, "items", 3)[0].ref(t, "item_ref")
	p := c.call(t, "cart", nil)
	call := func(n int) result {
		return c.call(t, "cart_update", result{"cart_version": p["cart_version"], "targets": []result{qtyTarget(sale, n)}})
	}
	call(2).check(t, "reason", "over_limit")
	r := call(1)
	r.check(t, "reason", nil)
	r.rows(t, "results", 1)[0].check(t, "status", "verified")
	r.check(t, "cart.subtotal_fen", 4078)
	if b.eval(t, "window.taps") != "1" || b.eval(t, "clicked.join()") != "sale" {
		t.Fatal("unexpected automatic action")
	}
}

func TestShoppingAddonBoundaries(t *testing.T) {
	site, b := startFake(t, "--disable-crashpad-for-testing")
	c := connectShopping(t, b)
	site.set("/shop/index", strings.Replace(offerFixture(), "限购1份", "每单限一份", 1))
	b.mustOpen(t, site.url("/shop/index"))
	first := c.call(t, "addons", result{"page_size": 1})
	first.rows(t, "items", 1)[0].check(t, "limit", 1)
	b.eval(t, `document.querySelector('.promotions .rule').textContent="满20减3"`)
	c.call(t, "addons", result{"page_size": 1, "cursor": first["next_cursor"]}).check(t, "error.code", "stale_cursor")
	b.eval(t, `document.querySelector('.addons').setAttribute('aria-expanded','false')`)
	collapsed := c.call(t, "addons", nil)
	collapsed.rows(t, "items", 0)
	collapsed.check(t, "coverage", "unknown")
	site.set("/shop/index", menuStart+dish("sale", "豆干", "大份", "¥8", "")+menuEnd+offerFixture())
	b.mustOpen(t, site.url("/shop/index"))
	ambiguous := c.call(t, "addons", nil)
	ambiguous.check(t, "coverage", "partial")
	ambiguous.rows(t, "items", 3)[0].check(t, "item_ref", nil)
}

func TestShoppingOfferScope(t *testing.T) {
	site, b := startFake(t, "--disable-crashpad-for-testing")
	c := connectShopping(t, b)
	const path = "/shop/index"
	for _, tc := range []struct{ header, detail string }{
		{"仅限自取，不支持外送 ", "外送不可用"},
		{"不可外送 ", "配送除外"},
		{"自取专享 ", "不可配送"},
		{"<span>仅限自</span><span>取</span> ", "仅自取"},
		{"<span>仅限自</span><span>提</span> ", "仅自提"},
	} {
		body := strings.Replace(strings.Replace(offerFixture(), "再买0.10", tc.header+"再买0.10", 1), "仅自取", tc.detail, 1)
		site.set(path, body)
		b.mustOpen(t, site.url(path))
		rows := c.call(t, "promotions", nil).rows(t, "offers", 5)
		if rows[0]["mode"] == "delivery" || rows[2]["mode"] == "delivery" {
			t.Errorf("treated restricted offer as delivery: %v", tc)
		}
	}
	for _, name := range []string{"购买省钱卡", "开卡", "吃货卡", "会员套餐", "一键凑"} {
		body := strings.Replace(offerFixture(), "特惠豆干", name, 1) + cartHandlers
		site.set(path, body)
		b.mustOpen(t, site.url(path))
		item := c.call(t, "addons", nil).rows(t, "items", 3)[0]
		if ref := item["item_ref"]; ref != nil {
			p := c.call(t, "cart", nil)
			c.call(t, "cart_update", result{"cart_version": p["cart_version"], "targets": []result{qtyTarget(ref, 1)}})
		}
		if b.eval(t, "window.taps+clicked.length") != "0" {
			t.Errorf("clicked a paid service: %s", name)
		}
	}
}

func TestShoppingOfferCoverage(t *testing.T) {
	site, b := startFake(t, "--disable-crashpad-for-testing")
	c := connectShopping(t, b)
	const path = "/shop/index"
	site.set(path, strings.Replace(offerFixture(), fourLines, "", 1))
	b.mustOpen(t, site.url(path))
	b.eval(t, `document.querySelector('.promotions').hidden=true`)
	r := c.call(t, "addons", nil)
	r.check(t, "coverage", "complete")
	if !strings.Contains(fmt.Sprint(r["offer_missing"]), "rules_incomplete") {
		t.Error("lost offer coverage")
	}
	for _, js := range []string{`document.querySelector('.cart-count').textContent='5件'`, `document.querySelector('footer span').textContent='预估¥99'`} {
		a := c.call(t, "addons", result{"page_size": 1})
		b.eval(t, js)
		resp := c.call(t, "addons", result{"page_size": 1, "cursor": a["next_cursor"]})
		if resp.field("error.code") != "stale_cursor" {
			t.Errorf("stale page accepted: %s", js)
		}
	}
	site.set(path, menuStart+dish("rice", "套餐饭", "大份", "¥29.90", "")+offerFixture()+"</section>")
	b.mustOpen(t, site.url(path))
	c.call(t, "menu", nil).check(t, "coverage", "partial")
}
