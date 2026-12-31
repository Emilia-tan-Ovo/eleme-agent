package main

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

const focusMeal = "鸡腿时蔬饭"
const focusShop = "测试小馆（南店）"

func focusCard(name, control string) string {
	return `<div class="menuItem"><span class="menuItem--info-title">` + name + `</span>
	  <div class="menuItem--info-price">¥<b>22</b><b>.8</b></div>` + control + `</div>`
}

const focusAdd = `<div role="button" aria-label="加购" style="width:100px;height:28px"><i class="btn__plus"></i></div>`
const focusExtra = `<fieldset aria-required="true"><legend>份型</legend><label aria-checked="true">单个 +¥2.50</label></fieldset>`
const focusPickup = `<span class="current-delivery-mode">到店自取</span>`

func focusMenu(rows string) string {
	bar := strings.Replace(previewSelected, "未选必选品", "去结算", 1)
	return focusMenuWithBasket(rows, bar)
}

func focusMenuWithBasket(rows, bar string) string {
	return previewHeader + rows + previewBar + previewEmpty + previewEnd + `<script>
	  window.added=[];
	  document.querySelectorAll('.menuItem [role=button],.menuItem button').forEach(el=>el.onclick=e=>{
	    added.push(e.target.closest('.menuItem').querySelector('.menuItem--info-title').textContent);
	    document.querySelector('.cart__wrapper').outerHTML=` + literal(bar) + `;
	  });
	</script>`
}

// One local browser session, including the transition from an empty cart
// to checkout. The UI click, count, displayed item and total are separate
// observations. No submit action, network search, or per-store reads.
func TestShoppingH5ToCheckout(t *testing.T) {
	site, b := startFake(t, "--disable-crashpad-for-testing")
	c := connectShopping(t, b)
	listing := strings.NewReplacer("便当（西店）", focusShop, "香卤<b>鸡腿</b>配时蔬", focusMeal).Replace(h5ResultCard)
	site.set("/search/index", listing+`<button onclick="location.href='../shop/index'">进店</button>`)
	bar := strings.NewReplacer("未选必选品", "去结算", "免配送费", "另需配送费约¥0.7", `class="cart__selected_price">0`, `class="cart__selected_price">12.8`).Replace(previewSelected)
	site.set("/shop/index", focusMenuWithBasket(focusCard("另一个套餐", focusAdd)+focusCard(focusMeal, focusAdd), bar)+`<script>
	  document.addEventListener('click',e=>{if(e.target.closest('.cart__settle'))location.href='../checkout/index'})
	</script>`)
	site.set("/checkout/index", strings.NewReplacer("测试小馆（西店）", focusShop, "青椒鸡肉饭", focusMeal,
		"选择送达时间", "预计10:33-10:48送达", "店铺活动/券", "店铺活动/券<em>关注可再领2元</em>").Replace(singleMealBill()))
	b.mustOpen(t, site.url("/search/index"))
	b.mustOpen(t, site.url("/shop/index"))
	c.call(t, "go_back", nil).check(t, "page_kind", "search")
	before := site.requestCount()
	card := c.call(t, "search", result{"dish_query": "鸡腿"}).rows(t, "shops", 1)[0]
	card.check(t, "name", focusShop)
	card.rows(t, "featured", 2)[0].check(t, "estimate_fen", 1280)
	if site.requestCount() != before {
		t.Fatal("reading cards opened a store")
	}
	click := func(scope, label string) {
		t.Helper()
		view := c.call(t, "observe_page", result{"scope": scope})
		var refs []string
		for _, raw := range view["interactive"].([]any) {
			field := raw.(map[string]any)
			if field["label"] == label {
				refs = append(refs, field["ref"].(string))
			}
		}
		if len(refs) != 1 {
			t.Fatalf("%s: expected one %s", scope, label)
		}
		c.call(t, "click_element", result{"ref": refs[0]}).check(t, "ok", true)
	}
	click("page", "进店")
	before = site.requestCount()
	dish := c.call(t, "menu", result{"query": "鸡腿"}).rows(t, "items", 1)[0]
	dish.check(t, "name", focusMeal)
	dish.check(t, "unit_fen", 2280)
	args := result{"scope": "menu", "shop_name": card["name"], "item_name": dish["name"], "category": dish["category"]}
	btn := c.call(t, "observe_page", args).rows(t, "interactive", 1)[0]
	btn.check(t, "unit_fen", 2280)
	c.call(t, "click_element", result{"ref": btn.ref(t, "ref")}).check(t, "cart_count", 1)
	cart := c.call(t, "cart", nil)
	cart.check(t, "cart.estimated_fen", 1280)
	cart.check(t, "cart.delivery_estimate_fen", 70)
	if b.eval(t, `added.join(',')`) != focusMeal || before != site.requestCount() {
		t.Fatal("expected exactly one local change")
	}
	// Respect the same recent-input pause as a human interaction.
	time.Sleep(1500 * time.Millisecond)
	c.call(t, "observe_page", args).check(t, "reason", "cart_not_empty")
	click("cart", "去结算")
	before = site.requestCount()
	r := c.call(t, "checkout", result{"mode": "inspect"})
	r.check(t, "shop.name", focusShop)
	r.rows(t, "bill.lines", 1)[0].check(t, "name", focusMeal)
	r.check(t, "bill.total_fen", 1550)
	r.check(t, "bill.difference_fen", 0)
	r.check(t, "delivery_estimate", "预计10:33-10:48送达")
	r.check(t, "quote_ref", nil)
	if b.eval(t, "window.taps") != "0" || site.requestCount() != before {
		t.Fatal("went beyond inspection")
	}
}

func focusArgs() result {
	return result{"scope": "menu", "shop_name": focusShop, "item_name": focusMeal}
}

func TestObserveMenuFocus(t *testing.T) {
	site, b := startFake(t, "--disable-crashpad-for-testing")
	c := connectShopping(t, b)
	const path = "/shop/index"
	site.set(path, focusMenu(strings.Repeat(focusCard("同样的加号", focusAdd), 820)+
		focusCard(focusMeal, focusAdd)+focusCard("另一个套餐", focusAdd)))
	b.mustOpen(t, site.url(path))
	before := site.requestCount()
	start := time.Now()
	r := c.call(t, "observe_page", focusArgs())
	t.Logf("focused past 820 controls in %v", time.Since(start))
	r.check(t, "scope", "menu")
	r.check(t, "text", focusShop)
	it := r.rows(t, "interactive", 1)[0]
	it.check(t, "label", "加购")
	it.check(t, "item_name", focusMeal)
	it.check(t, "unit_fen", 2280)
	it.check(t, "cart_count", 0)
	it.check(t, "item_ref", nil)
	if strings.Contains(fmt.Sprint(r), "同样的加号") || b.eval(t, "taps") != "0" || b.eval(t, "window.scrollY") != "0" {
		t.Fatal("read returned unrelated controls or changed the cart")
	}
	ref := it.ref(t, "ref")
	click := result{"ref": ref}
	receipt := c.call(t, "click_element", click)
	receipt.check(t, "ok", true)
	receipt.check(t, "cart_count", 1)
	receipt.check(t, "effect", "count_increased")
	c.call(t, "click_element", click).check(t, "error.code", "stale_ref")
	if b.eval(t, `added.join(',')`) != focusMeal || b.eval(t, "taps") != "1" || site.requestCount() != before {
		t.Fatal("wrong row, repeated click or unexpected request")
	}
	c.call(t, "cart", nil).check(t, "cart.count", 1)
}

func TestObserveMenuDuringScroll(t *testing.T) {
	site, b := startFake(t, "--disable-crashpad-for-testing")
	c := connectShopping(t, b)
	const path = "/shop/index"
	site.set(path, focusMenu(`<div style="height:2000px">其他商品</div>`+focusCard(focusMeal, focusAdd))+`<script>
	  window.addEventListener('scroll',()=>{
	    const button=document.querySelector('.menuItem [role=button]');
	    const form=document.createElement('form');
	    button.replaceWith(form);form.append(button);
	  },{once:true})
	</script>`)
	b.mustOpen(t, site.url(path))
	ref := c.call(t, "observe_page", focusArgs()).rows(t, "interactive", 1)[0].ref(t, "ref")
	c.call(t, "click_element", result{"ref": ref}).check(t, "error.code", "stale_ref")
	if b.eval(t, "taps") != "0" || b.eval(t, `!!document.querySelector('form [role=button]')`) != "true" {
		t.Fatal("control gained a form during scroll; required a second probe")
	}
}

func TestObserveMenuReceipt(t *testing.T) {
	site, b := startFake(t, "--disable-crashpad-for-testing")
	c := connectShopping(t, b)
	const path = "/shop/index"
	const row = `<button>加购</button>`
	for _, tc := range []struct {
		name, after string
		challenge   bool
	}{
		{"delayed count", `document.querySelector('.cart__wrapper').remove()`, false},
		{"new history entry", `history.pushState(null,'','?another-shop')`, false},
		{"checkout switched to pickup", `document.querySelector('.delivery-switch__item').innerText='到店自取'`, false},
		{"verification", `document.body.insertAdjacentHTML('beforeend','<div class="verify-wrapper">安全验证</div>')`, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			site.set(path, focusMenu(focusCard(focusMeal, row))+`<script>
			  document.addEventListener('click',()=>{`+tc.after+`;})
			</script>`)
			b.mustOpen(t, site.url(path))
			button := c.call(t, "observe_page", focusArgs()).rows(t, "interactive", 1)[0]
			args := result{"ref": button["ref"]}
			r := c.call(t, "click_element", args)
			if tc.challenge {
				r.check(t, "error.code", "human_confirmation_required")
			} else {
				r.check(t, "effect", "unknown")
				r.check(t, "cart_count", nil)
			}
			if b.eval(t, "taps") != "1" {
				t.Fatal("expected one dispatch")
			}
			c.call(t, "click_element", args).check(t, "error.code", "stale_ref")
		})
	}
}

func TestObserveMenuRecipient(t *testing.T) {
	site, b := startFake(t, "--disable-crashpad-for-testing")
	c := connectShopping(t, b)
	const path = "/shop/index"
	for _, tc := range []struct {
		name, change        string
		before, loseAccount bool
	}{
		{"account switched before click", `account.dataset.accountId='next'`, true, true},
		{"account lost before click", `account.remove()`, true, true},
		{"account switched during click", `account.dataset.accountId='next'`, false, true},
		{"account lost during click", `account.remove()`, false, true},
		{"address switched during click", `address.dataset.addressId='next'`, false, false},
		{"address changed during click", `address.textContent='其他收货地点'`, false, false},
		{"address removed during click", `address.remove()`, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			site.set(path, offerFixture())
			b.mustOpen(t, site.url(path))
			old := c.call(t, "promotions", nil).ref(t, "quote_ref")
			site.set(path, addressHeader+focusMenu(focusCard(focusMeal, focusAdd)))
			b.mustOpen(t, site.url(path))
			ref := c.call(t, "observe_page", focusArgs()).rows(t, "interactive", 1)[0].ref(t, "ref")
			change := `()=>{const account=document.querySelector('.current-account'),address=document.querySelector('.delivery-address');` + tc.change + `;}`
			if tc.before {
				b.eval(t, `(`+change+`)()`)
				c.call(t, "click_element", result{"ref": ref}).check(t, "error.code", "stale_ref")
				if b.eval(t, "taps") != "0" {
					t.Fatal("clicked after account change")
				}
			} else {
				b.eval(t, `document.addEventListener('click',`+change+`)`)
				r := c.call(t, "click_element", result{"ref": ref})
				if b.eval(t, "taps") != "1" {
					t.Fatal("expected one dispatch")
				}
				r.check(t, "effect", "unknown")
				r.check(t, "cart_count", nil)
			}
			if tc.loseAccount {
				c.call(t, "compare", result{"quote_refs": []any{old}}).check(t, "error.code", "quote_unavailable")
			}
		})
	}
}

func TestObserveMenuAmbiguous(t *testing.T) {
	site, b := startFake(t, "--disable-crashpad-for-testing")
	c := connectShopping(t, b)
	const path = "/shop/index"
	page := focusMenu(focusCard(focusMeal, focusAdd))
	site.set(path, page)
	b.mustOpen(t, site.url(path))
	load := func(source string) {
		b.eval(t, `document.body.innerHTML=`+literal(strings.Split(source, "<script>")[0]))
	}
	args := focusArgs()
	for _, tc := range []struct{ name, from, to string }{
		{"other branch", focusShop, "测试小馆（西店）"},
		{"not substring", focusMeal, focusMeal + "大份"},
		{"two rows", focusCard(focusMeal, focusAdd), strings.Repeat(focusCard(focusMeal, focusAdd), 2)},
		{"two controls", focusAdd, focusAdd + focusAdd},
		{"choose", focusAdd, `<button>选规格</button>`},
		{"extra variant", focusAdd, focusExtra + focusAdd},
		{"radio variant", focusAdd, `<div role="radiogroup"><span>加价 ¥2</span></div>` + focusAdd},
		{"nested dish", focusAdd, `<div class="food-card"><span class="name">配菜</span>` + focusAdd + `</div>`},
		{"nested SKU", focusAdd, `<div data-sku-id="other">配菜` + focusAdd + `</div>`},
		{"nested cart line", focusAdd, `<div class="cart-line">配菜` + focusAdd + `</div>`},
		{"pickup marker", previewEmpty, previewEmpty + focusPickup},
		{"other switch", previewEmpty, previewEmpty + `<span class="delivery-mode" aria-selected="true">自取</span>`},
		{"other active", previewEmpty, previewEmpty + `<span class="delivery-switch__item active">自取</span>`},
		{"two drawers", previewEmpty, previewEmpty + previewDrawer + previewDrawer},
		{"two selections", previewEmpty, strings.Replace(previewEmpty, "篮子", `<span class="cart__selected">已选</span><span class="cart__selected">另一件</span>`, 1)},
		{"form", focusAdd, `<form><button>加购</button></form>`},
		{"label", focusAdd, `<label for="submit">` + focusAdd + `</label>`},
		{"hidden submit", focusAdd, `<div role="button">加购<input type="submit" hidden></div>`},
		{"linked", focusAdd, `<button aria-labelledby="other">加购</button>`},
		{"wrong label", focusAdd, `<button title="提交订单">加购</button>`},
		{"misleading contents", focusAdd, `<button>加购<span aria-hidden="true">并提交订单</span></button>`},
		{"disabled", focusAdd, `<button disabled>加购</button>`},
		{"disabled ancestor", focusAdd, `<div class="disabled"><button>加购</button></div>`},
		{"nested buy card", focusAdd, `<span>店铺会员充值</span>` + focusAdd},
		{"linked wrapper", focusAdd, `<span aria-haspopup="dialog">` + focusAdd + `</span>`},
		{"visual upsell", focusAdd, `<span aria-hidden="true">买券</span>` + focusAdd},
		{"sold out", `class="menuItem"`, `class="menuItem sold-out"`},
		{"other action", focusAdd, `<div role="link"><button>加购</button></div>`},
		{"unconfirmed channel", "外送", "到店自取"},
		{"range", ".8</b>", ".8</b>起"},
		{"fraction misclassified as old price", ".8</b>", `<s class="menuItem--info-originalPrice">.8</s></b>`},
		{"minimum quantity", focusAdd, "2份起点" + focusAdd},
		{"two minimum", focusAdd, "2份起购" + focusAdd},
		{"old cart", previewEmpty, previewSelected},
		{"missing cart", previewEmpty, ""},
		{"overlay", previewEmpty, previewEmpty + `<div role="dialog">另选餐具</div>`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			load(strings.Replace(page, tc.from, tc.to, 1))
			c.call(t, "observe_page", args).rows(t, "interactive", 0)
		})
	}
	load(strings.Replace(page, focusAdd, focusAdd+`<div class="verify-wrapper">安全验证</div>`, 1))
	c.call(t, "observe_page", args).check(t, "error.code", "human_confirmation_required")
	load(page)
	c.call(t, "observe_page", result{"item_name": focusMeal}).check(t, "error.code", "invalid_scope")
	c.call(t, "observe_page", result{"scope": "menu", "item_name": focusMeal}).check(t, "error.code", "invalid_scope")
	c.call(t, "observe_page", result{"scope": "menu", "shop_name": focusShop, "item_name": focusMeal, "category": "其他"}).rows(t, "interactive", 0)
	b.eval(t, `(()=>{
	  const group=document.querySelector('.mainList--item'),copy=group.cloneNode(true);
	  copy.querySelector('.mainList--item-text').innerText='招牌';
	  copy.querySelector('b').innerText='26';
	  group.before(copy);
	})()`)
	c.call(t, "observe_page", args).check(t, "reason", "ambiguous_item")
	args["category"] = "推荐"
	c.call(t, "observe_page", args).rows(t, "interactive", 1)[0].check(t, "unit_fen", 2280)
	args["category"] = "招牌"
	c.call(t, "observe_page", args).rows(t, "interactive", 1)[0].check(t, "unit_fen", 2680)
	if b.eval(t, "window.taps") != "0" {
		t.Fatal("observation clicked")
	}
}

// Some single-channel H5 restaurants have no delivery/pickup switch.
// The service and ETA in one header cell need corroboration in the
// active cart. Neither an advert nor missing pickup UI is sufficient.
func TestShoppingH5DeliveryEvidence(t *testing.T) {
	site, b := startFake(t, "--disable-crashpad-for-testing")
	c := connectShopping(t, b)
	const path = "/shop/index"
	const service = `<div class="shic2-info-item"><span class="shic2-info-item-name">加速配送</span><span class="shic2-info-item-value">约25分钟</span></div>`
	const available = `<div class="cart__delivery"><span class="cart__delivery--text">另需配送费约¥0.4</span><s class="cart__delivery--text cart__delivery_delete">¥3.8</s></div>`
	const button = `<div class="btn_wrap_right" role="button" aria-label="加购" style="width:60px;height:30px"><div class="border-box btn__plus"></div></div>`
	template := focusMenu(focusCard(focusMeal, button))
	start := strings.Index(template, `<div class="shop-delivery-switch"`)
	end := strings.Index(template, `<div class="shop-n__taglist"`)
	body := template[:start] + service + template[end:]
	body = strings.Replace(body, `<span class="cart__settle">`, available+`<span class="cart__settle">`, 1)
	site.set(path, body)
	b.mustOpen(t, site.url(path))
	before := site.requestCount()
	for _, tc := range []struct {
		name, from, to string
		ok             bool
	}{
		{"delivery", service, service, true},
		{"free", "另需配送费约¥0.4", "免配送费", true},
		{"no charge", available, "", false},
		{"ad only", available, `<span>配送费优惠</span>`, false},
		{"old charge only", "另需配送费约¥0.4", `<s>另需配送费约¥0.4</s>`, false},
		{"no service", service, "", false},
		{"ambiguous service", service, service + service, false},
		{"odd duration", "约25分钟", "自取约25分钟", false},
		{"switch not selected", service, service + `<div class="shop-delivery-switch">外送 自取</div>`, false},
		{"pickup", service, service + `<div class="current-delivery-mode">到店自取</div>`, false},
		{"self pickup hint", service, service + `<span>仅限自取</span>`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b.eval(t, `document.body.innerHTML=`+literal(strings.Split(strings.Replace(body, tc.from, tc.to, 1), "<script>")[0]))
			cart := c.call(t, "cart", nil)
			pick := c.call(t, "observe_page", focusArgs())
			if tc.ok {
				cart.check(t, "delivery_mode", "delivery")
				pick.rows(t, "interactive", 1)[0].check(t, "unit_fen", 2280)
			} else {
				cart.check(t, "delivery_mode", "unknown")
				pick.rows(t, "interactive", 0)
			}
		})
	}
	if before != site.requestCount() || b.eval(t, "taps") != "0" {
		t.Fatal("observation mutated the cart or requested more data")
	}
}

func TestObserveMenuRecheck(t *testing.T) {
	site, b := startFake(t, "--disable-crashpad-for-testing")
	now := time.Now()
	s := newShopping(b)
	s.now = func() time.Time { return now }
	server := newMCPServerWithShopping(b, newDashboardLauncher(true), s)
	c, other := connectShoppingClient(t, server), connectShoppingClient(t, server)
	const path = "/shop/index"
	page := focusMenu(focusCard(focusMeal, focusAdd))
	site.set(path, page)
	b.mustOpen(t, site.url(path))
	pick := func(t *testing.T) result {
		t.Helper()
		b.eval(t, `document.body.innerHTML=`+literal(strings.Split(page, "<script>")[0]))
		r := c.call(t, "observe_page", focusArgs()).rows(t, "interactive", 1)[0]
		return result{"ref": r.ref(t, "ref")}
	}
	for _, tc := range []struct{ name, js string }{
		{"new button", "el.replaceWith(el.cloneNode(true))"},
		{"extra variant", `el.insertAdjacentHTML("beforebegin",` + literal(focusExtra) + `)`},
		{"nested dish", `const dish=document.createElement("div");dish.className="food-card";el.before(dish);dish.append(el)`},
		{"conflicting mode", `document.body.insertAdjacentHTML("beforeend",` + literal(focusPickup) + `)`},
		{"two drawers", `document.querySelector(".cart__wrapper").insertAdjacentHTML("afterend",` + literal(previewDrawer+previewDrawer) + `)`},
		{"new card", "row.replaceWith(row.cloneNode(true))"},
		{"new price", `row.querySelector('b').innerText='18'`},
		{"new title", `row.querySelector('.menuItem--info-title').innerText='别的套餐'`},
		{"new shop", `document.querySelector('.shic2-shop-name').innerText='别家'`},
		{"full cart", `document.querySelector('.cart__wrapper').outerHTML=` + literal(previewSelected)},
		{"new control", `el.appendChild(document.createElement('input')).type='submit'`},
		{"dialog", `el.closest('.menu__content').setAttribute('role','dialog')`},
		{"obscured", `document.body.insertAdjacentHTML('beforeend','<div style="position:fixed;inset:0;z-index:100">另一个按钮</div>')`},
		{"different gesture", "window.__elemeShoppingActivity.at=-20000"},
		{"different page", `history.pushState(null,'','?test=another')`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ref := pick(t)
			b.eval(t, `(()=>{const row=document.querySelector('.menuItem'),el=row.querySelector('[role=button]');`+tc.js+`;})()`)
			c.call(t, "click_element", ref).check(t, "error.code", "stale_ref")
			c.call(t, "click_element", ref).check(t, "error.code", "stale_ref")
		})
	}
	ref := pick(t)
	c.call(t, "observe_page", result{"scope": "cart"})
	c.call(t, "click_element", ref).check(t, "error.code", "stale_ref")
	ref = pick(t)
	other.call(t, "click_element", ref).check(t, "error.code", "stale_ref")
	c.call(t, "click_element", ref).check(t, "error.code", "stale_ref")
	ref = pick(t)
	now = now.Add(2 * time.Minute)
	c.call(t, "click_element", ref).check(t, "error.code", "stale_ref")
	ref = pick(t)
	b.eval(t, `document.querySelector('[role=button]').className='submit-order'`)
	c.call(t, "click_element", ref).check(t, "error.code", "human_confirmation_required")
	ref = pick(t)
	b.eval(t, `document.querySelector('.menuItem').classList.add('cashier')`)
	c.call(t, "click_element", ref).check(t, "error.code", "human_confirmation_required")
	ref = pick(t)
	b.eval(t, `document.body.insertAdjacentHTML('beforeend','<div class="captcha">验证</div>')`)
	c.call(t, "click_element", ref).check(t, "error.code", "human_confirmation_required")
	if b.eval(t, "taps") != "0" {
		t.Fatal("stale control was clicked")
	}
}

// Model a merchant which acknowledges the tap before updating its basket.
// Waiting is for the first tap, never permission to dispatch another one.
func TestObserveMenuLateCount(t *testing.T) {
	site, b := startFake(t, "--disable-crashpad-for-testing")
	c := connectShopping(t, b)
	const path = "/shop/index"
	const anonymousAddress = `<div class="delivery-address">样例地点</div>`
	for _, tc := range []struct {
		name, header, change, effect string
		count                        any
	}{
		{"anonymous", "", "", "count_increased", 1},
		{"existing activity marker", `<script>window.__elemeShoppingActivity={at:-1e9}</script>`, "", "count_increased", 1},
		{"early gesture", `<script>document.addEventListener('click',()=>setTimeout(()=>{
			window.__elemeShoppingActivity.at=performance.now();
		},180))</script>`, "", "unknown", nil},
		{"second press before first read", `<script>document.addEventListener('click',()=>setTimeout(()=>{
			const a=window.__elemeShoppingActivity;a.sequence++;a.mouseAt=a.at=performance.now();
		},180))</script>`, "", "unknown", nil},
		{"text only address", anonymousAddress, "", "count_increased", 1},
		{"same account", addressHeader, "", "count_increased", 1},
		{"changed account", addressHeader, `document.querySelector('.current-account').dataset.accountId='other'`, "unknown", nil},
		{"changed address", anonymousAddress, `document.querySelector('.delivery-address').textContent='别处'`, "unknown", nil},
		{"changed page", "", `history.pushState(null,'','?next')`, "unknown", nil},
		{"changed branch", "", `document.querySelector('.shic2-shop-name').innerText='其他店'`, "unknown", nil},
		{"changed mode", "", `document.querySelector('.delivery-switch__item').textContent='到店自取'`, "unknown", nil},
		{"another gesture", "", `window.__elemeShoppingActivity.at=performance.now()`, "unknown", nil},
		{"challenge", "", `document.body.insertAdjacentHTML('beforeend','<div class="captcha">验证</div>')`, "challenge", nil},
		{"still empty", "", "return", "unknown", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			site.set(path, tc.header+focusMenu(focusCard(focusMeal, focusAdd))+`<script>
				document.querySelector('.menuItem [role=button]').onclick=()=>{
					setTimeout(()=>{
						`+tc.change+`;
						document.querySelector('.cart__wrapper').outerHTML=`+literal(previewSelected)+`;
					},1000);
				};
			</script>`)
			b.mustOpen(t, site.url(path))
			before := site.requestCount()
			ref := c.call(t, "observe_page", focusArgs()).rows(t, "interactive", 1)[0].ref(t, "ref")
			args := result{"ref": ref}
			r := c.call(t, "click_element", args)
			if tc.effect == "challenge" {
				r.check(t, "error.code", "human_confirmation_required")
			} else {
				r.check(t, "ok", true)
				r.check(t, "effect", tc.effect)
				r.check(t, "cart_count", tc.count)
			}
			c.call(t, "click_element", args).check(t, "error.code", "stale_ref")
			if before != site.requestCount() || b.eval(t, "taps") != "1" {
				t.Fatal("extra request or click")
			}
		})
	}
}
