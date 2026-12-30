package main

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func trackedLunch(t *testing.T, c shoppingClient) string {
	t.Helper()
	for _, order := range c.call(t, "orders", nil).rows(t, "orders", 3) {
		if order["status"] == "preparing" {
			return order.ref(t, "order_ref")
		}
	}
	t.Fatal("missing target")
	return ""
}

func TestShoppingTrack(t *testing.T) {
	site, b := startFake(t, "--disable-crashpad-for-testing")
	now := thursday()
	c := connectShoppingAt(t, b, func() time.Time { return now })
	site.set(orderListPath, ordersFixture())
	b.mustOpen(t, site.url(orderListPath))
	ref := trackedLunch(t, c)
	args := result{"order_ref": ref}
	before := site.requestCount()
	first := c.call(t, "track_order", args)
	first.check(t, "target_matched", true)
	first.check(t, "status_key", "preparing")
	first.check(t, "picked_up", false)
	first.check(t, "new_event", false)
	b.eval(t, `(()=>{const list=document.querySelector('.order-list'),drink=list.querySelector('article');drink.querySelector('.order-status').textContent='已送达';list.append(drink)})()`)
	r := c.call(t, "track_order", args)
	r.check(t, "order_ref", ref)
	r.check(t, "status_key", "preparing")
	r.check(t, "event", nil)
	if site.requestCount() != before || strings.Contains(fmt.Sprint(r), lunchID) {
		t.Fatal("tracking opened a card or exposed an identifier")
	}

	// A different detail with the very same tail must not replace the target.
	site.set(orderDetailPath, strings.Replace(paidOrder(otherID), "商家备餐中", "已送达", 1))
	b.mustOpen(t, site.url(orderDetailPath))
	wrong := c.call(t, "wait_until", args)
	wrong.check(t, "target_matched", false)
	wrong.check(t, "reason", "target_lost")
	wrong.check(t, "status_key", nil)
	wrong.check(t, "new_event", false)

	site.set(orderDetailPath, paidOrder(lunchID))
	b.mustOpen(t, site.url(orderDetailPath))
	c.call(t, "track_order", args).check(t, "status_key", "preparing")
	b.eval(t, `document.querySelector('.order-detail').insertAdjacentHTML('beforeend','<b class="rider-distance">骑手距您90米</b>')`)
	c.call(t, "track_order", args).check(t, "picked_up", false)
	setStatus := func(status string) {
		now = now.Add(time.Second)
		stamp := now.Format("2006-01-02 15:04:05")
		b.eval(t, `(()=>{document.querySelector('.order-status').textContent=`+literal(status)+`;const el=document.querySelector('.status-updated');el.dateTime=el.textContent=`+literal(stamp)+`})()`)
	}
	setStatus("骑手已取餐")
	wait := result{"order_ref": ref, "within_meters": 100}
	near := c.call(t, "wait_until", wait)
	near.check(t, "reason", "within_distance")
	near.check(t, "new_event", true)
	near.check(t, "distance_m", 90)
	near.check(t, "picked_up", true)
	c.call(t, "wait_until", wait).check(t, "new_event", false)
	setStatus("已送达")
	arrived := c.call(t, "wait_until", wait)
	arrived.check(t, "event", "delivered")
	arrived.check(t, "new_event", true)
	arrived.check(t, "order_ref", ref)
	c.call(t, "wait_until", wait).check(t, "new_event", false)
	c.call(t, "get_order_status", args).check(t, "new_event", false)
	c.call(t, "track_order", result{"order_ref": "7777"}).check(t, "target_matched", false)
}

func TestShoppingWaitReleasesControl(t *testing.T) {
	for _, tc := range []struct {
		name string
		args result
	}{
		{"wait_until", result{"max_wait_seconds": 30}},
		{"wait_for_update", result{"timeout_seconds": 30, "interval_seconds": 4}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			site, b := startFake(t, "--disable-crashpad-for-testing")
			s := newShopping(b)
			s.now = thursday
			srv := newMCPServerWithShopping(b, newDashboardLauncher(true), s)
			owner := connectShoppingClient(t, srv)
			waiter := connectShoppingClient(t, srv)
			b.raiseWindow = func(uint32, bool) bool { return true }
			site.set(checkoutPath, checkoutFixture())
			b.mustOpen(t, site.url(checkoutPath))
			checkout := owner.call(t, "checkout", nil)
			before := site.requestCount()
			b.eval(t, "delete window.__elemeAgentTouched")
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			done := make(chan string, 1)
			go func() {
				reply, err := waiter.CallTool(ctx, &mcp.CallToolParams{Name: "eleme_" + tc.name, Arguments: tc.args})
				if err != nil {
					done <- "error"
					return
				}
				done <- reply.Content[0].(*mcp.TextContent).Text
			}()
			until := time.Now().Add(3 * time.Second)
			for b.eval(t, "!!window.__elemeAgentTouched") != "true" {
				if time.Now().After(until) {
					t.Fatal("wait never read page")
				}
				time.Sleep(20 * time.Millisecond)
			}
			// The waiter has made its observation but must not monopolize the
			// shopping mutex or retain authority through the user's handover.
			handCtx, end := context.WithTimeout(t.Context(), 2*time.Second)
			defer end()
			reply, err := owner.CallTool(handCtx, &mcp.CallToolParams{Name: "eleme_hand_over_payment", Arguments: result{"checkout_version": checkout.ref(t, "checkout_version")}})
			if err != nil || reply.IsError || !strings.Contains(reply.Content[0].(*mcp.TextContent).Text, `"control":"user"`) {
				t.Fatalf("handover blocked: %v", err)
			}
			select {
			case response := <-done:
				if !strings.Contains(response, "user_in_control") {
					t.Fatal("waiter retained access")
				}
			case <-time.After(7 * time.Second):
				t.Fatal("waiter did not recheck control")
			}
			if site.requestCount() != before || b.eval(t, "danger") != "0" {
				t.Fatal("navigated during handover")
			}
		})
	}
}

func TestShoppingTrackEvidence(t *testing.T) {
	site, b := startFake(t, "--disable-crashpad-for-testing")
	now := thursday()
	c := connectShoppingAt(t, b, func() time.Time { return now })
	site.set(orderDetailPath, paidOrder(lunchID))
	b.mustOpen(t, site.url(orderDetailPath))
	ref := c.call(t, "orders", nil).rows(t, "orders", 1)[0].ref(t, "order_ref")
	args := result{"order_ref": ref}
	b.eval(t, `document.querySelector('.order-status').textContent='已送达'`)
	now = now.Add(2 * time.Minute)
	stale := c.call(t, "wait_until", args)
	stale.check(t, "reason", "stale")
	stale.check(t, "status_key", nil)
	stale.check(t, "new_event", false)
	b.eval(t, `document.querySelector('.status-updated').remove()`)
	c.call(t, "track_order", args).check(t, "reason", "freshness_unverified")
	now = thursday()
	b.mustOpen(t, site.url(orderDetailPath))
	b.eval(t, `document.querySelector('.order-status').textContent='未送达'`)
	c.call(t, "track_order", args).check(t, "reason", "status_unverified")
	b.eval(t, `document.querySelector('.order-number').remove()`)
	c.call(t, "track_order", args).check(t, "reason", "target_lost")
	site.set("/shop/index", restoredShop())
	b.mustOpen(t, site.url("/shop/index"))
	before := site.requestCount()
	c.call(t, "wait_until", args).check(t, "reason", "target_lost")
	if site.requestCount() != before {
		t.Fatal("reopened an order")
	}
	b.mustOpen(t, site.url(orderDetailPath))
	c.call(t, "track_order", args).check(t, "target_matched", true)
	b.eval(t, `document.querySelector('.current-account').dataset.accountId="changed"`)
	c.call(t, "track_order", args).check(t, "reason", "target_lost")
}

func TestShoppingTrackTerminal(t *testing.T) {
	site, b := startFake(t, "--disable-crashpad-for-testing")
	c := connectShoppingAt(t, b, thursday)
	for _, tc := range []struct{ id, label, key string }{
		{oldID, "已退款", "refunded"}, {otherID, "已取消", "cancelled"}, {lunchID, "已送达", "delivered"},
	} {
		site.set(orderDetailPath, strings.Replace(paidOrder(tc.id), "商家备餐中", tc.label, 1))
		b.mustOpen(t, site.url(orderDetailPath))
		ref := c.call(t, "history", nil).rows(t, "orders", 1)[0].ref(t, "order_ref")
		for _, fresh := range []bool{true, false} {
			r := c.call(t, "wait_until", result{"order_ref": ref})
			r.check(t, "new_event", fresh)
			r.check(t, "reason", tc.key)
		}
	}
}

func TestShoppingTrackTimeout(t *testing.T) {
	site, b := startFake(t, "--disable-crashpad-for-testing")
	c := connectShoppingAt(t, b, thursday)
	site.set(orderDetailPath, strings.Replace(paidOrder(lunchID), "商家备餐中", "骑手已到达商家", 1))
	b.mustOpen(t, site.url(orderDetailPath))
	ref := c.call(t, "orders", nil).rows(t, "orders", 1)[0].ref(t, "order_ref")
	b.eval(t, `document.querySelector('.order-detail').insertAdjacentHTML('beforeend','<b class="rider-distance">骑手距您50米</b>')`)
	before := site.requestCount()
	r := c.call(t, "wait_until", result{"order_ref": ref, "within_meters": 100, "max_wait_seconds": 10})
	r.check(t, "reason", "timeout")
	r.check(t, "picked_up", false)
	r.check(t, "new_event", false)
	if site.requestCount() != before {
		t.Fatal("poll changed the document")
	}
	original := b.chrome
	_ = original.Process.Kill()
	_, _ = original.Process.Wait()
	lost := c.call(t, "wait_until", result{"order_ref": ref})
	lost.check(t, "reason", "interrupted")
	lost.check(t, "status_key", nil)
	if b.chrome != original {
		t.Fatal("opened a browser after interruption")
	}
}

func TestShoppingTrackBoundaries(t *testing.T) {
	site, b := startFake(t, "--disable-crashpad-for-testing")
	c := connectShoppingAt(t, b, func() time.Time { return thursday().Add(30 * time.Second) })
	site.set(orderDetailPath, paidOrder(lunchID))
	b.mustOpen(t, site.url(orderDetailPath))
	ref := c.call(t, "orders", nil).rows(t, "orders", 1)[0].ref(t, "order_ref")
	a := result{"order_ref": ref}
	c.call(t, "track_order", result{"order_id": "7777", "order_ref": ref}).check(t, "error.code", "conflicting_target")
	c.call(t, "track_order", result{"order_ref": ""}).check(t, "reason", "target_lost")
	b.eval(t, `(()=>{const el=document.querySelector('.status-updated');el.dateTime=el.textContent='2026-12-31 00:01:05';document.querySelector('.order-status').textContent='骑手未取餐'})()`)
	t.Run("no_pickup", func(t *testing.T) {
		got := c.call(t, "track_order", a)
		got.check(t, "picked_up", false)
		got.check(t, "status_key", "awaiting_pickup")
	})
	b.eval(t, `(()=>{const el=document.querySelector('.status-updated');el.dateTime=el.textContent='2026-12-31 00:01:15';document.querySelector('.order-status').textContent='已送达';document.querySelector('.order-detail').insertAdjacentHTML('beforeend','<div class="refresh-error" role="alert">刷新失败</div>')})()`)
	t.Run("reload_failed", func(t *testing.T) {
		got := c.call(t, "track_order", a)
		got.check(t, "reason", "stale")
		got.check(t, "new_event", false)
		got.check(t, "status_key", nil)
	})
	b.eval(t, `document.querySelector('.refresh-error').remove()`)
	c.call(t, "track_order", a).check(t, "reason", "delivered")
	b.mustOpen(t, site.url(orderDetailPath))
	c.call(t, "track_order", a).check(t, "reason", "stale")
	// The hint still means "visible tracker", not a strict selection.
	site.set(orderDetailPath, orderDetail("配送中", "200米"))
	b.mustOpen(t, site.url(orderDetailPath))
	legacy := c.call(t, "track_order", result{"order_id": "7777"})
	legacy.check(t, "page_kind", "order_detail")
	legacy.check(t, "order.status_key", "delivering")
	legacy.check(t, "target_matched", nil)
}

func TestShoppingTrackWhileWaiting(t *testing.T) {
	site, b := startFake(t, "--disable-crashpad-for-testing")
	c := connectShoppingAt(t, b, func() time.Time { return thursday().Add(30 * time.Second) })
	site.set(orderListPath, ordersFixture())
	b.mustOpen(t, site.url(orderListPath))
	ref := trackedLunch(t, c)
	before := site.requestCount()
	b.eval(t, `(()=>{const list=document.querySelector('.order-list'), [drink,,lunch]=list.querySelectorAll('article');
 setTimeout(()=>{drink.querySelector('.order-status').textContent='已送达';list.prepend(lunch)},500);
 setTimeout(()=>{const el=lunch.querySelector('.status-updated');el.dateTime=el.textContent='2026-12-31 00:01:12';lunch.querySelector('.order-status').textContent='已送达'},1600)})()`)
	r := c.call(t, "wait_until", result{"order_ref": ref, "max_wait_seconds": 12})
	r.check(t, "event", "delivered")
	r.check(t, "new_event", true)
	r.check(t, "status_updated_at", "2026-12-31T00:01:12+08:00")
	if site.requestCount() != before {
		t.Fatal("wait caused navigation")
	}
	c.call(t, "track_order", result{"order_ref": ref}).check(t, "event", nil)
}

func TestShoppingTrackNullTarget(t *testing.T) {
	site, b := startFake(t, "--disable-crashpad-for-testing")
	d := newDashboardLauncher(false)
	launches := 0
	d.start = func([]string) error { launches++; return nil }
	c := connectShoppingClient(t, newMCPServer(b, d))
	site.set(orderDetailPath, orderDetail("已送达", ""))
	b.mustOpen(t, site.url(orderDetailPath))
	for _, name := range []string{"track_order", "get_order_status", "wait_until"} {
		r, err := c.CallTool(t.Context(), &mcp.CallToolParams{Name: "eleme_" + name, Arguments: result{"order_ref": nil}})
		if err == nil && !r.IsError && !strings.Contains(r.Content[0].(*mcp.TextContent).Text, "target_lost") {
			t.Errorf("%s treated an explicit null as an untargeted request", name)
		}
	}
	if launches != 0 {
		t.Fatal("invalid target started tracking")
	}
}

func TestShoppingTrackDeliveryEvidence(t *testing.T) {
	site, b := startFake(t, "--disable-crashpad-for-testing")
	c := connectShoppingAt(t, b, func() time.Time { return thursday().Add(30 * time.Second) })
	site.set(orderDetailPath, paidOrder(lunchID))
	b.mustOpen(t, site.url(orderDetailPath))
	ref := c.call(t, "orders", nil).rows(t, "orders", 1)[0].ref(t, "order_ref")
	for _, word := range []string{"已完成", "交易已完成", "订单完成"} {
		b.eval(t, `document.querySelector('.order-status').textContent=`+literal(word))
		r := c.call(t, "track_order", result{"order_ref": ref})
		r.check(t, "reason", "status_unverified")
		r.check(t, "new_event", false)
	}
	b.eval(t, `(()=>{document.querySelector('.order-status').textContent='配送中';document.querySelector('.order-detail').insertAdjacentHTML('beforeend','<b class="rider-distance">距商家0.1公里</b>')})()`)
	args := result{"order_ref": ref}
	c.call(t, "track_order", args).check(t, "reason", "stale") // conflicting status at the same instant
	b.eval(t, `(()=>{const el=document.querySelector('.status-updated');el.dateTime=el.textContent='2026-12-31 00:01:10'})()`)
	c.call(t, "track_order", args).check(t, "distance_m", nil)
	b.eval(t, `document.querySelector('.rider-distance').textContent='骑手距您0.103公里'`)
	c.call(t, "track_order", args).check(t, "distance_m", 103)
	b.eval(t, `document.querySelector('.rider-distance').insertAdjacentHTML('afterend','<b class="rider-distance">距您10米</b>')`)
	c.call(t, "track_order", args).check(t, "distance_m", nil)
}

func TestShoppingTrackPriorEvidence(t *testing.T) {
	site, b := startFake(t, "--disable-crashpad-for-testing")
	c := connectShoppingAt(t, b, func() time.Time { return thursday().Add(30 * time.Second) })
	// A verified history record is newer than the detail that came back
	// from the browser's back stack. Both are less than a minute old.
	site.set(orderListPath, addressHeader+`<div class="order-list">`+strings.ReplaceAll(receiptCard(lunchID, "north", "小馆（北店）", "已退款"), "00:01:00", "00:01:20")+"</div>")
	b.mustOpen(t, site.url(orderListPath))
	ref := c.call(t, "history", nil).rows(t, "orders", 1)[0].ref(t, "order_ref")
	args := result{"order_ref": ref}
	site.set(orderDetailPath, strings.ReplaceAll(strings.Replace(paidOrder(lunchID), "商家备餐中", "已送达", 1), "00:01:00", "00:01:10"))
	b.mustOpen(t, site.url(orderDetailPath))
	t.Run("history_before_first_wait", func(t *testing.T) {
		r := c.call(t, "wait_until", args)
		r.check(t, "reason", "stale")
		r.check(t, "new_event", false)
		r.check(t, "status_key", nil)
	})
	b.mustOpen(t, site.url(orderListPath))
	c.call(t, "history", nil)
	c.call(t, "wait_until", args).check(t, "event", "refunded")
	c.call(t, "wait_until", args).check(t, "new_event", false)

	// An ordinary detail read counts too, but does not consume an alert.
	site.set(orderDetailPath, paidOrder(otherID))
	b.mustOpen(t, site.url(orderDetailPath))
	ref = c.call(t, "orders", nil).rows(t, "orders", 1)[0].ref(t, "order_ref")
	site.set(orderDetailPath, strings.ReplaceAll(strings.Replace(paidOrder(otherID), "商家备餐中", "已取消", 1), "00:01:00", "00:01:20"))
	b.mustOpen(t, site.url(orderDetailPath))
	args = result{"order_ref": ref}
	c.call(t, "order_detail", args).check(t, "status", "cancelled")
	b.eval(t, `document.querySelector('.order-status').textContent='已送达'`)
	c.call(t, "track_order", args).check(t, "reason", "stale")
	b.mustOpen(t, site.url(orderDetailPath))
	c.call(t, "track_order", args).check(t, "event", "cancelled")
}

func TestShoppingTrackConflictingAccount(t *testing.T) {
	site, b := startFake(t, "--disable-crashpad-for-testing")
	c := connectShoppingAt(t, b, func() time.Time { return thursday().Add(30 * time.Second) })
	site.set(orderDetailPath, paidOrder(lunchID))
	b.mustOpen(t, site.url(orderDetailPath))
	args := result{"order_ref": c.call(t, "orders", nil).rows(t, "orders", 1)[0].ref(t, "order_ref")}
	b.eval(t, `(()=>{const el=document.querySelector('.status-updated');el.dateTime=el.textContent='2026-12-31 00:01:10';document.querySelector('.order-status').textContent='已送达'})()`)
	for _, selector := range []string{"body", ".order-detail", ".order-status", ".status-updated"} {
		t.Run(selector, func(t *testing.T) {
			el := "document.querySelector(" + literal(selector) + ")"
			b.eval(t, el+`.dataset.accountId="other"`)
			defer b.eval(t, el+`.removeAttribute('data-account-id')`)
			r := c.call(t, "track_order", args)
			r.check(t, "reason", "target_lost")
			r.check(t, "target_matched", false)
			r.check(t, "new_event", false)
			c.call(t, "order_detail", args).check(t, "error.code", "order_unverified")
		})
	}
	b.eval(t, `document.querySelector('.order-detail').insertAdjacentHTML('beforeend','<div class="load-error">加载失败</div>')`)
	t.Run("load_error", func(t *testing.T) { c.call(t, "track_order", args).check(t, "reason", "stale") })
	b.eval(t, `document.querySelector('.load-error').remove()`)
	c.call(t, "track_order", args).check(t, "event", "delivered")
}
