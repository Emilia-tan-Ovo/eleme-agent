// Menu and add-on lists share labels and limits, not paging state.
// This function is injected only when the caller asks for catalog data.
const menuRowSelector='.menu-item,.food-card,.goods-item,[role=listitem][data-sku-id]';
function menuRows(root) {
  return all(root,menuRowSelector);
}
function quantityButtons(row,add) {
  const accepted=add ? /^(\+|＋|加购|加入购物车|添加|增加)$/ : /^(-|−|减|减少)$/;
  return all(row, 'button,[role=button],tiga-button,'+(add?'.add-btn':'.minus-btn')).filter(el=>{
    for(let n=el;n && n!==row;n=elemeParent(n)) {
      if(n.matches('[data-sku-id]') && identity(n,'data-sku-id')!==identity(row,'data-sku-id')) return false;
      // The boundary is the same even for a nested card with no SKU.
      if(n.matches(menuRowSelector) || n.matches(cartRowSelector) ||
         n.matches('label,form,a,fieldset,.spec-group'))return false;
    }
    const names=[text(el),elemeAttr(el,'aria-label'),elemeAttr(el,'title')].filter(Boolean);
    return names.length>0 && names.every(v=>accepted.test(elemeSquash(v)));
  });
}
function stock(el) {
  if (el.matches('.sold-out') || all(el,'.sold-out').length) return 'sold_out';
  if (el.matches(':disabled,[disabled],.disabled,[aria-disabled=true],.unavailable') ||
      el.querySelector('input:disabled,option:disabled')) return 'unavailable';
  return 'available';
}
function readOptions(field) {
  const attr=elemeAttr(field,'aria-required');
  const options=all(field,'label,[role=radio],[role=checkbox],.sku-option').slice(0,40).map(el=>{
    const extra=one(el,'.extra-price,.price-delta');
    const delta=amountText(extra||el).match(/\+\s*[¥￥]\s*([\d.]+)\s*元?$/);
    const extraFen=delta ? fen(delta[1]) : null;
    const unknownFee=extraFen===null && (!!extra || /[+＋¥￥元]|加价/.test(text(el)));
    const name=one(el,'.option-name');
    const input=one(el,'input[type=checkbox],input[type=radio]');
    const selected = el.matches('[aria-checked=true],.selected') ? true :
      el.matches('[aria-checked=false]') ? false : input ? input.checked : null;
    return {name:label(name||el).replace(/\s*\+\s*[¥￥][\d.]+$/,''),
      availability:stock(el), selected, extra_fen:extraFen, unknown_fee:unknownFee};
  });
  return {name:label(one(field,'legend,.group-name')),required:attr==='true' ? true :
    attr==='false' ? false : null,options};
}
function readDish(row) {
  const name=label(one(row,'.name,.goods-name,.item-name,[aria-label="商品名"]'));
  const specs=all(row,'.spec,.sku-name,[aria-label="规格"]');
  const spec=specs.length===1 ? label(specs[0]) : '';
  const category=label(one(row,'.category,.category-name'));
  const amount=one(row,'.price,.unit-price,[aria-label="单价"]');
  const from=amountText(amount).match(/^[¥￥]?\s*([\d.]+)\s*元?\s*起$/);
  const limit=text(one(row,'.limit,.limit-count')).match(/^限购\s*(\d{1,3})\s*份$/);
  const fields=all(row,'fieldset,.spec-group,[role=radiogroup]');
  const groups=fields.slice(0,12).map(readOptions);
  const add=quantityButtons(row,true);
  const sold=row.matches('.sold-out') || all(row,'.sold-out').some(el=>!fields.some(f=>elemeInside(f,el)));
  const availability=sold ? 'sold_out' : row.matches('[disabled],.disabled,[aria-disabled=true],.unavailable') ?
    'unavailable' : add.length===1 ? stock(add[0]) : 'unknown';
  return {key:identity(row,'data-sku-id'),name,spec,category,availability,groups,
    unit_fen:price(amount),minimum_fen:from ? fen(from[1]) : null,limit:limit ? Number(limit[1]) : null,
    incomplete:fields.length>12 || busy(row) || specs.length>1 || all(row,menuRowSelector).length>0 ||
      groups.some(g=>!g.name || !g.options.length || g.options.some(o=>!o.name)) ||
      fields.some(f=>all(f,'label,[role=radio],[role=checkbox],.sku-option').length>40)};
}
function readMenu(root) {
  const rows=menuRows(root);
  const end=one(root,'.list-end,.no-more,[aria-label="列表末尾"]');
  const complete=!!end && !busy(root) && rows.length<=600 &&
    (rows.length>0 || !!one(root,'.empty,[aria-label="暂无商品"]'));
  const items=rows.slice(0,600).map(readDish);
  if (rows.length>600) {
    // A repeated key beyond the detail budget may describe a different SKU.
    const tail=new Set(rows.slice(600).map(row=>identity(row,'data-sku-id')));
    for (const item of items) if (tail.has(item.key)) item.incomplete=true;
  }
  return {present:!!root, complete, more:!end, truncated:rows.length>600, items};
}
