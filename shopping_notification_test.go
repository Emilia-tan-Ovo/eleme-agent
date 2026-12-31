package main

import (
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"
)

// A status query cannot create the system it is supposed to observe.
func TestShoppingNotificationLookup(t *testing.T) {
	t.Setenv("ELEME_AGENT_SHOPPING", "")
	site := newFakeSite(t)
	b := fakeManager(site, t.TempDir())
	defer b.Close()
	d := newDashboardLauncher(false)
	d.start = func([]string) error { t.Error("launched dashboard"); return nil }
	c := connectShoppingClient(t, newMCPServer(b, d))
	tools, err := c.ListTools(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	var found bool
	for _, tool := range tools.Tools {
		if tool.Name == "eleme_notification_status" && strings.Contains(tool.Description, "read-only") {
			found = true
		}
	}
	if !found {
		t.Fatal("missing read-only desktop receipt tool")
	}
	// A loopback service has no access to the real desktop.
	r := c.call(t, "notification_status", nil)
	r.check(t, "status", "no_receipt")
	r.check(t, "monitoring", nil)
	r.check(t, "target_matched", nil)
	r.check(t, "last_successful_read_at", nil)
	b.homeURL = elemeURL
	s := newShopping(b)
	if s.desktop == nil {
		t.Fatal("no desktop receipt reader for the built-in home")
	}
	// Never open the installed desktop channel in a test.
	s.desktop = func() (desktopReceipt, string) { return desktopReceipt{}, "not_running" }
	official := connectShoppingClient(t, newMCPServerWithShopping(b, d, s))
	official.call(t, "notification_status", nil).check(t, "status", "not_running")
	if site.requestCount() != 0 || b.chrome != nil {
		t.Fatal("status opened a browser")
	}
}

func TestShoppingLegacyDesktopAlerts(t *testing.T) {
	t.Setenv("ELEME_AGENT_SHOPPING", "")
	t.Setenv("LOCALAPPDATA", t.TempDir())
	b := fakeManager(newFakeSite(t), t.TempDir())
	b.homeURL = elemeURL
	defer b.Close()
	var sent []string
	a := &App{browser: b, alertM: 1000, monitorActive: true, monitorEvery: 5,
		notify: func(title, body string) error { sent = append(sent, title+"/"+body); return nil }}
	a.startup(t.Context())
	defer a.endReceipts()
	// The original desktop can follow these readings without structured
	// identity. They should never be reported as verified dispatches.
	for _, text := range []string{"第三方骑士正在送货\n距你\n2.5km", "第三方骑士正在送货\n距你\n850m", "第三方骑士正在送货\n距你\n400m", "订单已送达", "订单已送达"} {
		a.alert(&Tracker{PageKind: "order_detail", Order: ParseOrderProgress(text, "")})
	}
	if len(sent) != 2 || !strings.Contains(sent[0], "850m") || !strings.HasPrefix(sent[1], "外卖已送达") {
		t.Fatalf("original alerts lost on startup: %v", sent)
	}
	if d := a.receipts; d == nil || d.snapshot.State != "target_unverified" || d.snapshot.Tag != "" || d.snapshot.Last != (dispatch{}) {
		t.Fatal("a legacy notification was attributed to a specific target")
	}
}

// The desktop polls the same temporary site via its real reader. No
// system notification service, Wails window or installed profile is used.
func monitoredOrder(id, status string) string {
	body := strings.Replace(paidOrder(id), `class="order-status">商家备餐中`, `class="order-status order-detail-status__title">`+status, 1)
	return strings.Replace(body, "请选择", "1份餐具", 1)
}

func testMonitoring(t *testing.T, b *BrowserManager, now func() time.Time, notify func(string, string) error) (shoppingClient, *App) {
	t.Helper()
	s := newShopping(b)
	s.now = now
	pipe := &testReceipts{}
	s.desktop = pipe.read
	a := &App{browser: b, monitorEvery: 5, monitorActive: true, windowMode: windowModeIslandTucked, notify: notify}
	a.beginReceipts(s.origin, now, pipe)
	t.Cleanup(a.endReceipts)
	d := newDashboardLauncher(true)
	return connectShoppingClient(t, newMCPServerWithShopping(b, d, s)), a
}

func pollDesktop(t *testing.T, a *App) {
	t.Helper()
	tracker := a.pollTracker(t.Context(), false, &orderFocus{opened: true})
	if tracker.Order == nil {
		t.Fatal("desktop did not identify a rendered order", tracker.PageKind)
	}
	a.alert(tracker)
}

type testReceipts struct {
	mu   sync.Mutex
	last desktopReceipt
}

func (p *testReceipts) write(r desktopReceipt) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.last = r
	return nil
}

func (p *testReceipts) close() {}
func (p *testReceipts) read() (desktopReceipt, string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.last, ""
}

func TestShoppingNotificationStatus(t *testing.T) {
	site, b := startFake(t, "--disable-crashpad-for-testing")
	now := thursday()
	attempts := 0
	c, a := testMonitoring(t, b, func() time.Time { return now }, func(string, string) error {
		attempts++
		if attempts == 1 {
			return errors.New("sensitive backend failure: " + lunchID)
		}
		return nil
	})
	site.set(orderDetailPath, monitoredOrder(lunchID, "商家备餐中"))
	b.mustOpen(t, site.url(orderDetailPath))
	args := result{"order_ref": c.call(t, "orders", nil).rows(t, "orders", 1)[0].ref(t, "order_ref")}
	before := site.requestCount()
	pollDesktop(t, a)
	first := c.call(t, "notification_status", args)
	first.check(t, "status", "tracking")
	first.check(t, "monitoring", true)
	first.check(t, "target_matched", true)
	first.check(t, "tracking_target", true)
	first.check(t, "interval_seconds", 5)
	first.check(t, "alert_mode", "delivery_only")
	first.check(t, "within_meters", 0)
	first.check(t, "last_successful_read_at", now.UTC().Format(time.RFC3339))
	first.check(t, "last_notification", nil)
	first.check(t, "last_notification_error", nil)
	c.call(t, "notification_status", result{"order_ref": "7777"}).check(t, "target_matched", nil)
	if a.GetAlertDistance() != 0 || a.GetWindowMode() != windowModeIslandTucked || attempts != 0 || site.requestCount() != before {
		t.Fatal("status changed monitoring or window")
	}

	now = now.Add(time.Second)
	a.alert(&Tracker{PageKind: "error", Error: "private error"})
	failed := c.call(t, "notification_status", args)
	failed.check(t, "status", "interrupted")
	failed.check(t, "target_matched", nil)
	failed.check(t, "last_successful_read_at", first.ref(t, "last_successful_read_at"))

	if err := a.SetAlertDistance(500); err != nil {
		t.Fatal(err)
	}
	b.eval(t, `(()=>{const el=document.querySelector('.status-updated');el.dateTime=el.textContent='2026-12-31 00:01:01';document.querySelector('.order-status').textContent='配送中';document.querySelector('.order-detail').insertAdjacentHTML('beforeend','<b class="rider-distance">距您450米</b>')})()`)
	pollDesktop(t, a)
	r := c.call(t, "notification_status", args)
	r.check(t, "alert_mode", "delivery_and_distance")
	r.check(t, "within_meters", 500)
	r.check(t, "last_notification.event", "within_distance")
	r.check(t, "last_notification.result", "failed")
	r.check(t, "last_notification_error.code", "send_failed")
	if attempts != 1 || a.GetAlertDistance() != 500 || strings.Contains(fmt.Sprint(r), lunchID) {
		t.Fatal("unexpected retry, preference change, or backend leak")
	}
	pollDesktop(t, a)
	retry := c.call(t, "notification_status", args)
	retry.check(t, "last_notification.result", "dispatched")
	retry.check(t, "last_notification_error.code", "send_failed")
	retry.check(t, "user_notified", nil)
	if attempts != 2 {
		t.Fatal("no retry")
	}
	a.StopMonitoring()
	stopped := c.call(t, "notification_status", args)
	stopped.check(t, "status", "paused")
	stopped.check(t, "monitoring", false)
	stopped.check(t, "tracking_target", false)
}

func TestShoppingNotificationBoundaries(t *testing.T) {
	site, b := startFake(t, "--disable-crashpad-for-testing")
	now := thursday()
	sends := 0
	c, a := testMonitoring(t, b, func() time.Time { return now }, func(string, string) error { sends++; return nil })
	// Legacy list tracking picks the first active .ol-card. Its position
	// is not its identity and does not match the history row index.
	cards := strings.NewReplacer(`class="order-card"`, `class="order-card ol-card"`, `class="order-status"`, `class="order-status ol-card-head-status"`).Replace(ordersFixture())
	site.set(orderListPath, strings.Replace(cards, `<div class="order-list">`, `<div class="order-list"><div hidden class="ol-card"></div>`, 1))
	b.mustOpen(t, site.url(orderListPath))
	ref := trackedLunch(t, c)
	args := result{"order_ref": ref}
	check := func(status string, matched any) {
		t.Helper()
		got := c.call(t, "notification_status", args)
		got.check(t, "status", status)
		got.check(t, "target_matched", matched)
		for _, private := range []string{lunchID, "饮品店", "908号", ref, "sensitive", "小馆", otherID} {
			if strings.Contains(fmt.Sprint(got), private) {
				t.Fatal("private data in status")
			}
		}
	}
	before := site.requestCount()
	pollDesktop(t, a)
	check("other_order", false)
	b.eval(t, `document.querySelector('.order-list').prepend(document.querySelectorAll('article')[2])`)
	pollDesktop(t, a)
	check("tracking", true)
	// A fresh heartbeat is not evidence of a fresh order reading.
	now = now.Add(16 * time.Second)
	check("timeout", nil)
	a.publishReceipt()
	check("stale", nil)
	b.eval(t, `document.querySelector('article .order-status').dataset.accountId='different'`)
	pollDesktop(t, a)
	check("target_unverified", nil)
	b.eval(t, `document.querySelector('article .order-status').removeAttribute('data-account-id')`)
	b.eval(t, `document.querySelector('article .status-updated').remove()`)
	pollDesktop(t, a)
	check("freshness_unverified", nil)
	if site.requestCount() != before || sends != 0 || a.GetWindowMode() != windowModeIslandTucked {
		t.Fatal("unexpected focus, request or notification")
	}
}

func TestShoppingNotificationRepeatedDistance(t *testing.T) {
	site, b := startFake(t, "--disable-crashpad-for-testing")
	sends := 0
	c, a := testMonitoring(t, b, thursday, func(string, string) error { sends++; return nil })
	if err := a.SetAlertDistance(500); err != nil {
		t.Fatal(err)
	}
	var ref string
	for i, id := range []string{lunchID, otherID, lunchID} {
		body := strings.Replace(monitoredOrder(id, "配送中"), `<b class="order-number">`, `<b class="rider-distance">距您450米</b><b class="order-number">`, 1)
		site.set(orderDetailPath, body)
		b.mustOpen(t, site.url(orderDetailPath))
		if i == 0 {
			ref = c.call(t, "orders", nil).rows(t, "orders", 1)[0].ref(t, "order_ref")
		}
		pollDesktop(t, a)
		got := c.call(t, "notification_status", result{"order_ref": ref})
		got.check(t, "target_matched", id == lunchID)
		if i == 1 {
			got.check(t, "last_notification", nil)
		} else {
			got.check(t, "last_notification.result", "dispatched")
		}
	}
	if sends != 2 {
		t.Fatalf("same distance alert repeated after changing orders: %d calls", sends)
	}
}

func TestShoppingNotificationRetryAfterGap(t *testing.T) {
	site, b := startFake(t, "--disable-crashpad-for-testing")
	now := thursday()
	attempts := 0
	c, a := testMonitoring(t, b, func() time.Time { return now }, func(string, string) error {
		attempts++
		if attempts == 1 {
			return errors.New("temporary failure")
		}
		return nil
	})
	site.set(orderDetailPath, monitoredOrder(lunchID, "商家备餐中"))
	b.mustOpen(t, site.url(orderDetailPath))
	ref := c.call(t, "orders", nil).rows(t, "orders", 1)[0].ref(t, "order_ref")
	args := result{"order_ref": ref}
	pollDesktop(t, a)
	now = now.Add(time.Second)
	b.eval(t, `(()=>{const el=document.querySelector('.status-updated');el.dateTime=el.textContent="2026-12-31 00:01:01";document.querySelector('.order-status').textContent='已送达'})()`)
	pollDesktop(t, a)
	c.call(t, "notification_status", args).check(t, "last_notification.result", "failed")
	a.alert(&Tracker{PageKind: "error", Error: "retry later"})
	if attempts != 1 {
		t.Fatal("retried against a missing target")
	}
	pollDesktop(t, a)
	pollDesktop(t, a)
	if attempts != 2 {
		t.Fatalf("expected one retry on recovery, got %d attempts", attempts)
	}
	c.call(t, "notification_status", args).check(t, "last_notification.result", "dispatched")
}

func TestShoppingNotificationAccountBoundary(t *testing.T) {
	site, b := startFake(t, "--disable-crashpad-for-testing")
	var attempts int
	c, a := testMonitoring(t, b, thursday, func(string, string) error { attempts++; return errors.New("rejected") })
	if err := a.SetAlertDistance(500); err != nil {
		t.Fatal(err)
	}
	body := strings.Replace(monitoredOrder(lunchID, "配送中"), `<b class="order-number">`, `<b class="rider-distance">距您450米</b><b class="order-number">`, 1)
	site.set(orderDetailPath, body)
	b.mustOpen(t, site.url(orderDetailPath))
	args := result{"order_ref": c.call(t, "orders", nil).rows(t, "orders", 1)[0].ref(t, "order_ref")}
	pollDesktop(t, a)
	c.call(t, "notification_status", args).check(t, "last_notification.result", "failed")
	b.eval(t, `document.body.insertAdjacentHTML("beforeend",'<aside class="login-required">请登录</aside>')`)
	pollDesktop(t, a)
	loggedOut := c.call(t, "notification_status", args)
	loggedOut.check(t, "target_matched", nil)
	loggedOut.check(t, "last_notification", nil)
	loggedOut.check(t, "last_successful_read_at", nil)
	if a.pending != nil || attempts != 1 {
		t.Fatal("retained a retry while signed out")
	}
	b.eval(t, `(()=>{document.querySelector('.login-required').remove();document.querySelector('.current-account').dataset.accountId='other'})()`)
	pollDesktop(t, a)
	c.call(t, "notification_status", args).check(t, "target_matched", false)
	b.eval(t, `document.querySelector('.current-account').dataset.accountId='current'`)
	a.alert(&Tracker{PageKind: "login", LoginRequired: true})
	c.call(t, "notification_status", args).check(t, "last_notification_error", nil)
}

func TestShoppingNotificationLegacyTransition(t *testing.T) {
	site, b := startFake(t, "--disable-crashpad-for-testing")
	now := thursday().Add(2 * time.Minute)
	for _, first := range []string{"stale", "legacy", "legacy_retry"} {
		t.Run(first, func(t *testing.T) {
			var notices []string
			_, a := testMonitoring(t, b, func() time.Time { return now }, func(title, body string) error {
				notices = append(notices, title)
				if first == "legacy_retry" {
					return errors.New("rejected")
				}
				return nil
			})
			a.alertM = 500
			site.set(orderDetailPath, nearbyOrder(lunchID))
			b.mustOpen(t, site.url(orderDetailPath))
			want := 0
			if first != "stale" {
				b.eval(t, `document.querySelector('.current-account').remove()`)
				want = 1
			}
			pollDesktop(t, a)
			if len(notices) != want || (first == "stale" && a.receipts.snapshot.State != "stale") {
				t.Errorf("first reading: %v, %s", notices, a.receipts.snapshot.State)
			}
			// Fresh proof for another order with the same tail neither
			// completes the previous watch nor retries its pending alert.
			site.set(orderDetailPath, strings.ReplaceAll(monitoredOrder(otherID, "已送达"), "00:01:00", "00:03:00"))
			b.mustOpen(t, site.url(orderDetailPath))
			pollDesktop(t, a)
			if len(notices) != want || a.pending != nil || a.watch.active || a.receipts.snapshot.State != "ended" {
				t.Errorf("mixed legacy and verified delivery: %v, %s", notices, a.receipts.snapshot.State)
			}
		})
	}
}

func TestShoppingNotificationIdentityGap(t *testing.T) {
	site, b := startFake(t, "--disable-crashpad-for-testing")
	now := thursday()
	var notices []string
	c, a := testMonitoring(t, b, func() time.Time { return now }, func(title, body string) error { notices = append(notices, title+"/"+body); return nil })
	if err := a.SetAlertDistance(500); err != nil {
		t.Fatal(err)
	}
	site.set(orderDetailPath, nearbyOrder(lunchID))
	b.mustOpen(t, site.url(orderDetailPath))
	args := result{"order_ref": c.call(t, "orders", nil).rows(t, "orders", 1)[0].ref(t, "order_ref")}
	pollDesktop(t, a)
	if len(notices) != 1 {
		t.Fatal("expected one distance alert")
	}
	t.Run("hidden_identity", func(t *testing.T) {
		b.eval(t, `document.querySelector('.current-account').hidden=true`)
		pollDesktop(t, a)
		c.call(t, "notification_status", args).check(t, "target_matched", nil)
		b.eval(t, `document.querySelector('.current-account').hidden=false`)
		pollDesktop(t, a)
		if len(notices) != 1 {
			t.Errorf("distance dispatches after temporary identity gap: %d", len(notices))
		}
	})
	t.Run("expired_login", func(t *testing.T) {
		before := len(notices)
		b.eval(t, `document.body.insertAdjacentHTML("beforeend",'<aside class="login-required">请登录</aside>')`)
		pollDesktop(t, a)
		c.call(t, "notification_status", args).check(t, "last_notification", nil)
		now = now.Add(59 * time.Second)
		pollDesktop(t, a)
		if len(notices) != before {
			t.Fatal("premature alert")
		}
		now = now.Add(2 * time.Second)
		pollDesktop(t, a)
		pollDesktop(t, a)
		if len(notices) != before+1 || !strings.Contains(notices[before], "登录") || strings.Contains(notices[before], "7777") {
			t.Fatalf("missing or unsafe login gap notice: %v", notices[before:])
		}
		if a.watch.ref != "" || a.pending != nil {
			t.Fatal("retained an order across login")
		}
	})
}

func nearbyOrder(id string) string {
	return strings.Replace(monitoredOrder(id, "配送中"), `<b class="order-number">`, `<b class="rider-distance">距您450米</b><b class="order-number">`, 1)
}

func TestShoppingNotificationMissingDistance(t *testing.T) {
	site, b := startFake(t, "--disable-crashpad-for-testing")
	attempts := 0
	c, a := testMonitoring(t, b, thursday, func(string, string) error {
		attempts++
		if attempts == 1 {
			return errors.New("not accepted")
		}
		return nil
	})
	if err := a.SetAlertDistance(500); err != nil {
		t.Fatal(err)
	}
	site.set(orderDetailPath, nearbyOrder(lunchID))
	b.mustOpen(t, site.url(orderDetailPath))
	args := result{"order_ref": c.call(t, "orders", nil).rows(t, "orders", 1)[0].ref(t, "order_ref")}
	pollDesktop(t, a)
	c.call(t, "notification_status", args).check(t, "last_notification.result", "failed")
	b.eval(t, `document.querySelector('.rider-distance').hidden=true`)
	pollDesktop(t, a)
	c.call(t, "notification_status", args).check(t, "target_matched", true)
	if attempts != 1 {
		t.Fatal("retried an unconfirmed distance")
	}
	b.eval(t, `document.querySelector('.rider-distance').hidden=false`)
	pollDesktop(t, a)
	pollDesktop(t, a)
	if attempts != 2 {
		t.Fatalf("expected one retry after the distance recovered, got %d total attempts", attempts)
	}
	c.call(t, "notification_status", args).check(t, "last_notification.result", "dispatched")
}
