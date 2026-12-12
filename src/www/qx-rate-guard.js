export function mount(root, { signal }) {
const $ = (id) => root.getElementById(id);
const form = $('policy');
const language=(document.cookie.match(/(?:^|; )PARAGLIDE_LOCALE=([^;]+)/)?.[1]||navigator.language).startsWith('zh')?'zh':'en';
const zh = Object.fromEntries([...root.querySelectorAll('[data-i18n]')].map(el => [el.dataset.i18n, el.textContent]));
const en = {
 title:'USDT pricing',saved:'Saved pricing',draft:'Unsaved changes',timing:'Refresh and expiry',precision:'Payment amount decimal places',savePrecision:'Save precision', current:'Quote details', refresh:'Check again', emptyQuotes:'No quotes recorded',
 primaryLabel:'CoinMarketCap primary quote', checkLabel:'CoinGecko comparison', spread:'Provider difference',
 profile:'Quote sources', freeProfile:'Free, no key (lower verified price)', policy:'Pricing mode', enable:'Use dual-source automatic pricing',
 currency:'Billing currency', cny:'CNY', usd:'USD', plan:'CoinGecko API type', paid:'Pro (paid plans)', demo:'Demo (free testing)',
 cmcKey:'CoinMarketCap API key', geckoKey:'CoinGecko API key',
 bounds:'Price limits per 1 USDT', min:'Minimum price', max:'Maximum price',
 maxSpread:'Maximum provider difference (%)',
 interval:'Refresh interval (seconds)', maxAge:'Maximum quote age (seconds)', skew:'Maximum provider time difference (seconds)',
 fallbackEnable:'Use the fixed price if this order has no automatic quote', fallbackExpiry:'Fallback valid until (optional)',
 save:'Save settings', alerts:'Rate alerts'
};
const t = (cn,en) => language==='zh'?cn:en;
let latest, busy = false, savedForm, timer, checkDeadline, expiryDeadline;
const controls = $('policy-fields');
const isAutomatic = data => data?.mode === 'auto' && data.config.enabled;
function formValues(){
 const values={};
 for(const el of form.elements){
   if(!el.name || el.matches(':disabled'))continue;
   values[el.name]=el.type==='checkbox'?el.checked:el.type==='number'?Number(el.value):el.value.trim();
 }
 return values;
}
function syncActions(){
 if(signal.aborted)return;
 form.querySelector('[type=submit]').disabled=busy;
 const dirty = !!latest && !controls.disabled && JSON.stringify(formValues()) !== savedForm;
 $('draft').hidden=!dirty;
 $('refresh').disabled=busy || !isAutomatic(latest) || dirty;
}
function edit(){profileFields();syncActions();message('');}
form.addEventListener('input',edit);
form.addEventListener('change',edit);
form.addEventListener('invalid',e=>{if(e.target.closest('#timing'))$('timing').open=true;},true);
signal.addEventListener('abort',()=>clearTimeout(timer),{once:true});
document.addEventListener('visibilitychange',()=>{if(!document.hidden)scheduleCheck();},{signal});
function applyLanguage(){
 document.documentElement.lang=language==='zh'?'zh-CN':'en';
 document.title='USDT-QX · '+t('USDT 定价','USDT pricing');
 for(const el of root.querySelectorAll('[data-i18n]')) el.textContent=(language==='zh'?zh:en)[el.dataset.i18n];
}
function message(text,error=false){if(signal.aborted)return;$('notice').textContent=text;$('notice').dataset.error=String(error);}
function token(){try {const raw=document.cookie.split('; ').find(v=>v.startsWith('access_token='));return raw?JSON.parse(decodeURIComponent(raw.slice('access_token='.length))):'';}catch{return '';}}
async function api(path,method='GET',body){
 const accessToken=token();
 if(!accessToken){location.replace('/sign-in?redirect='+encodeURIComponent('/settings/pay'));throw Error(t('请先登录。','Please sign in.'));}
 const response=await fetch('/admin/api/v1'+path,{method,headers:{Authorization:'Bearer '+accessToken,'Content-Type':'application/json'},body:body===undefined?undefined:JSON.stringify(body),cache:'no-store',signal});
 signal.throwIfAborted();
 if(response.status===401){location.replace('/sign-in?redirect='+encodeURIComponent('/settings/pay'));throw Error(t('登录已过期。','Session expired.'));}
 const result=await response.json();signal.throwIfAborted();
 if(!response.ok || (result.status_code!==undefined && result.status_code!==200 && result.status_code!==0)) throw Error(t('保存或请求失败，请检查配置和登录状态。','Request failed. Check the configuration and session.'));
 return result.data;
}
const time=v=>!v || v.startsWith('0001-') || !Number.isFinite(Date.parse(v)) ? '—' : new Date(v).toLocaleString(language==='zh'?'zh-CN':'en-US');
const clockTime = new Intl.DateTimeFormat(language, {hour:'2-digit',minute:'2-digit',second:'2-digit',hourCycle:'h23'});
const amount=v=>v.toLocaleString(language==='zh'?'zh-CN':'en-US',{maximumSignificantDigits:15});
const unit=currency=>t(currency==='cny'?'元':'美元',currency.toUpperCase());
const formatPrice=(price,currency)=>amount(price)+t('',' ')+unit(currency);
function localDate(value){
 const d=new Date(value);if(!value||!Number.isFinite(d.getTime()))return '';
 return new Date(d.getTime()-d.getTimezoneOffset()*60000).toISOString().slice(0,19);
}
function profileFields(){
 const auto = form.elements.enabled.checked;
 $('auto-fields').disabled=!auto; $('auto-fields').hidden=!auto;
 const fallback = auto && form.elements.fallback_enabled.checked;
 const fixedField = $('fixed-field');
 const priceGroup = auto ? $('fallback-fields') : $('pricing-currency');
 if (fixedField.parentElement !== priceGroup) {
   if (auto) priceGroup.prepend(fixedField);
   else priceGroup.append(fixedField);
 }
 $('fallback-fields').hidden = !fallback;
 form.elements.fallback_price.disabled = auto && !fallback;
 form.elements.fallback_price.required = !auto || fallback;
 form.elements.fallback_expires_at.disabled = !fallback;
 const priceLabel = auto ? t('固定兜底价','Fixed fallback price') : t('固定价','Fixed price');
 $('fixed-label').textContent = `${priceLabel} (${unit(form.elements.currency.value)} / USDT)`;
 const free = form.elements.source_profile.value === 'free';
 $('keyed-fields').hidden = free;
 for(const field of $('keyed-fields').querySelectorAll('input,select'))field.disabled=free;
 $('skew-field').hidden = free;
 form.elements.max_time_skew_seconds.disabled = free;
 form.elements.max_age_seconds.previousElementSibling.textContent = free
   ? t('USDT 行情有效期（秒）','USDT market quote age (seconds)') : (language === 'zh' ? zh : en).maxAge;
}

form.elements.currency.onchange=()=>{
 for(const name of ['fallback_price','min_price','max_price','fallback_expires_at'])form.elements[name].value='';
 form.elements.fallback_enabled.checked=false;profileFields();
};
function quoteDetails(open){
 $('quote-details').hidden=!open;
 $('quote-toggle').setAttribute('aria-expanded',String(open));
}
$('quote-toggle').onclick=()=>quoteDetails($('quote-details').hidden);
function showStatus(text, state = '') {
 const badge = $('status');
 badge.textContent = text;
 badge.dataset.state = state;
 badge.hidden = !text;
}
function errorText(error) {
 if (!error || language !== 'zh') return error;
 const provider = error.match(/^(currency-api|CoinXview|ExchangeRate-API|CoinMarketCap|CoinGecko): /i);
 const detail = provider ? error.slice(provider[0].length) : error;
 const http = detail.match(/^provider HTTP (\d{3})$/);
 const reasons = {
   'set a positive price range with the minimum below the maximum':'请设置有效的最低价和最高价。',
   'provider prices disagree':'两份报价的价差超过了设定上限。',
   'price outside administrator limits':'报价超出设定的价格范围。',
   'cannot persist verified quote state':'无法保存核验结果，已暂停报价。',
   'cannot load verified quote state':'无法读取已保存的核验结果。',
   'invalid verified rate configuration':'无法读取定价配置，请重新设置并保存。',
   'legacy USDT pricing needs review':'请重新设置并保存 USDT 定价。',
   'fixed fallback price must be positive and within administrator limits':'固定兜底价超出设定的价格范围。',
   'both provider API keys are required':'请配置两家报价源的 API 密钥。',
   'provider request failed':'暂时无法连接。',
   'provider body read failed':'无法读取报价。',
   'provider timestamps are too far apart':'两份报价的时间差超过了设定上限。',
   'provider timestamp moved backwards':'报价时间早于上次核验。',
   'FX timestamp moved backwards':'外汇报价时间早于上次核验。',
   'quote timestamp is stale or in the future':'报价时间已过期或异常。',
   'expired market quote':'行情已过期。',
   'invalid date or daily USDT price':'日更报价已过期或数据异常。',
   'invalid or expired USD/CNY quote':'美元兑人民币的报价已过期或数据异常。',
   'invalid or expired USD/CNY component':'美元兑人民币的报价已过期或数据异常。',
   'verified rate configuration changed':'定价设置已变更，等待核验。',
   'verified rate configuration changed; response discarded':'定价设置已变更，等待核验。'
 };
 const text = http
   ? (http[1] === '429' ? '请求过于频繁（429）。' : `报价接口异常（${http[1]}）。`)
   : reasons[detail] || '报价或配置异常，请检查设置后重试。';
 return provider ? provider[1] + '：' + text : text;
}
function credit(label, name, href) {
 const link=document.createElement('a');
 link.textContent=name;
 link.href=href;
 link.target='_blank';
 link.rel='noreferrer';
 label.append(link);
}
function render(data,fill=true){
 latest=data;
 if(fill)for(const [key,value]of Object.entries(data.config)){const input=form.elements.namedItem(key);if(!input)continue;if(input.type==='checkbox')input.checked=value;else if(key==='fallback_expires_at'){input.value=localDate(value);}else input.value=value;}
 if(fill){form.elements.cmc_api_key.value='';form.elements.coingecko_api_key.value='';}
 const keyState=(saved)=>saved?t('已保存；留空保留','Saved; leave blank to keep'):t('尚未配置','Not configured');
 form.elements.cmc_api_key.placeholder=keyState(data.cmc_key_configured);
 form.elements.coingecko_api_key.placeholder=keyState(data.coingecko_key_configured);
 if(fill)form.elements.source_profile.value=data.config.source_profile||'';
 profileFields();
 if(fill){controls.disabled=false;savedForm=JSON.stringify(formValues());}
 syncActions();
 const free = data.config.source_profile === 'free';
 $('primary-label').textContent = free ? 'currency-api' : (language==='zh'?zh:en).primaryLabel;
 const checkLabel=$('check-label');
 checkLabel.textContent = free ? '' : (language==='zh'?zh:en).checkLabel;
 if(free){
   credit(checkLabel,'CoinXview','https://coinxview.com/');
   if(data.config.currency==='cny'){
     checkLabel.append(' + ');
     credit(checkLabel,'ExchangeRate-API','https://www.exchangerate-api.com/');
   }
 }
 const state=data.state||{};
 const active=isAutomatic(data);
 const available=active&&data.usable;
 const fallbackAvailable=active&&data.fallback_available;
 const firstCheckDue = active && !data.error && !state.last_error && !state.paused &&
   time(state.accepted_at) === '—' && Date.parse(data.next_check_at) <= Date.parse(data.as_of);
 $('observations').hidden=!active;
 if (active && available && !state.last_error) {
   showStatus('');
 } else if (available) {
   const expiry = Date.parse(state.expires_at);
   const text = t('暂用上次核验价','Using last verified quote');
   const validUntil = Number.isFinite(expiry) ? t('，有效至 ', ', valid until ') + clockTime.format(expiry) : '';
   showStatus(text + validUntil, 'warning');
 } else if (fallbackAvailable) {
   showStatus(t('新订单可用固定兜底价', 'Fixed fallback available for new orders'), 'warning');
 } else if (!active && data.usable) {
   showStatus(t('固定汇率模式', 'Fixed rate mode'), 'ok');
 } else if (firstCheckDue) {
   showStatus(t('正在核验新订单报价…', 'Checking the quote for new orders…'));
 } else {
   showStatus(t('暂时无法创建新的 USDT 订单', 'New USDT orders are temporarily unavailable'), 'stop');
 }
 const currency=data.config.currency;
 const shown=data.usable?data.usable_price:fallbackAvailable?data.config.fallback_price:0;
 $('effective').textContent=shown>0?(fallbackAvailable?t('兜底价：','Available fallback: '):'')+'1 USDT = '+formatPrice(shown,currency):'';
 const primary = state.observed_primary;
 const comparison = state.observed_check;
 const hasQuotes = primary?.price > 0 || comparison?.price > 0;
 const price = quote => quote?.price > 0
   ? formatPrice(quote.price,currency)
   : '—';
 $('quote-values').hidden = !hasQuotes;
 $('empty-quotes').hidden = hasQuotes;
 $('primary').textContent = price(primary);
 $('check').textContent = price(comparison);
 $('primary-time').textContent = primary?.price > 0 ? time(primary.quoted_at) : '';
 $('check-time').textContent = comparison?.price > 0 ? time(comparison.quoted_at) : '';
 $('spread').textContent = primary?.price > 0 && comparison?.price > 0 && Number.isFinite(state.spread_percent)
   ? state.spread_percent.toFixed(3) + '%' : '—';
 const accepted = state.primary?.price > 0 && (!free || state.check?.price > 0);
 const chosen = free && state.check?.price < state.primary?.price ? state.check : state.primary;
 $('trusted').textContent = !available && accepted ? t('上次核验价：','Last verified: ') + price(chosen) + ' / USDT' : '';
 const reason = errorText(data.error || state.last_error || '');
 const showConfigNote = !active || (data.error && !data.next_check_at);
 $('summary-note').textContent = showConfigNote ? (reason || (!data.usable && !active ? t('请设置固定价。','Set a fixed price.') : '')) : '';
 $('reason').textContent = showConfigNote ? '' : reason;
 const end=active && (available?state.expires_at:fallbackAvailable?data.config.fallback_expires_at:null);
 const now=performance.now(), asOf=Date.parse(data.as_of);
 expiryDeadline=now+Date.parse(end)-asOf;
 checkDeadline=active?now+Date.parse(data.next_check_at)-asOf:NaN;
 scheduleCheck();
}
// The server supplies the next due time. Expiry can occur earlier during an
// outage, so clear the old display even if another upstream request must wait.
function scheduleCheck(){
 clearTimeout(timer);
 if(signal.aborted)return;
 const now=performance.now();
 const remaining=checkDeadline-now;
 const expired=now>=expiryDeadline;
 $('countdown').hidden=!Number.isFinite(remaining);
 if(Number.isFinite(remaining)){
   const seconds=Math.max(0,Math.ceil(remaining/1000));
   const clock=Math.floor(seconds/60)+':'+String(seconds%60).padStart(2,'0');
   $('countdown').textContent=seconds
     ? t('下次核验 ','Next check ')+clock
     : t('正在核验…','Checking…');
 }
 if(expired){
   $('effective').textContent='';
   showStatus(t('正在确认新订单可用汇率…','Checking the rate for new orders…'));
 }
 if(!busy && (remaining<=0 || expired)){
   expiryDeadline=expired?NaN:expiryDeadline;
   void checkQuote(remaining<=0?'due':'status');
   return;
 }
 const untilExpiry=expiryDeadline-now;
 const tick=remaining>0?Math.min(remaining,1000):Infinity;
 const delay=Math.min(tick,untilExpiry>0?untilExpiry:Infinity);
 if(Number.isFinite(delay))timer=setTimeout(scheduleCheck,Math.max(1,delay));
}
async function checkQuote(kind){
 busy=true;
 syncActions();
 try{
   const path='/settings/rate/verified';
   const data=kind==='status'?await api(path):await api(path+'/refresh'+(kind==='due'?'?if_due=true':''),'POST',{});
   render(data,$('draft').hidden);
   if(kind==='due' && checkDeadline<=performance.now()){
     checkDeadline=performance.now()+60000;
   }
 }catch{
   if(!signal.aborted){
     $('reason').textContent=t('暂时无法核验，稍后自动重试。','Verification unavailable. Retrying shortly.');
     if (!$('effective').textContent) {
       showStatus(t('暂无法确认新订单的汇率','Unable to confirm the rate for new orders'), 'warning');
     } else if ($('status').hidden) {
       showStatus(t('暂用上次核验价','Using last verified quote'), 'warning');
     }
     if(isAutomatic(latest))checkDeadline=performance.now()+60000;
   }
 }finally{
   busy=false;syncActions();scheduleCheck();
 }
}
form.onsubmit=async(event)=>{
 event.preventDefault();if(busy || controls.disabled || !latest)return;
 const payload=formValues();busy=true;controls.disabled=true;syncActions();
 try{
 if(payload.fallback_expires_at)payload.fallback_expires_at=Date.parse(payload.fallback_expires_at)===Date.parse(localDate(latest.config.fallback_expires_at))?latest.config.fallback_expires_at:new Date(payload.fallback_expires_at).toISOString();
 if(!payload.enabled && !(payload.fallback_price>0))throw Error(t('请填写大于零的固定价。','Enter a positive fixed price.'));
 if(payload.fallback_enabled&&(!(payload.fallback_price>0)||payload.fallback_price<payload.min_price||payload.fallback_price>payload.max_price))throw Error(t('固定回退价必须在设置的价格范围内。','Fixed fallback must be within your price limits.'));
 if(payload.enabled&&payload.source_profile!=='free'&&((!payload.cmc_api_key&&!latest?.cmc_key_configured)||(!payload.coingecko_api_key&&!latest?.coingecko_key_configured)))throw Error(t('请先配置两家供应商的 API Key。','Configure both provider API keys first.'));
 if(payload.enabled&&(!(payload.min_price>0)||payload.max_price<=payload.min_price))throw Error(t('最低价须大于零，并低于最高价。','Set a positive minimum below the maximum.'));
 if(payload.enabled&&(payload.max_age_seconds<payload.refresh_seconds||payload.max_time_skew_seconds>payload.max_age_seconds))throw Error(t('请检查刷新间隔和报价有效期。','Check the refresh interval and quote age.'));
 render(await api('/settings/rate/verified','PUT',payload));message(t('设置已保存。','Settings saved.'));
 }catch(e){message(e.message,true);}finally{controls.disabled=false;busy=false;syncActions();scheduleCheck();}
};
$('refresh').onclick=()=>{if(!busy && !$('refresh').disabled)void checkQuote('manual');};
async function loadChannels(){
 try{
 const rows=await api('/notification-channels');const parent=$('channels');parent.replaceChildren();
 if(!rows?.length){parent.textContent=t('暂无通知渠道，请先在通知设置中添加。','No channels. Add one in notification settings first.');return;}
 for(const row of rows){
 const box=document.createElement('label');box.className='channel';const name=document.createElement('span');name.textContent=row.name||row.type;const input=document.createElement('input');input.type='checkbox';let events;try{events=typeof row.events==='string'?JSON.parse(row.events):row.events||{};}catch{events={};}input.checked=!!events.rate_alert;
 input.onchange=async()=>{const selected=input.checked;input.disabled=true;try{await api('/notification-channels/'+row.id,'PATCH',{events:{...events,rate_alert:selected}});events.rate_alert=selected;$('channel-notice').textContent=t('通知订阅已更新。','Alert subscription updated.');}catch(e){input.checked=!selected;if(!signal.aborted)$('channel-notice').textContent=e.message;}finally{input.disabled=false;}};
 box.append(name,input);parent.append(box);
 }
 }catch{ if(signal.aborted)return; $('channels').textContent=t('通知渠道暂时无法读取。','Notification channels could not be loaded.'); }
}
const precisionForm=$('precision-form'), precision=precisionForm.elements.amount_precision, precisionSave=precisionForm.querySelector('button');
(async()=>{try{const rows=await api('/settings?group=system');const saved=rows.find(row=>row.key==='system.amount_precision');precision.value=saved?.value??2;precision.disabled=false;precisionSave.disabled=false;}catch{if(!signal.aborted)$('precision-notice').textContent=t('无法读取金额精度。','Could not load payment precision.');}})();
precisionForm.onsubmit=async event=>{event.preventDefault();if(precisionSave.disabled)return;precision.disabled=precisionSave.disabled=true;try{const result=await api('/settings','PUT',{items:[{group:'system',key:'system.amount_precision',type:'int',value:Number(precision.value)}]});if(!result?.some(row=>row.key==='system.amount_precision'&&row.ok))throw Error(t('保存失败。','Save failed.'));$('precision-notice').textContent=t('金额精度已保存。','Precision saved.');}catch(e){if(!signal.aborted)$('precision-notice').textContent=e.message;}finally{precision.disabled=precisionSave.disabled=false;}};
applyLanguage();
(async()=>{try{render(await api('/settings/rate/verified'));await loadChannels();}catch(e){message(e.message,true);form.querySelector('[type=submit]').disabled=true;}})();

}
