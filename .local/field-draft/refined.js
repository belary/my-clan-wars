const pos=[[136,40],[203,32],[277,32],[344,40],[91,84],[159,85],[321,85],[389,84],[73,132],[407,132],[91,180],[159,179],[321,179],[389,180],[136,218],[203,223],[277,223],[344,218]];
const standard=[0,3,2,0,1,0,3,2,3,1,2,1,0,3,3,2,1,3],isRich=location.hash==='#grain',types=isRich?standard.map((k,i)=>[0,4,7].includes(i)?k:3):standard;
let chosen=6,lv=Array(18).fill(0);
function road(p,q,w){let [x,y]=p,[a,z]=q,n=Math.round(Math.hypot(x-a,y-z));for(let i=0;i<=n;i++){let t=i/n,u=x+(a-x)*t+Math.sin(t*6.28)*Math.min(n*.065,4),v=y+(z-y)*t+Math.sin(t*6.28)*Math.min(n*.08,4);o(u,v,w,w-1,'#deb974');if(rand(3)===0)b(u+rand(5)-2,v+rand(4)-2,2,1,'#f8d88c')}}
function shore(y){return Math.round(14+((y-130)/121)**2*75+6*Math.sin(y/19)+2*Math.sin(y/6)+Math.cos(y/2))}
function boat(x,y){o(x,y+5,16,3,'#277c92');b(x-13,y,27,4,ink);b(x-11,y+4,23,2,ink);b(x-11,y+1,23,2,'#b56a3a');b(x-12,y,25,1,'#ffcf79');b(x,y-24,2,24,ink);for(let k=0;k<18;k++){let w=11-Math.floor(k*.6);b(x-w-1,y-3-k,w+1,1,'#765739');b(x-w,y-3-k,w,1,k%5===0?'#f9d590':'#ffedba');if(k<14)b(x+3,y-3-k,w-2,1,'#fff0c8')}b(x+2,y-24,6,3,'#da573c');b(x-13,y+7,15,1,'#9ff8e4')}
function bg(){
c=g;r=1567;b(0,0,480,252,'#419da9');
for(let y=0;y<252;y++){let xx=shore(y);for(let [d,col] of [[-25,'#51b8bb'],[-15,'#6fd1c6'],[-8,'#c1eee0'],[-5,'#fff3c3'],[-4,'#e3b16a'],[0,'#ad7246'],[2,'#bd9957'],[4,'#719e50'],[6,'#a3cb68']])b(xx+d,y,480,1,col);if(y%3===0){b(rand(Math.max(1,xx-10)),y,rand(7)+1,1,'#9cdeda');b(xx-7,y,3,1,'#efffe3')}}
for(let i=0;i<1250;i++){let x=rand(480),y=rand(252);if(x<shore(y)+9)continue;o(x,y,rand(6)+1,rand(2)+1,['#a8cf6b','#afd36f','#9ac665','#99c661'][rand(4)])}
for(let j=0;j<1600;j++){let x=rand(480),y=rand(252);if(x<shore(y)+7)continue;let color=['#cce181','#8abb5b','#92c15d','#b9d971'][rand(4)];b(x,y,rand(3)+1,1,color);if(j%7===0){b(x+1,y-2,1,2,'#7daf54');b(x+3,y-1,1,1,'#7daf54')}if(j%23===0){b(x,y,1,2,'#699642');b(x-1,y-1,3,1,hi);b(x,y-2,1,3,hi);b(x,y-1,1,1,'#fabb43')}}
let ring=[0,1,2,3,7,9,13,17,16,15,14,10,8,4,0].map(i=>[240+(pos[i][0]-240)*.69,132+(pos[i][1]-132)*.69]);
for(let j=1;j<ring.length;j++)road(ring[j-1],ring[j],3);
for(let [x,y] of pos)road([240+(x-240)*.69,132+(y-132)*.69],[x,y],2);
road([124,132],[356,132],3);road([240,62],[240,196],3);
for(let j=0;j<210;j++){let x=rand(480),y=rand(268);if(x<shore(y)+14)continue;if((x-240)**2/206**2+(y-126)**2/139**2>1.03&&pos.every(([a,z])=>Math.abs(x-a)>28||Math.abs(y-z)>30)){if(j%4===0)tile(78,x,y,1);else fir(x,y)}}
for(let [x,y] of [[109,15],[86,44],[51,84],[39,97],[41,173],[35,157],[72,213],[310,254],[384,229],[410,219],[444,156],[429,69],[411,55],[386,30],[368,16],[193,94],[286,99],[121,151],[353,159]]){
o(x,y,8,3,'#7aa94b');fir(x-8,y+2);jitter(x,y);tile(78,x+7,y,1)}
function jitter(x,y){if(rand(2))pine(x,y);else birch(x,y)}
for(let i=0;i<16;i++){let x=430+rand(55);let y=10+rand(241);if(x<446&&y>86&&y<185)continue;pine(x,y);fir(x+10,y+2)}
for(let [x,y] of [[27,45],[40,58],[20,86],[423,39],[398,237],[465,192],[448,98],[432,227],[367,68],[108,112],[177,53],[299,59],[122,197],[312,206],[55,202],[211,183],[291,188]])tile(77,x,y,1);
for(let i=0;i<3;i++){let x=28+i*10,y=20+i%2*7;b(x,y,3,1,hi);b(x+3,y+1,2,1,hi);b(x+5,y,3,1,hi)}
boat(37,228);for(let i=0;i<15;i++){b(53+i*2,210,1,10,ink);b(53+i*2,211,2,8,'#b3713f');b(53+i*2,211,1,7,'#e4a356')}for(let j of [53,64,76]){b(j,207,3,15,ink);b(j,208,2,12,'#925739');b(j,207,2,2,'#ffdb89')}
for(let j=0;j<13;j++){let x=rand(56),y=rand(25);o(x,y,15,4,'#bfe2dba1');o(x+5,y-4,10,4,'#dcf1e7a1')}
for(let [x,y] of [[40,117],[64,66],[100,146],[135,117],[306,161],[354,109],[454,176],[404,21]]){tile(29,x,y);tile(78,x+8,y+3,1)}
for(let [x,y] of [[58,56],[422,104],[435,207],[180,249]]){o(x,y+2,8,3,'#79ab5d');o(x,y+1,6,3,'#44405c');o(x,y,5,2,'#8890a6');pix(x-5,y-14,'.....k/....kak/...kabck/...kabck/...kabck/k..kabck/kckkabck..k/kbckabck.kak/.kckabckkack/.kbkabckabk/..kkabcbck/...kkbckk/....kck/.....k',{k:'#265675',a:'#e0ffff',b:'#76f9fa',c:'#23bace'});sparkle(x+5,y-13)}
for(let [x,y] of [[110,68],[298,56],[178,125],[161,51],[45,154],[411,169],[259,202],[216,161],[284,182],[441,71],[93,236]]){b(x,y,1,3,ink);b(x-2,y-1,2,3,'#2e7fb7');b(x+1,y-2,2,3,'#25799c');b(x-2,y-1,2,1,'#98ecff');b(x+1,y-2,2,1,'#a3ffff')}
}
function hamlet(){
o(240,129,51,25,'#7ea248');o(240,127,50,25,'#c1c865');o(240,129,44,22,'#e0bb6c');o(240,129,41,19,'#efcd82');
for(let i=0;i<110;i++){let x=201+rand(78),y=112+rand(34);if((x-240)**2/39**2+(y-129)**2/16**2<1)b(x,y,3,2,'#d9ad60')}
for(let j of [-1,1]){let x=240+j*33;pine(x,115);fir(x-j*11,112);tile(78,x+j*10,122,1);for(let i=0;i<4;i++)tile(81,240+j*(17+8*i),140-Math.floor(i*i*0.55))}
flag(244,91);home(240,115,16,1);home(212,132,10,0);home(268,132,10,0);
for(let x of [223,257]){b(x-4,105,9,15,ink);b(x-3,106,7,13,'#ceb790');b(x-3,108,4,11,'#f9e2b0');b(x-1,110,2,5,ink);for(let j=0;j<11;j++){let w=6-Math.floor(.55*j);b(x-w,106-j,2*w+1,1,ink);if(j>1)b(x-w+1,106-j,2*w-1,1,'#3376b5')}b(x-1,96,2,2,cream)}
tile(109,233,137,1);tile(108,249,134,1);tile(122,195,147,1);tile(120,285,149,1);tile(57,272,149);tile(104,212,147);sparkle(229,85);sparkle(257,92)
}
function draw(){bg();hamlet();pos.forEach(([x,y],i)=>{if(i===chosen){o(x,y,25,17,'#b68539');o(x,y,24,16,'#ffec88');o(x,y,22,14,'#d4da67');for(let s of [-1,1])for(let t of [-1,1]){let a=x+s*23,v=y+t*15;b(a-1,v-(t===1?6:0),3,7,ink);b(a-(s===1?6:0),v-1,7,3,ink);b(a,v-(t===1?6:0),1,7,'#fff6a3');b(a-(s===1?6:0),v,7,1,'#fff6a3')}}
slot(types[i],x,y,lv[i]);let el=spots[i];el.classList.toggle('active',i===chosen);el.firstChild.textContent=lv[i];el.setAttribute('aria-label',keys[types[i]]+' '+(i+1)+'号 '+lv[i]+'级')})
let t=types[chosen],l=lv[chosen];c=by('pick').getContext('2d');c.clearRect(0,0,44,44);slot(t,22,25,l);c=g;
by('label').textContent=keys[t]+' · '+l+' 级';by('desc').textContent='第 '+(chosen+1)+' 号田　产出'+goods[t];by('yld').innerHTML=[2,5,9,14][l]+'　<span class="good">→　'+[5,9,14,20][l]+'</span>';
by('clock').textContent=['00:02:00','00:05:00','00:10:00','00:15:00'][l];by('grow').textContent=l===3?'还原预览':'升级至 '+(l+1)+' 级';
document.querySelectorAll('.cost b').forEach((v,i)=>v.textContent=[[25,45,25,15],[40,25,35,20],[55,40,25,25],[35,40,20,10]][t][i]*(l+1));
}
let spots=pos.map(([x,y],i)=>{let el=document.createElement('button');el.className='spot';el.style.left=x/4.8+'%';el.style.top=y/2.52+'%';el.innerHTML='<span></span>';el.onclick=()=>{chosen=i;draw()};document.querySelector('.scene').append(el);return el});
goods.forEach((a,i)=>{document.querySelector('.stock').insertAdjacentHTML('beforeend','<div class="entry"><canvas data-pic="'+i+'"></canvas><div><small>'+a+'</small><b>'+[320,280,240,360][i]+'</b></div></div>');by('costs').insertAdjacentHTML('beforeend','<div class="cost"><canvas data-pic="'+i+'"></canvas><b></b></div>')});
by('coord').textContent=isRich?'(68, 58)':'(61, 63)';by('type').textContent=isRich?'粮谷　1 · 1 · 1 · 15':'均衡地　4 · 4 · 4 · 6';
by('grow').onclick=()=>{lv[chosen]=(lv[chosen]+1)%4;draw()};
atlases[0].src='data:image/png;base64,TOWN_ATLAS';atlases[1].src='data:image/png;base64,FARM_ATLAS';
Promise.all(atlases.map(a=>a.decode())).then(()=>{document.querySelectorAll('[data-pic]').forEach(cv=>icon(cv,cv.dataset.pic));draw();window.ready=true})
