'use strict'
// Shared with island.js. The menu describes intended roles, not a battle or trade simulation.
const villageImages={
  barracks:'CyanBarracks', workshop:'CyanWorkshops', market:'CyanMarket', chapel:'CyanChapels',
  well:'CyanWell', palace:'CyanKeep', wooden:'Resources', smith:'Workshops', homes:'Houses',
  stall:'Market', hall:'Keep', cave:'CaveV2'
}
const villageTerrain=document.createElement('canvas')
villageTerrain.width=480
villageTerrain.height=252
let inVillage=false
const lots=[
  [158,49],[224,43],[290,43],[356,49],
  [117,85],[183,85],[331,85],[397,85],
  [96,128],[160,128],[257,126],[354,128],[418,128],
  [117,171],[183,171],[331,171],[397,171],
  [158,206],[222,211],[292,211],[356,206],[257,228]
]
const mainPlot=10, rallyPlot=11, wallPlot=21
const groups=['民生与仓储','资源加工','军事与防御']
const buildings={
  main:['主楼','村庄建设中心',-1,[60,50,40,20]],
  warehouse:['仓库','储存木、泥、铁',0,[35,30,25,10]],
  granary:['粮仓','储存粮食',0,[30,35,20,15]],
  market:['市场','交换资源',0,[40,40,30,20]],
  hide:['山洞','保护部分资源',0,[20,25,15,10]],
  embassy:['大使馆','联盟外交',0,[60,50,30,25]],
  residence:['行宫','开拓新村',0,[80,70,60,30]],
  hall:['市政厅','举办庆典',0,[70,60,50,30]],
  hero:['英雄宅邸','管理绿洲',0,[60,65,40,25]],
  sawmill:['锯木厂','提高木材产量',1,[40,40,25,15]],
  brickworks:['砖窑','提高黏土产量',1,[45,35,30,15]],
  foundry:['铸铁厂','提高铁矿产量',1,[50,45,40,25]],
  mill:['磨坊','提高粮食产量',1,[40,35,25,10]],
  bakery:['面包房','进一步增产粮食',1,[55,45,30,25]],
  barracks:['兵营','训练步兵',2,[55,40,50,25]],
  stable:['马厩','训练骑兵',2,[65,50,45,35]],
  academy:['学院','研究兵种',2,[60,60,45,20]],
  smithy:['铁匠铺','强化部队',2,[45,50,60,20]],
  workshop:['工坊','训练攻城部队',2,[70,65,55,25]],
  rally:['集结点','管理出征部队',-1,[20,25,15,10]],
  wall:['城墙','提升村庄防御',-1,[55,45,35,20]]
}
function initialBuildings(){
  const plots=Array(lots.length).fill(null)
  plots[mainPlot]={key:'main',level:1}
  plots[5]={key:'warehouse',level:1}
  plots[6]={key:'granary',level:1}
  return {plots,plot:mainPlot,plan:null}
}
const maturePlots=[
  'sawmill','brickworks','foundry','mill','stable','warehouse','granary','bakery',
  'barracks','market','main','rally','workshop','smithy','academy','embassy','hero',
  'hide','residence','hall','granary','wall'
].map(key=>({key,level:3}))
function villageView(v){
  const plots=preview?maturePlots:v.plots
  return {plots,main:plots[mainPlot]}
}
function capacity(v,i,showMax=false){
  if(online)return online.caps[i===3?1:0]
  const key=i===3?'granary':'warehouse'
  return (showMax?maturePlots:v.plots).reduce((n,p)=>n+(p?.key===key?400*(p.level+1):0),0)
}
function outsideVillage(x,y){
  const dx=Math.abs(x-257),dy=Math.abs(y-126)
  return dx>195||dy>122||dx+dy>264
}
function villageRoads(){
  // A compact harbor quarter, with two loops of roads meeting at the main square.
  const ring=[[143,65],[202,63],[313,63],[371,65],[391,126],[371,188],[311,190],[201,190],[143,188],[123,126],[143,65]]
  for(let i=1;i<ring.length;i++)road(ring[i-1],ring[i],3)
  road([79,128],[434,128],4)
  road([257,28],[257,251],5)
  road([99,207],[143,188],2)
  for(const [x,y] of lots.slice(0,21)){
    if(x===257||y===128)continue
    const nearest=ring.reduce((best,v)=>Math.hypot(x-v[0],y-v[1])<Math.hypot(x-best[0],y-best[1])?v:best)
    road([x,y],nearest,2)
  }
  for(let i=0;i<100;i++){
    const x=252+rand(11),y=rand(252)
    rect(x,y,2+rand(3),1,rand(2)?'#f5d591':'#c8a46a')
  }
  for(const [x,y] of [[112,61],[402,61],[137,105],[381,105],[144,157],[370,157],[107,193],[403,192],[196,36],[318,36],[201,206],[314,208]]){
    pine(x-5,y+3,18);pine(x+3,y,15)
    tile('world',2,26,x+6,y+3,12)
  }
  for(const side of [-1,1]){
    const x=257+side*42
    pine(x,118,23);pine(x+side*9,121,19)
    tile('world',2,26,x+side*4,122)
    tile('world',2,27,x+side*8,154)
    pine(x,175,21)
    tile('world',0,29,x+side*11,177)
    tile('world',2,26,x-side*31,84)
    for(let i=0;i<6;i++){
      const a=257+side*(16+i*4)
      rect(a,159,3,3,'#518035')
      rect(a+1,158,2,2,i%2?'#f38651':'#fff499')
    }
  }
  const fringe=[]
  for(let i=0;i<520;i++){
    const x=rand(490),y=rand(276)
    if(x<coast(y)+13||x<112&&y>196&&y<235)continue
    if(x>454||y<7||y>260||Math.abs(x-257)+Math.abs(y-125)>280)fringe.push([x,y])
  }
  fringe.sort((a,b)=>a[1]-b[1]).forEach(([x,y])=>pine(x,y,16+rand(11)))
  for(const [x,y] of [[62,96],[81,58],[123,33],[418,39],[452,109],[417,216],[125,221],[68,166]]){
    pine(x,y,22)
    tile('world',2,26,x+8,y+1)
    tile('rocks',1,1,x-5,y+4,11)
  }
  tile('well',0,0,278,168,20)
  tile('world',8,31,235,169)
}
function drawWall(level){
  level=artStage(level)
  const path=[[240,231],[148,231],[76,164],[76,81],[142,16],[373,16],[438,81],[438,164],[366,231],[274,231]]
  for(let i=1;i<path.length;i++){
    const [a,b]=path[i-1],[x,y]=path[i],n=Math.ceil(Math.hypot(x-a,y-b))
    for(let layer=0;layer<(level>=2?4:1);layer++)for(let j=0;j<n;j++){
      const u=Math.round(a+(x-a)*j/n),v=Math.round(b+(y-b)*j/n)
      if(!level){
        if(j%9===0)oval(u,v,2,1,'#88ad4f')
      }else if(level===1){
        if(j%4===0){rect(u-2,v-8,5,11,'#71442d');rect(u-1,v-9,3,10,'#dc9655')}
      }else{
        if(layer===0)rect(u-4,v-6,9,13,'#4f554e')
        if(layer===1)rect(u-3,v-6,7,11,'#8e9a88')
        if(layer===2){
          rect(u-3,v-7,7,5,'#cdd4b6')
          if(j%7===0)rect(u,v-1,1,3,'#67746a')
          if(j%7===3)rect(u,v+3,1,2,'#67746a')
        }
        if(layer===3&&j%9===0){rect(u-3,v-10,6,6,'#5d6c66');rect(u-2,v-10,5,4,'#e4e3c2')}
      }
    }
  }
  for(const [x,y] of path){
    if(level>=2){
      tile('world',10,26,x,y,18)
      if(level===3&&y>20&&x!==240&&x!==274)flag(x,y-7)
    }else{
      rect(x-2,y-4,5,8,'#71462a');rect(x-1,y-4,3,7,'#cf8b48');rect(x-2,y-5,5,2,'#ffe099')
    }
  }
}
function plotArt(key,level,x,y,frame=0){
  level=artStage(level)
  const size=18+level*3
  const house=(set,col,row)=>tile(set,col,row,x,y-4,size)
  oval(x,y+5,16,5,'#729341')
  switch(key){
    case 'main':
      if(level===1)sprite('hut',0,0,128,192,x-20,y-43,40,60)
      if(level===2)sprite('tower',0,0,128,256,x-16,y-48,32,64)
      if(level===3)sprite('keep',0,0,320,256,x-32,y-39,64,51)
      flag(x+7,y-30)
      break
    case 'warehouse':house('homes',2,2);tile('islands',0,4,x+9,y,18);bricks(x-9,y+5);break
    case 'granary':house('wooden',0,0);tile('icons',0,2,x+8,y+3);break
    case 'market':tile('stall',0,2,x-8,y-2,20);tile('market',1,2,x+9,y-5,23);break
    case 'hide':house('cave',0,0);pine(x-10,y+4,15);break
    case 'embassy':house('chapel',2,1);flag(x-10,y-8);break
    case 'residence':sprite('hall',0,0,32,32,x-16,y-22);break
    case 'hall':sprite('palace',32,0,32,32,x-16,y-22);break
    case 'hero':house('cottage',1,2);star(x+9,y-16);break
    case 'sawmill':house('wooden',1,1);tile('islands',0,4,x-11,y,20);break
    case 'brickworks':house('smith',0,1);bricks(x+9,y+4);break
    case 'foundry':house('workshop',0,2);tile('rocks',2,0,x-9,y+5);break
    case 'mill':house('mine',2,1);tile('icons',0,2,x-9,y+2,13);break
    case 'bakery':house('stall',1,1);tile('icons',0,2,x+10,y+4,12);break
    case 'barracks':house('barracks',3,1);flag(x+11,y-9);break
    case 'stable':house('barracks',0,3);tile('world',4,31,x,y+7,20);break
    case 'academy':sprite('palace',0,0,32,32,x-16,y-22);star(x,y-19);break
    case 'smithy':house('smith',2,1);tile('islands',5,4,x+9,y,17);break
    case 'workshop':house('workshop',1,1);tile('islands',5,4,x-11,y,17);break
    case 'rally':
      oval(x,y+1,17,7,'#ebc77f')
      flag(x-6,y+1)
      if(level)sprite('worker',32*frame,0,32,32,x-9,y-17)
      break
    case 'wall':
      if(level)sprite('palace',64,0,32,32,x-16,y-21)
      else {tile('world',7,30,x,y-3,20);tile('islands',5,4,x+6,y,16)}
      break
  }
}
function drawVillage(frame){
  const {plots}=villageView(town)
  drawWall(plots[wallPlot]?.level||0)
  oval(257,126,43,26,'#b6bd60')
  oval(257,126,40,24,'#edc87c')
  for(const side of [-1,1]){
    tile('world',4,31,257+side*22,143,14)
  }
  lots.forEach(([x,y],i)=>{
    const p=plots[i],active=town.plot===i
    if(active){
      const w=i===mainPlot?37:22
      oval(x,y,w+1,15,'#976b3d');oval(x,y,w,14,'#fff794');oval(x,y,w-2,12,'#e1c664')
      for(const sx of [-1,1])for(const sy of [-1,1])star(x+sx*w,y+sy*12)
    }
    if(i===mainPlot) {
      for(const side of [-1,1])tile('cottage',0,p.level===1?0:1,257+side*32,130,16)
    }
    if(p)plotArt(p.key,p.level,x,y,frame)
    else if(i===rallyPlot||i===wallPlot)plotArt(i===rallyPlot?'rally':'wall',0,x,y)
    else{
      oval(x,y+1,16,9,'#80994d');oval(x,y,16,9,'#c9b968')
      oval(x,y,14,8,active?'#ffe59a':'#e3c685')
      for(const dx of [-12,12])for(const dy of [-5,5]){
        rect(x+dx-1,y+dy-3,3,5,'#8d623b');rect(x+dx-1,y+dy-4,3,2,'#ffe19a')
      }
      rect(x-5,y-2,11,4,'#907546');rect(x-2,y-5,4,11,'#907546')
      rect(x-4,y-2,9,2,'#fff8cf');rect(x-1,y-5,2,8,'#fff8cf')
    }
    if(!preview&&town.job?.plot===i)star(x+13,y-14-frame%3)
  })
  sprite('worker',frame*32,0,32,32,221,130)
  sprite('mage',frame*32,0,32,32,261,130)
  star(286,133-frame%3)
}
const lotButtons=[]
function setupVillage(reveal){
  const cv=$('houseIcon')
  cv.width=cv.height=20
  ctx=cv.getContext('2d')
  tile('cottage',1,1,10,10,18)
  lots.forEach(([x,y],i)=>{
    const el=document.createElement('button')
    el.className='lot'
    el.style.left=x/4.8+'%'
    el.style.top=y/2.52+'%'
    el.innerHTML='<span></span>'
    el.onclick=()=>{
      town.plot=i
      town.plan=null
      refresh()
      if(!preview&&!town.plots[i]&&i!==rallyPlot&&i!==wallPlot&&!town.job)openList()
    }
    lotButtons.push(el)
    $('scene').append(el)
  })
  const navigate=()=>{
    inVillage=location.hash==='#village'
    setWorldView(location.hash==='#world')
    document.querySelector('main').classList.toggle('village',inVillage)
    $('fieldsTab').setAttribute('aria-pressed',!inVillage&&!inWorld)
    $('villageTab').setAttribute('aria-pressed',inVillage)
    $('enterVillage').hidden=inVillage
    $('map').setAttribute('aria-label',inVillage?'村庄中心':'村庄和十八块资源田')
    $('buildList').close()
    buttons.forEach(b=>b.hidden=inVillage)
    lotButtons.forEach(b=>b.hidden=!inVillage)
    reveal()
    refresh()
  }
  $('enterVillage').onclick=$('villageTab').onclick=()=>location.hash='village'
  $('fieldsTab').onclick=()=>location.hash=town===towns.grain?'grain':'fields'
  $('closeList').onclick=()=>$('buildList').close()
  window.addEventListener('hashchange',navigate)
  navigate()
}
function isUnique(key){
  return !['warehouse','granary','hide'].includes(key)
}
function conflict(key){
  return isUnique(key)&&town.plots.some(p=>p?.key===key)
}
function openList(){
  $('listTitle').textContent='第 '+(town.plot+1)+' 号空地 · 选择建筑'
  const tabs=$('categories')
  tabs.replaceChildren()
  groups.forEach((group,index)=>{
    const tab=document.createElement('button')
    tab.textContent=group
    tab.onclick=()=>{
      for(const item of tabs.children)item.setAttribute('aria-pressed',item===tab)
      $('options').replaceChildren()
      for(const [key,[name,description,category]] of Object.entries(buildings)){
        if(category!==index)continue
        const option=document.createElement('button')
        option.disabled=conflict(key)
        const need=online?missingRequirement(key,0):''
        option.innerHTML='<canvas width="48" height="42"></canvas><div><b>'+name+'</b><small>'+description+'</small></div><em>'+(option.disabled?'已建造':need||'选择 ›')+'</em>'
        ctx=option.firstChild.getContext('2d')
        plotArt(key,1,24,27)
        option.onclick=()=>{
          town.plan=key
          $('buildList').close()
          refresh()
          $('build').focus({preventScroll:true})
        }
        $('options').append(option)
      }
    }
    tabs.append(tab)
  })
  tabs.firstChild.click()
  $('buildList').showModal()
}
function selectedProject(){
  const i=town.plot,existing=villageView(town).plots[i]
  const key=existing?.key||(i===rallyPlot?'rally':i===wallPlot?'wall':town.plan)
  const level=existing?.level||0
  return {key,level,amounts:key?buildings[key][3].map(n=>n*(level+1)):[]}
}
function jobLabel(job){
  return job.key?buildings[job.key][0]+'施工中':(job.field+1)+' 号田施工中'
}
function showVillage(now){
  const {plots}=villageView(town),job=!preview&&town.job
  lotButtons.forEach((el,i)=>{
    const p=plots[i],fixed=i===wallPlot?'城墙':i===rallyPlot?'集结点':''
    const label=p?buildings[p.key][0]+' '+p.level:fixed?'＋ '+fixed:''
    el.title=label||'第 '+(i+1)+' 号空地'
    el.setAttribute('aria-label',el.title)
    el.setAttribute('aria-pressed',town.plot===i)
    el.classList.toggle('special',!p&&!!fixed)
    el.classList.toggle('busy',job?.plot===i)
    el.firstChild.textContent=job?.plot===i?'施工中':label
  })
  const {key,level,amounts}=selectedProject(),max=level===3
  if(key){
    const scale=key==='main' ? .65 : .9
    ctx.save()
    ctx.translate(24,30)
    ctx.scale(scale,scale)
    plotArt(key,level||1,0,0)
    ctx.restore()
  }
  $('sample').hidden=!key
  $('title').textContent=key?buildings[key][0]+(level?' · '+level+' 级':''):'空地'
  $('detail').textContent=town.plot===wallPlot||town.plot===rallyPlot?'专用位置':'第 '+(town.plot+1)+' 号地'
  $('income').textContent=key?buildings[key][1]:'选择建筑'
  if(online)return livePanel(now)
  $('costLabel').textContent=max?'已达试玩上限':!key?'尚未选择':level?'升级消耗':'建造消耗'
  document.querySelector('.prices').style.display=!key||max?'none':'flex'
  amounts.forEach((n,i)=>{
    $('cost'+i).textContent=n
    $('cost'+i).classList.toggle('low',n>town.stock[i])
  })
  $('duration').textContent=job?jobLabel(job):'试玩耗时'
  $('time').textContent=job?Math.ceil((job.due-now)/1000)+' 秒':max||!key?'—':seconds[level]+' 秒'
  $('build').disabled=!preview&&(max||!!job||!canBuy(amounts))
  $('build').textContent=preview?'返回试玩':job?'施工中':max?'已满级':!key?'选择建筑':!canBuy(amounts)?'资源不足':level?'升级至 '+(level+1)+' 级':'建造'+buildings[key][0]
}
function orderBuilding(){
  const now=performance.now()
  settle(town,now)
  const {key,level,amounts}=selectedProject()
  if(!key)return openList()
  if(town.job||level===3||!canBuy(amounts)||(!level&&conflict(key)))return refresh()
  town.stock=town.stock.map((n,i)=>n-amounts[i])
  town.job={plot:town.plot,key,level:level+1,due:now+seconds[level]*1000}
  refresh()
}
function finishBuilding(v,job){
  v.plots[job.plot]={key:job.key,level:job.level}
  if(v.plot===job.plot)v.plan=null
}
