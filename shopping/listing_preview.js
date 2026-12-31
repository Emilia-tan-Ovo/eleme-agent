// A listing exposes names, labels and estimates, not an identity for
// navigation. Only the currently classified page can contribute cards.
if(!['home','search'].includes(pageKind))return null;
const home=pageKind==='home';
const sellerKind=home?'.card-takeaway-big':'.mat_shopmode-shop-item';
const heading=home?'.card-takeaway__title':'.mat_shopmode-shop-item-r-title-text';
const dishKind='.shopmode-dragfood-item';
const sellers=all(document,sellerKind);
if(!sellers.length)return directory;

// The search carousel is a sibling of the merchant. Never assume the next
// row belongs to it; require a shared wrapper with exactly one merchant.
function strip(seller) {
  if(home)return [];
  for(let p=elemeParent(seller);p;p=elemeParent(p)){
    if(!p.matches('.mat_shopmode-shop-dragfood-wrapper'))continue;
    if(one(p,sellerKind)!==seller || all(p,'.mat_shopmode-shop-dragfood-wrapper').length)return [];
    return all(p,dishKind);
  }
  return [];
}
function dishName(row) {
  return busy(row) || all(row,dishKind).length?'':elemeSquash(caption(one(row,'.shopmode-food-item-des')));
}
function featuredCard(row) {
  const name=dishName(row);
  if(!name)return null;
  const title=one(row,'.shopmode-food-item-des');
  const price=one(row,'.shopmode-food-item-price');
  const m=/^[¥￥]\s*([\d.]+)\s*(预估价)?$/.exec(amount(price));
  if(!m || !consistent(row) || cancelledAmount(row))return {name};
  // H5 can render the qualifier beside the price. Only ignore known
  // non-price badges. An unknown condition is not a general list price.
  const rest=elemeSquash(renderedText(row,null,{exclude:n=>n===title || n===price,visual:true}));
  const labels=/^(?:招牌|热销|推荐|新品|月售\d+\+?份?)*(预估价)?$/.exec(rest);
  if(!labels || (labels[1] && m[2]))return {name};
  return labels[1] || m[2]?{name,estimate_fen:fen(m[1])}:{name,listed_fen:fen(m[1])};
}
function listing(seller,name,rows) {
  // Match units, not CSS names: the home layout calls distance "time"
  // and minutes "distance". Only whole metric cells may be interpreted.
  const info=home?seller:one(seller,'.mat_shopmode-shop-item-r-des1');
  const cell=home?'.card-takeaway__store-sell,.card-takeaway__store-time,.card-takeaway__store-distance':'.text-tag-selector';
  const parts=all(info,cell).filter(el=>!el.matches('.noSubsidyFee') && !el.parentElement?.closest(cell)).map(amount);
  function read(re,parse) {
    const values=new Set(parts.map(v=>re.exec(v)).filter(Boolean).map(parse));
    return values.size===1?[...values][0]:null;
  }
  const sales=read(/^月售\s*(\d{1,6})\s*(\+?)\s*单?$/,m=>m[1]+m[2]);
  const distance=read(/^(\d{1,4}(?:\.\d{1,3})?)\s*(km|公里|m|米)$/i,
    m=>Math.round(Number(m[1])*(/^(km|公里)$/i.test(m[2])?1000:1)));
  const eta=read(/^(?:约|预计)?\s*(\d{1,3})\s*分钟(?:送达)?$/,m=>Number(m[1]));
  const point=amount(one(seller,home?'.card-takeaway__store-point-container':'.mat_shopmode-shop-item-r-des-l-rating-new'));
  const rating=/^([0-4](?:\.\d{1,2})?|5(?:\.0{1,2})?)\s*分$/.exec(point);
  const min=amount(one(info,home?'.card-takeaway__delivery-start':'.begin-send-time'));
  const minimum=/^起送\s*[¥￥]\s*([\d.]+)$/.exec(min);
  const fee=amount(one(info,home?'.card-takeaway__delivery-fee':'.piecewiseAgentFee'));
  const exact=/^配送(?:费)?\s*[¥￥]\s*([\d.]+)$/.exec(fee);
  const estimated=/^配送(?:费)?\s*约\s*[¥￥]\s*([\d.]+)$/.exec(fee);
  const tiers=new Map();
  for(const el of all(seller,'.card-takeaway__tag-holder,.card-takeaway__combine-tag')){
    const m=/^(?:满\s*)?([\d.]+)\s*减\s*([\d.]+)$/.exec(amount(el));
    if(!m || tiers.size>=8)continue;
    const threshold=fen(m[1]),discount=fen(m[2]);
    if(threshold>=discount && discount>0)tiers.set(threshold+':'+discount,{threshold_fen:threshold,discount_fen:discount});
  }
  const featured=rows.slice(0,8).map(featuredCard).filter(Boolean);
  return {name,status:closedStore(seller)?'closed':'unknown',entry:'unknown',
    monthly_sales:sales,eta_minutes:eta,distance_m:distance,rating:rating?.[1],
    minimum_fen:minimum?fen(minimum[1]):null,
    delivery_fen:fee==='免配送费'?0:exact?fen(exact[1]):null,
    delivery_estimate_fen:estimated?fen(estimated[1]):null,tiers:[...tiers.values()],
    featured,featured_partial:rows.length>featured.length};
}

// Read titles to count matches. Defer charge, badge and featured price
// extraction until the card is inside the requested window.
const items=[];
let loaded=0;
for(const seller of sellers.slice(0,300)){
  if(busy(seller) || all(seller,sellerKind).length)continue;
  const name=caption(one(seller,heading));
  if(!name || !name.includes(filter.name))continue;
  const rows=filter.dish?strip(seller):null;
  if(rows && !rows.slice(0,8).some(row=>dishName(row).includes(filter.dish)))continue;
  if(loaded++<filter.offset || items.length>=filter.size)continue;
  items.push(listing(seller,name,rows||strip(seller)));
}
return {preview:true,items,loaded,truncated:sellers.length>300};
