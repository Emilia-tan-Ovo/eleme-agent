package main

import (
	"strings"
	"testing"
	"time"
)

const slotDay = "2026-12-31"

func slotCheckout(t *testing.T, now func() time.Time) (*fakeSite, *BrowserManager, shoppingClient) {
	t.Helper()
	site, b := startFake(t, "--disable-crashpad-for-testing")
	c := connectShoppingAt(t, b, now)
	site.set("/shop/index", checkoutShop())
	site.set(checkoutPath, strings.Replace(checkoutFixture(), "2026-12-31 11:10–11:30", "尽快送达", 1)+`
 <div class="delivery-slots" style="position:fixed;top:0;left:0;width:340px;background:white">
  <section class="slot-day"><time class="date" datetime="2026-12-31">明天</time>
   <button class="time-slot"><b class="interval">11:10–11:30</b><i class="delivery-fee">配送费¥0</i></button>
   <button class="time-slot"><b class="interval">11:30–11:50</b><i class="delivery-fee">配送费¥1.20</i></button>
   <button class="time-slot" disabled><b class="interval">11:50–12:10</b><i class="delivery-fee">配送费¥0</i></button>
  </section>
  <section class="slot-day"><time class="date" datetime="2027-01-01">2027-01-01</time>
   <button class="time-slot"><b class="interval">11:30–11:50</b><i class="delivery-fee">配送费¥1.20</i></button>
  </section>
 </div>
 <script>
 window.selectedTimes=0;window.unsafeClicks=0
 const pickers=[...document.querySelectorAll('.time-slot')]
 pickers.forEach(p=>p.onclick=()=>{
  selectedTimes++
  if(window.ignoreChange)return
  document.querySelector('.delivery-time').textContent=p.closest('section').querySelector('time').dateTime+' '+p.querySelector('b').textContent
  document.querySelectorAll('.fee-amount')[2].textContent='¥1.20'
  document.querySelector('.amount-due').textContent='¥16.98'
 })
 document.querySelector('footer button').onclick=()=>unsafeClicks++
 </script>`)
	b.mustOpen(t, site.url("/shop/index"))
	c.call(t, "cart", nil).ref(t, "cart_version")
	b.mustOpen(t, site.url(checkoutPath))
	return site, b, c
}

func TestShoppingSlots(t *testing.T) {
	now := thursday().Add(-2 * time.Minute)
	site, b, c := slotCheckout(t, func() time.Time { return now })
	before := site.requestCount()
	args := result{"date": slotDay}
	late := c.call(t, "delivery_slots", args)
	late.check(t, "timezone", "Asia/Shanghai")
	times := late.rows(t, "slots", 3)
	times[0].check(t, "start", "11:10")
	times[0].check(t, "delivery_fen", 0)
	times[1].check(t, "end", "11:50")
	times[1].check(t, "delivery_fen", 120)
	times[2].check(t, "availability", "disabled")
	first := times[1].ref(t, "slot_ref")
	old := late.ref(t, "checkout_version")
	b.eval(t, `document.querySelector('.date').textContent='今天'`)
	now = thursday()
	target := result{"slot_ref": first, "checkout_version": old}
	c.call(t, "set_delivery_slot", target).check(t, "error.code", "checkout_changed")
	current := c.call(t, "delivery_slots", args)
	current.rows(t, "slots", 3)[1].check(t, "slot_ref", first)
	other := c.call(t, "delivery_slots", result{"date": "2027-01-01"})
	if other.rows(t, "slots", 1)[0]["slot_ref"] == first {
		t.Fatal("same time on another day")
	}
	target["checkout_version"] = current.ref(t, "checkout_version")
	out := c.call(t, "set_delivery_slot", target)
	out.check(t, "status", "verified")
	out.check(t, "delivery_time", slotDay+" 11:30–11:50")
	out.check(t, "bill.delivery_fen", 120)
	out.check(t, "bill.total_fen", 1698)
	out.check(t, "previous_quote_expired", true)
	if out["checkout_version"] == target["checkout_version"] {
		t.Fatal("price not refreshed")
	}
	target["checkout_version"] = out["checkout_version"]
	c.call(t, "set_delivery_slot", target).check(t, "status", "unchanged")
	if b.eval(t, "selectedTimes+':'+unsafeClicks") != "1:0" || site.requestCount() != before {
		t.Fatal("unexpected action")
	}
}

func TestShoppingSlotRefusals(t *testing.T) {
	site, b, c := slotCheckout(t, thursday)
	b.eval(t, `document.querySelector('.date').textContent='今天'`)
	before := site.requestCount()
	c.call(t, "delivery_slots", result{"date": "明天"}).check(t, "error.code", "invalid_date")
	ask := func() result { return c.call(t, "delivery_slots", result{"date": slotDay}) }
	good := ask()
	target := result{"slot_ref": good.rows(t, "slots", 3)[1].ref(t, "slot_ref"), "checkout_version": good.ref(t, "checkout_version")}
	refuse := func() {
		t.Helper()
		out := c.call(t, "set_delivery_slot", target)
		if out.field("error.code") == nil || b.eval(t, "danger+unsafeClicks+selectedTimes") != "0" {
			t.Fatalf("unsafe action: %v", out)
		}
	}
	b.eval(t, `pickers[1].disabled=true`)
	refuse()
	b.eval(t, `pickers[1].disabled=false`)
	b.eval(t, `document.querySelector('.date').removeAttribute('datetime')`)
	refuse()
	b.eval(t, `document.querySelector('.date').setAttribute('datetime','2026-12-31')`)
	b.eval(t, `document.querySelector('.delivery-slots').appendChild(document.querySelector('.slot-day').cloneNode(true))`)
	refuse()
	b.eval(t, `document.querySelector('.delivery-slots').lastElementChild.remove()`)
	b.eval(t, `document.querySelector('.date').setAttribute('title','后天')`)
	refuse()
	b.eval(t, `document.querySelector('.date').removeAttribute('title')`)
	b.eval(t, `document.querySelector('.date').style.textDecoration='line-through'`)
	refuse()
	b.eval(t, `document.querySelector('.date').style.textDecoration='none'`)
	b.eval(t, `document.body.insertAdjacentHTML('beforeend','<aside style="position:fixed;inset:0;z-index:3">须本人确认</aside>')`)
	refuse()
	b.eval(t, `document.body.lastElementChild.remove()`)
	b.eval(t, `pickers[1].parentNode.insertAdjacentHTML('beforeend','<button onclick="unsafeClicks++">提<span>交订</span>单</button>')`)
	refuse()
	b.eval(t, `pickers[1].parentNode.lastElementChild.remove()`)
	b.eval(t, `pickers[1].querySelector('.interval').setAttribute('aria-label','提交订单')`)
	refuse()
	b.eval(t, `pickers[1].querySelector('.interval').removeAttribute('aria-label')`)
	b.eval(t, `pickers[1].querySelector('.interval').setAttribute('aria-hidden','true')`)
	refuse()
	b.eval(t, `pickers[1].querySelector('.interval').removeAttribute('aria-hidden')`)
	b.eval(t, `window.ignoreChange=true`)
	c.call(t, "set_delivery_slot", target).check(t, "status", "unknown")
	c.call(t, "set_delivery_slot", target).check(t, "error.code", "reconcile_required")
	if b.eval(t, "selectedTimes+':'+unsafeClicks") != "1:0" || site.requestCount() != before {
		t.Fatal("retry or unexpected fallback")
	}
}

func TestShoppingSlotContradiction(t *testing.T) {
	_, b, c := slotCheckout(t, thursday)
	b.eval(t, `document.querySelector('.date').textContent='今天'`)
	a := c.call(t, "delivery_slots", result{"date": slotDay})
	target := result{"slot_ref": a.rows(t, "slots", 3)[1]["slot_ref"], "checkout_version": a["checkout_version"]}
	b.eval(t, `pickers[1].addEventListener('click',()=>pickers[1].setAttribute('aria-selected','false'))`)
	c.call(t, "set_delivery_slot", target).check(t, "status", "unknown")
	c.call(t, "delivery_slots", result{"date": slotDay}).check(t, "error.code", "selection_conflict")
}

func TestShoppingSlotEvidence(t *testing.T) {
	now := thursday()
	_, b, c := slotCheckout(t, func() time.Time { return now })
	b.eval(t, `document.querySelector('.date').textContent='今天'`)
	ask := func() result { return c.call(t, "delivery_slots", result{"date": slotDay}) }
	first := ask()
	target := result{"slot_ref": first.rows(t, "slots", 3)[1]["slot_ref"], "checkout_version": first["checkout_version"]}
	b.eval(t, `pickers[1].querySelector('.delivery-fee').textContent='配送费¥2'`)
	c.call(t, "set_delivery_slot", target).check(t, "error.code", "slot_unavailable")
	b.eval(t, `pickers[1].querySelector('.delivery-fee').textContent='配送费¥1.20'`)
	b.eval(t, `pickers[1].addEventListener('click',()=>{document.querySelectorAll('.fee-amount')[1].textContent='¥4';document.querySelectorAll('.fee-amount')[4].textContent='-¥21'})`)
	c.call(t, "set_delivery_slot", target).check(t, "status", "conflict")
	if b.eval(t, "selectedTimes+':'+unsafeClicks") != "1:0" {
		t.Fatal("wrong dispatch")
	}
	now = now.Add(12 * time.Hour)
	ask().rows(t, "slots", 3)[1].check(t, "availability", "elapsed")
}

func TestShoppingSlotPath(t *testing.T) {
	_, b, c := slotCheckout(t, thursday)
	b.eval(t, `document.querySelector('.date').textContent='今天'`)
	a := c.call(t, "delivery_slots", result{"date": slotDay})
	arg := result{"slot_ref": a.rows(t, "slots", 3)[1]["slot_ref"], "checkout_version": a["checkout_version"]}
	b.eval(t, `(()=>{const d=pickers[1].parentNode;d.setAttribute("aria-label","提交订单");d.classList.add("submit-order");d.addEventListener("click",()=>unsafeClicks++)})()`)
	out := c.call(t, "set_delivery_slot", arg)
	if out.field("error.code") == nil || b.eval(t, "selectedTimes+unsafeClicks") != "0" {
		t.Fatal("clicked through dangerous ancestor")
	}
	b.eval(t, `pickers[1].parentNode.setAttribute('aria-label','确认订单')`)
	b.eval(t, `pickers[1].parentNode.className='slot-day btnPay'`)
	if c.call(t, "set_delivery_slot", arg).field("error.code") == nil || b.eval(t, "selectedTimes+unsafeClicks") != "0" {
		t.Fatal("missed order confirmation")
	}
	b.eval(t, `pickers[1].parentNode.removeAttribute('aria-label')`)
	if c.call(t, "set_delivery_slot", arg).field("error.code") == nil || b.eval(t, "selectedTimes+unsafeClicks") != "0" {
		t.Fatal("missed buy class")
	}
	b.eval(t, `pickers[1].parentNode.className='slot-day'`)
	b.eval(t, `pickers[1].parentNode.setAttribute('aria-label','确认订单')`)
	if c.call(t, "set_delivery_slot", arg).field("error.code") == nil || b.eval(t, "selectedTimes+unsafeClicks") != "0" {
		t.Fatal("missed confirmation label")
	}
}

func TestShoppingSlotReadback(t *testing.T) {
	site, b, c := slotCheckout(t, thursday)
	for _, tc := range []struct{ name, change string }{
		{"busy", `document.querySelector('.delivery-slots').setAttribute('aria-busy','true')`},
		{"confirm", `document.querySelector('.delivery-slots').insertAdjacentHTML('beforeend','<button onclick="unsafeClicks++">确认预约</button>')`},
		{"repriced", `pickers[1].querySelector('.delivery-fee').textContent='配送费¥2'`},
		{"stale summary", `document.querySelector('.delivery-time').style.textDecoration='line-through'`},
		{"loading summary", `document.querySelector('.delivery-time').classList.add('loading')`},
		{"confirmation dialog", `document.querySelector('.delivery-slots').remove();document.body.insertAdjacentHTML('beforeend','<div role="dialog">确认预约？<button onclick="unsafeClicks++">确认</button></div>')`},
		{"closed", `document.querySelector('.delivery-slots').remove()`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b.mustOpen(t, site.url(checkoutPath))
			b.eval(t, `document.querySelector('.date').textContent='今天'`)
			a := c.call(t, "delivery_slots", result{"date": slotDay})
			arg := result{"slot_ref": a.rows(t, "slots", 3)[1]["slot_ref"], "checkout_version": a["checkout_version"]}
			b.eval(t, `pickers[1].addEventListener('click',()=>{`+tc.change+`})`)
			out := c.call(t, "set_delivery_slot", arg)
			if b.eval(t, "selectedTimes+':'+unsafeClicks") != "1:0" {
				t.Fatal("unexpected click")
			}
			if tc.name == "closed" {
				out.check(t, "status", "verified")
				return
			}
			if out["status"] != "unknown" {
				t.Errorf("accepted unresolved change: %v", out["status"])
			}
			if tc.name == "repriced" {
				c.call(t, "delivery_slots", result{"date": slotDay}).check(t, "error.code", "selection_conflict")
			}
		})
	}
}
