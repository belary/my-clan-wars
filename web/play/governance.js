'use strict'

let governance
const governanceErrors={
 governance_waiting:'免费切换时间未到。',
 governance_gold_disabled:'金币消费已关闭，可以等待免费切换。',
 insufficient_gold:'金币不足，可以等待免费切换。',
 quote_changed:'价格已变化，请重新确认。',
 balance_changed:'金币余额已变化，请重新确认。',
 request_id_conflict:'方针状态已变化，请重新确认。',
 world_unavailable:'当前世界只可查看方针。'
}

function governanceCityChanged(){
 const state=online.city?.governance
 if(!state)return
 const path=online.path+'/governance'
 const key=['mist.governance.v1',online.world,online.city.world_player_id,online.city.id].join(':')
 if(governance?.key!==key){
  governance={key,path,quote:null,pending:null,busy:false}
  try{governance.pending=JSON.parse(sessionStorage.getItem(key))}catch{}
 }
 $('governanceBar').hidden=false
 $('governanceMode').textContent=state.options.find(option=>option.mode===state.mode)?.name||'未选择'
 if($('governanceDialog').open)governanceRender()
}

function governanceRender(){
 const state=online.city.governance
 const s=governance, q=s.quote, select=$('governanceTarget'), selected=select.value
 const options=state.options.filter(option=>option.mode!==state.mode)
 if(options.length!==select.options.length||options.some((option,i)=>option.mode!==select.options[i].value)){
  select.replaceChildren(...options.map(option=>new Option(option.name,option.mode)))
  if(options.some(option=>option.mode===selected))select.value=selected
 }
 const target=options.find(option=>option.mode===select.value)
 const current=state.options.find(option=>option.mode===state.mode)
 $('governanceEffects').textContent=(current?'将失去 '+current.effect+'。':'')+(target?target.name+' · '+target.effect:'')
 const gameNow=Date.parse(online.city.estimated_at)+(performance.now()-online.base.start)*online.base.speed
 const wait=state.switch_available_at?Math.max(0,Math.ceil((Date.parse(state.switch_available_at)-gameNow)/1000)):0
 const free=wait===0
 let text=free?'可免费'+(current?'切换':'选择')+'。':'距离免费切换还有 '+wait+' 游戏秒。'
 if(q&&!q.open)text='当前世界只可查看方针。'
 else if(!free&&q?.gold_enabled)text+='立即切换 '+q.price+' 金币，余额 '+q.balance+'。'
 if(q?.open)text+='每次切换成功后重新等待 1 游戏小时。'
 $('governanceTerms').textContent=text
 const button=$('governanceConfirm')
 button.dataset.payment=free?'free':'gold'
 button.textContent=free?(current?'免费切换':'免费选择'):'花 '+(q?.price||'1')+' 金币立即切换'
 button.disabled=s.busy||!!s.pending||!target||!q?.open||q.version!==state.version||
  (!free&&(!q.gold_enabled||BigInt(q.balance)<BigInt(q.price)))
 select.disabled=s.busy||!!s.pending||!q?.open
 for(const id of ['governanceCheck','governanceRetry']){
  $(id).hidden=!s.pending
  $(id).disabled=s.busy
 }
}

function governancePending(s,body){
 s.pending=body
 try{
  if(body)sessionStorage.setItem(s.key,JSON.stringify(body))
  else sessionStorage.removeItem(s.key)
 }catch{}
}

async function governanceRefresh(s){
 const city=await gameAPI(online.path)
 if(governance!==s)return
 applyCity(city)
 refresh()
 scheduleSync()
 s.quote=await gameAPI(s.path+'/quote')
}

async function governanceAction(action){
 const s=governance
 if(!s||s.busy)return
 const button=$('governanceConfirm')
 let body=s.pending
 if(action==='submit'){
  if(button.disabled)return
  const state=online.city.governance, q=s.quote
  const paid=button.dataset.payment==='gold'
  body={request_id:crypto.randomUUID(),mode:$('governanceTarget').value,expected_version:state.version,payment:paid?'gold':'free'}
  if(paid)Object.assign(body,{price:q.price,balance:q.balance,quote_version:q.quote_version})
  governancePending(s,body)
 }
 if(!body)return
 s.busy=true
 governanceRender()
 const message=$('governanceMessage')
 try{
  const result=action==='check'
   ? await gameAPI(s.path+'/result?request_id='+encodeURIComponent(body.request_id))
   : await gameAPI(s.path,body)
  governancePending(s,null)
  message.textContent='方针已切换。'+(result.charged==='0'?'本次免费。':'已扣 '+result.charged+' 枚金币。')
  s.quote=null
  if(typeof goldBalance==='function'&&typeof gold!=='undefined'&&gold)void goldBalance().catch(()=>{})
  await governanceRefresh(s).catch(()=>{online.needsSync=true})
 }catch(error){
  if(error.retryable||!error.status){
   message.textContent='结果尚未确认。请查询原请求或重试。'
  }else{
   governancePending(s,null)
   message.textContent=governanceErrors[error.code]||error.message
   s.quote=null
   await governanceRefresh(s).catch(()=>{online.needsSync=true})
  }
 }finally{
  s.busy=false
  if(governance===s)governanceRender()
 }
}

document.addEventListener('DOMContentLoaded',()=>{
 $('governanceOpen').onclick=async()=>{
  const s=governance, dialog=$('governanceDialog')
  if(!s||s.busy)return
  s.quote=null
  s.busy=true
  $('governanceMessage').textContent=s.pending?'有一笔切换结果待确认。':''
  dialog.showModal()
  governanceRender()
  try{await governanceRefresh(s)}
  catch(error){$('governanceMessage').textContent=error.message}
  finally{s.busy=false;if(governance===s)governanceRender()}
 }
 $('governanceTarget').onchange=governanceRender
 $('governanceConfirm').onclick=()=>governanceAction('submit')
 $('governanceCheck').onclick=()=>governanceAction('check')
 $('governanceRetry').onclick=()=>governanceAction('retry')
 setInterval(()=>{if($('governanceDialog').open&&governance)governanceRender()},1000)
})
