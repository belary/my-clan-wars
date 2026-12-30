import test from 'node:test'
import assert from 'node:assert/strict'
import {noticeSession} from './notices.mjs'

const item = i => ({kind:'lord_joined', notice_key:'k'+i, lord_name:'人'+i, joined_date:'2028-02-29'})
const page = (start = 0, size = 0, more = false) => ({
  mode:start ? 'delta':'history', next_cursor:'c'+(start+size),
  items:Array.from({length:size},(_,i)=>item(start+i)), has_more:more
})
function fixture(queue,blocked = false) {
  const view = {requests:[], timers:new Set()}
  view.s = noticeSession({
    read(cursor) {
      view.requests.push(cursor)
      const next = queue.shift()
      if (next instanceof Error) throw next
      return next
    },
    blocked:()=>blocked,
    render(items,count,msg){Object.assign(view,{items,count,msg})},
    clock:{
      clearTimeout(id){view.timers.delete(id)},
      setTimeout(fn,ms){view.delay=ms;view.timers.add(fn);return fn}
    }
  })
  return view
}
test('silent history, three pages per cycle, latest twenty',async()=>{
  const v=fixture([page(),page(1,20,true),page(21,20,true),page(41,20,true),page(61,5)])
  await v.s.refresh()
  assert.equal(v.msg,'')
  await v.s.refresh()
  assert.equal(v.count,60)
  assert.match(v.msg,/60 位/)
  await v.s.refresh()
  assert.equal(v.items.length,20)
  assert.equal(v.items.at(-1).notice_key,'k46')
  assert.equal(v.count,65)
  assert.equal(v.timers.size,1)
})
test('retain cursor on failure and invalid date, suppress banner during commands',async()=>{
  const bad=page(21,1)
  bad.items[0].joined_date='2027-02-29'
  const v=fixture([page(),page(1,20,true),Error(),bad,page(21,1),page(21,1)],true)
  for(let i=0;i<5;i++) await v.s.refresh()
  assert.deepEqual(v.requests,['','c0','c21','c21','c21','c22'])
  assert.equal(v.count,21)
  assert.equal(v.msg,'')
})
test('offline, reconnect, late replies and logout',async()=>{
  const late=Promise.withResolvers()
  const v=fixture([late.promise,page(0,2),Object.assign(Error(),{status:403})])
  const first=v.s.refresh()
  await v.s.refresh()
  assert.equal(v.requests.length,1)
  v.s.availability(true,false)
  await v.s.availability(true,true)
  late.resolve(page(0,5))
  await first
  assert.equal(v.items.length,2)
  await v.s.refresh()
  assert.equal(v.items.length,0)
  assert.equal(v.timers.size,0)
})
test('one silent reset then stop on incompatible keys',async()=>{
  const reset=Object.assign(Error(),{error_code:'notice_cursor_reset'})
  const v=fixture([page(),reset,page(),reset])
  for(let i=0;i<4;i++) await v.s.refresh()
  assert.deepEqual(v.requests,['','c0','','c0'])
  assert.equal(v.timers.size,0)
})
test('retry at 30, 60, 120 seconds then suspend in background',async()=>{
  const v=fixture([Error(),Error(),Error(),Error(),page()])
  for(const ms of [30000,60000,120000,120000]){
    await v.s.refresh()
    assert.equal(v.delay,ms)
    assert.equal(v.timers.size,1)
  }
  v.s.availability(false,true)
  assert.equal(v.timers.size,0)
  await v.s.availability(true,true)
  assert.equal(v.delay,30000)
  v.s.dispose()
  assert.equal(v.timers.size,0)
})
test('dispose ignores previous account response even when transport ignores abort',async()=>{
  const late=Promise.withResolvers()
  const v=fixture([page(0,2),late.promise])
  await v.s.refresh()
  const pending=v.s.refresh()
  v.s.dispose()
  late.resolve(page(3,1))
  await pending
  assert.equal(v.items.length,0)
  assert.equal(v.timers.size,0)
})
test('stalled transport times out, retries same cursor and ignores late success',async()=>{
  const late=Promise.withResolvers()
  const v=fixture([page(),late.promise,page(1,1)])
  await v.s.refresh()
  const pending=v.s.refresh()
  assert.equal(v.delay,10000)
  ;[...v.timers][0]()
  await pending
  assert.equal(v.delay,30000)
  await v.s.refresh()
  late.resolve(page(1,5))
  assert.deepEqual(v.requests,['','c0','c0'])
  assert.equal(v.items.length,1)
  assert.equal(v.timers.size,1)
})
