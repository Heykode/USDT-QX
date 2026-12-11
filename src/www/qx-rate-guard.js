export function mount(root, { signal }) {
const $ = (id) => root.getElementById(id);
const form = $('policy');
const language=(document.cookie.match(/(?:^|; )PARAGLIDE_LOCALE=([^;]+)/)?.[1]||navigator.language).startsWith('zh')?'zh':'en';
const zh = Object.fromEntries([...root.querySelectorAll('[data-i18n]')].map(el => [el.dataset.i18n, el.textContent]));
const en = {
 title:'USDT pricing',saved:'Saved pricing',draft:'Unsaved changes',timing:'Refresh and expiry',precision:'Payment amount decimal places',savePrecision:'Save precision', current:'Quote details', refresh:'Check again', emptyQuotes:'No quotes recorded',
 primaryLabel:'CoinMarketCap primary quote', checkLabel:'CoinGecko comparison', spread:'Provider difference',
 profile:'Quote sources', freeProfile:'Free, no key (lower verified price)', policy:'Pricing mode', enable:'Use dual-source automatic pricing',
 currency:'Billing currency', plan:'CoinGecko API type', paid:'Pro (paid plans)', demo:'Demo (free testing)',
 bounds:'Price limits per 1 USDT', reference:'Manual reference price', min:'Minimum price', max:'Maximum price',
 limits:'Verification rules', maxSpread:'Maximum provider difference (%)', maxJump:'Maximum deviation from reference or last verified price (%)',
 interval:'Refresh interval (seconds)', maxAge:'Maximum quote age (seconds)', skew:'Maximum provider time difference (seconds)',
 fallbackTitle:'Fixed fallback price', fallbackEnable:'Use the fixed price if this order has no automatic quote',
 fallbackPrice:'Fixed price per 1 USDT', fallbackExpiry:'Fallback valid until (optional)',
 save:'Save settings', alerts:'Rate alerts'
};
const t = (cn,en) => language==='zh'?cn:en;
let latest, busy = false, savedForm, expiryTimer, expiryDeadline, actionVersion=0, lastAlertState;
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
signal.addEventListener('abort',()=>clearTimeout(expiryTimer),{once:true});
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
const amount=v=>v.toLocaleString(language==='zh'?'zh-CN':'en-US',{maximumSignificantDigits:15});
function localDate(value){
 const d=new Date(value);if(!value||!Number.isFinite(d.getTime()))return '';
 return new Date(d.getTime()-d.getTimezoneOffset()*60000).toISOString().slice(0,19);
}
function profileFields(){
 const auto = form.elements.enabled.checked;
 $('auto-fields').disabled=!auto; $('auto-fields').hidden=!auto;
 form.elements.fallback_price.required=!auto || form.elements.fallback_enabled.checked;
 const free = form.elements.source_profile.value === 'free';
 $('keyed-fields').hidden = free;
 for(const field of $('keyed-fields').querySelectorAll('input,select'))field.disabled=free;
 $('expiry-field').hidden=!form.elements.fallback_enabled.checked;
 form.elements.fallback_expires_at.disabled=!form.elements.fallback_enabled.checked;
 $('fixed-label').textContent=t('固定价','Fixed price')+' ('+form.elements.currency.value.toUpperCase()+' / USDT)';
 $('skew-field').hidden = free;
 form.elements.max_time_skew_seconds.disabled = free;
 form.elements.max_age_seconds.previousElementSibling.textContent = free
   ? t('USDT 行情有效期（秒）','USDT market quote age (seconds)') : (language === 'zh' ? zh : en).maxAge;
}

form.elements.currency.onchange=()=>{
 for(const name of ['fallback_price','reference_price','min_price','max_price','fallback_expires_at'])form.elements[name].value='';
 form.elements.fallback_enabled.checked=false;profileFields();
};
function quoteDetails(open){
 $('quote-details').hidden=!open;
 $('quote-toggle').setAttribute('aria-expanded',String(open));
}
$('quote-toggle').onclick=()=>quoteDetails($('quote-details').hidden);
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
 $('check-label').textContent = free ? (data.config.currency==='usd'?'CoinXview':'CoinXview + ExchangeRate-API') : (language==='zh'?zh:en).checkLabel;
 $('source-credit').hidden=!free;
 $('fx-credit').hidden=data.config.currency==='usd';
 const state=data.state||{};
 const active=isAutomatic(data);
 const available=active&&data.usable;
 const fallbackAvailable=active&&data.fallback_available;
 let status;
 if(data.error)status=t('定价需检查','Pricing needs review');
 else if(!active)status=data.usable?t('固定汇率模式','Fixed rate mode'):t('请设置固定价','Set a fixed price');
 else if(available)status=state.last_error?t('使用有效期内的上次报价','Using unexpired verified quote'):t('双源报价可用','Verified quote available');
 else if(fallbackAvailable)status=t('自动价异常 · 可本单回退','Automatic unavailable · fallback available');
 else if(state.paused)status=t('自动报价已暂停','Automatic pricing paused');
 else if(time(state.accepted_at)!=='—')status=t('报价已过期，待重新核验','Quote expired; verification needed');
 else status=t('暂无可用报价','No verified quote available');
 $('status').textContent=status;
 $('status').dataset.state=data.error?'stop':data.usable?'ok':fallbackAvailable?'fallback':'stop';
 $('observations').hidden=!active;
 const alertState=active && !!(data.error || state.last_error || state.paused || (!available && time(state.accepted_at)!=='—'));
 if(lastAlertState!==alertState)quoteDetails(alertState);
 lastAlertState=alertState;
 const currency=data.config.currency.toUpperCase();
 const shown=data.usable?data.usable_price:fallbackAvailable?data.config.fallback_price:0;
 $('effective').textContent=shown>0?(fallbackAvailable?t('可用兜底价：','Available fallback: '):'')+'1 USDT = '+amount(shown)+' '+currency:'';
 $('as-of').textContent=data.as_of?t('状态更新于 ','Status as of ')+time(data.as_of):'';
 const primary = state.observed_primary;
 const comparison = state.observed_check;
 const hasQuotes = primary?.price > 0 || comparison?.price > 0;
 const price = quote => quote?.price > 0
   ? amount(quote.price) + ' ' + data.config.currency.toUpperCase()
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
 $('trusted').textContent = accepted
   ? t('上次通过核验：', 'Last verified: ') + price(chosen) + t(' / USDT，有效至 ', ' / USDT, valid until ') + time(state.expires_at)
   : '';
 const reason=data.error || state.last_error || '';
 const reasons={
   'set a positive price range and a reference within that range':'请设置参考价、最低价和最高价后保存。',
   'provider prices disagree':'两份报价的价差超过了设定上限。',
   'price moved too far from last accepted quote':'报价偏离上次可信价超过了设定上限。',
   'cannot persist verified quote state':'无法保存核验结果，已暂停报价。',
   'cannot load verified quote state':'无法读取已保存的核验结果。',
   'invalid verified rate configuration':'无法读取定价配置，请重新设置并保存。',
   'legacy USDT pricing needs review':'原 USDT 定价配置无法读取。请重新设置并保存，新报价已暂停。'
 };
 $('reason').textContent=language==='zh'?(reasons[reason]||reason):reason;
 const end=active && (available?state.expires_at:fallbackAvailable?data.config.fallback_expires_at:null);
 expiryDeadline=performance.now()+(Date.parse(end)-Date.parse(data.as_of));
 scheduleExpiry();
}
// A long-open tab must not keep presenting an expired quote as usable. This
// reads saved status only; it never triggers a provider request or changes a draft.
function scheduleExpiry(){
 clearTimeout(expiryTimer);
 if(signal.aborted || !Number.isFinite(expiryDeadline))return;
 const data=latest, delay=Math.max(0,expiryDeadline-performance.now());
 expiryTimer=setTimeout(async()=>{
   if(signal.aborted || latest!==data || busy)return;
   const version=actionVersion;
   if(performance.now()>=expiryDeadline){
     $('effective').textContent='';$('status').dataset.state='';
     $('status').textContent=t('正在读取报价状态…','Checking quote status…');
   }
   try{
     const updated=await api('/settings/rate/verified');
     if(version===actionVersion && latest===data)render(updated,$('draft').hidden);
   }catch{
     if(!signal.aborted && version===actionVersion && latest===data){
       $('effective').textContent='';$('status').dataset.state='stop';
       $('status').textContent=t('状态待核验','Status needs checking');
     }
   }
 },Math.min(delay+1,2147483647));
}
form.onsubmit=async(event)=>{
 event.preventDefault();if(busy || controls.disabled || !latest)return;
 const payload=formValues();busy=true;++actionVersion;controls.disabled=true;syncActions();
 try{
 if(payload.fallback_expires_at)payload.fallback_expires_at=Date.parse(payload.fallback_expires_at)===Date.parse(localDate(latest.config.fallback_expires_at))?latest.config.fallback_expires_at:new Date(payload.fallback_expires_at).toISOString();
 if(!payload.enabled && !(payload.fallback_price>0))throw Error(t('请填写大于零的固定价。','Enter a positive fixed price.'));
 if(payload.fallback_enabled&&(!(payload.fallback_price>0)||payload.fallback_price<payload.min_price||payload.fallback_price>payload.max_price))throw Error(t('固定回退价必须在设置的价格范围内。','Fixed fallback must be within your price limits.'));
 if(payload.enabled&&payload.source_profile!=='free'&&((!payload.cmc_api_key&&!latest?.cmc_key_configured)||(!payload.coingecko_api_key&&!latest?.coingecko_key_configured)))throw Error(t('请先配置两家供应商的 API Key。','Configure both provider API keys first.'));
 if(payload.enabled&&(!(payload.min_price>0)||payload.max_price<=payload.min_price||payload.reference_price<payload.min_price||payload.reference_price>payload.max_price||payload.max_age_seconds<payload.refresh_seconds||payload.max_time_skew_seconds>payload.max_age_seconds))throw Error(t('请检查价格范围、参考价与有效时间。','Check price bounds, reference and validity periods.'));
 render(await api('/settings/rate/verified','PUT',payload));message(t('设置已保存。','Settings saved.'));
 }catch(e){message(e.message,true);}finally{controls.disabled=false;busy=false;syncActions();scheduleExpiry();}
};
$('refresh').onclick=async()=>{
 if(busy || $('refresh').disabled)return;
 busy=true;++actionVersion;syncActions();
 try{const updated=await api('/settings/rate/verified/refresh','POST',{});render(updated,$('draft').hidden);}
 catch(e){if(!signal.aborted){$('reason').textContent=e.message;}}
 finally{busy=false;syncActions();scheduleExpiry();}
};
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
