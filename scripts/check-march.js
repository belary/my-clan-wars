'use strict'
const assert=require('node:assert/strict')
const {chromium}=require('playwright')
const [base,world,raw]=process.argv.slice(2)
assert.match(base,/^http:\/\/127\.0\.0\.1:\d+$/)
const [a,b,c,own]=JSON.parse(raw)
const url=city=>base+'/play/?world='+world+'&city='+city.id
const endpoint=city=>base+'/api/v1/worlds/'+world+'/cities/'+city.id+'/marches'
const token=i=>'test-march-browser-member-'+i+'-only'
const headers=i=>({Authorization:'Bearer '+token(i)})
const errors=[]
async function main(){
 const browser=await chromium.launch({channel:'chrome',headless:true})
 try{
 const context=await browser.newContext({viewport:{width:1280,height:940}})
 context.setDefaultTimeout(5500)
 context.on('page',p=>p.on('pageerror',e=>errors.push(e.message)))
 const page=async(ctx=context)=>{
  if(ctx!==context)ctx.on('page',p=>p.on('pageerror',e=>errors.push(e.message)))
  const p=await ctx.newPage()
  p.setDefaultTimeout(5500)
  return p
 }
 const login=async(p,city,i)=>{
  await p.goto(url(city))
  await p.fill('#token',token(i))
  await p.click('#enter')
  await p.locator('#connect').waitFor({state:'hidden'})
  await p.locator('#marchOpen').waitFor()
 }
 const fill=async(p,city,n=4)=>{
  await p.fill('#marchX',String(city.x))
  await p.fill('#marchY',String(city.y))
  await p.fill('#marchQuantity',String(n))
 }
 const message=(p,text)=>p.waitForFunction(t=>document.querySelector('#marchMessage').textContent.includes(t),text)
 const preview=async(p,city,seconds)=>{
  await fill(p,city)
  await p.click('#marchPreview')
  await p.locator('#marchConfirm').waitFor()
  const terms=await p.textContent('#marchTerms')
  assert.ok(terms.includes('单程 '+seconds+' 秒'),terms)
  for(const phrase of ['留守 2 人','持续耗粮','最大负重','预计到达','预计返回'])assert.ok(terms.includes(phrase))
  assert.match(await p.textContent('#marchMessage'),/不可撤回/)
 }
 const p=await page(),posts=[]
 context.on('request',r=>{if(r.url()===endpoint(a)&&r.method()==='POST')posts.push(r.postDataJSON())})
 const dispatch=stage=>require('./check-dispatch')({p,login,a,b,c,own,endpoint,headers,stage})
 if(['due','returning'].includes(process.argv[5])){
  await login(p,a,0)
  await dispatch(process.argv[5])
  assert.deepEqual(errors,[])
  return
 }
 if(process.argv[5]){
  const history=JSON.parse(process.argv[5])
  await p.addInitScript(({key,body})=>localStorage.setItem(key,JSON.stringify(body)),history)
  await login(p,a,0)
  await message(p,'已受理行军 #'+history.id)
  await p.waitForFunction(()=>!march.busy)
  assert.equal(await p.textContent('#marchActive'),'')
  assert.equal(posts.length,0)
  assert.deepEqual(errors,[])
  await dispatch('returned')
  assert.deepEqual(errors,[])
  console.log('historical receipt after return did not restore an active march')
  return
 }
 await login(p,a,0)
 await p.click('#marchOpen')
 await fill(p,b)
 await p.click('#marchPreview')
 await message(p,'未开放')
 const selection={x:b.x,y:b.y,quantity:'4',troop_code:'obs_shield'}
 const closed=await p.request.post(endpoint(a),{headers:headers(0),data:{...selection,request_id:'closed-test',quote_version:'0'.repeat(64),target_city_id:b.id}})
 assert.equal((await closed.json()).error_code,'march_disabled')
 assert.equal((await p.request.post(base+'/__open',{headers:{Authorization:'Bearer test-march-control-only'}})).status(),204)
 console.log('closed preview and POST rejected')
 for(const [city,n,text] of [[a,4,'目标不可用'],[own,4,'目标不可用'],[{x:0,y:0},4,'目标不可用'],[{x:128,y:0},4,'坐标须'],[b,0,'人数须'],[b,7,'人数须']]){
  await fill(p,city,n)
  await p.click('#marchPreview')
  await message(p,text)
 }
 // Release the old preview only after the user changed target.
 let release
 const gate=new Promise(resolve=>release=resolve)
 let captured
 const sent=new Promise(resolve=>captured=resolve)
 await p.route('**/marches/preview?*',async route=>{
  const response=await route.fetch()
  captured()
  await gate
  await route.fulfill({response})
 },{times:1})
 await fill(p,b)
 await p.click('#marchPreview')
 await sent
 await fill(p,c)
 release()
 await p.click('#marchPreview')
 await p.locator('#marchConfirm').waitFor()
 assert.ok((await p.textContent('#marchTerms')).includes('城号 '+c.id))
 await p.fill('#marchQuantity','3')
 assert.equal(await p.isVisible('#marchConfirm'),false)
 await p.click('#marchCancel')
 await p.click('#worldTab')
 await p.fill('#jumpX',String(b.x));await p.fill('#jumpY',String(b.y))
 await p.click('#chartTools button[type=submit]')
 await p.click('#marchMap')
 assert.equal(await p.inputValue('#marchX'),String(b.x))
 assert.equal(await p.inputValue('#marchY'),String(b.y))
 await preview(p,b,3000)
 await p.click('#marchCancel')
 assert.equal(posts.length,0)
 console.log('map, same faction, own cities, invalid input, cancel OK')
 const third=await page(await browser.newContext())
 await login(third,c,2)
 await third.click('#marchOpen');await fill(third,a);await third.click('#marchPreview')
 await message(third,'集结点')
 await third.close()
 const blocked=await page(await browser.newContext())
 await login(blocked,a,0)
 await blocked.click('#marchOpen')
 await preview(blocked,b,3000)
 await blocked.evaluate(()=>{Storage.prototype.setItem=()=>{throw Error('quota')}})
 await blocked.click('#marchConfirm')
 await message(blocked,'无法安全')
 assert.equal(await blocked.isDisabled('#marchPreview'),true)
 await blocked.close()
 const stale=async route=>{
  const response=await route.fetch()
  const json=await response.json()
  json.data.quote_version='0'.repeat(64)
  await route.fulfill({response,json})
 }
 await p.route('**/marches/preview?*',stale,{times:1})
 await p.click('#marchMap');await preview(p,b,3000)
 await p.click('#marchConfirm');await message(p,'重新预览')
 assert.equal(await p.isVisible('#marchConfirm'),false)
 assert.equal(await p.evaluate(()=>localStorage.getItem(march.key)),null)
 assert.equal(posts.length,1)
 const unchanged=await p.request.get(base+'/__unchanged',{headers:{Authorization:'Bearer test-march-control-only'}})
 assert.equal(unchanged.status(),204)
 const other=await page()
 await login(other,a,0);await other.click('#marchOpen')
 await preview(other,b,3000);await preview(p,b,3000)
 let lost
 await context.route(endpoint(a),async route=>{
  const response=await route.fetch()
  assert.equal(response.status(),200)
  lost=(await response.json()).data
  await route.abort('failed')
 })
 await context.route('**/marches/result?*',route=>route.abort('failed'))
 await Promise.all([p,other].map(tab=>tab.evaluate(()=>{
  const button=document.querySelector('#marchConfirm')
  button.click();button.click()
 })))
 await p.waitForFunction(()=>localStorage.getItem(march.key)&&!march.busy)
 await other.waitForFunction(()=>localStorage.getItem(march.key)&&!march.busy)
 assert.equal(posts.length,2)
 const body=posts[1]
 assert.notEqual(body.request_id,posts[0].request_id)
 assert.deepEqual(await p.evaluate(()=>JSON.parse(localStorage.getItem(march.key))),body)
 assert.deepEqual(Object.keys(body).sort(),['quantity','quote_version','request_id','target_city_id','troop_code','x','y'])
 assert.equal(body.target_city_id,b.id);assert.equal(body.quantity,'4')
 await other.close()
 await context.unrouteAll({behavior:'wait'})
 await p.reload()
 await p.fill('#token',token(0));await p.click('#enter')
 await message(p,'已受理行军 #'+lost.march_id)
 await p.waitForFunction(()=>!march.busy)
 assert.equal(posts.length,2)
 // Recreate a pending entry left by a previous session for account switching.
 await p.evaluate(b=>localStorage.setItem(march.key,JSON.stringify(b)),body)
 await login(p,c,2)
 assert.equal(await p.evaluate(()=>march.pending),null)
 assert.equal(await p.textContent('#marchNotice'),'')
 await login(p,a,0)
 await message(p,'已受理行军 #'+lost.march_id)
 await p.waitForFunction(()=>!march.busy&&online.city.active_march?.quantity==='4')
 assert.equal(posts.length,2)
 const receipt=endpoint(a)+'/result?request_id='+body.request_id
 assert.deepEqual((await (await p.request.get(receipt,{headers:headers(0)})).json()).data,lost)
 for(const path of [receipt,endpoint(a)+'/preview?'+new URLSearchParams(selection)]){
  const r=await p.request.get(path,{headers:headers(2)})
  assert.ok([403,404].includes(r.status()),r.status())
 }
 const wrongWorld=await p.request.get(receipt.replace('/worlds/'+world+'/', '/worlds/1/'),{headers:headers(0)})
 assert.ok([403,404,409].includes(wrongWorld.status()),wrongWorld.status())
 const forbidden=await p.request.post(endpoint(a),{headers:headers(2),data:body})
 assert.ok([403,404].includes(forbidden.status()),forbidden.status())
 const conflict=await p.request.post(endpoint(a),{headers:headers(0),data:{...body,quantity:'3'}})
 assert.equal((await conflict.json()).error_code,'request_id_conflict')
 console.log('stale quote, double click, two tabs, dropped response, account switch, receipt and conflict OK')
 const q=await page(await browser.newContext())
 await login(q,b,1);await q.click('#marchOpen');await preview(q,a,2572)
 const retry=[]
 q.on('request',r=>{if(r.url()===endpoint(b)&&r.method()==='POST')retry.push(r.postDataJSON())})
 await q.route(endpoint(b),r=>r.abort('failed'),{times:1})
 await q.click('#marchConfirm');await q.locator('#marchRetry').waitFor()
 await login(q,b,1);await q.click('#marchOpen');await q.locator('#marchRetry').waitFor()
 assert.equal(retry.length,1)
 await q.route(endpoint(b),async r=>{
  const response=await r.fetch()
  assert.equal(response.status(),200)
  await r.fulfill({status:503,json:{error_code:'march_result_uncertain',retryable:true}})
 },{times:1})
 await q.click('#marchRetry');await message(q,'已受理')
 await q.waitForFunction(()=>!march.busy&&online.city.active_march?.quantity==='4')
 assert.equal(retry.length,2);assert.deepEqual(retry[0],retry[1])
 assert.deepEqual(errors,[])
 console.log('3000/2572 seconds, retry after missing receipt with identical body OK')
 }finally{await browser.close()}
}
main().catch(e=>{console.error(e);process.exitCode=1})
