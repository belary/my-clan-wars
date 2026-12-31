'use strict'

let campMap
const campResources={wood:'木材',clay:'黏土',iron:'铁矿',crop:'粮食'}

function resourceAt(x,y){
 return campMap?.cells.get(x+','+y)?.resource
}
function campAt(x,y){
 return campMap?.cells.get(x+','+y)?.camp
}
function campClock(camp){
 if(!camp.ready_at)return 0
 return Math.max(0,Math.ceil((Date.parse(camp.ready_at)-campMap.clock-(performance.now()-campMap.start)*campMap.speed)/1000/campMap.speed))
}
function campMapVisible(){
 return document.querySelector('main').classList.contains('chart')
}
function campGuideKey(){
 return online.city.read_rev+':'+(online.city.play_speed||1)+':'+Math.floor(performance.now()/15000)
}
function campSetGuide(s,guide){
 s.clock=Date.parse(guide.server_time)
 s.start=performance.now()
 s.speed=online.city.play_speed||1
 s.objective=guide.objective
 s.season=guide.season
 if(s.season&&!s.season.syncing&&!s.season.finalizing&&!s.season.result){
  s.lastSeasonRanks=s.season.ranks||[]
  s.lastSeasonTime=guide.server_time
 }
 online.guide.season=guide.season
 if(JSON.stringify(guide.cities)!==JSON.stringify(online.guide.cities)){
  online.guide.cities=guide.cities
  renderCitySwitch()
 }
 online.guide.objective=guide.objective
 renderSiegeObjective(s)
 const cells=new Map(guide.cells.filter(cell=>cell.camp||cell.resource).map(cell=>[cell.x+','+cell.y,cell]))
 for(const [key,button] of s.markers){
  const next=cells.get(key)
  if(next&&(next.camp?.code===button.dataset.camp&&next.resource?.code===button.dataset.resource))continue
  button.remove()
  s.markers.delete(key)
 }
 for(const [key,cell] of cells){
  if(s.markers.has(key))continue
  const button=document.createElement('button')
  button.type='button'
  button.className='campMarker'
  if(cell.resource){
   button.textContent=campResources[cell.resource.code][0]
   button.dataset.resource=cell.resource.code
  }else{
   button.textContent='⚑'
   button.dataset.camp=cell.camp.code
  }
  button.onclick=()=>locate(at(cell.x,cell.y),false)
  $('campMarkers').append(button)
  s.markers.set(key,button)
 }
 s.cells=cells
}
function campText(id,value){
 const el=$(id)
 if(el.textContent!==value)el.textContent=value
}
function campSelectionChanged(){
 const s=campMap
 const camp=online?.token&&!online.expired&&focusCell?campAt(focusCell.x,focusCell.y):null
 const panel=$('campBrief')
 const site=online?.token&&!online.expired&&focusCell?resourceAt(focusCell.x,focusCell.y):null
 panel.hidden=!camp&&!site
 $('landInfo').classList.toggle('campSelected',!!(camp||site))
 if(site){
  const left=campClock(site)
  campText('landName',site.name)
  campText('landOwner','个人资源点')
  campText('campDescription','抵达装货后返回，4 游戏小时后恢复。')
  campText('campProfile',campResources[site.code]+' · 每趟最多 '+trainingAmount(site.cap))
  campText('campStatus',left?'恢复中 · '+clockLabel(left):'可采集')
  if($('inspect').open){
   campText('inspectTitle',site.name+' ('+focusCell.x+', '+focusCell.y+')')
   campText('landText',$('campProfile').textContent+' · '+$('campStatus').textContent)
   $('inspectFields').hidden=true
  }
 }else if(camp){
  const threat=['','低','中','高'][camp.threat]
  const resources=camp.resources.map(k=>campResources[k]).join('、')
  campText('landName',camp.name)
  campText('landOwner','中立营地')
  campText('campDescription',camp.description)
  campText('campProfile','威胁 '+threat+' · '+resources+' · 推荐 '+camp.recommended+' 人')
  const left=campClock(camp)
  campText('campStatus',left?'恢复中 · '+clockLabel(left):'可讨伐')
  if($('inspect').open){
   $('inspectTitle').textContent=camp.name+' ('+focusCell.x+', '+focusCell.y+')'
   campText('landText',camp.description+' '+$('campProfile').textContent+' · '+$('campStatus').textContent)
   $('inspectFields').hidden=true
  }
 }
 if(s&&typeof marchMapSelection==='function')marchMapSelection()
}
function campDraw(){
 const s=campMap
 if(!s||!campMapVisible()||!focusCell)return
 const {l,t,w,h}=viewBox()
 for(const [key,button] of s.markers){
  const {x,y,camp,resource}=s.cells.get(key)
  const target=camp||resource
  const u=(x+.5)*unit-l,v=(y+.5)*unit-t
  button.hidden=u<0||u>=w||v<0||v>=h
  button.style.left=u/w*100+'%'
  button.style.top=v/h*100+'%'
  const recovering=campClock(target)>0
  button.classList.toggle('recovering',recovering)
  button.setAttribute('aria-pressed',String(focusCell.x===x&&focusCell.y===y))
  button.title=target.name+' ('+x+', '+y+') · '+(recovering?'恢复中':resource?'可采集':'可讨伐')
  button.setAttribute('aria-label',button.title)
 }
 campSelectionChanged()
}
async function campCityChanged(){
 const s=campMap
 if(!s)return
 if(!online.token||online.expired){
  s.request?.abort()
  $('campMarkers').replaceChildren()
  clearInterval(s.timer)
  campSelectionChanged()
  return
 }
 const cutoff=s.season?.ends_at&&!s.season.result?Date.parse(s.season.ends_at):Infinity
 const cutoffReached=s.clock+(performance.now()-s.start)*s.speed>=cutoff
 const key=campGuideKey()+(cutoffReached?':cutoff':'')
 if(document.hidden||!campMapVisible()||s.key===key||s.request)return
 const request=s.request=new AbortController()
 try{
  const guide=await gameAPI(online.path+'/guide',null,AbortSignal.any([request.signal,AbortSignal.timeout(10000)]))
  if(s!==campMap||online.expired)return
  campSetGuide(s,guide)
  s.key=key
  campDraw()
 }catch{
  // Keep the last server view and retry on the next city sync.
 }finally{
  if(s.request===request)s.request=null
 }
}
function renderSiegeObjective(s){
 const box=$('siegeObjective')
 if(!box)return
 const seasonBox=$('strategicCities')
 if(s.season){
  box.hidden=true
  seasonBox.hidden=false
  const capital=online.guide.cities?.some(c=>c.capital&&c.id===online.city.id)
  const score=document.createElement('div')
  const result=s.season.result
  const ranks=result?.ranks||(s.season.syncing?s.lastSeasonRanks:s.season.ranks)||[]
  const pointsText=units=>{
   const hundredths=BigInt(units)*100n/3600n
   return hundredths/100n+'.'+String(hundredths%100n).padStart(2,'0')
  }
  if(s.season.syncing){
   const previous=s.lastSeasonTime?' · 上次榜单 '+new Date(s.lastSeasonTime).toLocaleString():''
   score.textContent='联盟积分同步中'+previous
  }
  for(const rank of ranks){
   const row=document.createElement('div')
   const points=pointsText(rank.score_units)
   row.textContent=rank.rank+' · '+rank.name+(rank.disbanded?'（已解散）':'')+' · '+points+' 分'+(result?'':' · +'+rank.vp_per_hour+'/游戏小时')
   row.title=rank.score_units+' / 3600 分'
   score.append(row)
  }
  const left=s.season.ends_at?Math.max(0,Math.ceil((Date.parse(s.season.ends_at)-s.clock-(performance.now()-s.start)*s.speed)/1000)):0
  const header=document.createElement('p')
  const closed=!!s.season.ends_at&&left===0
  const winners=result?.winners.map(id=>ranks.find(rank=>rank.alliance_id===id)?.name).filter(Boolean)
  if(result)header.textContent=winners.length?'赛季获胜 · '+winners.join('、'):'赛季结束 · 本季无人获胜'
  else if(closed||s.season.finalizing)header.textContent='赛季结算中'
  else header.textContent=s.season.ends_at?'赛季剩余 '+clockLabel(left)+'（游戏时间）':'赛季待开局'
  const cities=result?.cities||s.season.cities
  if(result){
   const runnerUp=ranks[1]
   const gap=runnerUp&&winners.length===1?' · 领先 '+pointsText(BigInt(ranks[0].score_units)-BigInt(runnerUp.score_units))+' 分':''
   score.prepend('最终排名'+gap)
  }
  const branch=online.guide.cities?.some(c=>!c.capital)
  const protection=cities.map(city=>campClock({ready_at:city.protected_until}))
  const signature=JSON.stringify([s.season,capital,branch,protection,closed])
  if(signature===s.seasonSignature){
   if(s.seasonHeader.textContent!==header.textContent)s.seasonHeader.textContent=header.textContent
   return
  }
  s.seasonHeader=header
  const focused=document.activeElement
  const focusedKey=seasonBox.contains(focused)?focused.dataset.seasonAction:null
  s.seasonSignature=signature
  seasonBox.replaceChildren(header,...cities.map((city,i)=>{
   const row=document.createElement('div')
   const remaining=protection[i]
   const label=city.title+' · '+city.vp_per_hour+' 分/游戏小时'
   row.textContent=label+(city.city_id?' · '+city.name+' ('+city.x+'，'+city.y+') · 城主 '+city.lord+' · '+(s.season.syncing?'联盟待同步':city.alliance||'未结盟')+(!city.alliance&&!s.season.syncing&&!result?' · 当前 +0':''):' · 待拓荒')
   if(!city.city_id)return row
   if(result)row.prepend('截止时 · ')
   if(remaining&&!closed)row.append(' · 保护剩余 '+clockLabel(remaining))
   const locateButton=document.createElement('button')
   locateButton.textContent='定位'
   locateButton.dataset.seasonAction='locate-'+city.slot
   locateButton.onclick=()=>locate(at(city.x,city.y),true)
   row.append(' ',locateButton)
   if(!closed&&capital&&!city.owned){
    const attackButton=document.createElement('button')
    attackButton.textContent='攻城'
    attackButton.dataset.seasonAction='attack-'+city.slot
    attackButton.disabled=remaining>0||branch
    if(branch)attackButton.title='攻城占领需要空闲的分城名额'
    attackButton.onclick=()=>march?.openTarget(city.x,city.y,'siege')
    row.append(' ',attackButton)
   }
   return row
  }),score)
  if(focusedKey)seasonBox.querySelector('[data-season-action="'+focusedKey+'"]')?.focus({preventScroll:true})
  return
 }
 seasonBox.hidden=true
 s.seasonSignature=null
 const o=s.objective
 box.hidden=false
 const remaining=o?campClock({ready_at:o.protected_until}):0
 $('siegeStatus').textContent=o
  ?'世界目标 · '+o.name+'（'+o.x+'，'+o.y+'） · 城主 '+o.lord+(remaining?' · 保护剩余 '+clockLabel(remaining):' · 保护已结束')
  :'世界目标 · 尚无争夺城。第一座分城建成后成为争夺目标。'
 const jump=$('siegeLocate'),attack=$('siegeAttack')
 jump.hidden=!o
 attack.hidden=!o||o.owned||!online.guide.cities?.some(c=>c.capital&&c.id===online.city.id)
 attack.disabled=remaining>0
 jump.onclick=()=>{if(o)locate(at(o.x,o.y),true)}
 attack.onclick=()=>{if(o)march?.openTarget(o.x,o.y,'siege')}
}
function campConnect(){
 const s=campMap={key:campGuideKey(),markers:new Map()}
 campSetGuide(s,online.guide)
 const mapObserver=new MutationObserver(campDraw)
 const viewObserver=new MutationObserver(()=>void campCityChanged())
 const inspectObserver=new MutationObserver(campSelectionChanged)
 mapObserver.observe($('townNames'),{childList:true})
 viewObserver.observe(document.querySelector('main'),{attributes:true,attributeFilter:['class']})
 inspectObserver.observe($('inspect'),{attributes:true,attributeFilter:['open']})
 s.timer=setInterval(()=>{
  if(!document.hidden&&campMapVisible()){
   campDraw()
   renderSiegeObjective(s)
   void campCityChanged()
  }
 },1000)
 online.cityLifetime.signal.addEventListener('abort',()=>{
  s.request?.abort()
  clearInterval(s.timer)
  mapObserver.disconnect()
  viewObserver.disconnect()
  inspectObserver.disconnect()
  $('campMarkers').replaceChildren()
 },{once:true})
}
