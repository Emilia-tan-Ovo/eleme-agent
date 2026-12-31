// Only fixed shopping labels, never a client selector. No menu rows,
// one-click suggestions, upsells, clear, submit or payment controls.
const items=[];
if (login || proof.busy || dialogs.length) return {items};
const root=one(document,'.ele-takeout-index');
const page=one(root,'.page-shop');
const header=one(page,'.shop-header__info');
const name=caption(one(header,'.shic2-shop-name'));
const basket=one(root,'.shop__cart');
const bar=one(basket,'.cart__wrapper');
if (!name || !bar || busy(header) || busy(bar)) return {items};

const candidates=[];
function consider(el, pattern) {
  const label=elemeSquash(caption(el));
  if (!pattern.test(label) || !safeCartTarget(el,label) || !exactAction(el,label) || cancelledAmount(el)) return;
  const state=availability(el);
  if(state==='enabled' || state==='outside_view') candidates.push({el,label});
}
const panel=addonPanel(basket);
if (panel) {
  const tabs=all(panel,'.promotion-filter-option .filter-item');
  if (tabs.length>32) return {name,items};
  for(const el of tabs) {
    consider(el,/^(?:全部|\d{1,4}(?:-\d{1,4})?元(?:以上|以下)?)$/);
  }
} else if (all(basket,'.makeup__menu,.eleme__popup-content').length) {
  return {name,items};
} else {
  const promo=one(basket,'.cart__promotion__wrapper');
  if (promo && !busy(promo) && !/一键|领券|购卡|开通/.test(elemeSquash(renderedText(promo,null,{visual:true})))) {
    for(const el of all(promo,'*')) {
      if([...el.childNodes].some(n=>n.nodeType===3 && elemeSquash(n.nodeValue)==='凑单')) consider(el,/^凑单$/);
    }
  }
}
const settle=one(bar,'.cart__settle');
if (settle) consider(settle,/^去结算$/);
const counts=new Map();
for(const {label} of candidates)counts.set(label,(counts.get(label)||0)+1);
const unique=candidates.filter(c=>counts.get(c.label)===1);
for(const {el,label} of unique.slice(start,start+limit)) {
  const ref='e'+(start+items.length+1);
  el.setAttribute('data-eleme-cart-label',label);
  el.setAttribute('data-eleme-ref',ref);
  items.push({ref,role:'control',label});
}
return {name,items,more:unique.length>start+items.length};
