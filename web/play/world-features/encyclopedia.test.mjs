import {readFileSync} from 'node:fs'
import test from 'node:test'
import assert from 'node:assert/strict'
import {entries,search,compareLevel,amount} from './encyclopedia.mjs'

function csv(kind) {
  const url=new URL('../../../docs/design/economy-'+kind+'-v0.1.csv',import.meta.url)
  return readFileSync(url,'utf8').trim().split(/\r?\n/).slice(1).map(line=>line.split(','))
}
test('source tables: every level, resource, population delta and all main levels', t=>{
  const rows=csv('levels'),times=csv('times'),catalog={}
  assert.equal(rows.length,times.length)
  rows.forEach((row,i)=>{
    const code=row[2]
    assert.deepEqual(times[i].slice(1,3),row.slice(2,4))
    const def=catalog[code]??={levels:[]}
    def.levels.push({level:+row[3],population:+row[11],value:+row[13],
      cost:Object.fromEntries(['wood','clay','iron','crop'].map((k,j)=>[k,String(+row[j+5]*1e6)])),
      seconds_by_main:times[i].slice(3).map(Number)})
  })
  const all=entries(catalog)
  rows.forEach((row,i)=>{
    const code=row[2],n=+row[3],e=all.get(code)
    assert.equal(e.name,row[1])
    for(let m=1;m<=20;m++){
      const v=compareLevel(code,e.levels,n,m,2)
      assert.equal(v.standard,+times[i][m+2])
      assert.equal(v.adjusted,v.standard/2)
      assert.equal(v.increase,+row[10])
      assert.equal(v.population,+row[11])
      assert.deepEqual(v.cost,row.slice(5,9))
    }
  })
  t.diagnostic(Object.keys(catalog).length+' codes, '+rows.length+' levels, '+rows.length*20+' times')
})
test('missing data, exact micro amounts, search and isolation',()=>{
  assert.equal(amount('9007199254740993'),'9007199254.740993')
  assert.equal(amount(null),'资料不足')
  const config={wall:{requirements:{main:1},levels:[{level:1,seconds_by_main:[],population:2}]}}
  const all=entries(config,[{name:'枝矛手',code:'for_spear',unit_upkeep_per_hour:'1000000'}])
  config.wall.requirements.main=20
  assert.equal(all.get('wall').requirements.main,1)
  assert.equal(search(all,'兵种','SPEAR')[0].upkeep,'1')
  assert.equal(search(all,'建筑','城墙')[0].code,'wall')
  assert.equal(search(all,'兵种','obs_shield').length,0)
  assert.throws(()=>entries(config,[{code:'wall'}]))
  for(const m of [0,1,21]) assert.equal(compareLevel('wall',config.wall.levels,1,m).standard,null)
  assert.equal(compareLevel('wall',config.wall.levels,2,1),null)
})

import {bookSupplement} from './encyclopedia.mjs'
const troop={code:'obs_shield',name:'岩盾卫',attack:26,defense:42,speed_milli:6000,carry_per_troop:'24000000',base_train_seconds:300}
const base=entries({wall:{levels:[{level:1}]}},[troop])
const extra={catalog_version:'v1',buildings:[{code:'wall',levels:[{level:1,wall_flat_defense:0,wall_defense_permille:30}]}],troops:[troop]}
test('lazy, shared, exact conversions, retained after navigation',async()=>{
  let n=0
  const cache=bookSupplement(base,()=>{n++;return extra})
  assert.equal(n,0)
  const [a,b]=await Promise.all([cache.get(),cache.get()])
  assert.equal(a,b)
  assert.match(a.get('wall').levels.get(1),/30‰.*固定防御 0/)
  assert.match(a.get('obs_shield').text,/速度 6 格.*携带 24.*300 秒/)
  assert.equal(await cache.get(),a)
  assert.equal(n,1)
})
test('version, unknown level and foreign faction reject whole payload',async()=>{
  for(const bad of [{...extra,catalog_version:'v2'},{...extra,buildings:[{code:'wall',levels:[{level:2}]}]},
                    {...extra,troops:[{...troop,code:'for_spear'}]}]){
    await assert.rejects(bookSupplement(base,()=>bad,'v1').get(),/重新加载/)
  }
})
test('only explicit retry can reload and late results cannot survive logout',async()=>{
  let n=0
  const cache=bookSupplement(base,()=>{if(++n===1)throw Error('offline');return extra})
  await assert.rejects(cache.get())
  await assert.rejects(cache.get())
  assert.equal(n,1)
  await cache.get(true)
  assert.equal(n,2)
  const pending=Promise.withResolvers()
  const old=bookSupplement(base,()=>pending.promise)
  const result=old.get()
  old.dispose()
  pending.resolve(extra)
  await assert.rejects(result)
})
