'use strict'
const {test}=require('node:test')
const assert=require('node:assert/strict')
const fs=require('node:fs')
const vm=require('node:vm')

function page(){
  const events={},elements={}
  const listen=(name,fn)=>events[name]=fn
  const ctx=vm.createContext({
    location:{pathname:'/play/',protocol:'http:'},performance:{now:()=>0},
    document:{hidden:false,addEventListener:listen},window:{addEventListener:listen},
    $:id=>elements[id]??={},town:{plots:[],types:[],levels:[]},
    AbortController,AbortSignal,refresh(){},clearTimeout(){},
    setInterval(fn){ctx.tick=fn},setTimeout(fn,delay){ctx.run=fn;ctx.delay=delay}
  })
  const source=fs.readFileSync(__dirname+'/online.js','utf8')
  vm.runInContext(source+'\nthis.session=online',ctx)
  const stock={wood:'999999',clay:'0',iron:'0',crop:'12'}
  const economy={balance:stock,rate_per_hour:{wood:'1',clay:'3600',iron:'3200000000000',crop:'3600'},
    warehouse_capacity:'3200000000000',granary_capacity:'14',population:4}
  const city={id:'4',estimated_at:'2026-12-21T00:00:00Z',buildings:[],active_order:null,economy,projection:{carry:[3599,0,0,0]}}
  ctx.session.path='/cities/4'
  return {ctx,events,city}
}

test('a late city read cannot resurrect a returned march',()=>{
  const {ctx,city}=page()
  const home={...city,id:'4',world_player_id:'7',read_rev:'9007199254740993'}
  ctx.applyCity(home)
  ctx.applyCity({...home,read_rev:'9007199254740992',active_march:{id:'1'}})
  assert.equal(ctx.session.city.active_march,undefined)
  ctx.session.path='/cities/5'
  ctx.applyCity({...home,id:'5',read_rev:'1'})
  ctx.applyCity(home)
  assert.equal(ctx.session.city.id,'5')
})

test('current job only, cleared on completion',()=>{
  const {ctx,city}=page()
  city.buildings=[{id:'101',slot:2,code:'crop',level:0}]
  city.active_order={building_id:'101',finish_at:'2026-12-21T00:02:30Z'}
  ctx.applyCity(city)
  assert.equal(ctx.town.job.due,150000)
  city.active_order=null
  city.buildings[0].level=1
  ctx.applyCity(city)
  assert.equal(ctx.town.job,null)
  assert.equal(ctx.town.levels[1],1)
})

test('resource remainder, capacity, event boundary and pending settlement',()=>{
  const {ctx,city}=page()
  city.projection.next_event='2026-12-21T00:00:03Z'
  ctx.applyCity(city)
  ctx.pollCity()
  assert.equal(ctx.delay,3000)
  const at=ms=>Array.from(ctx.project(ctx.session.base,ms))
  assert.deepEqual(at(999),[999999n,0n,0n,12n])
  assert.deepEqual(at(1000),[1000000n,1n,888888888n,13n])
  assert.deepEqual(at(99999),[1000000n,3n,2666666666n,14n])
  city.pending_events=true
  ctx.applyCity(city)
  assert.deepEqual(at(99999),at(0))
  city.pending_events=false
  delete city.projection.next_event
  ctx.applyCity(city)
  assert.equal(at(3600000000)[2],3200000000000n)
})

test('idle refresh, hidden tab, reconnect, one in-flight read and late response',async()=>{
  const {ctx,city,events}=page()
  ctx.applyCity(city)
  ctx.pollCity()
  let reads=0,release
  ctx.gameAPI=()=>{reads++;return new Promise(resolve=>release=resolve)}
  ctx.performance.now=()=>5000
  ctx.tick()
  assert.equal(ctx.town.stock[0],1)
  assert.equal(reads,0)
  assert.ok(ctx.delay>=30000&&ctx.delay<=31500)
  ctx.document.hidden=true
  await ctx.run()
  assert.equal(reads,0)
  ctx.document.hidden=false
  const first=events.visibilitychange()
  await events.focus()
  assert.equal(reads,1)
  ctx.session.version++
  ctx.town.stock[0]=77
  release(city)
  await first
  assert.equal(ctx.town.stock[0],77)
  const next=events.online()
  assert.equal(reads,2)
  release(city)
  await next
  assert.equal(ctx.town.stock[0],0.999999)
})

test('world speed scales income and active order, stops at the event and resets to normal',()=>{
  const {ctx,city}=page()
  city.play_speed=60
  city.buildings=[{id:'101',slot:2,code:'crop',level:0}]
  city.active_order={building_id:'101',finish_at:'2026-12-21T00:02:00Z'}
  city.projection.next_event=city.active_order.finish_at
  ctx.applyCity(city)
  assert.equal(ctx.town.job.due,2000)
  assert.equal(ctx.project(ctx.session.base,1000)[1],60n)
  assert.equal(ctx.project(ctx.session.base,5000)[1],120n)
  assert.equal(ctx.$('speedUp').disabled,true)
  city.play_speed=1
  ctx.applyCity(city)
  assert.equal(ctx.town.job.due,120000)
  assert.equal(ctx.$('speedDown').disabled,true)
  delete city.play_speed
  ctx.applyCity(city)
  assert.equal(ctx.$('playSpeed').hidden,true)
})

test('speed buttons wait for server confirmation and recover on a lost response',async()=>{
  const {ctx,city}=page()
  city.play_speed=1
  city.id='1'
  ctx.session.path='/cities/1'
  const select=ctx.$('speedValue')
  select.options=[{value:'1'},{value:'2'}]
  select.selectedIndex=0
  ctx.applyCity(city)
  let resolve
  ctx.gameAPI=(path,body)=>{
    assert.equal(path,'/cities/1/play-speed')
    assert.equal(body.speed,2)
    return new Promise(ok=>resolve=ok)
  }
  const pending=ctx.$('speedUp').onclick()
  assert.equal(ctx.session.base.speed,1)
  assert.equal(select.disabled,true)
  resolve({...city,play_speed:2})
  await pending
  assert.equal(select.value,'2')
  assert.equal(select.disabled,false)
  select.selectedIndex=1
  ctx.gameAPI=async()=>{throw Error('timeout')}
  await ctx.$('speedDown').onclick()
  assert.equal(ctx.session.needsSync,true)
  assert.equal(select.value,'2')
  ctx.gameAPI=async()=>city
  await ctx.syncCity()
  assert.equal(select.value,'1')
})
