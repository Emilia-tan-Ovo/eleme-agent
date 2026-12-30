package main

import "time"

type desktopReader struct {
	origin, script string
	now            func() time.Time
}

// The legacy parser selects its visible card (or a single detail).
// Collect independent identity evidence from the very same evaluation.
// No second page read, navigation, extra polling or background tab.
func newDesktopReader(origin string, now func() time.Time) *desktopReader {
	return &desktopReader{origin: origin, now: now, script: `(()=>{
 const original=` + pageStateJS + `;
 if(!document.body||location.origin!==` + literal(origin) + `||
    !/order[-_](?:list|detail)/i.test(location.pathname)||
    /cashier|payment|\/pay\/|login|verify/i.test(location.pathname))return original;
 try{
  ` + jsCore + shoppingPageJS + ordersJS + `
  const state=JSON.parse(original);
  if(view.login_required){
    state.checked={login:true};
    return JSON.stringify(state);
  }
  if(!proof.account)return original;
  const checked=readOrders()||{account:proof.account,rows:[]};
  if(!checked.detail){
    const displayed=Array.from(document.querySelectorAll('.ol-card'));
    checked.rows.forEach((r,i)=>r.position=displayed.indexOf(orderCards[i]));
  }
  state.checked=checked;
  return JSON.stringify(state);
 }catch{return original}
})()`}
}

// Private and in-memory only; never add the digest or proof to Tracker JSON.
type desktopObservation struct {
	login   bool
	account string
	key     string
	row     orderSummary
	readAt  time.Time
}

func (d *desktopReader) match(page *renderedOrders, t *Tracker, position int) *desktopObservation {
	ob := &desktopObservation{readAt: d.now().UTC(), login: page.Login}
	if page.Account == "" {
		return ob
	}
	ob.account = digest(d.origin, page.Account)
	if t.PageKind == "order_detail" {
		if !page.Detail || len(page.Rows) != 1 {
			return ob
		}
	} else if t.PageKind != "orders" || page.Detail || position < 0 {
		return ob
	}
	for _, raw := range page.Rows {
		if !page.Detail && (raw.Position == nil || *raw.Position != position) {
			continue
		}
		key := raw.targetKey(d.origin, page.Account)
		if key == "" {
			return ob
		}
		row := raw.summary(ob.readAt)
		o := t.Order
		if row.Placed == nil || o == nil || row.Status != o.StatusKey ||
			(o.OrderRef != "" && o.OrderRef != "尾号 "+raw.Key[len(raw.Key)-4:]) {
			return ob
		}
		row.Shop = shopView{}
		ob.key, ob.row = key, row
		return ob
	}
	return ob
}
