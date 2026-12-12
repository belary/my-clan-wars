'use strict'
// Only the loopback Go server at /play/ uses a real world. The file preview
// never reads a token, makes API requests, or commits local changes.
const online=location.pathname==='/play/'&&/^https?:$/.test(location.protocol)
  ? {version:0,saving:false,request:null}:null
const resourceKeys=['wood','clay','iron','crop']
const units=values=>resourceKeys.map(key=>Number(values[key])/1e6)

async function gameAPI(path,body){
  const response=await fetch('/api/v1/worlds/'+online.world+path,{
    method:body?'POST':'GET',cache:'no-store',signal:AbortSignal.timeout(10000),
    headers:{Authorization:'Bearer '+online.token,'Content-Type':'application/json'},
    body:body?JSON.stringify(body):undefined
  })
  const result=await response.json()
  if(!response.ok){
    const messages={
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
    error.status=response.status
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
        applyCity(await gameAPI(online.path))
        history.replaceState(null,'','?world='+online.world+'&city='+id+location.hash)
        $('token').value=''
        $('connect').close()
        resolve()
      }catch(error){
        online.token=''
        $('loginHint').className='low'
        $('loginHint').textContent=error.status?error.message:'连接失败，请检查本地服务。'
        $('enter').disabled=false
      }
    }
  })
}

function applyCity(city){
  const e=city.economy
  online.rates=units(e.rate_per_hour)
  online.caps=[Number(e.warehouse_capacity)/1e6,Number(e.granary_capacity)/1e6]
  town.stock=units(e.balance)
  town.plots.fill(null)
  town.job=null
  const job=city.orders.find(o=>o.status===0)
  for(const site of city.buildings){
    const {slot,code,level}=site
    if(slot<=18){
      town.types[slot-1]=resourceKeys.indexOf(code)
      town.levels[slot-1]=level
    }else if(level)town.plots[slot-19]={key:code,level}
    if(job?.building_id===site.id){
      town.job=slot<=18?{field:slot-1}:{plot:slot-19,key:code}
      town.job.due=performance.now()+Date.parse(job.finish_at)-Date.parse(city.estimated_at)
    }
  }
  $('liveStatus').hidden=false
  $('liveStatus').textContent='人口 '+e.population+' · '+(city.pending_events?'结算中':'实时')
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
  const {key,level}=liveProject(),job=town.job
  const catalog=online.guide.catalog[key],next=catalog?.levels[level],prior=catalog?.levels[level-1]
  const amounts=next?units(next.cost):[]
  const need=next?missingRequirement(key,level):''
  const issue=online.saving?'正在提交':job?'施工中':key&&!next?'已满级':need||
    (amounts.some((v,i)=>v>capacity(town,i))?'需扩仓':!canBuy(amounts)?'资源不足':'')
  if(!inVillage)$('income').textContent=(prior?.value??3)+(next?' → '+next.value:'')
  else if(next&&next.value){
    const storage=['warehouse','granary'].includes(key)
    $('effect').textContent=storage?'容量':'产量加成'
    $('income').textContent=(prior?.value||0)+' → '+next.value+(storage?'':'%')
  }else if(key&&!['main','warehouse','granary','mill','bakery','sawmill','brickworks','foundry'].includes(key)){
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
    next?clockLabel(next.seconds_by_main[town.plots[mainPlot].level-1]):'—'
  $('build').disabled=!!issue
  $('build').textContent=issue||(!key?'选择建筑':level||!inVillage?'升级至 '+(level+1)+' 级':'建造'+buildings[key][0])
}

function liveNotice(message){
  $('notice').hidden=!message
  $('notice').textContent=message
}
async function liveBuild(){
  if(online.saving||town.job||$('build').disabled)return
  const {key,slot,level}=liveProject()
  if(!key)return openList()
  const prev=online.request
  if(!prev||prev.slot!==slot||prev.code!==key||prev.target_level!==level+1){
    online.request={slot,code:key,target_level:level+1,request_id:crypto.randomUUID()}
  }
  online.saving=true
  online.version++
  liveNotice('')
  refresh()
  try{
    await gameAPI(online.path+'/buildings',online.request)
    if(town.plot===slot-19)town.plan=null
    applyCity(await gameAPI(online.path))
    online.request=null
  }catch(error){
    liveNotice(error.status?error.message:'未收到确认。正在同步进度，重试同一操作不会重复扣款。')
    if(error.status&&error.status<500)online.request=null
  }finally{
    online.saving=false
    refresh()
  }
}

async function pollCity(){
  const soon=town.job&&town.job.due-performance.now()<5000
  setTimeout(async()=>{
    const version=online.version
    if(!online.saving&&!document.hidden){
      try{
        const city=await gameAPI(online.path)
        if(version===online.version){
          applyCity(city)
          if(online.disconnected||town.job)liveNotice('')
          online.disconnected=false
          refresh()
        }
      }catch(error){
        if(version===online.version){
          online.disconnected=true
          liveNotice(error.status?error.message:'连接中断，正在重试。当前显示上次同步的进度。')
        }
      }
    }
    pollCity()
  },soon?1000:4000)
}
