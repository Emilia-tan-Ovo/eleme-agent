package main

import (
	"context"
	_ "embed"
	"strconv"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

//go:embed shopping/slots.js
var slotsJS string

type deliveryArgs struct {
	Date string `json:"date" jsonschema:"absolute YYYY-MM-DD in Asia/Shanghai; never a relative label"`
}

type setSlotArgs struct {
	Ref     string `json:"slot_ref"`
	Version string `json:"checkout_version"`
}

type rawPicker struct {
	Pending bool
	Groups  []struct{ Date, Caption string }
	Slots   []struct {
		Index                  int
		Interval, Availability string
		Fee                    *int
		Selected, Rejected     bool
	}
}

type deliverySlot struct {
	index    int
	Ref      string `json:"slot_ref,omitempty"`
	Date     string `json:"date"`
	Start    string `json:"start"`
	End      string `json:"end"`
	Fee      *int   `json:"delivery_fen"`
	State    string `json:"availability"`
	Selected bool   `json:"selected"`
}

func (v deliverySlot) label() string { return v.Date + " " + v.Start + "–" + v.End }

type pickerView struct {
	*checkoutView
	TimeZone string         `json:"timezone"`
	Slots    []deliverySlot `json:"slots"`
	Coverage string         `json:"slot_coverage"`
}

func validDay(day string) bool {
	t, err := time.Parse("2006-01-02", day)
	return err == nil && t.Format("2006-01-02") == day
}

func (s *shopping) readPicker(ctx context.Context, filter string) (*shoppingPage, *pickerView, error) {
	var fields checkoutFields
	var raw *rawPicker
	p, err := s.observe(ctx, ledgerPart(&fields), section{slotsJS + "return slotEvidence();", &raw})
	if err != nil {
		return nil, nil, err
	}
	if p.Kind != "checkout" {
		return nil, nil, shoppingError("not_checkout")
	}
	if raw == nil {
		return nil, nil, shoppingError("picker_unverified")
	}
	r := s.checkBill(p, fields, "")
	out, err := s.parsePicker(p, r, raw, filter)
	return p, out, err
}

func (s *shopping) parsePicker(p *shoppingPage, r *checkoutView, raw *rawPicker, filter string) (*pickerView, error) {
	if raw.Pending {
		return nil, shoppingError("picker_unverified")
	}
	result := &pickerView{checkoutView: r, TimeZone: serviceZone.String(), Slots: []deliverySlot{}, Coverage: "visible_only"}
	now := p.Captured.In(serviceZone)
	days := map[string]bool{}
	for _, g := range raw.Groups {
		day := g.Caption
		for i, tag := range []string{"今天", "明天", "后天"} {
			if tag == g.Caption {
				day = serviceDay(now.AddDate(0, 0, i))
			}
		}
		if !validDay(g.Date) || day != g.Date || days[day] {
			return nil, shoppingError("ambiguous_date")
		}
		days[day] = true
	}
	if filter != "" && !days[filter] {
		return nil, shoppingError("date_not_visible")
	}
	seen := map[string]bool{}
	selected := false
	for i, slot := range raw.Slots {
		if slot.Index < 0 || slot.Index >= len(raw.Groups) {
			return nil, shoppingError("ambiguous_date")
		}
		day := raw.Groups[slot.Index].Date
		name := day + " " + slot.Interval
		from, to, ok := deliveryWindow(name)
		if !ok || seen[name] {
			return nil, shoppingError("ambiguous_slot")
		}
		seen[name] = true
		if name == r.Slot && (slot.Rejected || slot.Fee == nil || r.Bill.Delivery == nil || *slot.Fee != *r.Bill.Delivery) {
			return nil, shoppingError("selection_conflict")
		}
		if slot.Selected {
			if selected || name != r.Slot {
				return nil, shoppingError("selection_conflict")
			}
			selected = true
		}
		if filter != "" && filter != day {
			continue
		}
		v := deliverySlot{index: i, Date: day, Start: from.Format("15:04"), End: to.Format("15:04"), Fee: slot.Fee, Selected: name == r.Slot, State: slot.Availability}
		switch {
		case !from.After(now):
			v.State = "elapsed"
		case v.Fee == nil:
			v.State = "fee_unknown"
		case !r.editable():
			v.State = "checkout_unverified"
		case v.State == "enabled":
			v.Ref = s.token("slot", r.Shop.Ref, r.Address.Ref, r.Mode, name, *v.Fee)
		}
		result.Slots = append(result.Slots, v)
	}
	return result, nil
}

type checkoutEdit struct {
	*checkoutView
	Status string `json:"status"`
	Reason string `json:"reason,omitempty"`
}

func (r *checkoutView) editable() bool {
	if r.Version == "" || r.Mode != "delivery" {
		return false
	}
	for _, reason := range r.Blockers {
		switch reason {
		case "tableware_required", "tableware_unknown", "note_missing", "note_unknown", "note_conflict":
		default:
			return false
		}
	}
	return true
}

func (s *shopping) setDelivery(ctx context.Context, a setSlotArgs) (any, error) {
	p, r, err := s.readPicker(ctx, "")
	if err != nil {
		return nil, err
	}
	if a.Version == "" || r.Version != a.Version || !r.editable() {
		return nil, shoppingError("checkout_changed")
	}
	var chosen deliverySlot
	for _, v := range r.Slots {
		if v.Ref != "" && v.Ref == a.Ref {
			chosen = v
			break
		}
	}
	if chosen.Ref == "" {
		return nil, shoppingError("slot_unavailable")
	}
	if chosen.Selected {
		if *r.Bill.Delivery != *chosen.Fee {
			return nil, shoppingError("fee_changed")
		}
		return checkoutEdit{r.checkoutView, "unchanged", ""}, nil
	}
	if s.uncertainSlot == r.Version {
		return nil, shoppingError("reconcile_required")
	}
	parts := []section{ledgerPart(nil), {slotsJS + "return slotEvidence();", nil}}
	// The index is internal to the exact signed DOM observation, not a
	// client reference. Both action probes also require the same node.
	start, _, _ := deliveryWindow(chosen.label())
	attempted, err := s.act(ctx, p, shoppingCommand{parts: parts, validUntil: start, selectJS: slotsJS + "return timeButtons[" + strconv.Itoa(chosen.index) + "]; "})
	if !attempted {
		return nil, err
	}
	s.uncertainSlot = r.Version
	result := checkoutEdit{Status: "unknown", Reason: "reconcile_required"}
	if err != nil {
		return result, nil
	}
	err = readBack(ctx, func() (bool, error) {
		var f checkoutFields
		var observed *rawPicker
		after, e := s.observe(ctx, ledgerPart(&f), section{slotsJS + "return slotEvidence();", &observed})
		if e != nil {
			return true, e
		}
		if after.Kind != "checkout" || after.document != p.document || after.gesture != p.gesture || after.Control == "user" ||
			after.Shop.Ref != p.Shop.Ref || after.Address.Ref != p.Address.Ref {
			return true, shoppingError("context_changed")
		}
		if f.Slot != chosen.label() {
			return f.Slot != r.Slot, nil
		}
		current := s.checkBill(after, f, "")
		if observed != nil {
			list, e := s.parsePicker(after, current, observed, "")
			if e != nil {
				return false, nil
			}
			confirmed := false
			for _, slot := range list.Slots {
				if slot.Selected && slot.State != "manual" && slot.State != "obscured" && slot.Fee != nil && *slot.Fee == *chosen.Fee {
					confirmed = true
				}
			}
			if !confirmed {
				return false, nil
			}
		}
		if !current.editable() || *current.Bill.Delivery != *chosen.Fee {
			return false, nil
		}
		result.checkoutView = current
		if current.nonDelivery != r.nonDelivery ||
			*current.Bill.Total-*r.Bill.Total != *chosen.Fee-*r.Bill.Delivery {
			result.Status, result.Reason = "conflict", "other_changes"
			current.Ready = false
			current.Blockers = append(current.Blockers, "other_changes")
		} else {
			result.Status, result.Reason = "verified", ""
		}
		return true, nil
	})
	if err == nil && result.Status == "verified" {
		s.uncertainSlot = ""
	}
	return result, nil
}

func registerDelivery(server *mcp.Server, s *shopping) {
	addShoppingTool(server, s, "delivery_slots", "Read already visible delivery windows and net delivery fees for one absolute local date in Asia/Shanghai. Does not open a picker or change the date.", func(ctx context.Context, a deliveryArgs) (any, error) {
		if !validDay(a.Date) {
			return nil, shoppingError("invalid_date")
		}
		_, r, err := s.readPicker(ctx, a.Date)
		return r, err
	})
	addShoppingTool(server, s, "set_delivery_slot", "Select exactly one verified, still available slot for this checkout; re-read the date, time, delivery charge and bill. Never confirms an order or substitutes another time.", s.setDelivery)
}
