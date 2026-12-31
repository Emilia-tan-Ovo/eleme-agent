package main

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

// The home list and the result list render their headings and costs in
// different orders. No account, branch or address identifiers are provided.
const h5HomeCard = `<article class="card-takeaway-big"><b class="card-takeaway__title">便当（东店）</b>
 <div class="card-takeaway__store-info"><div class="card-takeaway__store-point-container">4.8<span class="card-takeaway__store-point-unit">分</span></div>
 <span class="card-takeaway__store-sell">月售3200+</span>
 <span class="card-takeaway__store-distance">21分钟</span><span class="card-takeaway__store-time">1.6km</span></div>
 <span class="card-takeaway__delivery-start">起送¥0</span><span class="card-takeaway__delivery-fee">免配送费</span><span>校园送</span>
 <div><span class="card-takeaway__tag-holder">15减9</span><span class="card-takeaway__tag-holder">25减12</span>
 <span class="card-takeaway__combine-tag">15减9</span><span class="card-takeaway__combine-tag">25减12</span></div></article>`

// Search places the featured strip *beside* the merchant, not inside it.
const h5ResultCard = `<article class="mat_shopmode-shop-dragfood-wrapper">
 <div class="mat_shopmode-shop-item"><header><b class="mat_shopmode-shop-item-r-title-text">便当（西店）</b><em>校园送</em></header>
 <div class="mat_shopmode-shop-item-r-des1"><span class="text-tag-selector">月售 <i>1800</i><b>+</b></span><span class="text-tag-selector begin-send-time">起送 ¥<em>20</em></span>
   <span class="text-tag-selector piecewiseAgentFee">配送 <i>约¥0.7</i></span><s class="text-tag-selector noSubsidyFee">¥<i>4.2</i></s>
   <span class="text-tag-selector">26分钟</span><span class="text-tag-selector">870m</span></div>
 <div class="mat_shopmode-shop-item-r-des-l-rating-new"><span>4.7</span>分</div>
 <div><span class="card-takeaway__tag-holder">15减8</span><span class="card-takeaway__combine-tag">25减9</span><span>2元店铺红包</span><span>返3元红包</span></div></div>
 <section><div class="shopmode-dragfood-item"><i>招牌</i><span class="shopmode-food-item-des">香卤<b>鸡腿</b>配时蔬</span>
   <div class="shopmode-food-item-price"><span>¥</span><span>12.8</span><i>预估价</i></div></div>
   <div class="shopmode-dragfood-item"><span class="shopmode-food-item-des">烧鸭饭</span><div class="shopmode-food-item-price"><span>¥</span><span>9.1</span><i>会员价</i></div></div></section>
 <div>左滑进店</div></article>`

func TestShoppingH5Search(t *testing.T) {
	site, b := startFake(t, "--disable-crashpad-for-testing")
	c := connectShopping(t, b)
	open := func(path, html string) {
		site.set(path, `<div>测试路31号楼205室</div><input value="不要返回这个值">
		 <main id="root"></main><script>
		   document.getElementById('root').attachShadow({mode:'open'}).innerHTML=`+literal(html)+`;
		   window.taps=0;document.addEventListener('click',()=>window.taps++)
		 </script>`)
		b.mustOpen(t, site.url(path))
	}
	open("/index/index", "<div>为你推荐附近的商家</div>"+h5HomeCard+h5ResultCard)
	r := c.call(t, "search", nil)
	r.check(t, "read_only", true)
	r.check(t, "coverage", "partial")
	card := r.rows(t, "shops", 1)[0]
	card.check(t, "name", "便当（东店）")
	card.check(t, "rating", "4.8")
	card.check(t, "monthly_sales", "3200+")
	card.check(t, "distance_m", 1600)
	card.check(t, "minimum_fen", 0)
	card.check(t, "delivery_fen", 0)
	card.check(t, "packaging_fen", nil)
	card.check(t, "shop_ref", nil)
	card.rows(t, "tiers", 2)[1].check(t, "discount_fen", 1200)

	open("/search/index", h5HomeCard+h5ResultCard+strings.Replace(h5ResultCard, "西店", "南店", 1))
	before := site.requestCount()
	r = c.call(t, "search", result{"page_size": 1})
	r.check(t, "loaded", 2)
	r.check(t, "next_offset", 1)
	r.check(t, "next_cursor", nil)
	card = r.rows(t, "shops", 1)[0]
	card.check(t, "name", "便当（西店）")
	card.check(t, "monthly_sales", "1800+")
	card.check(t, "rating", "4.7")
	card.check(t, "eta_minutes", 26)
	card.check(t, "distance_m", 870)
	card.check(t, "minimum_fen", 2000)
	card.check(t, "delivery_fen", nil)
	card.check(t, "delivery_estimate_fen", 70)
	card.rows(t, "tiers", 2)[1].check(t, "threshold_fen", 2500)
	dishes := card.rows(t, "featured", 2)
	dishes[0].check(t, "name", "香卤鸡腿配时蔬")
	dishes[0].check(t, "estimate_fen", 1280)
	dishes[0].check(t, "listed_fen", nil)
	dishes[1].check(t, "estimate_fen", nil)
	dishes[1].check(t, "listed_fen", nil)
	c.call(t, "search", result{"offset": 1}).rows(t, "shops", 1)[0].check(t, "name", "便当（南店）")
	c.call(t, "search", result{"dish_query": "鸡腿", "query": "南店"}).check(t, "loaded", 1)
	c.call(t, "search", result{"dish_query": "龙虾"}).check(t, "loaded", 0)
	c.call(t, "search", result{"cursor": "forged"}).check(t, "error.code", "stale_cursor")
	if strings.Contains(fmt.Sprint(r), "205室") || strings.Contains(fmt.Sprint(r), "这个值") ||
		b.eval(t, "window.taps") != "0" || site.requestCount() != before {
		t.Fatal("search left the visible results or disclosed private fields")
	}
	plain := strings.Replace(h5ResultCard, `<span>12.8</span><i>预估价</i>`, `<span>23</span><b>.8</b>`, 1)
	open("/search/index", plain)
	dish := c.call(t, "search", result{"dish_query": "鸡腿"}).rows(t, "shops", 1)[0].rows(t, "featured", 2)[0]
	dish.check(t, "listed_fen", 2380)
	dish.check(t, "estimate_fen", nil)
	for _, tc := range []struct {
		name, label string
		estimate    any
	}{
		{"member", `<i>会员价</i>`, nil},
		{"member split", `<i aria-hidden="true">会</i><span>员价</span>`, nil},
		{"estimate", `<i>预估价</i>`, 910},
		{"conditional", `<i>仅限新客</i>`, nil},
		{"mixed", `<i>会员价</i>预估价`, nil},
		{"more digits", `<i>.90</i>`, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			open("/search/index", strings.Replace(plain, `<i>会员价</i></div>`, `</div>`+tc.label, 1))
			items := c.call(t, "search", nil).rows(t, "shops", 1)[0].rows(t, "featured", 2)
			items[0].check(t, "listed_fen", 2380)
			items[1].check(t, "listed_fen", nil)
			items[1].check(t, "estimate_fen", tc.estimate)
		})
	}
	// Even a plausible price is not evidence of a restaurant when
	// the shared carousel has two different merchant headers.
	conflict := strings.Replace(plain, "<section>", `<div class="mat_shopmode-shop-item"><b class="mat_shopmode-shop-item-r-title-text">相邻小店</b></div><section>`, 1)
	open("/search/index", conflict)
	c.call(t, "search", result{"dish_query": "鸡腿"}).check(t, "loaded", 0)
}

func TestShoppingH5ListingEvidence(t *testing.T) {
	site, b := startFake(t, "--disable-crashpad-for-testing")
	c := connectShopping(t, b)
	const path = "/index/index"
	site.set(path, "<main id='cards'></main>")
	b.mustOpen(t, site.url(path))
	load := func(body string) result {
		t.Helper()
		b.eval(t, `document.querySelector('#cards').innerHTML=`+literal(body))
		return c.call(t, "search", nil)
	}
	for _, tc := range []struct{ name, from, to, unknown string }{
		{"conditional delivery", "免配送费", `会员<b>免配送费</b>`, "delivery_fen"},
		{"free with threshold", "免配送费", `满30元<b>免配送费</b>`, "delivery_fen"},
		{"conflicting charges", "免配送费", `免配送费</span><span class="card-takeaway__delivery-fee">配送¥3`, "delivery_fen"},
		{"part of another value", "起送¥0", `<i>起送¥0</i>50`, "minimum_fen"},
		{"decorative fragment", "起送¥0", `<b>起送¥0</b><em aria-hidden="true">.50</em>`, "minimum_fen"},
		{"conflicting ETA", "21分钟", `21分钟</span><span class="card-takeaway__store-distance">35分钟`, "eta_minutes"},
		{"cancelled ETA", "21分钟", `<s>21分钟</s>`, "eta_minutes"},
		{"member sales", "月售3200+", `<b>月售3200+</b>份套餐`, "monthly_sales"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := load(strings.Replace(h5HomeCard, tc.from, tc.to, 1))
			r.rows(t, "shops", 1)[0].check(t, tc.unknown, nil)
		})
	}
	sales := strings.Replace(h5HomeCard, "便当（东店）", "小吃", 1)
	sales = strings.Replace(sales, "起送¥0", `<i>起送¥0</i>.50`, 1)
	sales = strings.Replace(sales, "1.6km", `<span hidden>2.2km</span><span>850m</span>`, 1)
	sales = strings.Replace(sales, "15减9", "<s>19减18</s>", 1)
	r := load(sales + strings.Replace(h5HomeCard, "便当（东店）", "测试街31号楼302室", 1))
	q := r.rows(t, "shops", 1)[0]
	q.check(t, "distance_m", 850)
	q.check(t, "minimum_fen", 50)
	q.rows(t, "tiers", 2)
	if strings.Contains(fmt.Sprint(r), "302室") {
		t.Fatal("address in a heading escaped")
	}
	c.call(t, "search", result{"offset": -1}).check(t, "error.code", "invalid_filter")
	c.call(t, "search", result{"offset": 1, "cursor": "mixed"}).check(t, "error.code", "invalid_filter")
	load(`<div class="captcha">验证</div>`+h5ResultCard).check(t, "error.code", "human_confirmation_required")
	load(`<div role="dialog">访问过于频繁</div>`+h5HomeCard).check(t, "error.code", "human_confirmation_required")
}

// Instrument price text in a synthetic directory. Counting loaded matches
// can read headings, but must not parse pricing from hundreds of other cards.
func TestShoppingH5ListingWindow(t *testing.T) {
	site, b := startFake(t, "--disable-crashpad-for-testing")
	c := connectShopping(t, b)
	const path = "/search/index"
	card := strings.Replace(h5ResultCard, ">12.8<", ` data-watch>12.8<`, 1)
	site.set(path, strings.Repeat(card, 120)+`<script>
	  window.priceReads=new Set();
	  for(const [i,el] of [...document.querySelectorAll('[data-watch]')].entries()){
	    const value=el.firstChild.nodeValue;
	    Object.defineProperty(el.firstChild,'nodeValue',{get:()=>{priceReads.add(i);return value}})
	  }
	</script>`)
	b.mustOpen(t, site.url(path))
	before := site.requestCount()
	start := time.Now()
	r := c.call(t, "search", result{"query": "便当", "dish_query": "鸡腿", "offset": 5, "page_size": 2})
	t.Logf("two cards of 120: %v", time.Since(start))
	r.check(t, "loaded", 120)
	r.check(t, "next_offset", 7)
	r.rows(t, "shops", 2)[0].rows(t, "featured", 2)[0].check(t, "estimate_fen", 1280)
	if got := b.eval(t, `[...priceReads].join(',')`); got != "5,6" || before != site.requestCount() {
		t.Fatalf("price reads beyond requested window, or requests: %s", got)
	}
}
