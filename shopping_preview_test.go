package main

import (
	"fmt"
	"strings"
	"testing"
)

// Synthetic H5 layout. No account, address, unique SKU or order identity.
// In particular, an item ID (even with one card) is not a selectable SKU.
const previewHeader = `<div class="ele-takeout-index"><div class="page-shop">
<div class="shop-header__info">
 <div class="shic2-shop-name">测试小馆（南店）</div>
 <div class="shop-delivery-switch"><span class="delivery-switch__item active">外送</span><span>自取专享8折</span></div>
 <div class="shop-n__taglist"><span class="shop-n__tag__simulated">35减4</span><span class="shop-n__tag__simulated">22减2</span>
 <span class="shop-n__tag__simulated">学生立减0.5</span><s class="shop-n__tag__simulated">30减10</s></div>
 <div class="shop-coupon-wrap"><div class="shop-coupon"><div class="shop-coupon__condition"><span>16减</span><b>9</b></div></div>
 <div class="shop-coupon received"><div class="shop-coupon__condition">¥9</div></div></div></div>
 <div class="order-item"><b class="food-name">旧订单不要当成菜单</b></div>
 <div class="menu__content"><div class="mainList--item"><div class="mainList--item-text">推荐</div>
 <div class="mainList--item-foodlist source-shop-menu">`

const previewDish = `<div class="food-item--wrap"><div class="menuItem" data-item-id="dish-private"><div class="menuItem--info-title"><span>双选便当</span></div>
 <div class="menuItem--info-price"><span class="menuItem--info-dollar">¥</span><span class="menuItem--info-price-text">21</span><span class="menuItem--info-price-text fraction">.90</span><span class="menuItem--info-skuText">起</span><s class="menuItem--info-originalPrice">¥49</s></div>
 <div class="menuItem--info-useCouponPrice"><div class="price"><span>¥</span><span>13.4</span><span>起</span></div><div class="prefix--text--show">预估到手</div></div>
 <button>选套餐</button></div></div>`

const previewBar = `</div></div></div></div><div class="shop__cart"><div class="cart__istore">`
const previewEmpty = `<div class="cart__promotion__wrapper"><span>16减9</span>、<span>26减12</span> ... 加购越多，红包越大!</div>
<div class="cart__wrapper"><div class="cart__circle disable">篮子</div>
 <div class="cart__unselected_tip"><span class="cart__unselected_symbol">¥</span><span class="cart__unselected_price">0</span></div>
 <span class="cart__settle">¥0起送 未选必选品</span></div>`

const previewSelected = `<div class="cart__wrapper"><div class="cart__circle enable"><span class="cart__selected_number">1</span></div>
 <div class="cart__selected"><span class="cart__selected_symbol">¥</span><span class="cart__selected_price">0</span><span class="price_with_coupon_tip">预估券后价</span></div>
 <div class="cart__delivery"><span class="cart__delivery--text">免配送费</span><s class="cart__delivery--text cart__delivery_delete">¥5</s></div>
 <div class="cart__settle">未选必选品</div></div>`

const previewDrawer = `<div class="cart__menu">
 <div class="menu__extra"><span class="menu__extra-title">已选商品</span><span class="menu__extra_name">打包费</span><span class="menu__extra_unit">¥</span><span class="menu__extra_number">0.8</span><button>清空</button></div>
 <div class="menu__info_block"><span class="menu__info_name__text">脆黄瓜</span><div class="menu__price">¥<span class="menu__price_number">0.60</span></div><span class="cartNum">1</span><button>+</button></div></div>`

const previewEnd = `</div></div></div><script>window.taps=0;document.addEventListener('click',()=>window.taps++)</script>`

func TestShoppingH5DeliveryEstimate(t *testing.T) {
	site, b := startFake(t, "--disable-crashpad-for-testing")
	c := connectShopping(t, b)
	for _, tc := range []struct {
		label string
		want  any
	}{
		{"另需配送费约¥0.7", 70},
		{"另需配送费约¥<span>1</span><b>.20</b>", 120},
		{"另需配送费约¥<s>3.9</s>", nil},
		{"另需配送费约¥0.7起", nil},
		{"另需配送费约¥0.7 返¥1", nil},
	} {
		site.set("/shop/index", previewHeader+previewBar+strings.Replace(previewSelected, "免配送费", tc.label, 1)+previewEnd)
		b.mustOpen(t, site.url("/shop/index"))
		cart := c.call(t, "cart", nil)
		cart.check(t, "cart.delivery_estimate_fen", tc.want)
		cart.check(t, "cart.delivery_fen", nil)
		cart.check(t, "cart.estimated_fen", 0)
	}
}

func TestShoppingH5Preview(t *testing.T) {
	site, b := startFake(t, "--disable-crashpad-for-testing")
	c := connectShopping(t, b)
	const path = "/shop/index"
	normal := strings.NewReplacer("双选便当", "蒸鸡饭", `<span class="menuItem--info-skuText">起</span>`, "", "预估到手", "原价", ".90", ".50").Replace(previewDish)
	body := previewHeader + previewDish + normal + previewBar
	site.set(path, body+previewSelected+previewDrawer+previewEnd)
	b.mustOpen(t, site.url(path))
	before := site.requestCount()
	cart := c.call(t, "cart", nil)
	cart.check(t, "shop.name", "测试小馆（南店）")
	cart.check(t, "delivery_mode", "delivery")
	cart.check(t, "read_only", true)
	cart.check(t, "cart.count", 1)
	cart.check(t, "cart.subtotal_fen", 60)
	cart.check(t, "cart.estimated_fen", 0)
	cart.check(t, "cart.packaging_fen", 80)
	cart.check(t, "cart.delivery_fen", 0)
	cart.check(t, "cart.checkout_entry", "disabled")
	if !strings.Contains(fmt.Sprint(cart.field("cart.missing")), "required_item") {
		t.Fatal("missed required selection", cart)
	}
	line := cart.rows(t, "cart.lines", 1)[0]
	line.check(t, "name", "脆黄瓜")
	line.check(t, "quantity", 1)
	line.check(t, "unit_fen", 60)
	line.check(t, "item_ref", nil)

	menu := c.call(t, "menu", nil)
	menu.check(t, "read_only", true)
	menu.check(t, "loaded", 2)
	menu.check(t, "coverage", "partial")
	rows := menu.rows(t, "items", 2)
	rows[0].check(t, "name", "双选便当")
	rows[0].check(t, "category", "推荐")
	rows[0].check(t, "minimum_fen", 2190)
	rows[0].check(t, "unit_fen", nil)
	rows[0].check(t, "coupon_minimum_fen", 1340)
	rows[0].check(t, "item_ref", nil)
	rows[1].check(t, "unit_fen", 2150)
	rows[1].check(t, "minimum_fen", nil)
	rows[1].check(t, "coupon_minimum_fen", nil)
	c.call(t, "menu", result{"query": "蒸鸡", "category": "推荐"}).check(t, "loaded", 1)
	c.call(t, "menu", result{"page_size": 1}).check(t, "next_cursor", nil)
	c.call(t, "menu", result{"cursor": "invented"}).check(t, "error.code", "stale_cursor")
	c.call(t, "menu", result{"shop_ref": "invented"}).check(t, "error.code", "shop_changed")
	c.call(t, "item", result{"item_ref": "invented"}).check(t, "error.code", "unverified_shop")
	c.call(t, "cart_update", result{"cart_version": "invented", "targets": []result{{"item_ref": "item_0123456789abcdef01234567", "quantity": 1}}}).check(t, "reason", "unverified_shop")
	offers := c.call(t, "promotions", nil)
	offers.check(t, "read_only", true)
	offers.check(t, "coverage", "partial")
	for _, o := range []result{menu, cart, offers} {
		o.check(t, "shop.shop_ref", nil)
		o.check(t, "cart_version", nil)
		o.check(t, "quote_ref", nil)
		if strings.Contains(fmt.Sprint(o), "dish-private") {
			t.Fatal("returned raw id")
		}
	}
	rules := offers.rows(t, "offers", 3)
	rules[0].check(t, "source", "shop_label")
	rules[0].check(t, "threshold_fen", 3500)
	rules[1].check(t, "discount_fen", 200)
	rules[2].check(t, "source", "voucher")
	rules[2].check(t, "threshold_fen", 1600)
	rules[2].check(t, "discount_fen", 900)
	rules[2].check(t, "selected", nil)
	if site.requestCount() != before || b.eval(t, "window.taps") != "0" {
		t.Fatal("preview clicked or loaded a page")
	}

	site.set(path, body+previewEmpty+previewEnd)
	b.mustOpen(t, site.url(path))
	empty := c.call(t, "promotions", nil)
	empty.check(t, "cart.coverage", "empty")
	empty.check(t, "cart.count", 0)
	empty.check(t, "cart.estimated_fen", nil)
	last := empty.rows(t, "offers", 5)[4]
	last.check(t, "source", "footer")
	last.check(t, "threshold_fen", 2600)
	last.check(t, "discount_fen", 1200)
	last.check(t, "gap_fen", nil)
}

func TestShoppingH5Boundaries(t *testing.T) {
	site, b := startFake(t, "--disable-crashpad-for-testing")
	c := connectShopping(t, b)
	const path = "/shop/index"
	load := func(body string) {
		t.Helper()
		site.set(path, body+previewEnd)
		b.mustOpen(t, site.url(path))
	}
	const progress = `<div class="cart__promotion__wrapper"><div class="promotion-progress-item"><span class="promotion-progress-item-current">已减1.4</span><span class="promotion-progress-item-inner">已减1.4</span></div><span>现在下单，即享优惠</span></div>`
	bar := strings.Replace(previewSelected, `<div class="cart__delivery">`, `<div class="cart__delivery"><div class="cart__delivery--promotion">共优惠 ¥ 0.6</div>`, 1)
	const body = previewHeader + previewDish + previewBar
	load(body + progress + bar + previewDrawer)
	got := c.call(t, "promotions", nil)
	got.check(t, "cart.progress_reduction_fen", 140)
	got.check(t, "cart.footer_discount_fen", 60)
	got.check(t, "cart.estimated_fen", 0)
	got.rows(t, "offers", 3)

	load(body + `<div class="cart__promotion__wrapper">再买 2<span>.50</span> 元再减 5 元</div>` + previewSelected)
	closed := c.call(t, "promotions", nil)
	closed.check(t, "cart.count", 1)
	closed.check(t, "cart.subtotal_fen", nil)
	closed.check(t, "cart.packaging_fen", nil)
	closed.rows(t, "cart.lines", 0)
	next := closed.rows(t, "offers", 4)[0]
	next.check(t, "source", "footer")
	next.check(t, "gap_fen", 250)
	next.check(t, "discount_fen", 500)
	next.check(t, "threshold_fen", nil)

	load(body + strings.Replace(previewSelected, "number\">1", "number\">2", 1) + strings.Replace(previewDrawer, "cartNum\">1", "cartNum\">2", 1))
	two := c.call(t, "cart", nil)
	two.rows(t, "cart.lines", 1)[0].check(t, "unit_fen", nil)
	two.check(t, "cart.subtotal_fen", nil)

	bad := strings.Replace(previewDish, "双选便当", "测试路31号楼205室 13800000000", 1)
	fault := strings.Replace(previewDish, `class="menuItem--info-price-text fraction"`, `style="text-decoration:line-through" class="menuItem--info-price-text fraction"`, 1)
	load(previewHeader + bad + fault + previewBar + previewEmpty + previewSelected)
	c.call(t, "cart", nil).check(t, "cart.count", nil)
	r := c.call(t, "menu", nil)
	r.rows(t, "items", 1)[0].check(t, "minimum_fen", nil)
	if strings.Contains(fmt.Sprint(r), "1380000") {
		t.Fatal("private data")
	}
	load(body + previewSelected + `<div class="login-required">请验证</div>`)
	for _, op := range []string{"cart", "menu", "promotions"} {
		c.call(t, op, nil).check(t, "error.code", "human_confirmation_required")
	}
	load(strings.Replace(body, `<div class="shic2-shop-name">`, `<div class="shic2-shop-name">另一家</div><div class="shic2-shop-name">`, 1) + previewSelected)
	c.call(t, "menu", nil).check(t, "error.code", "unverified_shop")
	c.call(t, "cart", nil).check(t, "cart.count", nil)
}

func TestShoppingH5Evidence(t *testing.T) {
	site, b := startFake(t, "--disable-crashpad-for-testing")
	c := connectShopping(t, b)
	const path = "/shop/index"
	load := func(body string) {
		t.Helper()
		site.set(path, previewHeader+previewDish+previewBar+body+previewEnd)
		b.mustOpen(t, site.url(path))
	}
	t.Run("visual price and scope", func(t *testing.T) {
		bar := strings.NewReplacer(
			`cart__selected_price">0`, `cart__selected_price">21<span aria-hidden="true">.90</span>`,
			"免配送费", `<span aria-hidden="true">不</span>免配送费`,
		).Replace(previewSelected)
		drawer := strings.Replace(previewDrawer, ">0.60</span>", `>0.60<span aria-hidden="true">起</span></span>`, 1)
		load(bar + drawer)
		r := c.call(t, "cart", nil)
		r.check(t, "cart.estimated_fen", nil)
		r.check(t, "cart.delivery_fen", nil)
		r.check(t, "cart.subtotal_fen", nil)
	})
	t.Run("visual quantities", func(t *testing.T) {
		load(strings.Replace(previewSelected, `number">1`, `number">1<span aria-hidden="true">2</span>`, 1) + previewDrawer)
		c.call(t, "cart", nil).check(t, "cart.count", nil)
	})
	t.Run("two hints", func(t *testing.T) {
		load(`<div class="cart__promotion__wrapper"><span>再买0.10元再减7元</span><span>再买8.10再减10</span></div>` + previewSelected)
		p := c.call(t, "promotions", nil)
		r := p.rows(t, "cart.hints", 2)
		r[0].check(t, "gap_fen", 10)
		r[0].check(t, "discount_fen", 700)
		r[1].check(t, "gap_fen", 810)
		r[1].check(t, "discount_fen", 1000)
		p.rows(t, "offers", 5)[0].check(t, "source", "footer")
	})
	t.Run("progress and hint", func(t *testing.T) {
		load(`<div class="cart__promotion__wrapper"><span class="promotion-progress-item-current">已减0.5</span><span>再买 2<b>.90</b>元再减 5 元</span></div>` + previewSelected)
		r := c.call(t, "cart", nil)
		r.check(t, "cart.progress_reduction_fen", 50)
		r.rows(t, "cart.hints", 1)[0].check(t, "gap_fen", 290)
	})
	t.Run("invalid hint", func(t *testing.T) {
		load(`<div class="cart__promotion__wrapper"><span>再买3再减4</span><span aria-hidden="true">已过期</span></div>` + previewSelected)
		c.call(t, "cart", nil).rows(t, "cart.hints", 0)
	})
	t.Run("challenge", func(t *testing.T) {
		load(previewSelected + `<div role="dialog" aria-label="安全验证">请完成安全验证</div>`)
		for _, op := range []string{"cart", "menu", "promotions"} {
			t.Run(op, func(t *testing.T) {
				r := c.call(t, op, nil)
				r.check(t, "error.code", "human_confirmation_required")
				r.check(t, "shop", nil)
			})
		}
	})
}
