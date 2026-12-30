// Rendered benefits, not an entitlement or an instruction to claim one.
const panel=one(document,'.promotions,[aria-label="优惠明细"]');
const blocks=all(panel,'.promotion,.voucher,.shop-promo');
const rules=blocks.slice(0,40).map(block=>{
  const line=amountText(one(block,'.rule,.condition'));
  const threshold=/^满\s*[¥￥]?\s*([\d.]+)\s*元?\s*减\s*[¥￥]?\s*([\d.]+)\s*元?$/.exec(line);
  const source=block.matches('.voucher') ? 'voucher' : block.matches('.shop-promo') ? 'shop_label' : 'promotion';
  const scope=label(one(block,'.scope,.delivery-type'));
  const selected=elemeAttr(block,'aria-checked');
  return {source,mode:deliveryMode(scope),threshold_fen:threshold ? fen(threshold[1]) : null,
    discount_fen:threshold ? fen(threshold[2]) : null,selected:selected==='true' ? true : selected==='false' ? false : null,
    exclusion:label(one(block,'.exclusion,.conflict')),expiry:label(one(block,'.expiry,time'))};
});
return {rules,partial:blocks.length>40 || busy(panel) || !panel || !!one(panel,'.more,[aria-expanded=false]')};
