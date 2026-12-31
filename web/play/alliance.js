'use strict'

let alliancePanel
const allianceDialog=document.getElementById('allianceDialog')
const allianceStatus={outbound:'去程',stationed:'驻防',wiped:'全灭，待结束补给',returning:'返程',settled:'已结清'}
const allianceDate=at=>new Date(at).toLocaleString('zh-CN',{hour12:false})
const capitalLabel=c=>c.city_name+'（'+c.x+', '+c.y+'）'

function allianceLine(parent,text){
 const p=document.createElement('p')
 p.textContent=text
 parent.append(p)
 return p
}

function allianceButton(parent,label,handler,disabled=false){
 const button=document.createElement('button')
 button.type='button'
 button.textContent=label
 button.disabled=disabled
 button.onclick=handler
 parent.append(button)
}

function allianceMessage(text){$('allianceMessage').textContent=text}

function allianceError(error){
 return {
  march_target_unavailable:'该坐标没有可邀请的同阵营首都。',
  march_protected:'双方均须结束新手保护。',
  march_disabled:'本世界暂停派出援军。',
  march_troops:'可用兵力不足。',
  quote_changed:'派驻条件已变化，请重新预览。',
  request_id_conflict:'联盟或援军状态已变化，请刷新。'
 }[error.code]||error.message
}

async function openAlliance(){
 const path=online.path
 if(alliancePanel?.path!==path){
  const key=['mist.alliance.v1',online.world,online.city.world_player_id,online.city.id].join(':')
  alliancePanel={path,key}
  try{alliancePanel.pending=JSON.parse(sessionStorage.getItem(key))}catch{}
  for(const id of ['allianceX','allianceY','allianceName','allianceTag'])$(id).value=''
 }
 if(!allianceDialog.open)allianceDialog.showModal()
 await refreshAlliance()
}

async function refreshAlliance(){
 const s=alliancePanel
 if(!s||s.busy||s.loading||s.path!==online.path)return
 s.loading=true
 try{
  const [view,teams]=await Promise.all([gameAPI(s.path+'/alliance'),gameAPI(s.path+'/reinforcements')])
  if(alliancePanel!==s)return
  s.view=view
  s.teams=teams
  renderAlliance()
 }catch(error){allianceMessage(allianceError(error))}
 finally{s.loading=false}
}

function renderAlliance(){
 const s=alliancePanel, a=s.view?.current
 $('allianceIdentity').replaceChildren()
 $('allianceInvites').replaceChildren()
 $('reinforcementTeams').replaceChildren()
 $('allianceRetry').hidden=!s.pending
 const busy=s.busy||!!s.pending
 const active=s.teams?.some(t=>t.status!=='settled')
 const identity=$('allianceIdentity')
 if(!a)allianceLine(identity,'尚未加入联盟')
 else{
  allianceLine(identity,a.name+' ['+a.tag+']'+(a.leader?' · 盟主':' · 成员'))
  if(a.partner){
   allianceLine(identity,'盟友 '+capitalLabel(a.partner))
   allianceButton(identity,a.leader?'移除成员':'退出联盟',
    ()=>changeAlliance(a.leader?'remove':'leave',a.id,a.partner.city_id),busy||active)
  }else if(a.leader){
   if(a.invitation){
    allianceLine(identity,'已邀请 '+capitalLabel(a.invitation))
    allianceButton(identity,'取消邀请',()=>changeAlliance('cancel',a.id),busy)
   }
   allianceButton(identity,'解散联盟',()=>changeAlliance('disband',a.id),busy||active)
  }
 }
 for(const invite of s.view?.invitations||[]){
  const item=document.createElement('article')
  allianceLine(item,invite.name+' ['+invite.tag+'] · '+capitalLabel(invite.partner))
  allianceButton(item,'接受邀请',()=>changeAlliance('accept',invite.id,invite.partner.city_id),busy)
  $('allianceInvites').append(item)
 }
 $('allianceInviteForm').hidden=busy||!!a?.partner||!!a&&!a.leader
 $('allianceNameFields').hidden=!!a
 $('allianceInvite').textContent=a?'邀请':'建盟并邀请'
 $('allianceInvite').disabled=!s.target
 const troops=online.city.garrison||[]
 const select=$('reinforcementTroop'), selected=select.value
 if(JSON.stringify(troops.map(t=>t.troop_code))!==JSON.stringify([...select.options].map(o=>o.value))){
  select.replaceChildren(...troops.map(t=>new Option(battleTroopName(t.troop_code),t.troop_code)))
  if(troops.some(t=>t.troop_code===selected))select.value=selected
 }
 $('reinforcementForm').hidden=busy||!a?.partner||active||!troops.length
 $('reinforcementSend').disabled=!s.quote
 for(const team of s.teams||[]){
  const item=document.createElement('article'),own=team.source_city_id===online.city.id
  const remaining=team.status==='settled'?'归队 '+team.remaining:'余兵 '+team.remaining
  const total='派出 '+team.initial+' · '+remaining+' · 阵亡 '+(BigInt(team.initial)-BigInt(team.remaining))
  allianceLine(item,(own?'派出':'接收')+' '+battleTroopName(team.troop_code)+' · '+allianceStatus[team.status])
  allianceLine(item,total+(own&&team.status!=='settled'?' · 每小时供粮 '+trainingAmount(team.food_per_hour):''))
  if(team.status!=='settled'){
   const next=team.status==='outbound'?team.arrival_at:team.status==='returning'?team.return_at:team.leave_at
   const label=team.status==='outbound'?'抵达':team.status==='returning'?'归队':'自动离城'
   const line=allianceLine(item,'')
   line.dataset.aidTime=next
   line.dataset.aidLabel=label
   if(team.status==='stationed'||team.status==='wiped')
    allianceButton(item,own?'撤回':'遣返',()=>allianceWrite('/reinforcements',{action:'recall',alliance_id:team.alliance_id,
     peer_city_id:own?team.target_city_id:team.source_city_id,team_id:team.id}),busy)
  }
  for(const battle of team.battles||[])allianceLine(item,allianceDate(battle.battle_at)+' 协防 · 损失 '+battle.loss+' · 余兵 '+battle.remaining)
  $('reinforcementTeams').append(item)
 }
 renderAllianceTimes()
}

function renderAllianceTimes(){
 if(!allianceDialog.open||!online?.base)return
 const now=Date.parse(online.city.estimated_at)+(performance.now()-online.base.start)*online.base.speed
 for(const line of allianceDialog.querySelectorAll('[data-aid-time]')){
  const seconds=Math.max(0,Math.ceil((Date.parse(line.dataset.aidTime)-now)/1000))
  line.textContent=line.dataset.aidLabel+' '+allianceDate(line.dataset.aidTime)+' · '+(seconds?seconds+' 游戏秒':'等待结算')
 }
}

async function allianceWrite(route,body){
 const s=alliancePanel
 if(s.busy||body&&s.pending)return
 if(body){
  s.pending={route,body:{...body,request_id:crypto.randomUUID()}}
  try{sessionStorage.setItem(s.key,JSON.stringify(s.pending))}catch{}
 }
 if(!s.pending)return
 s.busy=true
 renderAlliance()
 try{
  await gameAPI(s.path+s.pending.route,s.pending.body)
  s.pending=null
  s.quote=null
  s.target=null
  $('reinforcementTerms').textContent=''
  $('allianceTarget').textContent=''
  allianceMessage('已受理。')
  const city=await gameAPI(s.path)
  if(s.path===online.path){applyCity(city);refresh();scheduleSync()}
 }catch(error){
  if(error.status&&!error.retryable)s.pending=null
  allianceMessage(s.pending?'响应未确认，可重试原请求。':allianceError(error))
 }finally{
  if(!s.pending){try{sessionStorage.removeItem(s.key)}catch{}}
  s.busy=false
  renderAlliance()
  await refreshAlliance()
 }
}

function changeAlliance(action,alliance,peer){
 return allianceWrite('/alliance',{action,alliance_id:alliance,peer_city_id:peer})
}

document.addEventListener('DOMContentLoaded',()=>{
$('allianceOpen').onclick=()=>void openAlliance()
$('allianceRefresh').onclick=()=>void refreshAlliance()
$('allianceRetry').onclick=()=>void allianceWrite()
function clearInvite(){
 if(alliancePanel)alliancePanel.target=null
 $('allianceTarget').textContent=''
 $('allianceInvite').disabled=true
}
for(const id of ['allianceX','allianceY'])$(id).oninput=clearInvite
$('allianceLookup').onclick=async()=>{
 const s=alliancePanel,x=$('allianceX'),y=$('allianceY')
 if(!x.reportValidity()||!y.reportValidity())return
 clearInvite()
 const coords={x:x.valueAsNumber,y:y.valueAsNumber}
 try{
  const target=await gameAPI(s.path+'/alliance/capital',coords)
  if(alliancePanel!==s||x.valueAsNumber!==coords.x||y.valueAsNumber!==coords.y)return
  s.target=target
  $('allianceTarget').textContent=capitalLabel(target)
  $('allianceInvite').disabled=false
 }catch(error){allianceMessage(allianceError(error))}
}
$('allianceInvite').onclick=()=>{
 const s=alliancePanel,a=s.view?.current
 if(!s.target)return
 const body={action:a?'invite':'create',alliance_id:a?.id,peer_city_id:s.target.city_id}
 if(!a){
  body.name=$('allianceName').value.trim()
  body.tag=$('allianceTag').value.trim()
  if(!body.name||! /^[A-Za-z0-9][A-Za-z0-9_-]{0,15}$/.test(body.tag)){
   allianceMessage('填写盟名。简称为 1 至 16 个字母、数字、下划线或连字符，并以字母或数字开头。')
   return
  }
 }
 void allianceWrite('/alliance',body)
}

function clearReinforcementQuote(){
 if(alliancePanel)alliancePanel.quote=null
 $('reinforcementTerms').textContent=''
 $('reinforcementSend').disabled=true
}
$('reinforcementTroop').onchange=clearReinforcementQuote
$('reinforcementQuantity').oninput=clearReinforcementQuote
$('reinforcementPreview').onclick=async()=>{
 const s=alliancePanel,a=s.view?.current,quantity=$('reinforcementQuantity')
 if(!a?.partner||!quantity.reportValidity()||! /^[1-9][0-9]*$/.test(quantity.value))return
 clearReinforcementQuote()
 const body={action:'send',alliance_id:a.id,peer_city_id:a.partner.city_id,
  troop_code:$('reinforcementTroop').value,quantity:quantity.value}
 try{
  const q=await gameAPI(s.path+'/reinforcements/preview',body)
  if(alliancePanel!==s||quantity.value!==body.quantity||$('reinforcementTroop').value!==body.troop_code)return
  s.quote={...body,quote:q.quote}
  $('reinforcementTerms').textContent='本城剩 '+q.remaining+' 人 · 单程 '+q.seconds+' 游戏秒 · 每小时供粮 '+trainingAmount(q.food_per_hour)+
   '，按出发人数算到归队。抵达 '+allianceDate(q.arrival_at)+'，自动离城 '+allianceDate(q.leave_at)+'，预计归队 '+allianceDate(q.return_at)+'。'
  $('reinforcementSend').disabled=false
 }catch(error){allianceMessage(allianceError(error))}
}
$('reinforcementSend').onclick=()=>{if(alliancePanel.quote)void allianceWrite('/reinforcements',alliancePanel.quote)}
let allianceTimer
allianceDialog.addEventListener('close',()=>{clearInterval(allianceTimer);allianceTimer=null})
$('allianceOpen').addEventListener('click',()=>{
 if(allianceTimer)return
 let ticks=0
 allianceTimer=setInterval(()=>{
  if(!allianceDialog.open)return
  renderAllianceTimes()
  if(++ticks%5===0)void refreshAlliance()
 },1000)
})
})
