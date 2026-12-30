package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// Correlation, not authentication. Only an already verified order in this
// MCP session can be compared to a desktop reading. The desktop rotates
// its salt on startup; no number, account, address or page text crosses IPC.
func digest(parts ...string) string {
	sum := sha256.Sum256([]byte(literal(parts)))
	return hex.EncodeToString(sum[:])
}

func (r orderEvidence) targetKey(origin, account string) string {
	if origin == "" || account == "" || r.ShopKey == "" || r.Name == "" || len(r.Key) < 12 || r.Placed == "" {
		return ""
	}
	return digest(origin, account, r.Key, r.ShopKey, r.Name, r.Placed)
}

const receiptVersion = 1

// The only records exchanged between the two processes. The attempt is
// about sending a notification, NOT evidence that it was displayed.
type dispatch struct {
	Tag, Event, Result string
	At                 time.Time
}

type desktopReceipt struct {
	Version       int
	Salt          string
	Published     time.Time
	Active        bool
	Every, Within int
	InitFailed    bool
	State         string
	// Last verified observation survives an unsuccessful poll. Current
	// identity is unknown until another successful poll.
	Tag             string
	ReadAt, Updated time.Time
	Last, Failure   dispatch
}

func validTag(value string) bool {
	if len(value) != 64 {
		return false
	}
	_, err := hex.DecodeString(value)
	return err == nil
}

func (n dispatch) valid(now time.Time) bool {
	if n == (dispatch{}) {
		return true
	}
	switch n.Event {
	case eventNear, "delivered", "cancelled", "refunded", "lost_sight":
	default:
		return false
	}
	return validTag(n.Tag) && !n.At.IsZero() && !n.At.After(now) && (n.Result == "dispatched" || n.Result == "failed")
}

func (r desktopReceipt) valid() bool {
	if !validTag(r.Salt) || r.Published.IsZero() || r.Every < 3 || r.Every > 300 || r.Within < 0 || r.Within > 5000 ||
		!r.Last.valid(r.Published) || !r.Failure.valid(r.Published) || r.Failure.Result == "dispatched" {
		return false
	}
	switch r.State {
	case "tracking", "ended", "pending_payment":
		if !r.Active || r.Tag == "" {
			return false
		}
	case "waiting", "interrupted", "stale", "target_unverified", "freshness_unverified", "status_unverified", "tracking_limit":
	default:
		return false
	}
	if r.Tag == "" {
		return r.ReadAt.IsZero() && r.Updated.IsZero()
	}
	return validTag(r.Tag) && !r.ReadAt.IsZero() && !r.Updated.IsZero() && !r.ReadAt.After(r.Published) && !r.Updated.After(r.ReadAt)
}

type notificationArgs struct {
	Ref string `json:"order_ref,omitempty" jsonschema:"optional order_ref from this session; omit for runtime health only"`
}

func registerNotificationStatus(server *mcp.Server, s *shopping) {
	// Reuse the control gate without adopting another client's session
	// or invalidating the current client's handover or order references.
	legacyTool(server, s, &mcp.Tool{
		Name:        "eleme_notification_status",
		Description: "Check desktop runtime receipts (read-only). Supply order_ref to check this exact target. Never opens a browser, starts monitoring, changes thresholds or reveals the island. Configured is not running; dispatched means only that the system call returned successfully, never that a person saw it.",
	}, func(_ context.Context, req *mcp.CallToolRequest, args notificationArgs) (*mcp.CallToolResult, any, error) {
		if s.origin == "" {
			return toolError(shoppingError("authorization_required")), nil, nil
		}
		var key string
		if req.Session == s.client {
			key = s.targets[args.Ref]
		}
		return textToolResult(s.notificationStatus(args.Ref != "", key)), nil, nil
	})
}

func (s *shopping) notificationStatus(requested bool, key string) map[string]any {
	var r desktopReceipt
	status := "no_receipt"
	if s.desktop != nil {
		r, status = s.desktop()
	}
	now := s.now().UTC()
	out := map[string]any{"source": "desktop", "received_at": now, "monitoring": nil, "target_matched": nil, "tracking_target": nil}
	switch {
	case status != "":
		out["status"] = status
	case r.Version != receiptVersion:
		out["status"] = "unsupported_version"
	case !r.valid() || now.Before(r.Published):
		out["status"] = "invalid_receipt"
	case now.Sub(r.Published) > 15*time.Second:
		out["status"] = "timeout"
		out["receipt_at"] = r.Published
	default:
		out["receipt_at"] = r.Published
		out["monitoring"] = r.Active
		out["interval_seconds"] = r.Every
		out["within_meters"] = r.Within
		out["alert_mode"] = "delivery_only"
		if r.Within > 0 {
			out["alert_mode"] = "delivery_and_distance"
		}
		// Do not attribute a different order's success, failure or
		// notification to the requested order.
		tag := ""
		if key != "" {
			tag = digest(r.Salt, key)
		}
		same := tag != "" && tag == r.Tag
		if same {
			out["last_successful_read_at"] = r.ReadAt
		}
		if tag != "" && tag == r.Last.Tag {
			out["last_notification"] = map[string]any{"event": r.Last.Event, "at": r.Last.At, "result": r.Last.Result}
		}
		if r.InitFailed {
			out["last_notification_error"] = map[string]any{"code": "initialization_failed"}
		} else if tag != "" && tag == r.Failure.Tag {
			out["last_notification_error"] = map[string]any{"code": "send_failed", "event": r.Failure.Event, "at": r.Failure.At}
		}
		switch {
		case !r.Active:
			out["status"] = "paused"
			out["tracking_target"] = false
		case requested && key == "":
			out["status"] = "reference_unknown"
		case r.State != "tracking" && r.State != "ended" && r.State != "pending_payment":
			out["status"] = r.State
		case now.Sub(r.ReadAt) > time.Duration(r.Every+10)*time.Second || now.Sub(r.Updated) > time.Minute:
			out["status"] = "stale"
		case !requested:
			out["status"] = "active"
		default:
			out["target_matched"] = same
			out["tracking_target"] = same && r.State == "tracking"
			out["status"] = "other_order"
			if same {
				out["status"] = r.State
			}
		}
	}
	return out
}
