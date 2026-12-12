'use strict'
// Offline cartography. World locations are 0-based, with north at the top.
const side=128, unit=32, land=[], chunks=new Map()
let inWorld=false, clearSea=false, gridOn=false, lastBase
let camera={x:61.5,y:63.5}, focusCell, drag, hover, zoom=1
const chartScales=[20,32,44]
const kinds={
  meadow:['平原',[4,4,4,6]], wood:['森林',[5,3,4,6]], clay:['红土丘陵',[3,5,4,6]],
  ore:['矿脉',[4,3,5,6]], wheat:['沃野',[3,3,3,9]], grain:['粮谷',[1,1,1,15]],
  peak:['雪山'],sea:['海域'],fog:['未探索区域']
}
const places=[
  [61,63,'白桦堡','plain'],[68,58,'麦穗湾','grain'],
  [56,62,'赤帆港'],[66,64,'星落镇'],[63,57,'风铃港'],[70,60,'暮松镇'],
  [72,55,'霜石堡'],[58,68,'青鳞港'],[52,59,'绯月湾']
]
const base=()=>town===towns.plain?'plain':'grain'
const here=()=>places[base()==='plain'?0:1]
const owned=p=>p.home===base()
const clamp=(n,min=0,max=side-1)=>Math.max(min,Math.min(max,n))
const at=(x,y)=>land[clamp(y)*side+clamp(x)]
function hash(x,y,k=0){
  let h=Math.imul(x+819,k+1929739)^Math.imul(y+317,7919251)^Math.imul(k,374761393)
  h=Math.imul(h^(h>>>16),0x45d9f3b)
  h=Math.imul(h^(h>>>16),0x45d9f3b)
  return ((h^(h>>>16))>>>0)/4294967296
}
function noise(x,y,k){
  const i=Math.floor(x),j=Math.floor(y),a=x-i,b=y-j
  return (hash(i,j,k)*(1-a)+hash(i+1,j,k)*a)*(1-b)+(hash(i,j+1,k)*(1-a)+hash(i+1,j+1,k)*a)*b
}
function makeWorld(){
  if(online){
    const {home,cells}=online.guide
    places[0]=[home.x,home.y,home.village,'plain']
    for(let y=0;y<side;y++)for(let x=0;x<side;x++)land.push({x,y,kind:'fog',h:-.65})
    for(const {x,y,kind,village} of cells){
      Object.assign(at(x,y),{kind,fields:kinds[kind][1],name:village,
        home:x===home.x&&y===home.y?'plain':undefined,h:kind==='sea'?-.68:.75})
    }
    return
  }
  // Shape the demonstration archipelago around the two starting villages.
  const islands=[[61,63,3.4,2.65],[59.8,64.3,1.8,1.7],[62.3,61.9,1.65,2.1],
    [55.3,61.4,2.25,2.45],[55.3,66.5,2.2,1.85],[67.1,64.2,2.15,2.4],
    [67.8,58.2,3.5,2.55],[63,57,1.9,1.6],[71.5,55.3,2.35,1.9],
    [58,68.4,2.1,1.6],[64.6,66.9,1.25,1.08],[66.4,60.3,1.23,1.2]]
  for(let y=0;y<side;y++)for(let x=0;x<side;x++){
    const r=hash(x,y),s=hash(x,y,5)
    let h=(noise(x/4.8,y/4.8,3)-.53)*2.4+(noise(x/2.5,y/2.5,4)-.5)*.9
    if(x>=53&&x<=73&&y>=54&&y<=68){
      h=Math.max(...islands.map(([a,b,w,d])=>(1-Math.hypot((x-a)/w,(y-b)/d))*1.9))
    }
    h=clamp(h+(s-.5)*.51,-.88,.95)
    let kind=r<.25?'wood':r<.36?'peak':r<.45?'ore':r<.51?'clay':r<.64?'wheat':r<.66?'grain':'meadow'
    land.push({x,y,h,kind})
  }
  for(const [x,y,kind] of [
    [60,62,'wood'],[61,62,'wood'],[62,61,'peak'],[63,61,'peak'],[62,62,'peak'],
    [63,62,'ore'],[62,63,'meadow'],[63,63,'wood'],[60,63,'meadow'],[59,63,'wood'],
    [60,64,'wheat'],[61,64,'meadow'],[62,64,'grain'],[63,64,'clay'],[59,64,'wood'],
    [60,65,'wood'],[61,65,'wood'],[55,61,'peak'],[56,61,'wood'],[55,62,'wood'],
    [66,63,'wood'],[67,63,'peak'],[67,65,'wood'],[66,65,'wheat'],[58,63,'sea'],[62,65,'sea'],[61,61,'meadow'],[60,61,'wood'],[64,63,'sea'],
    [65,63,'sea'],[64,64,'sea'],[65,64,'sea'],[58,62,'sea'],[64,62,'sea'],[68,57,'meadow'],[67,58,'wood']
  ]){
    const p=at(x,y)
    p.kind=kind
    p.h=kind==='sea'?-.65:Math.max(p.h,.44)
  }
  for(const [x,y,name,home] of places){
    Object.assign(at(x,y),{name,home,kind:home==='grain'?'grain':'meadow',h:.95})
  }
  for(const p of land){
    if(p.h<0){
      p.kind='sea'
      p.h=Math.min(-.16,p.h)
    }else p.h=Math.max(.34,p.h)
    if(!p.name&&p.h>.48&&hash(p.x,p.y,7)<.023&&Math.hypot(p.x-63,p.y-61)>13){
      p.name='远帆村'
      p.kind='meadow'
    }
    p.fields=kinds[p.kind][1]
  }
}
function known(p){
  if(online)return p.kind!=='fog'
  const [x,y]=here()
  return clearSea||Math.hypot((p.x-x)/7.9,(p.y-y)/4.25)<1+(hash(p.x,p.y,8)-.5)*.21
}
function visible(p){
  return known(p)?p:{x:p.x,y:p.y,kind:'fog'}
}
function heightAt(x,y){
  const a=x/unit-.5,b=y/unit-.5,i=Math.floor(a),j=Math.floor(b),u=a-i,v=b-j
  return (at(i,j).h*(1-u)+at(i+1,j).h*u)*(1-v)+(at(i,j+1).h*(1-u)+at(i+1,j+1).h*u)*v
}
function chunk(cx,cy){
  const key=cy*32+cx
  if(chunks.has(key))return chunks.get(key)
  const cv=document.createElement('canvas')
  cv.width=cv.height=128
  const g=cv.getContext('2d'),image=g.createImageData(128,128),data=image.data
  for(let y=0;y<128;y++)for(let x=0;x<128;x++){
    const a=cx*128+x,b=cy*128+y,r=hash(a,b,2)
    const v=noise(a/8,b/8,11),w=noise(a/3,b/3,19)
    const h=heightAt(a,b)+(v-.5)*.21+(w-.5)*.1
    const ripple=hash(Math.floor(a/4),b,21)
    const grass=noise(a/12,b/10,22)
    let c
    if(h<-.13){
      c=h<-.68?0x237da0:h<-.47?0x258fa9:h<-.28?0x35acb5:0x56c6be
      if(ripple>.977&&r>.19)c=h<-.47?0x47a9bf:0x90e2d2
      if(ripple<.012)c=0x2a91ac
    }else if(h<-.06)c=0x8ce1d1
    else if(h<-.02)c=0xe2fff1
    else if(h<.045)c=0xffebae
    else if(h<.11)c=0xe3b574
    else if(h<.17)c=0xab7448
    else if(h<.215)c=0x7c9b42
    else{
      c=grass<.25?0x94be58:grass>.72?0xafd565:0xa3cd62
      if(r<.022)c=0xc7e379
      if(ripple>.98&&r>.3)c=0x92bb50
    }
    const k=4*(y*128+x)
    data[k]=c>>16;data[k+3]=255
    data[k+1]=(c>>8)&255;data[k+2]=c&255
  }
  g.putImageData(image,0,0)
  if(chunks.size>=72)chunks.delete(chunks.keys().next().value)
  chunks.set(key,cv)
  return cv
}
function mountain(x,y,h){
  const w=Math.floor(h*.73)
  oval(x,y,w,3,'#77934b')
  for(let k=0;k<h;k++){
    const t=k/h,half=Math.floor(w*(1-t)+Math.sin(k*1.2)*.8)
    const a=x+Math.floor(k/6),z=y-k,l=a-half
    const snow=t>.61
    rect(l,z,half*2+1,1,'#414757')
    if(half>0){
      rect(l+1,z,half*2-1,1,snow?'#accdd8':'#60647a')
      rect(l+1,z,half,1,snow?'#fffee2':'#a0a1a3')
      if(half>3){
        if(t<.6)rect(l+2,z,Math.max(1,Math.floor(half*.32)),1,'#bec2ad')
        rect(a-1,z,2,1,snow?'#def1ee':'#83899a')
        rect(a+Math.floor(half*.53),z,1,1,snow?'#87a8c2':'#515469')
      }
    }
  }
  rect(x-1,y-Math.round(h*.61),2,3,'#fff5dd')
}
function crystal(x,y){
  oval(x,y,7,3,'#54676a')
  for(let j=-1;j<=1;j++){
    const h=j===0?15:9,a=x+j*4
    for(let k=0;k<h;k++){
      const w=k<h-4?2:Math.floor((h-k)/2)
      rect(a-w,y-k,2*w+1,1,'#284a6e')
      if(w>0)rect(a-w+1,y-k,w,1,'#a0fcff')
      if(w>1)rect(a+1,y-k,1,1,'#23c6d6')
    }
  }
  star(x+6,y-13)
}
function drawPlace(p,x,y){
  const mine=owned(p)
  oval(x,y+3,15,7,'#829b45')
  oval(x,y+1,14,7,'#ebbd75')
  tile(mine?'cottage':'redHouses',1,1,x-11,y+1,13)
  tile(mine?'cottage':'redHouses',2,1,x+11,y+1,13)
  sprite(mine?'palace':'redKeep',0,0,32,32,x-12,y-19,24,24)
  if(mine)flag(x+3,y-15)
  else{
    rect(x+3,y-23,1,9,ink);rect(x+4,y-22,7,4,'#922933');rect(x+4,y-22,6,2,'#ff8458')
  }
}
function drawLandmark(p,x,y){
  if(p.name)return drawPlace(p,x,y)
  const r=hash(p.x,p.y,1)
  switch(p.kind){
    case 'wood':
      for(let j=0;j<3;j++)for(let i=0;i<3;i++){
        const h=hash(p.x*3+i,p.y*3+j,12)
        if(h<.13)continue
        const a=x-10+i*10+Math.floor(h*4)-2,b=y-4+j*8
        if(h>.75)tile('world',0,27,a,b-6,15)
        else pine(a,b,16+Math.floor(h*6))
      }
      break
    case 'peak':
      if(r<.5)mountain(x-7,y+4,13)
      mountain(x+(r<.5?2:-3),y+5,20+Math.floor(r*5))
      if(r>.28)mountain(x+9,y+8,13)
      pine(x-10,y+10,12)
      break
    case 'clay':
      oval(x,y+2,11,6,'#ac5536');oval(x,y,11,6,'#e68b4a');oval(x,y-1,9,4,'#fac06c')
      oval(x+1,y,6,3,'#a95138');tile('rocks',1,1,x-7,y+3,10)
      break
    case 'ore':
      tile('rocks',1,0,x-5,y,20);tile('rocks',0,0,x+6,y+4,14);crystal(x+4,y+1)
      break
    case 'grain':case 'wheat':
      for(let row=0;row<3;row++){
        const width=p.kind==='grain'?5:3,a=x-width*2+1-row,b=y-4+row*5
        rect(a,b,width*4,4,'#ad7636')
        for(let i=0;i<width;i++){
          rect(a+i*4,b-2,3,4,'#e7a834');rect(a+i*4+1,b-3,2,3,'#fff289')
        }
      }
      tile('world',0,28,x+8,y-4,12)
      break
    case 'meadow':
      for(let i=0;i<7;i++){
        const a=x+Math.floor(hash(i,p.x+p.y,3)*20)-10,b=y+Math.floor(hash(i,p.x,4)*17)-8
        rect(a,b,1,2,'#779e40');rect(a-1,b-1,1,1,'#6eae41')
        if(i%3===0)rect(a,b-1,2,1,i===0?'#ff9866':'#fffbc8')
      }
      if(r<.23)tile('world',2,26,x-5,y,12)
      break
    case 'sea':
      if((p.x===58&&p.y===62)||(p.x===64&&p.y===64)||(p.x===65&&p.y===59)||r<.012){
        oval(x,y+6,11,2,'#256c8a');rect(x-11,y+8,15,1,'#9ae9d7')
        tile('islands',r<.45?0:4,9,x,y-3,21)
      }else if(r<.065) {
        for(let i=0;i<2;i++){
          const a=x+i*10-7,b=y+i*4
          rect(a,b,3,1,'#fff8cd');rect(a+3,b+1,1,1,'#fff8cd');rect(a+4,b,3,1,'#fff8cd')
        }
      }else if(r<.35){
        rect(x-7,y,6,1,'#93e7de');rect(x-1,y-1,4,1,'#93e7de');rect(x+3,y,3,1,'#93e7de')
      }
  }
}
function mist(p,x,y){
  // Opaque cores keep unseen tiles hidden even when viewed at the shore.
  const tone='#84b1c2'
  rect(x-16,y-16,32,32,tone)
  for(let i=0;i<7;i++){
    const u=x+Math.floor(23*hash(p.x+i,p.y,22))-11
    const v=y+Math.floor(24*hash(p.x,p.y+i,23))-12
    oval(u,v,15,6,'#a3ccda')
    oval(u-2,v-2,14,5,'#badde2')
    oval(u-4,v-4,11,4,'#d2ece7')
  }
}
function viewBox(){
  const cv=$('ocean'),w=cv.width,h=cv.height
  return {w,h,l:Math.round(camera.x*unit-w/2),t:Math.round(camera.y*unit-h/2)}
}
function resizeChart(){
  if(!inWorld)return
  const cv=$('ocean')
  const scale=chartScales[zoom]*Math.max(1.55,cv.clientWidth/480)
  cv.width=Math.round(cv.clientWidth/scale*unit)
  cv.height=Math.round(cv.clientHeight/scale*unit)
  drawChart()
}
function constrain(){
  const cv=$('ocean'),dx=cv.width/(2*unit),dy=cv.height/(2*unit)
  camera.x=clamp(camera.x,dx,side-dx)
  camera.y=clamp(camera.y,dy,side-dy)
}
function frameTile(x,y,selected){
  const color=selected?'#ffee70':'#fffde1'
  for(const a of [-1,1])for(const b of [-1,1]){
    const u=x+a*15,v=y+b*15
    rect(u-1,v-(b===1?7:0)-1,3,10,'#62422d')
    rect(u-(a===1?7:0)-1,v-1,10,3,'#62422d')
    rect(u,v-(b===1?7:0),1,8,color)
    rect(u-(a===1?7:0),v,8,1,color)
  }
}
function drawChart(){
  if(!inWorld)return
  constrain()
  const {w,h,l,t}=viewBox()
  const cv=$('ocean')
  ctx=cv.getContext('2d')
  ctx.imageSmoothingEnabled=false
  for(let j=Math.floor(t/128);j<Math.ceil((t+h)/128);j++){
    for(let i=Math.floor(l/128);i<Math.ceil((l+w)/128);i++){
      ctx.drawImage(chunk(i,j),i*128-l,j*128-t)
    }
  }
  const cells=[],clouds=[]
  for(let j=clamp(Math.floor(t/unit)-1);j<=clamp(Math.ceil((t+h)/unit));j++){
    for(let i=clamp(Math.floor(l/unit)-1);i<=clamp(Math.ceil((l+w)/unit));i++){
      const p=at(i,j),x=i*unit+16-l,y=j*unit+16-t
      const layer=known(p)?cells:clouds
      layer.push([p,x,y])
    }
  }
  const namesLayer=$('townNames')
  namesLayer.replaceChildren()
  for(const [p,x,y] of cells){
    if(p===focusCell||p===hover)rect(x-16,y-16,32,32,p===focusCell?'#ffe0714d':'#fff8be44')
    if(p===focusCell&&p.name)oval(x,y+2,16,9,'#f4d261')
    drawLandmark(p,x,y)
    if(p.name&&x>=0&&x<=w&&y>=0&&y<h){
      const label=document.createElement('span')
      label.className=owned(p)?'mine':''
      label.style.left=x/w*100+'%'
      label.style.top=(y+10)/h*100+'%'
      label.textContent=p.name
      label.dataset.index=p.y*side+p.x
      namesLayer.append(label)
    }
  }
  for(const [p,x,y] of clouds)mist(p,x,y)
  if(gridOn){
    for(let x=(unit-l%unit)%unit;x<w;x+=unit)rect(x,0,1,h,'#253e4a48')
    for(let y=(unit-t%unit)%unit;y<h;y+=unit)rect(0,y,w,1,'#253e4a48')
  }
  for(const p of [hover,focusCell])if(p)frameTile(p.x*unit+16-l,p.y*unit+16-t,p===focusCell)
  $('zoomIn').disabled=zoom===2
  $('zoomOut').disabled=zoom===0
  drawOverview()
}
let miniature
function miniBounds(){
  const span=clearSea?128:32
  return {span,x:clamp(Math.floor(camera.x-span/2),0,side-span),y:clamp(Math.floor(camera.y-span/2),0,side-span)}
}
function drawOverview(){
  if(!miniature){
    miniature=document.createElement('canvas')
    miniature.width=miniature.height=side
    ctx=miniature.getContext('2d')
    for(const p of land){
      const c=!known(p)?(noise(p.x/5,p.y/3,45)>.52?'#8fb7c3':'#80a9ba'):p.name?'#ffe6a2':p.kind==='wood'?'#3f824f':
        p.kind==='peak'?'#d5cca1':p.kind==='sea'?'#267d9e':'#a9cc61'
      rect(p.x,p.y,1,1,c)
    }
  }
  ctx=$('overview').getContext('2d')
  const {span,x,y}=miniBounds(),s=128/span
  ctx.imageSmoothingEnabled=false
  ctx.drawImage(miniature,x,y,span,span,0,0,128,128)
  const {l,t,w,h}=viewBox()
  ctx.strokeStyle='#fff3c6'
  ctx.strokeRect(Math.floor((l/unit-x)*s)+.5,Math.floor((t/unit-y)*s)+.5,Math.ceil(w*s/unit)-1,Math.ceil(h*s/unit)-1)
  const [a,b]=here()
  rect((a+.5-x)*s-2,(b+.5-y)*s-2,5,5,'#19515e')
  rect((a+.5-x)*s-1,(b+.5-y)*s-1,3,3,'#ffe785')
  rect((focusCell.x+.5-x)*s-1,(focusCell.y+.5-y)*s-1,3,3,'#ff7a41')
}
function locate(p,center=true){
  focusCell=p
  if(center)camera={x:p.x+.5,y:p.y+.5}
  $('jumpX').value=p.x
  $('jumpY').value=p.y
  hover=null
  showLand()
  drawChart()
}
function renderCounts(container,p,full=false){
  container.replaceChildren()
  if(!p.fields){
    const info=document.createElement('strong')
    info.textContent=p.kind==='fog'?'海雾笼罩':'不可建村'
    container.append(info)
    return
  }
  p.fields.forEach((n,i)=>{
    const item=document.createElement('b')
    item.title=names[i]+' × '+n
    const cv=document.createElement('canvas')
    icon(cv,i)
    item.append(cv)
    if(full){
      const label=document.createElement('small')
      label.textContent=names[i]
      item.append(label)
    }
    item.append(String(n))
    container.append(item)
  })
}
function showLand(){
  const p=visible(focusCell),[x,y]=here(),fog=p.kind==='fog'
  const point='('+p.x+', '+p.y+')'
  const distance=Math.hypot(p.x-x,p.y-y)
  $('landName').textContent=p.name||kinds[p.kind][0]
  $('landPosition').textContent=point+(p.name?' · '+kinds[p.kind][0]:'')
  $('landOwner').textContent=fog?'未知':owned(p)?'我的村庄':p.name?'其他领主':p.fields?'无主地块':'—'
  $('profileTitle').textContent=p.fields?'资源田分布':'地块状态'
  $('landDistance').textContent=Number(distance.toFixed(1))+' 格'
  $('landAction').textContent=owned(p)?'进入村庄':'地块详情'
  renderCounts($('composition'),p)
  ctx=$('landSymbol').getContext('2d')
  ctx.clearRect(0,0,40,40)
  if(fog)mist(p,20,20)
  else{
    oval(20,27,19,9,p.kind==='sea'?'#319ab1':'#b48345')
    oval(20,25,19,9,p.kind==='sea'?'#5dc6c8':'#a9cc62')
    drawLandmark(p,20,25)
  }
}
function inspectLand(){
  const p=visible(focusCell)
  if(owned(p)){location.hash='village';return}
  const point='('+p.x+', '+p.y+')'
  $('inspectTitle').textContent=(p.name||kinds[p.kind][0])+'　'+point
  $('landText').textContent=p.kind==='fog'?'海雾遮住了这片区域，地形和归属未知。':
    p.name?'其他领主的村庄 · '+kinds[p.kind][0]:p.kind==='sea'?'雾海水域，无法建立村庄。':
    p.kind==='peak'?'山势陡峭，无法建立村庄。':online?'无主地块 · 共 18 块资源田':'无主地块 · 可建村 · 共 18 块资源田'
  renderCounts($('inspectFields'),p,true)
  $('inspectFields').hidden=!p.fields
  const {w,h,l,t}=viewBox(),x=p.x*unit+16-l,y=p.y*unit+16-t
  if(x<0||x>=w||y<0||y>=h)locate(focusCell)
  const box=viewBox()
  ctx=$('tileView').getContext('2d')
  ctx.imageSmoothingEnabled=false
  ctx.drawImage($('ocean'),clamp(p.x*unit+16-box.l-60,0,box.w-120),clamp(p.y*unit+16-box.t-29,0,box.h-58),120,58,0,0,160,78)
  $('inspect').showModal()
}
function setWorldView(open){
  inWorld=open
  document.querySelector('main').classList.toggle('chart',open)
  $('worldTab').setAttribute('aria-pressed',open)
  $('inspect').close()
  document.title='雾海诸邦 · '+(open?'世界地图':inVillage?'村庄中心':'资源田')
  if(!open){drag=null;hover=null;return}
  if(lastBase!==base()){
    lastBase=base()
    miniature=null
    const [x,y]=here()
    focusCell=at(x,y)
    camera={x:x+.5,y:y+.5}
  }
  resizeChart()
  locate(focusCell,false)
}
function setupChart(){
  makeWorld()
  const cv=$('ocean')
  $('atlasIcon').width=$('atlasIcon').height=20
  ctx=$('atlasIcon').getContext('2d')
  oval(10,11,10,8,'#247a96');oval(10,10,9,7,'#69ccce')
  oval(11,11,7,4,'#ffda83');oval(11,10,6,3,'#85b746')
  pine(9,13,13)
  $('worldTab').onclick=()=>location.hash='world'
  $('findHome').onclick=()=>{const [x,y]=here();locate(at(x,y))}
  $('chartTools').onsubmit=e=>{
    e.preventDefault()
    locate(at($('jumpX').valueAsNumber,$('jumpY').valueAsNumber))
  }
  $('landAction').onclick=inspectLand
  $('shut').onclick=()=>$('inspect').close()
  $('focusLand').onclick=()=>{$('inspect').close();locate(focusCell)}
  $('unveil').onclick=()=>{
    clearSea=!clearSea
    miniature=null
    $('unveil').setAttribute('aria-pressed',clearSea)
    $('unveil').textContent=clearSea?'恢复海雾':'全图预览'
    showLand()
    drawChart()
  }
  $('grid').onclick=()=>{
    gridOn=!gridOn
    $('grid').setAttribute('aria-pressed',gridOn)
    drawChart()
  }
  $('mini').onclick=e=>{
    const r=$('overview').getBoundingClientRect()
    if(!e.detail||e.clientY>r.bottom)return $('findHome').click()
    const {x,y,span}=miniBounds()
    locate(at(x+Math.floor((e.clientX-r.left)*span/r.width),y+Math.floor((e.clientY-r.top)*span/r.height)))
  }
  function magnify(dir){
    zoom=clamp(zoom+dir,0,2)
    resizeChart()
  }
  $('zoomIn').onclick=()=>magnify(1)
  $('zoomOut').onclick=()=>magnify(-1)
  function hit(e){
    for(const label of $('townNames').children){
      const b=label.getBoundingClientRect()
      if(e.clientX>=b.left&&e.clientX<b.right&&e.clientY>=b.top&&e.clientY<b.bottom){
        return land[Number(label.dataset.index)]
      }
    }
    const r=cv.getBoundingClientRect(),{l,t,w,h}=viewBox()
    return at(Math.floor((l+(e.clientX-r.left)*w/r.width)/unit),Math.floor((t+(e.clientY-r.top)*h/r.height)/unit))
  }
  let pending=false
  function schedule(){
    if(pending)return
    pending=true
    requestAnimationFrame(()=>{pending=false;drawChart()})
  }
  cv.onpointerdown=e=>{
    if(e.button!==0||drag)return
    cv.setPointerCapture(e.pointerId)
    drag={id:e.pointerId,x:e.clientX,y:e.clientY,origin:camera,moved:false}
    hover=null
  }
  cv.onpointermove=e=>{
    if(!drag){
      if(e.pointerType==='touch')return
      const p=hit(e)
      if(hover!==p){hover=p;schedule()}
      return
    }
    if(drag.id!==e.pointerId)return
    const dx=e.clientX-drag.x,dy=e.clientY-drag.y
    if(!drag.moved&&Math.hypot(dx,dy)<5)return
    drag.moved=true
    camera={x:drag.origin.x-dx*cv.width/cv.clientWidth/unit,y:drag.origin.y-dy*cv.height/cv.clientHeight/unit}
    constrain()
    schedule()
  }
  cv.onpointerup=e=>{
    if(drag?.id!==e.pointerId)return
    if(!drag.moved)locate(hit(e),false)
    drag=null
  }
  cv.onlostpointercapture=e=>{if(drag?.id===e.pointerId)drag=null}
  cv.onpointerleave=()=>{if(hover){hover=null;schedule()}}
  cv.ondblclick=e=>{locate(hit(e),false);inspectLand()}
  cv.onkeydown=e=>{
    const dirs={ArrowUp:[0,-1],ArrowDown:[0,1],ArrowRight:[1,0],ArrowLeft:[-1,0]}
    if(e.key==='Enter')return inspectLand()
    if(!Object.hasOwn(dirs,e.key))return
    e.preventDefault()
    const [dx,dy]=dirs[e.key]
    locate(at(focusCell.x+dx,focusCell.y+dy))
  }
  new ResizeObserver(resizeChart).observe(cv)
}
