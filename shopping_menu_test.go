package main

import (
	"fmt"
	"strings"
	"testing"
)

const menuStart = `<section class="menu">`
const menuEnd = `<p class="list-end">没有更多了</p></section>`

func dish(sku, name, spec, price, options string) string {
	return fmt.Sprintf(`<article class="menu-item" data-sku-id="%s">
 <span class="category">热食</span><h3 class="name">%s</h3><span class="spec">%s</span>
 <span class="price">%s</span>%s<button type="button" aria-label="加购">+</button></article>`, sku, name, spec, price, options)
}

const choices = `<span class="limit">限购2份</span>
 <fieldset aria-required="true"><legend>辣度</legend>
 <label aria-checked="true">微辣</label><label class="sold-out" aria-disabled="true">麻辣</label></fieldset>
 <fieldset aria-required="false"><legend>加料</legend><label>加蛋<span class="extra-price">+¥2.50</span></label></fieldset>`

func TestShoppingMenu(t *testing.T) {
	site, b := startFake(t, "--disable-crashpad-for-testing")
	c := connectShopping(t, b)
	a := dish("a", "套餐", "小份", "¥10", choices)
	wide := dish("b", "套餐", "大份", "¥14", "")
	sold := dish("c", "大排", "原味", "¥8", `<span class="sold-out">已售罄</span>`)
	loose := dish("", "拌饭", "待选", "¥12起", "")
	const path = "/shop/index"
	open := func(content string) { t.Helper(); site.set(path, content); b.mustOpen(t, site.url(path)) }
	open(shopContext + menuStart + a + wide + wide + sold + loose + menuEnd)
	before := site.requestCount()
	filter := result{"category": "热食", "page_size": 2}
	r := c.call(t, "menu", filter)
	r.check(t, "coverage", "partial")
	r.check(t, "loaded", 4)
	rows := r.rows(t, "items", 2)
	rows[0].check(t, "unit_fen", 1000)
	rows[0].check(t, "group_count", 2)
	rows[0].check(t, "availability", "available")
	rows[1].check(t, "unit_fen", 1400)
	ref := rows[0].ref(t, "item_ref")
	if ref == rows[1].ref(t, "item_ref") {
		t.Fatal("ambiguous item ref")
	}
	item := c.call(t, "item", result{"item_ref": ref})
	item.check(t, "item.limit", 2)
	groups := item.rows(t, "item.groups", 2)
	groups[0].check(t, "required", true)
	groups[0].rows(t, "options", 2)[1].check(t, "availability", "sold_out")
	groups[1].rows(t, "options", 1)[0].check(t, "extra_fen", 250)
	cursor := r.ref(t, "next_cursor")
	filter["cursor"] = cursor
	second := c.call(t, "menu", filter)
	tail := second.rows(t, "items", 2)
	tail[0].check(t, "availability", "sold_out")
	tail[1].check(t, "minimum_fen", 1200)
	tail[1].check(t, "unit_fen", nil)
	tail[1].check(t, "item_ref", nil)
	if site.requestCount() != before || b.eval(t, "scrollY") != "0" {
		t.Fatal("unexpected request or scrolling")
	}
	filter["query"] = "套餐"
	c.call(t, "menu", filter).check(t, "error.code", "stale_cursor")
	delete(filter, "query")
	b.eval(t, `document.querySelector('.price').textContent="¥11"`)
	c.call(t, "menu", filter).check(t, "error.code", "stale_cursor")
	shop := r.ref(t, "shop.shop_ref")
	c.call(t, "menu", result{"shop_ref": shop, "query": "套餐"}).rows(t, "items", 2)
	open(shopContext + menuStart + a + wide + "</section>")
	c.call(t, "menu", nil).check(t, "coverage", "partial")
	open(shopContext + menuStart + a + wide + menuEnd)
	c.call(t, "menu", nil).check(t, "coverage", "complete")
	open(shopContext + menuStart + a + strings.Replace(wide, `data-sku-id="b"`, `data-sku-id="a"`, 1) + menuEnd)
	bad := c.call(t, "menu", nil)
	bad.check(t, "coverage", "partial")
	bad.rows(t, "items", 1)[0].check(t, "item_ref", nil)
	c.call(t, "item", result{"item_ref": ref}).check(t, "error.code", "stale_item")
	open(strings.Replace(shopContext, "north", "south", 1) + menuStart + a + wide + wide + sold + loose + menuEnd)
	c.call(t, "menu", filter).check(t, "error.code", "stale_cursor")
	c.call(t, "menu", result{"shop_ref": shop}).check(t, "error.code", "shop_changed")
	c.call(t, "item", result{"item_ref": ref}).check(t, "error.code", "stale_item")
}

func TestShoppingMenuEvidence(t *testing.T) {
	site, b := startFake(t, "--disable-crashpad-for-testing")
	c := connectShopping(t, b)
	open := func(body string) {
		t.Helper()
		site.set("/shop/index", shopContext+menuStart+body+menuEnd)
		b.mustOpen(t, site.url("/shop/index"))
	}
	a := dish("a", "菜", "原味", "¥12", choices)
	b2 := dish("b", "菜", "双份", "¥20", "")
	for _, test := range []struct {
		name, body, field string
		want              any
	}{
		{"original price", strings.Replace(a, "¥12", "¥12<del>20</del>", 1), "unit_fen", nil},
		{"ambiguous from", strings.Replace(a, "¥12", "¥12<s>20</s>起", 1), "minimum_fen", nil},
		{"split price", strings.Replace(a, "¥12", "¥<b>12</b><small>.90</small>", 1), "unit_fen", 1290},
		{"disabled class", strings.Replace(a, "<button ", `<button class="disabled" `, 1), "availability", "unavailable"},
		{"disabled custom", strings.Replace(strings.Replace(a, "<button ", "<tiga-button disabled ", 1), "</button>", "</tiga-button>", 1), "availability", "unavailable"},
	} {
		t.Run(test.name, func(t *testing.T) {
			open(test.body)
			c.call(t, "menu", nil).rows(t, "items", 1)[0].check(t, test.field, test.want)
		})
	}
	t.Run("missing category", func(t *testing.T) {
		open(a + strings.Replace(b2, "category", "unclassified", 1))
		q := c.call(t, "menu", result{"category": "热食"})
		q.rows(t, "items", 1)
		q.check(t, "coverage", "partial")
	})
	t.Run("unknown selection", func(t *testing.T) {
		open(a)
		ref := c.call(t, "menu", nil).rows(t, "items", 1)[0]["item_ref"]
		c.call(t, "item", result{"item_ref": ref}).rows(t, "item.groups", 2)[1].rows(t, "options", 1)[0].check(t, "selected", nil)
	})
}

func TestShoppingMenuTail(t *testing.T) {
	site, b := startFake(t, "--disable-crashpad-for-testing")
	c := connectShopping(t, b)
	a := dish("a", "菜", "单份", "¥7", "")
	var html strings.Builder
	html.WriteString(shopContext + menuStart + a)
	for i := 1; i < 600; i++ {
		html.WriteString(dish(fmt.Sprint(i), "配菜", "单份", "¥1", ""))
	}
	html.WriteString(dish("a", "菜", "两份", "¥12", "") + menuEnd)
	site.set("/shop/index", html.String())
	b.mustOpen(t, site.url("/shop/index"))
	r := c.call(t, "menu", result{"page_size": 1})
	r.check(t, "coverage", "partial")
	r.rows(t, "items", 1)[0].check(t, "item_ref", nil)
}
