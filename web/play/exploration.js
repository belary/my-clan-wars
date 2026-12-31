'use strict'

function explorationConnect(){
 const view=online.guide.exploration
 if(!view)return
 const route=online.path+'/exploration'
 const token=online.token
 const marker=$('explorationMarker'),jump=$('explorationJump'),dialog=$('explorationDialog')
 const detail=$('explorationDetail'),message=$('explorationMessage')
 const start=$('explorationStart'),leave=$('explorationLeave'),recover=$('explorationRecover')
 const names={available:'雾海信号',outbound:'探索中',discovered:'幽灵商船',recovered:'幽灵商船',left:'幽灵商船'}
 let state,receivedAt,speed,reading=false,sending=false,pending=null
 const current=()=>!online.expired&&online.token===token&&online.path+'/exploration'===route
 const onMap=()=>document.querySelector('main').classList.contains('chart')

 function accept(next){
  state=next
  receivedAt=performance.now()
  speed=online.city.play_speed||1
  render()
 }
 function remaining(){
  return Math.max(0,Math.ceil((Date.parse(state.ready_at)-Date.parse(state.server_time)-(performance.now()-receivedAt)*speed)/1000/speed))
 }
 function draw(){
  marker.hidden=true
  jump.hidden=!current()
  if(jump.hidden)return
  const label=state.x===undefined?'查看雾海探索':'定位'+names[state.status]
  jump.title=label
  jump.setAttribute('aria-label',label)
  if(state.x===undefined||!onMap())return
  const {l,t,w,h}=viewBox()
  const x=(state.x+.5)*unit-l,y=(state.y+.5)*unit-t
  if(x<0||x>=w||y<0||y>=h)return
  marker.style.left=x/w*100+'%'
  marker.style.top=y/h*100+'%'
  marker.title=names[state.status]+'（'+state.x+', '+state.y+'）'
  marker.setAttribute('aria-label',marker.title)
  marker.textContent=state.discovery?'船':'雾'
  marker.hidden=false
 }
 function render(){
  draw()
  if(!current()){
   if(dialog.open)dialog.close()
   return
  }
  $('explorationTitle').textContent=names[state.status]||'雾海探索'
  start.hidden=state.status!=='available'
  start.disabled=sending||!state.can_act
  start.textContent=pending?'重试原探索':'前往探索'
  leave.hidden=state.status!=='discovered'
  leave.disabled=sending||!state.can_act||pending?.body.choice==='recover'
  leave.textContent=pending?.body.choice==='leave'?'重试离开':'离开'
  recover.hidden=state.status!=='discovered'
  recover.disabled=sending||!state.can_act||pending?.body.choice==='leave'
  recover.textContent=pending?.body.choice==='recover'?'重试回收补给':'回收补给'
  switch(state.status){
   case 'available':detail.textContent='需要 30 游戏分钟 · 使用独立探索名额';break
   case 'outbound':detail.textContent=remaining()?'预计 '+clockLabel(remaining())+' 后发现':'正在核对发现结果…';break
   case 'discovered':detail.textContent='幽灵商船随潮水漂来。可回收 '+trainingAmount(state.reward.wood)+' 木材、'+trainingAmount(state.reward.crop)+' 粮食，实收受仓容限制。';break
   case 'left':detail.textContent='已离开';break
   case 'recovered':{
    const {received,overflow}=state.result
    detail.textContent='已回收补给 · 实收 '+trainingAmount(received.wood)+' 木材、'+trainingAmount(received.crop)+' 粮食 · 溢出 '+trainingAmount(overflow.wood)+' 木材、'+trainingAmount(overflow.crop)+' 粮食。'
    break
   }
   default:detail.textContent='附近暂无探索信号'
  }
 }
 function refresh(){
  if(reading||!current()||sending)return reading
  reading=gameAPI(route).then(next=>{
   if(current()&&!sending)accept(next)
  }).catch(()=>{
   // A failed refresh leaves the last authorized state in place.
  }).finally(()=>{reading=null})
  return reading
 }
 function open(center){
  if(!current())return
  if(state.x!==undefined)locate(at(state.x,state.y),center)
  message.textContent=''
  render()
  dialog.showModal()
  void refresh()
 }
 marker.onclick=()=>open(false)
 jump.onclick=()=>open(true)
 $('explorationClose').onclick=()=>dialog.close()
 async function send(path,body){
  if(sending||!current()||!state.can_act)return
  if(pending?.path!==path||pending?.body.choice!==body.choice){
   pending={path,body:{request_id:crypto.randomUUID(),...body}}
  }
  sending=true
  message.textContent=''
  render()
  try{
   await gameAPI(pending.path,pending.body)
   pending=null
   if(body.choice==='recover')void syncCity()
  }catch(error){
   if(error.status&&!error.retryable)pending=null
   if(current())message.textContent=pending?'探索结果待确认，可重试原请求。':({
    exploration_resolved:'该发现已处理，正在核对结果。',
    exploration_not_ready:'探索尚未到达发现时刻。',
    exploration_used:'本世界的探索机会已经使用。'
   })[error.code]||error.message
  }finally{
   sending=false
   if(current()){
    if(reading)await reading
    await refresh()
    render()
   }
  }
 }
 start.onclick=()=>send(route,{x:state.x,y:state.y})
 leave.onclick=()=>send(route+'/'+state.id+'/choice',{choice:'leave'})
 recover.onclick=()=>send(route+'/'+state.id+'/choice',{choice:'recover'})
 accept(view)
 const positions=new MutationObserver(draw)
 positions.observe($('townNames'),{childList:true})
 positions.observe(document.querySelector('main'),{attributes:true,attributeFilter:['class']})
 const timer=setInterval(()=>{
  if(!current()){
   render()
   positions.disconnect()
   clearInterval(timer)
   return
  }
  if(document.hidden||(!onMap()&&!dialog.open))return
  if(speed!==(online.city.play_speed||1)||state.status==='outbound'&&remaining()===0)void refresh()
  if(dialog.open&&state.status==='outbound')render()
 },1000)
 online.cityLifetime.signal.addEventListener('abort',()=>{
  positions.disconnect()
  clearInterval(timer)
  marker.hidden=jump.hidden=true
 },{once:true})
}
