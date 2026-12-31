package main

import (
	"context"
	"strings"
	"time"

	"github.com/chromedp/cdproto/target"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type handArgs struct {
	Version string `json:"checkout_version,omitempty" jsonschema:"optional checked checkout_version for a guarded handover with a private comparison baseline"`
}

type resumeArgs struct {
	Returned bool `json:"user_returned,omitempty" jsonschema:"only after the user explicitly gives shopping control back"`
	Paid     bool `json:"user_paid,omitempty" jsonschema:"only after the user reports payment; verify it separately in the correct order"`
}

type handoff struct {
	At                               time.Time
	Shop, Address, Mode, Slot, Quote string
	Bill                             shoppingBill
}

// This gate is outside the account cache. Neither a failed read nor a
// second client may lift it. Legacy-only servers do not use this gate.
func (s *shopping) allowed(name string, session *mcp.ServerSession) bool {
	if s.control == "" {
		return true
	}
	if s.client != session {
		return false
	}
	if name == "status" || name == "resume" {
		return true
	}
	if s.control == "verification" {
		switch name {
		case "orders", "history", "order_detail", "track_order", "wait_until", "notification_status", "open_orders", "get_order_status", "wait_for_update", "set_alert_distance":
			return true
		}
	}
	return false
}

// Serialize legacy calls with checked actions. No navigation or generic
// click/type entry point may slip between the handover and the gate.
func legacyTool[A any](server *mcp.Server, s *shopping, tool *mcp.Tool, fn mcp.ToolHandlerFor[A, any]) {
	if s.origin == "" {
		mcp.AddTool(server, tool, fn)
		return
	}
	name := strings.TrimPrefix(tool.Name, "eleme_")
	mcp.AddTool(server, tool, func(ctx context.Context, req *mcp.CallToolRequest, a A) (*mcp.CallToolResult, any, error) {
		s.mu.Lock()
		defer s.mu.Unlock()
		if ctx.Err() != nil {
			return nil, nil, ctx.Err()
		}
		if open, ok := any(a).(openOrdersArgs); ok && open.UserPaid && s.control == "user" && req.Session == s.client {
			s.authority++
			s.control = "verification"
		}
		if !s.allowed(name, req.Session) {
			return toolError(shoppingError("user_in_control")), nil, nil
		}
		if click, ok := any(a).(clickArgs); !ok || s.pick == nil || s.pick.ref != click.Ref {
			s.pick = nil
		}
		return fn(ctx, req, a)
	})
}

// A legacy call on an enabled server may have no reliable quote (for
// instance after a client switch). Show the window and lock it anyway,
// but never signal that a matching checkout has been verified.
func (s *shopping) uncheckedHandover(ctx context.Context, owner *mcp.ServerSession, tracker *Tracker, d *dashboardLauncher, err error) (*mcp.CallToolResult, any, error) {
	// A legacy checkout has no structured quote by design.
	// Preserve its original review and tracking prompt, but never revive
	// the prompt after a checked quote was lost or the client changed.
	requested := false
	message := "未核实当前订单和金额，请本人在独立浏览器中核对。"
	if !s.checkedCheckout && (s.client == nil || s.client == owner) {
		message = s.browser.addressWarning(tracker) + s.browser.noteWarning(ctx, tracker) + message
		if err == nil {
			requested = d.AskPayment() == nil
		}
	}
	s.forget()
	s.client = owner
	s.control = "user"
	if err != nil {
		message = "未确认窗口已展示。" + message
	}
	return textToolResult(map[string]any{
		"ok": true, "page_kind": tracker.PageKind, "message": message, "phase": "needs_input",
		"window_shown": err == nil, "island_shown": false, "island_requested": requested, "island_status": "unverified",
		"control": "user", "payment": "unverified", "blockers": []string{"checkout_unverified"},
	}), nil, nil
}

func (s *shopping) handOver(ctx context.Context, d *dashboardLauncher, version string) (*mcp.CallToolResult, any, error) {
	var f checkoutFields
	p, err := s.observe(ctx, ledgerPart(&f))
	if err != nil {
		return toolError(err), nil, nil
	}
	if p.Kind != "checkout" {
		return toolError(shoppingError("not_checkout")), nil, nil
	}
	r := s.checkBill(p, f, "")
	if p.Control == "user" || p.tab == "" || r.Version == "" || version != r.Version {
		return toolError(shoppingError("checkout_changed")), nil, nil
	}
	s.handoff = &handoff{At: r.Captured, Shop: r.Shop.Ref, Address: r.Address.Ref, Mode: r.Mode, Slot: r.Slot, Quote: r.Quote, Bill: r.Bill}
	s.authority++
	s.control = "user"
	s.currentQuote = ""
	// Request the same checkout window, not a different pending payment
	// tab. Failure to show it does not return control to the assistant.
	err = s.browser.showWindow(false, p.tab)
	phase := "needs_input"
	message := "请本人核对并补齐未完成项。尚未核实付款。"
	island := false
	if r.Ready {
		phase = "review"
		message = "请本人核对订单、详细地址与金额，确认无误后自行提交付款。"
		if err == nil {
			island = d.AskPayment() == nil
		}
	}
	if err != nil {
		message = "未能确认该结算窗口已展示，请从任务栏手动核对。" + message
	}
	return textToolResult(map[string]any{
		"ok": true, "page_kind": "checkout", "message": message, "phase": phase,
		"control": s.control, "window_shown": err == nil, "island_shown": false,
		"island_requested": island, "island_status": "unverified",
		"payment": "unverified", "quote_ref": r.Quote, "blockers": r.Blockers,
	}), nil, nil
}

// While the user controls the browser use only tab metadata, never a
// payment DOM, checkout contents or an automatically reopened browser.
func (s *shopping) controlStatus() any {
	kind := "unavailable"
	err := s.browser.onBrowser(func(_ context.Context, targets []*target.Info) error {
		for _, t := range targets {
			if t.Type != "page" {
				continue
			}
			if s.browser.isPaymentPage(t.URL) {
				kind = "payment"
				break
			}
			if s.browser.managedPageURL(t.URL) {
				kind, _ = ClassifyPage(t.URL)
			}
		}
		return nil
	})
	if err != nil {
		kind = "unavailable"
	}
	return map[string]any{"control": s.control, "payment": "unverified", "source": "tab_metadata", "captured_at": s.now().UTC(), "page_kind": kind}
}

func (s *shopping) resume(_ context.Context, a resumeArgs) (any, error) {
	if a.Paid == a.Returned || s.control == "" {
		return nil, shoppingError("confirmation_required")
	}
	s.cartDigest, s.billDigest, s.currentQuote = "", "", ""
	s.authority++
	if a.Paid {
		s.control = "verification"
		return map[string]any{"control": s.control, "payment": "unverified"}, nil
	}
	s.control = ""
	s.checkedCheckout = false
	s.handoff = nil
	return map[string]any{"control": "assistant", "payment": "unverified"}, nil
}
