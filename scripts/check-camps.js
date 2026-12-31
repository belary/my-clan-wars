'use strict'

const assert=require('node:assert/strict')
const {chromium}=require('playwright')
const [base,world,city,mission]=process.argv.slice(2)
assert.match(base,/^http:\/\/127\.0\.0\.1:\d+$/)
const token='camp-browser-fixture-token-only'
const headers={Authorization:'Bearer '+token}
const path='/api/v1/worlds/'+world+'/cities/'+city
const seconds=value=>Date.parse(value)/1000

async function main(){
 const browser=await chromium.launch({channel:'chrome',headless:true})
 try{
  const page=await browser.newPage({viewport:{width:1280,height:900}})
  page.setDefaultTimeout(7000)
  const errors=[]
  page.on('pageerror',e=>errors.push(e.message))
  const visible=id=>page.locator(id).waitFor({state:'visible'})
  const detail=(id,text)=>page.waitForFunction(([sel,value])=>document.querySelector(sel).textContent.includes(value),[id,text])
  async function login(){
   await page.goto(base+'/play/?world='+world+'&city='+city)
   await page.fill('#token',token)
   await page.click('#enter')
   await page.locator('#connect').waitFor({state:'hidden'})
   if(!page.url().endsWith('#world'))await page.click('#worldTab')
   await page.locator('.campMarker:visible').first().waitFor()
   assert.equal(await page.locator('.campMarker[data-camp]').count(),5)
  }
  async function advance(at){
   const result=await page.request.post(base+'/__g04-clock?at='+at,{headers})
   assert.equal(result.status(),204)
   await page.waitForFunction(()=>!online.read)
   await page.evaluate(()=>syncCity())
  }
  async function pick(camp,x,y){
   if(x===undefined){
    await page.locator('.campMarker[data-camp="'+camp+'"]:visible').first().click()
   }else{
    await page.fill('#jumpX',String(x))
    await page.fill('#jumpY',String(y))
    await page.click('#chartTools button[type=submit]')
   }
   await visible('#campBrief')
   await visible('#marchMap')
   assert.match(await page.textContent('#campProfile'),/威胁 .*推荐/)
  }
  async function send(qty){
   await page.click('#marchMap')
   await page.fill('#marchQuantity',String(qty))
   await page.click('#marchPreview')
   await visible('#marchConfirm')
   assert.match(await page.textContent('#marchTerms'),/中立营地[\s\S]*留守[\s\S]*最大负重/)
   await detail('#marchMessage','保留新手保护')
   const pending=page.waitForResponse(r=>r.url().endsWith(path+'/marches')&&r.request().method()==='POST')
   await page.click('#marchConfirm')
   const res=await pending
   const body=res.request().postDataJSON()
   assert.equal(body.target_type,'camp')
   assert.equal(body.target_city_id,undefined)
   assert.equal(res.status(),200)
   const receipt=(await res.json()).data
   assert.equal(receipt.terms.breaks_protection,undefined)
   await detail('#marchMessage','已受理行军 #'+receipt.march_id)
   await page.waitForFunction(()=>!march.busy)
   await page.click('#marchCancel')
   return receipt
  }

  await login()
  await pick('goblin')
  await detail('#landName','哥布林营地')
  if(mission==='raid'){
   await page.click('#raidMap')
   assert.equal(await page.inputValue('#marchMission'),'raid')
   await page.click('#marchPreview')
   await visible('#marchConfirm')
   await detail('#marchTerms','最多带走营地库存的一半')
   await page.click('#marchCancel')
  }
  if(mission==='scout'||mission==='raid'){
   await page.click('#scoutMap')
   await detail('#marchSlots','侦察队 0/3 · 攻击队（含采集） 0/5')
   assert.equal(await page.inputValue('#marchQuantity'),'1')
   await page.click('#marchPreview')
   await visible('#marchConfirm')
   await detail('#marchMessage','私人情报')
   const sent=page.waitForResponse(r=>r.url().endsWith(path+'/marches')&&r.request().method()==='POST')
   await page.click('#marchConfirm')
   const response=await sent
   assert.equal(response.status(),200)
   const receipt=(await response.json()).data
   assert.equal(receipt.terms.scout,true)
   await page.waitForFunction(()=>!march.busy)
   await page.click('#marchCancel')
   await advance(seconds(receipt.terms.arrival_at))
   await page.click('#fieldsTab')
   await detail('#battleHint','侦察情报已送达')
   await page.click('#battleHint')
   await detail('#dispatchRows','哥布林斥候 × 2 · 总防御 20')
   await detail('#dispatchRows','库存 30 / 10 / 8 / 24 · 合计 72')
   const raid=mission==='raid'
   await page.getByRole('button',{name:raid?'准备袭掠':'准备讨伐'}).click()
   await detail('#marchSlots','侦察队 1/3 · 攻击队（含采集） 0/5')
   await page.click('#marchPreview')
   await visible('#marchConfirm')
   await detail('#marchTerms','攻击队已用 0/5')
   const battleSent=page.waitForResponse(r=>r.url().endsWith(path+'/marches')&&r.request().method()==='POST')
   await page.click('#marchConfirm')
   const battleResponse=await battleSent
   assert.equal(battleResponse.status(),200)
   const battle=(await battleResponse.json()).data
   assert.equal(battle.terms.mode,raid?'raid':'attack')
   await detail('#marchMessage','已受理行军')
   await page.waitForFunction(()=>!march.busy)
   await page.click('#marchCancel')
   await detail('#marchActive','侦察队 1/3 · 攻击队（含采集） 1/5')
   await advance(seconds(receipt.terms.expected_return_at))
   await detail('#marchActive','侦察队 0/3 · 攻击队（含采集） 1/5')
   if(raid){
    await advance(seconds(battle.terms.arrival_at))
    await detail('#battleHint','哥布林营地 · 袭掠胜利')
    await page.click('#battleHint')
    await detail('#dispatchRows','哥布林营地 · 袭掠胜利')
    await detail('#dispatchRows','哥布林斥候参战 2 名，损失 1 名')
    await detail('#dispatchRows','战利品 15 / 5 / 4 / 12')
    await page.getByRole('button',{name:'查看本队去向'}).click()
    await detail('#dispatchRows','袭掠 · 返程')
    await detail('#dispatchRows','携带 15 / 5 / 4 / 12')
    await advance(seconds(battle.terms.expected_return_at))
    await detail('#dispatchRows','袭掠 · 已归队')
    await detail('#dispatchRows','实收 15 / 5 / 4 / 12')
    await detail('#dispatchRows','溢出 0 / 0 / 0 / 0')
    await page.click('#dispatchClose')
    await page.click('#worldTab')
    await pick('goblin',battle.terms.x,battle.terms.y)
    await detail('#campStatus','恢复中')
    assert.equal(await page.locator('#marchMap').isDisabled(),true)
    assert.equal(await page.locator('#raidMap').isDisabled(),true)
    await advance(seconds(battle.terms.arrival_at)+4*3600)
    await login()
    await pick('goblin',battle.terms.x,battle.terms.y)
    await detail('#campStatus','可讨伐')
    await send(3)
    console.log('camp raid from scouting, loot received and shared recovery passed')
   }else{
    console.log('scout report, independent attack and return passed')
   }
   assert.deepEqual(errors,[])
   return
  }
  const win=await send(3)
  assert.equal(await page.locator('#incomingAlert').isVisible(),false)
  console.log('protected solo departure passed')

  await advance(seconds(win.terms.arrival_at))
  await detail('#battleHint','哥布林营地 · 讨伐胜利')
  await detail('#campStatus','恢复中')
  assert.equal(await page.locator('#marchMap').isDisabled(),true)
  await page.click('#fieldsTab')
  await page.click('#battleHint')
  await detail('#dispatchRows','哥布林斥候参战 2 名')
  await detail('#dispatchRows','战利品 30 / 10 / 8 / 24')
  await page.getByRole('button',{name:'查看本队去向'}).click()
  await detail('#dispatchRows','携带 30 / 10 / 8 / 24')
  await advance(seconds(win.terms.expected_return_at))
  await detail('#dispatchRows','实收 30 / 10 / 8 / 24')
  await page.click('#dispatchClose')
  console.log('victory, private report, cargo and return passed')
  await page.click('#worldTab')

  await pick('bandit')
  const loss=await send(1)
  await advance(seconds(loss.terms.arrival_at))
  await detail('#battleHint','盗匪据点 · 讨伐失败')
  await detail('#campStatus','可讨伐')
  await page.click('#fieldsTab')
  await page.click('#battleHint')
  await detail('#dispatchRows','参战 1 人，损失 1 人')
  await detail('#dispatchRows','战利品 0 / 0 / 0 / 0')
  await page.click('#dispatchClose')
  await page.click('#worldTab')
  await pick('bandit',loss.terms.x,loss.terms.y)
  const retry=await send(2)
  await advance(seconds(retry.terms.expected_return_at))
  console.log('defeat, no loot and retry passed')

  const ready=seconds(win.terms.arrival_at)+4*3600
  await advance(ready-1)
  const before=await page.request.get(base+path+'/guide',{headers})
  const {x,y}=win.terms
  const original=(await before.json()).data.cells.find(c=>c.x===x&&c.y===y)
  assert.equal(seconds(original.camp.ready_at),ready)
  await advance(ready)
  await login()
  await pick('goblin',x,y)
  await detail('#campStatus','可讨伐')
  await send(3)
  console.log('same camp ready exactly at four game hours')
  assert.deepEqual(errors,[])
 }finally{
  await browser.close()
 }
}

main().catch(err=>{console.error(err);process.exitCode=1})
