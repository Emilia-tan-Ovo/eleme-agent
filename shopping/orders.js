// Match two independent representations of an order. A suffix, a name,
// a price or a position in the list is never an identity.
const orderRoots=all(document,'.order-list,[aria-label="订单列表"],.order-detail,[aria-label="订单详情"]');
const orderList=one(document,'.order-list,[aria-label="订单列表"]')||
  (!orderRoots.length&&all(document,'.ol-card').length?document:null);
const orderDetail=one(document,'.order-detail,[aria-label="订单详情"]');
const orderSelector='.order-card,.ol-card,[role=listitem][data-order-id]';
const orderStatusSelector='.order-status,.ol-card-head-status,.order-detail-status__title';
// A list item without an ID still counts, especially an older unpaid
// order. Do not confuse its itemized products or fee rows with orders.
function orderCandidates(root){
  if(!root)return [];
  if(root===document)return all(document,orderSelector);
  const cards=pricingElements(root,orderSelector+',li,[role=listitem]').filter(el=>{
    if(el.matches(orderSelector))return true;
    for(let n=elemeParent(el);n&&n!==root;n=elemeParent(n)){
      if(n.matches(orderSelector+',.order-items,.fee-details,.bill-details,.existing-cart'))return false;
    }
    return true;
  });
  for(const status of pricingElements(root,orderStatusSelector)){
    if(!cards.some(card=>elemeInside(card,status)))cards.push(status);
  }
  return cards;
}
const orderCards=orderCandidates(orderList);
function hasPaymentControl(card){
  const controls=pricingElements(card,'button,[role=button],a,.pay-now,input[type=submit],input[type=button],input[type=image]');
  const payment=word=>/^(支付|付款|买单|结账|去收银台)$|(?:去|立即|继续|确认|重新|完成|极速|免密|快捷|马上|同意并)(?:支付|付款|买单|结账)|提交订单|提交并支付|(?:确认|立即|一键|极速)下单|(?:支付|付款)[¥￥]?\d|[¥￥]\d+(?:\.\d+)?(?:元)?(?:支付|付款)/.test(elemeSquash(word));
  return controls.some(el=>{
    if(el.matches('.pay-now'))return true;
    // Only a button-type input can supply a caption. A role or class
    // never gives us permission to inspect an editable field's value.
    const title=el.matches('input[type=submit],input[type=button],input[type=image]')?
      elemeAttr(el,'value'):renderedText(el,null,{visual:true});
    const labels=[el,...pricingElements(el,'*')].flatMap(n=>['aria-label','title','alt'].map(k=>elemeAttr(n,k)));
    return payment(title)||labels.some(payment)||payment(title+labels.join(''));
  });
}
function consistentText(el){
  return !!el&&elemeSquash(renderedText(el,null,{visual:true}))===elemeSquash(text(el));
}
function orderButton(card,selector,title){
  const el=one(card,selector);
  return el?.matches('button,[role=button]')&&exactAction(el,title)?el:null;
}
// A failed refresh can leave an identifiable but stale order visible.
// A loading skeleton, in contrast, cannot establish identity at all.
function orderLoading(root){
  const pending='[aria-busy=true],.loading';
  return root.matches(pending)||all(root,pending).length>0;
}
function orderKey(card){
  if(orderList===document)return '';
  const key=identity(card,'data-order-id');
  if(!/^[0-9]{12,32}$/.test(key)||orderLoading(card))return '';
  if(pricingElements(card,orderSelector+',[data-order-id]').length)return '';
  for(let n=elemeParent(card);n;n=elemeParent(n)){
    if(n.matches(orderSelector+',[data-order-id]'))return '';
  }
  const number=one(card,'.order-number');
  const shown=consistentText(number)&&!cancelledAmount(number)&&/^订单(?:号|编号)[:：]?(\d{12,32})$/.exec(elemeSquash(text(number)));
  return shown&&key===shown[1]?key:'';
}
function orderTime(card,selector){
  const el=one(card,selector);
  if(!el||cancelledAmount(el))return '';
  const value=elemeAttr(el,'datetime');
  return value===text(el)&&consistentText(el)?value:'';
}
function riderMeters(card){
  const el=one(card,'.rider-distance,[aria-label="骑手距离收货地址"]');
  if(!consistentText(el)||cancelledAmount(el))return null;
  const m=/^(?:骑手)?距(?:离)?(?:您|你|收货地址)[:：]?(\d{1,5}(?:\.\d{1,3})?)(米|m|km|公里)$/i.exec(elemeSquash(text(el)));
  if(!m)return null;
  const [whole,fraction='']=m[1].split('.');
  const metres=/^(?:km|公里)$/i.test(m[2])?Number(whole+fraction.padEnd(3,'0')):Math.ceil(Number(m[1]));
  return metres>0&&metres<=100000?metres:null;
}
function readOrders(){
  if(orderRoots.length>1||!orderList&&!orderDetail||orderLoading(orderList===document?document.body:orderList||orderDetail))return null;
  const cards=orderList?orderCards:[orderDetail];
  const ids=new Set(), duplicates=new Set();
  for(const card of cards){
    const id=identity(card,'data-order-id');
    if(ids.has(id))duplicates.add(id);
    ids.add(id);
  }
  const end=one(orderList,'.list-end,.no-more');
  const stale=all(document,'.refresh-error,.load-error,[data-stale=true],.stale,[role=alert],.toast')
    .some(n=>n.matches('.refresh-error,.load-error,[data-stale=true],.stale')||
      /刷新失败|网络异常|加载失败|数据已过期/.test(elemeSquash(renderedText(n,null,{visual:true}))));
  const complete=!stale&&orderList!==document&&cards.length<=200&&!!end&&!cancelledAmount(end)&&/^(已到底|没有更多了|已显示全部)$/.test(elemeSquash(text(end)));
  const rows=cards.slice(0,200).map(card=>{
    const key=orderKey(card);
    const name=one(card,'.shop-name,.ol-card-head-name,.restaurant-name,[aria-label="门店名称"]');
    const owner=name?.closest('header[data-shop-id],.shop-header[data-shop-id],.shop-name[data-shop-id]');
    const shopKey=owner&&elemeInside(card,owner)?identity(owner,'data-shop-id'):'';
    const conflict=n=>n.hasAttribute('data-shop-id')&&identity(n,'data-shop-id')!==shopKey||
      n.hasAttribute('data-account-id')&&(!proof.account||identity(n,'data-account-id')!==proof.account);
    let ambiguous=pricingElements(card,'[data-shop-id],[data-account-id]').some(conflict);
    for(let n=card;n;n=elemeParent(n))if(conflict(n))ambiguous=true;
    const el=card.matches(orderStatusSelector)?card:one(card,orderStatusSelector)||
      (/^(待支付|待付款|等待支付|等待付款|未支付)$/.test(elemeSquash(text(card)))?card:null);
    const payButton=hasPaymentControl(card);
    return {key:duplicates.has(key)||ambiguous?'':key,shopKey,payButton,name:consistentText(name)?label(name):'',
      placed:orderTime(card,'time.placed-at'),
      stale,updated:orderTime(card,'time.status-updated'),distance:riderMeters(card),
      status:consistentText(el)&&!cancelledAmount(el)?elemeSquash(text(el)).slice(0,40):'',
      entry:availability(orderButton(card,'.order-detail-btn','查看详情'))};
  });
  return {account:proof.account,rows,complete,truncated:cards.length>200,detail:!!orderDetail};
}
function readReceipt(){
  if(!orderDetail||orderList)return null;
  const slot=one(orderDetail,'.delivery-time,[aria-label="已选送达时间"]');
  const time=slot&&!cancelledAmount(slot)?elemeSquash(text(slot)):'';
  const ledger=readLedger(orderDetail,true);
  const paid=one(orderDetail,'.amount-paid,[aria-label="实付"]');
  if(!consistentText(paid))ledger.total=null;
  if(!consistentText(one(orderDetail,'.order-items,[aria-label="订单商品"]')))ledger.itemsPartial=true;
  if(!consistentText(one(orderDetail,'.fee-details,.bill-details,[aria-label="费用明细"]')))ledger.expanded=false;
  return {ledger,
    address:consistentText(address)&&elemeInside(orderDetail,address),
    mode:consistentText(mode)&&elemeInside(orderDetail,mode)?deliveryMode(label(mode)):'unknown',
    slot:consistentText(slot)?
      time.replace(/^(\d{4}-\d\d-\d\d)(\d\d:\d\d)[-–~至]/,'$1 $2–'):''};
}
