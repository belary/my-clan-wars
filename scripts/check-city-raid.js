'use strict'
const assert=require('node:assert/strict')
const {chromium}=require('playwright')
const [base,world,raw,openAt]=process.argv.slice(2)
assert.match(base,/^http:\/\/127\.0\.0\.1:\d+$/)
const [a,b]=JSON.parse(raw)
const token=role=>'test-city-raid-'+role+'-only'
const headers=role=>({Authorization:'Bearer '+token(role)})
const path=city=>base+'/api/v1/worlds/'+world+'/cities/'+city.id
const seconds=value=>Date.parse(value)/1000
const loot={wood:'40000000',clay:'20000000',iron:'10000000',crop:'2000000'}

async function main(){
 const browser=await chromium.launch({channel:'chrome',headless:true})
 try{
  const errors=[]
  async function login(city,role){
   const page=await browser.newPage({viewport:{width:1280,height:900}})
   page.on('pageerror',error=>errors.push(error.message))
   page.setDefaultTimeout(7000)
   await page.goto(base+'/play/?world='+world+'&city='+city.id)
   await page.fill('#token',token(role))
   await page.click('#enter')
   await page.locator('#connect').waitFor({state:'hidden'})
   return page
  }
  const attack=await login(a,'attacker')
  const defend=await login(b,'defender')
  const detail=(page,id,text)=>page.waitForFunction(([selector,value])=>document.querySelector(selector).textContent.includes(value),[id,text])
  async function read(page,role,addr){
   const response=await page.request.get(addr,{headers:headers(role)})
   assert.equal(response.status(),200,await response.text())
   return (await response.json()).data
  }
  async function refresh(page){
   await page.waitForFunction(()=>!online.read)
   await page.evaluate(()=>syncCity())
  }
  async function advance(at,battle=false){
   const response=await attack.request.post(base+'/__raid-clock?at='+at+(battle?'&battle=1':''),{headers:headers('attacker')})
   assert.equal(response.status(),204)
   await Promise.all([refresh(attack),refresh(defend)])
  }
  const selection=(city,mode,quantity='1')=>({x:city.x,y:city.y,troop_code:'obs_shield',quantity,mode})
  const preview=(page,role,source,target,mode)=>page.request.get(path(source)+'/marches/preview?'+new URLSearchParams(selection(target,mode)),{headers:headers(role)})
  await attack.click('#worldTab')
  await attack.fill('#jumpX',String(b.x))
  await attack.fill('#jumpY',String(b.y))
  await attack.click('#chartTools button[type=submit]')
  await attack.getByRole('button',{name:'袭掠城镇'}).click()
  assert.equal(await attack.inputValue('#marchMission'),'raid')
  await attack.fill('#marchQuantity','6')
  await attack.click('#marchPreview')
  await detail(attack,'#marchMessage','目标仍在建城后的 24 小时新手保护期内')
  const rejected=await attack.request.post(path(a)+'/marches',{headers:headers('attacker'),data:{
   ...selection(b,'raid','6'),target_city_id:b.id,request_id:'protected-city-raid',quote_version:'0'.repeat(64)
  }})
  assert.equal((await rejected.json()).error_code,'march_target_protected')
  assert.deepEqual((await read(defend,'defender',path(b)+'/marches/incoming')).items,[])
  await advance(openAt)
  await attack.click('#marchPreview')
  await attack.locator('#marchConfirm').waitFor()
  await detail(attack,'#marchMessage','立即解除你的新手保护')
  await detail(attack,'#marchTerms','山洞保护后剩余资源的一半')
  const reverseBefore=await preview(defend,'defender',b,a,'raid')
  assert.equal((await reverseBefore.json()).error_code,'march_target_protected')

  const departure=attack.waitForResponse(r=>r.url()===path(a)+'/marches'&&r.request().method()==='POST')
  await attack.getByRole('button',{name:'确认袭掠'}).click()
  const response=await departure
  assert.equal(response.status(),200)
  const receipt=(await response.json()).data
  assert.equal(receipt.terms.mode,'raid')
  assert.equal(receipt.terms.target_city_id,b.id)
  await detail(attack,'#marchMessage','已受理行军')
  await attack.waitForFunction(()=>!march.busy)
  await attack.click('#marchCancel')
  await attack.click('#fieldsTab')
  await refresh(defend)
  await defend.locator('#incomingAlert').waitFor()
  await detail(defend,'#incomingSource','('+a.x+', '+a.y+')')
  await detail(defend,'#incomingTime','后抵达')
  const [incoming]= (await read(defend,'defender',path(b)+'/marches?limit=5')).items
  assert.equal(incoming.kind,'incoming')
  assert.equal(incoming.id,undefined)
  assert.equal(incoming.quantity,undefined)
  assert.equal(incoming.troop_code,undefined)
  const reverseAfter=await preview(defend,'defender',b,a,'raid')
  assert.equal(reverseAfter.status(),200,await reverseAfter.text())

  await advance(seconds(receipt.terms.arrival_at),true)
  await defend.locator('#incomingAlert').waitFor({state:'hidden'})
  await detail(attack,'#battleHint','袭掠 · 进攻胜利')
  await detail(defend,'#battleHint','袭掠 · 防守失败')
  await attack.click('#battleHint')
  await defend.click('#battleHint')
  await detail(attack,'#dispatchRows','袭掠 · 攻方胜 · 我方为攻方')
  await detail(defend,'#dispatchRows','袭掠 · 攻方胜 · 我方为守方')
  await detail(attack,'#dispatchRows','战利品 40 / 20 / 10 / 2')
  await detail(defend,'#dispatchRows','被带走资源 40 / 20 / 10 / 2')
  assert.equal(await defend.getByRole('button',{name:'查看本队去向'}).count(),0)
  const reports=await Promise.all([[attack,a,'attacker'],[defend,b,'defender']].map(async ([page,city,role])=>{
   const [report]=(await read(page,role,path(city)+'/reports?limit=1')).items
   assert.equal(report.raid,true)
   assert.equal(report.role,role)
   assert.equal(report.attacker_loss,'1')
   assert.equal(report.defender_loss,'1')
   assert.deepEqual(report.loot,loot)
   return report
  }))
  assert.equal(reports[0].id,reports[1].id)
  const store=await read(defend,'defender',path(b))
  assert.equal(store.garrison[0].quantity,'1')
  assert.deepEqual(store.economy.balance,{wood:'240000000',clay:'220000000',iron:'210000000',crop:'202000000'})

  await attack.getByRole('button',{name:'查看本队去向'}).click()
  await detail(attack,'#dispatchRows','袭掠 · 返程')
  await detail(attack,'#dispatchRows','携带 40 / 20 / 10 / 2')
  await advance(seconds(receipt.terms.expected_return_at))
  await detail(attack,'#dispatchRows','袭掠 · 已归队')
  await detail(attack,'#dispatchRows','实收 40 / 20 / 10 / 2')
  for(const mode of ['attack','raid']){
   const cooled=await preview(attack,'attacker',a,b,mode)
   assert.equal((await cooled.json()).error_code,'march_attack_cooldown')
   const retry=await attack.request.post(path(a)+'/marches',{headers:headers('attacker'),data:{
    ...selection(b,mode),target_city_id:b.id,request_id:'cooldown-'+mode,quote_version:receipt.terms.quote_version
   }})
   assert.equal((await retry.json()).error_code,'march_attack_cooldown')
  }
  await advance(seconds(receipt.terms.arrival_at)+2*3600)
  const again=await preview(attack,'attacker',a,b,'raid')
  assert.equal(again.status(),200,await again.text())
  assert.deepEqual(errors,[])
  console.log('city raid, both reports, incoming alert, protection, cooldown and return passed')
 }finally{await browser.close()}
}

main().catch(error=>{console.error(error);process.exitCode=1})
