'use strict'

let settlement

function settlementCurrent(s){
 return settlement===s&&online.path===s.path&&!online.expired&&!online.switching
}

function renderCitySwitch(){
 const select=$('citySwitch'),cities=online.guide.cities||[]
 select.replaceChildren(...cities.map(c=>new Option((c.capital?'首都 · ':'')+c.name,c.id)))
 select.value=online.city.id
 select.hidden=cities.length<2
 $('activeTown').hidden=!select.hidden
 select.onchange=()=>void switchCity(select.value)
}

function settlementMapSelection(){
 const s=settlement
 const candidate=s?.capital&&online.guide.cells.find(c=>c.foundable&&c.x===focusCell?.x&&c.y===focusCell?.y)
 $('settlementMap').hidden=!candidate||!!s?.view?.has_branch||s?.view?.next_strategic_slot===0||!!s?.view?.season_closed
 $('settlementMap').textContent=s?.view&&!s.view.residence?'行宫 1 级解锁拓荒':'可拓荒'
}

function settlementConnect(){
 const capital=online.guide.cities?.find(c=>c.capital)
 const s=settlement={path:online.path,capital:capital?.id===online.city.id,capitalID:capital?.id,
  key:['mist.settlement.v1',online.world,online.city.world_player_id,online.city.id].join(':')}
 try{s.pending=JSON.parse(sessionStorage.getItem(s.key))}catch{}
 renderCitySwitch()
 $('settlementOpen').hidden=!capital
 $('settlementOpen').textContent=s.capital?'行宫 · 拓荒':'返回首都'
 $('settlementOpen').onclick=()=>s.capital?openSettlement():switchCity(s.capitalID)
 $('allianceOpen').hidden=!s.capital
 $('settlementClose').onclick=()=>$('settlementDialog').close()
 $('settlementChoose').onclick=()=>{
  $('settlementDialog').close()
  $('worldTab').click()
 }
 $('settlementSend').onclick=()=>void submitSettlement(s)
 $('settlementEnter').onclick=()=>{
  $('settlementDialog').close()
  if(s.view?.branch_id)void switchCity(s.view.branch_id)
 }
 $('settlementMap').onclick=()=>openSettlement({x:focusCell.x,y:focusCell.y})
 const selection=new MutationObserver(settlementMapSelection)
 selection.observe($('landPosition'),{childList:true})
 settlementMapSelection()
 const timer=setInterval(()=>{
  if(!settlementCurrent(s)||!s.capital||document.hidden)return
  const trip=s.view?.expedition
  if(trip&&(trip.status===0||trip.status===1)){
   renderSettlement(s)
   if(settlementRemaining(s)===0)void readSettlement(s)
  }else if($('settlementDialog').open&&!s.quote&&!s.busy&&(++s.ticks%3===0))void readSettlement(s)
 },1000)
 s.ticks=0
 online.cityLifetime.signal.addEventListener('abort',()=>{
  selection.disconnect()
  clearInterval(timer)
 },{once:true})
 if(s.capital)void readSettlement(s)
}

function settlementRemaining(s){
 const {expedition:trip,server_time:server}=s.view
 const speed=online.city.play_speed||1
 const elapsed=(performance.now()-s.readAt)*speed
 const due=Date.parse(trip.status===0?trip.arrival_at:trip.return_at)
 return Math.max(0,Math.ceil((due-Date.parse(server)-elapsed)/1000/speed))
}

function renderSettlement(s){
 if(!settlementCurrent(s))return
 const v=s.view,trip=v?.expedition
 const ready=v?.residence&&!v.has_branch&&!v.season_closed&&v.next_strategic_slot!==0&&(!trip||trip.status>=2)
 let message='正在查询行宫…'
 if(v)message=ready?'选择一块空草地，木、泥、铁、粮各需 300。世界首座分城会成为争夺城。':'需要首都行宫 1 级。'
 if(v?.season_closed)message='赛季已结束，拓荒已关闭。'
 else if(v?.next_strategic_slot===0)message='三座战略城均已建成，可前往地图攻城。'
 else if(ready&&v.next_strategic_slot)message='选择空草地拓荒，木、泥、铁、粮各需 300。当前下一席为第 '+v.next_strategic_slot+' 座战略城，以抵达时为准。'
 if(ready&&!online.guide.cells.some(c=>c.foundable))message='视野内没有可拓荒的空草地。'
 if(trip){
  const pos='（'+trip.x+'，'+trip.y+'）'
  if(trip.status===0||trip.status===1){
   const label=trip.status===0?'拓荒队去程':'地块已不可建，拓荒队返程'
   const remaining=settlementRemaining(s)
   message=label+pos+' · '+(remaining?clockLabel(remaining):'结算中')
  }else if(trip.status===2&&v.has_branch)message=trip.new_city_id===v.branch_id?'分城已建立'+pos:'当前已拥有分城。'
  else if(trip.return_result){
   message='拓荒队已归队'+pos+'。实收 '+trainingCosts(trip.return_result.received)+
    '，溢出 '+trainingCosts(trip.return_result.overflow)+'（木 / 泥 / 铁 / 粮）。'
  }
 }else if(v?.has_branch)message='已拥有一座分城。'
 $('settlementStatus').textContent=message
 $('settlementChoose').hidden=!ready||!!s.quote||!!s.pending
 $('settlementSend').hidden=!s.quote&&!s.pending
 $('settlementSend').textContent=s.pending?'重试原请求':'确认出发'
 $('settlementSend').disabled=!!s.busy
 $('settlementEnter').hidden=!v?.branch_id
 settlementMapSelection()
}

async function readSettlement(s){
 if(s.reading||s.busy||!settlementCurrent(s))return
 s.reading=true
 try{
  const view=await gameAPI(s.path+'/settlement')
  if(!settlementCurrent(s))return
  s.view=view
  s.readAt=performance.now()
  const known=online.guide.cities.find(c=>!c.capital)?.id
  if(view.branch_id!==known){
   const guide=await gameAPI(s.path+'/guide')
   if(!settlementCurrent(s))return
   online.guide=guide
   renderCitySwitch()
   if(land.length)refreshOnlineMap(false)
  }
  renderSettlement(s)
 }catch(error){
  if(settlementCurrent(s)&&$('settlementDialog').open)$('settlementMessage').textContent=error.message
 }finally{s.reading=false}
}

async function openSettlement(target){
 const s=settlement
 if(!s?.capital||!settlementCurrent(s)||s.busy)return
 s.quote=null
 $('settlementTerms').textContent=''
 $('settlementMessage').textContent=s.pending?'出发结果待确认，可重试原请求。':''
 renderSettlement(s)
 $('settlementDialog').showModal()
 if(!target||s.pending){
  void readSettlement(s)
  return
 }
 s.busy=true
 try{
  const q=await gameAPI(s.path+'/settlement/preview',target)
  if(!settlementCurrent(s)||!$('settlementDialog').open)return
  s.quote=target
  const time=at=>new Date(at).toISOString().slice(11,19)
  $('settlementTerms').textContent='目标（'+q.x+'，'+q.y+'）。消耗 '+trainingCosts(q.cost)+
   '，扣除后 '+trainingCosts(q.balance_after)+'（木 / 泥 / 铁 / 粮）。游戏时间 '+time(q.arrival_at)+
   ' 抵达，失败时 '+time(q.return_at)+' 归队，超过仓容的物资溢出。'
 }catch(error){if(settlementCurrent(s))$('settlementMessage').textContent=error.message}
 finally{s.busy=false;if(settlementCurrent(s))renderSettlement(s)}
}

async function submitSettlement(s){
 if(!settlementCurrent(s)||s.busy||(!s.pending&&!s.quote))return
 const body=s.pending||{request_id:crypto.randomUUID(),...s.quote}
 s.busy=true
 s.pending=body
 try{sessionStorage.setItem(s.key,JSON.stringify(body))}catch{}
 const clear=()=>{
  s.pending=s.quote=null
  try{sessionStorage.removeItem(s.key)}catch{}
 }
 renderSettlement(s)
 try{
  await gameAPI(s.path+'/settlement',body)
  clear()
  $('settlementTerms').textContent=''
  $('settlementMessage').textContent='已派出拓荒队。'
  void syncCity()
 }catch(error){
  if(error.status&&!error.retryable)clear()
  $('settlementMessage').textContent=s.pending?'出发结果待确认，请重试原请求。':error.message
 }finally{
  s.busy=false
  await readSettlement(s)
  if(settlementCurrent(s))renderSettlement(s)
 }
}
