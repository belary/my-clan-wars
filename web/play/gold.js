'use strict'
// Shared by resource fields and village center. Quotes are fetched on demand.
let gold=null
let goldTimer
const goldErrors={
 insufficient_gold:'金币不足，请继续等待或重新报价。',
 quote_changed:'价格已变化，请重新报价并确认。',
 balance_changed:'金币余额已变化，请重新报价并确认。',
 request_id_conflict:'原请求与记录不符，已停止付款，请核对进度。',
 finish_disabled:'金币消费已关闭，可以继续正常建造和等待。',
 unsupported_building:'该类型暂不支持金币立即完工。'
}
const goldReasons={
 finish_disabled:'本世界暂未开放金币立即完工，可以继续等待。',
 unsupported_building:'该类型暂不支持金币立即完工，可以继续等待。',
 insufficient_gold:'金币不足，可以继续等待。',
 queue_blocked:'前序事件结算中，请稍后再试。',
 settling:'订单已到期，正在自然结算，本次不扣金币。',
 world_unavailable:'世界当前不可付款。',
 completed_naturally:'订单已自然完工，本次不扣金币。',
 already_paid:'其他终端已付款完成，本次不重复扣费。'
}
function goldText(text){if(gold)$('goldMessage').textContent=text}
function goldName(code){
 const type=resourceKeys.indexOf(code)
 return type>=0?names[type]:buildings[code]?.[0]||code
}
function goldJob(){
 const c=online.city,o=c?.active_order
 if(!o)return null
 const site=c.buildings.find(s=>s.id===o.building_id)
 return site?{...o,site}:null
}
async function goldBalance(){
 const current=gold
 const balance=await gameAPI('/gold')
 if(gold!==current)return
 if(gold)gold.balance=balance.balance
 goldRender()
}
async function goldConnect(city){
 gold={balance:null,quote:null,busy:false,message:'',context:[online.world,city.world_player_id,city.id].join(':')}
 $('goldBar').hidden=false
 $('finishOpen').onclick=goldOpen
 $('finishCancel').onclick=()=>{gold.quote=null;$('finishDialog').close()}
 $('finishConfirm').onclick=goldPay
 $('finishCheck').onclick=goldCheck
 $('finishRetry').onclick=goldRetry
 gold.storageKey='mist.finish.v1:'+gold.context
 gold.pending=goldReadPending()
 if(!goldTimer)goldTimer=setInterval(goldTick,200)
 $('finishDialog').oncancel=() => {gold.quote=null}
 window.addEventListener('hashchange',()=>{$('finishDialog').close();gold.quote=null;goldRender()},{signal:online.cityLifetime.signal})
 try{await goldBalance()}catch{goldText('金币余额暂时无法读取，请稍后重试。')}
 goldRender()
 if(gold.pending)await goldCheck()
}
function goldCityChanged(){
 if(!gold)return
 if(gold.quote&&goldJob()?.id!==gold.quote.order_id){gold.quote=null;$('finishDialog').close()}
 goldRender()
}
function goldRender(){
 if(!gold)return
 $('goldBalance').textContent=gold.balance??'—'
 const job=goldJob()
 $('goldJob').textContent=job?goldName(job.site.code)+' · '+(job.site.slot<=18?'资源田 '+job.site.slot:'建筑位 '+job.site.slot)+' · 施工中':'暂无施工'
 $('finishOpen').hidden=!job
 $('finishOpen').disabled=gold.busy||online.saving||!!online.request||online.expired||!!gold.pending||!!gold.storageError
 $('finishCheck').hidden=!gold.pending
 $('finishCheck').disabled=gold.busy||online.expired
 $('finishRetry').hidden=!gold.pending||!gold.retry
 $('finishRetry').disabled=gold.busy||online.expired||goldJob()?.id!==gold.pending?.order
 goldTick()
}
async function goldOpen(){
 if(!gold||gold.busy||online.saving||online.request||online.expired||gold.pending||gold.storageError)return
 const job=goldJob();if(!job)return
 const state=gold,view=location.hash
 gold.busy=true;goldRender()
 try{
 const q=await gameAPI(online.path+'/orders/'+job.id+'/finish-quote')
 if(!goldCurrent(state)||goldJob()?.id!==job.id||location.hash!==view)return
 gold.quote=q;gold.balance=q.balance;gold.expires=performance.now()+q.remaining_seconds*1000/online.base.speed
 $('finishTown').textContent=online.guide.name||$('activeTown').textContent
 $('finishSite').textContent=(job.site.slot<=18?'资源田 ':'建筑位 ')+job.site.slot+' · '+goldName(q.building_code)
 $('finishLevels').textContent=q.current_level+' → '+q.target_level
 $('finishRemaining').textContent=clockLabel(q.remaining_seconds/online.base.speed)
 $('finishPrice').textContent=q.price+' 枚金币'
 $('finishBalances').textContent=q.balance+' → '+(q.balance_after??'—')
 $('finishReason').textContent=goldReasons[q.reason]||'付款后立即完成本单，原建造材料不再重复扣除。'
 if(q.reason==='insufficient_gold')$('finishReason').textContent='还差 '+(BigInt(q.price)-BigInt(q.balance))+' 枚金币，可以继续等待。'
 $('finishConfirm').disabled=!q.available
 if(!$('finishDialog').open)$('finishDialog').showModal()
 }catch(e){goldAuthError(e);goldText(e.message)}finally{gold.busy=false;goldRender()}
}

function goldTick(){
 if(!gold?.quote)return
 const q=gold.quote
 const remaining=Math.max(0,Math.ceil((gold.expires-performance.now())/1000))
 $('finishRemaining').textContent=clockLabel(remaining)
 $('finishConfirm').disabled=gold.busy||online.expired||!q.available||remaining===0
 if(remaining===0&&q.available){
 q.available=false
 $('finishReason').textContent='订单已到期，停止付款，正在刷新自然结算进度。'
 syncCity()
 }
}
function goldSameQuote(a,b){
 return ['order_id','building_id','quote_version','price','balance'].every(k=>a[k]===b[k])
}
async function goldRefresh(){
 const state=gold
 online.version++;online.read?.abort()
 const [city,balance]=await Promise.all([gameAPI(online.path),gameAPI('/gold')])
 if(!goldCurrent(state))return
 applyCity(city);gold.balance=balance.balance;online.needsSync=false;goldRender()
}
async function goldDone(r){
 const messages={
 paid:'立即完工成功，花费 '+r.charged+' 枚金币。',
 completed_naturally:'订单已自然完工，本次不扣金币。',
 already_paid:'其他终端已付款完成，本次不重复扣费。'
 }
 gold.quote=null;$('finishDialog').close()
 goldText(messages[r.result]||'等待核对付款结果。')
 try{await goldRefresh()}catch{goldText('订单结果已确认，村庄或余额同步失败，请刷新进度。');online.needsSync=true}
}
async function goldPay(){
 if(!gold?.quote||gold.busy||online.saving||online.expired||gold.pending||gold.storageError||$('finishConfirm').disabled)return
 const state=gold,q=gold.quote
 if(goldJob()?.id!==q.order_id||performance.now()>=gold.expires)return
 gold.busy=true;goldRender()
 try{
 const latest=await gameAPI(online.path+'/orders/'+q.order_id+'/finish-quote')
 if(!goldCurrent(state))return
 if(['completed_naturally','already_paid'].includes(latest.reason)){
 await goldDone({result:latest.reason,charged:'0'});return
 }
 if(!goldSameQuote(q,latest)||!latest.available){
 gold.busy=false
 await goldOpen()
 $('finishReason').textContent=goldReasons[latest.reason]||'报价或余额已变化，请重新确认。'
 return
 }
 if(!goldCurrent(state)||goldJob()?.id!==q.order_id||performance.now()>=gold.expires||!$('finishDialog').open)return
 const body={request_id:crypto.randomUUID(),quote_version:q.quote_version,expected_price:q.price,expected_balance:q.balance}
 if(!goldSave(q.order_id,body))return
 await goldSend(q.order_id,body)
 }catch(e){goldAuthError(e);goldText(e.message)}finally{gold.busy=false;goldRender()}
}
async function goldSend(order,body){
 const state=gold
 online.saving=true;online.version++;online.read?.abort()
 try{
 const r=await gameAPI(online.path+'/orders/'+order+'/finish-now',body)
 if(!goldCurrent(state))return
 goldClearPending();await goldDone(r)
 }catch(e){
 if(!goldCurrent(state))return
 if(goldAuthError(e))return
 if(e.status&&!e.retryable){
 goldClearPending();gold.quote=null;$('finishDialog').close()
 goldText(goldErrors[e.code]||e.message)
 try{await goldRefresh()}catch{online.needsSync=true}
 }else{
 gold.quote=null;$('finishDialog').close()
 goldText('付款结果待核对，已保留原请求。')
 await goldCheckResult(state)
 }
 }finally{online.saving=false;scheduleSync();goldRender()}
}

function goldCurrent(state){return gold===state&&!online.expired&&!!online.token}
function goldAuthError(e){
 if(e.status!==401&&e.status!==403)return false
 online.expired=true;online.token='';gold.quote=null
 $('finishDialog').close();goldText('身份已失效，请重新进入原村庄后核对付款。');goldRender()
 return true
}
function goldReadPending(){
 try{
 const raw=sessionStorage.getItem(gold.storageKey)
 if(!raw)return null
 if(raw.length>2048)throw Error('oversized stored payment')
 const p=JSON.parse(raw),b=p.body
 const positive=s=>typeof s==='string'&&/^[1-9][0-9]*$/.test(s)&&BigInt(s)<=9223372036854775807n
 const coins=s=>typeof s==='string'&&/^(0|[1-9][0-9]*)$/.test(s)&&BigInt(s)<=9223372036854775807n
 if(!positive(p.order)||!b||typeof b.request_id!=='string'||!/^[!-~]{1,64}$/.test(b.request_id)||
 typeof b.quote_version!=='string'||!/^[!-~]{1,64}$/.test(b.quote_version)||
 !coins(b.expected_price)||!coins(b.expected_balance))throw Error('invalid stored payment')
 return {order:p.order,body:{request_id:b.request_id,quote_version:b.quote_version,expected_price:b.expected_price,expected_balance:b.expected_balance}}
 }catch{
 gold.storageError=true;goldText('无法读取原付款记录，已停止新付款，请核对原订单。');return null
 }
}
function goldSave(order,body){
 const p={order,body}
 try{
 const raw=JSON.stringify(p)
 sessionStorage.setItem(gold.storageKey,raw)
 if(sessionStorage.getItem(gold.storageKey)!==raw)throw Error('storage not retained')
 gold.pending=p;gold.retry=false;return true
 }catch{
 goldText('无法保存原请求，尚未付款。请允许本页使用会话存储。');return false
 }
}
function goldClearPending(){
 gold.pending=null;gold.retry=false
 try{sessionStorage.removeItem(gold.storageKey)}catch{
 gold.storageError=true
 goldText('已确认付款结果，但本页无法移除旧记录，请重新进入核对。')
 }
}
async function goldCheckResult(state){
 if(!state.pending||!goldCurrent(state))return
 const p=state.pending
 try{
 const r=await gameAPI(online.path+'/orders/'+p.order+'/finish-result',null,AbortSignal.timeout(10000),{'X-Request-ID':p.body.request_id})
 if(!goldCurrent(state)||state.pending!==p)return
 if(['paid','completed_naturally','already_paid'].includes(r.result)){
 goldClearPending();await goldDone(r)
 }else{
 gold.retry=goldJob()?.id===p.order
 goldText('原付款尚未确认。可继续核对，或明确重试原付款。')
 }
 }catch(e){
 if(goldCurrent(state)&&!goldAuthError(e))goldText('原付款结果暂时无法核对，记录已保留，请稍后再核对。')
 }
}
async function goldCheck(){
 if(!gold?.pending||gold.busy||online.saving||online.expired)return
 const state=gold
 gold.busy=true;goldRender()
 try{await goldCheckResult(state)}finally{gold.busy=false;goldRender()}
}
async function goldRetry(){
 if(!gold?.pending||!gold.retry||gold.busy||online.saving||online.expired)return
 const state=gold,p=state.pending
 if(goldJob()?.id!==p.order)return
 gold.busy=true;gold.retry=false;goldRender()
 try{
 await goldCheckResult(state)
 if(goldCurrent(state)&&gold.pending===p&&gold.retry&&goldJob()?.id===p.order)await goldSend(p.order,p.body)
 }finally{gold.busy=false;goldRender()}
}
