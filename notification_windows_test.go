//go:build windows

package main

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"golang.org/x/sys/windows"
)

// A second executable must be able to read a live receipt without
// forwarding launch arguments to Wails. Use a private mutex and folder.
func TestNotificationWindowsReceipt(t *testing.T) {
	const helper = "ELEME_TEST_RECEIPT_READER"
	if dir := os.Getenv(helper); dir != "" {
		link := testReceiptLink(dir)
		s := &shopping{now: thursday, desktop: link.read}
		r := result(s.notificationStatus(true, "target"))
		r.check(t, "status", "tracking")
		r.check(t, "target_matched", true)
		if r["interval_seconds"] != 5 || r["within_meters"] != 0 {
			t.Fatal("wrong desktop interval or alert distance")
		}
		return
	}

	dir := t.TempDir()
	link := testReceiptLink(dir)
	b := fakeManager(newFakeSite(t), t.TempDir())
	defer b.Close()
	s := newShopping(b)
	s.now = thursday
	s.desktop = link.read
	c := connectShoppingClient(t, newMCPServerWithShopping(b, newDashboardLauncher(true), s))
	check := func(want string) {
		t.Helper()
		r := c.call(t, "notification_status", nil)
		r.check(t, "status", want)
		r.check(t, "target_matched", nil)
		if want != "active" && want != "paused" {
			r.check(t, "monitoring", nil)
		}
	}
	check("not_running")
	mutex, err := windows.CreateMutex(nil, false, windows.StringToUTF16Ptr(link.mutex))
	if err != nil {
		t.Fatal(err)
	}
	defer windows.CloseHandle(mutex)
	check("no_receipt")
	if _, err := os.Stat(link.path); !os.IsNotExist(err) {
		t.Fatal("reader created storage")
	}

	w, err := link.open()
	if err != nil {
		t.Fatal(err)
	}
	defer w.close()
	if second, e := link.open(); e == nil {
		second.close()
		t.Fatal("overwrote another writer")
	}
	now := thursday().UTC()
	r := desktopReceipt{Version: receiptVersion, Salt: digest("desktop"), Published: now, Active: true, Every: 5,
		State: "tracking", ReadAt: now, Updated: now}
	r.Tag = digest(r.Salt, "target")
	write := func(r desktopReceipt) {
		t.Helper()
		if err := w.write(r); err != nil {
			t.Fatal(err)
		}
	}
	write(r)
	check("active")
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(ctx, exe, "-test.run=^TestNotificationWindowsReceipt$", "-test.count=1")
	cmd.Env = append(os.Environ(), helper+"="+dir)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("reader process: %v %s", err, out)
	}

	old := r
	old.Version++
	write(old)
	check("unsupported_version")
	stale := r
	stale.Published = now.Add(-20 * time.Second)
	stale.ReadAt = stale.Published
	stale.Updated = stale.Published
	write(stale)
	check("timeout")
	bad := r
	bad.State = "unknown " + lunchID
	write(bad)
	check("invalid_receipt")
	if strings.Contains(literal(c.call(t, "notification_status", nil)), lunchID) {
		t.Fatal("forwarded unknown field")
	}
	write(r)
	w.close()
	check("no_receipt")
	if _, err := os.Stat(link.path); !os.IsNotExist(err) {
		t.Fatal("receipt survived close")
	}
	if b.chrome != nil {
		t.Fatal("reading opened browser")
	}
}

func testReceiptLink(dir string) receiptLink {
	return receiptLink{path: filepath.Join(dir, "status.tmp"), mutex: "eleme-test-" + digest(dir)}
}

// Wire the real poll/alert path to the same Windows transport as the
// executable, but isolate the browser, instance name and storage location.
func TestNotificationWindowsPolling(t *testing.T) {
	site, b := startFake(t, "--disable-crashpad-for-testing")
	link := testReceiptLink(t.TempDir())
	m, err := windows.CreateMutex(nil, false, windows.StringToUTF16Ptr(link.mutex))
	if err != nil {
		t.Fatal(err)
	}
	defer windows.CloseHandle(m)
	w, err := link.open()
	if err != nil {
		t.Fatal(err)
	}

	var elapsed atomic.Int64
	now := func() time.Time { return thursday().Add(time.Duration(elapsed.Load()) * time.Second) }
	s := newShopping(b)
	s.now, s.desktop = now, link.read
	server := newMCPServerWithShopping(b, newDashboardLauncher(true), s)
	c, other := connectShoppingClient(t, server), connectShoppingClient(t, server)
	site.set(orderDetailPath, monitoredOrder(lunchID, "商家备餐中"))
	b.mustOpen(t, site.url(orderDetailPath))
	ref := c.call(t, "orders", nil).rows(t, "orders", 1)[0].ref(t, "order_ref")
	args := result{"order_ref": ref}
	const tucked = windowModeIslandTucked + "-left"
	a := &App{browser: b, monitorActive: true, monitorEvery: 5, windowMode: tucked, notify: func(string, string) error { t.Fatal("unexpected notification"); return nil }}
	a.beginReceipts(s.origin, now, w)
	defer a.endReceipts()
	c.call(t, "notification_status", args).check(t, "status", "waiting")
	before := site.requestCount()
	pollDesktop(t, a)
	other.call(t, "notification_status", args).check(t, "status", "reference_unknown")
	active := c.call(t, "notification_status", args)
	active.check(t, "target_matched", true)
	active.check(t, "tracking_target", true)
	active.check(t, "interval_seconds", 5)
	previous := active.ref(t, "last_successful_read_at")
	if _, err := os.Stat(b.prefs.path); !os.IsNotExist(err) {
		t.Fatal("created preferences")
	}
	r, status := link.read()
	if status != "" {
		t.Fatal(status)
	}
	encoded := literal(r)
	for _, secret := range []string{lunchID, ref, "current", "小馆", "北店", "908号", "602室", "少油", "商家备餐", "15.68", "north"} {
		if strings.Contains(encoded, secret) {
			t.Fatal("private data at IPC boundary")
		}
	}

	// The heartbeat advances receipt time only, never the order reading.
	elapsed.Store(5)
	go a.receiptHeartbeat()
	deadline := time.Now().Add(9 * time.Second)
	for {
		r, status = link.read()
		if status == "" && r.Published.Equal(now()) {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("missing desktop heartbeat")
		}
		time.Sleep(50 * time.Millisecond)
	}
	c.call(t, "notification_status", args).check(t, "last_successful_read_at", previous)
	if site.requestCount() != before || a.GetWindowMode() != tucked || a.GetAlertDistance() != 0 {
		t.Fatal("read changed desktop")
	}
	a.StopMonitoring()
	c.call(t, "notification_status", args).check(t, "status", "paused")
	a.endReceipts()
	c.call(t, "notification_status", args).check(t, "status", "no_receipt")
}

// The optional transport must not be the switch that protects order
// identity. A pre-existing slot belongs to somebody else; never replace it.
func TestNotificationWindowsChannelUnavailable(t *testing.T) {
	site, b := startFake(t, "--disable-crashpad-for-testing")
	root := t.TempDir()
	t.Setenv("LOCALAPPDATA", root)
	link, err := localReceiptLink()
	if err != nil || filepath.Dir(filepath.Dir(link.path)) != root {
		t.Fatal("cache not isolated")
	}
	if err := os.MkdirAll(filepath.Dir(link.path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(link.path, []byte("existing"), 0600); err != nil {
		t.Fatal(err)
	}
	sent := 0
	a := &App{browser: b, monitorActive: true, monitorEvery: 5, notify: func(string, string) error { sent++; return nil }}
	a.startReceipts(newShopping(b).origin)
	defer a.endReceipts()
	stamp := time.Now().In(serviceZone).Add(-time.Second)
	show := func(id, status string) {
		body := strings.NewReplacer("2026-12-31 00:01:00", stamp.Format("2006-01-02 15:04:05"),
			"2026-12-31 00:01", stamp.Format("2006-01-02 15:04")).Replace(monitoredOrder(id, status))
		site.set(orderDetailPath, body)
		b.mustOpen(t, site.url(orderDetailPath))
		pollDesktop(t, a)
	}
	show(lunchID, "配送中")
	show(otherID, "已送达")
	if sent != 0 {
		t.Fatal("accepted a different delivery after channel setup failed")
	}
	stamp = stamp.Add(time.Second)
	show(lunchID, "已送达")
	if sent != 1 {
		t.Fatal("correct delivery was not reported")
	}
	if data, err := os.ReadFile(link.path); err != nil || string(data) != "existing" {
		t.Fatal("overwrote receipt slot")
	}
}
