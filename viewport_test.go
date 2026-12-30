package main

import (
	"context"
	"testing"
	"time"

	"github.com/chromedp/cdproto/browser"
	"github.com/chromedp/chromedp"
)

// A fixed footer can be laid out below the visible part of a short window.
// Check that resizing the same window changes the viewport, not just the
// position of the footer within a fixed emulated screen.
func TestMobileViewportFollowsWindow(t *testing.T) {
	for _, scale := range []string{"1", "2"} {
		t.Run("scale="+scale, func(t *testing.T) {
			site, b := startFake(t, "--disable-crashpad-for-testing", "--force-device-scale-factor="+scale)
			site.set("/footer", `<button style="position:fixed;bottom:0;left:0" onclick="document.title='clicked'">Footer</button>`)
			b.mustOpen(t, site.url("/footer"))
			ctx := context.Background()
			resize := func(height int64) {
				t.Helper()
				if err := b.run(ctx, chromedp.ActionFunc(func(ctx context.Context) error {
					id, _, err := browser.GetWindowForTarget().Do(ctx)
					if err != nil {
						return err
					}
					return browser.SetWindowBounds(id, &browser.Bounds{Height: height}).Do(ctx)
				})); err != nil {
					t.Fatal(err)
				}
			}

			var initial int
			if err := b.run(ctx, chromedp.Evaluate("innerHeight", &initial)); err != nil {
				t.Fatal(err)
			}
			resize(520)
			if err := b.run(ctx, chromedp.PollFunction(
				"(h) => innerHeight < h && innerWidth === 390", nil,
				chromedp.WithPollingArgs(initial), chromedp.WithPollingTimeout(3*time.Second))); err != nil {
				t.Fatalf("viewport did not shrink from %d: %v", initial, err)
			}
			if _, err := b.ClickRef(ctx, b.refFor(t, "Footer")); err != nil || b.eval(t, "document.title") != "clicked" {
				t.Fatalf("footer click failed: %v", err)
			}
			// Shortening the window must not hide risk text on an ancestor
			// of an otherwise harmless-looking button.
			for _, tc := range []struct{ path, body, label string }{
				{"/shop/index", `<div style="height:650px"><p>确定清空购物车吗？</p><button onclick="document.title='clicked'">确定</button></div>`, "确定"},
				{"/checkout/index", `<div style="height:300px" onclick="document.title='clicked'"><button>备注</button><span>提交订单</span></div>`, "备注"},
			} {
				site.set(tc.path, tc.body)
				b.mustOpen(t, site.url(tc.path))
				_, err := b.ClickRef(ctx, b.refFor(t, tc.label))
				if errorCode(err) != "human_confirmation_required" || b.eval(t, "document.title") == "clicked" {
					t.Errorf("short window failed to guard %s: %v", tc.label, err)
				}
			}
			resize(920)
			if err := b.run(ctx, chromedp.PollFunction(
				"(h) => innerHeight >= h && innerWidth === 390", nil,
				chromedp.WithPollingArgs(initial), chromedp.WithPollingTimeout(3*time.Second))); err != nil {
				t.Fatalf("viewport did not grow back to %d: %v", initial, err)
			}
		})
	}
}
