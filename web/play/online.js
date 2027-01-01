'use strict'
// Only the loopback Go server at /play/ uses a real world. The file preview
// never reads a token, makes API requests, or commits local changes.
const online=location.pathname==='/play/'&&/^https?:$/.test(location.protocol)
  ? {version:0,cityVersion:0,writes:0,saving:false,request:null}:null
const resourceKeys=['wood','clay','iron','crop']
const units=values=>resourceKeys.map(key=>Number(values[key])/1e6)

async function gameAPI(path,body,signal=AbortSignal.timeout(10000),extraHeaders={}){
  const generation=online.cityVersion
  if(body)online.writes++
  try{
    const result=await gameRequest(path,body,signal,extraHeaders)
    if(generation!==online.cityVersion)throw new DOMException('City changed','AbortError')
    return result
  }finally{
    if(body)online.writes--
  }
}

async function gameRequest(path,body,signal,extraHeaders){
  const response=await fetch('/api/v1/worlds/'+online.world+path,{
    method:body?'POST':'GET',cache:'no-store',signal,
    headers:{Authorization:'Bearer '+online.token,'Content-Type':'application/json',...extraHeaders},
    body:body?JSON.stringify(body):undefined
  })
  const result=await response.json().catch(error=>{
    if(response.ok)throw error
    return {}
  })
  if(!response.ok){
    const messages={
      'season has ended':'预计抵达时赛季已结束。',
      'season final standings are pending':'赛季结算中，请稍后重试。',
      'all strategic city slots are occupied':'三座战略城均已建成，请前往世界地图攻城。',
      'village name already taken':'本世界已有同名村庄，请换一个名字。',
      'insufficient free crop':'余粮不足，请先升级农场。',
      'building prerequisites not met':'前置建筑等级不足。',
      'invalid or occupied site':'地块已占用或需为第二座仓库留地。',
      'building already has a pending order':'已有建筑施工中。',
      'insufficient resources':'库存不足。'
    }
    const error=new Error(messages[result.msg]||({
      400:'请核对四资源世界和阵营编号。',401:'开发令牌无效，请重新进入。',
      403:'当前玩家无法进入该村庄。',409:'村庄状态已变化，请刷新后重试。'
    })[response.status]||'服务暂时不可用，请稍后重试。')
    error.code=result.error_code
    error.status=response.status
    error.retryable=result.retryable===true||response.status>=500||[408,429].includes(response.status)
    error.retryAfter=Number(response.headers.get('Retry-After'))||0
    if(result.error_code==='request_id_conflict')error.message='该请求编号已用于其他操作，请核对村庄进度。'
    throw error
  }
  return result.data
}

async function connect(){
  for(const id of ['terrain','trialControls','unveil'])$(id).hidden=true
  const params=new URLSearchParams(location.search),existing=params.get('city')
  $('worldID').value=params.get('world')||''
  $('identity').value=existing||params.get('faction')||''
  if(existing){
    $('identityText').textContent='村庄编号'
    $('placeLabel').hidden=true
    $('enter').textContent='返回村庄'
    $('loginHint').textContent='令牌只在本页使用，刷新后需要重新输入。'
  }
  $('connect').oncancel=e=>e.preventDefault()
  $('connect').showModal()
  await new Promise(resolve=>{
    $('login').onsubmit=async e=>{
      e.preventDefault()
      if($('enter').disabled)return
      $('enter').disabled=true
      try{
        online.world=$('worldID').value
        online.token=$('token').value
        const id=existing?$('identity').value:(await gameAPI('/join',{
          mist_only:true,faction_id:$('identity').value,name:$('placeName').value.trim()
        })).city_id
        online.path='/cities/'+id
        online.guide=await gameAPI(online.path+'/guide')
        const city=await gameAPI(online.path)
        await mountCity(city)
        $('retryBuild').onclick=submitPending
        history.replaceState(null,'','?world='+online.world+'&city='+id+location.hash)
        $('token').value=''
        $('connect').close()
        resolve()
        void mountWorldFeatures()
      }catch(error){
        online.token=''
        $('loginHint').className='low'
        $('loginHint').textContent=error.status?error.message:'连接失败，请检查本地服务。'
        $('enter').disabled=false
      }
    }
  })
}

async function mountCity(city){
  online.cityLifetime?.abort()
  online.cityLifetime=new AbortController()
  // Only the authenticated city response can identify our world member.
  online.storageKey=['mist.build.v1',online.world,city.world_player_id,city.id].join(':')
  online.request=readPending()
  applyCity(city)
  if(typeof goldConnect==='function')await goldConnect(city)
  if(typeof trainingConnect==='function')await trainingConnect(city)
  if(typeof marchConnect==='function')marchConnect(city)
  if(typeof campConnect==='function')campConnect()
  if(typeof explorationConnect==='function')explorationConnect()
  if(typeof dispatchConnect==='function')dispatchConnect(city)
  if(typeof settlementConnect==='function')settlementConnect()
  if(typeof marketConnect==='function')marketConnect()
  if(typeof transferConnect==='function')transferConnect()
}

async function switchCity(id){
  if(online.switching||online.expired||id===online.city.id)return
  if(online.saving||online.writes||training?.busy||march?.busy||gold?.busy||
     (typeof governance!=='undefined'&&governance?.busy)||
     (typeof alliancePanel!=='undefined'&&alliancePanel?.busy)||
     (typeof settlement!=='undefined'&&settlement?.busy)){
    liveNotice('操作正在确认，稍后可以切城。')
    $('citySwitch').value=online.city.id
    return
  }
  const main=document.querySelector('main')
  online.switching=true
  main.inert=true
  clearTimeout(online.timer)
  online.read?.abort()
  online.version++
  try{
    const path='/cities/'+id
    const [guide,city]=await Promise.all([gameAPI(path+'/guide'),gameAPI(path)])
    if(city.world_player_id!==online.city.world_player_id||!guide.cities?.some(c=>c.id===id))throw new Error('无法切换到该城。')
    online.cityVersion++
    clearWorldFeatures()
    document.querySelectorAll('dialog[open]').forEach(dialog=>dialog.close())
    online.path=path
    online.guide=guide
    refreshOnlineMap(true)
    town.selected=0
    town.plot=mainPlot
    town.plan=null
    await mountCity(city)
    history.replaceState(null,'','?world='+online.world+'&city='+id+location.hash)
    liveNotice(online.request?'已恢复该城待确认的建造请求。':'')
    refresh()
    void mountWorldFeatures()
  }catch(error){
    $('citySwitch').value=online.city.id
    liveNotice(error.message)
  }finally{
    online.switching=false
    main.inert=false
    if(typeof settlement!=='undefined'&&settlement?.capital)void readSettlement(settlement)
    scheduleSync()
  }
}

function refreshOnlineMap(center){
  const {x,y}=center?online.guide.home:focusCell||online.guide.home
  land.length=0
  chunks.clear()
  miniature=null
  makeWorld()
  focusCell=at(x,y)
  if(center)camera={x:x+.5,y:y+.5}
  if(inWorld)locate(focusCell,false)
}

function clearWorldFeatures(){
  online.features?.dispose()
  online.features=null
}

function mountWorldFeatures(){
  const flags=document.querySelector('main').dataset
  if(flags.worldNotices!=='true'&&flags.encyclopedia!=='true')return
  clearWorldFeatures()
  const {world,token,path,storageKey}=online
  const mounted=[]
  const features=online.features={
    dispose(){for(const unmount of mounted)unmount()}
  }
  const current=()=>online.features===features&&!online.expired&&online.token===token&&
    online.world===world&&online.path===path&&online.storageKey===storageKey
  const read=async(route,signal)=>{
    if(!current())throw Object.assign(new Error('Session ended'),{status:401})
    try{
      return await gameAPI(route,null,AbortSignal.any([signal,AbortSignal.timeout(10000)]))
    }catch(error){
      error.error_code=error.code
      throw error
    }
  }
  const mount=async(file,id,setup)=>{
    try{
      const module=await import('./world-features/'+file)
      if(!current())return
      const host=$(id),unmount=setup(module,host)
      host.hidden=false
      mounted.push(()=>{unmount();host.hidden=true})
    }catch{
      // An unavailable optional module leaves the city ready to play.
    }
  }
  if(flags.worldNotices==='true')void mount('notices.mjs','noticeTools',({mountNotices},host)=>
    mountNotices(host,{
      bannerHost:$('worldNoticesBanner'),
      read:async(after,signal)=>(await read('/brief'+(after?'?after='+after:''),signal)).notices,
      blocked:()=>!current()||document.querySelector('dialog[open]')||online.saving||online.request||
        (typeof march!=='undefined'&&(march?.pending||march?.busy))||
        (typeof training!=='undefined'&&(training?.pending||training?.busy))||
        (typeof gold!=='undefined'&&(gold?.pending||gold?.busy)),
      openMap:()=>$('worldTab').click(),
      // The existing stock tick runs this deadline without a second poller.
      schedule(run,delay){
        const at=performance.now()+delay
        features.noticeTick=()=>{
          if(performance.now()<at)return
          features.noticeTick=null
          run()
        }
        return ()=>{features.noticeTick=null}
      }
    }))
  if(flags.encyclopedia==='true')void mount('encyclopedia.mjs','encyclopediaTools',({mountBook},host)=>
    mountBook(host,{
      catalog:online.guide.catalog,options:typeof training==='undefined'?[]:training?.options,
      speed:()=>online.base?.speed||1,trainingOpen:typeof training!=='undefined'&&training?.enabled,
      readSupplement:signal=>read(path+'/encyclopedia',signal)
    }))
}

// Always start from the same server estimate. Repeated frames must not
// accumulate rounding errors or advance an unprocessed event.
function project(base,now){
  const seconds=BigInt(Math.max(0,Math.floor((Math.min(now,base.until)-base.start)*(base.speed||1)/1000)))
  return base.stock.map((amount,i)=>{
    const gain=seconds*base.rate[i]+base.carry[i]
    const value=amount+gain/3600n
    return value>=base.caps[i]?base.caps[i]:value
  })
}

function updateStock(){
  if(online.features){
    if(online.expired||!online.token)clearWorldFeatures()
    else if(!document.hidden)online.features.noticeTick?.()
  }
  const base=online.base
  if(!base||document.hidden)return
  const now=performance.now()
  town.stock=project(base,now).map(n=>Number(n)/1e6)
  if(now>=base.until){
    online.needsSync=true
    $('liveStatus').textContent='结算中'
  }
}

function renderSpeed(){
  const speed=online.city.play_speed
  $('playSpeed').hidden=!speed
  if(!speed)return
  const select=$('speedValue')
  select.value=String(speed)
  select.disabled=online.changingSpeed
  $('speedDown').disabled=!!online.changingSpeed||speed===1
  $('speedUp').disabled=!!online.changingSpeed||speed===60
  select.onchange=()=>changeSpeed(Number(select.value))
  $('speedDown').onclick=()=>changeSpeed(Number(select.options[select.selectedIndex-1].value))
  $('speedUp').onclick=()=>changeSpeed(Number(select.options[select.selectedIndex+1].value))
}

async function changeSpeed(speed){
  if(online.saving||online.request||online.expired||online.changingSpeed){
    renderSpeed()
    return
  }
  online.changingSpeed=true
  online.saving=true
  online.version++
  clearTimeout(online.timer)
  online.read?.abort()
  renderSpeed()
  try{
    applyCity(await gameAPI(online.path+'/play-speed',{speed}))
    liveNotice('世界速度 '+online.city.play_speed+'× · 离线继续生效，耗时按现实时间显示。')
  }catch(error){
    online.needsSync=true
    liveNotice('速度尚未确认，正在同步。'+error.message)
  }finally{
    online.saving=false
    online.changingSpeed=false
    renderSpeed()
    scheduleSync()
    refresh()
  }
}

function applyCity(city){
  if(online.path!=='/cities/'+city.id)return
  // A request from another panel may finish after a newer march snapshot.
  const prev=online.city
  if(prev?.read_rev&&city.read_rev&&prev.id===city.id&&prev.world_player_id===city.world_player_id&&
     BigInt(city.read_rev)<BigInt(prev.read_rev))return
  online.city=city
  const speed=city.play_speed||1
  renderSpeed()
  const e=city.economy
  online.rates=units(e.rate_per_hour)
  online.caps=[Number(e.warehouse_capacity)/1e6,Number(e.granary_capacity)/1e6]
  const start=performance.now()
  const event=city.projection.next_event
  const until=city.pending_events?start:event?start+(Date.parse(event)-Date.parse(city.estimated_at))/speed:Infinity
  online.base={start,until,speed,stock:resourceKeys.map(k=>BigInt(e.balance[k])),
    carry:city.projection.carry.map(BigInt),rate:resourceKeys.map(k=>BigInt(e.rate_per_hour[k])),
    caps:resourceKeys.map(k=>BigInt(k==='crop'?e.granary_capacity:e.warehouse_capacity))}
  online.needsSync=until<=start
  online.failures=0
  online.pendingReads=city.pending_events?(online.pendingReads||0)+1:0
  online.disconnected=false
  town.stock=units(e.balance)
  town.plots.fill(null)
  town.job=null
  const job=city.active_order
  for(const site of city.buildings){
    const {slot,code,level}=site
    if(slot<=18){
      town.types[slot-1]=resourceKeys.indexOf(code)
      town.levels[slot-1]=level
    }else if(level)town.plots[slot-19]={key:code,level}
    if(job?.building_id===site.id){
      town.job=slot<=18?{field:slot-1}:{plot:slot-19,key:code}
      town.job.due=start+(Date.parse(job.finish_at)-Date.parse(city.estimated_at))/speed
    }
  }
  $('liveStatus').hidden=false
  $('liveStatus').textContent='人口 '+e.population+' · '+(city.pending_events?'结算中':'实时')
  if(typeof governanceCityChanged==='function')governanceCityChanged()
  if(typeof goldCityChanged==='function')goldCityChanged()
  if(typeof trainingCityChanged==='function')trainingCityChanged()
  if(typeof marchCityChanged==="function")marchCityChanged()
  if(typeof campCityChanged==="function")void campCityChanged()
  if(typeof dispatchChanged==="function")dispatchChanged()
}

function liveProject(){
  if(inVillage)return {...selectedProject(),slot:town.plot+19}
  return {key:resourceKeys[town.types[town.selected]],level:town.levels[town.selected],slot:town.selected+1}
}

function missingRequirement(key,level){
  const req={...online.guide.catalog[key].requirements}
  if(level===0&&!isUnique(key)&&town.plots.some(p=>p?.key===key))req[key]=key==='hide'?10:20
  for(const [code,n] of Object.entries(req)){
    const type=resourceKeys.indexOf(code)
    const met=type>=0?town.levels.some((l,i)=>town.types[i]===type&&l>=n):
      town.plots.some(p=>p?.key===code&&p.level>=n)
    if(!met)return '需'+(type>=0?names[type]:buildings[code][0])+n+'级'
  }
  return ''
}

function clockLabel(seconds){
  const n=Math.max(0,Math.ceil(seconds)),two=v=>String(v).padStart(2,'0')
  return Math.floor(n/3600)+':'+two(Math.floor(n/60)%60)+':'+two(n%60)
}
function livePanel(now){
  if(typeof goldRender==="function")goldRender()
  if(typeof trainingRender==="function")trainingRender()
  const {key,level}=liveProject(),job=town.job
  if(key==='residence'&&typeof settlement!=='undefined'&&settlement?.capital){
    $('effect').textContent='拓荒'
    $('income').textContent=level?'已解锁 · 行宫入口可派队':'1 级开放'
  }
  const catalog=online.guide.catalog[key],next=catalog?.levels[level],prior=catalog?.levels[level-1]
  const amounts=next?units(next.cost):[]
  const need=next?missingRequirement(key,level):''
  const issue=online.saving?'正在提交':online.request?'等待确认':online.needsSync?'同步中':job?'施工中':key&&!next?'已满级':need||
    (amounts.some((v,i)=>v>capacity(town,i))?'需扩仓':!canBuy(amounts)?'资源不足':'')
  if(!inVillage)$('income').textContent=(prior?.value??3)+(next?' → '+next.value:'')
  else if(next&&next.value){
    const storage=['warehouse','granary'].includes(key)
    $('effect').textContent=storage?'容量':'产量加成'
    $('income').textContent=(prior?.value||0)+' → '+next.value+(storage?'':'%')
  }else if(key&&!['main','warehouse','granary','mill','bakery','sawmill','brickworks','foundry','residence'].includes(key)){
    $('income').textContent='仅开放建造'
  }
  $('costLabel').textContent=next?'消耗 · 人口 +'+(next.population-(prior?.population||0)):key?'已达上限':'尚未选择'
  document.querySelector('#price .prices').style.display=next?'flex':'none'
  amounts.forEach((n,i)=>{
    $('cost'+i).textContent=n
    $('cost'+i).classList.toggle('low',n>town.stock[i])
  })
  $('duration').textContent=job?jobLabel(job):'建造耗时'
  $('time').textContent=job?(job.due>now?clockLabel((job.due-now)/1000):'结算中'):
    next?clockLabel(next.seconds_by_main[town.plots[mainPlot].level-1]/online.base.speed):'—'
  $('build').disabled=!!issue
  $('build').textContent=issue||(!key?'选择建筑':level||!inVillage?'升级至 '+(level+1)+' 级':'建造'+buildings[key][0])
}

function liveNotice(message){
  $('notice').hidden=!message
  $('noticeText').textContent=message
  $('retryBuild').hidden=!online.request||online.saving
}

// sessionStorage survives a reload while keeping separate tabs independent.
// Reconstruct only the four public fields, never persist authentication data.
function readPending(){
  try{
    const pending=JSON.parse(sessionStorage.getItem(online.storageKey))
    if(!pending)return null
    const {slot,code,target_level,request_id}=pending
    if(Number.isInteger(slot)&&slot>=1&&slot<=40&&
        typeof code==='string'&&Object.hasOwn(online.guide.catalog,code)&&
        Number.isInteger(target_level)&&target_level>=1&&target_level<=20&&
        typeof request_id==='string'&&/^[!-~]{1,64}$/.test(request_id)){
      return {slot,code,target_level,request_id}
    }
  }catch{
    // A blocked storage write will also stop a new submission below.
  }
  return null
}

function liveBuild(){
  if(online.saving||online.request||town.job||$('build').disabled)return
  const {key,slot,level}=liveProject()
  if(!key)return openList()
  const request={slot,code:key,target_level:level+1,request_id:crypto.randomUUID()}
  try{
    sessionStorage.setItem(online.storageKey,JSON.stringify(request))
  }catch{
    liveNotice('无法保存请求编号，尚未下单。请允许本页使用会话存储。')
    return
  }
  online.request=request
  return submitPending()
}

async function submitPending(){
  const request=online.request
  if(!request||online.saving)return
  online.saving=true
  online.version++
  clearTimeout(online.timer)
  online.read?.abort()
  liveNotice('正在确认建造订单…')
  refresh()
  let message=''
  try{
    for(let attempt=0;attempt<4;attempt++){
      try{
        const order=await gameAPI(online.path+'/buildings',request)
        if(!order?.id)throw new Error('Missing order')
        if(town.plot===request.slot-19)town.plan=null
        break
      }catch(error){
        if(error.status===401||error.status===403){
          message='身份验证已失效，请刷新后重新进入原村庄。'
          return
        }
        if(error.status&&!error.retryable){
          message=error.message
          break
        }
        if(attempt===3||error.retryAfter>8){
          message='订单尚未确认，已保留原请求编号。'
          return
        }
        liveNotice('订单尚未确认，正在重试（'+(attempt+1)+'/3）…')
        const wait=Math.max(500*2**attempt,(error.retryAfter||0)*1000)
        await new Promise(resolve=>setTimeout(resolve,wait+Math.random()*250))
      }
    }
    // Once POST has a definitive answer, a failed GET only retries the read.
    online.request=null
    try{sessionStorage.removeItem(online.storageKey)}catch{ /* same-key replay remains safe */ }
    try{
      applyCity(await gameAPI(online.path))
    }catch{
      online.needsSync=true
      message=message||'订单已确认，正在同步村庄进度。'
    }
  }finally{
    online.saving=false
    scheduleSync()
    liveNotice(message)
    refresh()
  }
}

function scheduleSync(){
  clearTimeout(online.timer)
  if(document.hidden||online.saving||online.read||online.expired||online.switching)return
  const remaining=online.base.until-performance.now()
  const retries=Math.max(online.failures,online.pendingReads-1)
  const retry=Math.min(30000,1000*2**Math.min(5,retries))
  const delay=remaining<=0||online.needsSync||online.disconnected
    ?Math.min(retry,remaining>0?remaining:Infinity)
    :Math.min(remaining,30000+Math.random()*1500)
  online.timer=setTimeout(syncCity,delay)
}

async function syncCity(){
  if(document.hidden||online.saving||online.read||online.expired||online.switching)return
  clearTimeout(online.timer)
  const version=online.version
  const read=online.read=new AbortController()
  try{
    const city=await gameAPI(online.path,null,AbortSignal.any([read.signal,AbortSignal.timeout(10000)]))
    if(version!==online.version)return
    const recovered=online.disconnected||online.needsSync
    applyCity(city)
    if(!online.request&&recovered)liveNotice('')
    refresh()
  }catch(error){
    if(version!==online.version)return
    online.disconnected=true
    online.failures++
    const capital=online.guide.cities?.find(c=>c.capital)
    if((error.status===403||error.status===404)&&capital&&capital.id!==online.city.id){
      await switchCity(capital.id)
      if(online.city.id===capital.id)liveNotice('原分城已无法访问，已返回首都。')
      return
    }
    if(error.status===401||error.status===403){
      online.expired=true
      online.needsSync=true
      online.base=null
      online.token=''
      clearWorldFeatures()
      if(typeof marchCityChanged==='function')marchCityChanged()
      if(typeof campCityChanged==='function')void campCityChanged()
      if(typeof dispatchChanged==='function')dispatchChanged()
      liveNotice('身份已失效，请刷新后重新进入。')
      refresh()
    }else if(!online.request){
      liveNotice('连接中断，正在重试。当前资源为预估值。')
    }
  }finally{
    online.read=null
    scheduleSync()
  }
}

function pollCity(){
  setInterval(updateStock,200)
  if(online.features){
    window.addEventListener('pagehide',clearWorldFeatures)
    window.addEventListener('pageshow',event=>{if(event.persisted&&!online.expired)mountWorldFeatures()})
  }
  document.addEventListener('visibilitychange',()=>{
    if(document.hidden)clearTimeout(online.timer)
    else return syncCity()
  })
  window.addEventListener('focus',syncCity)
  window.addEventListener('online',syncCity)
  scheduleSync()
}
