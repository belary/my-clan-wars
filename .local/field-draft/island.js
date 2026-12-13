'use strict'
// Offline art study. Both villages and the preview are local to this page.
const $ = id => document.getElementById(id)
const images = {
  ...villageImages, redKeep:'RedKeep', redHouses:'RedHouses',
  islands:'tilemap', world:'punyworld-overworld-tileset', worker:'Human-Worker-Cyan', mage:'Mage-Cyan',
  mine:'CyanResources', cottage:'CyanHouses', rocks:'Rocks', icons:'Icons-Essentials',
  keep:'Castle_Blue', tower:'Tower_Blue', hut:'House_Blue'
}
const names = ['伐木场','泥坑','铁矿场','农场']
const goods = ['木材','黏土','铁矿','粮食']
const slots = [
  [154,38],[222,30],[290,30],[358,38],
  [110,83],[174,83],[338,83],[402,83],
  [93,130],[419,130],
  [110,177],[174,177],[338,177],[402,177],
  [154,219],[222,224],[290,224],[358,219]
]
const plain = [0,3,2,0,1,0,3,2,3,1,2,1,0,3,3,2,1,3]
const grain = plain.map((type,i)=>[0,4,7].includes(i)?type:3)
const yields = [2,5,9,14], seconds = [2,5,10]
const costs = [[25,45,25,15],[40,25,35,20],[55,40,25,25],[35,40,20,10]]
function village(types) {
  return {types, ...initialBuildings(), selected:6, levels:Array(18).fill(0), stock:[320,280,240,360], job:null, last:performance.now()}
}
const towns = {plain:village(plain),grain:village(grain)}
let town = towns.plain, preview = false
const allMax = Array(18).fill(3)
const levels = () => preview ? allMax : town.levels
const map = $('map').getContext('2d')
const terrain = document.createElement('canvas')
terrain.width=480
terrain.height=252
let ctx, seed=26
const rand = n => Math.floor((seed=seed*16807%2147483647)/2147483647*n)
const ink='#463139'
function rect(x,y,w,h,color) {
  ctx.fillStyle=color
  ctx.fillRect(Math.round(x),Math.round(y),w,h)
}
function oval(x,y,w,h,color) {
  for(let i=-h;i<=h;i++) {
    const dx=Math.round(w*Math.sqrt(1-i*i/h/h))
    rect(x-dx,y+i,dx*2+1,1,color)
  }
}
function sprite(name,sx,sy,w,h,x,y,dw=w,dh=h) {
  ctx.imageSmoothingEnabled=false
  ctx.drawImage(images[name],sx,sy,w,h,Math.round(x),Math.round(y),dw,dh)
}
function tile(name,col,row,x,y,size=16) {
  sprite(name,col*16,row*16,16,16,x-size/2,y-size/2,size,size)
}
function pine(x,y,size=17) {
  tile('world',8,7,x,y-size/2,size)
}
function flag(x,y) {
  rect(x,y-14,2,15,ink)
  rect(x,y-14,1,14,'#ffc45d')
  rect(x-1,y-16,3,3,ink)
  rect(x,y-16,2,2,'#fff58e')
  for(let i=0;i<9;i++){
    const length=14-Math.floor(i/2)
    rect(x+1,y-14+i,length,1,ink)
    if(i>0&&i<8)rect(x+2,y-14+i,length-3,1,i<3?'#5fdee5':'#20759b')
  }
  star(x+6,y-10,'#ffe37a')
}
function star(x,y,c='#fff8bd'){
  rect(x-2,y,5,1,c)
  rect(x,y-2,1,5,c)
}
function bricks(x,y){
  for(let j=0;j<3;j++)for(let i=0;i<2;i++){
    const a=x-7+i*7+(j%2)*2,z=y+2-j*4
    rect(a,z,8,5,'#572b29')
    rect(a+1,z+1,6,3,'#c35437')
    rect(a+1,z+1,6,1,'#ffb268')
  }
}
function icon(cv,type) {
  cv.width=cv.height=20
  ctx=cv.getContext('2d')
  if(type===0) {
    tile('islands',0,4,9,5,20)
    tile('islands',0,4,10,11,20)
  } else if(type===1) bricks(9,10)
  else if(type===2) tile('rocks',2,0,10,10,20)
  else tile('icons',0,2,10,10)
}
function road([x,y],[u,v],width) {
  const n=Math.ceil(Math.hypot(u-x,v-y))
  for(let j=0;j<=n;j++){
    const t=j/n, bend=Math.sin(t*6.28)*Math.min(3,n*.05)
    const a=x+(u-x)*t+bend,b=y+(v-y)*t+bend
    oval(a,b,width,width-1,'#dfbd72')
    if(!rand(3))rect(a+rand(5)-2,b+rand(4)-2,2,1,'#fce294')
  }
}
function coast(y) {
  return Math.round(42+((y-127)/120)**2*67+6*Math.sin(y/14)+2*Math.sin(y/4)+Math.cos(y/2))
}
function landscape(inside=false) {
  seed=26
  ctx=(inside?villageTerrain:terrain).getContext('2d')
  for(let y=0;y<252;y++){
    const x=coast(y)
    for(const [d,col] of [[-150,'#287c9d'],[-42,'#3098aa'],[-27,'#47b8b9'],[-15,'#77d8c9'],[-8,'#dbfff0'],[-6,'#ffebac'],[-3,'#d19b63'],[0,'#8a623c'],[2,'#72913f'],[4,'#a5ca63']])
      rect(x+d,y,480,1,col)
    rect(rand(x-12),y,rand(6)+1,1,rand(2)?'#89dbd8':'#369fae')
    if(y%3===0)rect(x-9,y,4,1,'#fff8d8')
  }
  for(let i=0;i<1300;i++){
    const x=rand(480),y=rand(252)
    if(x>coast(y)+12)oval(x,y,rand(7)+1,rand(2)+1,['#99c05c','#afd067','#a9ce69'][rand(3)])
  }
  for(let i=0;i<1750;i++){
    const x=rand(480),y=rand(252)
    if(x<coast(y)+7)continue
    rect(x,y,rand(3)+1,1,['#8ab553','#c9df7b','#95bb59'][rand(3)])
    if(i%7===0){rect(x,y-2,1,2,'#82ab4b');rect(x+2,y-3,1,2,'#7baa47')}
    if(i%29===0){star(x,y,'#fff7bd');rect(x,y,1,1,'#ffad37')}
  }
  if(inside) villageRoads()
  else {
  const inward=([x,y])=>[256+(x-256)*.69,130+(y-130)*.69]
  const ring=[0,1,2,3,7,9,13,17,16,15,14,10,8,4,0].map(i=>inward(slots[i]))
  for(let i=1;i<ring.length;i++)road(ring[i-1],ring[i],3)
  slots.forEach(p=>road(inward(p),p,2))
  road([141,130],[372,130],3)
  road([256,60],[256,198],3)
  road([100,208],[160,180],2)
  }
  const woods=[]
  for(let i=0;i<360;i++){
    const x=rand(495),y=rand(275)
    if(x>coast(y)+12&&(!inside||outsideVillage(x,y))&&((x-256)/197)**2+((y-130)/128)**2>1.02 &&
      slots.every(([a,b])=>Math.abs(x-a)>26||y<b-15||y>b+32))woods.push([x,y])
  }
  for(const [x,y] of [[85,48],[70,106],[130,21],[389,28],[444,76],[443,191],[388,231],[209,91],[301,89],[129,154],[377,152],[207,175],[304,174]]){
    if(!inside||outsideVillage(x,y))woods.push([x-6,y-2],[x+5,y+3],[x,y+8])
  }
  woods.sort((a,b)=>a[1]-b[1]).forEach(([x,y])=>pine(x,y,15+rand(10)))
  for(const [x,y] of [[63,147],[393,53],[451,117],[146,106],[322,205],[201,58],[435,213],[132,245]]){
    if(inside&&!outsideVillage(x,y))continue
    tile('rocks',1,1,x,y)
    tile('rocks',0,0,x+9,y+3,10)
  }
  for(const [x,y] of [[73,70],[196,151],[314,114],[455,169],[393,238],[116,21]]){
    if(inside&&!outsideVillage(x,y))continue
    oval(x,y,7,3,'#67884b')
    for(let j=-1;j<2;j++){
      const a=x+j*4,h=j?8:15
      for(let k=0;k<h;k++){
        const w=k<2?1:k<h-4?2:Math.floor((h-k)/2)
        rect(a-w,y-k,2*w+1,1,'#295771')
        if(w>0)rect(a-w+1,y-k,w,1,'#9bfff6')
        if(w>1)rect(a+1,y-k,1,1,'#24cad6')
      }
    }
    star(x+5,y-15)
  }
  // A short wooden pier on the sheltered south-west shore.
  rect(55,206,53,13,'#603b32')
  for(let i=0;i<4;i++)sprite('islands',160,80,14,10,55+i*13,206,13,11)
  for(let x=56;x<108;x+=4) {
    rect(x,207,3,9,'#c8864d')
    rect(x,207,1,9,'#f1b16b')
  }
  for(const x of [61,82,106])for(const y of [203,215]){
    rect(x,y,3,6,ink);rect(x+1,y,2,4,'#99603e');rect(x,y,3,2,'#ffcf86')
  }
  for(let i=0;i<13;i++){
    const x=rand(74),y=rand(22)
    oval(x,y,16,4,'#c0efec88');oval(x+5,y-5,12,4,'#ebfff788')
  }
  for(let i=0;i<3;i++){
    const x=21+i*14,y=43-i%2*6
    rect(x,y,3,1,'#fffada');rect(x+3,y+1,2,1,'#fffada');rect(x+5,y,3,1,'#fffada')
  }
}
function artStage(level){
  return online&&level>0?(level<5?1:level<10?2:3):level
}
function field(type,x,y,level){
  level=artStage(level)
  oval(x,y+4,19,8,'#86ac50')
  if(type===0){
    pine(x-12,y+6,18)
    pine(x-4,y+3,25)
    pine(x+7,y+2,20)
    pine(x+14,y+6,15)
    if(level)tile('cottage',level-1,level===1?0:1,x-6,y-3,17+level*2)
    for(let j=0;j<2+level;j++)tile('islands',0,4,x+6+j%2*5,y+1-Math.floor(j/2)*4,18)
  }
  if(type===1){
    oval(x,y+1,18,10,'#874331')
    oval(x,y,18,9,'#e67e49')
    oval(x,y-1,16,7,'#ffb565')
    oval(x,y,13,6,'#c85d36')
    oval(x+1,y+2,10,4,'#883831')
    for(let j=-2;j<=2;j++)rect(x+j*5,y-8+Math.abs(j),3,1,'#ffe29a')
    rect(x+9,y-9,2,10,ink)
    rect(x+7,y-11,6,4,ink);rect(x+8,y-10,4,1,'#e4aa52')
    rect(x+7,y,6,4,ink);rect(x+8,y+1,4,3,'#a1b8c6')
    if(level)tile('cottage',0,level===1?0:1,x-8,y-7,17+level*2)
    bricks(x-9,y+4)
  }
  if(type===2){
    oval(x,y+3,18,8,'#786257')
    oval(x,y+2,18,7,'#b2977a')
    tile('rocks',1,0,x-8,y-3,23)
    tile('rocks',2,0,x+6,y-6,29)
    tile('mine',Math.min(2,level),level===3?4:3,x,y-2,19+level*2)
    tile('rocks',2,0,x+12,y+5,13)
    rect(x-12,y,3,6,'#276e84');rect(x-12,y,2,4,'#8cf7ff')
  }
  if(type===3){
    const rows=3+Math.min(level,1)
    for(let j=0;j<rows;j++){
      const a=x-14-j,z=y-6+j*5
      rect(a,z,32,5,'#8b522d');rect(a,z,32,3,'#cf8641')
      for(let i=0;i<5;i++){
        const p=a+2+i*6
        rect(p,z-2,4,3,'#506829')
        rect(p+1,z+1,2,1,'#734323')
        rect(p,z-3,2,2,level?'#fbce4c':'#c4db54')
        rect(p+2,z-4,2,3,level?'#d99130':'#7fa52e')
        rect(p+2,z-4,2,1,'#fff585')
      }
    }
    if(level)tile('mine',level-1,1,x+9,y-7,17+level*2)
    else tile('icons',0,2,x+13,y-6,13)
  }
  if(level>=2){
    for(let side of [-1,1]){
      const a=x+side*12
      rect(a-6,y+5,13,4,'#714134')
      rect(a-6,y+6,13,1,'#ffc46b')
      for(let k=-1;k<2;k++){rect(a+k*6-1,y+3,3,8,'#713d2b');rect(a+k*6,y+3,1,6,'#eda150')}
    }
  }
  if(level===3&&type===3)flag(x-13,y-7)
  if(level===3&&type!==3)star(x+13,y-12)
}
function center(total,frame){
  oval(256,130,47,24,'#89aa4d')
  oval(256,128,46,23,'#ccca6f')
  oval(256,129,42,19,'#e9c67b')
  for(let side of [-1,1]){
    const x=256+side*27
    pine(x+side*9,126,23);pine(x,118,27)
    if(total>=3)tile('cottage',0,1,x,126,22)
    else tile('cottage',0,0,x,126,17)
    for(let i=0;i<3;i++) tile('world',4,31,256+side*(18+i*9),144-i*2,12)
  }
  if(total>=6){
    sprite('keep',0,0,320,256,224,77,64,51)
    flag(255,91)
  } else if(total>=3){
    sprite('tower',0,0,128,256,240,66,32,64)
    flag(255,86)
  } else {
    sprite('hut',0,0,128,192,240,82,32,48)
    flag(263,97)
  }
  sprite('worker',frame*32,0,32,32,227,127)
  sprite('mage',frame*32,0,32,32,254,126)
  star(281,132-frame%3)
}
function paint(frame){
  ctx=map
  ctx.drawImage(inVillage?villageTerrain:terrain,0,0)
  const lv=levels()
  if(!inVillage)center(artStage(villageView(town).main.level)*3-3,frame)
  oval(36,202,17,3,'#20758c')
  tile('islands',0,9,37,187+[0,0,1,1,0,-1][frame],35)
  for(let i=0;i<7;i++)tile('islands',4+frame,3,18+i%2*11,59+i*19)
  if(inVillage)return drawVillage(frame)
  slots.forEach(([x,y],i)=>{
    if(i===town.selected){
      oval(x,y,25,16,'#b68839');oval(x,y,24,15,'#fff9a4');oval(x,y,22,13,'#d8d765')
      for(const a of [-1,1])for(const b of [-1,1]){
        const u=x+a*23,v=y+b*15
        rect(u-1,v-(b===1?6:0),3,7,ink);rect(u-(a===1?6:0),v-1,7,3,ink)
        rect(u,v-(b===1?6:0),1,7,'#fffbbb');rect(u-(a===1?6:0),v,7,1,'#fffbbb')
      }
    }
    field(town.types[i],x,y,lv[i])
    if(!preview&&town.job?.field===i)star(x+17,y-12-frame%3)
  })
}
function production(v,lv){
  if(online)return online.rates
  const rates=[0,0,0,0]
  v.types.forEach((type,i)=>rates[type]+=yields[lv[i]])
  return rates
}
function settle(v,now){
  if(online)return
  function accrue(to){
    const rates=production(v,v.levels)
    v.stock=v.stock.map((amount,i)=>Math.min(capacity(v,i),amount+rates[i]*(to-v.last)/60000))
    v.last=to
  }
  if(v.job&&v.job.due<=now){
    accrue(v.job.due)
    if(v.job.field!==undefined)v.levels[v.job.field]++
    else finishBuilding(v,v.job)
    v.job=null
  }
  accrue(now)
}
function price(type,level){return costs[type].map(n=>n*(level+1))}
function canBuy(amounts){return amounts.every((n,i)=>town.stock[i]>=n)}
const buttons=slots.map(([x,y],i)=>{
  const button=document.createElement('button')
  button.className='spot'
  button.style.left=x/4.8+'%'
  button.style.top=y/2.52+'%'
  button.innerHTML='<span></span>'
  button.onclick=()=>{town.selected=i;refresh()}
  $('scene').append(button)
  return button
})
function refresh(){
  const now=performance.now()
  settle(town,now)
  const lv=levels(),selected=town.selected,type=town.types[selected],level=lv[selected]
  const max=level===3,amounts=price(type,level),rates=production(town,lv)
  if(!inWorld)paint(matchMedia('(prefers-reduced-motion: reduce)').matches?0:Math.floor(now/210)%6)
  buttons.forEach((button,i)=>{
    button.setAttribute('aria-pressed',i===selected)
    button.classList.toggle('busy',!preview&&town.job?.field===i)
    button.firstChild.textContent=lv[i]
    button.title=names[town.types[i]]+' · '+lv[i]+' 级'
    button.setAttribute('aria-label',(i+1)+' 号 '+button.title)
  })
  goods.forEach((_,i)=>{
    $('amount'+i).textContent=Math.floor(town.stock[i])
    $('rate'+i).textContent='+'+rates[i]+'/h'
    $('cost'+i).textContent=amounts[i]
    $('cost'+i).classList.toggle('low',amounts[i]>town.stock[i])
  })
  $('mature').textContent=preview?'返回试玩':'繁荣预览'
  $('mature').setAttribute('aria-pressed',preview)
  const [homeX,homeY,homeName]=here()
  $('activeTown').textContent=homeName
  $('coord').textContent='('+homeX+', '+homeY+')'
  $('warehouseCap').textContent=capacity(town,0,preview)
  $('granaryCap').textContent=capacity(town,3,preview)
  if(inWorld)return
  $('effect').textContent=inVillage?'建筑用途':'每小时产量'
  ctx=$('sample').getContext('2d')
  ctx.clearRect(0,0,48,42)
  if(inVillage)return showVillage(now)
  $('sample').hidden=false
  field(type,24,26,level)
  $('title').textContent=names[type]+' · '+level+' 级'
  $('detail').textContent='第 '+(selected+1)+' 号田　'+goods[type]
  if(online)return livePanel(now)
  $('income').textContent=max?yields[level]:yields[level]+' → '+yields[level+1]
  $('costLabel').textContent=max?'已达试玩上限':'升级消耗'
  document.querySelector('.prices').style.display=max?'none':'flex'
  const job=!preview&&town.job
  $('duration').textContent=job?jobLabel(job):'试玩耗时'
  $('time').textContent=job?Math.ceil((job.due-now)/1000)+' 秒':max?'—':seconds[level]+' 秒'
  $('build').disabled=!preview&&(max||!!job||!canBuy(amounts))
  $('build').textContent=preview?'返回试玩':job?'施工中':max?'已满级':!canBuy(amounts)?'资源不足':'升级至 '+(level+1)+' 级'
}
function toggle(){preview=!preview;refresh()}
function start(){
  landscape()
  landscape(true)
  ctx=$('crest').getContext('2d')
  ctx.canvas.width=ctx.canvas.height=20
  flag(3,18)
  goods.forEach((label,i)=>{
    document.querySelector('.stock').insertAdjacentHTML('beforeend',
      '<div class="entry"><canvas data-kind="'+i+'"></canvas><div><small>'+label+'</small><b id="amount'+i+'"></b><em id="rate'+i+'"></em></div></div>')
    document.querySelector('.prices').insertAdjacentHTML('beforeend',
      '<b title="'+label+'"><canvas data-kind="'+i+'"></canvas><span id="cost'+i+'"></span></b>')
  })
  document.querySelectorAll('[data-kind]').forEach(cv=>icon(cv,Number(cv.dataset.kind)))
  $('terrain').value=!online&&location.hash==='#grain'?'grain':'plain'
  town=towns[$('terrain').value]
  setupChart()
  setupVillage(revealSelection)
  $('terrain').onchange=()=>{town=towns[$('terrain').value];revealSelection();refresh()}
  $('mature').onclick=toggle
  $('reset').onclick=()=>{
    preview=false
    towns[$('terrain').value]=town=village(town.types)
    revealSelection()
    refresh()
  }
  $('build').onclick=()=>{
    if(online)return liveBuild()
    if(preview)return toggle()
    if(inVillage)return orderBuilding()
    const now=performance.now()
    settle(town,now)
    const index=town.selected,level=town.levels[index],due=price(town.types[index],level)
    if(town.job||level===3||!canBuy(due))return refresh()
    town.stock=town.stock.map((value,i)=>value-due[i])
    town.job={field:index,due:now+seconds[level]*1000}
    refresh()
  }
  function revealSelection(){
    const view=$('viewport')
    view.scrollLeft=(inVillage?lots[town.plot][0]:slots[town.selected][0])*$('scene').clientWidth/480-view.clientWidth/2
  }
  new ResizeObserver(revealSelection).observe($('viewport'))
  revealSelection()
  refresh()
  setInterval(refresh,200)
}
Promise.all(Object.entries(images).map(async ([key,name])=>{
  const image=new Image()
  image.src='cc0/'+name+'.png'
  await image.decode()
  images[key]=image
})).then(async()=>{
  if(online)await connect()
  start()
  if(online){
    pollCity()
    if(online.request)submitPending()
  }
}).catch(error=>{
  $('build').textContent='素材加载失败'
  console.error(error)
})
