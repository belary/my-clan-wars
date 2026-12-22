'use strict'
const assert=require('node:assert/strict')
const {chromium}=require('playwright')
const [base,world,cityA,cityB,stage]=process.argv.slice(2)
assert.match(base,/^http:\/\/127\.0\.0\.1:\d+$/)
const tokenA='test-browser-member-a-only',tokenB='test-browser-member-b-only'
async function main(){
 const browser=await chromium.launch({channel:'chrome',headless:true})
 try{
 const p=await browser.newPage({viewport:{width:1280,height:850}})
 p.setDefaultTimeout(8000)
 const errors=[]
 p.on('pageerror',e=>errors.push(e.message))
 const url=city=>base+'/play/?world='+world+'&city='+city
 const enter=async(token=tokenA)=>{
 await p.fill('#token',token);await p.click('#enter');await p.locator('#connect').waitFor({state:'hidden'})
 await p.waitForFunction(()=>document.querySelector('#goldBalance').textContent!=='—')
 }
 const build=async()=>{
 await p.locator('.spot').nth(1).click();await p.click('#build')
 await p.waitForFunction(()=>document.querySelector('#goldJob').textContent.includes('施工中'))
 }
 const quotes=[]
 p.on('request',r=>{if(r.url().endsWith('/finish-quote'))quotes.push(r.url())})
 await p.goto(url(cityA));await enter()
 assert.equal(await p.textContent('#goldBalance'),'4')
 await build()
 assert.equal(quotes.length,0)
 await p.click('#finishOpen');await p.locator('#finishDialog').waitFor();await p.locator('#finishDialog').waitFor()
 assert.match(await p.textContent('#finishSite'),/资源田 2.*农场/)
 assert.equal(await p.textContent('#finishBalances'),'4 → 2')
 await p.click('#finishCancel')
 await p.click('#villageTab')
 await p.click('#finishOpen');await p.locator('#finishDialog').waitFor();await p.locator('#finishDialog').waitFor()
 assert.equal(quotes.length,2)
 assert.match(await p.textContent('#finishSite'),/资源田 2.*农场/)
 await p.click('#finishCancel')
 if(stage==='e2'){
 const payments=[]
 p.on('request',r=>{if(r.url().endsWith('/finish-now'))payments.push(r.postDataJSON())})
 assert.equal(payments.length,0)
 await p.click('#finishOpen');await p.locator('#finishDialog').waitFor()
 assert.equal(await p.textContent('#finishLevels'),'0 → 1')
 assert.ok((await p.textContent('#finishTown')).length>0)
 assert.equal(await p.textContent('#finishPrice'),'2 枚金币')
 assert.equal(await p.locator('#finishConfirm').isEnabled(),true)
 let change=true
 await p.route('**/finish-quote',async route=>{
 const res=await route.fetch(),j=await res.json()
 if(change){j.data.balance='3';j.data.balance_after='1';change=false}
 await route.fulfill({response:res,json:j})
 })
 await p.click('#finishConfirm')
 await p.waitForFunction(()=>document.querySelector('#finishReason').textContent.includes('重新确认'))
 assert.equal(payments.length,0)
 await p.unroute('**/finish-quote')
 await p.click('#finishConfirm')
 await p.locator('#finishDialog').waitFor({state:'hidden'})
 await p.waitForFunction(()=>document.querySelector('#goldBalance').textContent==='2')
 assert.equal(payments.length,1)
 await p.click('#fieldsTab')
 await p.waitForFunction(()=>document.querySelector('#goldJob').textContent==='暂无施工')
 assert.equal(await p.textContent('#goldBalance'),'2')
 await p.locator('.spot').nth(0).click();await p.click('#build')
 await p.waitForFunction(()=>document.querySelector('#goldJob').textContent.includes('施工中'))
 await p.route('**/finish-quote',async route=>{
 const res=await route.fetch(),j=await res.json()
 j.data.balance='1';j.data.balance_after=null;j.data.available=false;j.data.reason='insufficient_gold'
 await route.fulfill({response:res,json:j})
 })
 await p.click('#finishOpen');await p.locator('#finishDialog').waitFor()
 assert.match(await p.textContent('#finishReason'),/还差 1 枚金币/)
 assert.equal(await p.locator('#finishConfirm').isEnabled(),false)
 await p.click('#finishCancel');await p.unroute('**/finish-quote')
 await p.route('**/finish-quote',async route=>{
 const res=await route.fetch(),j=await res.json();j.data.remaining_seconds=1
 await route.fulfill({response:res,json:j})
 })
 await p.click('#finishOpen');await p.locator('#finishDialog').waitFor()
 await p.waitForFunction(()=>document.querySelector('#finishReason').textContent.includes('停止付款'))
 assert.equal(await p.locator('#finishConfirm').isEnabled(),false)
 assert.equal(payments.length,1)
 await p.click('#finishCancel');await p.unroute('**/finish-quote')
 }
 if(stage==='e3'){
 const payments=[],checks=[]
 p.on('request',r=>{
 if(r.url().endsWith('/finish-now'))payments.push({url:r.url(),body:r.postDataJSON()})
 if(r.url().endsWith('/finish-result'))checks.push(r.url())
 })
 const pending=async()=>p.evaluate(()=>Object.keys(sessionStorage).filter(k=>k.startsWith('mist.finish.v1:')).map(k=>JSON.parse(sessionStorage.getItem(k))))
 await p.click('#finishOpen');await p.locator('#finishDialog').waitFor()
 await p.evaluate(()=>{window.originalSet=Storage.prototype.setItem;Storage.prototype.setItem=()=>{throw new Error('blocked')}})
 await p.click('#finishConfirm')
 await p.waitForFunction(()=>document.querySelector('#goldMessage').textContent.includes('尚未付款'))
 assert.equal(payments.length,0)
 await p.evaluate(()=>Storage.prototype.setItem=window.originalSet)
 let lose=true,blockCheck=true
 await p.route('**/finish-now',async route=>{
 if(lose){lose=false;await route.fetch();return route.abort('failed')}
 return route.continue()
 })
 await p.route('**/finish-result',async route=>{
 if(blockCheck)return route.fulfill({status:503,json:{error_code:'database_timeout',retryable:true}})
 return route.continue()
 })
 await p.evaluate(()=>{document.querySelector('#finishConfirm').click();document.querySelector('#finishConfirm').click()})
 await p.waitForFunction(()=>document.querySelector('#goldMessage').textContent.includes('暂时无法核对'))
 assert.equal(payments.length,1)
 assert.equal((await pending()).length,1)
 const original=payments[0]
 await p.reload();await p.locator('#connect').waitFor()
 assert.equal(payments.length,1)
 const saved=await p.evaluate(()=>JSON.stringify([sessionStorage,localStorage]))
 assert.ok(!saved.includes(tokenA)&&!saved.includes(tokenB))
 await p.goto(url(cityB));await enter(tokenB)
 assert.equal(payments.length,1)
 assert.equal(checks.filter(x=>x.includes('/cities/'+cityB+'/')).length,0)
 assert.equal((await pending()).length,1)
 blockCheck=false
 await p.goto(url(cityA));await enter(tokenA)
 await p.waitForFunction(()=>document.querySelector('#goldMessage').textContent.includes('立即完工成功'))
 assert.equal(payments.length,1)
 assert.deepEqual(await pending(),[])
 assert.equal(await p.textContent('#goldBalance'),'2')
 // A request that never reached MySQL may only be resent by explicit action.
 await p.click('#fieldsTab');await p.locator('.spot').nth(0).click();await p.click('#build')
 await p.waitForFunction(()=>document.querySelector('#goldJob').textContent.includes('施工中'))
 await p.unroute('**/finish-now')
 let rejectOnce=true
 await p.route('**/finish-now',route=>{
 if(rejectOnce){rejectOnce=false;return route.abort('failed')}
 return route.continue()
 })
 await p.click('#finishOpen');await p.locator('#finishDialog').waitFor();await p.click('#finishConfirm')
 await p.locator('#finishRetry').waitFor()
 assert.equal(payments.length,2)
 const uncommitted=payments[1]
 assert.deepEqual((await pending())[0].body,uncommitted.body)
 await p.click('#finishRetry')
 await p.waitForFunction(()=>document.querySelector('#goldBalance').textContent==='0')
 assert.equal(payments.length,3)
 assert.deepEqual(payments[2],uncommitted)
 assert.notEqual(original.body.request_id,uncommitted.body.request_id)
 assert.deepEqual(await pending(),[])
 }
 if(stage==='e4'){
 const payments=[]
 p.on('request',r=>{if(r.url().endsWith('/finish-now'))payments.push(r.postDataJSON())})
 const control=async data=>{
 const r=await p.request.post(base+'/__gold_test',{headers:{Authorization:'Bearer test-browser-control-only'},data})
 assert.equal(r.status(),204)
 }
 const snapshot=async()=>p.evaluate(()=>({city:online.city,balance:gold.balance}))
 const compare=async()=>{
 const actual=await snapshot()
 const res=await p.request.get(base+'/api/v1/worlds/'+world+'/cities/'+cityA,{headers:{Authorization:'Bearer '+tokenA}})
 const expected=(await res.json()).data
 assert.deepEqual(actual.city.buildings,expected.buildings)
 assert.deepEqual(actual.city.economy,expected.economy)
 assert.deepEqual(actual.city.active_order,expected.active_order)
 assert.equal(actual.city.read_rev,expected.read_rev)
 }
 const open=async()=>{await p.click('#finishOpen');await p.locator('#finishDialog').waitFor()}
 const next=async i=>{
 await p.click('#fieldsTab');await p.locator('.spot').nth(i).click();await p.click('#build')
 await p.waitForFunction(()=>document.querySelector('#goldJob').textContent.includes('施工中'))
 }
 await open()
 if(process.env.SLG_GOLD_SCREENSHOT_DIR){
 const path=require('node:path')
 await p.screenshot({path:path.join(process.env.SLG_GOLD_SCREENSHOT_DIR,'gold-desktop.png'),fullPage:true})
 await p.setViewportSize({width:390,height:844})
 assert.ok(await p.locator('#goldBar strong').evaluate(el=>parseFloat(getComputedStyle(el).fontSize)>=14))
 const box=await p.locator('#finishDialog').boundingBox()
 assert.ok(box.x>=0&&box.x+box.width<=390)
 await p.screenshot({path:path.join(process.env.SLG_GOLD_SCREENSHOT_DIR,'gold-mobile.png'),fullPage:true})
 await p.setViewportSize({width:1280,height:850})
 }
 await p.route('**/finish-now',route=>route.fulfill({status:409,json:{error_code:'balance_changed',retryable:false}}))
 await p.click('#finishConfirm')
 await p.waitForFunction(()=>document.querySelector('#goldMessage').textContent.includes('余额已变化'))
 assert.equal((await snapshot()).balance,'4')
 await p.unroute('**/finish-now')
 // A second terminal pays the exact order while the dialog is open.
 await open()
 const q=await p.evaluate(()=>gold.quote)
 const paid=await p.request.post(base+'/api/v1/worlds/'+world+'/cities/'+cityA+'/orders/'+q.order_id+'/finish-now',{
 headers:{Authorization:'Bearer '+tokenA},data:{request_id:'other-terminal',quote_version:q.quote_version,expected_price:q.price,expected_balance:q.balance}
 })
 assert.equal(paid.status(),200)
 await p.click('#finishConfirm')
 await p.waitForFunction(()=>document.querySelector('#goldMessage').textContent.includes('其他终端已付款'))
 assert.equal(payments.length,1) // only the intentionally rejected request
 assert.equal((await snapshot()).balance,'2');await compare()
 // A natural completion while the confirmation is open costs zero.
 await next(0);await open()
 await control({Advance:3600,Tick:true})
 await p.click('#finishConfirm')
 await p.waitForFunction(()=>document.querySelector('#goldMessage').textContent.includes('自然完工'))
 assert.equal(payments.length,1);assert.equal((await snapshot()).balance,'2');await compare()
 // Spending can close while normal construction and waiting remain usable.
 await next(4);await control({Spend:false});await open()
 assert.match(await p.textContent('#finishReason'),/暂未开放/)
 assert.equal(await p.locator('#finishConfirm').isEnabled(),false)
 await p.click('#finishCancel')
 await control({Advance:3600,Tick:true})
 await p.reload();await enter()
 await next(8) // an ordinary build still succeeds with gold spending closed
 await open();assert.equal(await p.locator('#finishConfirm').isEnabled(),false)
 await p.click('#finishCancel');await control({Spend:true})
 await p.route('**/finish-quote',async route=>{
 const res=await route.fetch(),j=await res.json();j.data.available=false;j.data.reason='unsupported_building'
 await route.fulfill({response:res,json:j})
 })
 await open();assert.match(await p.textContent('#finishReason'),/类型暂不支持/)
 assert.equal(await p.locator('#finishConfirm').isEnabled(),false)
 await p.click('#finishCancel');await p.unroute('**/finish-quote')
 // The second member builds an empty village site and upgrades existing storage.
 const village=await browser.newPage()
 village.setDefaultTimeout(8000);village.on('pageerror',e=>errors.push(e.message))
 await village.goto(url(cityB))
 await village.fill('#token',tokenB);await village.click('#enter');await village.locator('#connect').waitFor({state:'hidden'})
 await village.click('#villageTab')
 for(const target of [{index:11,levels:'0 → 1',balance:'2'},{index:5,levels:'1 → 2',balance:'0'}]){
 await village.locator('.lot').nth(target.index).click()
 await village.click('#build')
 await village.waitForFunction(()=>document.querySelector('#goldJob').textContent.includes('施工中'))
 await village.click('#finishOpen');await village.locator('#finishDialog').waitFor()
 assert.equal(await village.textContent('#finishLevels'),target.levels)
 assert.match(await village.textContent('#finishSite'),/建筑位/)
 await village.click('#finishConfirm')
 await village.waitForFunction(b=>document.querySelector('#goldBalance').textContent===b,target.balance)
 await village.waitForFunction(()=>document.querySelector('#goldJob').textContent==='暂无施工')
 }
 const vstate=await village.evaluate(()=>online.city)
 const vres=await village.request.get(base+'/api/v1/worlds/'+world+'/cities/'+cityB,{headers:{Authorization:'Bearer '+tokenB}})
 const vexpected=(await vres.json()).data
 assert.deepEqual(vstate.economy,vexpected.economy)
 assert.deepEqual(vstate.buildings,vexpected.buildings)
 await village.close()
 // An uncertain payment followed by authentication loss stops every retry.
 await p.route('**/finish-now',route=>route.fulfill({status:503,json:{error_code:'database_timeout',retryable:true}}))
 await p.route('**/finish-result',route=>route.fulfill({status:401,json:{error_code:'unauthorized'}}))
 await open();await p.click('#finishConfirm')
 await p.waitForFunction(()=>document.querySelector('#goldMessage').textContent.includes('身份已失效'))
 assert.equal(await p.locator('#finishOpen').isEnabled(),false)
 assert.equal(await p.locator('#finishCheck').isEnabled(),false)
 assert.equal(payments.length,2)
 }
 await p.click('#worldTab')
 await p.locator('#goldBar').waitFor({state:'hidden'})
 assert.deepEqual(errors,[])
 console.log(stage+' shared balance, on-demand quote, both views and no world entry passed')
 }finally{await browser.close()}
}
main().catch(e=>{console.error(e);process.exitCode=1})
