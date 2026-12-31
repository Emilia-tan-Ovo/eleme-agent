package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/chromedp/cdproto/runtime"
	"github.com/chromedp/chromedp"
)

func shoppingCode(err error) string {
	var e *ActionError
	if errors.As(err, &e) {
		return e.Code
	}
	return "page_unavailable"
}

// A page can update asynchronously. Re-read, never re-dispatch the action.
func readBack(ctx context.Context, check func() (bool, error)) error {
	deadline := time.Now().Add(1500 * time.Millisecond)
	for {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		done, err := check()
		if done || err != nil {
			return err
		}
		if time.Now().After(deadline) {
			return shoppingError("result_unknown")
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(100 * time.Millisecond):
		}
	}
}

func (s *shopping) location(ctx context.Context) (string, string, error) {
	var loc string
	if err := chromedp.Evaluate("location.origin+location.pathname", &loc).Do(ctx); err != nil {
		return "", "", err
	}
	u, err := url.Parse(loc)
	if err != nil || u.Scheme+"://"+u.Host != s.origin {
		return "", "", shoppingError("wrong_origin")
	}
	kind, _ := ClassifyPage(loc)
	if kind == "payment" {
		return "", "", shoppingError("human_confirmation_required")
	}
	return loc, kind, nil
}

func literal(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		return "null"
	}
	return string(b)
}

func domReader(loc, pageJS string, parts []section) string {
	script := `if(location.origin+location.pathname!==` + literal(loc) + `) return null;` + jsCore + pageJS + `
const details=[];`
	for _, part := range parts {
		script += "\ndetails.push((()=>{" + part.script + "\n})());"
	}
	return script
}

// A command is built internally for one specific action, never from a
// client-provided selector, element number, URL or executable string.
type shoppingCommand struct {
	note       string
	validUntil time.Time
	parts      []section
	selectJS   string
}

func (cmd shoppingCommand) script(loc string) string {
	inspect := strings.ReplaceAll(inspectTargetJS, "(SUBMIT)", "("+literal(submitLabelPattern)+")")
	check := "if(el.matches(indirect))return null;"
	commit := "HTMLElement.prototype.click.call(current.el);"
	if cmd.note != "" {
		// A note can only fill an empty, dedicated textarea. Never focus,
		// select, replace another draft, press a key or submit a form.
		check = `if(!(el instanceof HTMLTextAreaElement)||el.readOnly||el.disabled||el.value!==''||
		 el.matches('[contenteditable],[aria-disabled=true],[aria-readonly=true],.disabled,[form],[formaction]')||
		 linkedAction(el)||(el.maxLength>=0&&el.maxLength<` + strconv.Itoa(utf8.RuneCountInString(cmd.note)) + `))return null;`
		commit = `Object.getOwnPropertyDescriptor(HTMLTextAreaElement.prototype,'value').set.call(current.el,` + literal(cmd.note) + `);
		 current.el.dispatchEvent(new Event('input',{bubbles:true}));`
	}
	return `(()=>{
 const probe=()=>{
 ` + domReader(loc, shoppingPageJS, cmd.parts) + `
 if(view.login_required!==false || proof.busy)return null;
 const el=(()=>{` + cmd.selectJS + `
 })();
 if(!el || !visible(el) || !el.isConnected || !(el instanceof HTMLElement))return null;
 const indirect='form,a,label,input,select,textarea,summary,[contenteditable],[disabled],.disabled,[aria-disabled=true],[formaction],[popovertarget],[commandfor]';
 ` + check + `
 if(el.form || el.querySelector('label,a,button,input,select,textarea,summary')) return null;
 const ancestors=controlParents(el,indirect+',button,[role=button]');
 if(!ancestors)return null;
 const info=JSON.parse((function(el){` + inspect + `})(el));
 return {el,payload:JSON.stringify({raw:{view,proof,details},info,ancestors})};
 };
 const before=probe();
 if (!before) return null;
 return {payload:before.payload,commit(){
    const current=probe();
    // Same node, same hit test, same risk text and same rendered evidence.
    // No asynchronous work between this comparison and the one dispatch.
    if(!current || before.el!==current.el || before.payload!==current.payload) return false;
    ` + commit + `
    return true;
 }};
})()`
}

type controlAncestor struct {
	Labels  []string
	Markers string
}

// In addition to guardClick, check the enclosing block and any bubbling
// path. Both checked shopping actions and a visual add need these checks.
func guardShoppingTarget(kind string, info *targetInfo, ancestors []controlAncestor) error {
	for _, parent := range ancestors {
		if submitClassRE.MatchString(parent.Markers) {
			return shoppingError("human_confirmation_required")
		}
		for _, label := range append(parent.Labels, strings.Join(parent.Labels, "")) {
			t := compactText(label)
			if isGuardedLabel(t) || unsafeCheckoutRE.MatchString(t) || submitNearbyRE.MatchString(t) ||
				strings.Contains(t, "买卡") || strings.Contains(t, "买券") || strings.Contains(t, "充值") ||
				strings.Contains(t, "退款") || strings.Contains(t, "验证") {
				return shoppingError("human_confirmation_required")
			}
		}
	}
	if kind == "restaurant" && info.SubmitVisible {
		return shoppingError("human_confirmation_required")
	}
	if !info.Found || info.Disabled || info.Hit != "self" || submitClassRE.MatchString(info.Class+" "+info.HitClass) {
		return shoppingError("not_actionable")
	}
	for _, block := range info.Around {
		if isGuardedLabel(block) || submitNearbyRE.MatchString(compactText(block)) {
			return shoppingError("human_confirmation_required")
		}
	}
	return nil
}

// The browser lock spans both probes and the Go safety decision. A DOM
// change, tab switch or timeout never selects an alternative or retries.
// attempted stays true on loss of the reply: the event may have fired.
func (s *shopping) act(ctx context.Context, p *shoppingPage, cmd shoppingCommand) (attempted bool, err error) {
	if s.origin == "" || p == nil || p.stamp == "" || s.account == "" {
		return false, shoppingError("unverified_context")
	}
	if p.Control == "user" {
		return false, shoppingError("user_active")
	}
	err = s.browser.run(ctx, chromedp.ActionFunc(func(c context.Context) error {
		loc, kind, e := s.location(c)
		if e != nil {
			return e
		}
		if kind != p.Kind || kind == "login" {
			return shoppingError("page_changed")
		}
		if e = s.browser.checkInteractiveURL(loc); e != nil {
			return e
		}
		var remote *runtime.RemoteObject
		if e = chromedp.Evaluate(cmd.script(loc), &remote).Do(c); e != nil {
			return e
		}
		if remote == nil || remote.ObjectID == "" {
			return shoppingError("not_actionable")
		}
		defer runtime.ReleaseObject(remote.ObjectID).Do(c)
		bind := func(a *runtime.CallFunctionOnParams) *runtime.CallFunctionOnParams {
			return a.WithObjectID(remote.ObjectID)
		}
		var payload string
		if e = chromedp.CallFunctionOn("function(){return this.payload}", &payload, bind).Do(c); e != nil {
			return e
		}
		var checked struct {
			Ancestors []controlAncestor
			Raw       observation
			Info      targetInfo
		}
		if e = json.Unmarshal([]byte(payload), &checked); e != nil {
			return e
		}
		if p.stamp != s.token("rendered", loc, checked.Raw) {
			return shoppingError("page_changed")
		}
		info := &checked.Info
		if cmd.note != "" && (kind != "checkout" || isSensitiveField(info)) {
			return shoppingError("sensitive_input_blocked")
		}
		if e = guardClick(kind, info); e != nil {
			return e
		}
		if e = guardShoppingTarget(kind, info, checked.Ancestors); e != nil {
			return e
		}
		if c.Err() != nil {
			return c.Err()
		}
		if !cmd.validUntil.IsZero() {
			now := s.now()
			if !now.Before(cmd.validUntil) || serviceDay(now) != serviceDay(p.Captured) || now.Before(p.Captured) {
				return shoppingError("slot_expired")
			}
		}
		attempted = true
		var applied bool
		if e = chromedp.CallFunctionOn("function(){return this.commit()}", &applied, bind).Do(c); e != nil {
			return e
		}
		if !applied {
			attempted = false
			return shoppingError("page_changed")
		}
		return nil
	}))
	if err != nil {
		return attempted, shoppingError(shoppingCode(err))
	}
	return attempted, nil
}
