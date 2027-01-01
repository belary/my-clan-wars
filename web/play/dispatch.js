'use strict'
// Keep private data out of the public chart, persistent storage and hidden tabs.
let dispatchState

function battleCurrent(s){
 return s===dispatchState&&!document.hidden&&online.token&&!online.expired&&s.key===marchKey(online.city)
}
function clearIncoming(s){
 s.incoming?.abort()
 s.incoming=null
 clearInterval(s.incomingClock)
 clearTimeout(s.incomingTimer)
 $('incomingAlert').hidden=true
 $('incomingRows').replaceChildren()
 $('incomingStatus').textContent=''
 s.incomingSnapshot=null
 s.defensePage=null
 s.incomingClocks=[]
}
async function syncIncoming(s){
 if(!battleCurrent(s)||s.incoming)return
 clearTimeout(s.incomingTimer)
 const request=s.incoming=new AbortController()
 try{
  const page=await gameAPI(online.path+'/defense-overview',null,AbortSignal.any([request.signal,AbortSignal.timeout(10000)]))
  if(!battleCurrent(s)||s.incoming!==request)return
  renderDefenseOverview(s,page)
 }catch(error){
  if(s.incoming!==request)return
  if(error.status===401||error.status===403||error.status===404)clearIncoming(s)
  else if(!$('incomingAlert').hidden){
   clearInterval(s.incomingClock)
   $('incomingStatus').textContent='数据过期，等待重新同步'
  }
 }finally{
  if(s.incoming===request)s.incoming=null
  if(battleCurrent(s))s.incomingTimer=setTimeout(()=>void syncIncoming(s),Math.max(2000,30000/(online.city.play_speed||1)))
 }
}

function renderDefenseOverview(s,page){
 const rows=$('incomingRows')
 const snapshot=Date.parse(page.server_time),received=performance.now()
 const requests=page.requests||[]
 s.defensePage=page
 const key=JSON.stringify([page.items,requests],(field,value)=>field==='token'?true:value)
 if(s.incomingSnapshot!==key){
  s.incomingSnapshot=key
  s.incomingClocks=[]
  rows.replaceChildren(...page.items.map(city=>defenseAlertRow(s,city)),...requests.map(request=>defenseRequestRow(s,request)))
 }
 $('incomingAlert').hidden=!page.items.length&&!requests.length
 $('incomingHeading').textContent=page.items.length?'敌军来袭':'盟友求援'
 $('incomingStatus').textContent=''
 if(allianceDialog.open&&alliancePanel?.path===online.path)renderAllianceDefense(alliancePanel)
 const tick=()=>{
  const now=snapshot+(performance.now()-received)*(online.city.play_speed||1)
  for(const {time,due,button} of s.incomingClocks){
   const seconds=Math.ceil((due-now)/1000)
   time.textContent=seconds>0?clockLabel(seconds)+' 游戏时间后抵达':'等待结算'
   if(button)button.disabled=seconds<=0
  }
 }
 clearInterval(s.incomingClock)
 if(s.incomingClocks.length){tick();s.incomingClock=setInterval(tick,1000)}
}

function defenseAlertRow(s,city){
  const row=document.createElement('section')
  const heading=document.createElement('strong')
  heading.textContent=city.name+' · '+city.count+' 支来袭'
  row.append(heading)
  const requested=s.defensePage.requests?.some(request=>request.own&&request.city_id===city.city_id)
  for(const key of ['first','first_siege']){
   const wave=city[key]
   if(!wave)continue
   const line=document.createElement('div')
   const time=document.createElement('span')
   line.append((wave.siege?'攻城':'最近来袭')+' · ('+wave.x+', '+wave.y+') · ',time)
   row.append(line)
   const clock={time,due:Date.parse(wave.due_at)}
   if(wave.token&&!requested){
    clock.button=defenseButton(line,'向盟友求援',()=>{
     const latest=s.defensePage?.items.find(item=>item.city_id===city.city_id)?.[key]
     if(!latest?.token||!confirm('向盟友分享 '+city.name+' 的'+(wave.siege?'攻城':'来袭')+'期限 '+allianceDate(wave.due_at)+'？'))return
     void writeDefenseRequest(s,{action:'publish',target_city_id:city.city_id,wave_token:latest.token})
    })
   }
   s.incomingClocks.push(clock)
  }
  const nav=document.createElement('nav')
  const action=(label,open)=>{
   const button=document.createElement('button')
   button.type='button'
   button.textContent=label
   button.onclick=async()=>{
    if(!battleCurrent(s))return
    if(online.city.id!==city.city_id)await switchCity(city.city_id)
    if(online.city.id===city.city_id&&!online.expired)open()
   }
   nav.append(button)
  }
  action('查看来袭',()=>$('dispatchOpen').click())
  action('查看驻军',()=>openDefenseTraining('garrison'))
  action('本地训练',()=>openDefenseTraining('barracks'))
  if(!city.capital)action('首都调兵',()=>$('transferOpen').click())
  row.append(nav)
  return row
}

function defenseButton(parent,label,action){
 const button=document.createElement('button')
 button.type='button'
 button.textContent=label
 button.onclick=action
 parent.append(button)
 return button
}

function defenseRequestRow(s,request){
 const row=document.createElement('section')
 const time=document.createElement('span')
 row.append((request.own?'已求援':request.lord+' 求援')+' · '+capitalLabel(request)+' · '+(request.siege?'攻城':'来袭')+' · ',time)
 s.incomingClocks.push({time,due:Date.parse(request.due_at)})
 if(request.own)defenseButton(row,'撤销求援',()=>void writeDefenseRequest(s,{action:'cancel',target_city_id:request.city_id,version:request.version}))
 else defenseButton(row,'查看求援',()=>void openDefenseResponse(request))
 if(request.coverage)row.append(' · '+defenseCoverageLabel(request.coverage))
 return row
}

async function writeDefenseRequest(s,body){
 if(!battleCurrent(s)||s.defenseWriting)return
 const capital=online.guide.cities?.find(city=>city.capital)
 if(!capital)return
 const pending=s.defensePending
 if(pending&&pending.action===body.action&&pending.target_city_id===body.target_city_id){
  body=pending
 }else{
  body={...body,request_id:crypto.randomUUID()}
 }
 s.defensePending=body
 s.defenseWriting=true
 try{
  await gameAPI('/cities/'+capital.id+'/alliance/defense-requests',body)
  s.defensePending=null
  if(battleCurrent(s))void syncIncoming(s)
 }catch(error){
  if(error.status&&!error.retryable)s.defensePending=null
  if(battleCurrent(s))liveNotice(s.defensePending?'响应未确认，再点一次可重试原求援请求。':allianceError(error))
 }finally{
  s.defenseWriting=false
 }
}

function openDefenseTraining(mode){
 const key=marchKey(online.city)
 const open=()=>{
  if(key!==marchKey(online.city)||online.expired)return
  void trainingOpen(mode)
  $('trainingPanel').scrollIntoView({block:'nearest'})
 }
 if(!document.querySelector('main').classList.contains('chart'))return open()
 window.addEventListener('hashchange',open,{once:true,signal:online.cityLifetime.signal})
 $('fieldsTab').click()
}
function clearDispatchHints(s){
 clearIncoming(s)
 s.summary?.abort()
 s.summary=null
 s.summaryRev=null
 for(const id of ['battleBadge','battleHint']){
  $(id).hidden=true
  $(id).textContent=''
 }
 $('battleHint').onclick=null
}
async function syncBattleHint(s){
 if(!battleCurrent(s))return
 const rev=online.city.read_rev
 s.summary?.abort()
 const request=s.summary=new AbortController()
 try{
  const data=await gameAPI(online.path+'/battle-notifications',null,AbortSignal.any([request.signal,AbortSignal.timeout(10000)]))
  if(!battleCurrent(s)||s.summary!==request)return
  const badge=$('battleBadge'),hint=$('battleHint')
  s.summaryRev=rev
  badge.hidden=hint.hidden=data.unread==='0'
  badge.textContent=data.unread
  if(hint.hidden){hint.textContent='';hint.onclick=null;return}
  const result=data.winner===4?'侦察情报已送达':data.winner===3?'交战平局':data.role==='attacker'
   ?(data.winner===1?'进攻胜利':'进攻失败')
   :(data.winner===2?'防守成功':'防守失败')
  const single=data.unread==='1'
  const label=data.camp_name?data.camp_name+' · '+campBattleResult(data):data.raid?'袭掠 · '+result:result
  hint.textContent=single?label+' · 查看战报':data.unread+' 封未读战报'
  hint.onclick=()=>{
   if(!battleCurrent(s))return
   $('dispatch').showModal()
   dispatchLoad(single?'reports/'+data.report_id:'reports')
  }
 }catch{
  if(s.summary===request)s.summaryRev=null // Retry on the next city sync.
 }finally{
  if(s.summary===request)s.summary=null
 }
}

// Only acknowledge headings the player actually sees, including after scrolling.
function watchBattleReports(s,current){
 const observer=new IntersectionObserver(async entries=>{
  if(!current())return
  const ids=[]
  for(const entry of entries){
   if(!entry.isIntersecting)continue
   observer.unobserve(entry.target)
   ids.push(entry.target.dataset.report)
  }
  if(!ids.length)return
  try{
   await gameAPI(online.path+'/battle-notifications/read',{report_ids:ids})
   if(battleCurrent(s))void syncBattleHint(s)
  }catch{
   if(current())$('dispatchStatus').textContent='已读状态未同步，请刷新战报重试。'
  }
 },{root:$('dispatch')})
 return observer
}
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
 void syncBattleHint(s)
 void syncIncoming(s)
 const resume=()=>{
  if(s!==dispatchState)return
  if(document.hidden)clearDispatchHints(s)
  else {
   void syncBattleHint(s)
   void syncIncoming(s)
  }
  if(!$('dispatch').open)return
  if(document.hidden)dispatchReset()
  else if(!s.read)dispatchLoad(s.route)
 }
 const signal=online.cityLifetime.signal
 const dispose=()=>{if(s===dispatchState){clearDispatchHints(s);dispatchReset()}}
 document.addEventListener('visibilitychange',resume,{signal})
 window.addEventListener('online',resume,{signal})
 window.addEventListener('pageshow',e=>{if(e.persisted){resume();void syncIncoming(s)}},{signal})
 window.addEventListener('pagehide',dispose,{signal})
 signal.addEventListener('abort',dispose,{once:true})
}
function dispatchReset(){
 const s=dispatchState
 s.seq++
 s.observer?.disconnect()
 s.observer=null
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
  clearDispatchHints(s)
  dispatchReset()
  $('dispatch').close()
  $('dispatchOpen').disabled=true
  return
 }
 // applyCity runs on login recovery, focus, reconnect and regular city sync.
 void syncIncoming(s)
 if(!s.summary && s.summaryRev!==online.city.read_rev)void syncBattleHint(s)
 if($('dispatch').open&&!document.hidden&&!s.read&&s.rev&&s.rev!==online.city.read_rev){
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
   status.textContent=(moves?marchCounts(online.city,page)+' · ':'')+(attempt?'城市进度已变化，已重新同步。':'')+hint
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
function campBattleResult(report){
 const action=report.raid?'袭掠':'讨伐'
 return action+(report.winner===1?'胜利':report.winner===2?'失败':'平局')
}
function battleTroopName(code){
 return ({obs_shield:'岩盾卫',for_spear:'枝矛手',obs_light_cav:'岩地轻骑',for_light_cav:'林径轻骑'})[code]||code
}
function dispatchRender(s,page,current){
 const rows=$('dispatchRows')
 const start=performance.now(),now=Date.parse(page.server_time),speed=online.city.play_speed||1
 const local=t=>new Date(t).toLocaleString('zh-CN',{hour12:false})
 const goods=g=>['wood','clay','iron','crop'].map(k=>trainingAmount(g[k])).join(' / ')
 const timers=[]
 if(s.route==='marches'&&page.last_gather_id){
  const result=document.createElement('button')
  result.textContent='查看最近一次采集实收'
  result.onclick=()=>dispatchLoad('marches/'+page.last_gather_id)
  rows.append(result)
 }
 for(const item of page.items){
  const card=document.createElement('article')
  const line=(text,tag='p')=>{
   const el=document.createElement(tag)
   el.textContent=text
   card.append(el)
   return el
  }
  if(item.intel){
   const i=item.intel
   const title=line('侦察 · '+i.name+' ('+i.x+', '+i.y+')','strong')
   title.dataset.report=item.id
   s.observer??=watchBattleReports(s,current)
   s.observer.observe(title)
   line('侦察时间 '+local(item.battle_at)+' · 抵达时情报')
   if(i.ready_at)line('当时营地恢复中 · 恢复时间 '+local(i.ready_at))
   else if(i.stock){
    line(i.guard+' × '+i.quantity+' · 总防御 '+i.defense+' · 推荐 '+i.recommended+' 人')
    if(i.guard_type)line(i.guard_type==='loose'?'松散守军 · 骑防较低，适合轻骑出征':'普通守军 · 无轻骑克制加成')
    const total=Object.values(i.stock).reduce((sum,n)=>sum+BigInt(n),0n)
    line('库存 '+goods(i.stock)+' · 合计 '+trainingAmount(String(total)))
    line('实际收获取决于幸存者负重和仓容。')
   }else{
    line('留守驻军 · '+i.garrison)
    line('可掠夺资源 · '+i.resources.join(' / '))
   }
   line('归队时间 '+local(i.return_at))
   line('查看本队去向','button').onclick=()=>dispatchLoad('marches/'+item.march_id)
   line(i.camp_code?'准备讨伐':'准备攻击','button').onclick=()=>{
    $('dispatchClose').click()
    march.openTarget(i.x,i.y)
   }
   line('准备袭掠','button').onclick=()=>{
    $('dispatchClose').click()
    march.openTarget(i.x,i.y,'raid')
   }
  }else if(item.battle_at){
   const side=item.role==='attacker'?'攻方':'守方'
   const result=item.winner===3?'平局':item.winner===1?'攻方胜':'守方胜'
   const outcome=item.siege?(item.winner===1?'攻占成功':item.winner===3?'平局，原主保城':'守城成功'):result
   const title=line(item.camp_name?item.camp_name+' · '+campBattleResult(item):(item.raid?'袭掠 · ':'')+outcome+' · 我方为'+side,'strong')
   if(item.siege)line('交战前 '+item.previous_lord+' · 战后 '+item.battle_lord)
   title.dataset.report=item.id
   s.observer??=watchBattleReports(s,current)
   s.observer.observe(title)
   line('交战时间 '+local(item.battle_at))
   line('攻方'+(item.attacker_troop?' '+battleTroopName(item.attacker_troop):'')+' 参战 '+item.attackers+' 人，损失 '+item.attacker_loss+' 人，生还 '+(BigInt(item.attackers)-BigInt(item.attacker_loss))+' 人')
   for(const g of item.attacker_troops||[]){
    line(battleTroopName(g.troop_code)+' · 参战 '+g.quantity+'，损失 '+g.loss+'，生还 '+(BigInt(g.quantity)-BigInt(g.loss)))
   }
   if(item.weighted){
    const w=item.weighted
    const half=v=>BigInt(v)/2n+(BigInt(v)%2n===0n?'':'.5')
    line('步攻 '+w.attack_inf+' · 骑攻 '+w.attack_cav+' · 步防 '+half(w.def_inf_x2)+' · 骑防 '+half(w.def_cav_x2))
    line('加权防御 '+w.before_wall+' · 城墙增加 '+(BigInt(item.defense_power)-BigInt(w.before_wall)))
   }
   const defender=item.camp_guard||'守方',measure=item.camp_guard?' 名':' 人'
   line(defender+'参战 '+item.defenders+measure+'，损失 '+item.defender_loss+measure)
   for(const g of item.defender_troops||[]){
    const aid=item.reinforcement?.troop_code===g.troop_code?item.reinforcement:null
    const quantity=BigInt(g.quantity)-BigInt(aid?.quantity||0),loss=BigInt(g.loss)-BigInt(aid?.loss||0)
    if(quantity>0n)line((aid?'本城 ':'')+battleTroopName(g.troop_code)+' · 参战 '+quantity+'，损失 '+loss+'，生还 '+(quantity-loss))
   }
   if(item.reinforcement){
    const aid=item.reinforcement
    line('援军 '+battleTroopName(aid.troop_code)+' · 参战 '+aid.quantity+'，损失 '+aid.loss+'，生还 '+(BigInt(aid.quantity)-BigInt(aid.loss)))
   }
   if(item.attack_power!==undefined)line('有效攻击 '+item.attack_power+' · 有效防御 '+item.defense_power+(item.formula==='mist-battle-v1'?' · 原战斗规则':''))
   line((item.raid&&item.role==='defender'?'被带走资源 ':'战利品 ')+goods(item.loot))
   if(item.march_id)line('查看本队去向','button').onclick=()=>dispatchLoad('marches/'+item.march_id)
  }else{
   card.className=item.kind
   if(item.withdrawal)line(({target_occupied:'目标途中易主，全队返程。',source_occupied:'出发城失守，原队返回首都。',siege_unavailable:'攻城条件变化，全队返程。'})[item.withdrawal]||'全队已撤回。')
   const title={incoming:'来袭',outbound:'出征',returning:'返程',returned:'已归队',defeated:'全灭'}[item.kind]
   line((item.resource_code?'采集'+campResources[item.resource_code]+' · ':item.scout?'侦察 · ':item.siege?'攻城 · ':item.raid?'袭掠 · ':'')+title+' · '+(item.kind==='incoming'?'来自':item.camp_name||'目标')+' ('+item.x+', '+item.y+')','strong')
   if(item.troops?.length){
    for(const g of item.troops)line(battleTroopName(g.troop_code)+' · '+g.quantity+' 人')
   }else if(item.returned_troops?.length){
    for(const g of item.returned_troops){
     line(battleTroopName(g.troop_code)+' · 归队 '+g.quantity+' 人'+(g.disbanded!=='0'?' · 遣散 '+g.disbanded+' 人':''))
    }
   }else if(item.kind!=='incoming'&&item.troop_code){
    const name=training?.options.find(o=>o.code===item.troop_code)?.name||item.troop_code
    line(name+' · '+item.quantity+' 人')
   }
   if(item.scout&&item.kind==='returned')line('归队时间 '+local(item.due_at))
   else if(item.received){
    line('归队时间 '+local(item.due_at))
    line('实收 '+goods(item.received))
    if(item.disbanded)line('供粮不足，遣散 '+item.disbanded+' 人。')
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
