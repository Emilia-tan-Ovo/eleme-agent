// Only inspect an already visible picker with a separate, unambiguous
// calendar heading for every group. A date label alone is never clickable.
const pickers=all(document,'.delivery-slots,[aria-label="预约送达时间"]');
const picker=pickers.length===1?pickers[0]:null;
const days=all(picker,'.slot-day');
const timeButtons=all(picker,'button.time-slot,[role=button].time-slot');
function slotEvidence(){
  if(!pickers.length) return null;
  if(!picker || busy(picker) || picker.matches('[aria-expanded=false],.collapsed') ||
      !days.length || days.length>14 || !timeButtons.length || timeButtons.length>180) return {pending:true};
  const danger=/提交|下单|支付|付款|开通|购买|买卡|买券|会员|自动扣|代扣|确认|同意|续费|立即订|结账|登录|验证/;
  const risky=el=>danger.test(elemeSquash([text(el),elemeAttr(el,'title'),elemeAttr(el,'aria-label')].join('')));
  const conflict=risky(picker) || linkedAction(picker) ||
    all(picker,'button,[role=button]').some(b=>!timeButtons.includes(b)) ||
    all(picker,'a,form,label,input,select,textarea,summary,[contenteditable]').length>0;
  const groups=days.map(day=>{
    const header=one(day,'time.date');
    const clear=header && !busy(header) && !cancelledAmount(header) && !linkedAction(header) &&
      ['aria-label','title'].every(k=>!elemeAttr(header,k)||elemeSquash(elemeAttr(header,k))===elemeSquash(text(header)));
    const dayKey=clear ? identity(header,'datetime') : '';
    const displayed=elemeSquash(text(header));
    return {date:/^\d{4}-\d\d-\d\d$/.test(dayKey)?dayKey:'',
      caption:/^(今天|明天|后天|\d{4}-\d\d-\d\d)$/.test(displayed)?displayed:''};
  });
  const slots=timeButtons.map(el=>{
    const group=days.filter(day=>elemeInside(day,el));
    const index=group.length===1 ? days.indexOf(group[0]) : -1;
    const interval=one(el,'.interval'), amount=one(el,'.delivery-fee');
    const range=elemeSquash(text(interval));
    const fee=amountText(amount);
    const match=/^配送费\s*[¥￥]\s*([\d.]+)\s*元?$/.exec(fee);
    const valid=interval && !cancelledAmount(interval) && /^\d\d:\d\d[-–~至]\d\d:\d\d$/.test(range);
    const name=elemeSquash(text(el));
    const labels=[elemeAttr(el,'aria-label'),elemeAttr(el,'title')].filter(Boolean);
    const children=pricingElements(el,'*');
    const clean=!linkedAction(el) && !children.some(n=>linkedAction(n) ||
      n.matches('[aria-label],[alt],[title],[aria-hidden=true]')) &&
      labels.every(v=>[name,range,'预约送达时间','配送时间'].includes(elemeSquash(v)));
    return {index, interval:valid ? range.replace(/[-~至]/,'–') : '',
      fee:match ? fen(match[1]) : null,
      selected:el.matches('[aria-checked=true],[aria-selected=true],.selected'),
      rejected:el.matches('[aria-checked=false],[aria-selected=false]'),
      availability:conflict||risky(el)||!clean||name!==range+elemeSquash(fee)?'manual':availability(el)};
  });
  return {groups,slots,pending:conflict};
}
