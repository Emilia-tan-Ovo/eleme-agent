// A menu preview is not authority to update a SKU. Locate one exact plain
// add on the current page, equivalent to picking a visual control by hand.
function skip(reason){return {name,reason};}
if (proof.busy || dialogs.length || sheet || all(root,'.eleme__popup-content,.makeup__menu').length)
  return skip('overlay_or_busy');
if (name!==request.shop_name || !catalog || !bar) return skip('shop_mismatch');
const cart=readBasket();
const channel=previewMode(cart);
if (channel!=='delivery') return skip('delivery_unconfirmed');
if (cart.count!==0 || cart.coverage!=='empty')
  return skip('cart_not_empty');

let match;
for (const group of all(catalog,'.mainList--item')) {
  const category=caption(one(group,'.mainList--item-text'));
  if (request.category && category!==request.category) continue;
  const list=one(group,'.mainList--item-foodlist.source-shop-menu');
  for (const row of all(list,'.menuItem')) {
    if (caption(one(row,'.menuItem--info-title'))!==request.item_name) continue;
    if (match) return skip('ambiguous_item');
    match={row,category};
  }
}
if(!match)return skip('item_not_found');
const {row,category}=match;
// The only plus in a card can belong to a different dish. A paid option
// may be a sibling of the button rather than one of its ancestors.
const boundaries=[menuRowSelector,cartRowSelector,optionGroupSelector,
  '.menuItem,.sold-out,[data-sku-id],.sku-option,.extra-price,.price-delta',
  'input,select,[role=radio],[role=checkbox]'].join(',');
if (busy(row) || paidService(row) || row.matches('.sold-out,.unavailable') ||
    pricingElements(row,boundaries).length || row.querySelector(optionGroupSelector) ||
    /售罄|已售完|选规格|选套餐|起购|起售|至少购买|起订|起点|起拍|一键|提交订单|去支付/.test(elemeSquash(renderedText(row,null,{visual:true}))))
  return skip('not_plain_add');
const unit=listedPrice(one(row,'.menuItem--info-price'));
if (!unit.value || unit.from) return skip('price_uncertain');
const button=one(row,'button,[role=button]');
if (!button || !elemeInside(row,button) || !standaloneControl(button) || !consistent(button) || linkedAction(button) ||
    !['enabled','outside_view'].includes(availability(button))) return skip('control_unavailable');
const ancestors=controlParents(button,optionGroupSelector);
if(!ancestors)return skip('control_unavailable');
const shown=elemeSquash(text(button));
if (shown!==elemeSquash(elemeTextOf(button)) || (shown && shown!=='加购') ||
    (!shown && elemeSquash(elemeAttr(button,'aria-label'))!=='加购'))return skip('not_plain_add');
for(const n of [button,...button.querySelectorAll('*')]){
  if(linkedAction(n) || ['aria-label','title','alt'].some(k=>elemeAttr(n,k) && elemeSquash(elemeAttr(n,k))!=='加购'))
    return skip('not_plain_add');
}
// A cloned DOM subtree copies attributes, not these transient properties.
// Re-resolve labels, price, channel, empty cart, physical nodes and hit
// target on both probes. Do not emit an ordinal for a neighbouring plus.
for(const el of [header,bar,row,button]){
  if(!click)Object.defineProperty(el,'__elemeMenuPick',{value:nonce,configurable:true});
  else if(el.__elemeMenuPick!==nonce)return skip('stale_ref');
}
const evidence={proof,channel,cart,price:amount(one(row,'.menuItem--info-useCouponPrice'))};
const result={name,category,unit:unit.value,evidence};
if(click){
  if(availability(button)==='outside_view')button.scrollIntoView({block:'center',inline:'center',behavior:'instant'});
  result.ancestors=ancestors;
  result.target=JSON.parse(inspect(button));
}
return result;
