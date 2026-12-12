const { chromium } = require(process.env.PLAYWRIGHT_MODULE || 'playwright');
const fs = require('node:fs/promises');
const path = require('node:path');
const assert = require('node:assert/strict');
const output = process.env.QX_UI_OUTPUT || require('node:os').tmpdir() + '/usdt-qx-navigation';
const source = path.resolve(__dirname, '../src/www');
const config = {enabled:false,currency:'cny',coingecko_plan:'pro',min_price:0,max_price:0,max_spread_percent:1,refresh_seconds:300,max_age_seconds:600,max_time_skew_seconds:180,fallback_enabled:false,fallback_price:7,fallback_expires_at:''};
(async()=>{
 await fs.mkdir(output, {recursive:true});
 const browser = await chromium.launch({headless:true,executablePath:process.env.CHROME_PATH});
 const context = await browser.newContext({viewport:{width:1440,height:1100}});
 await context.addCookies([{name:'access_token',value:encodeURIComponent(JSON.stringify('local-mock')),url:'http://qx.local'},{name:'PARAGLIDE_LOCALE',value:'zh-CN',url:'http://qx.local'}]);
 await context.addInitScript(()=>localStorage.setItem('auth_user',JSON.stringify({username:'demo@example.test',role:'admin'})));
 const requests=[],errors=[],mutations=[],documents=[];
 const channels='/admin/api/v1/notification-channels';
 let rejectMail=false;
 let expired=false, failSave=false, releaseDelayed;
 let delayRates=false, delayedWrite, releaseWrite;
 let security={username:'demo@example.test',mfa_enabled:true,recovery_codes_remaining:8};
 const fixtures={
  '/admin/api/v1/auth/me':{username:'demo@example.test',role:'admin'},
  '/admin/api/v1/dashboard/overview':{total_asset:0,volume:0,order_count:0,success_rate:0,seven_day_volume:0,active_addresses:0,online_chains:1},
  '/admin/api/v1/dashboard/order-stats':{order_count:0,success_count:0,success_rate:0,avg_payment_seconds:0,expired_unpaid_count:0},
  '/admin/api/v1/dashboard/asset-trend':[],
  '/admin/api/v1/dashboard/revenue-trend':[],
  '/admin/api/v1/dashboard/recent-orders':[],
  '/admin/api/v1/dashboard/rpc-stats':{generated_at:'2026-11-16T12:00:00Z',summary:{total_chains:1,enabled_chains:1,active_chains:1,ok_chains:1,warning_chains:0,down_chains:0,unknown_chains:0,disabled_chains:0,success_count:5,failure_count:0,success_rate:1},chains:[{network:'binance',display_name:'BSC',enabled:true,has_data:true,status:'ok',success_count:5,failure_count:0,success_rate:1,latest_block_height:133900000,last_sync_at:'2026-11-16T12:00:00Z'}]},
  '/admin/api/v1/settings/rate/verified':{as_of:new Date().toISOString(),usable_price:7,mode:'fixed',config,cmc_key_configured:false,coingecko_key_configured:false,usable:true,fallback_available:false},
  '/admin/api/v1/notification-channels':[],
  '/admin/api/v1/config':{supported_assets:[]},
  '/admin/api/v1/auth/security':security,
  '/admin/api/v1/settings':[],
  '/admin/api/v1/settings/rate/status':{mode:'auto',cache_ttl_seconds:300,bases:[]}
 };
 await context.route('**/*',async route=>{
  const u=new URL(route.request().url());
  if(u.host!=='qx.local')return route.abort();
  if(route.request().isNavigationRequest())documents.push(u.pathname);
  if(u.pathname.startsWith('/pay/') || u.pathname==='/payments/gmpay/v1/config'){
   const trade_id=u.pathname.split('/').at(-1);
   const data=u.pathname.startsWith('/pay/checkout-counter-resp/') ? {
    trade_id,amount:70,actual_amount:10,token:'USDT',currency:'CNY',network:'binance',receive_address:'0x1111111111111111111111111111111111111111',status:1,is_selected:true,
    ...(trade_id==='free-order'?{rate_source_profile:'free'}:{}),server_time:Date.now(),expiration_time:Date.now()+600000
   } : u.pathname.startsWith('/pay/check-status/') ? {trade_id,status:1} : {site:{cashier_name:'Test cashier'}};
   return route.fulfill({contentType:'application/json',body:JSON.stringify({status_code:200,data})});
  }
  if(u.pathname.startsWith('/admin/api/')){
   requests.push(u.pathname);
   const method=route.request().method();
   const json=data=>route.fulfill({contentType:'application/json',body:JSON.stringify({status_code:200,message:'success',data})});
   if(expired)return route.fulfill({status:401,contentType:'application/json',body:'{}'});
   if(method!=='GET'){
    mutations.push({path:u.pathname,query:u.search,body:route.request().postDataJSON(),authorization:route.request().headers().authorization});
    if(delayedWrite===u.pathname)await new Promise(resolve=>{releaseWrite=resolve;});
    if(failSave)return route.fulfill({status:500,contentType:'application/json',body:'{}'});
    if(u.pathname===channels || u.pathname===channels+'/51'){
     const {config:mail,...body}=route.request().postDataJSON();
     const row=fixtures[channels][0]||{id:51};
     if(mail){
      const {password,...visible}=mail;
      row.config=JSON.stringify({...visible,password_configured:true});
     }
     if(body.events)body.events=JSON.stringify(body.events);
     Object.assign(row,body);fixtures[channels]=[row];
     return json(method==='POST'?row:null);
    }
    if(u.pathname===channels+'/51/test'){
     if(rejectMail)return route.fulfill({status:400,contentType:'application/json',body:'{"status_code":10048}'});
     return json(null);
    }
    if(u.pathname==='/admin/api/v1/settings')return json([{key:'system.amount_precision',ok:true}]);
    if(u.pathname==='/admin/api/v1/settings/rate/verified/refresh')return json(fixtures['/admin/api/v1/settings/rate/verified']);
    if(u.pathname==='/admin/api/v1/settings/rate/verified'){
     const payload=route.request().postDataJSON(), changed=Object.entries(payload).some(([k,v])=>config[k]!==v);
     Object.assign(config,payload);
     if(changed)Object.assign(fixtures[u.pathname],{mode:config.enabled?'auto':'fixed',usable:!config.enabled&&config.fallback_price>0,usable_price:config.enabled?0:config.fallback_price,state:{},fallback_available:false,as_of:new Date().toISOString()});
     return json(fixtures[u.pathname]);
    }
    if(u.pathname==='/admin/api/v1/auth/mfa/recovery-codes')return json({token:'rotated-mock',recovery_codes:['TEST-RECOVERY-01','TEST-RECOVERY-02']});
    if(u.pathname==='/admin/api/v1/auth/mfa/setup')return json({secret:'TEST-ENROLLMENT-SECRET',qr_png:'data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVQIHWP4z8DwHwAFgAI/ScLbtAAAAABJRU5ErkJggg==',expires_at:'2026-11-17T12:00:00Z'});
    if(u.pathname==='/admin/api/v1/auth/logout')return json({});
   }
   if(delayRates&&u.pathname==='/admin/api/v1/settings/rate/verified')await new Promise(resolve=>{releaseDelayed=resolve;});
   if(!Object.hasOwn(fixtures,u.pathname))throw Error('Unmocked API '+u.pathname);
   const envelope={status_code:200,message:'success',data:fixtures[u.pathname]};
   return route.fulfill({contentType:u.pathname.endsWith('/rpc-stats')?'text/event-stream':'application/json',body:u.pathname.endsWith('/rpc-stats')?'event: rpc_stats\ndata: '+JSON.stringify(envelope)+'\n\n':JSON.stringify(envelope)});
  }
  try{
   const p=u.pathname.includes('.')?u.pathname:'/index.html';
   const body=await fs.readFile(path.join(source,p));
   return route.fulfill({body,contentType:p.endsWith('.js')?'application/javascript':p.endsWith('.css')?'text/css':p.endsWith('.html')?'text/html':p.endsWith('.png')?'image/png':undefined});
  }catch{return route.fulfill({status:404});}
 });
 const page=await context.newPage();page.on('pageerror',e=>errors.push(e.message));
 const reports=[];
 const record=name=>reports.push(name);
 const loaded=async()=>page.locator('#splash').waitFor({state:'detached'});
 const openMenu=async name=>{const button=page.getByRole('button',{name,exact:true});if(await button.getAttribute('aria-expanded')!=='true')await button.click();};
 const rates=page.locator('[data-qx-page="qx-rate-guard"]');
 const sec=page.locator('[data-qx-page="qx-security"]');
 const goRates=async()=>{await openMenu('系统配置');await page.locator('[data-sidebar="content"] a[href="/settings/pay"]').first().click();await rates.locator('#status').waitFor();};
 const goSecurity=async()=>{await openMenu('账户安全');await page.locator('[data-qx-entry="security"] a,a[data-qx-entry="security"]').first().click();await sec.locator('#account').getByText('demo@example.test',{exact:true}).waitFor();};
 await page.goto('http://qx.local/dashboard');await loaded();
 await page.getByText('133,900,000',{exact:true}).first().waitFor();
 await page.evaluate(()=>{window.initialDocument=document;window.shell=document.querySelector('[data-slot="sidebar-wrapper"]')});
 await goRates();await page.getByText('固定汇率模式',{exact:true}).waitFor();
 await page.waitForFunction(()=>document.querySelector('[data-sidebar="content"] a[href="/settings/pay"]')?.dataset.active==='true');
 assert.equal(await page.evaluate(()=>window.initialDocument===document&&window.shell===document.querySelector('[data-slot="sidebar-wrapper"]')),true);
 await page.screenshot({path:output+'/rates-desktop.png',fullPage:true});record('Sidebar to rates preserves document and shell; correct active item');
 // Save unchanged disabled policy, then a server failure, without external writes.
 await rates.getByRole('button',{name:'保存设置',exact:true}).click();
 await rates.getByText('设置已保存。',{exact:true}).waitFor();
 assert.equal(mutations.length,1);assert.equal(mutations[0].body.enabled,false);assert.equal(mutations[0].body.fallback_price,7);assert.equal(Object.hasOwn(mutations[0].body,'refresh_seconds'),false);
 failSave=true;await rates.getByRole('button',{name:'保存设置',exact:true}).click();
 await rates.locator('#notice[data-error="true"]').waitFor();failSave=false;
 record('Rate save payload and visible server error');
 assert.equal(await rates.locator('[name=max_spread_percent]').isHidden(),true);
 assert.equal(await page.locator('a[href="/settings/verified-rates"]').count(),0);
 assert.equal(await page.locator('input[name=apiUrl]').count(),0);
 await rates.locator('[name=enabled]').check();await rates.locator('[name=source_profile]').selectOption('free');
 assert.ok(await rates.locator('[name=fallback_price]').isHidden());
 await rates.locator('[name=currency]').selectOption('usd');assert.equal(await rates.locator('[name=fallback_price]').inputValue(),'');assert.equal(await rates.locator('[name=min_price]').inputValue(),'');
 await rates.locator('[name=currency]').selectOption('cny');await rates.locator('[name=enabled]').uncheck();await rates.locator('[name=fallback_price]').fill('7');
 await rates.locator('[name=amount_precision]').fill('4');await rates.getByRole('button',{name:'保存金额精度'}).click();await rates.getByText('金额精度已保存。').waitFor();assert.deepEqual(mutations.at(-1).body.items.map(x=>x.key),['system.amount_precision']);
 record('One payment page: fixed price, no legacy form, precision saves separately');
 await goSecurity();await sec.getByText('已启用两步验证',{exact:true}).waitFor();
 await sec.locator('[name="password"]').fill('mock-password');await sec.locator('[name="code"]').fill('123456');
 await sec.locator('#rotate').click();await sec.getByText('TEST-RECOVERY-01',{exact:true}).waitFor();
 assert.equal(await page.evaluate(async()=>(await import('/assets/auth-store-uaDKRR4l.js')).t.state.accessToken),'rotated-mock');
 assert.equal(JSON.parse(decodeURIComponent((await context.cookies()).find(c=>c.name==='access_token').value)),'rotated-mock');
 await page.screenshot({path:output+'/security-desktop.png',fullPage:true});
 await sec.locator('a.secondary-link').click();await page.waitForURL('**/account/password');await page.locator('[name=old_password]').waitFor();
 await page.goBack();await sec.locator('#account').getByText('demo@example.test',{exact:true}).waitFor();
 assert.equal(await sec.locator('#recovery').isHidden(),true);assert.equal(await sec.locator('[name="password"]').inputValue(),'');
 assert.equal(await sec.getByText('TEST-RECOVERY-01').count(),0);
 record('Recovery code rotation syncs session; navigating away and back clears secrets');
 await page.goBack();await rates.locator('#status').waitFor();await page.goForward();await sec.locator('#status').waitFor();
 assert.equal(await page.evaluate(()=>window.initialDocument===document&&window.shell===document.querySelector('[data-slot="sidebar-wrapper"]')),true);
 assert.deepEqual(documents,['/dashboard']);record('History back/forward without document navigation');
 await page.reload();await loaded();await sec.getByText('已启用两步验证',{exact:true}).waitFor();record('Direct route reload');
 // Enrollment cleanup, including browser pagehide.
 security.mfa_enabled=false;
 await goRates();await goSecurity();await sec.locator('[name="password"]').fill('mock-password');await sec.locator('#setup').click();
 await sec.getByText('TEST-ENROLLMENT-SECRET',{exact:true}).waitFor();
 await page.evaluate(()=>window.dispatchEvent(new PageTransitionEvent('pagehide')));
 assert.equal(await sec.locator('#enrollment').isHidden(),true);assert.equal(await sec.locator('#secret').textContent(),'');
 await goRates();await goSecurity();assert.equal(await sec.locator('#enrollment').isHidden(),true);record('Enrollment secrets cleared on pagehide and route change');
 // Verify theme comes from the actual shell, including a manual override.
 await page.emulateMedia({reducedMotion:'reduce'});
 await page.locator('header button').filter({has:page.locator('.lucide-sun')}).click();
 await page.getByRole('menuitem',{name:/深色/}).click();await page.getByRole('menu').waitFor({state:'detached'});
 await page.waitForFunction(()=>document.querySelector('[data-qx-page]')?.dataset.qxMode==='dark');
 const colors=await sec.evaluate(el=>({text:getComputedStyle(el).color,card:getComputedStyle(el.shadowRoot.querySelector('.card')).backgroundColor,body:getComputedStyle(document.body).backgroundColor}));
 assert.equal(colors.card,colors.body);await page.screenshot({path:output+'/security-dark.png',fullPage:true});record('Theme inheritance');
 await page.locator('header button').filter({has:page.locator('.lucide-sun')}).click();await page.getByRole('menuitem',{name:/浅色/}).click();await page.getByRole('menu').waitFor({state:'detached'});
 // Slow API must not write into a different page or leave an unhandled rejection.
 delayRates=true;await goRates();await page.waitForFunction(()=>document.querySelector('[data-qx-page="qx-rate-guard"]')?.shadowRoot?.querySelector('#policy'));
 assert.equal(await rates.locator('[name=enabled]').isDisabled(),true);assert.equal(await rates.locator('[type=submit]').first().isDisabled(),true);
 await goSecurity();releaseDelayed?.();delayRates=false;
 assert.equal(await sec.locator('#secret').textContent(),'');record('In-flight request cancellation on route change');
 // Collapsed sidebar and the top account menu are portalled outside #app.
 await page.locator('[data-sidebar="trigger"]').click();
 await page.getByRole('button',{name:'系统配置',exact:true}).click();
 await page.getByRole('menu').locator('a[href="/settings/pay"]').click();
 await rates.getByText('固定汇率模式',{exact:true}).waitFor();await page.getByRole('menu').waitFor({state:'detached'});
 await page.locator('header button:has([data-slot="avatar"])').click();
 await page.getByRole('menuitem',{name:'修改密码',exact:true}).focus();await page.keyboard.press('ArrowDown');
 assert.equal(await page.getByRole('menuitem',{name:'登录安全',exact:true}).evaluate(el=>el===document.activeElement),true);await page.keyboard.press('Enter');
 await sec.locator('#account').getByText('demo@example.test',{exact:true}).waitFor();await page.getByRole('menu').waitFor({state:'detached'});
 await page.locator('[data-sidebar="trigger"]').click();record('Collapsed sidebar and keyboard-activated account menu navigate and dismiss');
 await openMenu('系统配置');await openMenu('账户安全');await page.locator('[data-sidebar="content"] [data-qx-entry="security"]').waitFor();
 assert.equal(await page.locator('[data-sidebar="content"] a[href="/settings/pay"]').count(),1);
 assert.equal(await page.locator('[data-sidebar="content"] [data-qx-entry="security"]').count(),1);record('Repeated visits do not duplicate sidebar entries');
 // Existing bookmarks enter the same authenticated layout.
 await page.goto('http://qx.local/qx-rate-guard.html');await page.waitForURL('**/settings/pay');await loaded();await rates.getByText('固定汇率模式',{exact:true}).waitFor();
 await page.goto('http://qx.local/settings/verified-rates');await page.waitForURL('**/settings/pay');await loaded();
 await page.goto('http://qx.local/qx-security.html');await page.waitForURL('**/account/security');await loaded();await sec.locator('#account').getByText('demo@example.test',{exact:true}).waitFor();record('Both legacy bookmarks');
 // Mobile native selector and sidebar drawer.
 await page.setViewportSize({width:390,height:844});await page.reload();await loaded();await sec.locator('#status').waitFor();
 const selector=page.locator('aside').getByRole('combobox');assert.match(await selector.textContent(),/登录安全/);
 await selector.click();await page.getByRole('option',{name:/修改密码/}).click();await page.waitForURL('**/account/password');
 await page.locator('aside').getByRole('combobox').click();await page.getByRole('option',{name:/登录安全/}).click();await sec.locator('#status').waitFor();
 await page.locator('[data-sidebar="trigger"]').click();await openMenu('系统配置');
 await page.locator('[data-mobile="true"] a[href="/settings/pay"]').click();await rates.getByText('固定汇率模式',{exact:true}).waitFor();
 await page.locator('[data-mobile="true"]').waitFor({state:'detached'});
 assert.equal(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth),true);
 const scroll=await rates.evaluate(el=>({height:el.clientHeight,scroll:el.scrollHeight,width:el.clientWidth,scrollWidth:el.scrollWidth}));assert.ok(scroll.scrollWidth<=scroll.width);
 await rates.getByRole('button',{name:'保存设置',exact:true}).scrollIntoViewIfNeeded();assert.equal(await rates.getByRole('button',{name:'保存设置',exact:true}).isVisible(),true);
 await rates.evaluate(el=>el.scrollTop=0);await page.screenshot({path:output+'/rates-mobile.png',fullPage:true});record('Mobile selector, drawer dismissal, no horizontal overflow and scrollable form');
 // English follows the same cookie used by upstream language selection.
 await context.addCookies([{name:'PARAGLIDE_LOCALE',value:'en-US',url:'http://qx.local'}]);await page.reload();await loaded();
 await rates.getByRole('heading',{name:'USDT pricing',exact:true}).waitFor();assert.match(await page.locator('aside').getByRole('combobox').textContent(),/Pay/i);
 await page.screenshot({path:output+'/rates-mobile-en.png',fullPage:true});record('English page and mobile menu');
 // A missing provider must not look like a zero spread or show an older price as its new quote.
 const rateStatus = fixtures['/admin/api/v1/settings/rate/verified'];
 Object.assign(config,{enabled:true,fallback_enabled:true,min_price:6,max_price:8});
 Object.assign(rateStatus, {mode:'auto',usable:false,usable_price:0,cmc_key_configured:true,coingecko_key_configured:true,fallback_available:true, state:{
  observed_primary:{price:7.12}, observed_check:{price:0}, spread_percent:0,
  primary:{price:7.10}, check:{price:7.11}, last_error:'CoinGecko: provider HTTP 429'
 }});
 await page.reload();await loaded();
 await rates.getByText('Fixed fallback available for new orders',{exact:true}).waitFor();
 assert.ok(await rates.locator('#reason').isHidden());
 await rates.locator('#quote-toggle').click();
 assert.equal(await rates.locator('#primary').textContent(),'7.12 CNY');
 assert.equal(await rates.locator('#check').textContent(),'—');
 assert.equal(await rates.locator('#spread').textContent(),'—');
 assert.match(await rates.locator('#trusted').textContent(),/Last verified: 7.1 CNY/);
 assert.match(await rates.locator('#reason').textContent(),/CoinGecko.*429/);
 record('Latest provider failure stays separate from last verified quote and fallback');
 await rates.locator('[name=source_profile]').selectOption('free');
 assert.equal(await rates.locator('[name=cmc_api_key]').isHidden(),true);
 assert.equal(await rates.locator('[name=max_time_skew_seconds]').isHidden(),true);
 await rates.locator('[name=min_price]').fill('6');await rates.locator('[name=max_price]').fill('8');
 await rates.getByRole('button',{name:'Save settings'}).click();await rates.getByText('Settings saved.',{exact:true}).waitFor();
 assert.equal(mutations.at(-1).body.source_profile,'free');
 assert.equal(Object.hasOwn(mutations.at(-1).body,'cmc_api_key'),false);
 assert.equal(await rates.locator('#trusted').textContent(),'');assert.equal(await rates.locator('#effective').textContent(),'');
 record('Switching to the free profile does not show old keyed quotes or send credentials');
 // A hidden fallback field must not clear or replace its saved price.
 await rates.locator('[name=fallback_price]').fill('7.25');
 await rates.locator('[name=fallback_enabled]').uncheck();
 assert.ok(await rates.locator('[name=fallback_price]').isHidden());
 assert.ok(await rates.locator('[name=fallback_expires_at]').isHidden());
 await rates.getByRole('button',{name:'Save settings'}).click();await rates.getByText('Settings saved.',{exact:true}).waitFor();
 assert.equal(mutations.at(-1).body.fallback_enabled,false);
 assert.equal(Object.hasOwn(mutations.at(-1).body,'fallback_price'),false);
 await rates.locator('[name=fallback_enabled]').check();
 assert.equal(await rates.locator('[name=fallback_price]').inputValue(),'7');
 assert.ok(await rates.locator('[name=fallback_expires_at]').isVisible());
 record('Fallback fields appear only when used and hidden fields preserve saved pricing');
 // Exercise the responsive editor with an actual pair of observed quotes and a saved status.
 const iso=offset=>new Date(Date.now()+offset).toISOString();
 const pair=(price,time)=>({currency:'cny',price,quoted_at:time});
 Object.assign(config,{enabled:true,source_profile:'free',fallback_enabled:true,fallback_expires_at:'',fallback_price:6.95});
 const verifiedSample={mode:'auto',usable:true,usable_price:7.01,fallback_available:false,as_of:iso(0),state:{primary:pair(7.04,iso(-3000)),check:pair(7.01,iso(-1000)),observed_primary:pair(7.04,iso(-3000)),observed_check:pair(7.01,iso(-1000)),accepted_at:iso(-500),expires_at:iso(300000),spread_percent:.428}};Object.assign(rateStatus,verifiedSample);
 await page.reload();await loaded();await rates.getByText('1 USDT = 7.01 CNY',{exact:true}).waitFor();
 await rates.locator('[name=fallback_price]').fill('6.96');await rates.getByText('Unsaved changes').waitFor();
 assert.equal(await rates.locator('#refresh').isDisabled(),true);assert.equal(await rates.locator('#effective').textContent(),'1 USDT = 7.01 CNY');
 delayedWrite='/admin/api/v1/settings/rate/verified';await rates.getByRole('button',{name:'Save settings'}).click();
 assert.ok(await rates.locator('[name=fallback_price]').isDisabled());assert.ok(await rates.locator('#refresh').isDisabled());
 assert.ok(releaseWrite);delayedWrite=null;releaseWrite();await rates.getByText('Settings saved.',{exact:true}).waitFor();
 assert.ok(await rates.locator('#draft').isHidden());
 assert.equal(await rates.locator('#effective').textContent(),'');Object.assign(rateStatus,verifiedSample);
 // A manual check may be slow; a draft entered in the meantime must survive it.
 delayedWrite='/admin/api/v1/settings/rate/verified/refresh';releaseWrite=null;await rates.locator('#refresh').click();
 await rates.locator('[name=fallback_price]').fill('6.97');assert.ok(await rates.getByRole('button',{name:'Save settings'}).isDisabled());
 assert.ok(releaseWrite);delayedWrite=null;releaseWrite();await rates.getByText('1 USDT = 7.01 CNY',{exact:true}).waitFor();
 assert.equal(await rates.locator('[name=fallback_price]').inputValue(),'6.97');
 record('Saved price is independent of drafts; delayed saves and checks cannot overwrite edits');
 const resize=async(width,height)=>{
  await page.setViewportSize({width,height});
  await page.waitForFunction(()=>document.documentElement.scrollWidth<=innerWidth,{},{timeout:3000});
  await rates.evaluate(el=>el.scrollTop=0);
 };
 const fit=async()=>assert.deepEqual(await rates.evaluate(el=>[document.documentElement.scrollWidth>innerWidth,el.scrollWidth>el.clientWidth,[...el.shadowRoot.querySelectorAll('input,select,button,summary')].filter(x=>x.getClientRects().length).some(x=>x.getBoundingClientRect().right>el.getBoundingClientRect().right+1)]),[false,false,false]);
 for(const width of [320,390,820,1024,1440]){await resize(width,width>1000?1000:844);await fit();}
 await resize(820,920);
 const docCount=documents.length;
 for(const name of [/EPay/i,/OkPay/i,/Payment Config/i]){
  await page.locator('aside').getByRole('combobox').click();await page.getByRole('option',{name}).click();
  if(name.source==='Payment Config')await rates.getByText('1 USDT = 7.01 CNY',{exact:true}).waitFor();
  else await page.getByRole('heading',{name}).waitFor();
 }
 assert.equal(documents.length,docCount);await page.screenshot({path:output+'/rates-tablet-en.png'});
 record('Tablet menu opens EPay, OkPay and USDT pricing in place');
 await resize(320,760);await rates.locator('#timing summary').focus();await page.keyboard.press('Enter');assert.ok(await rates.locator('[name=refresh_seconds]').isVisible());await fit();
 await rates.locator('[name=refresh_seconds]').fill('620');await rates.evaluate(el=>el.shadowRoot.querySelector('#timing').open=false);await rates.getByRole('button',{name:'Save settings'}).click();assert.equal(await rates.locator('#timing').getAttribute('open'),'');
 await context.addCookies([{name:'PARAGLIDE_LOCALE',value:'zh-CN',url:'http://qx.local'}]);await page.reload();await loaded();await rates.locator('#effective').getByText('1 USDT = 7.01元').waitFor();
 await resize(1440,1050);await openMenu('系统配置');assert.equal(await rates.locator('#quote-toggle').getAttribute('aria-expanded'),'false');await rates.locator('#quote-toggle').focus();await page.keyboard.press('Space');assert.ok(await rates.locator('#primary').isVisible());await rates.locator('#quote-toggle').click();await page.screenshot({path:output+'/auto-desktop-zh.png'});await resize(390,844);await page.screenshot({path:output+'/auto-mobile-zh.png'});
 await page.locator('header button').filter({has:page.locator('.lucide-sun')}).click();await page.getByRole('menuitem',{name:/深色/}).click();await page.waitForFunction(()=>document.querySelector('[data-qx-page]')?.dataset.qxMode==='dark');
 await page.getByRole('menu').waitFor({state:'detached'});await page.screenshot({path:output+'/auto-mobile-dark.png'});await fit();
 record('Auto editor fits 320–1440px, timing fields accessible by keyboard, validation opens hidden invalid input, dark mobile layout');
 // At the scheduled time the page checks the saved policy without losing a draft.
 await page.clock.install();
 rateStatus.as_of=iso(0);rateStatus.next_check_at=iso(60000);
 await page.reload();await loaded();await rates.getByText('1 USDT = 7.01元',{exact:true}).waitFor();
 assert.ok(await rates.locator('#status').isHidden());
 assert.match(await rates.locator('#countdown').textContent(),/^下次核验 \d+:\d{2}$/);
 await rates.locator('[name=fallback_price]').fill('6.99');
 Object.assign(rateStatus,{as_of:iso(0),next_check_at:iso(60000),usable_price:7.03});
 rateStatus.state.last_error='CoinXview: provider HTTP 429';
 await page.clock.fastForward(60000);
 await rates.getByText('1 USDT = 7.03元',{exact:true}).waitFor();
 assert.equal(mutations.at(-1).query,'?if_due=true');
 assert.equal(await rates.locator('[name=fallback_price]').inputValue(),'6.99');
 assert.match(await rates.locator('#status').textContent(),/^暂用上次核验价，有效至 \d{2}:\d{2}:\d{2}$/);
 assert.ok(await rates.locator('#reason').isHidden());
 await rates.locator('#quote-toggle').click();
 await rates.getByText('CoinXview：请求过于频繁（429）。',{exact:true}).waitFor();
 // An expiring quote also updates its display before a later scheduled check.
 rateStatus.state.last_error='';
 rateStatus.state.expires_at=iso(15000);
 rateStatus.usable_price=7.01;
 await page.reload();await loaded();await rates.getByText('1 USDT = 7.01元',{exact:true}).waitFor();
 await rates.locator('[name=fallback_price]').fill('6.99');
 Object.assign(rateStatus,{usable:false,usable_price:0,fallback_available:true});rateStatus.state.paused=true;rateStatus.state.last_error='provider prices disagree';
 const beforeExpiry=mutations.length;
 await page.clock.fastForward(16000);
 await rates.getByText('兜底价：1 USDT = 6.96元',{exact:true}).waitFor();
 assert.equal(await rates.locator('#status').textContent(),'新订单可用固定兜底价');
 assert.equal(await rates.locator('[name=fallback_price]').inputValue(),'6.99');
 assert.ok(await rates.locator('#reason').isHidden());
 await rates.locator('#quote-toggle').click();
 await rates.getByText('两份报价的价差超过了设定上限。').waitFor();
 assert.equal(mutations.length,beforeExpiry);
 rateStatus.fallback_available=false;await page.reload();await loaded();await rates.getByText('暂时无法创建新的 USDT 订单',{exact:true}).waitFor();assert.equal(await rates.locator('#effective').textContent(),'');assert.match(await rates.locator('#trusted').textContent(),/7.01元/);
 Object.assign(rateStatus,{mode:'auto',usable:false,state:{},next_check_at:null,error:'set a positive price range with the minimum below the maximum'});await page.reload();await loaded();await rates.getByText('请设置有效的最低价和最高价。').waitFor();assert.equal(await rates.locator('#effective').textContent(),'');
 record('Countdown automatically verifies saved policy, localizes failures and preserves a draft on refresh and expiry');
 // Only the in-memory API receives these inputs; no outbound email or SMTP connections.
 const mail=page.locator('[data-qx-page="qx-email"]');
 const input=name=>mail.locator(`[name="${name}"]`);
 const beforeEmail=documents.length;
 await resize(1440,1000);await openMenu('系统配置');
 await page.locator('[data-sidebar="content"] a[href="/settings/notifications"]').click();
 await mail.getByText('尚未配置').waitFor();
 assert.ok(await mail.locator('#test').isDisabled());
 assert.equal(await input('enabled').isChecked(),false);assert.ok(await input('pay_success').isChecked());
 await input('from').fill('sender@example.test');await input('to').fill('owner@example.test');
 await input('smtp_host').fill('smtp.example.test');await input('security').selectOption('starttls');
 assert.equal(await input('smtp_port').inputValue(),'587');
 await input('password').fill('local-fake-only');await mail.locator('#save').click();
 await mail.getByText('邮件设置已保存。').waitFor();
 assert.equal(mutations.at(-1).body.enabled,false);
 assert.deepEqual(mutations.at(-1).body.events,{pay_success:true});
 assert.equal(mutations.at(-1).body.config.username,'sender@example.test');
 assert.equal(await input('password').inputValue(),'');
 await mail.locator('#test').click();await mail.getByText(/邮件服务器已接受/).waitFor();
 assert.deepEqual(mutations.at(-1).body,{});assert.equal(mutations.at(-1).path,channels+'/51/test');
 await input('enabled').check();await input('to').fill('owner@example.test,other@example.test');
 assert.ok(await mail.locator('#test').isDisabled());
 await mail.locator('#save').click();await mail.getByText('邮件设置已保存。').waitFor();
 assert.equal(mutations.at(-1).body.enabled,true);
 assert.ok(!Object.hasOwn(mutations.at(-1).body.config,'password'));
 assert.ok(!Object.hasOwn(mutations.at(-1).body,'events'));
 rejectMail=true;await mail.locator('#test').click();await mail.getByText(/邮箱验证失败/).waitFor();rejectMail=false;
 await input('smtp_host').fill('other.example.test');assert.ok(await input('password').evaluate(el=>el.required));
 await input('smtp_host').fill('smtp.example.test');await page.screenshot({path:output+'/email-desktop-zh.png'});
 await input('password').fill('discard-on-leave');
 await mail.locator('a[href="/settings/telegram"]').click();await page.waitForURL('**/settings/telegram');
 await page.locator('aside a[href="/settings/notifications"]').click();await mail.getByText('收款邮件已开启',{exact:true}).waitFor();
 assert.equal(await input('password').inputValue(),'');
 assert.equal(documents.length,beforeEmail);
 record('Email creation, saved-only test, SMTP error, credential retention and in-place Telegram navigation');
 await page.setViewportSize({width:390,height:844});await page.reload();await loaded();
 await mail.getByText('收款邮件已开启',{exact:true}).waitFor();assert.match(await selector.textContent(),/邮件通知/);
 await selector.click();await page.getByRole('option',{name:/支付配置/}).click();await rates.locator('#status').waitFor();
 await rates.locator('#channels input').check();await rates.getByText('通知订阅已更新。').waitFor();
 assert.deepEqual(mutations.at(-1).body.events,{pay_success:true,rate_alert:true});
 await selector.click();await page.getByRole('option',{name:/邮件通知/}).click();await mail.locator('#status').getByText('收款邮件已开启').waitFor();
 await input('pay_success').uncheck();await mail.locator('#save').click();await mail.getByText('邮件设置已保存。').waitFor();
 assert.deepEqual(mutations.at(-1).body.events,{pay_success:false,rate_alert:true});
 await mail.evaluate(el=>el.scrollTop=0);await page.screenshot({path:output+'/email-mobile-zh.png'});
 await context.addCookies([{name:'PARAGLIDE_LOCALE',value:'en-US',url:'http://qx.local'}]);
 await page.reload();await loaded();await mail.getByRole('heading',{name:'Email notifications'}).waitFor();
 assert.match(await selector.textContent(),/Email notifications/);await mail.getByText('Payment emails off',{exact:true}).waitFor();
 for(const width of [320,390,820,1024,1440]){
  await page.setViewportSize({width,height:900});
  assert.ok(await mail.evaluate(el=>el.scrollWidth<=el.clientWidth&&document.documentElement.scrollWidth<=innerWidth));
 }
 await page.setViewportSize({width:390,height:844});await mail.locator('#test').scrollIntoViewIfNeeded();
 await page.screenshot({path:output+'/email-mobile-en.png'});
 record('Email settings retain other subscriptions, responsive selector and English layout');
 // Session expiry must return to sign-in, never render an anonymous settings page.
 expired=true;await page.reload();await page.waitForURL('**/sign-in?*');await page.locator('[name=username]').waitFor();record('Expired session redirects to sign-in');expired=false;
 await context.clearCookies();await page.goto('http://qx.local/account/security');await page.waitForURL('**/sign-in?*');await page.locator('[name=username]').waitFor();record('Anonymous direct route denied');
 await page.goto('http://qx.local/cashier/free-order');await loaded();
 await page.getByRole('link',{name:'Data: CoinXview'}).waitFor();
 assert.equal(await page.getByRole('link',{name:'Rates by Exchange Rate API'}).getAttribute('href'),'https://www.exchangerate-api.com/');
 await page.goto('http://qx.local/cashier/fixed-order');await loaded();
 await page.getByText('0x1111111111111111111111111111111111111111',{exact:true}).waitFor();
 assert.equal(await page.getByRole('link',{name:'Data: CoinXview'}).count(),0);
 record('Public cashier credits follow the saved order, including fixed orders without attribution');
 assert.deepEqual(errors,[]);assert.equal(context.pages().length,1);
 await fs.writeFile(output+'/verification.json',JSON.stringify({mock_api_only:true,real_payment:false,checks:reports,errors,mutations:mutations.map(({path,body})=>({path,body})),documents},null,2));
 console.log(JSON.stringify({passed:reports.length,checks:reports,errors,output},null,2));await browser.close();
})().catch(e=>{console.error(e);process.exit(1)});
