// Shared by H5 projections and scoped controls. No text from unlabelled inputs
// or surrounding cards, no data-* payloads, no generated action identities.
const dialogs=all(document,'dialog,[role=dialog],[role=alertdialog],[aria-modal=true]');
if (all(document,'.nc-container,.verify-wrapper,[aria-label="安全验证"]').length ||
    dialogs.some(el=>/安全验证|请完成验证|请拖动滑块|访问过于频繁/.test(
      elemeSquash(renderedText(el,null,{visual:true}))))) return {challenge:true};

// aria-hidden is not a visibility test. Never drop a visible fraction,
// negation, or qualifier and treat the remaining text as a valid amount.
function consistent(el) {
  if (!el) return false;
  const editor='input,textarea,select,[contenteditable],[role=textbox i],[role=searchbox i],tiga-input';
  for(let n=el;n;n=elemeParent(n)){
    if(n.isContentEditable || n.matches(editor+',[aria-busy=true],.loading,.load-error,[inert]'))return false;
  }
  // Check before renderedText skips editors. Silently dropping the
  // fractional part of a price would make two incomplete readings agree.
  let unsafe=false;
  const value=renderedText(el,null,{visual:true,exclude:n=>{
    if(!n.isContentEditable && !n.matches(editor))return false;
    unsafe=true;
    return true;
  }});
  return !unsafe && value===text(el);
}
function amount(el) {return consistent(el)?amountText(el):'';}
function money(el) {return consistent(el)?price(el):null;}
function caption(el) {return consistent(el)?label(el):'';}

// The popup state wrapper can have zero area. Require actually visible
// content, then walk its composed parents for the open/closed state.
function addonPanel(basket) {
  const content=one(basket,'.eleme__popup-content');
  const panel=one(content,'.makeup__menu');
  if (!panel || busy(panel)) return null;
  let open=false;
  for(let n=panel;n;n=elemeParent(n)){
    if(n.matches('[aria-expanded=false],[aria-hidden=true],.collapsed,[inert]')) return null;
    if(n.matches('.eleme__popup')) {
      if(!n.matches('.eleme__popup-show')) return null;
      open=true;
    }
    if(n===basket)return open?panel:null;
  }
  return null;
}
