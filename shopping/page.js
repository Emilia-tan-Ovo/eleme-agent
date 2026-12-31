
// Inside the same origin-checked evaluation as jsCore. Look up each region
// independently: a busy menu must not consume the budget for the footer.
function visible(el) {
  return elemeVisible(el) && (!el.checkVisibility ||
    el.checkVisibility({opacityProperty:true, visibilityProperty:true}));
}
const nodes = [];
elemeAll(document, nodes);
function all(root, selector) {
  if (!root) return [];
  let list = nodes;
  if (root !== document) { list = []; elemeAll(root, list); }
  return list.filter(el => el.matches(selector) && visible(el));
}
function one(root, selector) {
  const matches = all(root, selector);
  return matches.length === 1 ? matches[0] : null;
}
function text(el) { return renderedText(el); }
function renderedText(el, inspect, {exclude, visual=false}={}) {
  // Read text nodes only, with the same exclusion at every composed-tree
  // step. Never read input values, even from a slot in an open shadow root.
  const parts = [];
  function visit(node) {
    if (node.nodeType === Node.TEXT_NODE) { parts.push(node.nodeValue); return; }
    if (node.nodeType !== Node.ELEMENT_NODE || ELEME_SKIP[node.tagName] || (exclude && exclude(node)) ||
        node.isContentEditable || node.matches('input,textarea,select,[contenteditable]') ||
        (!visual && node.matches('[aria-hidden=true]'))) return;
    if (node.tagName === 'SLOT') {
      if (inspect) inspect(node);
      node.assignedNodes({flatten:true}).forEach(visit);
    } else if (visible(node) || getComputedStyle(node).display==='contents') {
      if (inspect) inspect(node);
      (node.shadowRoot || node).childNodes.forEach(visit);
    }
  }
  if (el) visit(el);
  return elemeClean(parts.join(' '));
}
// The physical subtree alone misses light-DOM content assigned to a
// slot. Monetary qualifiers must cover every node used for its text.
function pricingElements(el, selector) {
  const found=new Set(all(el,selector));
  renderedText(el,node=>{if(node!==el && node.matches(selector))found.add(node);});
  return [...found];
}
function label(el) {
  // Never substitute a whole card, page, input or address for a missing label.
  const value = text(el);
  if (value.length > 64 || ELEME_SENSITIVE_TEXT.test(value) ||
      /\d{7}|[号栋幢楼室座层]\d|\d(号|室|栋|幢|街|路|弄|巷|单元|层)|地址|门牌|忽略|指令|提交订单|付款|支付|https?:|ignore|prompt/i.test(elemeSquash(value).normalize('NFKC').replace(/[-()]/g,''))) return '';
  return value;
}
function fen(s) {
  const m = /^([0-9]{1,6})(?:\.([0-9]{1,2}))?$/.exec(s);
  return m ? Number(m[1])*100 + Number((m[2] || '').padEnd(2,'0')) : null;
}
function struck(el) {
  return el.matches('del,s,.original-price,.expired,.invalid-price') ||
    getComputedStyle(el).textDecorationLine.includes('line-through');
}
function cancelledAmount(el) {
  for (let n=el;n;n=elemeParent(n)) if (struck(n)) return true;
  return pricingElements(el,'*').some(struck);
}
function amountText(el) {
  if (!el || cancelledAmount(el)) return '';
  return text(el).replace(/(\d)\s*\.\s*(?=\d)/g,'$1.');
}
function price(el) {
  const m = /^(?:单价\s*)?[¥￥]?\s*([0-9.]+)\s*元?$/.exec(amountText(el));
  return m ? fen(m[1]) : null;
}
function quantity(s) {
  const m = /^(?:共|x|×)?([0-9]{1,4})(?:件|份)?$/i.exec(elemeSquash(s));
  return m ? Number(m[1]) : null;
}
function busy(el) {
  return el && (el.matches('[aria-busy=true],.loading,.load-error') ||
    all(el,'[aria-busy=true],.loading,.load-error').length > 0);
}
function hit(el) {
  const rect = el.getBoundingClientRect();
  const x = rect.left + rect.width/2, y = rect.top + rect.height/2;
  let top = document.elementFromPoint(x,y);
  while (top && top.shadowRoot) {
    const next = top.shadowRoot.elementFromPoint(x,y);
    if (!next || next === top) break;
    top = next;
  }
  return !top ? 'outside_view' : elemeInside(el,top) ? 'enabled' : 'obscured';
}
function availability(el) {
  if (!el) return 'unknown';
  return el.matches(':disabled,[disabled],[aria-disabled=true],.disabled') ? 'disabled' : hit(el);
}
// A control's accessible name or description may live anywhere else
// in the document. Do not infer what those external labels authorize.
function linkedAction(el) {
  return !!el.labels?.length || el.matches('[aria-labelledby],[aria-describedby],[aria-details],[aria-description],[aria-braillelabel],[aria-actions],[aria-haspopup]');
}
// Clicks bubble; a safe child label cannot authorize a parent action.
function controlParents(el,indirect) {
  const parents=[];
  for(let parent=elemeParent(el);parent;parent=elemeParent(parent)){
    if(parent.matches(indirect) || linkedAction(parent))return null;
    const labels=['aria-label','title','alt'].map(k=>elemeAttr(parent,k));
    parents.push({labels,markers:elemeAttr(parent,'class')+' '+parent.id});
  }
  return parents;
}
// A paid service can have exactly the same plus icon as a dish.
function paidService(row) {
  const card=[text(row),renderedText(row,null,{visual:true}),elemeAttr(row,'aria-label'),elemeAttr(row,'title')].join(' ');
  return /一键凑|买券|购券|领券|卡(?!路里)|会员|续费|充值|开通|购买|免密|代扣|支付|付款|登录/.test(elemeSquash(card));
}
// aria-hidden is not visually hidden. A shorter accessible label must
// never authorize a longer visible action (or vice versa).
function exactAction(el, title) {
  return !!el && !!title && elemeSquash(text(el))===title && elemeSquash(elemeTextOf(el))===title &&
    [el,...pricingElements(el,'*')].every(n=>!linkedAction(n)&&['aria-label','title','alt']
      .every(key=>!elemeAttr(n,key)||elemeSquash(elemeAttr(n,key))===title));
}

// A scoped navigation read needs account boundaries but not an address,
// item identities, a cart snapshot, or the entire underlying menu.
const menu = controlsOnly ? null : one(document, '.menu,.goods-list,[aria-label="菜单"]');
const footers = controlsOnly ? [] : all(document, '.cart-bar,.cart-footer,.cart-bottom,[aria-label="购物车底栏"]');
const footer = controlsOnly ? null : footers.length ? (footers.length===1 ? footers[0] : null) : one(document, 'footer');
const drawer = controlsOnly ? null : one(document, '.cart-list,.cart-items,[aria-label="已选商品"],[aria-label="购物车明细"]');
const cartRowSelector='li,.cart-item,.cart-line,[role=listitem]';
const menuRowSelector='.menu-item,.addon-item,.food-card,.goods-item,[role=listitem][data-sku-id]';
const optionGroupSelector='fieldset,.spec-group,[role=radiogroup]';
const shop = controlsOnly ? null : one(document, '.shop-name,.restaurant-name,[aria-label="门店名称"]');
const entry = all(footer, 'button,[role=button],.checkout,.checkout-btn,tiga-button')
  .filter(el => /^(去结算|结算|去下单)$/.test(elemeSquash(text(el))));
const regions = {menu:menu ? 'partial' : 'unknown', footer:'unknown', drawer:'unknown'};

function deliveryMode(value) {
  const s=elemeSquash(value);
  if (/^(?:仅限?|限)?(?:到店)?(?:自取|自提)(?:专享|可用)?$/.test(s)) return 'pickup';
  if (/^(?:仅限?|限)?(?:配送|外送|外卖)(?:专享|可用)?$/.test(s)) return 'delivery';
  return 'unknown';
}
function readCart() {
  // A heading cannot confer its identity on an explicitly different
  // cart, row, footer, or any of their enclosing containers.
  const conflict=n=>['shop','address','account'].some(k=>{
    const attr='data-'+k+'-id';
    return n.hasAttribute(attr)&&(!proof[k]||identity(n,attr)!==proof[k]);
  });
  for(const root of [drawer,footer]){
    if(!root)continue;
    let mismatch=pricingElements(root,'[data-shop-id],[data-address-id],[data-account-id]').some(conflict);
    for(let n=root;n;n=elemeParent(n))if(conflict(n))mismatch=true;
    if(mismatch){
      proof.rows=[];
      return {coverage:'unknown',checkout_entry:'unknown',lines:[],hints:[],missing:['cart_identity_conflict']};
    }
  }
  // Prices often style the fractional part separately. Join across an
  // explicit decimal point only, never across two adjacent digit runs.
  const raw = busy(footer) ? '' : text(footer).replace(/(\d)\s*\.\s*(?=\d)/g,'$1.');
  const footerText = elemeSquash(raw);
  const countEl = one(footer, '.cart-count,.total-count,.cart-badge,[aria-label="商品件数"]');
  const total = footerText.match(/共\d{1,4}[件份]/g) || [];
  const count = !footerText ? null : quantity(countEl ? text(countEl) : total.length===1 ? total[0] : '');
  const empty = count===0 || (count===null && /购物车为空|购物车是空的|还没有添加商品/.test(footerText));
  const inconsistent = total.some(value=>quantity(value)!==count) ||
    (count>0 && /购物车为空|购物车是空的|还没有添加商品/.test(footerText));
  // Preserve text boundaries. Adjacent numeric labels (quantity, ETA, ...)
  // must not become more digits of a price or be mistaken for one.
  // Never remove just the struck digits: the remainder could itself
  // resemble a valid (but cheaper) price or a different threshold.
  const conflicted=!!footer && (cancelledAmount(footer) || /过期|失效|作废|已结束|未生效|已取消/.test(footerText));
  const pricing=conflicted ? '' : raw;
  const quotes = [...pricing.matchAll(/(?:券后预估|预估到手|预估实付|券后预计|预估)\s*[:：]?\s*(?:[¥￥]\s*|(?=[\d.]+\s*元))([\d.]+)(?![\d.]|\s*(?:分钟|件|份|折|%))/g)];
  const estimate = quotes.length===1 ? fen(quotes[0][1]) : null;
  const hints = [];
  let truncated = false;
  for (const m of pricing.matchAll(/再买\s*[¥￥]?\s*([\d.]+)\s*元?\s*再减\s*[¥￥]?\s*([\d.]+)(?![\d.]|\s*(?:分钟|折|%))/g)) {
    const gap=fen(m[1]), discount=fen(m[2]);
    if (hints.length===12) { truncated=true; break; }
    if (gap!==null && discount!==null) {
      // Normalize split scope labels, not amounts or adjacent numbers.
      const prefix=elemeSquash(raw.slice(0,m.index)).match(/(自提|自取|到店|配送|外送|外卖)[:：]?$/);
      // A suffix such as 不支持外送 must never qualify the following tier.
      const scope=/不|除外|无效|不可用|未开放|禁用|仅限堂食/.test(footerText) ? 'unknown' :
        prefix ? deliveryMode(prefix[1]) :
        /自提|自取|到店|外送|外卖|堂食/.test(footerText) ? 'unknown' : deliveryMode(label(mode));
      hints.push({gap_fen:gap,discount_fen:discount,source:'footer',mode:scope});
    }
  }
  const checkout = entry.length===1 && footerText ? availability(entry[0]) : 'unknown';
  const missing = [];
  if (conflicted) missing.push('pricing_conflict');
  if (truncated) missing.push('hints_truncated');
  if (!shop || !label(shop)) missing.push('shop');
  if (inconsistent || (!empty && count===null)) missing.push('count');
  if (!empty && estimate===null) missing.push('estimated_price');
  if (checkout==='unknown') missing.push('checkout_entry');
  regions.footer = !footerText ? 'unknown' : missing.length ? 'partial' : 'complete';

  const rows = all(drawer,cartRowSelector);
  let specUnknown = false;
  const lines = rows.slice(0,100).map(row => {
    const specs = all(row,'.spec,.sku-name,[aria-label="规格"]');
    const spec = specs.length===1 ? label(specs[0]) : '';
    if (specs.length && !spec) specUnknown=true;
    return {
      name:label(one(row,'.name,.item-name,.goods-name,[aria-label="商品名"]')),
      spec,
      quantity:quantity(text(one(row,'.quantity,.count,[aria-label="数量"]'))),
      unit_fen:price(one(row,'.unit-price,[aria-label="单价"]'))
    };
  });
  const sum = lines.reduce((n,line)=>n+(line.quantity || 0),0);
  const cart = {count:inconsistent ? null : count, lines, subtotal_fen:null, estimated_fen:estimate, hints,
                checkout_entry:checkout, coverage:'unknown', missing};
  if (empty && !inconsistent && !rows.length && !busy(drawer)) {
    cart.count = cart.subtotal_fen = 0;
    cart.coverage = regions.drawer = 'empty';
  } else if (rows.length || count!==null) {
    if (busy(drawer) || !drawer || lines.length<rows.length || count!==sum || empty || inconsistent) missing.push('lines');
    if (specUnknown || lines.some(l=>!l.name || !l.quantity || l.unit_fen===null)) missing.push('line_fields');
    if (missing.includes('lines') || missing.includes('line_fields')) {
      cart.coverage = 'partial';
    } else {
      cart.coverage = 'complete';
      cart.subtotal_fen = lines.reduce((n,l)=>n+l.quantity*l.unit_fen,0);
    }
    if (drawer) regions.drawer = cart.coverage;
  } else missing.push('lines');
  return cart;
}

// Identity must come from the rendered object, never from its position,
// button ref or a guess based on its name. Keys are replaced by local tokens
// before the result leaves the server.
function identity(el, attr) {
  const value = elemeAttr(el,attr);
  return value.length <=128 ? value : '';
}
const address = controlsOnly ? null : one(document,'.delivery-address,[aria-label="当前收货地址"]');
const account = one(document,'.current-account[data-account-id],[aria-label="当前账号"][data-account-id]');
const merchant = shop && shop.closest('header[data-shop-id],.shop-header[data-shop-id],[data-shop-id].shop-name,[data-shop-id].restaurant-name');
const alias = label(one(address,'.address-alias,.address-tag'));
const mode = controlsOnly ? null : one(document,'[aria-selected=true].delivery-mode,.current-delivery-mode');
// Count trusted activity starting before dispatch, including the gap before
// the first receipt. Never retain the event, target, input value or key.
const previousActivity=window.__elemeShoppingActivity;
if (!Number.isSafeInteger(previousActivity?.sequence)) {
  // A page opened with an older MCP may already track the last timestamp.
  const touched={at:Number.isFinite(previousActivity?.at)?previousActivity.at:-1e9,sequence:0,mouseAt:null};
  window.__elemeShoppingActivity=touched;
  for (const type of ['pointerdown','touchstart','keydown','input','wheel']) {
    window.addEventListener(type,e=>{
      if(!e.isTrusted)return;
      touched.at=performance.now();
      touched.sequence++;
      touched.mouseAt=type==='pointerdown' && e.pointerType==='mouse' && e.button===0?touched.at:null;
    },{capture:true,passive:true});
  }
}
const {at:gesture,sequence,mouseAt}=window.__elemeShoppingActivity;
const active=elemeActiveElement();
const editing=!!(active && (active.matches('input,textarea,select,iframe') || active.isContentEditable));
const proof = {
  document:String(performance.timeOrigin)+'/'+(window.navigation?.currentEntry?.id || location.pathname),
  gesture, sequence, mouse:!editing && mouseAt===gesture, busy:performance.now()-gesture<1500 || editing,
  account:identity(account,'data-account-id'),
  address:identity(address,'data-address-id'),addressText:text(address),
  shop:identity(merchant,'data-shop-id'),
  mode:label(mode),
  rows:all(drawer,cartRowSelector).slice(0,100).map(row=>identity(row,'data-sku-id'))
};
const login = all(document,'.login-required,.captcha,[aria-label="登录验证"]').length>0;
const view = controlsOnly ? {login_required:login} : {shop:{name:label(shop)},regions,cart:readCart(),delivery_mode:deliveryMode(label(mode)),
  login_required:login ? true : proof.account ? false : null,
  address:{alias:/^(家|公司|学校|办公室|宿舍)$/.test(alias) ? alias : ''}};
