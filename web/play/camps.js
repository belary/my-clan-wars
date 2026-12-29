'use strict'

let campMap
const campResources={wood:'木材',clay:'黏土',iron:'铁矿',crop:'粮食'}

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
 return online.city.read_rev+':'+(online.city.play_speed||1)
}
function campSetGuide(s,guide){
 s.clock=Date.parse(guide.server_time)
 s.start=performance.now()
 s.speed=online.city.play_speed||1
 const cells=new Map(guide.cells.filter(cell=>cell.camp).map(cell=>[cell.x+','+cell.y,cell]))
 for(const [key,button] of s.markers){
  if(cells.has(key))continue
  button.remove()
  s.markers.delete(key)
 }
 for(const [key,cell] of cells){
  if(s.markers.has(key))continue
  const button=document.createElement('button')
  button.type='button'
  button.className='campMarker'
  button.textContent='⚑'
  button.dataset.camp=cell.camp.code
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
 panel.hidden=!camp
 $('landInfo').classList.toggle('campSelected',!!camp)
 if(camp){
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
  const {x,y,camp}=s.cells.get(key)
  const u=(x+.5)*unit-l,v=(y+.5)*unit-t
  button.hidden=u<0||u>=w||v<0||v>=h
  button.style.left=u/w*100+'%'
  button.style.top=v/h*100+'%'
  const recovering=campClock(camp)>0
  button.classList.toggle('recovering',recovering)
  button.setAttribute('aria-pressed',String(focusCell.x===x&&focusCell.y===y))
  button.title=camp.name+' ('+x+', '+y+') · '+(recovering?'恢复中':'可讨伐')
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
 const key=campGuideKey()
 if(document.hidden||!campMapVisible()||s.key===key||s.request)return
 const request=s.request=new AbortController()
 try{
  const guide=await gameAPI(online.path+'/guide',null,AbortSignal.any([request.signal,AbortSignal.timeout(10000)]))
  if(s!==campMap||online.expired||key!==campGuideKey())return
  campSetGuide(s,guide)
  s.key=key
  campDraw()
 }catch{
  // Keep the last server view and retry on the next city sync.
 }finally{
  if(s.request===request)s.request=null
 }
}
function campConnect(){
 const s=campMap={key:campGuideKey(),markers:new Map()}
 campSetGuide(s,online.guide)
 new MutationObserver(campDraw).observe($('townNames'),{childList:true})
 new MutationObserver(()=>void campCityChanged()).observe(document.querySelector('main'),{attributes:true,attributeFilter:['class']})
 new MutationObserver(campSelectionChanged).observe($('inspect'),{attributes:true,attributeFilter:['open']})
 s.timer=setInterval(()=>{
  if(!document.hidden&&campMapVisible())campDraw()
 },1000)
}
