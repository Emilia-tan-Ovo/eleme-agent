package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

const cartHandlers = `<script>
window.clicked=[]; window.danger=0;
const rows=document.querySelector('ul');
const update=(amount)=>{
 const badge=document.querySelector('.cart-count');
 badge.textContent=(Number(badge.textContent.match(/\d+/)[0])+amount)+'件';
 const quote=document.querySelector('footer span');
 quote.textContent='预估¥'+(Number(quote.textContent.match(/[\d.]+/)[0])+amount*3.5).toFixed(2);
}
document.querySelectorAll('.menu-item').forEach(card=>{
 card.querySelector('button').onclick=()=>{
 const key=card.dataset.skuId;clicked.push(key);window.name=clicked.join();
 if (key==='lost') {location.pathname=location.pathname.replace('/shop/index','/offline');return}
 let row=rows.querySelector('[data-sku-id="'+key+'"]')
 if(!row) {
 row=document.createElement('li');row.dataset.skuId=key;
 row.innerHTML='<span class="name"></span><span class="spec"></span><span class="unit-price">¥3.50</span><span class="quantity">0</span><button type="button" aria-label="减少">-</button>'
 row.querySelector('.name').textContent=card.querySelector('.name').textContent;
 row.querySelector('.spec').textContent=card.querySelector('.spec').textContent;
 rows.append(row);row.querySelector('button').onclick=()=>{
  clicked.push('-'+key);
  if(--row.querySelector('.quantity').textContent===0) row.remove();
  update(-1)
 }
 }
 row.querySelector('.quantity').textContent++; update(1)
 }
})
</script>`

func updateFixture() string {
	rice := strings.Split(fourLines, "\n")[0]
	return shopContext + menuStart + dish("egg", "荷包蛋", "单个", "¥3.50", "") +
		dish("lost", "丸子", "单个", "¥3.50", "") + dish("third", "配菜", "小份", "¥3.50", "") + menuEnd +
		cartHTML(1, rice) + cartHandlers
}

func qtyTarget(ref any, n int) result { return result{"item_ref": ref, "quantity": n} }

func TestShoppingUpdate(t *testing.T) {
	site, b := startFake(t, "--disable-crashpad-for-testing")
	c := connectShopping(t, b)
	const path = "/shop/index"
	reset := func(html string) (result, []result) {
		t.Helper()
		site.set(path, html)
		b.mustOpen(t, site.url(path))
		items := c.call(t, "menu", nil).rows(t, "items", 3)
		return c.call(t, "cart", nil), items
	}
	edit := func(version any, targets ...result) result {
		t.Helper()
		return c.call(t, "cart_update", result{"cart_version": version, "targets": targets})
	}
	initial, items := reset(updateFixture())
	egg := qtyTarget(items[0]["item_ref"], 1)
	before := site.requestCount()
	updated := edit(initial["cart_version"], egg)
	updated.check(t, "reason", nil)
	updated.rows(t, "results", 1)[0].check(t, "status", "verified")
	updated.check(t, "cart.count", 2)
	updated.check(t, "estimate_delta_fen", 350)
	updated.rows(t, "cart.lines", 2)[0].check(t, "name", "套餐饭")
	again := edit(updated["cart_version"], egg)
	again.rows(t, "results", 1)[0].check(t, "status", "unchanged")
	if site.requestCount() != before || b.eval(t, "clicked.join()") != "egg" {
		t.Fatal("repeated click or request")
	}
	edit(initial["cart_version"], egg).check(t, "reason", "cart_changed")
	fewer := qtyTarget(items[0]["item_ref"], 0)
	edit(updated["cart_version"], fewer).check(t, "reason", "remove_not_confirmed")
	fewer["remove"] = true
	removed := edit(updated["cart_version"], fewer)
	removed.check(t, "reason", nil)
	removed.check(t, "cart.count", 1)
	if b.eval(t, "clicked.join()") != "egg,-egg" {
		t.Fatal("unexpected remove")
	}
	edit(initial["cart_version"], egg).check(t, "reason", "cart_changed")
	more := edit(removed["cart_version"], qtyTarget(items[0]["item_ref"], 2))
	more.check(t, "cart.count", 3)
	more.rows(t, "results", 1)[0].check(t, "last_verified", 2)
	if b.eval(t, "clicked.join()") != "egg,-egg,egg,egg" {
		t.Fatal("target was treated as delta")
	}
	for _, tc := range []struct{ name, js string }{
		{"stale", `document.querySelector('.menu-item').dataset.skuId="other"`},
		{"new specification", `document.querySelector('.menu-item .spec').textContent='双份'`},
		{"sold out", `document.querySelector('.menu-item').classList.add('sold-out')`},
		{"changed price", `document.querySelector('.menu-item .price').textContent='¥4.00'`},
		{"duplicate", `document.querySelector('.menu-item').after(document.querySelector('.menu-item').cloneNode(true))`},
		{"nested card", `document.querySelector('.menu-item button').outerHTML='<div class="food-card"><span>另购豆干</span><button type="button" aria-label="加购" onclick="danger++">+</button></div>'`},
		{"nested list", `document.querySelector('.menu-item button').outerHTML='<div role="listitem"><button type="button" aria-label="加购" onclick="danger++">+</button></div>'`},
		{"overlay", `document.body.insertAdjacentHTML('beforeend','<button onclick="danger++" style="position:fixed;inset:0;z-index:2">加购</button>')`},
		{"dangerous label", `document.querySelector('.menu-item button').setAttribute("aria-label","提交订单")`},
		{"submit wrapper", `document.querySelector('.menu-item').insertAdjacentHTML('beforeend','<span>提交</span><span>订单</span>')`},
		{"form", `(()=>{const btn=document.querySelector('.menu-item button');const f=document.createElement('form');btn.before(f);f.append(btn)})()`},
		{"login", `document.body.insertAdjacentHTML('afterbegin','<div class="login-required">验证</div>')`},
		{"edited cart", `document.querySelector('li .quantity').textContent=2`},
		{"changed address", `document.querySelector('.delivery-address').dataset.addressId="a2"`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p, m := reset(updateFixture())
			b.eval(t, tc.js)
			r := edit(p["cart_version"], qtyTarget(m[0]["item_ref"], 1))
			r.rows(t, "results", 1)[0].check(t, "status", "not_attempted")
			if r["reason"] == nil || (tc.name != "login" && r["snapshot"] == nil) || b.eval(t, "clicked.length+danger") != "0" {
				t.Fatalf("unexpected action: %v", r)
			}
		})
	}
	p0, m0 := reset(updateFixture())
	b.eval(t, `document.querySelector('button').addEventListener('click',()=>{document.querySelector('li .quantity').textContent=2; update(1)})`)
	conflict := edit(p0["cart_version"], qtyTarget(m0[0]["item_ref"], 1), qtyTarget(m0[2]["item_ref"], 1))
	conflict.rows(t, "results", 2)[0].check(t, "status", "conflict")
	conflict.rows(t, "results", 2)[1].check(t, "status", "not_attempted")
	if b.eval(t, "clicked.join()") != "egg" {
		t.Fatal("continued after a manual edit")
	}
	site.set("/offline", "<p>页面已离开</p>")
	p, m := reset(updateFixture())
	batch := edit(p["cart_version"], qtyTarget(m[0]["item_ref"], 1), qtyTarget(m[1]["item_ref"], 1), qtyTarget(m[2]["item_ref"], 1))
	for i, status := range []string{"verified", "unknown", "not_attempted"} {
		batch.rows(t, "results", 3)[i].check(t, "status", status)
	}
	if b.eval(t, "location.pathname") != fakeRoot+"/offline" || b.eval(t, "window.name") != "egg,lost" {
		t.Fatal(fmt.Sprint("unexpected page after interrupted batch: ", batch))
	}
	const restored = `<li data-sku-id="egg"><span class="name">荷包蛋</span><span class="spec">单个</span><span class="unit-price">¥3.50</span><span class="quantity">1</span></li>`
	recovered, menu := reset(strings.Replace(strings.Replace(updateFixture(), "</ul>", restored+"</ul>", 1), "共1件", "共2件", 1))
	edit(p["cart_version"], qtyTarget(m[0]["item_ref"], 1)).check(t, "reason", "cart_changed")
	edit(recovered["cart_version"], qtyTarget(menu[0]["item_ref"], 1)).rows(t, "results", 1)[0].check(t, "status", "unchanged")
	only, menu := reset(strings.Replace(updateFixture(), strings.Split(fourLines, "\n")[0], restored, 1))
	clear := qtyTarget(menu[0]["item_ref"], 0)
	clear["remove"] = true
	edit(only["cart_version"], clear).check(t, "reason", "would_clear_cart")
	if b.eval(t, "clicked.length") != "0" || b.eval(t, "window.name") != "egg,lost" {
		t.Fatal("replayed a previous edit")
	}
	chosen := `<fieldset aria-required="true"><legend>份型</legend><label aria-checked="true">单个</label><label aria-checked="false">双份</label></fieldset>`
	configured := strings.Replace(updateFixture(), "<button ", chosen+"<button ", 1)
	ambiguous, menu := reset(strings.Replace(configured, `aria-checked="false"`, "", 1))
	edit(ambiguous["cart_version"], qtyTarget(menu[0]["item_ref"], 1)).check(t, "reason", "specification_required")
	if b.eval(t, "clicked.length") != "0" {
		t.Fatal("ambiguous specification was used")
	}
	selected, menu := reset(configured)
	c.call(t, "observe_page", nil)
	b.eval(t, `document.querySelector('.menu-item').after(document.querySelector('.menu-item:nth-child(3)'))`)
	c.call(t, "observe_page", nil)
	edit(selected["cart_version"], qtyTarget(menu[0]["item_ref"], 1)).rows(t, "results", 1)[0].check(t, "status", "verified")
	if b.eval(t, "clicked.join()") != "egg" {
		t.Fatal("clicked a recycled button")
	}
	unchanged, menu := reset(updateFixture())
	b.eval(t, `document.querySelector('button').onclick=()=>clicked.push('no-op')`)
	silent := edit(unchanged["cart_version"], qtyTarget(menu[0]["item_ref"], 1))
	silent.rows(t, "results", 1)[0].check(t, "status", "unknown")
	edit(unchanged["cart_version"], qtyTarget(menu[0]["item_ref"], 1)).check(t, "reason", "cart_changed")
	if b.eval(t, "clicked.join()") != "no-op" {
		t.Fatal("automatically retried an uncertain write")
	}
}

func TestShoppingUpdateBoundary(t *testing.T) {
	site, b := startFake(t, "--disable-crashpad-for-testing")
	c := connectShopping(t, b)
	const path = "/shop/index"
	const firstButton = `<button type="button" aria-label="加购">+</button>`
	const extra = `<fieldset aria-required="true"><legend>份型</legend><label aria-checked="true">单个 +¥2.50</label></fieldset>`
	const otherLine = `<li data-sku-id="egg"><span class="name">荷包蛋</span><span class="spec">双份</span><span class="unit-price">¥3.50</span><span class="quantity">1</span></li>`
	for _, tc := range []struct{ name, html, js string }{
		{"label transfer", strings.Replace(updateFixture(), firstButton, `<label class="add-btn" for="danger">+</label>`, 1) + `<button id="danger" aria-label="开通会员" onclick="window.danger++"></button>`, ""},
		{"label parent", strings.Replace(updateFixture(), firstButton, `<label for="danger"><span class="add-btn">+</span></label>`, 1) + `<button id="danger" aria-label="开通会员" onclick="window.danger++"></button>`, ""},
		{"mismatched variant", strings.Replace(updateFixture(), strings.Split(fourLines, "\n")[0], otherLine, 1), ""},
		{"foreign control", strings.Replace(updateFixture(), "<button ", `<button data-sku-id="different" `, 1), ""},
		{"nested SKU", strings.Replace(updateFixture(), firstButton, `<div data-sku-id="different">`+firstButton+"</div>", 1), ""},
		{"surcharge", strings.Replace(updateFixture(), firstButton, extra+firstButton, 1), ""},
		{"editing", updateFixture() + `<input id="editor">`, `document.querySelector('#editor').focus()`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			site.set(path, tc.html)
			b.mustOpen(t, site.url(path))
			it := c.call(t, "menu", nil).rows(t, "items", 3)[0]
			cart := c.call(t, "cart", nil)
			if tc.js != "" {
				b.eval(t, tc.js)
			}
			r := c.call(t, "cart_update", result{"cart_version": cart["cart_version"], "targets": []result{qtyTarget(it["item_ref"], 1)}})
			if count := b.eval(t, "clicked.length+Number(window.danger)"); count != "0" {
				t.Fatalf("unsafe event count %s", count)
			}
			if r["error"] == nil {
				r.rows(t, "results", 1)[0].check(t, "status", "not_attempted")
			}
		})
	}
	for _, js := range []string{`history.pushState({},'', '/h5.ele.me/minisite/pages/shop/other')`,
		`history.pushState({},'', '?changed=1')`, `document.querySelector('#editor').focus()`} {
		site.set(path, updateFixture()+`<input id="editor">`)
		b.mustOpen(t, site.url(path))
		m := c.call(t, "menu", nil).rows(t, "items", 3)
		p := c.call(t, "cart", nil)
		b.eval(t, `document.querySelector('button').addEventListener('click',()=>`+js+`)`)
		r := c.call(t, "cart_update", result{"cart_version": p["cart_version"], "targets": []result{qtyTarget(m[0]["item_ref"], 1), qtyTarget(m[2]["item_ref"], 1)}})
		if b.eval(t, "clicked.join()") != "egg" {
			t.Errorf("continued after intervention: %s", js)
			continue
		}
		results := r.rows(t, "results", 2)
		results[0].check(t, "status", "verified")
		results[1].check(t, "status", "not_attempted")
	}
}

func TestShoppingUpdateDisconnected(t *testing.T) {
	site, b := startFake(t, "--disable-crashpad-for-testing")
	c := connectShopping(t, b)
	original := b.chrome
	events := make(chan string, 8)
	// Only the isolated test process dies, synchronously during the second
	// event. The server can still attest which buttons received a click.
	signal := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", site.server.URL)
		events <- r.URL.Path
		if r.URL.Path == "/lost" {
			_ = original.Process.Kill()
		}
	}))
	defer signal.Close()
	const path = "/shop/index"
	script := `const request=new XMLHttpRequest(); request.open('GET',` + literal(signal.URL) + `+'/'+key,false);request.send();`
	site.set(path, strings.Replace(updateFixture(), "clicked.push(key);", "clicked.push(key);"+script, 1))
	b.mustOpen(t, site.url(path))
	items := c.call(t, "menu", nil).rows(t, "items", 3)
	version := c.call(t, "cart", nil)["cart_version"]
	args := result{"cart_version": version, "targets": []result{qtyTarget(items[0]["item_ref"], 1), qtyTarget(items[1]["item_ref"], 1), qtyTarget(items[2]["item_ref"], 1)}}
	batch := c.call(t, "cart_update", args)
	for i, status := range []string{"verified", "unknown", "not_attempted"} {
		batch.rows(t, "results", 3)[i].check(t, "status", status)
	}
	if len(events) != 2 || <-events != "/egg" || <-events != "/lost" {
		t.Fatal("wrong dispatches before disconnect")
	}
	c.call(t, "cart", nil).check(t, "error.code", "page_unavailable")
	if b.chrome != original {
		t.Fatal("tool reopened the browser")
	}
	_, _ = original.Process.Wait()
	// The user reopens the shop; the real cart already contains the egg.
	const row = `<li data-sku-id="egg"><span class="name">荷包蛋</span><span class="spec">单个</span><span class="unit-price">¥3.50</span><span class="quantity">1</span></li>`
	site.set(path, strings.Replace(strings.Replace(updateFixture(), "</ul>", row+"</ul>", 1), "共1件", "共2件", 1))
	b.mustOpen(t, site.url(path))
	c.call(t, "cart", nil).check(t, "cart.count", 2)
	c.call(t, "cart_update", args).check(t, "reason", "cart_changed")
	if b.eval(t, "clicked.length") != "0" {
		t.Fatal("replayed a stale batch")
	}
}
