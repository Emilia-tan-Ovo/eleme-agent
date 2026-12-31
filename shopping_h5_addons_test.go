package main

import (
	"fmt"
	"strings"
	"testing"
)

const h5Filters = `<div class="promotion-filter-option">
 <span class="filter-item checked-option">全部</span><span class="filter-item">一键凑优惠</span>
 <span class="filter-item">5元以下</span><span class="filter-item">5-10元</span></div>`

func h5Addons(rows string) string {
	return previewHeader + previewDish + previewBar + strings.Replace(previewSelected, "未选必选品", "去结算", 1) +
		`<div class="eleme__popup eleme__popup-show"><div class="eleme__popup-content">
		<div class="cart__promotion__wrapper"><span>再买 6.5 再减 3</span></div>
		<div class="makeup__menu">` + h5Filters +
		`<div class="makeup__menu__info_wrapper">` + rows + `</div></div></div></div>` + previewEnd
}

func h5Addon(name, price string) string {
	return `<div class="makeup__menu__info_block" data-sku-id="not-an-action">
	 <div class="makeup__menu__info_name__text">` + name + `</div>
	 <div class="makeup__menu__info_sku">好评98%</div>
	 <div class="makeup__menu__price"><span>¥</span>` + price + `</div>
	 <button>加购</button></div>`
}

func TestShoppingH5Addons(t *testing.T) {
	site, b := startFake(t, "--disable-crashpad-for-testing")
	c := connectShopping(t, b)
	const path = "/shop/index"
	list := h5Addon("香卤蛋", "2<b>.15</b>") + h5Addon("招牌时蔬", "7<span>起</span>") +
		h5Addon("小份蛋羹", "3.5") + strings.Repeat(h5Addon("其他配菜", "12.5"), 68)
	site.set(path, h5Addons(list))
	b.mustOpen(t, site.url(path))
	before := site.requestCount()
	r := c.call(t, "addons", result{"page_size": 2})
	r.check(t, "loaded", 71)
	r.check(t, "read_only", true)
	r.check(t, "shop.name", "测试小馆（南店）")
	r.check(t, "active_filter", "全部")
	r.check(t, "coverage", "partial")
	r.check(t, "quote_ref", nil)
	r.check(t, "next_offset", 2)
	r.check(t, "next_cursor", nil)
	rows := r.rows(t, "items", 2)
	rows[0].check(t, "name", "香卤蛋")
	rows[0].check(t, "addon", true)
	rows[0].check(t, "unit_fen", 215)
	rows[0].check(t, "item_ref", nil)
	rows[0].check(t, "eligible", nil)
	rows[1].check(t, "unit_fen", nil)
	rows[1].check(t, "minimum_fen", 700)
	deal := r.rows(t, "offers", 4)[0]
	deal.check(t, "gap_fen", 650)
	deal.check(t, "discount_fen", 300)
	if strings.Contains(fmt.Sprint(r), "not-an-action") || strings.Contains(fmt.Sprint(r), "双选便当") {
		t.Fatal("read untrusted SKU or regular menu behind drawer")
	}
	next := c.call(t, "addons", result{"page_size": 1, "offset": r["next_offset"]})
	next.rows(t, "items", 1)[0].check(t, "name", "小份蛋羹")
	next.check(t, "next_offset", 3)
	hit := c.call(t, "addons", result{"query": "蛋", "offset": 1})
	hit.check(t, "loaded", 2)
	hit.rows(t, "items", 1)[0].check(t, "unit_fen", 350)
	hit.check(t, "next_offset", nil)
	c.call(t, "addons", result{"query": "不存在"}).check(t, "loaded", 0)
	c.call(t, "addons", result{"offset": -1}).check(t, "error.code", "invalid_offset")
	c.call(t, "addons", result{"cursor": "forged"}).check(t, "error.code", "stale_cursor")
	if site.requestCount() != before || b.eval(t, "window.taps") != "0" {
		t.Fatal("reading add-ons caused a click or HTTP request")
	}
}

func TestShoppingH5AddonPanel(t *testing.T) {
	site, b := startFake(t, "--disable-crashpad-for-testing")
	c := connectShopping(t, b)
	load := func(t *testing.T, body string) result {
		t.Helper()
		site.set("/shop/index", body)
		b.mustOpen(t, site.url("/shop/index"))
		return c.call(t, "addons", nil)
	}
	// The app's popup state lives on a zero-size wrapper; its positioned
	// content is visible. Removing the state must still hide that content.
	body := strings.NewReplacer(
		`class="eleme__popup eleme__popup-show"`, `class="eleme__popup eleme__popup-show" style="height:0"`,
		`class="eleme__popup-content"`, `class="eleme__popup-content" style="position:fixed;bottom:0"`,
	).Replace(h5Addons(h5Addon("青菜", "4.9") + h5Addon("豆腐", `3<span aria-hidden="true">.50</span>`)))
	t.Run("visible panel in a zero-size container", func(t *testing.T) {
		r := load(t, body)
		rows := r.rows(t, "items", 2)
		rows[0].check(t, "unit_fen", 490)
		rows[1].check(t, "unit_fen", nil)
	})
	for _, attr := range []string{`class="eleme__popup"`, `class="eleme__popup eleme__popup-show" aria-hidden="true"`, `class="eleme__popup eleme__popup-show" inert`} {
		r := load(t, strings.Replace(body, `class="eleme__popup eleme__popup-show"`, attr, 1))
		r.check(t, "loaded", 0)
		r.check(t, "coverage", "unknown")
	}
	r := load(t, body+`<div role="dialog">请完成安全验证</div>`)
	r.check(t, "error.code", "human_confirmation_required")
}

func TestShoppingH5AddonWindow(t *testing.T) {
	site, b := startFake(t, "--disable-crashpad-for-testing")
	c := connectShopping(t, b)
	const path = "/shop/index"
	test := h5Addons(h5Addon("双选便当", "29") + h5Addon("小吃", "2.5"))
	test += `<script>
	  window.skipped={title:0,price:0};
	  const row=document.querySelectorAll('.makeup__menu__info_block')[1];
	  for(const [part,field] of [['title','info_name__text'],['price','price']]){
	    const el=row.querySelector('.makeup__menu__'+field);
	    const rect=el.getBoundingClientRect.bind(el);
	    el.getBoundingClientRect=()=>{window.skipped[part]++;return rect()};
	  }
	</script>`
	site.set(path, test)
	b.mustOpen(t, site.url(path))
	r := c.call(t, "addons", result{"page_size": 1})
	r.rows(t, "items", 1)[0].check(t, "unit_fen", 2900)
	if b.eval(t, "window.skipped.title+window.skipped.price") != "0" {
		t.Fatal("unfiltered first page read titles or prices from the next page")
	}
	// A name match in the background menu is not an add-on price.
	c.call(t, "addons", result{"query": "双选"}).rows(t, "items", 1)[0].check(t, "unit_fen", 2900)
	if b.eval(t, "window.skipped.price") != "0" {
		t.Fatal("query inspected a non-matching price")
	}
	c.call(t, "menu", result{"query": "双选"}).rows(t, "items", 1)[0].check(t, "minimum_fen", 2190)
}
