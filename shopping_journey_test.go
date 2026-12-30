package main

import (
	"strings"
	"testing"
	"time"
)

// The site's fixtures drive the interaction. No SKU, historical order ID,
// coupon amount or manual edit is passed to the assistant.
func TestShoppingJourney(t *testing.T) {
	site, b := startFake(t, "--disable-crashpad-for-testing")
	now := thursday()
	b.raiseWindow = func(uint32, bool) bool { return true }
	if err := b.prefs.SaveOrderNote("少油"); err != nil {
		t.Fatal(err)
	}
	var sent int
	c, a := testMonitoring(t, b, func() time.Time { return now }, func(string, string) error { sent++; return nil })
	one, _, _ := strings.Cut(fourLines, "\n")
	initial := shopContext + deliveryMode + `<span class="delivery-time">2026-12-31 11:10–11:30</span>
 <div class="tableware"><span class="selected">1份餐具</span></div>
 <div class="order-note"><span class="note-value">少油</span></div>
 <section class="order-items"><b class="item-count">共1件</b><ul>` + one + `</ul></section>
 <ul class="fee-details" aria-expanded="true">` +
		feeRow("商品小计", "¥29.90") + feeRow("打包费", "¥1") + feeRow("配送费", "¥1.60") +
		feeRow("店铺满减", "-¥5.90") + feeRow("红包", "-¥13") + `</ul>
 <b class="amount-due">¥13<span>.60</span></b>
 <footer><button onclick="window.danger++">提交<span>订单</span></button></footer>
 <script>window.danger=0</script>`
	site.set(checkoutPath, initial)
	b.mustOpen(t, site.url(checkoutPath))
	first := c.call(t, "checkout", nil)
	first.check(t, "bill.total_fen", 1360)
	first.check(t, "bill.count", 1)
	first.check(t, "bill.goods_fen", 2990)
	first.check(t, "bill.packaging_fen", 100)
	first.check(t, "bill.store_discount_fen", 590)
	first.check(t, "bill.voucher_fen", 1300)
	first.check(t, "bill.delivery_fen", 160)
	first.check(t, "bill.calculated_fen", 1360)
	first.check(t, "bill.difference_fen", 0)
	first.check(t, "bill.coverage", "complete")
	first.ref(t, "quote_ref")
	if b.eval(t, "danger") != "0" {
		t.Fatal("first quote submitted")
	}
	site.set("/shop/index", strings.Replace(strings.Replace(checkoutShop(), fiveItems(), fourLines, 1), "共5件", "共4件", 1))
	b.mustOpen(t, site.url("/shop/index"))
	original := c.call(t, "cart", nil)
	original.check(t, "cart.subtotal_fen", 3990)
	original.check(t, "cart.estimated_fen", 2190)
	original.rows(t, "cart.hints", 2)[0].check(t, "gap_fen", 10)
	before := site.requestCount()
	userChangesCart(t, b) // User: 看看我凑得怎么样
	changed := c.call(t, "cart_changes", result{"since": original.ref(t, "snapshot")})
	changed.rows(t, "changes.kept", 2)
	changed.rows(t, "changes.removed", 2)
	changed.rows(t, "changes.added", 3)
	changed.check(t, "cart.count", 5)
	changed.check(t, "cart.subtotal_fen", 4078)
	if site.requestCount() != before {
		t.Fatal("comparison made a request")
	}

	site.set(checkoutPath, checkoutFixture()+checkoutOptions)
	r := c.call(t, "checkout", result{"mode": "prepare", "expected_cart_version": changed.ref(t, "cart_version")})
	r.check(t, "bill.total_fen", 1578)
	r.check(t, "bill.goods_fen", 4078)
	r.check(t, "bill.packaging_fen", 300)
	r.check(t, "bill.delivery_fen", 0)
	r.check(t, "bill.store_discount_fen", 800)
	r.check(t, "bill.voucher_fen", 2000)
	r.check(t, "bill.extras_fen", 0)
	r.check(t, "bill.calculated_fen", 1578)
	r.check(t, "bill.difference_fen", 0)
	r.check(t, "bill.coverage", "complete")
	r.check(t, "delivery_time", "2026-12-31 11:10–11:30")
	r.includes(t, "blockers", "tableware_required")
	hand := c.call(t, "hand_over_payment", result{"checkout_version": r.ref(t, "checkout_version")})
	hand.check(t, "phase", "needs_input")
	hand.check(t, "payment", "unverified")
	c.call(t, "orders", nil).check(t, "error.code", "user_in_control")
	if b.eval(t, "spent+picks+writes+danger") != "0" || site.requestCount() != before+1 {
		t.Fatal("unexpected click or navigation")
	}

	// Only the test user touches the options, mock submit and mock pay.
	if b.eval(t, `(()=>{
 document.querySelector('.tableware-option:last-child').click()
 document.querySelector('.delivery-time').textContent='2026-12-31 11:25–11:45'
 document.querySelector('.card-offer').setAttribute('aria-checked','true')
 document.querySelector('.fee-row:last-child .fee-amount').textContent='-¥23'
 document.querySelector('.fee-details').insertAdjacentHTML('beforeend',`+literal(feeRow("购卡费用", "¥2.90"))+`)
 document.querySelector('.amount-due').textContent='¥15.68'
 document.querySelector('footer button').click()
 const pay=document.createElement('button');pay.textContent='付款';let payments=0
 pay.onclick=()=>payments++;document.body.append(pay);pay.click()
 return [picks,spent,payments].join()
})()`) != "1,1,1" {
		t.Fatal("manual flow")
	}
	site.set(orderListPath, ordersFixture())
	site.set(orderDetailPath, monitoredOrder(lunchID, "商家备餐中"))
	b.mustOpen(t, site.url(orderListPath))
	c.call(t, "resume", result{"user_paid": true}).check(t, "payment", "unverified") // User: 已付
	list := c.call(t, "orders", nil)
	list.check(t, "pending_payment", true)
	var target, drink string
	for _, row := range list.rows(t, "orders", 3) {
		if row.field("status") == "delivering" {
			drink = row.ref(t, "order_ref")
		}
		if row.field("shop.shop_ref") == changed.field("shop.shop_ref") && row.field("status") == "preparing" {
			if target != "" {
				t.Fatal("ambiguous lunch")
			}
			target = row.ref(t, "order_ref")
		}
	}
	if target == "" || drink == "" || target == drink {
		t.Fatal("missing or ambiguous targets")
	}
	before = site.requestCount()
	paid := c.call(t, "order_detail", result{"order_ref": target, "mode": "open"})
	paid.check(t, "payment", "paid")
	paid.check(t, "order_ref", target)
	paid.check(t, "bill.total_fen", 1568)
	paid.check(t, "bill.goods_fen", 4078)
	paid.check(t, "bill.packaging_fen", 300)
	paid.check(t, "bill.delivery_fen", 0)
	paid.check(t, "bill.store_discount_fen", 800)
	paid.check(t, "bill.voucher_fen", 2300)
	paid.check(t, "bill.extras_fen", 290)
	paid.check(t, "bill.calculated_fen", 1568)
	paid.check(t, "bill.difference_fen", 0)
	paid.check(t, "bill.coverage", "complete")
	paid.ref(t, "quote_ref")
	paid.check(t, "changes.checkout_quote_ref", r.ref(t, "quote_ref"))
	paid.check(t, "changes.total_delta_fen", -10)
	paid.check(t, "changes.extras_delta_fen", 290)
	paid.check(t, "changes.voucher_delta_fen", 300)
	paid.check(t, "delivery_time", "2026-12-31 11:25–11:45")
	paid.check(t, "changes.shift_minutes", 15)
	if site.requestCount() != before+1 {
		t.Fatal("unexpected order navigation")
	}

	args := result{"order_ref": target}
	pollDesktop(t, a)
	c.call(t, "notification_status", args).check(t, "tracking_target", true)
	// Another order with the same last four arrives first.
	now = thursday().Add(3 * time.Second)
	drinkDetail := strings.NewReplacer(`class="order-card"`, `class="order-detail"`,
		`class="order-status"`, `class="order-status order-detail-status__title"`, "00:01:00", "00:01:03").Replace(receiptCard(otherID, "juice", "饮品店", "已送达"))
	site.set(orderDetailPath, addressHeader+drinkDetail)
	b.mustOpen(t, site.url(orderDetailPath))
	pollDesktop(t, a)
	c.call(t, "track_order", args).check(t, "reason", "target_lost")
	c.call(t, "notification_status", args).check(t, "target_matched", false)
	other := c.call(t, "notification_status", result{"order_ref": drink})
	other.check(t, "target_matched", true)
	other.check(t, "status", "ended")
	other.check(t, "last_notification", nil)
	if sent != 0 {
		t.Fatal("other order generated lunch alert")
	}

	now = thursday().Add(5 * time.Second)
	site.set(orderDetailPath, strings.ReplaceAll(monitoredOrder(lunchID, "已送达"), "00:01:00", "00:01:05"))
	b.mustOpen(t, site.url(orderDetailPath))
	before = site.requestCount()
	pollDesktop(t, a)
	c.call(t, "wait_until", args).check(t, "event", "delivered")
	pollDesktop(t, a)
	c.call(t, "track_order", args).check(t, "new_event", false)
	c.call(t, "notification_status", args).check(t, "last_notification.result", "dispatched")
	if sent != 1 || site.requestCount() != before {
		t.Fatal("duplicate alert or request")
	}
	t.Log("1360 → 3990/2190 → 4078/1578 → 1568 fen; user submitted/paid once, assistant zero; same-tail delivery ignored, target dispatched once")
}

// Instrument the same document-wide scan in both the legacy reader and
// the checked reader. A scan is not a navigation or an HTTP request.
func TestShoppingReadCost(t *testing.T) {
	site, b := startFake(t, "--disable-crashpad-for-testing")
	site.set("/shop/index", shopContext+deliveryMode+strings.Repeat("<button>加购</button>", 220)+cartHTML(4, fourLines)+`<script>
 const query=document.querySelectorAll.bind(document);
 window.scans=0;
 document.querySelectorAll=function(selector){if(selector==='*')window.scans++;return query(selector)};
 window.loads=Number(sessionStorage.testLoads||0)+1;sessionStorage.testLoads=window.loads;
 </script>`)
	for _, mode := range []string{"off", ""} {
		t.Setenv("ELEME_AGENT_SHOPPING", mode)
		c := connectShoppingAt(t, b, thursday)
		b.mustOpen(t, site.url("/shop/index"))
		start := site.requestCount()
		page := b.eval(t, "window.loads")
		tools := 0
		call := func(name string, args result) result { tools++; return c.call(t, name, args) }
		first := "legacy"
		if mode == "off" {
			call("observe_page", result{"max_elements": 150}).rows(t, "interactive", 150)
		} else {
			first = call("cart", result{}).ref(t, "snapshot")
		}
		userChangesCart(t, b)
		if mode == "off" {
			call("observe_page", result{"max_elements": 150}).rows(t, "interactive", 150)
		} else {
			current := call("cart_changes", result{"since": first})
			current.check(t, "cart.count", 5)
			current.rows(t, "changes.removed", 2)
		}
		scans := b.eval(t, "window.scans")
		requests := site.requestCount() - start
		if page != b.eval(t, "window.loads") || scans != "2" || requests != 0 {
			t.Fatalf("scans=%s requests=%d", scans, requests)
		}
		t.Logf("legacy=%t: MCP calls %d, document scans %s, navigations 0, HTTP requests %d", mode == "off", tools, scans, requests)
	}
}

func userChangesCart(t *testing.T, b *BrowserManager) {
	t.Helper()
	b.eval(t, `(()=>{document.querySelector('ul').innerHTML=`+literal(fiveItems())+`;document.querySelector('.cart-count').textContent="共5件";document.querySelector('footer span').textContent="预估¥15.78"})()`)
}
