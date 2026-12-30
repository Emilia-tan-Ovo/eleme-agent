// Local filtering only: no submits, scrolling or per-restaurant requests.
const shopRoot=one(document,'.shop-list,.restaurant-list,[aria-label="附近商家"]');
const cardSelector='.shop-card,.restaurant-card,[role=listitem][data-shop-id]';
const shopCards=shopRoot?pricingElements(shopRoot,cardSelector):[];
function ambiguousBranch(card) {
  if (!elemeInside(shopRoot,card) || pricingElements(card,cardSelector).length) return true;
  for (let parent=elemeParent(card);parent;parent=elemeParent(parent)) {
    if (parent.matches(cardSelector+',[data-shop-id]')) return true;
  }
  const key=identity(card,'data-shop-id');
  return pricingElements(card,'[data-shop-id]').some(el=>identity(el,'data-shop-id')!==key);
}
function branchLabel(el){
  return label(one(el,'.shop-name,.restaurant-name,[aria-label="门店名称"]'));
}
function closedStore(card, exclude) {
  return !!card && (card.matches('.closed,.resting,.unavailable') ||
    /暂停营业|已打烊|休息中|暂不配送|门店已关闭/.test(elemeSquash(
      exclude?renderedText(card,null,{exclude,visual:true}):elemeTextOf(card))));
}
function closedDestination(){
  if(!merchant)return false;
  const key=identity(merchant,'data-shop-id');
  const foreign=el=>el.hasAttribute('data-shop-id')&&identity(el,'data-shop-id')!==key;
  // A recommendation may appear inside the header or beside the status.
  // Check both the ancestors of a badge and the source of its text.
  return [merchant,...all(document,'.shop-closed,.shop-status')].some(el=>{
    for(let n=el;n;n=elemeParent(n))if(foreign(n))return false;
    return el.matches('.shop-closed')||closedStore(el,foreign);
  });
}
function shopButton(card){
  if(!card||busy(card)||ambiguousBranch(card)||closedStore(card))return null;
  const buttons=all(card,'button.enter-shop,[role=button].enter-shop').filter(el=>{
    const t=elemeSquash(text(el));
    if(!/^(进店|进入门店|查看门店)$/.test(t)||!exactAction(el,t))return false;
    for(let parent=elemeParent(el);parent&&parent!==card;parent=elemeParent(parent)){
      if(parent.matches('[data-shop-id],'+cardSelector))return false;
    }
    return true;
  });
  return buttons.length===1?buttons[0]:null;
}
function readShops(){
  if(!shopRoot||busy(shopRoot))return null;
  const ids=new Set(), duplicates=new Set();
  for(const card of shopCards){
    const key=identity(card,'data-shop-id');
    if(ids.has(key))duplicates.add(key);
    ids.add(key);
  }
  const end=one(shopRoot,'.list-end,.no-more');
  const complete=!!end&&!cancelledAmount(end)&&/^(已到底|没有更多了|已显示全部)$/.test(elemeSquash(text(end)));
  const items=shopCards.slice(0,300).map(card=>{
    const key=identity(card,'data-shop-id');
    const value=selector=>{
      const el=one(card,selector);
      return el&&!cancelledAmount(el)?elemeSquash(label(el)):'';
    };
    const charge=(selector,pattern)=>{
      const match=pattern.exec(amountText(one(card,selector)));
      return match?fen(match[1]):null;
    };
    const state=value('.shop-status');
    const status=closedStore(card)?'closed':state==='营业中'?'open':'unknown';
    const booking=value('.reservation');
    const distance=/^(\d{1,4}(?:\.\d{1,3})?)(km|公里|m|米)$/i.exec(value('.delivery-distance'));
    const sales=/^月售(\d{1,6}\+?)单?$/.exec(value('.monthly-sales'));
    const score=/^([0-4](?:\.\d{1,2})?|5(?:\.0{1,2})?)分?$/.exec(value('.rating'));
    const eta=/^(?:预计)?(\d{1,3})分钟(?:送达)?$/.exec(value('.eta'));
    const dishes=all(card,'.featured-item');
    const featured=dishes.slice(0,3).map(el=>({name:label(el)})).filter(d=>d.name);
    const button=shopButton(card);
    return {key, ambiguous:duplicates.has(key)||ambiguousBranch(card),name:branchLabel(card),status,
      reservable:booking==='可预约'?true:booking==='不可预约'?false:null,
      distance_m:distance?Math.round(Number(distance[1])*(/^(km|公里)$/i.test(distance[2])?1000:1)):null,
      monthly_sales:sales?.[1]||null,rating:score?.[1]||null,eta_minutes:eta?Number(eta[1]):null,
      minimum_fen:charge('.min-order',/^[¥￥]?\s*([\d.]+)\s*元?\s*起送$/),
      delivery_fen:charge('.delivery-fee',/^配送费\s*[¥￥]\s*([\d.]+)\s*元?$/),
      packaging_fen:charge('.packaging-fee',/^(?:包装|打包)费\s*[¥￥]\s*([\d.]+)\s*元?$/),
      featured, featured_partial:dishes.length>featured.length, entry:availability(button)};
  });
  return {items,complete,truncated:shopCards.length>300};
}
