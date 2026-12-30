package main

import (
	"context"
	"reflect"
	"slices"
	"strconv"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type noteArgs struct {
	Version string `json:"checkout_version"`
	Note    string `json:"note,omitempty" jsonschema:"literal order note requested by the user; omit for saved note. Never provide personal data or credentials"`
}

type tableArgs struct {
	Version  string `json:"checkout_version"`
	Portions int    `json:"portions" jsonschema:"0 means no utensils, otherwise 1 to 9 sets"`
}

func (s *shopping) noteKey(p *shoppingPage) string {
	return s.token("note_scope", p.Shop.Ref, p.Address.Ref, p.mode)
}

func (s *shopping) editableCheckout(ctx context.Context, v string) (*shoppingPage, checkoutFields, *checkoutView, error) {
	var f checkoutFields
	p, err := s.observe(ctx, ledgerPart(&f))
	if err != nil {
		return nil, f, nil, err
	}
	if p.Kind != "checkout" {
		return nil, f, nil, shoppingError("not_checkout")
	}
	r := s.checkBill(p, f, "")
	if v == "" || r.Version != v || !r.editable() {
		return nil, f, nil, shoppingError("checkout_changed")
	}
	return p, f, r, nil
}

const selectNote = `
 const root=one(document,'.order-note');
 const box=one(root,'textarea');
 if(!root||busy(root)||!box||all(root,'input,textarea,select,[contenteditable]').length!==1)return null;
 const names=['aria-label','placeholder','title'].map(k=>elemeSquash(elemeAttr(box,k))).filter(Boolean);
 if(!names.length||!names.every(v=>/^(订单备注|填写备注|商家备注|备注)$/.test(v)))return null;
 return box;`

func (s *shopping) setNote(ctx context.Context, a noteArgs) (any, error) {
	p, f, r, err := s.editableCheckout(ctx, a.Version)
	if err != nil {
		return nil, err
	}
	prefs, err := s.browser.prefs.Load()
	if err != nil {
		return nil, shoppingError("preference_unavailable")
	}
	saved, err := cleanOrderNote(prefs.OrderNote)
	if err != nil || saved != prefs.OrderNote {
		return nil, shoppingError("invalid_note")
	}
	wanted, err := cleanOrderNote(a.Note)
	if wanted == "" && err == nil {
		wanted = saved
	}
	if err != nil || wanted == "" || containsPhone(wanted) || strings.Contains(wanted, "门牌") ||
		strings.Contains(wanted, "收货地址") || sensitiveFieldRE.MatchString(compactText(wanted)) {
		return nil, shoppingError("invalid_note")
	}
	// Keep only an opaque expectation. A refused or unconfirmed edit
	// must not let the previous note silently pass the next handover.
	s.noteScope, s.noteIntent = s.noteKey(p), s.token("note", saved, wanted)
	if saved != "" && wanted != saved && !strings.HasPrefix(wanted, saved+"，") {
		s.noteIntent = s.token("note", saved, saved+"，"+wanted)
		return nil, shoppingError("saved_note_conflict")
	}
	if !f.NoteKnown {
		return nil, shoppingError("note_unknown")
	}
	if f.Note != "" {
		if f.Note != wanted {
			return nil, shoppingError("note_conflict")
		}
		return checkoutEdit{s.checkBill(p, f, ""), "unchanged", ""}, nil
	}
	cmd := shoppingCommand{parts: []section{ledgerPart(nil)}, selectJS: selectNote, note: wanted}
	return s.applyOption(ctx, p, f, r, cmd,
		func(after checkoutFields) bool { return after.NoteKnown && after.Note == wanted })
}

func tableOptions(n int) []string {
	if n == 0 {
		return []string{"无需餐具", "不需要餐具", "不需要"}
	}
	return []string{strconv.Itoa(n) + "份餐具", strconv.Itoa(n) + "份"}
}

func (s *shopping) setTableware(ctx context.Context, a tableArgs) (any, error) {
	if a.Portions < 0 || a.Portions > 9 {
		return nil, shoppingError("invalid_portions")
	}
	p, f, r, err := s.editableCheckout(ctx, a.Version)
	if err != nil {
		return nil, err
	}
	choices := tableOptions(a.Portions)
	matches := func(after checkoutFields) bool { return slices.Contains(choices, after.Tableware) }
	if matches(f) {
		return checkoutEdit{r, "unchanged", ""}, nil
	}
	if f.Tableware != "required" {
		return nil, shoppingError("tableware_conflict")
	}
	cmd := shoppingCommand{parts: []section{ledgerPart(nil)}, selectJS: `
  const root=one(document,'.tableware,[aria-label="餐具选择"]');
  const labelNow=elemeSquash(text(one(root,'.selected,[aria-checked=true]')));
  if(!root||!['请选择','请选择餐具'].includes(labelNow)||busy(root))return null;
  const options=` + literal(choices) + `;
  const matches=all(root,'button.tableware-option,[role=button].tableware-option')
    .filter(el=>options.includes(elemeSquash(text(el))));
  if(matches.length!==1)return null;
  const el=matches[0];
  if([el,...pricingElements(el,'*')].some(n=>linkedAction(n)||
    ['aria-label','title','alt'].some(k=>elemeAttr(n,k)&&!options.includes(elemeSquash(elemeAttr(n,k))))))return null;
  return el;`}
	return s.applyOption(ctx, p, f, r, cmd, matches)
}

// Both option edits are single-dispatch. A local input value is not a
// receipt: the separate confirmation field and the whole bill must agree.
func (s *shopping) applyOption(ctx context.Context, p *shoppingPage, before checkoutFields, r *checkoutView, cmd shoppingCommand, matches func(checkoutFields) bool) (any, error) {
	if s.optionAttempt == r.Version {
		return nil, shoppingError("reconcile_required")
	}
	fired, err := s.act(ctx, p, cmd)
	if !fired {
		return nil, err
	}
	s.optionAttempt = r.Version
	out := checkoutEdit{Status: "unknown", Reason: "reconcile_required"}
	if err != nil {
		return out, nil
	}
	err = readBack(ctx, func() (bool, error) {
		var f checkoutFields
		after, err := s.observe(ctx, ledgerPart(&f))
		if err != nil {
			return true, err
		}
		if after.Kind != "checkout" || p.document != after.document || p.gesture != after.gesture || after.Control == "user" ||
			p.Shop.Ref != after.Shop.Ref || p.Address.Ref != after.Address.Ref || p.mode != after.mode {
			return true, shoppingError("context_changed")
		}
		if !matches(f) {
			return false, nil
		}
		current := s.checkBill(after, f, "")
		if cmd.note != "" {
			before.Note = f.Note
			before.NoteKnown = f.NoteKnown
		} else {
			before.Tableware = f.Tableware
		}
		out.checkoutView = current
		if !current.editable() || !reflect.DeepEqual(before, f) || cmd.note != "" && current.Note != "matched" {
			current.Ready = false
			current.Blockers = append(current.Blockers, "other_changes")
			out.Status, out.Reason = "conflict", "other_changes"
		} else {
			out.Status, out.Reason = "verified", ""
		}
		return true, nil
	})
	if err == nil && out.Status == "verified" {
		s.optionAttempt = ""
	}
	return out, nil
}

func registerOptions(server *mcp.Server, s *shopping) {
	addShoppingTool(server, s, "set_note", "Apply a literal requested note only to a verified empty checkout note field. Do not overwrite a user draft, clear the saved note or submit. Verify the checkout display, not just the input.", s.setNote)
	addShoppingTool(server, s, "set_tableware", "Select one explicit tableware option only when still unanswered and required, without overriding an existing choice. Requires fresh checkout_version.", s.setTableware)
	addShoppingTool(server, s, "resume", "Only after explicit user confirmation: user_returned gives shopping control back, user_paid allows order verification. This does not verify payment and never opens a browser.", s.resume)
}
