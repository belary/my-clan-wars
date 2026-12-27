'use strict'
// Keep private data out of the public chart, persistent storage and hidden tabs.
let dispatchState
function dispatchConnect(city){
 const s=dispatchState={key:marchKey(city),route:'marches',seq:0}
 $('dispatchOpen').disabled=false
 $('dispatchOpen').onclick=()=>{
  $('dispatch').showModal()
  dispatchLoad('marches')
 }
 $('dispatchClose').onclick=()=>{dispatchReset();$('dispatch').close()}
 $('dispatch').onclose=()=>{if(!$('dispatch').open)dispatchReset()}
 $('dispatchMoves').onclick=()=>dispatchLoad('marches')
 $('dispatchReports').onclick=()=>dispatchLoad('reports')
 $('dispatchReload').onclick=()=>dispatchLoad(s.route)
 $('dispatchNext').onclick=()=>{if(s.next&&!s.read)dispatchLoad(s.route,s.next)}
 const resume=()=>{
  if(s!==dispatchState||!$('dispatch').open)return
  if(document.hidden)dispatchReset()
  else if(!s.read)dispatchLoad(s.route)
 }
 document.addEventListener('visibilitychange',resume)
 window.addEventListener('online',resume)
 window.addEventListener('pageshow',e=>{if(e.persisted)resume()})
 window.addEventListener('pagehide',()=>{if(s===dispatchState)dispatchReset()})
}
function dispatchReset(){
 const s=dispatchState
 s.seq++
 s.read?.abort()
 s.read=null
 clearInterval(s.clock)
 s.next=null
 s.rev=null
 $('dispatchRows').replaceChildren()
 $('dispatchNext').hidden=true
 $('dispatchStatus').textContent=''
}
function dispatchChanged(){
 const s=dispatchState
 if(!s)return
 if(!online.token||online.expired||s.key!==marchKey(online.city)){
  dispatchReset()
  $('dispatch').close()
  $('dispatchOpen').disabled=true
 }else if($('dispatch').open&&!document.hidden&&!s.read&&s.rev&&s.rev!==online.city.read_rev){
  dispatchLoad(s.route)
 }
}
async function dispatchLoad(route,cursor=''){
 const s=dispatchState
 if(!$('dispatch').open||document.hidden||online.expired||!online.token||s.key!==marchKey(online.city))return
 dispatchReset()
 const seq=s.seq
 const current=()=>s===dispatchState&&seq===s.seq&&$('dispatch').open&&!document.hidden&&
  !!online.token&&!online.expired&&s.key===marchKey(online.city)
 s.route=route
 const read=s.read=new AbortController()
 const signal=AbortSignal.any([read.signal,AbortSignal.timeout(10000)])
 const status=$('dispatchStatus')
 const moves=route==='marches'
 $('dispatchMoves').setAttribute('aria-pressed',String(moves))
 $('dispatchReports').setAttribute('aria-pressed',String(!moves))
 status.textContent='正在核对城市进度…'
 try{
  // Retry once from the head. Hot cities must not trigger an unbounded read loop.
  for(let attempt=0;attempt<2;attempt++){
   if(attempt){
    cursor=''
    const city=await gameAPI(online.path,null,signal)
    if(!current())return
    applyCity(city)
    refresh()
   }
   const suffix=route.includes('/')?'':'?limit=10'+(cursor?'&cursor='+encodeURIComponent(cursor):'')
   let page
   try{page=await gameAPI(online.path+'/'+route+suffix,null,signal)}
   catch(e){
    if(!current())return
    if(cursor&&(e.code==='feed_changed'||e.code==='invalid_request'))continue
    throw e
   }
   if(!current())return
   if(page.read_rev!==online.city.read_rev)continue
   s.rev=page.read_rev
   s.next=page.next_cursor
   $('dispatchNext').hidden=!s.next
   const hint=page.items.length?'资源顺序为木、黏土、铁、粮。':moves?'暂无外出队伍或来袭。':'暂无战报。'
   status.textContent=(attempt?'城市进度已变化，已重新同步。':'')+hint
   dispatchRender(s,page,current)
   $('dispatch').scrollTop=0
   return
  }
  status.textContent='城市正在结算，请稍后刷新。'
 }catch(e){
  if(current())status.textContent=e.status===404?'记录不可用。':'暂时无法同步，请恢复连接后刷新。'
 }finally{
  if(s.seq===seq)s.read=null
 }
}
function dispatchRender(s,page,current){
 const rows=$('dispatchRows')
 const start=performance.now(),now=Date.parse(page.server_time),speed=online.city.play_speed||1
 const local=t=>new Date(t).toLocaleString('zh-CN',{hour12:false})
 const goods=g=>['wood','clay','iron','crop'].map(k=>trainingAmount(g[k])).join(' / ')
 const timers=[]
 for(const item of page.items){
  const card=document.createElement('article')
  const line=(text,tag='p')=>{
   const el=document.createElement(tag)
   el.textContent=text
   card.append(el)
   return el
  }
  if(item.battle_at){
   const side=item.role==='attacker'?'攻方':'守方'
   const result=item.winner===3?'平局':item.winner===1?'攻方胜':'守方胜'
   line(result+' · 我方为'+side,'strong')
   line('交战时间 '+local(item.battle_at))
   line('攻方参战 '+item.attackers+' 人，损失 '+item.attacker_loss+' 人')
   line('守方参战 '+item.defenders+' 人，损失 '+item.defender_loss+' 人')
   line('战利品 '+goods(item.loot))
   if(item.march_id)line('查看本队去向','button').onclick=()=>dispatchLoad('marches/'+item.march_id)
  }else{
   card.className=item.kind
   const title={incoming:'来袭',outbound:'出征',returning:'返程',returned:'已归队',defeated:'全灭'}[item.kind]
   line(title+' · '+(item.kind==='incoming'?'来自':'目标')+' ('+item.x+', '+item.y+')','strong')
   if(item.kind!=='incoming'){
    const name=training?.options.find(o=>o.code===item.troop_code)?.name||item.troop_code
    line(name+' · '+item.quantity+' 人')
   }
   if(item.received){
    line('归队时间 '+local(item.due_at))
    line('实收 '+goods(item.received))
    line('溢出 '+goods(item.overflow))
   }else if(item.kind==='defeated')line('交战时间 '+local(item.due_at))
   else{
    if(item.cargo)line('携带 '+goods(item.cargo))
    line((item.kind==='returning'?'预计归队 ':'预计到达 ')+local(item.due_at))
    timers.push({el:line(''),due:Date.parse(item.due_at)})
   }
  }
  rows.append(card)
 }
 if(!timers.length)return
 const tick=()=>{
  if(!current()){clearInterval(s.clock);return}
  const at=now+(performance.now()-start)*speed
  let crossed=false
  for(const timer of timers){
   const left=Math.ceil((timer.due-at)/1000)
   timer.el.textContent=left>0?'剩余 '+left+' 秒':'结算中'
   if(left<=0&&!timer.overdue){
    timer.overdue=true
    if(timer.due>now)crossed=true
   }
  }
  // Only the server can determine a result. Reuse the city's bounded poll
  // for already overdue events rather than sending a request every second.
  if(crossed)syncCity()
  if(timers.every(t=>t.overdue))clearInterval(s.clock)
 }
 s.clock=setInterval(tick,1000)
 tick()
}
