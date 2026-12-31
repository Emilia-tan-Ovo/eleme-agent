package main

import (
	"fmt"
	"strings"
	"testing"
)

// Synthetic visible fields only. In particular the second "合计" is the
// sticky summary, the advertised delivery service is NOT a charge.
const h5BillFixture = `
<div class="chk-body">
  <div class="announcement-swiper-item">10:30 开始配送</div>
  <div class="checkout-tab"><div class="checkout-tab__btn-active">外卖配送</div><div>到店自取</div></div>
  <div>隐私住址 12344321</div><textarea>私人备注</textarea>
  <div class="checkout-delivey-time__text">选择送达时间</div>
  <div class="bundle-sales__wrapper2">超过09:01起赔<span>¥0.42</span></div>
  <div class="food-list"><div class="food-list__title">测试小馆（西店）</div>
    <div class="food-item">
      <span class="food-item__title-text-checkout">青椒鸡肉饭</span>
      <span class="food-item__subTitle">少辣/炒菜</span><span class="food-item__number">× 1</span>
      <div class="food-item__price-upper"><s class="food-item__origin-price">¥40</s><b>¥</b><b>28</b><b>.90</b></div>
      <div class="food-item__final_price">到手价 ¥13.30</div>
    </div>
    <div class="food-item"><span class="food-item__title-text-checkout">凉拌黄瓜</span>
      <span class="food-item__number">× 1</span><div class="food-item__price-upper">¥1.2</div></div>
    <div class="food-item"><span class="food-item__title-text-checkout">不需要餐具</span>
      <span class="food-item__number">× 1</span><div class="food-item__price-upper">¥0</div></div>
  </div>
  <div class="food-extra">
    <div class="food-extra__fee-item"><span class="food-extra__fee-item-name">打包费</span><span class="food-extra__priceLayout">¥ 2</span></div>
    <div class="food-extra__fee-item"><span class="food-extra__fee-item-name">配送费</span><span>免配送费</span><s>¥8</s><span class="food-extra__priceLayout">¥0</span></div>
    <div class="food-extra__hongbao"><span class="food-extra__hongbao-left">店铺活动/券</span><span class="food-extra__hongbao-right-content">-¥ 4.6</span></div>
    <div class="food-extra__hongbao"><span class="food-extra__hongbao-left">闪购红包</span><span class="food-extra__hongbao-right-content">-¥ 12</span></div>
    <div class="food-extra__fee__item">满返红包 实付12元返2元</div>
  </div>
  <div class="food-extra__num"><span class="food_coupon_item_title">合计</span><div class="food-extra__favour"><span class="food-extra__discount">已优惠 ¥30</span>¥ 15.50</div></div>
  <div class="tableware__content333">您已在店内选择「无需餐具」</div>
  <div class="submit-btn__detail"><span>合计 ¥ 15</span><span>.5</span><span class="submit-btn__price">已优惠 ¥30</span></div>
  <button>立即支付</button>
</div><script>window.taps=0;document.addEventListener('click',()=>window.taps++)</script>`

func TestShoppingH5Checkout(t *testing.T) {
	site, b := startFake(t, "--disable-crashpad-for-testing")
	c := connectShopping(t, b)
	const path = "/checkout/index"
	site.set(path, h5BillFixture)
	b.mustOpen(t, site.url(path))
	before := site.requestCount()
	r := c.call(t, "checkout", result{"mode": "inspect"})
	r.check(t, "bill.total_fen", 1550)
	r.check(t, "bill.goods_fen", 3010)
	r.check(t, "bill.packaging_fen", 200)
	r.check(t, "bill.delivery_fen", 0)
	r.check(t, "bill.store_discount_fen", 460)
	r.check(t, "bill.voucher_fen", 1200)
	r.check(t, "bill.extras_fen", nil)
	r.check(t, "bill.calculated_fen", 1550)
	r.check(t, "bill.difference_fen", 0)
	r.check(t, "bill.count", 3)
	r.check(t, "bill.coverage", "partial")
	r.check(t, "shop.name", "测试小馆（西店）")
	r.check(t, "delivery_mode", "delivery")
	r.check(t, "delivery_prompt", "选择送达时间")
	r.check(t, "delivery_notice", "10:30 开始配送")
	r.check(t, "delivery_time", nil)
	r.check(t, "tableware", "无需餐具")
	r.check(t, "read_only", true)
	r.check(t, "navigation", "none")
	r.check(t, "ready_for_review", false)
	r.check(t, "checkout_version", nil)
	r.check(t, "quote_ref", nil)
	r.check(t, "cart_match", nil)
	r.check(t, "address_match", nil)
	items := r.rows(t, "bill.lines", 3)
	items[0].check(t, "name", "青椒鸡肉饭")
	items[0].check(t, "spec", "少辣/炒菜")
	items[0].check(t, "unit_fen", 2890)
	items[0].check(t, "item_ref", nil)
	items[2].check(t, "unit_fen", 0)
	if strings.Contains(fmt.Sprint(r), "12344321") || strings.Contains(fmt.Sprint(r), "私人备注") ||
		site.requestCount() != before || b.eval(t, "window.taps") != "0" {
		t.Fatal("checkout observation disclosed private data or caused a side effect")
	}
}

func TestShoppingH5CheckoutEvidence(t *testing.T) {
	site, b := startFake(t, "--disable-crashpad-for-testing")
	c := connectShopping(t, b)
	load := func(t *testing.T, html string) result {
		t.Helper()
		site.set("/checkout/index", html)
		b.mustOpen(t, site.url("/checkout/index"))
		return c.call(t, "checkout", nil)
	}
	t.Run("only delivery announcements, never insurance times", func(t *testing.T) {
		more := `<div class="announcement-swiper-item">营业时间08:01</div>`
		r := load(t, strings.Replace(h5BillFixture, "10:30 开始配送</div>", "10:30 开始配送</div>"+more, 1))
		r.check(t, "delivery_notice", "10:30 开始配送")
		r.check(t, "delivery_time", nil)
	})
	t.Run("ETA and defaults are not selections", func(t *testing.T) {
		page := strings.NewReplacer("选择送达时间", "预计 10:33-10:48 送达", "您已在店内选择「无需餐具」", "您已默认「需要餐具」").Replace(h5BillFixture)
		r := load(t, page)
		r.check(t, "delivery_estimate", "预计10:33-10:48送达")
		r.check(t, "delivery_time", nil)
		r.check(t, "delivery_prompt", nil)
		r.check(t, "tableware_default", "需要餐具")
		r.check(t, "tableware", "unknown")
		r.check(t, "ready_for_review", false)
		for _, label := range []string{"超过10:33-10:48送达起赔", "预计10:33-20:67送达", "<s>预计10:35送达</s>"} {
			load(t, strings.Replace(page, "预计 10:33-10:48 送达", label, 1)).check(t, "delivery_estimate", nil)
		}
	})
	for _, tc := range []struct{ name, from, to, unknown string }{
		{"mismatched summaries", "¥ 15.50", "¥ 11.05", "total_fen"},
		{"struck total", "¥ 15.50", "¥ 15<s>.50</s>", "total_fen"},
		{"split cashback", "-¥ 12", `-¥ 12<span aria-hidden="true">.50</span>`, "voucher_fen"},
		{"positive fee isn't a discount", "-¥ 12", "¥ 12", "voucher_fen"},
		{"duplicate amounts", "¥ 2</span>", `¥ 2</span><span class="food-extra__priceLayout">¥ 1</span>`, "packaging_fen"},
		{"no unit assumption", "× 1", "× 2", "goods_fen"},
		{"hidden extra precision", "<b>.90</b>", `<b aria-hidden="true">.90</b>`, "goods_fen"},
		{"partial line", "<b>.90</b>", `<span role="textbox">.90</span>`, "goods_fen"},
		{"cancelled fee", "打包费", "<s>打包费</s>", "packaging_fen"},
		{"busy sticky", `class="submit-btn__detail"`, `class="submit-btn__detail" aria-busy="true"`, "total_fen"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := load(t, strings.Replace(h5BillFixture, tc.from, tc.to, 1))
			r.check(t, "bill."+tc.unknown, nil)
			r.check(t, "bill.difference_fen", nil)
			r.check(t, "ready_for_review", false)
			r.check(t, "quote_ref", nil)
		})
	}
	t.Run("unmatched amount never invented as an extra", func(t *testing.T) {
		r := load(t, strings.NewReplacer("¥ 15.50", "¥ 16.50", "合计 ¥ 15", "合计 ¥ 16").Replace(h5BillFixture))
		r.check(t, "bill.difference_fen", 100)
		r.check(t, "bill.extras_fen", nil)
		r.check(t, "checkout_version", nil)
	})
	load(t, h5BillFixture+`<div role="dialog">请完成安全验证</div>`).check(t, "error.code", "human_confirmation_required")
}

func singleMealBill() string {
	// 22.80 + 1.00 + 0.70 - 1.00 - 8.00 = 15.50.
	first := strings.Index(h5BillFixture, `<div class="food-item">`)
	fees := strings.Index(h5BillFixture, `<div class="food-extra">`)
	return h5BillFixture[:first] + `<div class="food-item">
	  <span class="food-item__title-text-checkout">青椒鸡肉饭</span>
	  <span class="food-item__number">×1</span>
	  <span class="food-item__price-upper">¥22.8</span>
	  <span class="food-item__final_price">到手价 ¥13.8</span></div></div>` +
		strings.NewReplacer("¥ 2</span>", "¥ 1</span>", "免配送费", "", "¥0</span>", "¥0.7</span>", "-¥ 4.6", "-¥ 1", "-¥ 12", "-¥ 8").Replace(h5BillFixture[fees:])
}

func TestShoppingH5DiscountBesideUpsell(t *testing.T) {
	site, b := startFake(t, "--disable-crashpad-for-testing")
	c := connectShopping(t, b)
	const title = `<span class="food-extra__hongbao-left">店铺活动/券</span>`
	const amount = `<span class="food-extra__hongbao-right-content">-¥ 1</span>`
	const promo = `<em>关注可再领2元</em>`
	// The coupon for following a shop is not an applied discount.
	base := singleMealBill()
	for _, tc := range []struct {
		name, row string
		ok        bool
	}{
		{"plain", title + amount, true},
		{"in label", strings.Replace(title, "</span>", promo+"</span>", 1) + amount, true},
		{"beside amount", title + promo + amount, true},
		{"inside amount", title + strings.Replace(amount, "-¥ 1", promo+"<b>-¥</b> 1", 1), true},
		{"split badge", title + "<i>关注</i><b>可再领</b><i>2</i>元" + amount, true},
		{"two reductions", title + "<em>-¥ 2</em>" + amount, false},
		{"positive badge on wrong line", title + "<em>开会员已减2元</em>" + amount, false},
		{"promo only", title + strings.Replace(amount, "-¥ 1", promo, 1), false},
		{"wrong sign", title + promo + strings.Replace(amount, "-¥", "+¥", 1), false},
		{"unconfirmed", title + "<em>关注后可减</em>" + amount, false},
		{"fraction outside amount", title + amount + ".50", false},
		{"multiple rows", title + amount + `</div><div class="food-extra__hongbao">` + title + promo + amount, false},
		{"struck amount", title + "<s>" + amount + "</s>", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			site.set("/checkout/index", strings.Replace(base, title+amount, tc.row, 1))
			b.mustOpen(t, site.url("/checkout/index"))
			before := site.requestCount()
			r := c.call(t, "checkout", nil)
			if tc.ok {
				r.check(t, "bill.store_discount_fen", 100)
				r.check(t, "bill.calculated_fen", 1550)
				r.check(t, "bill.difference_fen", 0)
			} else {
				r.check(t, "bill.store_discount_fen", nil)
				r.check(t, "bill.difference_fen", nil)
			}
			r.check(t, "bill.total_fen", 1550)
			r.check(t, "bill.voucher_fen", 800)
			r.check(t, "read_only", true)
			r.check(t, "quote_ref", nil)
			if b.eval(t, "window.taps") != "0" || before != site.requestCount() {
				t.Fatal("inspecting a discount clicked or requested more data")
			}
		})
	}
}

func TestShoppingH5PrivateBill(t *testing.T) {
	site, b := startFake(t, "--disable-crashpad-for-testing")
	c := connectShopping(t, b)
	const base = `<span class="food-item__subTitle">少辣/炒菜</span>`
	for _, tc := range []struct{ label, html, omit string }{
		{"editor ancestor", strings.Replace(h5BillFixture, base, `<div role="textbox" aria-label="短信验证码"><span class="food-item__subTitle">729618</span></div>`, 1), "goods_fen"},
		{"editor in composed tree", strings.Replace(h5BillFixture, base, `<div id="host"><span class="food-item__subTitle">729618</span></div><script>document.getElementById('host').attachShadow({mode:'open'}).innerHTML='<div role="textbox"><slot></slot></div>'</script>`, 1), "goods_fen"},
		{"truncated inside editable", strings.Replace(h5BillFixture, "<b>.90</b>", "<span contenteditable>.90</span>", 1), "goods_fen"},
		{"busy ancestor", strings.Replace(h5BillFixture, `<div class="submit-btn__detail">`, `<div aria-busy="true"><div class="submit-btn__detail">`, 1) + "</div>", "total_fen"},
		{"struck total heading", strings.Replace(h5BillFixture, ">合计</span>", "><s>合计</s></span>", 1), "total_fen"},
		{"unexpected price in savings", strings.NewReplacer(`class="food-extra__num"`, `class="no-summary"`, `<span>.5</span><span class="submit-btn__price">已优惠 ¥30`, `<span class="submit-btn__price">.50`).Replace(h5BillFixture), "total_fen"},
	} {
		t.Run(tc.label, func(t *testing.T) {
			site.set("/checkout/index", tc.html)
			b.mustOpen(t, site.url("/checkout/index"))
			v := c.call(t, "checkout", nil)
			if strings.Contains(fmt.Sprint(v), "729618") {
				t.Fatal("leaked a private value")
			}
			v.check(t, "bill."+tc.omit, nil)
			v.check(t, "bill.difference_fen", nil)
			v.check(t, "quote_ref", nil)
		})
	}
}

func TestShoppingH5BookingEstimate(t *testing.T) {
	site, b := startFake(t, "--disable-crashpad-for-testing")
	c := connectShopping(t, b)
	const path = "/checkout/index"
	const original = `<div class="checkout-delivey-time__text">选择送达时间</div>`
	const tab = `<div class="checkout-tab"><div class="checkout-tab__btn-active">外卖配送</div><div>到店自取</div></div>`
	const now = `<div class="checkout-delivery-time-booking-2side booking_select_one"><div class="checkout-delivery-time-booking-side">
		<div class="checkout-delivery-time-booking-side_title">立即送出</div>
		<div class="checkout-delivery-time-booking-side_content"><span class="checkout-delivery-time-booking-side_subtitle">预计 11:25-11:40 送达</span></div>
	</div></div>`
	const later = `<div class="checkout-delivery-time-booking-2side"><div class="checkout-delivery-time-booking-side">
		<div class="checkout-delivery-time-booking-side_title">预约配送</div>
		<div class="checkout-delivery-time-booking-side_content"><span class="checkout-delivery-time-booking-side_subtitle">选择时间</span></div>
	</div></div>`
	const pair = `<div class="checkout-delivery-time-booking-group_body">` + now + later + `</div>`
	const panelClass = `class="checkout-delivery-time-booking-side"`
	tabPanel := func(option, selected string) string {
		return strings.Replace(option, panelClass, panelClass+` role="tab" aria-selected="`+selected+`"`, 1)
	}
	page := strings.NewReplacer(original, pair, tab, "").Replace(h5BillFixture)
	site.set(path, page)
	b.mustOpen(t, site.url(path))
	before := site.requestCount()
	for _, tc := range []struct {
		name, from, to string
		want           any
	}{
		{"immediate", pair, pair, "预计11:25-11:40送达"},
		{"panel mismatch", now + later, tabPanel(now, "false") + tabPanel(later, "true"), nil},
		{"panel inactive", now, tabPanel(now, "false"), nil},
		{"other panel selected", later, tabPanel(later, "true"), nil},
		{"panels agree", now + later, tabPanel(now, "true") + tabPanel(later, "false"), "预计11:25-11:40送达"},
		{"page pickup indicator", `<div class="chk-body">`, `<div class="current-delivery-mode">到店自取</div><div class="chk-body">`, nil},
		{"reversed", now + later, later + now, "预计11:25-11:40送达"},
		{"no selection", "booking_select_one", "", nil},
		{"selected booking", now + later, strings.Replace(now, "booking_select_one", "", 1) + strings.Replace(later, `2side"`, `2side booking_select_one"`, 1), nil},
		{"double selection", later, strings.Replace(later, `2side"`, `2side booking_select_one"`, 1), nil},
		{"two groups", pair, pair + pair, nil},
		{"duplicate immediate", now, now + now, nil},
		{"old prompt", pair, original + pair, nil},
		{"pickup", pair, strings.Replace(tab, "外卖配送", "到店自取", 1) + pair, nil},
		{"other pickup marker", pair, `<span class="current-delivery-mode">自取</span>` + pair, nil},
		{"competing modes", pair, tab + strings.Replace(tab, "外卖配送", "到店自取", 1) + pair, nil},
		{"competing booking", "booking_select_one", "booking_select_one booking_select_two", nil},
		{"disabled booking", "booking_select_one", "booking_select_one disabled", nil},
		{"competing current", later, strings.Replace(later, `2side"`, `2side" aria-current="true"`, 1), nil},
		{"same delivery", pair, tab + pair, "预计11:25-11:40送达"},
		{"unknown title", "立即送出", "超时赔付", nil},
		{"insurance", "预计 11:25-11:40 送达", "超过11:25-11:40送达起赔", nil},
		{"decorative negation", "预计 11:25-11:40 送达", `<span aria-hidden="true">非</span>预计 11:25-11:40 送达`, nil},
		{"old estimate", "预计 11:25-11:40 送达", `<s>预计 11:25-11:40 送达</s>`, nil},
		{"time out of range", "11:40", "11:71", nil},
		{"wrong side", now + later, strings.Replace(now, "预计 11:25-11:40 送达", "", 1) + strings.Replace(later, "选择时间", "预计 11:25-11:40 送达", 1), nil},
		{"conflicting selection", "booking_select_one\"", `booking_select_one" aria-selected="false"`, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b.eval(t, `document.body.innerHTML=`+literal(strings.Replace(page, tc.from, tc.to, 1)))
			r := c.call(t, "checkout", result{"mode": "inspect"})
			r.check(t, "delivery_estimate", tc.want)
			r.check(t, "delivery_time", nil)
			r.check(t, "read_only", true)
			r.check(t, "ready_for_review", false)
			r.check(t, "bill.total_fen", 1550)
			r.check(t, "quote_ref", nil)
		})
	}
	if before != site.requestCount() {
		t.Fatal("reading the estimate requested another page")
	}
}
