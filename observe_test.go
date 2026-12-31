package main

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

func TestObservePrivateEditors(t *testing.T) {
	site, b := startFake(t, "--disable-crashpad-for-testing")
	c := connectShopping(t, b)
	const path = "/shop/index"
	site.set(path, strings.Repeat("<button>加购</button>", 150)+`
	<div contenteditable="true" role="textbox" aria-label="短信验证码">917653</div>
	<div role="button">表单<div role="textbox" autocomplete="one-time-code"><span role="button" title="881733">881733</span></div></div>
	<div id="carrier"><span class="btn" title="907821">907821</span></div>
	<div contenteditable="true" aria-label="订单备注">不要香菜</div>
	<button>去结算</button>
	<script>
	  document.getElementById('carrier').attachShadow({mode:'open'}).innerHTML=
	    '<div contenteditable="true" aria-label="校验码"><slot></slot></div>';
	</script>`)
	b.mustOpen(t, site.url(path))
	for _, size := range []int{1, 8000} {
		v := c.call(t, "observe_page", result{"element_offset": 150, "max_text_chars": size})
		buf, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		body := string(buf)
		for _, secret := range []string{"917653", "881733", "907821"} {
			if strings.Contains(body, secret) {
				t.Fatalf("sensitive editor leaked on a later page (max_text_chars=%d)", size)
			}
		}
		if !strings.Contains(body, "不要香菜") || !strings.Contains(body, "去结算") {
			t.Fatal("missing ordinary note or checkout")
		}
	}
}

func TestObserveLongMenu(t *testing.T) {
	site, b := startFake(t, "--disable-crashpad-for-testing")
	c := connectShopping(t, b)
	const path = "/shop/index"
	site.set(path, strings.Repeat("<button>加购</button>", 820)+`<div id=host></div>
<script>
  window.taps=0;
  document.getElementById('host').attachShadow({mode:'open'}).innerHTML=
    '<div class="cart__wrapper"><span class="cart__settle" onclick="window.taps++">去结算</span></div>';
</script>`)
	b.mustOpen(t, site.url(path))
	before := site.requestCount()
	// The default stays compact and explicit old limits keep their prefix.
	legacy := c.call(t, "observe_page", nil)
	if list, _ := legacy["interactive"].([]any); len(list) != 120 {
		t.Fatalf("default returned %d", len(list))
	}
	short := c.call(t, "observe_page", result{"max_elements": 150})
	if list, _ := short["interactive"].([]any); len(list) != 150 {
		t.Fatalf("explicit 150 returned %d", len(list))
	}
	wide := c.call(t, "observe_page", result{"max_elements": 1000})
	items, _ := wide["interactive"].([]any)
	if len(items) != 821 {
		t.Fatalf("footer after 820 controls: got %d refs, want 821", len(items))
	}
	end := result(items[820].(map[string]any))
	end.check(t, "label", "去结算")
	end.check(t, "ref", "e821")
	if site.requestCount() != before || b.eval(t, "window.taps") != "0" {
		t.Fatal("observing changed the page")
	}
	c.call(t, "click_element", result{"ref": end["ref"]}).check(t, "ok", true)
	if b.eval(t, "window.taps") != "1" {
		t.Fatal("wrong or repeated footer action")
	}
}

func TestObserveCartFocus(t *testing.T) {
	site, b := startFake(t, "--disable-crashpad-for-testing")
	c := connectShopping(t, b)
	const path = "/shop/index"
	menu := strings.Repeat(`<button class="ordinary">加购</button>`, 820)
	promo := `<div class="cart__promotion__wrapper"><span>已减 8</span><span>再买 6.5 再减 3</span><span class="makeup-btn">凑单</span></div>`
	script := `<script>
	  window.reads=0;
	  const rect=Element.prototype.getBoundingClientRect;
	  Element.prototype.getBoundingClientRect=function(){
	    if(this.classList.contains('ordinary'))window.reads++;
	    return rect.call(this);
	  };
	</script>`
	// Both observations see exactly the same open shadow tree.
	tail := previewHeader + menu + `<button>清空</button><span>地址信息别带出</span>` + previewBar + promo +
		strings.Replace(previewSelected, "未选必选品", "去结算", 1) + `</div></div></div>`
	site.set(path, `<div id="host"></div><script>
	    window.taps=0;
	    const sr=host.attachShadow({mode:'open'});
	    sr.innerHTML=`+literal(tail)+`;
	    sr.addEventListener('click',e=>{if(e.target.textContent==='凑单')window.taps++});
	  </script>`+script)
	b.mustOpen(t, site.url(path))
	before := site.requestCount()
	full := c.call(t, "observe_page", result{"max_elements": 1000})
	if n := len(full["interactive"].([]any)); n < 822 {
		t.Fatalf("pressure fixture too small: %d", n)
	}
	baseline := b.eval(t, "window.reads")
	b.eval(t, "window.reads=0")
	r := c.call(t, "observe_page", result{"scope": "cart"})
	r.check(t, "scope", "cart")
	r.check(t, "text", "测试小馆（南店）")
	r.check(t, "next_element_offset", nil)
	controls := r.rows(t, "interactive", 2)
	controls[0].check(t, "label", "凑单")
	controls[1].check(t, "label", "去结算")
	buf, _ := json.Marshal(r)
	large, _ := json.Marshal(full)
	reads := b.eval(t, "window.reads")
	t.Logf("820 menu buttons: response bytes %d -> %d, unrelated button layout reads %s -> %s", len(large), len(buf), baseline, reads)
	if reads != "0" || baseline == "0" || len(buf) > 800 || strings.Contains(string(buf), "地址信息") ||
		site.requestCount() != before || b.eval(t, "window.taps") != "0" {
		t.Fatal("scoped observation read unrelated controls, leaked text or navigated")
	}
	c.call(t, "click_element", result{"ref": "e815"}).check(t, "error.code", "stale_ref")
	c.call(t, "click_element", result{"ref": controls[0]["ref"]}).check(t, "ok", true)
	if b.eval(t, "window.taps") != "1" {
		t.Fatal("wrong or repeated shopping action")
	}
	shop := c.call(t, "promotions", nil)
	shop.check(t, "cart.checkout_entry", "enabled")
	shop.rows(t, "cart.hints", 1)[0].check(t, "gap_fen", 650)
	shop.check(t, "cart_version", nil)
}

func TestObserveCartControls(t *testing.T) {
	site, b := startFake(t, "--disable-crashpad-for-testing")
	c := connectShopping(t, b)
	const path = "/shop/index"
	read := func(html string) result {
		site.set(path, html)
		b.mustOpen(t, site.url(path))
		return c.call(t, "observe_page", result{"scope": "cart"})
	}
	body := h5Addons(h5Addon("别把后台菜单带出来", "3.5"))
	r := read(body)
	controls := r.rows(t, "interactive", 4)
	for i, label := range []string{"全部", "5元以下", "5-10元", "去结算"} {
		controls[i].check(t, "label", label)
	}
	if b.eval(t, "window.taps") != "0" {
		t.Fatal("observation changed the cart")
	}
	r = c.call(t, "observe_page", result{"scope": "cart", "max_elements": 2})
	r.check(t, "next_element_offset", 2)
	r = c.call(t, "observe_page", result{"scope": "cart", "element_offset": 2})
	r.rows(t, "interactive", 2)[0].check(t, "ref", "e3")
	c.call(t, "click_element", result{"ref": "e1"}).check(t, "error.code", "stale_ref")
	c.call(t, "observe_page", result{"scope": "arbitrary"}).check(t, "error.code", "invalid_scope")
	read(body+`<div role="dialog">请完成安全验证</div>`).check(t, "error.code", "human_confirmation_required")
	read(strings.Replace(body, `class="cart__settle"`, `class="cart__settle" aria-label="提交订单"`, 1)).rows(t, "interactive", 3)
	bad := previewHeader + previewBar + `<div class="cart__promotion__wrapper"><button>一键<span>凑单</span></button></div>` +
		strings.Replace(previewSelected, "未选必选品", "去结算", 1) + previewEnd
	read(bad).rows(t, "interactive", 1)[0].check(t, "label", "去结算")
	site.set("/checkout/index", h5BillFixture)
	b.mustOpen(t, site.url("/checkout/index"))
	c.call(t, "observe_page", result{"scope": "cart"}).check(t, "error.code", "not_cart_page")
}

func TestObserveCartIsolation(t *testing.T) {
	site, b := startFake(t, "--disable-crashpad-for-testing")
	c := connectShopping(t, b)
	const path = "/shop/index"
	body := previewHeader + previewBar + `<div class="cart__wrapper"><button class="cart__settle">去结算</button></div>` + previewEnd
	for _, bad := range []string{
		"<form>" + body + "</form>",
		`<form id="other"></form>` + strings.Replace(body, "<button", `<button form="other"`, 1),
		`<div title="提交订单">` + body + "</div>",
		strings.Replace(body, `class="shop__cart"`, `class="shop__cart" aria-label="立即支付"`, 1),
	} {
		site.set(path, bad)
		b.mustOpen(t, site.url(path))
		v := c.call(t, "observe_page", result{"scope": "cart"})
		if items, ok := v["interactive"].([]any); !ok || len(items) != 0 {
			t.Errorf("offered indirect submission: %v", items)
		}
	}
	site.set(path, body)
	b.mustOpen(t, site.url(path))
	r := c.call(t, "observe_page", result{"scope": "cart"}).rows(t, "interactive", 1)[0]
	b.eval(t, `(()=>{const f=document.createElement('form');f.onsubmit=e=>e.preventDefault();f.id='newform';document.body.append(f);document.querySelector('button').setAttribute('form',f.id);return true})()`)
	c.call(t, "click_element", result{"ref": r["ref"]}).check(t, "error.code", "stale_ref")
	if b.eval(t, "window.taps") != "0" {
		t.Fatal("clicked a control that had become a submit button")
	}
}

func TestObserveCartNestedSubmit(t *testing.T) {
	site, b := startFake(t, "--disable-crashpad-for-testing")
	c := connectShopping(t, b)
	const path = "/shop/index"
	const plain = `<div id="target" class="cart__settle">去结算</div>`
	const submit = `<form onsubmit="event.preventDefault()"><button style="width:100%">去结算</button></form>`
	const attach = `document.getElementById('target').attachShadow({mode:'open'}).innerHTML=`
	read := func(markup string) result {
		site.set(path, previewHeader+previewBar+`<div class="cart__wrapper">`+markup+`</div>`+previewEnd)
		b.mustOpen(t, site.url(path))
		return c.call(t, "observe_page", result{"scope": "cart"})
	}
	// Do not offer the outer control if a click would land on a submitter,
	// including a light-DOM form assigned to a slot inside the target.
	for _, tc := range []struct{ name, markup string }{
		{"host", plain + "<script>" + attach + literal(submit) + "</script>"},
		{"slot", `<div id="wrap">` + submit + `</div><script>
		  document.getElementById('wrap').attachShadow({mode:'open'}).innerHTML=
		    '<div class="cart__settle"><slot></slot></div>';</script>`},
	} {
		r := read(tc.markup)
		if items, ok := r["interactive"].([]any); !ok || len(items) != 0 {
			t.Errorf("%s: offered indirect submission: %v", tc.name, items)
		}
	}
	// Refresh the hit test if a previously plain target acquires a nested
	// form. The synthetic form also prevents submission as a backstop.
	ref := read(plain).rows(t, "interactive", 1)[0]["ref"]
	b.eval(t, "(()=>{"+attach+literal(submit)+";return true})()")
	c.call(t, "click_element", result{"ref": ref}).check(t, "error.code", "stale_ref")
	if b.eval(t, "window.taps") != "0" {
		t.Fatal("clicked the new nested button")
	}
}

func TestObserveCartAccountBoundary(t *testing.T) {
	site, b := startFake(t, "--disable-crashpad-for-testing")
	c := connectShopping(t, b)
	const path = "/shop/index"
	site.set(path, checkoutShop()+`<script>
	  window.privateReads=0;
	  for(const el of document.querySelectorAll('.delivery-address,.cart-items,.cart-list')){
	    const old=el.getBoundingClientRect.bind(el);
	    el.getBoundingClientRect=()=>{window.privateReads++;return old()};
	  }</script>`)
	site.set(checkoutPath, strings.Replace(strings.Replace(checkoutFixture(), "请选择", "无需餐具", 1), "2026-12-31 11:10–11:30", "尽快送达", 1))
	b.mustOpen(t, site.url(path))
	c.call(t, "cart", nil).ref(t, "cart_version")
	b.mustOpen(t, site.url(checkoutPath))
	ref := c.call(t, "checkout", nil).ref(t, "quote_ref")
	compare := func() result { return c.call(t, "compare", result{"quote_refs": []any{ref}}) }
	b.mustOpen(t, site.url(path))
	b.eval(t, "window.privateReads=0")
	c.call(t, "observe_page", result{"scope": "cart"})
	if b.eval(t, "window.privateReads") != "0" {
		t.Error("cart navigation read address or ordinary cart details")
	}
	if got := compare().rows(t, "results", 1)[0]; !strings.Contains(fmt.Sprint(got["unverified"]), "historical_snapshot") {
		t.Error("leaving checkout did not retire quote")
	}
	b.eval(t, `document.querySelector('.current-account').dataset.accountId='new'`)
	c.call(t, "observe_page", result{"scope": "cart"})
	compare().check(t, "error.code", "quote_unavailable")
}

func TestObserveControlPages(t *testing.T) {
	site, b := startFake(t, "--disable-crashpad-for-testing")
	c := connectShopping(t, b)
	const path = "/shop/index"
	site.set(path, strings.Repeat("<button><span>加购</span></button>", 1000)+`
	<input type="tel" placeholder="短信验证码" value="917653">
	<button onclick="window.sent++">提交订单</button>
	<div id="footer"></div><script>
	window.sent=0;
	document.getElementById('footer').attachShadow({mode:'open'}).innerHTML=
	  '<span class="cart__settle">去结算</span><i aria-label="查看购物车" class="cart-icon" style="display:block;width:12px;height:12px"></i>';
	</script>`)
	b.mustOpen(t, site.url(path))
	before := site.requestCount()
	first := c.call(t, "observe_page", result{"max_elements": 999999})
	first.check(t, "next_element_offset", 1000)
	first.rows(t, "interactive", 1000)[999].check(t, "ref", "e1000")
	second := c.call(t, "observe_page", result{"element_offset": first["next_element_offset"], "max_elements": 2})
	second.check(t, "next_element_offset", 1002)
	rows := second.rows(t, "interactive", 2)
	rows[0].check(t, "ref", "e1001")
	if strings.Contains(rows[0]["label"].(string), "917653") {
		t.Fatal("exposed a sensitive value on a later page")
	}
	rows[1].check(t, "label", "提交订单")
	c.call(t, "click_element", result{"ref": rows[1]["ref"]}).check(t, "error.code", "human_confirmation_required")
	c.call(t, "click_element", result{"ref": "e1"}).check(t, "error.code", "stale_ref")
	last := c.call(t, "observe_page", result{"element_offset": second["next_element_offset"], "max_elements": 2})
	last.check(t, "next_element_offset", nil)
	tail := last.rows(t, "interactive", 2)
	tail[0].check(t, "label", "去结算")
	tail[0].check(t, "ref", "e1003")
	tail[1].check(t, "label", "查看购物车")
	c.call(t, "observe_page", result{"element_offset": 9999}).check(t, "error.code", "invalid_offset")
	c.call(t, "observe_page", result{"element_offset": -1}).check(t, "error.code", "invalid_offset")
	if site.requestCount() != before || b.eval(t, "window.sent") != "0" {
		t.Fatal("paging caused navigation or submission")
	}
	// The lookahead must not advertise or tag an unusable five-digit ref.
	b.eval(t, `(()=>{document.body.innerHTML='<button>下一项</button>'.repeat(10000);return true})()`)
	end := c.call(t, "observe_page", result{"element_offset": 9998, "max_elements": 1000})
	end.rows(t, "interactive", 1)[0].check(t, "ref", "e9999")
	end.check(t, "elements_truncated", true)
	end.check(t, "next_element_offset", nil)
	if b.eval(t, `document.querySelectorAll('[data-eleme-ref]').length`) != "1" {
		t.Fatal("tagged an unreturned control")
	}
}
