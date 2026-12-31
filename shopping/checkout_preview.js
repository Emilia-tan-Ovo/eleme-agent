// Read only the H5 confirmation sheet. The saved address, note, optional
// insurance, post-order rewards and clicked payment method are not evidence.
if (login || proof.shop || shop || dialogs.length) return null;
const root=one(document,'.chk-body');
const food=one(root,'.food-list');
const fees=one(root,'.food-extra');
const name=caption(one(food,'.food-list__title'));
if (!root || !food || !name || !fees || busy(food) || busy(fees) ||
    root.matches('[aria-busy=true],.loading,.load-error')) return null;

// Exclude only a known separate field (original price or total savings).
// Do not concatenate ordinary adjacent numbers or discard a struck digit.
function current(el, exclude, pattern) {
  if (!consistent(el) || busy(el)) return null;
  for(let n=el;n;n=elemeParent(n)) if(struck(n))return null;
  let bad=false,skipped=false;
  const value=renderedText(el,n=>{if(struck(n)) bad=true;},{
    exclude:n=>{
      if(n===el || !n.matches(exclude))return false;
      // A CSS class alone is not proof this is a separate amount. In
      // particular ".50" must never disappear into the savings label.
      const original=exclude==='.food-item__origin-price';
      const description=original && consistent(n)?text(n):amount(n);
      const match=(original?pricePattern:/^已优惠\s*[¥￥]\s*([\d.]+)$/).exec(description);
      if(skipped || !match || fen(match[1])===null)bad=true;
      skipped=true;
      return true;
    },visual:true
  }).replace(/(\d)\s*\.\s*(?=\d)/g,'$1.');
  const m=pattern.exec(value);
  return !bad && m ? fen(m[1]) : null;
}
const pricePattern=/^[¥￥]\s*([\d.]+)$/;
const items=all(food,'.food-item');
let partial=items.length>100 || all(food,'.show-more,.food-list__more,.collapsed,[aria-expanded=false]').length>0;
const lines=items.slice(0,100).map(row=>{
  const title=caption(one(row,'.food-item__title-text-checkout'));
  const desc=all(row,'.food-item__subTitle');
  const spec=desc.length===1?caption(desc[0]):'';
  const qty=quantity(amount(one(row,'.food-item__number')));
  if ((desc.length && !spec) || all(row,'.food-item').length) partial=true;
  const value=current(one(row,'.food-item__price-upper'),'.food-item__origin-price',pricePattern);
  return {name:title,spec,quantity:qty,unit_fen:qty===1?value:null};
});

function fee(selector, title, key, value, pattern) {
  const rows=all(fees,selector).filter(row=>key.test(caption(one(row,title))));
  if(rows.length!==1 || cancelledAmount(one(rows[0],title)))return null;
  const match=pattern.exec(amount(one(rows[0],value)));
  return match ? fen(match[1]):null;
}
const charge=key=>fee('.food-extra__fee-item','.food-extra__fee-item-name',key,'.food-extra__priceLayout',pricePattern);
// A "关注可再领…" badge can sit in the title, before the amount, or
// beside both. It is never an applied coupon. Require the whole row to
// agree with the specific signed amount, not just a number somewhere in it.
function discount(title) {
  const rows=all(fees,'.food-extra__hongbao').filter(row=>
    elemeSquash(renderedText(row,null,{visual:true})).startsWith(title));
  if(rows.length!==1)return null;
  const row=rows[0];
  const left=amount(one(row,'.food-extra__hongbao-left'));
  const right=amount(one(row,'.food-extra__hongbao-right-content'));
  const full=amount(row);
  if(!left.startsWith(title) || !full.startsWith(left) || !full.endsWith(right))return null;
  const value=/[-−]\s*[¥￥]\s*([\d.]+)$/.exec(right);
  if(!value)return null;
  const badge=full.slice(title.length,-value[0].length).trim();
  if(badge) {
    const extra=/^关注\s*可再领\s*[¥￥]?\s*([\d.]+)\s*元$/.exec(badge);
    if(title!=='店铺活动/券' || !extra || !(fen(extra[1])>0))return null;
  }
  return fen(value[1]);
}

// Both the price sheet and fixed footer can be rendered. If either is
// duplicated, malformed or stale, never silently prefer the cheaper one.
const summary=all(root,'.food-extra__num');
const sticky=all(root,'.submit-btn__detail');
const totals=[];
for (const el of summary) {
  totals.push(!busy(el) && amount(one(el,'.food_coupon_item_title'))==='合计'
    ? current(one(el,'.food-extra__favour'),'.food-extra__discount',pricePattern) : null);
}
for (const el of sticky) {
  totals.push(current(el,'.submit-btn__price',/^合计\s*[¥￥]\s*([\d.]+)$/));
}
const total=summary.length<=1 && sticky.length<=1 && totals.length && totals.every(x=>x===totals[0]) ? totals[0] : null;

const selected=caption(one(one(root,'.checkout-tab'),'.checkout-tab__btn-active'));
const mode=selected==='外卖配送'?'delivery':deliveryMode(selected);
const ware=elemeSquash(amount(one(root,'.tableware__content333')));
const table=/^您已在店内选择「(无需餐具|不需要餐具|[1-9]\d?份餐具)」$/.exec(ware);
const fallback=/^您已默认「(需要餐具|无需餐具|不需要餐具|[1-9]\d?份餐具)」$/.exec(ware);
// Some layouts show two sides, "立即送出" and "预约配送", rather
// than the original time field. An ETA belongs only to the selected
// immediate side, never to insurance copy or a reservation option.
function deliveryText() {
  const original=all(root,'.checkout-delivey-time__text');
  const groups=all(root,'.checkout-delivery-time-booking-group_body');
  if(!groups.length)return original.length===1?elemeSquash(amount(original[0])):'';
  if(original.length || groups.length!==1 || busy(groups[0]))return '';
  const modes=all(document,'.checkout-tab__btn-active,.current-delivery-mode,.delivery-mode[aria-selected=true]');
  if(modes.some(el=>{
    const value=caption(el);
    return value!=='外卖配送' && deliveryMode(value)!=='delivery';
  }))return '';
  const group=groups[0], side='.checkout-delivery-time-booking-2side';
  const options=all(group,side);
  const current=one(group,side+'.booking_select_one');
  if(!current || options.length!==2)return '';
  const other=options.find(n=>n!==current);
  if(elemeInside(other,current) || elemeInside(current,other))return '';
  // A stale selection class on a wrapper must not win over the actual
  // tabs inside. Check both sides for contradicting visible state.
  const inactive='.disabled,[disabled],[aria-disabled=true i],[aria-selected=false i],[aria-checked=false i],[aria-current=false i],.booking_select_two';
  const chosen='[aria-selected=true i],[aria-checked=true i],[aria-current=true i],.active,.selected,.booking_select_two,.booking_select_one';
  if(current.matches(inactive) || pricingElements(current,inactive).length ||
     other.matches(chosen) || pricingElements(other,chosen).length)return '';
  const panel=one(current,'.checkout-delivery-time-booking-side');
  const title=one(panel,'.checkout-delivery-time-booking-side_title');
  const content=one(panel,'.checkout-delivery-time-booking-side_content');
  const subtitle=one(content,'.checkout-delivery-time-booking-side_subtitle');
  const value=elemeSquash(amount(subtitle));
  if(elemeSquash(amount(title))!=='立即送出' || elemeSquash(amount(content))!==value ||
     elemeSquash(amount(current))!=='立即送出'+value)return '';
  return value;
}
const prompt=deliveryText();
const eta=/^预计(?:[01]\d|2[0-3]):[0-5]\d(?:[-–至~](?:[01]\d|2[0-3]):[0-5]\d)?送达$/.test(prompt);
const starts=new Set(all(root,'.announcement-swiper-item').filter(n=>!cancelledAmount(n))
  .map(caption).filter(t=>/^(?:[01]\d|2[0-3]):[0-5]\d\s*开始配送$/.test(t)));
return {name,mode,partial,tableware:table?table[1]:'unknown',
  tablewareDefault:fallback?fallback[1]:'',estimate:eta?prompt:'',
  prompt:prompt==='选择送达时间'?prompt:'',
  notice:starts.size===1?[...starts][0]:'',
  bill:{lines,total_fen:total,packaging_fen:charge(/^(?:打包费|包装费)$/),delivery_fen:charge(/^配送费$/),
    store_discount_fen:discount('店铺活动/券'),voucher_fen:discount('闪购红包')}};
