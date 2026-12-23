'use strict'
const assert=require('node:assert/strict')
const {chromium}=require('playwright')
const [base,world,cityA,cityB,stage]=process.argv.slice(2)
assert.match(base,/^http:\/\/127\.0\.0\.1:\d+$/)
const tokenA='test-browser-member-a-only',tokenB='test-browser-member-b-only'
async function main(){
 const browser=await chromium.launch({channel:'chrome',headless:true})
 try{
 const p=await browser.newPage({viewport:{width:1280,height:1000}})
 p.setDefaultTimeout(9000)
 const errors=[],posts=[]
 p.on('pageerror',e=>errors.push(e.message))
 p.on('request',r=>{if(r.method()==='POST'&&r.url().endsWith('/training'))posts.push(r.postDataJSON())})
 const url=city=>base+'/play/?world='+world+'&city='+city
 const enter=async token=>{
  await p.fill('#token',token);await p.click('#enter')
  await p.locator('#connect').waitFor({state:'hidden'})
  await p.locator('#trainingBar').waitFor()
 }
 const open=async()=>{
  await p.click('#trainingOpen')
  await p.waitForFunction(()=>!!training?.quote)
 }
 const quantity=async n=>{
  await p.fill('#trainingQuantity',String(n));await p.click('#trainingPreview')
  await p.waitForFunction(n=>training?.quote?.quantity===n,n)
 }
 const confirm=async()=>{
  await p.click('#trainingOrder');await p.locator('#trainingDialog').waitFor()
 }
 const control=async(advance,tick=true)=>{
  const r=await p.request.post(base+'/__training_test',{headers:{Authorization:'Bearer test-browser-control-only'},data:{advance,tick}})
  assert.equal(r.status(),204)
 }
 const refresh=async()=>{await p.evaluate(()=>syncCity());await p.waitForFunction(()=>!online.read)}
 await p.goto(url(cityA));await enter(tokenA);await open()
 assert.equal(await p.locator('#trainingTroop option').count(),1)
 assert.equal(await p.locator('#trainingTroop').textContent(),'岩盾卫')
 assert.match(await p.textContent('#trainingUnitCost'),/50 \/ 40 \/ 60 \/ 25/)
 if(stage==='t13'){
  await p.click('#trainingMax')
  await p.waitForFunction(()=>document.querySelector('#trainingQuantity').value==='4'&&training.quote?.quantity===4)
  assert.match(await p.textContent('#trainingLimits'),/铁矿/)
  await quantity(3);await confirm()
  assert.match(await p.textContent('#trainingConfirmTerms'),/岩盾卫 × 3.*150 \/ 120 \/ 180 \/ 75/)
  await p.click('#trainingCancel');assert.equal(posts.length,0)
  await p.fill('#trainingQuantity','1.5');await p.click('#trainingPreview')
  assert.equal(await p.locator('#trainingOrder').isDisabled(),true)
  await quantity(1);await confirm()
  let change=true
  await p.route('**/training/preview?*',async route=>{
   const res=await route.fetch(),j=await res.json()
   if(change){j.data.quote_version='changed-version';change=false}
   await route.fulfill({response:res,json:j})
  })
  await p.click('#trainingConfirm')
  await p.waitForFunction(()=>document.querySelector('#trainingMessage').textContent.includes('重新确认'))
  assert.equal(posts.length,0)
  await p.unroute('**/training/preview?*')
  await p.click('#trainingPreview');await p.waitForFunction(()=>training.quote?.quote_version!=='changed-version')
  await confirm()
  let lose=true
  await p.route('**/cities/*/training',async route=>{
   if(lose){lose=false;await route.fetch();await route.abort('connectionfailed')}
   else await route.continue()
  })
  await p.locator('#trainingConfirm').evaluate(button=>{button.click();button.click()})
  await p.waitForFunction(()=>document.querySelector('#trainingMessage').textContent.includes('训练已受理'))
  assert.equal(posts.length,1)
  assert.equal(await p.locator('#trainingCheck').isVisible(),false)
  await p.unroute('**/cities/*/training')
  await control(300);await refresh()
  await open();await quantity(1);await confirm()
  await p.route('**/cities/*/training',route=>route.abort('connectionfailed'))
  await p.click('#trainingConfirm')
  await p.locator('#trainingRetry').waitFor()
  const pending=await p.evaluate(()=>training.pending)
  assert.equal(posts.length,2)
  await p.reload();await enter(tokenA)
  await p.locator('#trainingRetry').waitFor()
  assert.deepEqual(await p.evaluate(()=>training.pending),pending)
  await p.goto(url(cityB));await enter(tokenB);await open()
  assert.equal(await p.locator('#trainingTroop').textContent(),'枝矛手')
  assert.equal(await p.locator('#trainingCheck').isVisible(),false)
  assert.equal(posts.length,2)
  await p.goto(url(cityA));await enter(tokenA);await p.locator('#trainingRetry').waitFor()
  await p.unroute('**/cities/*/training')
  await p.click('#trainingRetry')
  await p.waitForFunction(()=>document.querySelector('#trainingMessage').textContent.includes('训练已受理'))
  assert.equal(posts.length,3)
  assert.deepEqual(posts[2],pending)
  assert.deepEqual(errors,[])
  console.log('T13 both factions, maximum, confirmation, quote changes, double click, lost responses, refresh and identity isolation passed')
 }else{
  await p.click('#garrisonOpen')
  assert.match(await p.textContent('#garrisonTable'),/暂无驻军/)
  await open();await quantity(3);await confirm();await p.click('#trainingConfirm')
  await p.waitForFunction(()=>document.querySelector('#trainingBatch').textContent.includes('在训 岩盾卫 × 3'))
  assert.match(await p.textContent('#trainingSummary'),/现役耗粮 0.*在训预留 3/)
  await p.click('#garrisonOpen');assert.match(await p.textContent('#garrisonTable'),/暂无驻军/)
  await p.click('#villageTab')
  await p.locator('.lot').nth(0).click()
  assert.equal(await p.textContent('#trainingTitle'),'兵营 · 训练')
  await p.click('#garrisonOpen')
  assert.equal(await p.textContent('#trainingTitle'),'集结点 · 驻军')
  await open()
  assert.equal(await p.textContent('#trainingTitle'),'兵营 · 训练')
  await p.locator('.lot').nth(11).click()
  assert.equal(await p.textContent('#trainingTitle'),'集结点 · 驻军')
  await open()
  assert.equal(await p.textContent('#trainingTitle'),'兵营 · 训练')
  await p.click('#garrisonOpen')
  assert.match(await p.textContent('#garrisonTable'),/暂无驻军/)
  await p.locator('.lot').nth(10).click()
  await p.click('#fieldsTab');await p.locator('.spot').nth(1).click();await p.click('#build')
  await p.waitForFunction(()=>!!online.city.active_order)
  assert.match(await p.textContent('#trainingBatch'),/在训/)
  // Advance beyond both orders without running the worker.
  await control(900,false);await refresh()
  assert.match(await p.textContent('#trainingBatch'),/结算中/)
  assert.match(await p.textContent('#garrisonTable'),/暂无驻军/)
  await control(0,true);await p.reload();await enter(tokenA);await p.click('#garrisonOpen')
  await p.waitForFunction(()=>document.querySelector('#garrisonTable').textContent.includes('岩盾卫'))
  assert.match(await p.textContent('#trainingSummary'),/现役耗粮 3.*在训预留 0.*当前净粮 8/)
  assert.equal(await p.locator('#garrisonTable tbody tr').count(),1)
  assert.equal(await p.locator('#garrisonTable tbody tr td').nth(1).textContent(),'3')
  await control(18000);await refresh()
  await open();await quantity(1);await confirm();await p.click('#trainingConfirm')
  await p.waitForFunction(()=>document.querySelector('#trainingBatch').textContent.includes('在训 岩盾卫 × 1'))
  await control(300);await refresh();await p.click('#garrisonOpen')
  assert.equal(await p.locator('#garrisonTable tbody tr td').nth(1).textContent(),'4')
  assert.equal(await p.locator('#trainingPanel').getByText('金币立即完工',{exact:true}).count(),0)
  assert.equal(await p.getByRole('button',{name:'出征',exact:true}).count(),0)
  await p.screenshot({path:'.local/training-d-20261223/garrison.png',fullPage:true})
  assert.deepEqual(errors,[])
  console.log('T14 empty, active, settling, offline completion, second batch, parallel building and consistent upkeep passed')
 }
 }finally{await browser.close()}
}
main().catch(e=>{console.error(e);process.exitCode=1})
