'use strict'

const assert = require('node:assert/strict')
const {chromium} = require('playwright')
const [base, world, input, scenario] = process.argv.slice(2)
const transfer = scenario==='g17'
assert.match(base, /^http:\/\/127\.0\.0\.1:\d+$/)
const players = JSON.parse(input)
const [a,b,c] = players
const path = (player,city=player.id) => '/api/v1/worlds/'+world+'/cities/'+city
const headers = player => ({Authorization:'Bearer '+player.token})
const seconds = at => Date.parse(at)/1000
const localInput = at => new Date(at*1000).toISOString().slice(0,19)

async function data(response) {
 const body = await response.text()
 assert.ok(response.ok(),body)
 return JSON.parse(body).data
}

async function read(player,suffix='',city=player.id) {
 return data(await player.context.request.get(base+path(player,city)+suffix,{headers:headers(player)}))
}

async function advance(at) {
 const response=await a.context.request.post(base+'/__g16_clock?at='+at,{headers:headers(a)})
 assert.equal(response.status(),204,await response.text())
}

async function login(player,city=player.id) {
 await player.page.goto(base+'/play/?world='+world+'&city='+city)
 await player.page.fill('#token',player.token)
 await player.page.click('#enter')
 try {
  await player.page.locator('#connect').waitFor({state:'hidden'})
 } catch (error) {
  throw new Error('登录失败，城市 '+city+' · '+await player.page.locator('#loginHint').textContent(),{cause:error})
 }
}

const text = (p,selector,value,timeout) => p.page.waitForFunction(
 ([selector,value])=>document.querySelector(selector)?.textContent.includes(value),[selector,value],{timeout})
const button = (p,name) => p.page.getByRole('button',{name,exact:true})
const closeAlliance = p => p.page.locator('#allianceDialog form[method=dialog] button').click()

async function command(p,suffix,click,city=p.id) {
 const response=p.page.waitForResponse(r=>r.request().method()==='POST'&&new URL(r.url()).pathname===path(p,city)+suffix)
 await click()
 return data(await response)
}

async function found(p) {
 await login(p)
 const guide=await read(p,'/guide')
 const cell=guide.cells.find(cell=>cell.foundable)
 assert.ok(cell)
 await p.page.click('#worldTab')
 await p.page.fill('#jumpX',String(cell.x))
 await p.page.fill('#jumpY',String(cell.y))
 await p.page.click('#chartTools button[type=submit]')
 await p.page.click('#settlementMap')
 await text(p,'#settlementTerms','300 / 300 / 300 / 300')
 await p.page.click('#settlementSend')
 await text(p,'#settlementStatus','拓荒队去程')
 const trip=(await read(p,'/settlement')).expedition
 await advance(seconds(trip.arrival_at))
 const branch=(await read(p,'/settlement')).branch_id
 assert.ok(branch)
 return [branch,seconds(trip.arrival_at)]
}

async function march(p,inf,cav,open) {
 await open()
 await p.page.fill('#marchRoster input[data-code=obs_shield]',String(inf))
 await p.page.fill('#marchRoster input[data-code=obs_light_cav]',String(cav))
 const response=p.page.waitForResponse(r=>new URL(r.url()).pathname===path(p)+'/marches/preview')
 await p.page.click('#marchPreview')
 const quote=await data(await response)
 assert.ok(quote.troops.length===2)
 const receipt=await command(p,'/marches',()=>p.page.click('#marchConfirm'))
 await text(p,'#marchMessage','已受理行军')
 await p.page.click('#marchCancel')
 return receipt
}

const infantry = city => Number(city.garrison?.find(row=>row.troop_code==='obs_shield')?.quantity || 0)
const cropRate = city => BigInt(city.economy.rate_per_hour.crop)

async function stationFortGarrison(p, fort) {
 const home = await read(p)
 const branch = await read(p,'',fort)
 await login(p,fort)
 await p.page.click('#garrisonOpen')
 await p.page.click('#transferOpen')
 await p.page.locator('#transferDialog').waitFor()
 assert.equal(await p.page.locator('#transferTarget').inputValue(),fort)
 await p.page.fill('#transferTroops input[data-code=obs_shield]','2')
 const quote = await command(p,'/troop-transfers/preview',()=>p.page.click('#transferForm button[type=submit]'))
 assert.equal(quote.seconds,'1800')
 assert.equal(quote.upkeep,'2000000')
 await text(p,'#transferQuote','同秒抵达不保证先于攻城结算，建议提前抵达。')
 const trip = await command(p,'/troop-transfers',()=>p.page.click('#transferConfirm'))
 await text(p,'#transferHistory','前往分城')
 assert.equal(trip.target_city_id,fort)
 assert.equal(infantry(await read(p)),infantry(home)-2)
 assert.equal(cropRate(await read(p)),cropRate(home))
 assert.equal(infantry(await read(p,'',fort)),infantry(branch))
 await advance(seconds(trip.arrival_at))
 await login(p,fort)
 await p.page.click('#garrisonOpen')
 await p.page.click('#transferRecordsOpen')
 await text(p,'#transferHistory','已入驻')
 await text(p,'#transferHistory','岩盾卫 2')
 assert.equal(infantry(await read(p,'',fort)),4)
 const source = await read(p)
 const target = await read(p,'',fort)
 assert.equal(cropRate(source),cropRate(home)+2000000n)
 assert.equal(cropRate(target),cropRate(branch)-2000000n)
 return {arrival:trip.arrival_at, settledCrop:[source.economy.rate_per_hour.crop,target.economy.rate_per_hour.crop]}
}

async function playDefense(alliance,harborAt,fort,fortAt,withAid) {
 await advance(fortAt+7200)
 await Promise.all(players.map(p=>login(p)))
 await c.page.click('#worldTab')
 const counter=await march(c,6,2,()=>c.page.locator('[data-season-action="attack-2"]').click())
 const arrival=seconds(counter.terms.arrival_at)
 assert.equal(arrival,fortAt+9000)
 await advance(fortAt+7500)
 await text(b,'#incomingRows','攻城',38000)
 assert.equal(new URL(b.page.url()).searchParams.get('city'),b.id)
 assert.equal(await a.page.locator('#incomingAlert').isVisible(),false)
 let aid
 if(withAid){
  await button(b,'首都调兵').click()
  await b.page.locator('#transferDialog').waitFor()
  assert.equal(await b.page.locator('#transferTarget').inputValue(),fort)
  await b.page.fill('#transferTroops input[data-code=obs_shield]','1')
  await b.page.click('#transferForm button[type=submit]')
  await text(b,'#transferQuote','比最早来袭晚 300 秒')
  await b.page.keyboard.press('Escape')
  b.page.once('dialog',dialog=>dialog.accept())
  await command(b,'/alliance/defense-requests',()=>button(b,'向盟友求援').click())
  await text(a,'#incomingRows','求援',38000)
  assert.equal(await a.page.locator('#allianceDialog').isVisible(),false)
  await advance(fortAt+7680)
  await button(a,'查看求援').click()
  await text(a,'#defenseResponseLabel','响应')
  assert.equal(await a.page.locator('#reinforcementDestination').inputValue(),fort)
  await a.page.fill('#reinforcementQuantity','4')
  await a.page.click('#reinforcementPreview')
  await text(a,'#reinforcementTerms','提前 120 秒')
  aid=await command(a,'/reinforcements',()=>a.page.click('#reinforcementSend'))
  assert.equal(seconds(aid.arrival_at),arrival-120)
  await text(b,'#incomingRows','预计可参战',38000)
 }
 await advance(arrival)
 await login(b,withAid?fort:b.id)
 await b.page.click('#dispatchOpen')
 await b.page.click('#dispatchReports')
 await text(b,'#dispatchRows',withAid?'守城成功':'攻占成功')
 await text(b,'#dispatchRows','有效防御 '+(withAid?'273':'91'))
 await advance(fortAt+10800)
 const guide=await read(b,'/guide')
 assert.equal(guide.season.cities[1].owned,withAid)
 const points=BigInt(guide.season.ranks.find(rank=>rank.alliance_id===alliance).score_units)-BigInt((fortAt+10800-harborAt)*10)
 assert.equal(points,withAid?129600n:108000n)
 if(aid){
  await advance(seconds(aid.return_at))
  await login(a)
  await a.page.click('#allianceOpen')
  await text(a,'#reinforcementTeams','归队 1')
 }
 console.log(JSON.stringify({scenario,departure:counter.terms.departure_at,arrival:counter.terms.arrival_at,
  aidArrival:aid?.arrival_at,fortressScoreUnits:String(points)}))
}

async function run() {
 const browser=await chromium.launch({channel:'chrome',headless:true})
 const errors=[]
 try {
  for(const p of players) {
   p.context=await browser.newContext({viewport:{width:1440,height:980},timezoneId:'UTC'})
   p.page=await p.context.newPage()
   p.page.setDefaultTimeout(9000)
   p.page.on('pageerror',error=>errors.push(error.message))
  }
  await Promise.all(players.map(p=>login(p)))
  const bHome=(await read(b,'/guide')).home
  await a.page.click('#allianceOpen')
  await a.page.fill('#allianceName','港湾联盟')
  await a.page.fill('#allianceTag','G16AB')
  await a.page.fill('#allianceX',String(bHome.x))
  await a.page.fill('#allianceY',String(bHome.y))
  await a.page.click('#allianceLookup')
  const alliance=(await command(a,'/alliance',()=>a.page.click('#allianceInvite'))).alliance_id
  await b.page.click('#allianceOpen')
  await command(b,'/alliance',()=>button(b,'接受邀请').click())
  await closeAlliance(a)
  await closeAlliance(b)
  const season=(await read(a,'/guide')).season
  await advance(seconds(season.starts_at)+24*3600)
  const [,harborAt]=await found(a)
  const defense=scenario==='g18'||scenario==='g18-control'
  const [fort,fortAt]=await found(defense?b:c)
  const seeded=await a.context.request.post(base+'/__g16_fort',{headers:headers(a)})
  assert.equal(await seeded.text(),fort)
  if(defense){
   await playDefense(alliance,harborAt,fort,fortAt,scenario==='g18')
   assert.deepEqual(errors,[])
   return
  }

  const first=fortAt+7200+2400
  await advance(first-2400)
  await login(a)
  await a.page.click('#allianceOpen')
  const lookup=a.page.waitForResponse(r=>new URL(r.url()).pathname===path(a)+'/alliance/plans/target')
  await a.page.selectOption('#operationStrategic',{label:'古代要塞'})
  await data(await lookup)
  await text(a,'#operationTarget','古代要塞')
  await a.page.selectOption('#operationPartner','siege')
  await a.page.fill('#operationOwnAt',localInput(first))
  await a.page.fill('#operationPartnerAt',localInput(first+60))
  const plan=await command(a,'/alliance/plans',()=>a.page.click('#operationPublish'))
  assert.ok(plan.id)
  await advance(first+60-1800)
  await login(b)
  await b.page.click('#allianceOpen')
  const siege=await march(b,4,2,()=>button(b,'从本城出征').click())
  assert.equal(seconds(siege.terms.arrival_at),first+60)
  await advance(first-1200)
  await login(a)
  await a.page.click('#allianceOpen')
  await text(a,'#operationPlans','实际抵达')
  const attack=await march(a,6,2,()=>button(a,'从本城出征').click())
  assert.equal(seconds(attack.terms.arrival_at),first)

  await advance(first)
  await login(a)
  await a.page.click('#allianceOpen')
  await text(a,'#operationPlans','战损 8')
  await button(a,'查看本人战报').click()
  await text(a,'#dispatchRows','有效攻击 236 · 有效防御 364')
  const capturedAt=first+60
  await advance(capturedAt)
  await login(b)
  await b.page.click('#allianceOpen')
  await text(b,'#operationPlans','攻占成功')
  await button(b,'查看本人战报').click()
  await text(b,'#dispatchRows','有效攻击 184 · 有效防御 139')
  assert.equal((await read(c,'/reports')).items.length,2)
  assert.equal((await read(b,'/guide')).season.cities[1].owned,true)

  await advance(capturedAt+240)
  await login(a)
  await a.page.click('#allianceOpen')
  await button(a,'市场补给').click()
  assert.equal(await a.page.locator('#marketX').inputValue(),'60')
  await a.page.fill('#marketWood','60')
  await a.page.fill('#marketCrop','240')
  await a.page.click('#marketPreview')
  const shipment=(await command(a,'/market/shipments',()=>a.page.click('#marketConfirm'))).caravans[0]
  assert.equal(shipment.target_city_id,fort)
  assert.equal(shipment.merchants,1)
  await advance(capturedAt+540)
  await login(a)
  await a.page.click('#allianceOpen')
  await button(a,'派援军').click()
  assert.equal(await a.page.locator('#reinforcementDestination').inputValue(),fort)
  const aidCount = transfer ? 2 : 4
  await a.page.fill('#reinforcementQuantity',String(aidCount))
  await a.page.click('#reinforcementPreview')
  await text(a,'#reinforcementTerms','每小时供粮 '+aidCount)
  const aid=await command(a,'/reinforcements',()=>a.page.click('#reinforcementSend'))
  assert.equal(aid.target_city_id,fort)
  await advance(seconds(shipment.arrival_at))
  await advance(seconds(shipment.return_at))
  const trips=await read(a,'/market/caravans')
  const delivered=(Array.isArray(trips)?trips:trips.items).find(row=>row.id===shipment.id)
  assert.ok(delivered.received)
  assert.equal(delivered.received.crop,'240000000')
  assert.equal(delivered.overflow.wood,'60000000')
  for(const [key,cargo] of Object.entries(delivered.cargo)) {
   assert.equal(BigInt(delivered.received[key])+BigInt(delivered.overflow[key]),BigInt(cargo))
  }
  assert.equal((await read(a,'/market')).available,1)

  await login(b,fort)
  await b.page.click('#trainingOpen')
  await b.page.fill('#trainingQuantity','2')
  await b.page.click('#trainingPreview')
  await b.page.click('#trainingOrder')
  const recruits=await command(b,'/training',()=>b.page.click('#trainingConfirm'),fort)
  await advance(seconds(recruits.order.finish_at))
  const landed = transfer ? await stationFortGarrison(b,fort) : undefined
  await advance(capturedAt+7201)
  await login(b,fort)
  await b.page.click('#allianceOpen')
  await text(b,'#reinforcementTeams','驻防')
  await login(c)
  await c.page.click('#worldTab')
  const counter=await march(c,4,2,()=>c.page.locator('[data-season-action="attack-2"]').click())
  assert.ok(seconds(counter.terms.arrival_at)<seconds(aid.leave_at))
  await advance(seconds(counter.terms.arrival_at))
  await login(b,fort)
  await b.page.click('#dispatchOpen')
  await b.page.click('#dispatchReports')
  await text(b,'#dispatchRows','守城成功')
  await text(b,'#dispatchRows','有效防御 279')
  if (transfer) assert.equal(infantry(await read(b,'',fort)),2)
  await login(a)
  await a.page.click('#allianceOpen')
  const returnedAid = transfer ? 1 : 2
  await text(a,'#reinforcementTeams','损失 '+returnedAid+' · 余兵 '+returnedAid)
  await advance(seconds(aid.return_at))
  await login(a)
  await a.page.click('#allianceOpen')
  await text(a,'#reinforcementTeams','归队 '+returnedAid)
  const rank=(await read(a,'/guide')).season.ranks.find(rank=>rank.alliance_id===alliance)
  const at=seconds(aid.return_at)
  assert.equal(BigInt(rank.score_units),BigInt((at-harborAt)*10+(at-capturedAt)*12))
  assert.deepEqual(errors,[])
  console.log(JSON.stringify({arrival:[attack.terms.arrival_at,siege.terms.arrival_at,counter.terms.arrival_at],
   received:delivered.received,overflow:delivered.overflow,aidReturned:returnedAid,landed,fortressScoreUnits:(at-capturedAt)*12}))
 } finally {
  await browser.close()
 }
}
run().catch(error=>{console.error(error);process.exitCode=1})
