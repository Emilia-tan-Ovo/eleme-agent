// Read the rendered shop, never the page's data-* payloads or historical
// "buy again" tiles. This section is not part of the action probe.
if (login || shop || proof.shop || menu || drawer || footers.length) return null;
const root=one(document,'.ele-takeout-index');
const page=one(root,'.page-shop');
const header=one(page,'.shop-header__info');
const name=caption(one(header,'.shic2-shop-name'));
if (!name || busy(header)) return null;
const channel=deliveryMode(caption(one(one(header,'.shop-delivery-switch'),'.delivery-switch__item.active')));
const catalog=one(page,'.menu__content');
const basket=one(root,'.shop__cart');
const bar=one(basket,'.cart__wrapper');
const promo=one(basket,'.cart__promotion__wrapper');
const sheet=one(basket,'.cart__menu');
const coverage={menu:catalog?'partial':'unknown',footer:'unknown',drawer:'unknown'};

function listedPrice(el) {
  if (!consistent(el) || busy(el)) return {};
  // Ignore only the separate original-price field, not arbitrary struck
  // nodes. In particular 21 + ".90" is 21.90, while 21 + "90" is ambiguous.
  let invalid=false;
  for(let n=el;n;n=elemeParent(n)) if(struck(n)) return {};
  const raw=renderedText(el,n=>{if(struck(n))invalid=true;},{
    exclude:n=>n.matches('.menuItem--info-originalPrice'),visual:true
  }).replace(/(\d)\s*\.\s*(?=\d)/g,'$1.');
  const m=/^[¥￥]\s*([\d.]+)\s*元?\s*(起)?$/.exec(raw);
  return !invalid && m ? {value:fen(m[1]),from:!!m[2]} : {};
}

function readCards() {
  const items=[];
  let truncated=false;
  for (const group of all(catalog,'.mainList--item')) {
    const category=caption(one(group,'.mainList--item-text'));
    const list=one(group,'.mainList--item-foodlist.source-shop-menu');
    for (const row of all(list,'.menuItem')) {
      if(items.length>=600){truncated=true;break;}
      const title=caption(one(row,'.menuItem--info-title'));
      if (!title || busy(row) || all(row,'.menuItem').length) continue;
      const amount=listedPrice(one(row,'.menuItem--info-price'));
      const area=one(row,'.menuItem--info-useCouponPrice');
      const coupon=caption(one(area,'.prefix--text--show'))==='预估到手' && !cancelledAmount(area)
        ? listedPrice(one(area,'.price')) : {};
      items.push({name:title,category,availability:'unknown',incomplete:true,
        unit_fen:!amount.from?amount.value:null,minimum_fen:amount.from?amount.value:null,
        coupon_estimate_fen:!coupon.from?coupon.value:null,coupon_minimum_fen:coupon.from?coupon.value:null});
    }
    if (truncated) break;
  }
  return {present:!!catalog,complete:false,more:true,truncated,items};
}

// Only the currently open H5 drawer counts. The menu behind it may list
// the same dish with a different amount or no add-on eligibility.
function readAddons({query,category,offset,size}) {
  const panel=addonPanel(basket);
  const list=one(panel,'.makeup__menu__info_wrapper');
  if (!list || list.matches('[aria-expanded=false],[aria-hidden=true],.collapsed,[inert]')) return {};
  const tab=caption(one(panel,'.promotion-filter-option .filter-item.checked-option'));
  const filter=/^(全部|一键凑优惠|\d{1,4}(?:-\d{1,4})?元(?:以上|以下)?)$/.test(tab)?tab:'';
  const rows=category && category!==filter?[]:all(list,'.makeup__menu__info_block');
  const items=[];
  const title=row=>caption(one(row,'.makeup__menu__info_name__text'));
  // With no query, slice the card nodes before reading even their titles.
  // For a query inspect only titles outside the requested price window.
  const loaded=rows.slice(0,600);
  const matches=query?loaded.filter(row=>title(row).includes(query)):loaded;
  for (const row of matches.slice(offset,offset+size)) {
    const name=title(row);
    if (!name || all(row,'.makeup__menu__info_block').length) continue;
    const price=listedPrice(one(row,'.makeup__menu__price'));
    const qty=quantity(amount(one(row,'.cartNum')));
    items.push({name,category:filter,addon:true,incomplete:true,availability:'unknown',
      unit_fen:price.from?null:price.value,minimum_fen:price.from?price.value:null,cart_quantity:qty});
  }
  return {present:true,complete:false,more:true,truncated:rows.length>600,window:{loaded:matches.length,filter},items};
}

function readHints(c) {
  const raw=amount(promo).replace(/\s*凑单$/,'');
  if(!raw || raw.length>512 || /已过期|失效|作废|已结束|未生效|已取消|不可用/.test(raw))return;
  const parts=raw.split(/(?=再买)/);
  if(!parts[0].startsWith('再买')) {
    // A progress marker may precede the next tier, and some layouts
    // render it twice. Do not reinterpret unrelated text as a prefix.
    if(!/^(?:已减\s*[¥￥]?\s*[\d.]+\s*元?\s*)+$/.test(parts.shift()))return;
  }
  for (const part of parts) {
    const next=/^再买\s*[¥￥]?\s*([\d.]+)\s*元?\s*再减\s*[¥￥]?\s*([\d.]+)\s*元?\s*[、，,]?\s*$/.exec(part);
    if(!next || !(fen(next[1])>0 && fen(next[2])>0))continue;
    if(c.hints.length===12){c.missing.push('hints_truncated');break;}
    c.hints.push({source:'footer',mode:'unknown',gap_fen:fen(next[1]),discount_fen:fen(next[2])});
  }
}

function readBasket() {
  const c={coverage:'unknown',checkout_entry:'unknown',missing:['identity_unverified'],lines:[],hints:[]};
  if(!bar || busy(bar) || busy(sheet))return c;
  coverage.footer='partial';
  const button=one(bar,'.cart__settle');
  const settle=elemeSquash(caption(button));
  if (settle.includes('未选必选品')) {
    c.missing.push('required_item');
    c.checkout_entry='disabled';
  } else if(settle==='去结算' && exactAction(button,settle)) {
    c.checkout_entry=availability(button);
  }
  const delivery=one(bar,'.cart__delivery');
  const charge=one(delivery,'.cart__delivery--text:not(.cart__delivery_delete)');
  if(amount(charge)==='免配送费') c.delivery_fen=0;
  // Distinct labels, not two discounts to add together. A progress
  // milestone may render the same figure in two overlapping layers.
  const total=/^共优惠\s*[¥￥]\s*([\d.]+)\s*元?$/.exec(amount(one(delivery,'.cart__delivery--promotion')));
  if(total)c.footer_discount_fen=fen(total[1]);
  if(promo && !busy(promo)) {
    const current=/^已减\s*[¥￥]?\s*([\d.]+)\s*元?$/.exec(amount(one(promo,'.promotion-progress-item-current')));
    if(current)c.progress_reduction_fen=fen(current[1]);
    readHints(c);
  }
  const counts=all(bar,'.cart__selected_number');
  const unselected=one(bar,'.cart__unselected_tip');
  const selected=one(bar,'.cart__selected');
  if(unselected && !sheet && !selected && !counts.length && one(bar,'.cart__circle.disable') &&
      money(unselected)===0) {
    c.count=c.subtotal_fen=0;
    coverage.drawer=c.coverage='empty';
    return c;
  }
  if (unselected || counts.length!==1) return c;
  const count=quantity(amount(counts[0]));
  if(!count)return c;
  c.coverage='partial';
  c.count=count;
  const estimated=/^[¥￥]\s*([\d.]+)\s*预估券后价$/.exec(amount(selected));
  if (estimated)c.estimated_fen=fen(estimated[1]);
  if (c.estimated_fen==null)c.missing.push('estimated_price');
  const extra=one(sheet,'.menu__extra');
  if(caption(one(extra,'.menu__extra_name'))==='打包费' && /^[¥￥]$/.test(amount(one(extra,'.menu__extra_unit'))))
    c.packaging_fen=money(one(extra,'.menu__extra_number'));
  const rows=all(sheet,'.menu__info_block');
  for (const row of rows.slice(0,100)) {
    const name=caption(one(row,'.menu__info_name__text'));
    const qty=quantity(amount(one(row,'.cartNum')));
    // The shown row amount may be a line total. Do not multiply it.
    c.lines.push({name,quantity:qty,unit_fen:qty===1?money(one(row,'.menu__price')):null});
  }
  if (sheet) coverage.drawer='partial';
  if (rows.length>100 || c.lines.some(l=>!l.name||!l.quantity) ||
      c.lines.reduce((n,l)=>n+l.quantity,0)!==count) c.missing.push('lines');
  else if(c.lines.some(l=>l.unit_fen==null)) c.missing.push('unit_price');
  else c.subtotal_fen=c.lines.reduce((n,l)=>n+l.unit_fen,0);
  return c;
}

function readRules() {
  const rules=[];
  function rule(raw,source) {
    const m=/^满?\s*[¥￥]?\s*([\d.]+)\s*元?\s*减\s*[¥￥]?\s*([\d.]+)\s*元?$/.exec(raw);
    if(!m || rules.length>=40)return;
    const threshold=fen(m[1]),discount=fen(m[2]);
    if(threshold>0 && discount>0 && threshold>=discount)
      rules.push({source,mode:'unknown',threshold_fen:threshold,discount_fen:discount});
  }
  for(const tag of all(one(header,'.shop-n__taglist'),'.shop-n__tag__simulated'))rule(amount(tag),'shop_label');
  for(const box of all(one(header,'.shop-coupon-wrap'),'.shop-coupon'))rule(amount(one(box,'.shop-coupon__condition')),'voucher');
  const raw=amount(promo);
  if(!busy(promo) && raw && raw.length<=256) {
    const tiers=raw.replace(/\s*(?:\.{3}|…+)\s*加购越多，红包越大[!！]?$/,'');
    for(const tier of tiers.split(/[、，,]/))rule(tier.trim(),'footer');
  }
  return rules;
}

return {name,channel,regions:coverage,cart:readBasket(),
  menu:addonWindow?readAddons(addonWindow):wantMenu?readCards():undefined,rules:wantDeals?readRules():undefined};
