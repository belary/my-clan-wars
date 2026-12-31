'use strict'
const assert=require('node:assert/strict')
const {chromium}=require('playwright')
const [base,world,branch,owner,ownerToken,first,firstToken,second,secondToken]=process.argv.slice(2)
assert.match(base,/^http:\/\/127\.0\.0\.1:\d+$/)
const path=city=>base+'/api/v1/worlds/'+world+'/cities/'+city

async function run(){
 const browser=await chromium.launch({channel:'chrome',headless:true})
 const stamps=[]
 try{
  async function connect(city,token){
   const page=await browser.newPage({viewport:{width:1280,height:940}})
   page.setDefaultTimeout(12000)
   page.on('pageerror',error=>stamps.push(error.message))
   await page.goto(base+'/play/?world='+world+'&city='+city)
   await page.fill('#token',token)
   await page.click('#enter')
   await page.locator('#connect').waitFor({state:'hidden'})
   return page
  }
  async function send(page){
   await page.click('#worldTab')
   await page.locator('#siegeStatus').filter({hasText:'baseline-0000'}).waitFor()
   await page.click('#siegeLocate')
   await page.click('#siegeAttack')
   await page.fill('#marchQuantity','5')
   await page.click('#marchPreview')
   await page.locator('#marchTerms').filter({hasText:'若途中目标易主'}).waitFor()
   const pending=page.waitForResponse(r=>r.request().method()==='POST'&&r.url().endsWith('/marches'))
   await page.click('#marchConfirm')
   const resp=await pending
   assert.ok(resp.ok(),await resp.text())
   return (await resp.json()).data
  }
  const [defender,a,b]=await Promise.all([connect(branch,ownerToken),connect(first,firstToken),connect(second,secondToken)])
  const marches=await Promise.all([send(a),send(b)])
  const headers={Authorization:'Bearer '+ownerToken}
  const at=Date.parse(marches.map(m=>m.terms.arrival_at).sort().at(-1))/1000
  const response=await defender.request.post(base+'/__g12_clock?at='+at,{headers})
  assert.equal(response.status(),204,await response.text())
  const [win,lose]=marches.sort((a,b)=>a.terms.arrival_at.localeCompare(b.terms.arrival_at)||Number(BigInt(a.march_id)-BigInt(b.march_id)))
  const winning=win.city_id===first?a:b
  const winnerToken=win.city_id===first?firstToken:secondToken
  const loserToken=win.city_id===first?secondToken:firstToken
  const changed=await winning.request.get(path(win.city_id)+'/guide',{headers:{Authorization:'Bearer '+winnerToken}})
  assert.equal((await changed.json()).data.objective.owned,true)
  const returned=await winning.request.get(path(lose.city_id)+'/marches/'+lose.march_id,{headers:{Authorization:'Bearer '+loserToken}})
  assert.ok(JSON.stringify((await returned.json()).data).includes('target_occupied'))
  await defender.evaluate(()=>syncCity())
  assert.match(defender.url(),new RegExp('city='+owner+'(?:&|#|$)'))
  assert.deepEqual(stamps,[])
  console.log('three browser sessions admitted, one capture, one withdrawal, displaced owner returned to capital')
 }finally{await browser.close()}
}
run().catch(error=>{console.error(error);process.exitCode=1})
