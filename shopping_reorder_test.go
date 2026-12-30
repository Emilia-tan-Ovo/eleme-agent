package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func historyCard(id, shop string) string {
	// Two entries can have exactly the same title. The rendered reorder
	// panel shows the destination cart, not the original order quantity.
	card := receiptCard(id, shop, "小馆（北店）", "已送达")
	items := strings.Split(fourLines, "\n")[0]
	panel := fmt.Sprintf(`<section class="order-items"><b class="item-count">共1件</b><ul>%s</ul></section>
 <span class="amount-paid">¥14.30</span>
 <section class="reorder-panel" data-shop-id="%s" data-address-id="a1">
   <span class="reorder-effect">仅加入购物车</span><span class="reorder-stock">全部可售</span>
   <div class="existing-cart"><b class="cart-count">共0件</b>购物车为空</div>
   <button type="button" class="reorder-btn" onclick="again(this)">再买一单</button>
 </section>`, items, shop)
	return strings.Replace(card, "</article>", panel+"</article>", 1)
}

func reorderList() string {
	return addressHeader + `<style>article{font-size:11px;line-height:14px}ul{margin:0}button{height:24px}</style>
 <div class="order-list">` + historyCard(otherID, "south") + historyCard(lunchID, "north") +
		`<span class="list-end">没有更多了</span></div>
 <script>window.taps=window.danger=0;
 function again(el){window.taps++;window.name=String(taps);location.href='../shop/'+el.closest('section').dataset.shopId}</script>`
}

func restoredShop() string {
	lines := strings.Replace(strings.Split(fourLines, "\n")[0], "¥29.90", "¥30.90", 1)
	return shopContext + deliveryMode + cartHTML(1, lines)
}

func TestShoppingReorder(t *testing.T) {
	site, b := startFake(t, "--disable-crashpad-for-testing")
	c := connectShoppingAt(t, b, thursday)
	site.set(orderListPath, reorderList())
	site.set("/shop/north", restoredShop())
	b.mustOpen(t, site.url(orderListPath))
	before := site.requestCount()
	rows := c.call(t, "history", nil).rows(t, "orders", 2)
	north := rows[1].ref(t, "order_ref")
	b.eval(t, `document.querySelector('.order-list').prepend(document.querySelectorAll('article')[1])`)
	args := result{"order_ref": north}
	r := c.call(t, "reorder", args)
	r.check(t, "status", "verified")
	r.check(t, "order_ref", north)
	r.check(t, "previous_paid_fen", 1430)
	r.check(t, "original_subtotal_fen", 2990)
	r.check(t, "cart.subtotal_fen", 3090)
	r.check(t, "subtotal_delta_fen", 100)
	r.check(t, "cart.estimated_fen", 2190)
	r.check(t, "before_count", 0)
	r.check(t, "matches_items", true)
	line := r.rows(t, "cart.lines", 1)[0]
	line.check(t, "spec", "大份")
	line.check(t, "quantity", 1)
	c.call(t, "reorder", args).check(t, "status", "unchanged")
	if b.eval(t, "location.pathname") != fakeRoot+"/shop/north" || site.requestCount() != before+1 || b.eval(t, "window.name") != "1" {
		t.Fatal("unexpected requests or visits")
	}
	b.mustOpen(t, site.url(orderListPath))
	c.call(t, "reorder", args).check(t, "reason", "already_attempted")
	if b.eval(t, "taps") != "0" {
		t.Fatal("duplicated reorder after return")
	}
}

func TestShoppingReorderGuard(t *testing.T) {
	site, b := startFake(t, "--disable-crashpad-for-testing")
	const setup = `(()=>{const row=document.querySelectorAll('article')[1],panel=row.querySelector('.reorder-panel'),button=panel.querySelector('button'),cart=panel.querySelector('.existing-cart');button.onclick=()=>window.danger++;`
	for _, tc := range []struct{ name, script, reason string }{
		{"unpaid", `document.querySelector('.order-list').prepend(Object.assign(document.createElement('div'),{innerHTML:` + literal(receiptCard(unpaidID, "north", "小馆（北店）", "待支付")) + `}));`, "pending_payment"},
		{"loaded_only", `document.querySelector('.list-end').remove();`, "pending_unverified"},
		{"missing", `button.remove();`, "entry_unavailable"},
		{"wrong_address", `panel.dataset.addressId='a2';`, "address_changed"},
		{"different_cart_address", `cart.dataset.addressId='a2';`, "address_changed"},
		{"ambiguous_store_cart", `document.body.insertAdjacentHTML('beforeend','<footer class="cart-bar"><b class="cart-count">共2件</b></footer>');`, "cart_unverified"},
		{"pickup_only", `panel.insertAdjacentHTML('beforeend','仅支持自取');`, "effect_unverified"},
		{"paid_extra", `panel.insertAdjacentHTML('beforeend','同时加购省<span>钱卡</span> ¥2.90');`, "effect_unverified"},
		{"unknown_extra", `panel.insertAdjacentHTML('beforeend','附赠保温袋');`, "effect_unverified"},
		{"editable_extra", `panel.insertAdjacentHTML('beforeend','<div contenteditable="true">同时加购省钱卡</div>');`, "effect_unverified"},
		{"two_footers", `document.body.insertAdjacentHTML('beforeend','<footer>说明</footer><footer>购物车共2件</footer>');`, "cart_unverified"},
		{"portions", `document.body.insertAdjacentHTML('beforeend','<footer data-shop-id="north"><b aria-label="商品件数">共2份</b></footer>');`, "cart_unverified"},
		{"bare_fallback", `document.body.insertAdjacentHTML('beforeend','<footer>共2份</footer>');`, "cart_unverified"},
		{"other_fee_icon", `panel.insertAdjacentHTML('beforeend','<img width="14" height="14" alt="另购省钱卡">');`, "effect_unverified"},
		{"fallback_footer", `document.body.insertAdjacentHTML('beforeend','<footer><b class="cart-count">共2件</b></footer>');`, "cart_unverified"},
		{"second_drawer", `document.body.insertAdjacentHTML('beforeend','<div class="cart-list">已选</div><div class="cart-list">已选</div>');`, "cart_unverified"},
		{"other_panel", `document.querySelectorAll('article')[0].querySelectorAll('[data-shop-id]').forEach(n=>n.dataset.shopId="north");document.querySelector('.existing-cart').innerHTML='<b class="cart-count">共1件</b>荷包蛋';`, "cart_unverified"},
		{"unverified_stock", `panel.querySelector('.reorder-stock').remove();`, "availability_unverified"},
		{"sold_out", `row.querySelector('li').className='sold-out';`, "unavailable_item"},
		{"cart_exists", `cart.innerHTML='<b class="cart-count">共1件</b>荷包蛋';`, "existing_cart"},
		{"conflicting_cart", `cart.insertAdjacentHTML('beforeend','<ul><li>荷包蛋</li></ul>');`, "cart_unverified"},
		{"cart_missing", `cart.remove();`, "cart_unverified"},
		{"ambiguous_spec", `row.querySelector('li').insertAdjacentHTML('beforeend','<b class="spec">中份</b>');`, "items_unverified"},
		{"dangerous_label", `button.innerHTML='再买一单<span aria-hidden="true">并付款</span>';`, "entry_unavailable"},
		{"charge", `panel.insertAdjacentHTML('beforeend','开<span>通</span>会员');`, "effect_unverified"},
		{"not_just_cart", `panel.querySelector('.reorder-effect').remove();`, "effect_unverified"},
		{"covered", `document.body.insertAdjacentHTML('beforeend','<div style="position:fixed;inset:0;z-index:100">提交订单</div>');`, "entry_unavailable"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := connectShoppingAt(t, b, thursday)
			site.set(orderListPath, reorderList())
			b.mustOpen(t, site.url(orderListPath))
			before := site.requestCount()
			ref := c.call(t, "history", nil).rows(t, "orders", 2)[1].ref(t, "order_ref")
			b.eval(t, setup+tc.script+`})()`)
			r := c.call(t, "reorder", result{"order_ref": ref})
			r.check(t, "status", "not_attempted")
			r.check(t, "reason", tc.reason)
			if site.requestCount() != before || b.eval(t, "danger+taps") != "0" {
				t.Fatal("changed the cart")
			}
		})
	}
}

func TestShoppingReorderReconcile(t *testing.T) {
	site, b := startFake(t, "--disable-crashpad-for-testing")
	for _, tc := range []struct{ name, shop, why string }{
		{"changed_spec", strings.Replace(restoredShop(), "大份", "小份", 1), "items_changed"},
		{"unavailable_after", restoredShop() + `<div class="sold-out">有商品已下架</div>`, "unavailable_item"},
		{"different_branch", strings.Replace(restoredShop(), "north", "south", 1), "destination_changed"},
		{"incomplete", shopContext + deliveryMode, "cart_unverified"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := connectShoppingAt(t, b, thursday)
			site.set(orderListPath, reorderList())
			site.set("/shop/north", tc.shop)
			b.mustOpen(t, site.url(orderListPath))
			before := site.requestCount()
			arg := result{"order_ref": c.call(t, "history", nil).rows(t, "orders", 2)[1].ref(t, "order_ref")}
			r := c.call(t, "reorder", arg)
			r.check(t, "reason", tc.why)
			r.check(t, "status", "conflict")
			if tc.name == "changed_spec" {
				r.check(t, "matches_items", false)
				r.rows(t, "original", 1)[0].check(t, "spec", "大份")
				r.rows(t, "cart.lines", 1)[0].check(t, "spec", "小份")
			}
			c.call(t, "reorder", arg).check(t, "reason", "already_attempted")
			if site.requestCount() != before+1 || b.eval(t, "window.name") != "1" {
				t.Fatal("replayed or reversed the action")
			}
		})
	}
}

func TestShoppingReorderUnknown(t *testing.T) {
	site, b := startFake(t, "--disable-crashpad-for-testing")
	c := connectShoppingAt(t, b, thursday)
	site.set(orderListPath, strings.Replace(reorderList(), `location.href='../shop/'+el.closest('section').dataset.shopId`, `document.querySelector('.order-list').setAttribute('aria-busy','true')`, 1))
	b.mustOpen(t, site.url(orderListPath))
	before := site.requestCount()
	arg := result{"order_ref": c.call(t, "history", nil).rows(t, "orders", 2)[1].ref(t, "order_ref")}
	r := c.call(t, "reorder", arg)
	r.check(t, "status", "unknown")
	r.check(t, "reason", "reconcile_required")
	b.eval(t, `document.querySelector('.order-list').removeAttribute('aria-busy')`)
	c.call(t, "reorder", arg).check(t, "reason", "already_attempted")
	if site.requestCount() != before || b.eval(t, "taps") != "1" {
		t.Fatal("replayed or navigated")
	}
}

func TestShoppingReorderDisconnected(t *testing.T) {
	site, b := startFake(t, "--disable-crashpad-for-testing")
	c := connectShoppingAt(t, b, thursday)
	original := b.chrome
	events := make(chan string, 4)
	receiver := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", site.server.URL)
		events <- r.URL.Path
		_ = original.Process.Kill()
	}))
	defer receiver.Close()
	signal := `const x=new XMLHttpRequest();x.open('GET',` + literal(receiver.URL) + `+'/'+el.closest('section').dataset.shopId,false);x.send();`
	site.set(orderListPath, strings.Replace(reorderList(), `location.href='../shop/'+el.closest('section').dataset.shopId`, signal, 1))
	b.mustOpen(t, site.url(orderListPath))
	arg := result{"order_ref": c.call(t, "history", nil).rows(t, "orders", 2)[1].ref(t, "order_ref")}
	c.call(t, "reorder", arg).check(t, "status", "unknown")
	if len(events) != 1 || <-events != "/north" {
		t.Fatal("wrong dispatch")
	}
	c.call(t, "cart", nil).check(t, "error.code", "page_unavailable")
	if b.chrome != original {
		t.Fatal("reopened after disconnect")
	}
	_, _ = original.Process.Wait()
	site.set("/shop/north", restoredShop())
	b.mustOpen(t, site.url("/shop/north"))
	c.call(t, "cart", nil).check(t, "cart.count", 1)
	b.mustOpen(t, site.url(orderListPath))
	c.call(t, "reorder", arg).check(t, "status", "not_attempted")
	if len(events) != 0 || b.eval(t, "taps") != "0" {
		t.Fatal("replayed across session")
	}
}

func TestShoppingReorderContext(t *testing.T) {
	site, b := startFake(t, "--disable-crashpad-for-testing")
	c := connectShoppingAt(t, b, thursday)
	site.set(orderListPath, reorderList())
	site.set("/shop/north", restoredShop())
	b.mustOpen(t, site.url("/shop/north"))
	c.call(t, "cart", nil).check(t, "cart.count", 1)
	b.mustOpen(t, site.url(orderListPath))
	a := result{"order_ref": c.call(t, "history", nil).rows(t, "orders", 2)[1].ref(t, "order_ref")}
	c.call(t, "reorder", a).check(t, "reason", "cart_conflict")
	site.set("/shop/south", strings.Replace(shopContext, "north", "south", 1)+deliveryMode+cartHTML(0, ""))
	b.mustOpen(t, site.url("/shop/south"))
	c.call(t, "cart", nil).check(t, "cart.count", 0)
	b.mustOpen(t, site.url(orderListPath))
	c.call(t, "reorder", a).check(t, "reason", "cart_conflict")
	if b.eval(t, "taps") != "0" {
		t.Fatal("ignored previously seen items")
	}
	// After the user reconciles the empty cart, an unrelated sold-out
	// menu item cannot invalidate the restored dishes.
	site.set("/shop/north", shopContext+deliveryMode+cartHTML(0, ""))
	b.mustOpen(t, site.url("/shop/north"))
	c.call(t, "cart", nil).check(t, "cart.count", 0)
	site.set("/shop/north", restoredShop()+`<div class="menu"><span class="sold-out">别的菜已下架</span></div>`)
	b.mustOpen(t, site.url(orderListPath))
	c.call(t, "reorder", a).check(t, "status", "verified")
}

func TestShoppingReorderDestinationIdentity(t *testing.T) {
	site, b := startFake(t, "--disable-crashpad-for-testing")
	site.set(orderListPath, reorderList())
	for _, tc := range []struct{ name, from, to string }{
		{"drawer", `<ul aria-label`, `<ul data-shop-id="south" data-address-id="a2" aria-label`},
		{"line", `<li data-sku-id`, `<li data-address-id="a2" data-sku-id`},
		{"footer", `<footer `, `<footer data-shop-id="south" `},
		{"ancestor", `<ul aria-label`, `<section data-address-id="a2"><ul aria-label`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := connectShoppingAt(t, b, thursday)
			site.set("/shop/north", strings.Replace(restoredShop(), tc.from, tc.to, 1))
			b.mustOpen(t, site.url(orderListPath))
			args := result{"order_ref": c.call(t, "history", nil).rows(t, "orders", 2)[1].ref(t, "order_ref")}
			r := c.call(t, "reorder", args)
			r.check(t, "status", "conflict")
			r.check(t, "cart_version", nil)
			c.call(t, "cart", nil).check(t, "cart_version", nil)
			c.call(t, "reorder", args).check(t, "reason", "already_attempted")
		})
	}
	t.Run("recheck", func(t *testing.T) {
		c := connectShoppingAt(t, b, thursday)
		site.set("/shop/north", restoredShop())
		b.mustOpen(t, site.url(orderListPath))
		args := result{"order_ref": c.call(t, "history", nil).rows(t, "orders", 2)[1].ref(t, "order_ref")}
		c.call(t, "reorder", args).check(t, "status", "verified")
		b.eval(t, `document.querySelector('footer').dataset.shopId='south'`)
		c.call(t, "reorder", args).check(t, "reason", "already_attempted")
		c.call(t, "cart", nil).check(t, "cart_version", nil)
	})
}
