'use strict'
// One pending command per authenticated home. The origin lock only suppresses
// duplicate browser writes. MySQL still arbitrates different clients.
let march=null
const marchCountText=v=>typeof v==='string'&&/^[1-9]\d{0,18}$/.test(v)
const marchCodeText=v=>typeof v==='string'&&/^[a-z0-9_]{1,32}$/.test(v)
function marchRosterKey(troops){
 return JSON.stringify(troops?.map(t=>[t.troop_code,t.quantity]).sort())
}
const marchErrors={
 siege_protected:'争夺城仍在占领保护期，请查看世界目标倒计时。',
 gather_busy:'本城已有采集队，归队后才可再派。请在行军与战报查看进度。',
 gather_recovering:'此资源点正在恢复，请在地图查看倒计时。',
 march_target_protected:'目标仍在建城后的 24 小时新手保护期内，请选择其他城市。',
 march_attack_cooldown:'距离上次交战尚未满 2 小时，请稍后再攻此城或选择其他目标。',
 march_disabled:'本世界暂未开放出征。',
 camp_recovering:'营地正在恢复，请等待倒计时结束或另选一处营地。',
 march_pending:'已有攻击队前往这个目标，请选择其他目标。',
 scout_source_protected:'你的城市仍处于新手保护期，可先侦察中立营地。',
 march_full:'此类队伍名额已满，请等待归队或切换任务。',
 missing_prerequisite:'请先建成 1 级集结点。',
 march_target_unavailable:'目标不可用，请选择可讨伐的营地或其他玩家的村庄。',
 insufficient_troops:'驻军不足，请重新选择人数。',
 quote_changed:'出征条件已变化，请重新预览并确认。',
 request_id_conflict:'原号与已受理的参数不符，请核对城市状态。'
}
function marchKey(city){
 return ['mist.march.v1',online.world,city.world_player_id,city.id].join(':')
}
function marchCurrent(s){
 return march===s&&online.token&&!online.expired&&s.key===marchKey(online.city)
}
function marchText(text){
 $('marchMessage').textContent=text
 $('marchNotice').textContent=text
}
function marchInvalidate(){
 march.serial++
 march.read?.abort()
 march.read=null
 march.quote=null
 $('marchTerms').hidden=true
 $('marchTerms').textContent=''
}
function marchRead(s){
 const raw=localStorage.getItem(s.key)
 if(raw===null)return null
 if(raw.length>2048)throw Error()
 const b=JSON.parse(raw)
 const decimal=v=>typeof v==='string'&&/^[1-9]\d{0,18}$/.test(v)
 const camp=b?.target_type==='camp'
 const planned=b?.plan_id!==undefined
 const raid=b?.mode==='raid',gather=b?.mode==='gather',siege=b?.mode==='siege'
 const mixed=Array.isArray(b?.troops)
 const validTroops=mixed?
  !gather&&!b.scout&&!('quantity' in b)&&!('troop_code' in b)&&b.troops.length>=1&&b.troops.length<=2&&
  b.troops.every(t=>t&&Object.keys(t).length===2&&marchCodeText(t.troop_code)&&decimal(t.quantity))&&
  new Set(b.troops.map(t=>t.troop_code)).size===b.troops.length:
  !('troops' in (b||{}))&&decimal(b?.quantity)&&marchCodeText(b?.troop_code)
 if(gather&&(b.target_type!=='resource'||!resourceKeys.includes(b.resource_code)||'target_city_id' in b||'camp_code' in b))throw Error()
 if(!b||Object.keys(b).length!==(camp||gather?8:7)-(mixed?1:0)+(b.scout===true?1:0)+(raid||gather||siege?1:0)+(planned?1:0)||(planned&&(!decimal(b.plan_id)||camp||gather||b.scout))||('mode' in b&&(!raid&&!gather&&!siege||'scout' in b||siege&&camp))||('scout' in b&&(b.scout!==true||b.quantity!=='1'))||!['x','y'].every(k=>Number.isInteger(b[k])&&b[k]>=0&&b[k]<=127)||
    !validTroops||!gather&&(camp?typeof b.camp_code!=='string'||!/^[a-z0-9_]{1,32}$/.test(b.camp_code)||'target_city_id' in b
       :!decimal(b.target_city_id)||'target_type' in b||'camp_code' in b)||
    typeof b.request_id!=='string'||!/^[a-f0-9-]{36}$/.test(b.request_id)||
    typeof b.quote_version!=='string'||!/^[a-f0-9]{64}$/.test(b.quote_version))throw Error()
 return b
}
function marchCounts(city,limits){
 const first=city.active_march,teams=first?[first,...(first.others||[])]:[]
 const scouts=teams.filter(a=>a.scout).length
 const label=(used,limit)=>used+(limit?'/'+limit:'')
 return '侦察队 '+label(scouts,limits?.scout_limit)+' · 攻击队（含采集） '+label(teams.length-scouts,limits?.attack_limit)
}
function marchTroopOptions(s){
 const scout=$('marchMission').value==='scout',roster=online.city.garrison||[]
 const mixed=!scout&&$('marchMission').value!=='gather'
 $('marchRoster').hidden=!mixed
 $('marchTroopLabel').hidden=$('marchQuantityLabel').hidden=mixed
 const prior=new Map([...$('marchRoster').querySelectorAll('input')].map(input=>[input.dataset.code,input.value]))
 const key=JSON.stringify([scout,mixed,roster])
 if(s.troopRoster===key)return
 s.troopRoster=key
 const selected=$('marchTroop').value
 const options=roster.filter(g=>!scout||['obs_shield','for_spear'].includes(g.troop_code))
 $('marchTroop').replaceChildren(...options.map(g=>{
  const name=training?.options.find(o=>o.code===g.troop_code)?.name||g.troop_code
  return new Option(name+' × '+g.quantity,g.troop_code)
 }))
 if(options.some(g=>g.troop_code===selected))$('marchTroop').value=selected
 if(mixed){
  $('marchRoster').replaceChildren(...options.map((g,index)=>{
   const label=document.createElement('label')
   const input=document.createElement('input')
   label.textContent=battleTroopName(g.troop_code)+' · 可用 '+g.quantity
   input.dataset.code=g.troop_code
   input.inputMode='numeric'
   input.maxLength=19
   input.value=prior.get(g.troop_code)??(index===0?'1':'0')
   label.append(input)
   return label
  }))
 }
}
function marchRender(){
 const s=march,c=online.city
 marchTroopOptions(s)
 $('marchOpen').disabled=!marchCurrent(s)
 marchMapSelection()
 const blocked=s.busy||!!s.pending||s.storageError||!marchCurrent(s)
 $('marchFields').disabled=blocked
 $('marchX').readOnly=$('marchY').readOnly=!!s.operation
 $('marchMission').disabled=!!s.operation
 $('marchPreview').hidden=!!s.pending||!!s.quote
 $('marchPreview').disabled=blocked||!!s.read
 $('marchConfirm').hidden=!s.quote
 $('marchConfirm').disabled=blocked
 $('marchCheck').hidden=!s.pending
 $('marchRetry').hidden=!s.retry
 $('marchCheck').disabled=$('marchRetry').disabled=s.busy||!marchCurrent(s)
 $('marchCancel').textContent=s.pending||s.busy?'关闭':'取消'
 const mission=$('marchMission')
 const scout=mission.value==='scout'
 $('marchConfirm').textContent=mission.value==='siege'?'确认攻城':mission.value==='gather'?'确认采集':scout?'确认侦察':mission.value==='raid'?'确认袭掠':'确认出征'
 $('marchQuantity').readOnly=scout
 if(scout)$('marchQuantity').value='1'
 $('marchActive').textContent=c.active_march?marchCounts(c,s.limits):''
 const next=s.limits?.scout_return_at
 $('marchSlots').textContent=marchCounts(c,s.limits)+(next&&s.limits.read_rev===c.read_rev?' · 侦察队最近归队 '+new Date(next).toLocaleString('zh-CN'):'')
}
function marchCityChanged(){
 const s=march
 if(!s)return
 const c=online.city
 if(!marchCurrent(s)){
  marchInvalidate()
  $('marchDialog').close()
  $('marchOpen').hidden=$('scoutMap').hidden=$('raidMap').hidden=$('marchMap').hidden=true
  marchText('')
  $('marchActive').textContent=''
  return
 }
 const roster=JSON.stringify([c.garrison,c.active_march,c.pending_events,c.buildings.find(b=>b.code==='rally')?.level])
 if(s.quote&&s.roster!==roster)marchText('驻军或城市状态已变化，请重新预览。')
 if(s.roster!==roster){
  s.roster=roster
  marchInvalidate()
 }
 marchRender()
}
function marchMapSelection(){
 const s=march
 if(!s||!marchCurrent(s)||!focusCell)return
 const home=online.guide.home
 const camp=typeof campAt==='function'?campAt(focusCell.x,focusCell.y):null
 const button=$('marchMap')
 const site=resourceAt(focusCell.x,focusCell.y)
 if(site){
  button.hidden=false
  button.textContent='采集'+campResources[site.code]
  button.disabled=campClock(site)>0
  $('raidMap').hidden=$('scoutMap').hidden=true
  return
 }
 const own=online.guide.cities?.some(c=>c.x===focusCell.x&&c.y===focusCell.y)
 button.hidden=camp?false:!focusCell.name||own||(home.x===focusCell.x&&home.y===focusCell.y)
 button.textContent=camp?'讨伐营地':'选择出征目标'
 button.disabled=!!camp&&campClock(camp)>0
 $('raidMap').hidden=button.hidden
 $('raidMap').textContent=camp?'袭掠营地':'袭掠城镇'
 $('raidMap').disabled=button.disabled
 $('scoutMap').hidden=button.hidden
 $('scoutMap').disabled=button.disabled
}

function marchConnect(city){
 const s=march={key:marchKey(city),serial:0}
 $('marchOpen').hidden=false
 $('marchOpen').onclick=()=>{
  $('marchDialog').showModal();marchRender()
  gameAPI(online.path+'/marches?limit=1').then(page=>{
   if(marchCurrent(s)){s.limits=page;marchRender()}
  }).catch(()=>{}) // A failed count read must not disable authoritative previews.
 }
 $('marchMap').onclick=()=>s.openTarget(focusCell.x,focusCell.y,resourceAt(focusCell.x,focusCell.y)?'gather':'attack')
 $('raidMap').onclick=()=>s.openTarget(focusCell.x,focusCell.y,'raid')
 $('scoutMap').onclick=()=>s.openTarget(focusCell.x,focusCell.y,'scout')
 function openTarget(x,y,mission='attack',operation=null){
  if(!s.pending&&!s.busy){
   s.operation=operation
   marchInvalidate()
   $('marchX').value=x
   $('marchY').value=y
   $('marchMission').value=mission
   marchTroopOptions(s)
   $('marchQuantity').value='1'
   for(const [i,input] of [...$('marchRoster').querySelectorAll('input')].entries())input.value=i===0?'1':'0'
   const camp=typeof campAt==='function'?campAt(x,y):null
   if(camp){
    const g=online.city.garrison?.find(g=>g.troop_code===$('marchTroop').value)
    $('marchQuantity').value=String(Math.max(1,Math.min(camp.recommended,Number(g?.quantity||0))))
   }
   marchText('')
  }
  $('marchOpen').click()
 }
 s.openTarget=openTarget
 // The existing map updates its selection for clicks, keyboard and jumps.
 const selection=new MutationObserver(marchMapSelection)
 selection.observe($('landPosition'),{childList:true})
 online.cityLifetime.signal.addEventListener('abort',()=>selection.disconnect(),{once:true})
 $('marchFields').oninput=()=>{marchInvalidate();marchText('');marchRender()}
 $('marchCancel').onclick=()=>$('marchDialog').close()
 $('marchDialog').onclose=()=>{s.operation=null;marchInvalidate();marchRender()}
 $('marchPreview').onclick=marchPreview
 $('marchConfirm').onclick=()=>marchAction('send')
 $('marchCheck').onclick=()=>marchAction('check')
 $('marchRetry').onclick=()=>marchAction('retry')
 try{s.pending=marchRead(s)}catch{marchStorageFailure(s)}
 marchCityChanged()
 if(s.pending)marchAction('check')
 window.addEventListener('storage',e=>{
  if(!marchCurrent(s)||(e.key!==s.key&&e.key!==null)||s.busy)return
  marchInvalidate()
  s.retry=false
  try{
   s.pending=marchRead(s)
   marchText(s.pending?'另一页面正在提交，请核对原号。':'另一页面已处理，请核对城市状态。')
   if(!s.pending)syncCity()
  }catch{marchStorageFailure(s)}
  marchRender()
 })
}
function marchStorageFailure(s){
 s.storageError=true
 marchText('无法安全读取或保存原号。请检查浏览器存储并核对城市状态。')
}
function marchSelection(){
 const coord=id=>/^(0|[1-9]\d{0,2})$/.test($(id).value)?Number($(id).value):NaN
 const x=coord('marchX'),y=coord('marchY')
 const sel={x,y}
 if(march.operation)sel.plan_id=march.operation.id
 if($('marchRoster').hidden){
  sel.troop_code=$('marchTroop').value
  sel.quantity=$('marchQuantity').value
 }else{
  sel.troops=[...$('marchRoster').querySelectorAll('input')]
   .filter(input=>input.value!==''&&input.value!=='0')
   .map(input=>({troop_code:input.dataset.code,quantity:input.value}))
 }
 const camp=typeof campAt==='function'?campAt(x,y):null
 if($('marchMission').value==='scout')sel.scout=true
 if($('marchMission').value==='raid')sel.mode='raid'
 if($('marchMission').value==='siege')sel.mode='siege'
 if($('marchMission').value==='gather'){
  sel.mode='gather'
  sel.target_type='resource'
  sel.resource_code=resourceAt(x,y)?.code
  return sel
 }
 if(camp&&!sel.plan_id){sel.target_type='camp';sel.camp_code=camp.code}
 return sel
}
async function marchPreview(){
 const s=march,c=online.city
 if(!marchCurrent(s)||s.busy||s.pending||s.read||s.storageError)return
 marchInvalidate()
 const selection=marchSelection(),{x,y,troop_code,quantity}=selection
 const g=c.garrison?.find(t=>t.troop_code===troop_code)
 if(!c.buildings.some(b=>b.code==='rally'&&b.level>0))return marchText(marchErrors.missing_prerequisite)
 if(![x,y].every(v=>v>=0&&v<=127))return marchText('坐标须为 0 至 127 的整数。')
 if(selection.mode==='gather'&&!selection.resource_code)return marchText('请在世界地图选择个人资源点。')
 if(selection.scout&&!g)return marchText('侦察需要 1 名驻军步兵。')
 const picks=selection.troops||[{troop_code,quantity}]
 if(!picks.length||picks.some(p=>{
  const available=c.garrison?.find(t=>t.troop_code===p.troop_code)
  return !available||!marchCountText(p.quantity)||BigInt(p.quantity)>BigInt(available.quantity)
 }))return marchText('至少派出一名士兵，每类人数不能超过该类驻军。')
 const serial=s.serial
 s.read=new AbortController()
 marchText('正在核对出征条件…')
 marchRender()
 try{
  const query={...selection}
  if(query.troops)query.troops=query.troops.map(t=>t.troop_code+':'+t.quantity).join(',')
  const q=await gameAPI(online.path+'/marches/preview?'+new URLSearchParams(query),null,AbortSignal.any([s.read.signal,AbortSignal.timeout(10000)]))
  if(!marchCurrent(s)||s.serial!==serial)return
  const camp=selection.target_type==='camp',gather=selection.mode==='gather'
  if((q.mode==='siege')!==(selection.mode==='siege')||(q.mode==='gather')!==gather||q.resource_code!==selection.resource_code)throw Error()
  if((q.mode==='raid')!==(selection.mode==='raid')||q.scout!==selection.scout||q.target_type!==selection.target_type||q.camp_code!==selection.camp_code)throw Error()
  s.quote={...selection,quote_version:q.quote_version}
  if(!camp&&!gather)s.quote.target_city_id=q.target_city_id
  const local=v=>new Date(v).toLocaleString('zh-CN',{hour12:false})
  const point=' ('+x+', '+y+')'
  const extra=[]
  if(q.planned_arrival_at){
   const planned=Date.parse(q.planned_arrival_at)
   const arrival=Date.parse(q.arrival_at)
   const offset=(arrival-planned)/1000
   extra.push('计划抵达 '+local(planned)+' · 建议发兵 '+local(planned-Number(q.seconds)*1000),
    offset?'现在出发预计'+(offset<0?'提前 ':'迟到 ')+Math.abs(offset)+' 秒':'预计按时抵达')
   const otherAt=Date.parse(s.operation?.otherAt)
   if(Number.isFinite(otherAt)&&(arrival===otherAt||(arrival<otherAt)!==s.operation.plannedBefore))
    extra.push('预计与盟友同秒抵达或改变先后顺序。')
  }
  if(gather){
   const key=q.resource_code,per=BigInt(q.max_carry)/BigInt(quantity),cap=BigInt(q.gather_cap)
   const full=(cap+per-1n)/per
   const index=resourceKeys.indexOf(key)
   const room=Math.max(0,Math.floor(online.caps[key==='crop'?1:0]-town.stock[index]))
   extra.push('预计带回 '+campResources[key]+' '+trainingAmount(q.gather_amount)+' · 当前余仓约 '+room,
    '满载需 '+full+' 人'+(BigInt(quantity)>full?'，多派不会增加收益':BigInt(quantity)<full?'，未装满也需恢复':''))
  }
  const name=gather?resourceAt(x,y).name:camp?q.camp_name:online.guide.cells.find(p=>p.x===x&&p.y===y)?.village||'目标城'
  $('marchTerms').textContent=[
   name+point+(gather?' · 个人资源点':camp?' · 中立营地':' · 城号 '+q.target_city_id),
   (q.scout?'侦察队':'攻击队')+'已用 '+q.used+'/'+q.limit,
   (gather?'采集 ':q.scout?'侦察 ':q.mode==='raid'?'袭掠 ':'出征 ')+q.quantity+' 人',
   ...(q.troops?q.troops.map(t=>battleTroopName(t.troop_code)+' · 派出 '+t.quantity+' · 留守 '+t.remaining):['本兵种留守 '+q.remaining+' 人']),
   ...(q.speed_milli?['队伍速度 '+q.speed_milli/1000+' 格/小时 · 步攻 '+(q.attack_inf||'0')+' · 骑攻 '+(q.attack_cav||'0'),
    '队伍耗粮 '+trainingAmount(q.team_upkeep_per_hour)+' / 小时']:[]),
   '全军持续耗粮 '+trainingAmount(q.upkeep_per_hour)+' / 小时'+(q.scout?'': ' · 最大负重 '+trainingAmount(q.max_carry)),
   ...extra,
   ...(q.mode==='siege'?['胜利后接管分城，占用唯一分城名额，无战利品。若途中目标易主，全队空手返程。']:[]),
   ...(q.mode==='raid'?[camp?'获胜时攻方战损减半，最多带走营地库存的一半。':'获胜时攻方战损减半，最多带走山洞保护后剩余资源的一半。']:[]),
   '单程 '+q.seconds+' 秒 · 预计到达 '+local(q.arrival_at),
   (q.scout||gather?'预计归队 ':'若有幸存者，预计返回 ')+local(q.expected_return_at)
  ].join('\n')
  $('marchTerms').hidden=false
  marchText(gather?'占用 1 个攻击名额，保留保护。抵达后恢复 4 游戏小时，归队按余仓入库，超出部分丢弃。':q.scout?'抵达时生成私人情报，自动返程。侦察不交战，不解除保护。':q.breaks_protection?'发兵成功将立即解除你的新手保护。确认后不可撤回。':camp?(q.mode==='raid'?'袭掠':'讨伐')+'营地保留新手保护。确认后不可撤回。':'确认后不可撤回。实际时刻以受理回执为准。')
 }catch(e){
  if(marchCurrent(s)&&s.serial===serial)marchText(marchErrors[e.code]||'暂时无法预览，请稍后重试。')
 }finally{
  if(marchCurrent(s)&&s.serial===serial){s.read=null;marchRender()}
 }
}
async function marchAction(action){
 const s=march
 if(!marchCurrent(s)||s.busy||s.storageError)return
 if(!navigator.locks||!crypto.randomUUID){
  marchText('需要支持安全存储和跨页锁的浏览器，请从本机回环地址进入。')
  return
 }
 const quote=s.quote,previous=s.pending
 if(action==='send'?!quote||previous:!previous||action==='retry'&&!s.retry)return
 s.busy=true
 s.retry=false
 marchRender()
 try{
  await navigator.locks.request(s.key,{ifAvailable:true},async lock=>{
   if(!marchCurrent(s))return
   const stored=marchRead(s)
   if(!lock){
    marchInvalidate()
    s.pending=stored
    marchText('另一页面正在处理，请稍后核对。')
    return
   }
   if(action==='send'){
    if(s.quote!==quote||Object.entries(marchSelection()).some(([k,v])=>(k==='troops'?marchRosterKey(quote[k])!==marchRosterKey(v):quote[k]!==v)))return
    marchInvalidate()
    if(stored){s.pending=stored;marchText('请先核对原号。');return}
    const body={...quote,request_id:crypto.randomUUID()}
    localStorage.setItem(s.key,JSON.stringify(body))
    s.pending=body
   }else if(JSON.stringify(stored)!==JSON.stringify(previous)){
    s.pending=stored
    marchText('原号记录已变化，请核对城市状态。')
    return
   }
   await marchResolve(s,action!=='check')
  })
 }catch{marchStorageFailure(s)}
 finally{if(marchCurrent(s)){s.busy=false;marchRender()}}
}
function marchClear(s,body){
 // A late response must not erase a different pending order.
 if(JSON.stringify(marchRead(s))!==JSON.stringify(body))throw Error()
 localStorage.removeItem(s.key)
 s.pending=null
}
async function marchResolve(s,send){
 const b=s.pending,path=online.path+'/marches'
 let receipt
 if(send){
  marchText('正在提交，请勿重复出征。')
  try{receipt=await gameAPI(path,b)}
  catch(e){
   if(!marchCurrent(s))return
   if(e.status>=400&&e.status<500&&e.code&&!e.retryable&&![401,403].includes(e.status)){
    marchClear(s,b)
    marchText(marchErrors[e.code]||e.message)
    return
   }
  }
 }
 if(!marchCurrent(s))return
 if(!receipt){
  marchText('正在查原号回执…')
  try{receipt=await gameAPI(path+'/result?request_id='+encodeURIComponent(b.request_id))}
  catch(e){
   if(!marchCurrent(s))return
   s.retry=e.code==='march_receipt_unavailable'
   marchText(s.retry?'暂未查到回执。仅可按原号重试 ('+b.x+', '+b.y+') '+(b.troops?b.troops.map(t=>battleTroopName(t.troop_code)+' × '+t.quantity).join('、'):b.troop_code+' × '+b.quantity)+'。':'结果待核对，恢复连接后请查原号回执。')
   return
  }
 }
 if(!marchCurrent(s))return
 const terms=receipt.terms
 if(receipt.city_id!==online.city.id||!terms||
    (b.troops?marchRosterKey(terms.troops)!==marchRosterKey(b.troops):receipt.troop_code!==b.troop_code||terms.quantity!==b.quantity)||
    (terms.mode==='siege')!==(b.mode==='siege')||(terms.mode==='raid')!==(b.mode==='raid')||(terms.mode==='gather')!==(b.mode==='gather')||
    !['scout','x','y','target_city_id','target_type','camp_code','resource_code','quote_version'].every(k=>terms[k]===b[k])){
  marchText('回执与原出征不符，已保留原号，请核对城市状态。')
  return
 }
 marchClear(s,b)
 const note='已受理行军 #'+receipt.march_id+' · '+receipt.terms.quantity+' 人，受理时预计到达 '+new Date(receipt.terms.arrival_at).toLocaleString('zh-CN')
 marchText(note)
 // Only a fresh city snapshot can show an active team, never an old receipt.
 const version=++online.version
 online.read?.abort()
 try{
  const city=await gameAPI(online.path)
  if(marchCurrent(s)&&version===online.version){applyCity(city);refresh()}
 }catch{if(marchCurrent(s)){online.needsSync=true;scheduleSync();marchText(note+'。城市状态待同步。')}}
}
