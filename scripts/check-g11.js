'use strict'

const assert=require('node:assert/strict')
const {chromium}=require('playwright')
const [base,world,capital,token]=process.argv.slice(2)
assert.match(base,/^http:\/\/127\.0\.0\.1:\d+$/)
const home='/api/v1/worlds/'+world+'/cities/'+capital

async function test(){
 const browser=await chromium.launch({channel:'chrome',headless:true})
 try{
  const page=await browser.newPage({viewport:{width:1280,height:940}})
  const errors=[]
  page.on('pageerror',e=>errors.push(e.message))
  page.setDefaultTimeout(9000)
  const headers={Authorization:'Bearer '+token}
  const response=async r=>{
   assert.ok(r.ok(),await r.text())
   return (await r.json()).data
  }
  const advance=async at=>{
   const r=await page.request.post(base+'/__g11_clock?at='+Date.parse(at)/1000,{headers})
   assert.equal(r.status(),204,await r.text())
  }
  const login=async()=>{
   await page.fill('#token',token)
   await page.click('#enter')
   await page.locator('#connect').waitFor({state:'hidden'})
  }
  const expectText=(id,text)=>page.waitForFunction(([id,text])=>document.querySelector(id)?.textContent.includes(text),[id,text])
  await page.goto(base+'/play/?world='+world+'&city='+capital)
  await login()
  await page.click('#settlementOpen')
  await expectText('#settlementStatus','需要首都行宫 1 级')
  await page.click('#settlementClose')
  const order=await response(await page.request.post(base+home+'/buildings',{headers,
   data:{request_id:'g11-residence',slot:21,code:'residence',target_level:1}}))
  await advance(order.finish_at)
  await advance(new Date(Date.parse(order.finish_at)+20*3600000).toISOString())
  await page.click('#worldTab')
  const guide=await response(await page.request.get(base+home+'/guide',{headers}))
  const initial=await response(await page.request.get(base+home,{headers}))
  const cell=guide.cells.find(c=>c.foundable)
  assert.ok(cell)
  const go=async(x,y)=>{
   await page.fill('#jumpX',String(x))
   await page.fill('#jumpY',String(y))
   await page.click('#chartTools button[type=submit]')
  }
  await go(cell.x,cell.y)
  await page.click('#settlementMap')
  await expectText('#settlementTerms','300 / 300 / 300 / 300')
  await page.click('#settlementSend')
  await expectText('#settlementStatus','拓荒队去程')
  await page.click('#settlementClose')
  const state=await response(await page.request.get(base+home+'/settlement',{headers}))
  assert.equal(state.expedition.status,0)
  const before=await response(await page.request.get(base+home,{headers}))
  assert.equal(BigInt(before.economy.balance.wood),BigInt(initial.economy.balance.wood)-300000000n)
  await page.reload()
  await login()
  await page.click('#settlementOpen')
  await expectText('#settlementStatus','拓荒队去程')
  await advance(state.expedition.arrival_at)
  await page.click('#settlementClose')
  await page.click('#settlementOpen')
  await expectText('#settlementStatus','分城已建立')
  const founded=await response(await page.request.get(base+home+'/settlement',{headers}))
  const branch=founded.expedition.new_city_id
  await page.click('#settlementEnter')
  await page.waitForURL(url=>url.searchParams.get('city')===branch)
  await expectText('#coord','('+cell.x+', '+cell.y+')')
  assert.equal(await page.locator('#amount0').textContent(),'300')
  assert.equal(await page.locator('#allianceOpen').isVisible(),false)
  assert.equal(await page.locator('#explorationJump').isVisible(),false)
  await page.selectOption('#citySwitch',capital)
  await page.waitForURL(url=>url.searchParams.get('city')===capital)
  await page.selectOption('#citySwitch',branch)
  await page.waitForURL(url=>url.searchParams.get('city')===branch)
  assert.equal(new URL(page.url()).searchParams.has('token'),false)
  await page.reload()
  await login()
  assert.equal(await page.locator('#citySwitch').inputValue(),branch)
  await page.click('#settlementOpen')
  await page.waitForURL(url=>url.searchParams.get('city')===capital)
  assert.deepEqual(errors,[])
  console.log('G11 Chrome: residence unlock, map preview, departure, re-login, founding, and city switching')
 }finally{await browser.close()}
}

test().catch(error=>{console.error(error);process.exitCode=1})
