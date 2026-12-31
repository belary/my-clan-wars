'use strict'

const assert=require('node:assert/strict')
const {chromium}=require('playwright')
const [base,world,raw,start]=process.argv.slice(2)
assert.match(base,/^http:\/\/127\.0\.0\.1:\d+$/)
const [a,b,c]=JSON.parse(raw)
const at=Number(start)
const path=city=>'/api/v1/worlds/'+world+'/cities/'+city.id

async function test(){
 const browser=await chromium.launch({channel:'chrome',headless:true})
 const errors=[]
 try{
  for(const city of [a,b,c]){
   city.context=await browser.newContext({viewport:{width:1280,height:940}})
   city.page=await city.context.newPage()
   city.page.on('pageerror',e=>errors.push(e.message))
   city.page.setDefaultTimeout(8000)
  }
  const api=async(city,suffix='',data)=>{
   const headers={Authorization:'Bearer '+city.token}
   const r=data?await city.context.request.post(base+path(city)+suffix,{headers,data}):
    await city.context.request.get(base+path(city)+suffix,{headers})
   assert.ok(r.ok(),await r.text())
   return (await r.json()).data
  }
  const login=async city=>{
   await city.page.goto(base+'/play/?world='+world+'&city='+city.id)
   await city.page.fill('#token',city.token)
   await city.page.click('#enter')
   await city.page.locator('#connect').waitFor({state:'hidden'})
   await city.page.locator('#allianceOpen').waitFor()
  }
  const advance=async sec=>{
   const r=await a.context.request.post(base+'/__g10_clock?at='+(at+sec),{headers:{Authorization:'Bearer test-g10-clock-only'}})
   assert.equal(r.status(),204,await r.text())
  }
  const expectText=async(city,selector,text)=>{
   await city.page.waitForFunction(([selector,text])=>document.querySelector(selector)?.textContent.includes(text),[selector,text])
  }
  const open=async city=>{await city.page.click('#allianceOpen'); await city.page.locator('#allianceDialog').waitFor()}
  const refresh=async city=>{await city.page.click('#allianceRefresh')}
  const command=async(city,suffix,action)=>{
   const result=city.page.waitForResponse(r=>r.request().method()==='POST'&&new URL(r.url()).pathname===path(city)+suffix)
   await action()
   const r=await result
   assert.ok(r.ok(),await r.text())
   return (await r.json()).data
  }
  await Promise.all([a,b,c].map(login))
  await open(a)
  await a.page.fill('#allianceName','港湾联盟')
  await a.page.fill('#allianceTag','Harbor')
  await a.page.fill('#allianceX',String(b.x))
  await a.page.fill('#allianceY',String(b.y))
  await a.page.click('#allianceLookup')
  await expectText(a,'#allianceTarget','baseline-0001')
  await command(a,'/alliance',()=>a.page.click('#allianceInvite'))
  await open(b)
  await command(b,'/alliance',()=>b.page.getByRole('button',{name:'接受邀请'}).click())
  await refresh(a)
  await expectText(a,'#allianceIdentity','盟友')
  const previousA=await api(a),previousB=await api(b)
  await a.page.fill('#reinforcementQuantity','3')
  const quote=await command(a,'/reinforcements/preview',()=>a.page.click('#reinforcementPreview'))
  assert.equal(quote.seconds,'1200')
  assert.equal(quote.food_per_hour,'3000000')
  assert.equal(quote.remaining,'0')
  assert.equal(Date.parse(quote.leave_at)-Date.parse(quote.arrival_at),7200000)
  assert.equal(Date.parse(quote.return_at)-Date.parse(quote.leave_at),1200000)
  await expectText(a,'#reinforcementTerms','按出发人数算到归队')
  const team=await command(a,'/reinforcements',()=>a.page.click('#reinforcementSend'))
  assert.equal(team.status,'outbound')
  const source=await api(a),host=await api(b)
  assert.equal(source.garrison?.length||0,0)
  assert.equal(source.economy.rate_per_hour.crop,previousA.economy.rate_per_hour.crop)
  assert.equal(host.economy.rate_per_hour.crop,previousB.economy.rate_per_hour.crop)
  assert.equal(host.garrison[0].quantity,'3')
  await refresh(b)
  await expectText(b,'#reinforcementTeams','去程')
  await login(a)
  await open(a)
  await expectText(a,'#reinforcementTeams','派出 3')
  await advance(600)
  await c.page.click('#marchOpen')
  await c.page.fill('#marchX',String(b.x))
  await c.page.fill('#marchY',String(b.y))
  await c.page.fill('#marchQuantity','5')
  await c.page.click('#marchPreview')
  await c.page.locator('#marchConfirm').waitFor()
  await command(c,'/marches',()=>c.page.click('#marchConfirm'))
  await advance(1800)
  await refresh(a)
  await expectText(a,'#reinforcementTeams','损失 1')
  const hostAfter=await api(b)
  assert.equal(hostAfter.garrison[0].quantity,'1')
  const reports=await api(b,'/reports')
  assert.equal(reports.items[0].reinforcement.loss,'1')
  assert.equal(reports.items[0].defense_power,'252')
  await refresh(b)
  await expectText(b,'#reinforcementTeams','余兵 2')
  await advance(2100)
  const returning=await command(a,'/reinforcements',()=>a.page.getByRole('button',{name:'撤回',exact:true}).click())
  assert.equal(Date.parse(returning.return_at)/1000,at+3300)
  await advance(3300)
  await refresh(a)
  await expectText(a,'#reinforcementTeams','归队 2')
  const home=await api(a)
  assert.equal(home.garrison[0].quantity,'2')
  assert.equal(home.upkeep_per_hour,'2000000')
  assert.equal((await api(b)).garrison[0].quantity,'1')
  assert.deepEqual(errors,[])
  console.log('三会话 Chrome 通过。结盟、派驻预览、固定供粮、重登、协防战损和 08:55 归队。')
 }finally{await browser.close()}
}

test().catch(e=>{console.error(e);process.exitCode=1})
