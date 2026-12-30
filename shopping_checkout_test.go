package main

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"
)

func fiveItems() string {
	return strings.Replace(strings.Replace(fourLines,
		`data-sku-id="custard"><span class="name">蒸蛋</span><span class="quantity">1</span><span class="unit-price">¥4.50`,
		`data-sku-id="braised"><span class="name">卤鸡蛋</span><span class="quantity">1</span><span class="unit-price">¥2.50`, 1),
		`data-sku-id="tofu"><span class="name">豆干</span><span class="quantity">1</span><span class="unit-price">¥2`,
		`data-sku-id="sale"><span class="name">特惠豆干</span><span class="quantity">1</span><span class="unit-price">¥0.88`, 1) +
		`<li data-sku-id="ball"><span class="name">狮子头</span><span class="quantity">1</span><span class="unit-price">¥4</span></li>`
}

const checkoutPath = "/checkout/index"

func checkoutShop() string {
	return shopContext + deliveryMode + strings.Replace(cartHTML(5, fiveItems()), `<button>去结算`, `<button onclick="window.taps++; location.href='../checkout/index'">去结算`, 1) + `<script>window.taps=0</script>`
}

func feeRow(name, amount string) string {
	return `<li class="fee-row"><span class="fee-name">` + name + `</span><span class="fee-amount">` + amount + `</span></li>`
}

func checkoutFixture() string {
	return shopContext + deliveryMode + `<span class="delivery-time">2026-12-31 11:10–11:30</span>
 <div class="tableware" aria-required="true"><span class="selected">请选择</span></div>
 <div class="order-note"><span class="note-value">少油</span></div>
 <section class="order-items"><b class="item-count">共5件</b><ul>` + fiveItems() + `</ul></section>
 <ul class="fee-details" aria-expanded="true">` +
		feeRow("商品小计", "¥40.78") + feeRow("打包费", "¥3") +
		strings.Replace(feeRow("配送费", "¥0"), `<span class="fee-amount">`, `<del>¥1.60</del><span class="fee-amount">`, 1) +
		feeRow("店铺满减", "-¥8") + feeRow("红包", "-¥20") +
		`</ul>
 <aside class="card-offer" aria-checked="false">加2.90元买卡</aside>
 <b class="amount-due">¥15<span>.78</span></b>
 <footer><button onclick="window.danger++">提交<span>订单</span></button></footer>
 <script>window.danger=0;document.addEventListener("click",()=>window.danger++)</script>`
}

func (r result) includes(t *testing.T, path, key string) {
	t.Helper()
	keys, _ := r.field(path).([]any)
	if !slices.Contains(keys, any(key)) {
		t.Fatalf("missing %s in %s=%v", key, path, keys)
	}
}

func thursday() time.Time {
	return time.Date(2026, 12, 31, 0, 1, 0, 0, serviceZone)
}

func TestShoppingCheckout(t *testing.T) {
	site, b := startFake(t, "--disable-crashpad-for-testing")
	c := connectShoppingAt(t, b, thursday)
	if err := b.prefs.SaveOrderNote("少油"); err != nil {
		t.Fatal(err)
	}
	site.set("/shop/index", checkoutShop())
	site.set(checkoutPath, checkoutFixture())
	b.mustOpen(t, site.url("/shop/index"))
	cart := c.call(t, "cart", nil)
	before := site.requestCount()
	c.call(t, "checkout", nil).check(t, "error.code", "not_checkout")
	c.call(t, "checkout", result{"mode": "prepare", "expected_cart_version": "stale"}).check(t, "error.code", "cart_changed")
	if site.requestCount() != before || b.eval(t, "taps") != "0" {
		t.Fatal("unverified entry")
	}
	args := result{"mode": "prepare", "expected_cart_version": cart.ref(t, "cart_version")}
	r := c.call(t, "checkout", args)
	r.check(t, "navigation", "entered")
	if b.eval(t, "location.pathname") != fakeRoot+checkoutPath || site.requestCount() <= before {
		t.Fatal("entry did not reach checkout")
	}
	t.Logf("one prepare: 1 navigation; local HTTP requests including subresources: %d", site.requestCount()-before)
	r.check(t, "address_match", true)
	r.check(t, "cart_match", true)
	r.check(t, "bill.goods_fen", 4078)
	r.check(t, "bill.packaging_fen", 300)
	r.check(t, "bill.delivery_fen", 0)
	r.check(t, "bill.store_discount_fen", 800)
	r.check(t, "bill.voucher_fen", 2000)
	r.check(t, "bill.extras_fen", 0)
	r.check(t, "bill.difference_fen", 0)
	r.check(t, "bill.total_fen", 1578)
	r.check(t, "bill.card", "advertised")
	r.check(t, "bill.coverage", "complete")
	r.rows(t, "bill.lines", 5)
	r.check(t, "note", "matched")
	r.check(t, "ready_for_review", false)
	r.includes(t, "blockers", "tableware_required")
	if strings.Contains(fmt.Sprint(r), "602室") || strings.Contains(fmt.Sprint(r), "少油") {
		t.Fatal("raw personal data")
	}
	before = site.requestCount()
	c.call(t, "checkout", args).check(t, "navigation", "none")
	c.call(t, "checkout", nil).check(t, "checkout_version", r.ref(t, "checkout_version"))
	b.eval(t, `document.querySelector('.selected').textContent='无需餐具'`)
	ready := c.call(t, "checkout", nil)
	ready.check(t, "ready_for_review", true)
	ready.check(t, "delivery_time", "2026-12-31 11:10–11:30")
	if ready["checkout_version"] == r["checkout_version"] {
		t.Fatal("version did not change")
	}
	c.call(t, "compare", result{"quote_refs": []any{r.ref(t, "quote_ref"), ready.ref(t, "quote_ref")}}).rows(t, "results", 2)[0].check(t, "source", "checkout")
	b.eval(t, `document.querySelector('.fee-row:last-child').dataset.couponId='changed'`)
	c.call(t, "checkout", nil).check(t, "previous_quote_expired", true)
	b.eval(t, `document.querySelector('.delivery-time').textContent='2026-02-31 12:00–11:30'`)
	c.call(t, "checkout", nil).includes(t, "blockers", "delivery_unverified")
	b.eval(t, `document.querySelector('.note-value').textContent=''`)
	c.call(t, "checkout", nil).includes(t, "blockers", "note_unknown")
	b.eval(t, `Object.assign(document.querySelector('.note-value'),{className:'note-value placeholder',textContent:'未填写'})`)
	c.call(t, "checkout", nil).includes(t, "blockers", "note_missing")
	b.eval(t, `document.querySelector('.note-value').textContent='其他内容'`)
	conflict := c.call(t, "checkout", nil)
	conflict.includes(t, "blockers", "note_conflict")
	conflict.check(t, "ready_for_review", false)
	b.eval(t, `document.querySelector('.spec').textContent='小份'`)
	c.call(t, "checkout", nil).includes(t, "blockers", "items_changed")
	b.eval(t, `document.querySelector('.delivery-address').dataset.addressId="other"`)
	c.call(t, "checkout", nil).includes(t, "blockers", "address_changed")
	b.eval(t, `document.querySelector('header').dataset.shopId="south"`)
	c.call(t, "checkout", nil).includes(t, "blockers", "shop_changed")
	if site.requestCount() != before || b.eval(t, "danger") != "0" {
		t.Fatal("unexpected navigation or mutation")
	}
}

func TestShoppingCheckoutAmounts(t *testing.T) {
	site, b := startFake(t, "--disable-crashpad-for-testing")
	c := connectShopping(t, b)
	site.set(checkoutPath, checkoutFixture())
	b.mustOpen(t, site.url(checkoutPath))
	inspect := func() result { t.Helper(); return c.call(t, "checkout", nil) }
	before := site.requestCount()
	inspect().includes(t, "blockers", "cart_unverified")
	b.eval(t, `document.querySelector('.fee-details').insertAdjacentHTML('beforeend','`+feeRow("商品到手合计", "¥12.78")+`')`)
	r := inspect()
	r.check(t, "bill.calculated_fen", 1578)
	r.check(t, "bill.coverage", "complete")
	b.eval(t, `document.querySelector('.fee-row').remove()`)
	r = inspect()
	r.check(t, "bill.basis", "net")
	r.check(t, "bill.calculated_fen", 1578)
	b.eval(t, `document.querySelector('.card-offer').setAttribute("aria-checked",true)`)
	inspect().includes(t, "blockers", "fees_unverified")
	b.eval(t, `(()=>{document.querySelector('.fee-details').insertAdjacentHTML('beforeend','`+feeRow("购卡费用", "¥2.90")+`');document.querySelector('.amount-due').textContent="¥18.68"})()`)
	r = inspect()
	r.check(t, "bill.extras_fen", 290)
	r.check(t, "bill.card", "charged")
	r.check(t, "bill.calculated_fen", 1868)
	r.check(t, "bill.difference_fen", 0)
	b.eval(t, `document.querySelector('.amount-due').textContent="¥18.69"`)
	r = inspect()
	r.check(t, "bill.difference_fen", 1)
	r.includes(t, "blockers", "unbalanced")
	r.check(t, "quote_ref", nil)
	b.eval(t, `document.querySelector('.fee-details').setAttribute('aria-expanded','false')`)
	r = inspect()
	r.includes(t, "blockers", "fees_unverified")
	r.check(t, "bill.calculated_fen", nil)
	if site.requestCount() != before || b.eval(t, "danger") != "0" {
		t.Fatal("inspect modified page")
	}
}

func TestShoppingCheckoutEntryGuard(t *testing.T) {
	site, b := startFake(t, "--disable-crashpad-for-testing")
	c := connectShopping(t, b)
	site.set("/shop/index", strings.Replace(checkoutShop(), `<button onclick="window.taps++; location.href='../checkout/index'">`, `<button onclick="window.taps++">`, 1))
	b.mustOpen(t, site.url("/shop/index"))
	cart := c.call(t, "cart", nil)
	args := result{"mode": "prepare", "expected_cart_version": cart.ref(t, "cart_version")}
	b.eval(t, `document.querySelector('button').setAttribute('aria-label','提 交 订 单')`)
	c.call(t, "checkout", args).check(t, "error.code", "human_confirmation_required")
	b.eval(t, `document.querySelector('button').setAttribute('aria-label','购买月卡')`)
	c.call(t, "checkout", args).check(t, "error.code", "human_confirmation_required")
	if b.eval(t, "taps") != "0" {
		t.Fatal("submitted")
	}
	b.eval(t, `document.querySelector('button').removeAttribute('aria-label')`)
	b.eval(t, `document.body.insertAdjacentHTML('beforeend','<span id="offer">购买月卡</span>')`)
	for _, attr := range []string{"aria-labelledby", "aria-describedby"} {
		b.eval(t, `document.querySelector('button').setAttribute('`+attr+`','offer')`)
		c.call(t, "checkout", args).check(t, "error.code", "human_confirmation_required")
		b.eval(t, `document.querySelector('button').removeAttribute('`+attr+`')`)
	}
	b.eval(t, `document.querySelector('button').id='go'`)
	b.eval(t, `document.body.insertAdjacentHTML('beforeend','<label for="go">购买月卡</label>')`)
	c.call(t, "checkout", args).check(t, "error.code", "human_confirmation_required")
	if b.eval(t, "taps") != "0" {
		t.Fatal("clicked through a linked label")
	}
	b.eval(t, `document.querySelector('label').remove()`)
	c.call(t, "checkout", args).check(t, "error.code", "reconcile_required")
	c.call(t, "checkout", args).check(t, "error.code", "reconcile_required")
	if b.eval(t, "taps") != "1" {
		t.Fatal("replayed uncertain navigation")
	}
}

func TestShoppingCheckoutStale(t *testing.T) {
	site, b := startFake(t, "--disable-crashpad-for-testing")
	c := connectShopping(t, b)
	site.set("/shop/index", checkoutShop())
	site.set(checkoutPath, strings.Replace(strings.Replace(checkoutFixture(), "请选择", "无需餐具", 1), "2026-12-31 11:10–11:30", "尽快送达", 1))
	b.mustOpen(t, site.url("/shop/index"))
	c.call(t, "cart", nil).ref(t, "cart_version")
	b.mustOpen(t, site.url(checkoutPath))
	inspect := func() result { return c.call(t, "checkout", nil) }
	first := inspect()
	first.check(t, "ready_for_review", true)
	old := func(r result) {
		quoted := c.call(t, "compare", result{"quote_refs": []any{r.ref(t, "quote_ref")}}).rows(t, "results", 1)[0]
		if !strings.Contains(fmt.Sprint(quoted["unverified"]), "historical_snapshot") {
			t.Error("old quote still current")
		}
	}
	b.eval(t, `document.querySelector('.fee-row:last-child').dataset.couponId='different'`)
	next := inspect()
	old(first)
	b.eval(t, `document.querySelector('.amount-due').setAttribute('aria-busy','true')`)
	if x := inspect(); x["ready_for_review"] != false || x["quote_ref"] != nil || x.field("bill.total_fen") != nil {
		t.Error("busy total")
	}
	old(next)
	b.eval(t, `document.querySelector('.amount-due').removeAttribute('aria-busy')`)
	b.eval(t, `document.querySelector('.amount-due').classList.add('load-error')`)
	if inspect()["ready_for_review"] != false {
		t.Error("failed total")
	}
	b.eval(t, `document.querySelector('.amount-due').classList.remove('load-error')`)
	b.eval(t, `document.querySelector('.delivery-time').textContent='2020-01-01 11:10–11:30'`)
	stale := inspect()
	if stale["ready_for_review"] != false {
		t.Error("past slot")
	}
	b.eval(t, `document.querySelector('.amount-due').textContent='¥20'`)
	inspect().includes(t, "blockers", "unbalanced")
	old(stale)
}
