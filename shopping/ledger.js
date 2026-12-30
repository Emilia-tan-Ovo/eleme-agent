// Composed-tree reader shared by checkout and an explicitly selected order.
// Read named fields, never the nearest currency-looking text in the page.
function readLedger(root, paid) {
  const details = one(root, '.fee-details,.bill-details,[aria-label="费用明细"]');
  const goods = one(root, '.order-items,[aria-label="订单商品"]');
  const items = all(goods, cartRowSelector);
  const total=one(root,paid?'.amount-paid,[aria-label="实付"]':'.amount-due,[aria-label="应付"]');
  let pending=busy(total);
  for(let n=total;n;n=elemeParent(n)){
    if(n.matches('[aria-busy=true],.loading,.load-error')) pending=true;
  }
  const count = quantity(text(one(goods, '.item-count,[aria-label="商品件数"]')));
  const out = {
    count, rows:[], keys:[], itemsPartial:busy(goods) || !count || items.length>100,
    fees:[], expanded:!!details && !busy(details) && details.matches('[aria-expanded=true],.expanded') &&
      !details.matches('[aria-expanded=false],.collapsed') && !all(details,'[aria-expanded=false],.collapsed,.show-more').length,
    total:pending ? null : price(total),
    card:'unknown'
  };
  for (const row of items.slice(0,100)) {
    const specs=all(row,'.spec,.sku-name,[aria-label="规格"]');
    const spec=specs.length===1 ? label(specs[0]) : '';
    if (specs.length && !spec) out.itemsPartial=true;
    out.keys.push(identity(row,'data-sku-id'));
    out.rows.push({
      name:label(one(row,'.name,.item-name,.goods-name,[aria-label="商品名"]')),
      spec,
      quantity:quantity(text(one(row,'.quantity,.count,[aria-label="数量"]'))),
      unit_fen:price(one(row,'.unit-price,[aria-label="单价"]'))
    });
  }

  const fees=details ? pricingElements(details,'.fee-row,li,[role=listitem]') : [];
  if (fees.length>40) out.expanded=false;
  for (const row of fees.slice(0,40)) {
    const type=elemeSquash(label(one(row,'.fee-name,.fee-label')));
    const amount=one(row,'.fee-amount,.current-price');
    const match=/^([-−])?\s*[¥￥]?\s*([0-9.]+)\s*元?$/.exec(amountText(amount));
    const value=match && fen(match[2]);
    const offerKey=identity(row,'data-coupon-id')+'|'+text(one(row,'.offer-title,.voucher-name')).slice(0,128);
    out.fees.push({type, offerKey, value, negative:!!match?.[1]});
  }
  const cards=all(root,'.card-offer,.paid-card');
  if (!cards.length) out.card='none';
  if (cards.length===1) {
    const el=cards[0];
    if (el.matches('[aria-checked=true],.selected,.purchased')) out.card='selected';
    else if (el.matches('[aria-checked=false],.advertisement')) out.card='advertised';
  }
  return out;
}

function readCheckout(){
  const entryRisk=entry.some(el=>[el,...pricingElements(el,'*')].some(node=>
    linkedAction(node) || ['aria-label','title','alt'].some(attr=>{
       const value=elemeSquash(elemeAttr(node,attr));
       return !!value && value!=='去结算';
    })));
  const note=one(document,'.order-note .note-value,[aria-label="当前订单备注"]');
  const noteRoot=one(document,'.order-note');
  const noteText=note?.matches('.placeholder') && /^(未填写|填写备注|添加备注)$/.test(text(note)) ? '' : text(note).slice(0,256);
  // Keep draft values in the renderer. Only a matching display can
  // confirm a note; an unsaved draft is never evidence of success.
  const draft=all(noteRoot,'textarea').some(box=>box.value!==''&&box.value!==noteText);
  const table=one(document,'.tableware,[aria-label="餐具选择"]');
  const selected=one(table,'.selected,[aria-checked=true],[aria-selected=true],:checked');
  const option=selected&&!cancelledAmount(selected)&&!selected.matches('[aria-checked=false],[aria-selected=false]') ?
    elemeSquash(label(selected)):'';
  const selectedTime=one(document,'.delivery-time,[aria-label="已选送达时间"]');
  const slot=selectedTime&&!busy(selectedTime)&&!cancelledAmount(selectedTime)?elemeSquash(text(selectedTime)):'';
  // Some pickers disappear BEFORE a separate Yes/No confirmation.
  // A provisional summary underneath such a dialog is not a receipt.
  const popup=all(document,'dialog,[role=dialog],[role=alertdialog],[aria-modal=true],.modal,.dialog,.popup')
    .some(el=>!el.matches('.delivery-slots,[aria-label="预约送达时间"]') ||
      all(el,'button,[role=button]').some(b=>!b.matches('.time-slot')));
  const pendingTime=popup||all(document,'.delivery-slots,[aria-label="预约送达时间"]').some(busy) ||
    all(document,'button,[role=button]').some(el=>/确认(?:预约|时段|送达时间|配送时间)|(?:预约|时段)确认/.test(
      elemeSquash(text(el)+elemeAttr(el,'aria-label')+elemeAttr(el,'title'))));
  return {
    ledger:readLedger(document,false), entryRisk,
    noteKnown:!!note && !draft && !busy(note) && !busy(noteRoot) && !cancelledAmount(note) &&
      !all(note,'input,textarea,[contenteditable]').length,
    note:noteText,
    tableware:!table||busy(table) ? 'unknown' :
      /^(不需要餐具|无需餐具|不需要|[1-9]\d?份(?:餐具)?)$/.test(option) ? option :
      table.matches('[aria-required=true],.required') && /^(请选择|请选择餐具)$/.test(option) ? 'required' : 'unknown',
    slot:/^(尽快送达|\d{4}-\d\d-\d\d\d\d:\d\d[-–~至]\d\d:\d\d)$/.test(slot) ? slot.replace(/^(\d{4}-\d\d-\d\d)(\d\d:\d\d)[-–~至]/,'$1 $2–') : '',
    blocked:pendingTime||all(document,'.required-missing,.selection-required,[aria-invalid=true]').length>0
  };
}
