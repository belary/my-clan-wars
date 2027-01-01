"use strict"

const assert = require('node:assert/strict')
const {chromium} = require('playwright')
const [base, world, raw] = process.argv.slice(2)
assert.match(base, /^http:\/\/127\.0\.0\.1:\d+$/)

async function run() {
 const browser = await chromium.launch({channel:'chrome',headless:true})
 const errors = []
 try {
  const [a,b] = JSON.parse(raw)
  const headers = player => ({Authorization:'Bearer '+player.token})
  const endpoint = (player,suffix='') => base+'/api/v1/worlds/'+world+'/cities/'+player.id+suffix
  const expect = (page,selector,value) => page.waitForFunction(
   ([selector,value])=>document.querySelector(selector)?.textContent.includes(value),[selector,value])
  const login = async player => {
   await player.page.goto(base+'/play/?world='+world+'&city='+player.id)
   await player.page.fill('#token',player.token)
   await player.page.click('#enter')
   await player.page.locator('#connect').waitFor({state:'hidden'})
  }
  async function data(response) {
   assert.ok(response.ok(),await response.text())
   return (await response.json()).data
  }
  for(const player of [a,b]) {
   player.context=await browser.newContext({viewport:{width:1350,height:950}})
   player.page=await player.context.newPage()
   player.page.setDefaultTimeout(8000)
   player.page.on('pageerror',error=>errors.push(error.message))
  }
  async function advance(time) {
   const at=Date.parse(time)/1000
   const response=await a.context.request.post(base+'/__g15_clock?at='+at,{headers:headers(a)})
   assert.equal(response.status(),204,await response.text())
  }
  await Promise.all([login(a),login(b)])
  await a.page.click('#worldTab')
  await a.page.fill('#jumpX',String(b.x))
  await a.page.fill('#jumpY',String(b.y))
  await a.page.click('#chartTools button[type=submit]')
  await a.page.click('#marchMap')
  await a.page.fill('#marchRoster input[data-code=obs_shield]','6')
  await a.page.fill('#marchRoster input[data-code=obs_light_cav]','2')
  const quoted=a.page.waitForResponse(r=>r.url().startsWith(endpoint(a,'/marches/preview?')))
  await a.page.click('#marchPreview')
  const quote=await data(await quoted)
  try {
   await expect(a.page,'#marchTerms','最大负重 256')
  } catch(error) {
   throw new Error('出征预览 '+JSON.stringify(quote)+' '+await a.page.locator('#marchMessage').textContent(),{cause:error})
  }
  await expect(a.page,'#marchTerms','步攻 156 · 骑攻 80')
  const pending=a.page.waitForResponse(r=>r.request().method()==='POST'&&r.url()===endpoint(a,'/marches'))
  await a.page.click('#marchConfirm')
  const receipt=await data(await pending)
  await expect(a.page,'#marchMessage','已受理行军')
  assert.equal(receipt.terms.quantity,'8')
  assert.equal(receipt.terms.troops.length,2)
  await a.page.click('#marchCancel')
  await login(b)
  await b.page.locator('#incomingRows').getByRole('button',{name:'查看来袭',exact:true}).click()
  await expect(b.page,'#dispatchRows','来袭')
  assert.doesNotMatch(await b.page.locator('#dispatchRows').textContent(),/岩盾卫|岩地轻骑/)
  await advance(receipt.terms.arrival_at)
  await b.page.click('#dispatchReports')
  await expect(b.page,'#dispatchRows','有效攻击 236 · 有效防御 164')
  await expect(b.page,'#dispatchRows','岩盾卫 · 参战 6，损失 4，生还 2')
  await expect(b.page,'#dispatchRows','岩地轻骑 · 参战 2，损失 1，生还 1')
  await advance(receipt.terms.expected_return_at)
  await login(a)
  await a.page.click('#dispatchOpen')
  await a.page.click('#dispatchReports')
  await expect(a.page,'#dispatchRows','岩地轻骑 · 参战 2，损失 1，生还 1')
  await a.page.getByRole('button',{name:'查看本队去向'}).click()
  await expect(a.page,'#dispatchRows','岩盾卫 · 归队 2 人')
  await expect(a.page,'#dispatchRows','实收')
  const city=await data(await a.context.request.get(endpoint(a),{headers:headers(a)}))
  assert.equal(city.active_march,undefined)
  const garrison=Object.fromEntries(city.garrison.map(g=>[g.troop_code,g.quantity]))
  assert.deepEqual(garrison,{obs_shield:'6',obs_light_cav:'3'})
  assert.deepEqual(errors,[])
  console.log('two Chrome sessions: mixed preview, one arrival, both reports, return and relogin')
 } finally {
  await browser.close()
 }
}

run().catch(error=>{console.error(error);process.exitCode=1})
