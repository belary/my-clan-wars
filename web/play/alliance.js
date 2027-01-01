'use strict'

let alliancePanel
const allianceDialog=document.getElementById('allianceDialog')
const allianceStatus={outbound:'去程',stationed:'驻防',wiped:'全灭，待结束补给',target_occupied:'目标已易主，停止协防',returning:'返程',settled:'已结清'}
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
  insufficient_troops:'可用兵力不足。',
  defense_window:'驻防时间已无法覆盖本波来袭，请重新预览。',
  quote_changed:'派驻条件已变化，请重新预览。',
  request_id_conflict:'联盟或援军状态已变化，请刷新。'
 }[error.code]||error.message
}

const defenseCoverageLabel=status=>({
 covered:'预计可参战',late:'抵达太晚',left:'届时已离城',wiped:'已无可战兵力',occupied:'名额已用于另一城'
})[status]||''

async function openDefenseResponse(request){
 const capital=online.guide.cities?.find(city=>city.capital)
 if(!capital)return
 if(online.city.id!==capital.id)await switchCity(capital.id)
 if(online.city.id!==capital.id||online.expired)return
 await openAlliance()
 const s=alliancePanel
 if(s?.path===online.path&&settlement?.capital&&!request.coverage)chooseDefenseResponse(s,request)
}

function chooseDefenseResponse(s,request){
 if(s.busy||s.pending||!Array.from($('reinforcementDestination').options).some(option=>option.value===request.city_id))return
 s.defense=request
 $('reinforcementDestination').value=request.city_id
 clearReinforcementQuote()
 renderAllianceDefense(s)
 $('reinforcementQuantity').focus()
}

function renderAllianceDefense(s){
 const root=$('defenseRequests')
 const requests=dispatchState?.defensePage?.requests||[]
 const key=JSON.stringify([requests,s.busy,!!s.pending,s.view?.current?.id,settlement?.capital,online.city.garrison?.length])
 if(s.defenseRender!==key){
  s.defenseRender=key
  root.replaceChildren(...requests.map(request=>{
   const card=document.createElement('article')
   allianceLine(card,(request.own?'已求援':request.lord+' 求援')+' · '+capitalLabel(request)+' · '+allianceDate(request.due_at)+
    (request.siege?' 攻城':' 来袭')+(request.coverage?' · '+defenseCoverageLabel(request.coverage):''))
   if(!request.own&&settlement?.capital&&!request.coverage){
    if(!online.city.garrison?.length)allianceLine(card,'首都没有可派兵力。')
    else allianceButton(card,'按求援派援',()=>chooseDefenseResponse(s,request),s.busy||!!s.pending||!s.view?.current)
   }
   return card
  }))
 }
 const label=$('defenseResponseLabel')
 label.hidden=$('defenseFreeSend').hidden=!s.defense
 if(s.defense)label.textContent='响应 '+capitalLabel(s.defense)+' · '+allianceDate(s.defense.due_at)
 if(s.defense&&!requests.some(request=>request.version===s.defense.version)){
  label.textContent+=' · 求援已结束，请重新选择。'
  clearReinforcementQuote()
 }
}

async function openAlliance(){
 const path=online.path
 if(alliancePanel?.path!==path){
  const key=['mist.alliance.v1',online.world,online.city.world_player_id,online.city.id].join(':')
  alliancePanel={path,key}
  clearOperationTarget(alliancePanel)
  try{alliancePanel.pending=JSON.parse(sessionStorage.getItem(key))}catch{}
  for(const id of ['allianceX','allianceY','allianceName','allianceTag'])$(id).value=''
 }
 if(!allianceDialog.open){
  allianceDialog.showModal()
  let ticks=0
  allianceTimer=setInterval(()=>{
   if(!allianceDialog.open)return
   renderAllianceTimes()
   if(++ticks%5===0)void refreshAlliance()
  },1000)
 }
 await refreshAlliance()
}

async function refreshAlliance(){
 const s=alliancePanel
 if(!s||s.busy||s.loading||s.path!==online.path)return
 s.loading=true
 try{
  const [view,teams,operations]=await Promise.all([gameAPI(s.path+'/alliance'),gameAPI(s.path+'/reinforcements'),gameAPI(s.path+'/alliance/plans')])
  if(alliancePanel!==s)return
  s.view=view
  s.teams=teams
  s.operations=operations
  renderAlliance()
 }catch(error){allianceMessage(allianceError(error))}
 finally{s.loading=false}
}

function clearReinforcementQuote(){
 if(alliancePanel)alliancePanel.quote=null
 $('reinforcementTerms').textContent=''
 $('reinforcementSend').disabled=true
}

function renderAlliance(){
 const s=alliancePanel, a=s.view?.current
 $('allianceIdentity').replaceChildren()
 $('allianceInvites').replaceChildren()
 $('reinforcementTeams').replaceChildren()
 $('allianceRetry').hidden=!s.pending
 const busy=s.busy||!!s.pending
 const capital=settlement?.capital
 renderOperations(s,busy,capital)
 const active=s.teams?.some(t=>t.status!=='settled')
 const identity=$('allianceIdentity')
 if(!a)allianceLine(identity,'尚未加入联盟')
 else{
  allianceLine(identity,a.name+' ['+a.tag+']'+(a.leader?' · 盟主':' · 成员'))
  if(a.partner){
   allianceLine(identity,'盟友 '+capitalLabel(a.partner))
   if(capital)allianceButton(identity,a.leader?'移除成员':'退出联盟',
    ()=>changeAlliance(a.leader?'remove':'leave',a.id,a.partner.city_id),busy||active)
  }else if(a.leader){
   if(a.invitation){
    allianceLine(identity,'已邀请 '+capitalLabel(a.invitation))
    allianceButton(identity,'取消邀请',()=>changeAlliance('cancel',a.id),busy)
   }
   if(capital)allianceButton(identity,'解散联盟',()=>changeAlliance('disband',a.id),busy||active)
  }
 }
 for(const invite of s.view?.invitations||[]){
  const item=document.createElement('article')
  allianceLine(item,invite.name+' ['+invite.tag+'] · '+capitalLabel(invite.partner))
  if(capital)allianceButton(item,'接受邀请',()=>changeAlliance('accept',invite.id,invite.partner.city_id),busy)
  $('allianceInvites').append(item)
 }
 $('allianceInviteForm').hidden=!capital||busy||!!a?.partner||!!a&&!a.leader
 $('allianceNameFields').hidden=!!a
 $('allianceInvite').textContent=a?'邀请':'建盟并邀请'
 $('allianceInvite').disabled=!s.target
 const targets=s.operations?.aid_targets||[]
 const destination=$('reinforcementDestination')
 if(JSON.stringify(targets.map(c=>c.city_id))!==JSON.stringify([...destination.options].map(o=>o.value))){
  const chosen=destination.value
  destination.replaceChildren(...targets.map(c=>new Option(capitalLabel(c),c.city_id)))
  if(targets.some(c=>c.city_id===chosen))destination.value=chosen
  clearReinforcementQuote()
 }
 const troops=online.city.garrison||[]
 const select=$('reinforcementTroop'), selected=select.value
 if(JSON.stringify(troops.map(t=>t.troop_code))!==JSON.stringify([...select.options].map(o=>o.value))){
  select.replaceChildren(...troops.map(t=>new Option(battleTroopName(t.troop_code),t.troop_code)))
  if(troops.some(t=>t.troop_code===selected))select.value=selected
 }
 $('reinforcementForm').hidden=!capital||busy||!targets.length||active||!troops.length
 $('reinforcementSend').disabled=!s.quote
 renderAllianceDefense(s)
 for(const team of s.teams||[]){
  const item=document.createElement('article'),own=team.sent_by_me
  const remaining=team.status==='settled'?'归队 '+team.remaining:'余兵 '+team.remaining
  const total='派出 '+team.initial+' · '+remaining+' · 阵亡 '+(BigInt(team.initial)-BigInt(team.remaining))
  allianceLine(item,(own?'派出':'接收')+' '+battleTroopName(team.troop_code)+' · '+allianceStatus[team.status]+' · 接收城 '+team.target_name)
  allianceLine(item,total+(own&&team.status!=='settled'?' · 每小时供粮 '+trainingAmount(team.food_per_hour):''))
  if(team.status!=='settled'){
   const returning=team.status==='returning'||team.status==='target_occupied'
   const next=team.status==='outbound'?team.arrival_at:returning?team.return_at:team.leave_at
   const label=team.status==='outbound'?'抵达':returning?'归队':'自动离城'
   const line=allianceLine(item,'')
   line.dataset.aidTime=next
   line.dataset.aidLabel=label
   if((team.status==='stationed'||team.status==='wiped')&&online.city.id===(own?team.source_city_id:team.target_city_id))
    allianceButton(item,own?'撤回':'遣返',()=>allianceWrite('/reinforcements',{action:'recall',alliance_id:team.alliance_id,
     peer_city_id:own?team.target_city_id:team.source_city_id,team_id:team.id}),busy)
  }
  for(const battle of team.battles||[])allianceLine(item,allianceDate(battle.battle_at)+' 协防 · 损失 '+battle.loss+' · 余兵 '+battle.remaining)
  $('reinforcementTeams').append(item)
 }
 renderAllianceTimes()
}

const operationModes={attack:'普通攻击',raid:'袭掠',siege:'攻城'}
const operationStatus={
 ready:'未出发',missed:'已错过',outbound:'去程',returning:'返程',settled:'已结清',
 cancelled:'已取消',target_occupied:'目标已易主'
}

function renderOperations(s,busy,capital){
 const view=s.operations
 $('operationsPanel').hidden=!view?.partner_id
 $('operationForm').hidden=!capital
 $('operationLookup').disabled=busy
 $('operationPublish').disabled=busy
 const strategic=(online.guide.season?.cities||[]).filter(city=>city.city_id&&!city.owned&&!view?.aid_targets?.some(target=>target.city_id===city.city_id))
 const picker=$('operationStrategic')
 $('operationStrategicPicker').hidden=strategic.length===0
 const options=strategic.map(city=>[city.title,city.x+','+city.y])
 if(JSON.stringify(options)!==s.strategicOptions){
  s.strategicOptions=JSON.stringify(options)
  picker.replaceChildren(new Option('按坐标选择',''),...options.map(([label,value])=>new Option(label,value)))
 }
 const list=$('operationPlans')
 list.replaceChildren()
 if(!view?.partner_id)return
 for(const plan of view.plans){
  const item=document.createElement('article')
  allianceLine(item,operationCityLabel(plan.target)+' · 当前城主 '+plan.target.lord+(operationStatus[plan.status]?' · '+operationStatus[plan.status]:''))
  for(const wave of plan.waves){
   const own=wave.member_id===view.member_id
   allianceLine(item,(own?'本人':'盟友')+' · '+operationModes[wave.mode]+' · '+operationStatus[wave.status]+' · 计划 '+allianceDate(wave.planned_arrival_at))
   if(wave.march_id){
    allianceLine(item,capitalLabel(wave.source)+' · '+wave.troops.map(t=>battleTroopName(t.troop_code)+' '+t.quantity).join('、'))
    if(wave.result)
     allianceLine(item,(wave.occupied?'攻占成功':({1:'胜利',2:'失败',3:'平局'})[wave.result])+
      ' · 战损 '+wave.loss+' · 实到 '+allianceDate(wave.arrival_at))
    if(wave.withdrawal)
     allianceLine(item,({target_occupied:'目标易主',source_occupied:'出发城失守',siege_unavailable:'攻城条件变化'})[wave.withdrawal]+' · 未战返程')
    if(wave.status==='returning')allianceLine(item,'预计归队 '+allianceDate(wave.return_at))
    const lostSource=!online.guide.cities?.some(city=>city.id===wave.source.city_id)
    if(own&&wave.own_report_id&&(wave.source.city_id===online.city.id||capital&&lostSource))
     allianceButton(item,'查看本人战报',()=>{
      allianceDialog.close()
      $('dispatch').showModal()
      void dispatchLoad('reports/'+wave.own_report_id)
     },busy)
   }
   if(wave.status==='outbound'){
    const line=allianceLine(item,'')
    line.dataset.aidTime=wave.arrival_at
    line.dataset.aidLabel='实际抵达'
   }
   if(own&&wave.status==='ready'){
    if(wave.mode==='siege'&&!capital)allianceLine(item,'攻城请切换到首都。')
    else allianceButton(item,'从本城出征',()=>{
     allianceDialog.close()
     const other=plan.waves.find(item=>item!==wave)
     march.openTarget(plan.target.x,plan.target.y,wave.mode,{id:plan.id,otherAt:other?.arrival_at||other?.planned_arrival_at,
      plannedBefore:Date.parse(wave.planned_arrival_at)<Date.parse(other?.planned_arrival_at)})
    },busy||!!march?.pending)
   }
  }
  const support=view.aid_targets?.find(target=>target.strategic&&target.city_id===plan.target.city_id)
  if(support){
   if(capital&&!s.teams?.some(team=>team.status!=='settled')&&online.city.garrison?.length)
    allianceButton(item,'派援军',()=>{
     $('reinforcementDestination').value=support.city_id
     clearReinforcementQuote()
     $('reinforcementDestination').focus()
    },busy)
   allianceButton(item,'市场补给',()=>{
    allianceDialog.close()
    openMarket(marketPanel,support)
   },busy)
  }
  if(capital&&plan.creator_id===view.member_id&&plan.status==='open')
   allianceButton(item,'取消未出发波次',()=>allianceWrite('/alliance/plans',{action:'cancel',alliance_id:view.alliance_id,plan_id:plan.id}),busy)
  list.append(item)
 }
}

function operationCityLabel(target){
 return (target.strategic_title?target.strategic_title+' · ':'')+capitalLabel(target)
}

function clearOperationTarget(s){
 if(s)s.operationTarget=null
 $('operationTarget').textContent=''
 $('operationWaves').hidden=true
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
  const isPlan=s.pending.route==='/alliance/plans'
  const isResponse=!!s.pending.body.defense_version
  await gameAPI(s.path+s.pending.route,s.pending.body)
  if(isPlan)clearOperationTarget(s)
  if(isResponse)s.defense=null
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
for(const id of ['operationX','operationY'])$(id).oninput=()=>clearOperationTarget(alliancePanel)
$('operationStrategic').onchange=()=>{
 const value=$('operationStrategic').value
 if(!value)return
 const [x,y]=value.split(',')
 $('operationX').value=x
 $('operationY').value=y
 $('operationLookup').click()
}
$('operationLookup').onclick=async()=>{
 const s=alliancePanel
 if(!s||s.busy)return
 const x=$('operationX').value,y=$('operationY').value
 clearOperationTarget(s)
 try{
  const target=await gameAPI(s.path+'/alliance/plans/target?'+new URLSearchParams({x,y}))
  if(s!==alliancePanel||x!==$('operationX').value||y!==$('operationY').value)return
  s.operationTarget=target
  $('operationTarget').textContent=operationCityLabel(target)+' · '+target.lord+
   (target.siege_protected_until?' · 攻城保护至 '+allianceDate(target.siege_protected_until):'')
  for(const id of ['operationOwn','operationPartner'])
   $(id).replaceChildren(...Object.entries(operationModes).filter(([mode])=>mode!=='siege'||target.siege).map(([mode,label])=>new Option(label,mode)))
  $('operationWaves').hidden=false
 }catch(error){allianceMessage(allianceError(error))}
}
$('operationForm').onsubmit=e=>{
 e.preventDefault()
 const s=alliancePanel, target=s?.operationTarget, view=s?.operations
 if(!target||!view?.partner_id)return
 const own=new Date($('operationOwnAt').value), partner=new Date($('operationPartnerAt').value)
 if(!Number.isFinite(+own)||!Number.isFinite(+partner))return allianceMessage('请填写两波计划抵达时间。')
 void allianceWrite('/alliance/plans',{action:'create',alliance_id:view.alliance_id,partner_id:view.partner_id,
  target_city_id:target.city_id,target_version:target.target_version,own_mode:$('operationOwn').value,
  partner_mode:$('operationPartner').value,own_arrival:own.toISOString(),partner_arrival:partner.toISOString()})
}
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

$('reinforcementTroop').onchange=clearReinforcementQuote
$('reinforcementDestination').onchange=()=>{
 alliancePanel.defense=null
 clearReinforcementQuote()
 renderAllianceDefense(alliancePanel)
}
$('defenseFreeSend').onclick=()=>$('reinforcementDestination').onchange()
$('reinforcementQuantity').oninput=clearReinforcementQuote
$('reinforcementPreview').onclick=async()=>{
 const s=alliancePanel,a=s.view?.current,quantity=$('reinforcementQuantity')
 if(!a?.partner||!quantity.reportValidity()||! /^[1-9][0-9]*$/.test(quantity.value))return
 clearReinforcementQuote()
 const body={action:'send',alliance_id:a.id,peer_city_id:$('reinforcementDestination').value,
  troop_code:$('reinforcementTroop').value,quantity:quantity.value}
 if(s.defense)body.defense_version=s.defense.version
 try{
  const q=await gameAPI(s.path+'/reinforcements/preview',body)
  if(alliancePanel!==s||quantity.value!==body.quantity||$('reinforcementTroop').value!==body.troop_code||
   $('reinforcementDestination').value!==body.peer_city_id||s.defense?.version!==body.defense_version)return
  s.quote=q.quote?{...body,quote:q.quote}:null
  $('reinforcementTerms').textContent='本城剩 '+q.remaining+' 人 · 单程 '+q.seconds+' 游戏秒 · 每小时供粮 '+trainingAmount(q.food_per_hour)+
   '，按出发人数算到归队。抵达 '+allianceDate(q.arrival_at)+'，自动离城 '+allianceDate(q.leave_at)+'，预计归队 '+allianceDate(q.return_at)+'。'
  if(q.defense_due_at){
   const seconds=(Date.parse(q.defense_due_at)-Date.parse(q.arrival_at))/1000
   $('reinforcementTerms').textContent+=' '+(seconds===0?'预计同秒抵达':seconds>0?'提前 '+seconds+' 秒':'晚 '+(-seconds)+' 秒')+
    ' · '+defenseCoverageLabel(q.coverage)+'。'
  }
  $('reinforcementSend').disabled=!s.quote
 }catch(error){allianceMessage(allianceError(error))}
}
$('reinforcementSend').onclick=()=>{if(alliancePanel.quote)void allianceWrite('/reinforcements',alliancePanel.quote)}
let allianceTimer
allianceDialog.addEventListener('close',()=>{clearInterval(allianceTimer);allianceTimer=null})
})
