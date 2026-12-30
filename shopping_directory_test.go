package main

import (
	"fmt"
	"strings"
	"testing"
)

func searchCard(id, branch, status, tags string) string {
	return fmt.Sprintf(`<article class="shop-card" data-shop-id="%s">
 <b class="shop-name">小馆（%s店）</b><span class="shop-status">%s</span>
 <span class="monthly-sales">月售1000+</span><span class="delivery-distance">1.2 km</span>
 <span class="rating">4.8分</span><span class="eta">30分钟</span>
 <span class="min-order">¥15起送</span><span class="delivery-fee">配送费¥0</span>
 <span class="featured-item">套餐饭</span>%s
 <button type="button" class="enter-shop" onclick="go(this)">进店</button></article>`, id, branch, status, tags)
}

func searchPage() string {
	return addressHeader + `<style>.shop-card{height:70px;font-size:12px}</style><div class="shop-list">` +
		searchCard("north", "北", "营业中", `<b class="reservation">可预约</b>`) +
		searchCard("south", "南", "营业中", "") +
		searchCard("west", "西", "休息中", "") +
		`<span class="list-end">没有更多了</span></div>
 <script>window.taps=0;function go(b){window.taps++;location.href='../shop/'+b.closest('article').dataset.shopId}</script>`
}

func TestShoppingSearch(t *testing.T) {
	site, b := startFake(t, "--disable-crashpad-for-testing")
	c := connectShopping(t, b)
	site.set("/search/index", searchPage())
	site.set("/shop/north", shopContext+deliveryMode+cartHTML(4, fourLines)+menuStart+dish("one", "饭", "标准", "¥10", "")+menuEnd)
	b.mustOpen(t, site.url("/search/index"))
	before := site.requestCount()
	args := result{"query": "小馆", "page_size": 2}
	first := c.call(t, "search", args)
	first.check(t, "loaded", 3)
	first.check(t, "coverage", "partial")
	rows := first.rows(t, "shops", 2)
	one := rows[0]
	one.check(t, "distance_m", 1200)
	one.check(t, "monthly_sales", "1000+")
	one.check(t, "rating", "4.8")
	one.check(t, "eta_minutes", 30)
	one.check(t, "minimum_fen", 1500)
	one.check(t, "delivery_fen", 0)
	one.check(t, "packaging_fen", nil)
	one.check(t, "reservable", true)
	one.rows(t, "featured", 1)[0].check(t, "name", "套餐饭")
	rows[1].check(t, "reservable", nil)
	if strings.Contains(fmt.Sprint(first), "602室") {
		t.Fatal("exposed address")
	}
	args["cursor"] = first.ref(t, "next_cursor")
	c.call(t, "search", args).rows(t, "shops", 1)[0].check(t, "status", "closed")
	ref := one.ref(t, "shop_ref")
	selectShop := result{"shop_ref": ref}
	c.call(t, "shop", selectShop).check(t, "current.name", "小馆（北店）")
	b.eval(t, `document.querySelector('.shop-list').prepend(document.querySelectorAll('article')[1])`)
	c.call(t, "search", args).check(t, "error.code", "stale_cursor")
	if site.requestCount() != before || b.eval(t, "taps") != "0" {
		t.Fatal("summary navigated or prefetched")
	}
	selectShop["mode"] = "open"
	opened := c.call(t, "shop", selectShop)
	opened.check(t, "status", "opened")
	opened.check(t, "shop.name", "小馆（北店）")
	if b.eval(t, "location.pathname") != fakeRoot+"/shop/north" || site.requestCount() != before+1 {
		t.Fatal("wrong branch/request count")
	}
	c.call(t, "menu", result{"shop_ref": ref}).rows(t, "items", 1)
	c.call(t, "shop", selectShop).check(t, "status", "already_here")
	if site.requestCount() != before+1 {
		t.Fatal("reloaded")
	}
}

func TestShoppingSearchRecovery(t *testing.T) {
	site, b := startFake(t, "--disable-crashpad-for-testing")
	c := connectShopping(t, b)
	site.set("/search/index", searchPage())
	b.mustOpen(t, site.url("/search/index"))
	first := c.call(t, "search", nil)
	rows := first.rows(t, "shops", 3)
	ref := rows[0].ref(t, "shop_ref")
	open := func() result { return c.call(t, "shop", result{"shop_ref": ref, "mode": "open"}) }
	before := site.requestCount()
	b.eval(t, `document.querySelector('.delivery-address').dataset.addressId="a2"`)
	open().check(t, "reason", "address_changed")
	if c.call(t, "search", nil).rows(t, "shops", 3)[0]["shop_ref"] == ref {
		t.Fatal("cross-address reference")
	}
	open().check(t, "reason", "address_changed")
	b.eval(t, `document.querySelector('.delivery-address').dataset.addressId="a1"`)
	b.eval(t, `document.querySelector('.shop-status').textContent="休息中"`)
	open().check(t, "reason", "shop_closed")
	b.eval(t, `document.querySelector('.shop-status').textContent="营业中"`)
	b.eval(t, `document.querySelector('.shop-list').appendChild(document.querySelector('article').cloneNode(true))`)
	open().check(t, "reason", "ambiguous_shop")
	b.eval(t, `document.querySelector('.shop-list').lastElementChild.remove()`)
	b.eval(t, `document.querySelector('button').setAttribute('aria-label','购买会员')`)
	open().check(t, "reason", "not_actionable")
	b.eval(t, `document.querySelector('article').remove()`)
	missing := open()
	missing.check(t, "reason", "not_visible")
	missing.check(t, "last_known.name", "小馆（北店）")
	missing.ref(t, "last_known.captured_at")
	if site.requestCount() != before || b.eval(t, "taps") != "0" {
		t.Fatal("substituted a branch")
	}
}

func TestShoppingSearchDestination(t *testing.T) {
	site, b := startFake(t, "--disable-crashpad-for-testing")
	c := connectShopping(t, b)
	site.set("/search/index", searchPage())
	for _, tc := range []struct{ page, reason string }{
		{strings.Replace(shopContext, "north", "another", 1), "destination_changed"},
		{strings.Replace(shopContext, "</header>", "<div class='shop-status'>休息中</div></header>", 1), "shop_closed"},
		{strings.Replace(shopContext, "a1", "a2", 1), "destination_changed"},
	} {
		b.mustOpen(t, site.url("/search/index"))
		site.set("/shop/north", tc.page)
		first := c.call(t, "search", result{"query": "北店"}).rows(t, "shops", 1)[0]
		r := c.call(t, "shop", result{"mode": "open", "shop_ref": first["shop_ref"]})
		r.check(t, "reason", tc.reason)
		r.check(t, "status", "unknown")
		r.check(t, "cart_version", nil)
	}
	site.set("/search/index", strings.Replace(searchPage(), `location.href='../shop/'+b.closest('article').dataset.shopId`, "", 1))
	b.mustOpen(t, site.url("/search/index"))
	first := c.call(t, "search", result{"query": "北店"}).rows(t, "shops", 1)[0]
	a := result{"mode": "open", "shop_ref": first["shop_ref"]}
	c.call(t, "shop", a).check(t, "status", "unknown")
	c.call(t, "shop", a).check(t, "reason", "reconcile_required")
	if b.eval(t, "taps") != "1" {
		t.Fatal("replayed unknown visit")
	}
}

func TestShoppingSearchBoundaries(t *testing.T) {
	site, b := startFake(t, "--disable-crashpad-for-testing")
	c := connectShopping(t, b)
	site.set("/search/index", searchPage())
	b.mustOpen(t, site.url("/search/index"))
	first := c.call(t, "search", nil)
	ref := first.rows(t, "shops", 3)[0].ref(t, "shop_ref")
	b.eval(t, `(()=>{let card=document.querySelector('article'),wrapper=document.createElement('article');wrapper.dataset.shopId="another";wrapper.className="shop-card";wrapper.onclick=()=>window.taps++;card.replaceWith(wrapper);wrapper.appendChild(card)})()`)
	c.call(t, "shop", result{"shop_ref": ref, "mode": "open"})
	if b.eval(t, "typeof taps==='number'?taps:-1") != "0" {
		t.Fatal("entered a nested branch")
	}
	b.mustOpen(t, site.url("/search/index"))
	b.eval(t, `document.querySelector('.delivery-fee').innerHTML='<del>配送费¥0</del>'`)
	b.eval(t, `document.querySelector('.monthly-sales').textContent='销量未知'`)
	b.eval(t, `document.querySelector('.list-end').remove()`)
	b.eval(t, `document.querySelector('article').insertAdjacentHTML("beforeend",'<span class="featured-item">菜</span>'.repeat(3))`)
	r := c.call(t, "search", nil)
	r.check(t, "coverage", "partial")
	r.includes(t, "missing", "end_unverified")
	got := r.rows(t, "shops", 3)[0]
	got.check(t, "featured_partial", true)
	got.check(t, "monthly_sales", nil)
	got.check(t, "delivery_fen", nil)
	b.eval(t, `document.querySelector('.current-account').dataset.accountId="changed"`)
	c.call(t, "shop", result{"shop_ref": ref}).check(t, "error.code", "shop_unavailable")
}

func TestShoppingSearchGuard(t *testing.T) {
	site, b := startFake(t, "--disable-crashpad-for-testing")
	c := connectShopping(t, b)
	site.set("/search/index", strings.Replace(searchPage(), `location.href='../shop/'+b.closest('article').dataset.shopId`, "", 1))
	for _, tc := range []struct{ name, change string }{
		{"mixed_visible_action", `document.querySelector('button').innerHTML='<span aria-hidden="true">买卡并</span>进店'`},
		{"list_key", `document.querySelector('.shop-list').dataset.shopId='south'`},
		{"outer_branch", `(()=>{const root=document.querySelector('.shop-list'),outer=document.createElement('article');outer.dataset.shopId='south';outer.className='shop-card';outer.onclick=()=>taps++;root.replaceWith(outer);outer.append(root)})()`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b.mustOpen(t, site.url("/search/index"))
			row := c.call(t, "search", nil).rows(t, "shops", 3)[0]
			b.eval(t, tc.change)
			r := c.call(t, "shop", result{"mode": "open", "shop_ref": row.ref(t, "shop_ref")})
			if b.eval(t, "taps") != "0" {
				t.Fatal("unsafe visit")
			}
			r.ref(t, "reason")
		})
	}
	t.Run("alternate_while_unknown", func(t *testing.T) {
		b.mustOpen(t, site.url("/search/index"))
		rows := c.call(t, "search", nil).rows(t, "shops", 3)
		for _, i := range []int{0, 1, 0} {
			c.call(t, "shop", result{"mode": "open", "shop_ref": rows[i].ref(t, "shop_ref")})
		}
		if b.eval(t, "taps") != "1" {
			t.Fatal("replayed uncertain visit")
		}
	})
	for _, tc := range []struct{ name, extra string }{
		{"separate_status", `<div class="shop-status">休息中</div>`},
		{"visible_only", `<div class="shop-status" data-shop-id="north" aria-hidden="true">休息中</div>`},
		{"visible_fragment", `<div class="shop-status">休息<span aria-hidden="true">中</span></div>`},
		{"multiple_markers", `<div class="shop-closed">已打烊</div><div class="shop-closed">门店已关闭</div>`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			site.set("/search/index", searchPage())
			site.set("/shop/north", shopContext+tc.extra)
			b.mustOpen(t, site.url("/search/index"))
			row := c.call(t, "search", nil).rows(t, "shops", 3)[0]
			arg := result{"mode": "open", "shop_ref": row.ref(t, "shop_ref")}
			c.call(t, "shop", arg).check(t, "reason", "shop_closed")
			c.call(t, "shop", arg).check(t, "reason", "shop_closed")
		})
	}
}

func TestShoppingSearchStatusScope(t *testing.T) {
	site, b := startFake(t, "--disable-crashpad-for-testing")
	c := connectShopping(t, b)
	site.set("/search/index", searchPage())
	other := `<aside data-shop-id="west"><b>西店</b><span class="shop-status">休息中</span><div class="shop-closed">已打烊</div></aside>`
	for _, tc := range []struct{ name, body string }{
		{"recommendation", shopContext + other},
		{"not_rendered", shopContext + other + `<div class="shop-status"><input value="休息中"><span style="display:none">休息中</span>营业中</div>`},
		{"in_header", strings.Replace(shopContext, "</header>", other+"</header>", 1)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			site.set("/shop/north", tc.body)
			b.mustOpen(t, site.url("/search/index"))
			first := c.call(t, "search", nil).rows(t, "shops", 3)[0]
			a := result{"mode": "open", "shop_ref": first.ref(t, "shop_ref")}
			c.call(t, "shop", a).check(t, "status", "opened")
			c.call(t, "shop", a).check(t, "status", "already_here")
			b.eval(t, `document.querySelector('aside').dataset.shopId='north'`)
			c.call(t, "shop", a).check(t, "reason", "shop_closed")
		})
	}
}
