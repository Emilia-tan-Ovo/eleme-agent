// The rendered history card must explicitly identify both the historical
// order and today's destination cart. "Buy again" is not a checkout.
const unavailableSelector='.sold-out,.unavailable,.off-shelf,.out-of-stock,.shop-closed';
function unavailable(root){
  if(!root)return false;
  return root.matches(unavailableSelector)||pricingElements(root,unavailableSelector).length>0 ||
    /下架|售罄|售完|缺货|无货|不可售|已失效|暂停营业|库存不足|休息中|打烊/.test(
      elemeSquash(renderedText(root,null,{visual:true})));
}
function reorderButton(index){
  const panel=one(orderCards[index],'.reorder-panel');
  const action=orderButton(panel,'.reorder-btn','再买一单');
  return action?.matches('button[type=button]')?action:null;
}
function otherCartVisible(panel,cart){
  // A generic footer is also a cart source in readCart. Any extra
  // source makes the panel's empty-cart assertion insufficient.
  if(footers.length||drawer||all(document,'footer').length)return true;
  const key=identity(panel,'data-shop-id');
  return all(document,'.existing-cart,.cart-count,.cart-list,.cart-items,[aria-label="已选商品"],[aria-label="购物车明细"]').some(el=>{
    if(elemeInside(cart,el))return false;
    const stores=new Set();
    for(let n=el;n;n=elemeParent(n))if(n.hasAttribute('data-shop-id'))stores.add(identity(n,'data-shop-id'));
    if(stores.size===1&&!stores.has('')&&!stores.has(key))return false;
    // Another card can show the same shop's cart. Only a consistent
    // explicit empty cart is compatible with the selected panel.
    const owner=el.closest('.existing-cart');
    return !owner||!consistentText(owner)||cancelledAmount(owner)||
      !/^(?:共)?0件购物车为空$/.test(elemeSquash(text(owner)))||pricingElements(owner,cartRowSelector).length>0;
  });
}
function readReorder(index){
  const card=orderCards[index];
  if(!card||!orderKey(card))return null;
  const panel=one(card,'.reorder-panel');
  if(!panel)return {reason:'entry_unavailable'};
  const otherAddress=el=>el.hasAttribute('data-address-id')&&
    identity(el,'data-address-id')!==identity(address,'data-address-id');
  if(!address||!consistentText(address)||elemeInside(orderList,address)||!identity(panel,'data-address-id')||
     pricingElements(panel,'[data-address-id]').some(otherAddress))return {reason:'address_changed'};
  for(let el=panel;el;el=elemeParent(el))if(otherAddress(el))return {reason:'address_changed'};
  if(!identity(panel,'data-shop-id'))return {reason:'shop_unverified'};
  if(unavailable(card))return {reason:'unavailable_item'};
  const stock=one(panel,'.reorder-stock');
  if(!consistentText(stock)||cancelledAmount(stock)||elemeSquash(text(stock))!=='全部可售')
    return {reason:'availability_unverified'};
  const effect=one(panel,'.reorder-effect');
  const controls=pricingElements(panel,'button,[role=button],input,select,textarea,a');
  const button=reorderButton(index);
  if(!button||controls.length!==1||availability(button)!=='enabled')return {reason:'entry_unavailable'};
  if(!consistentText(panel)||!effect||cancelledAmount(effect)||elemeSquash(text(effect))!=='仅加入购物车')
    return {reason:'effect_unverified'};
  const cart=one(panel,'.existing-cart');
  const count=quantity(text(one(cart,'.cart-count')));
  if(count>0)return {reason:'existing_cart',count};
  if(!cart||otherCartVisible(panel,cart)||count!==0||cancelledAmount(cart)||pricingElements(cart,cartRowSelector).length||
     !/^(?:共)?0件购物车为空$/.test(elemeSquash(text(cart))))return {reason:'cart_unverified'};

  // Only four known fields may participate. Do not try to enumerate all
  // possible wordings of an extra purchase or cart replacement.
  const fields=new Set([button,effect,stock,cart]);
  const remainder=renderedText(panel,null,{visual:true,exclude:n=>fields.has(n)});
  if(fields.size!==4||elemeSquash(remainder)||[panel,...pricingElements(panel,'*')].some(el=>
      el.matches('img,svg,canvas,iframe,object,video,[contenteditable],summary,form,label')||linkedAction(el)||
      ['title','aria-label','alt'].some(k=>elemeAttr(el,k)&&elemeSquash(elemeAttr(el,k))!==elemeSquash(text(el)))))
    return {reason:'effect_unverified'};

  const ledger=readLedger(card,true);
  if(!consistentText(one(card,'.order-items,[aria-label="订单商品"]')))ledger.itemsPartial=true;
  if(!consistentText(one(card,'.amount-paid,[aria-label="实付"]')))ledger.total=null;
  return {count,ledger};
}
function destinationIssue(){
  if(all(document,'dialog,[role=dialog],[role=alertdialog],[aria-modal=true],.modal,.popup').length)
    return 'manual_confirmation';
  // A sold-out item on the normal menu may have nothing to do with
  // this order. Check the cart and notices, not the entire shop text.
  const notice=all(document,unavailableSelector+',.toast,[role=alert],.cart-warning').some(el=>{
    for(let n=el;n;n=elemeParent(n)){
      if(n.matches('.menu,.goods-list,[aria-label="菜单"],.menu-item,.shop-card')||
          n.hasAttribute('data-shop-id')&&identity(n,'data-shop-id')!==proof.shop)return false;
    }
    return unavailable(el);
  });
  if(closedDestination()||unavailable(drawer)||unavailable(footer)||notice)return 'unavailable_item';
  if(!consistentText(address)||!consistentText(shop)||!consistentText(drawer)||!consistentText(footer))
    return 'cart_unverified';
  return '';
}
