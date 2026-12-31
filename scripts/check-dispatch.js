'use strict'
const assert=require('node:assert/strict')

module.exports=async function checkDispatch({p,login,a,b,c,own,endpoint,headers,stage}){
 const path=(actor,type='marches')=>endpoint(actor).replace(/marches$/,type)
 const get=async(url,i,status=200)=>{
  const r=await p.request.get(url,{headers:headers(i)})
  assert.equal(r.status(),status,url)
  assert.equal(r.headers()['cache-control'],'private, no-store')
  const data=await r.json()
  return status===200?data.data:data
 }
 const denied=async(type,id)=>{
  const missing=await get(path(c,type)+'/99999999',2,404)
  for(const [actor,user] of [[c,2],[a,2],[own,0]]){
   assert.deepEqual(await get(path(actor,type)+'/'+id,user,404),missing)
  }
  assert.deepEqual(await get(path(a,type).replace(/worlds\/\d+/,'worlds/1')+'/'+id,0,404),missing)
 }
 const text=()=>p.textContent('#dispatchRows')
 const ready=()=>p.waitForFunction(()=>!!dispatchState.rev&&!dispatchState.read)
 const open=async()=>{
  await p.click('#dispatchOpen')
  await ready()
 }
 if(stage==='due'){
  // No worker has run at this instant. Do not infer winners from the timer.
  // Exercise the actual next control against real one-item pages.
  await p.route('**/marches?*',async route=>{
   const url=new URL(route.request().url())
   url.searchParams.set('limit','1')
   await route.continue({url:String(url)})
  },{times:2})
  await open()
  assert.equal(await p.locator('#dispatchRows article').count(),1)
  await p.click('#dispatchNext');await ready()
  assert.equal(await p.locator('#dispatchRows article').count(),1)
  assert.equal(await p.isVisible('#dispatchNext'),false)
  await p.click('#dispatchReload');await ready()
  assert.match(await text(),/结算中/)
  assert.match(await text(),/来袭/)
  assert.doesNotMatch(await text(),/攻方胜|守方胜|归队时间/)
  const url=path(a)
  for(const q of ['?limit=0','?limit=51','?limit=1&limit=1','?cursor=xx','?owner=1','/0','/1?limit=1'])await get(url+q,0,400)
  const first=await get(url+'?limit=1',0)
  assert.ok(first.next_cursor)
  const suffix='?cursor='+first.next_cursor
  const second=await get(url+suffix,0)
  assert.equal(second.items.length,1)
  assert.equal(second.next_cursor,undefined)
  const incoming=[...first.items,...second.items].find(v=>v.kind==='incoming')
  assert.deepEqual(Object.keys(incoming).sort(),['due_at','kind','x','y'])
  assert.equal(incoming.x,b.x);assert.equal(incoming.y,b.y)
  assert.doesNotMatch(await p.textContent('#dispatchRows .incoming'),/盾|矛|人|携带|战利品/)
  await get(path(b)+suffix,1,400)
  await get(path(a,'reports')+suffix,0,400)
  const ownID=[...first.items,...second.items].find(v=>v.kind==='outbound').id
  await denied('marches',ownID)
  await get(path(b)+'/'+ownID,1,404)
  const guide=await get(path(a,'guide'),0)
  assert.doesNotMatch(JSON.stringify(guide),/incoming|march_id|arrival_at|troop_code|attacker|defender/)
  await p.click('#dispatchClose')
  assert.equal(await text(),'')
  // Simulate an old response reaching the UI after switching tabs.
  await p.evaluate(()=>{
   const api=gameAPI
   window.gameAPI=async (url,...args)=>{
    const data=await api(url,...args)
    if(url.includes('/marches?'))await new Promise(r=>window.releaseMoves=r)
    return data
   }
  })
  await p.click('#dispatchOpen')
  await p.waitForFunction(()=>!!window.releaseMoves)
  await p.click('#dispatchReports');await ready()
  await p.evaluate(()=>window.releaseMoves())
  assert.equal(await text(),'')
  assert.match(await p.textContent('#dispatchStatus'),/暂无战报/)
  console.log('overdue without projection, private incoming fields, cursors, ownership, late tab response OK')
  return
 }
 const reports=await get(path(a,'reports'),0)
 assert.equal(reports.items.length,2)
 const ownBattle=reports.items.find(r=>r.role==='attacker')
 const other=await get(path(b,'reports')+'/'+ownBattle.id,1)
 const defense=other.items[0]
 const fields=['id','battle_at','winner','role','attackers','defenders','attacker_loss','defender_loss','loot',
  'formula','attacker_troop','attack_power','defense_power','defender_troops']
 assert.deepEqual(Object.keys(defense).sort(),fields.sort())
 assert.equal(defense.role,'defender')
 assert.deepEqual({...defense,role:'attacker',march_id:ownBattle.march_id},ownBattle)
 await denied('reports',ownBattle.id)
 await get(path(b)+'/'+ownBattle.march_id,1,404)
 const actual=await get(path(a)+'/'+ownBattle.march_id,0)
 assert.equal(actual.items[0].kind,stage==='returning'?'returning':'returned')
 if(stage==='returning'){
  await open()
  assert.match(await text(),/返程/)
  assert.match(await text(),/携带/)
 }else{
  // The first page disagrees with the city once, then the real versions match.
  await p.route('**/marches?*',async route=>{
   const response=await route.fetch()
   const json=await response.json()
   json.data.read_rev='1'
   await route.fulfill({response,json})
  },{times:1})
  await open()
  assert.match(await p.textContent('#dispatchStatus'),/重新同步/)
  assert.equal(await text(),'')
  await p.context().setOffline(true)
  await p.click('#dispatchReports')
  await p.waitForFunction(()=>document.querySelector('#dispatchStatus').textContent.includes('恢复连接'))
  await p.context().setOffline(false)
  await ready()
 }
 await p.click('#dispatchReports');await ready()
 assert.match(await text(),/我方为攻方/)
 assert.match(await text(),/我方为守方/)
 assert.doesNotMatch(await text(),/实收|溢出|库存|保护量/)
 await p.click('#dispatchRows button');await ready()
 if(stage==='returned'){
  assert.match(await text(),/实收/)
  assert.match(await text(),/溢出/)
 }
 await login(p,c,2)
 await open()
 await p.click('#dispatchReports');await ready()
 assert.equal(await text(),'')
 assert.match(await p.textContent('#dispatchStatus'),/暂无战报/)
 console.log(stage,'role projections, private detail, third user, account switch OK')
}
