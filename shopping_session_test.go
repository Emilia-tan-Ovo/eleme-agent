package main

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

const addressHeader = `<div class="current-account" data-account-id="current">已登录</div>
<div class="delivery-address" data-address-id="a1"><span class="address-alias">家</span><span>样例街908号602室</span></div>`
const shopContext = addressHeader + shopHeading

func (r result) ref(t *testing.T, path string) string {
	t.Helper()
	s, _ := r.field(path).(string)
	if s == "" {
		t.Fatalf("missing %s", path)
	}
	return s
}

func TestShoppingChanges(t *testing.T) {
	site, b := startFake(t, "--disable-crashpad-for-testing")
	c := connectShopping(t, b)
	const path = "/shop/index"
	open := func(body string) { t.Helper(); site.set(path, body); b.mustOpen(t, site.url(path)) }
	open(shopContext + cartHTML(4, fourLines))
	start := c.call(t, "status", nil)
	start.check(t, "address.alias", "家")
	start.check(t, "control", "unknown")
	start.check(t, "page_kind", "restaurant")
	if strings.Contains(fmt.Sprint(start), "602室") {
		t.Fatal("raw address")
	}
	previous := result{"since": start.ref(t, "snapshot")}
	repeated := c.call(t, "changes", previous)
	repeated.check(t, "changes.comparable", true)
	repeated.check(t, "changes.changed", false)
	repeated.check(t, "cart_version", start.ref(t, "cart_version"))
	b.eval(t, `document.querySelector('ul').prepend(document.querySelector('li:last-child'))`)
	sorted := c.call(t, "cart_changes", previous)
	sorted.check(t, "changes.changed", false)
	sorted.check(t, "cart_version", start.ref(t, "cart_version"))
	before := site.requestCount()
	b.eval(t, `(()=>{
   const items=document.querySelector('ul')
   const change=(from,id,name,price)=>{
     const row=items.querySelector('[data-sku-id="'+from+'"]')
     row.dataset.skuId=id;row.querySelector('.name').textContent=name;row.querySelector('.unit-price').textContent=price
   }
   change('tofu','sale','特惠豆干','¥0.88')
   change('custard','braised','卤鸡蛋','¥2.50')
   items.append(items.firstElementChild.cloneNode(true))
   change('sale','ball','狮子头','¥4')
   document.querySelector('.cart-count').textContent='5件'
   document.querySelector('footer span').textContent='预估¥15.78'
 })()`)
	after := c.call(t, "cart_changes", previous)
	after.check(t, "cart.count", 5)
	after.check(t, "cart.subtotal_fen", 4078)
	after.check(t, "changes.comparable", true)
	after.rows(t, "changes.kept", 2)
	removed := after.rows(t, "changes.removed", 2)
	added := after.rows(t, "changes.added", 3)
	if !strings.Contains(fmt.Sprint(removed), "豆干") || !strings.Contains(fmt.Sprint(added), "特惠豆干") {
		t.Fatal("lost SKU identity")
	}
	after.check(t, "changes.estimate_delta_fen", -612)
	if site.requestCount() != before {
		t.Fatal("diff caused a request")
	}
	b.eval(t, `(document.querySelector('.quantity').textContent=2,document.querySelector('.cart-count').textContent='6件')`)
	c.call(t, "changes", result{"since": after["snapshot"]}).rows(t, "changes.quantity", 1)
	for _, tc := range []struct{ from, to, why string }{
		{`data-shop-id="north"`, `data-shop-id="south"`, "shop_changed"},
		{`data-address-id="a1"`, `data-address-id="a2"`, "address_changed"},
		{"602室", "603室", "address_changed"},
		{`data-account-id="current"`, `data-account-id="next"`, "session_invalidated"},
	} {
		open(strings.Replace(shopContext, tc.from, tc.to, 1) + cartHTML(4, fourLines))
		before := site.requestCount()
		r := c.call(t, "changes", previous)
		r.check(t, "changes.comparable", false)
		r.check(t, "changes.reason", tc.why)
		if r.ref(t, "snapshot") == start["snapshot"] || site.requestCount() != before {
			t.Fatal("missing new baseline or unexpected request")
		}
	}
	c.call(t, "changes", nil).check(t, "changes.reason", "no_baseline")
	connectShopping(t, b).call(t, "changes", previous).check(t, "changes.reason", "session_invalidated")
	open(shopContext + cartHTML(5, fourLines))
	partial := c.call(t, "cart", nil)
	c.call(t, "cart_changes", result{"since": partial["snapshot"]}).check(t, "changes.reason", "incomplete_cart")
	open(shopContext + cartHTML(4, fourLines))
	baseline := c.call(t, "cart", nil)
	site.set("/login/index", `<input type="password">`)
	b.mustOpen(t, site.url("/login/index"))
	c.call(t, "status", nil).check(t, "login_required", true)
	c.call(t, "cart", nil).check(t, "error.code", "human_confirmation_required")
	open(shopContext + cartHTML(4, fourLines))
	c.call(t, "changes", result{"since": baseline["snapshot"]}).check(t, "changes.reason", "session_invalidated")
	noID := strings.ReplaceAll(shopContext, `data-account-id="current"`, "")
	open(noID + cartHTML(4, fourLines))
	unbound := c.call(t, "status", nil)
	unbound.check(t, "login_required", nil)
	unbound.check(t, "cart_version", nil)
	open(shopContext + cartHTML(4, fourLines))
	base := c.call(t, "cart", nil)
	b.eval(t, `document.querySelector('.unit-price').textContent="¥30"`)
	c.call(t, "cart_changes", result{"since": base["snapshot"]}).rows(t, "changes.prices", 1)[0].check(t, "after_fen", 3000)
	b.eval(t, `document.querySelector('[data-sku-id=rice]').removeAttribute('data-sku-id')`)
	ambiguous := c.call(t, "cart_changes", result{"since": base["snapshot"]})
	ambiguous.check(t, "changes.reason", "incomplete_cart")
	ambiguous.check(t, "cart_version", nil)
}

func TestShoppingIdentityEvidence(t *testing.T) {
	site, b := startFake(t, "--disable-crashpad-for-testing")
	c := connectShopping(t, b)
	const path = "/shop/index"
	for _, tc := range []struct{ name, body string }{
		{"reviewer", strings.Replace(shopContext, `<div class="current-account" data-account-id="current">已登录</div>`, `<article data-account-id="reviewer">评价</article>`, 1) + cartHTML(4, fourLines)},
		{"inherited", shopContext + strings.Replace(cartHTML(4, strings.ReplaceAll(fourLines, "data-sku-id", "data-unused")), "<ul ", `<ul data-sku-id="same" `, 1)},
		{"reused", shopContext + cartHTML(4, strings.Replace(fourLines, `data-sku-id="egg"`, `data-sku-id="rice"`, 1))},
	} {
		t.Run(tc.name, func(t *testing.T) {
			site.set(path, tc.body)
			b.mustOpen(t, site.url(path))
			r := c.call(t, "status", nil)
			if tc.name == "reviewer" {
				r.check(t, "login_required", nil)
			}
			r.check(t, "cart_version", nil)
			c.call(t, "changes", result{"since": r["snapshot"]}).check(t, "changes.comparable", false)
		})
	}
}

func TestShoppingExpired(t *testing.T) {
	now := time.Now()
	s := shopping{shoppingMemory: shoppingMemory{history: []*shoppingPage{{Snapshot: "then", Captured: now.Add(-16 * time.Minute)}}}}
	if d := s.compareCart(&shoppingPage{Captured: now}, "then"); d.Comparable || d.Reason != "expired" {
		t.Fatalf("%+v", d)
	}
}
