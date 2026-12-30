'use strict'
let training=null
const trainingReasons={
 batch_limit:'每批最多 20 人',crop_capacity:'可持续供粮',wood:'木材',clay:'黏土',iron:'铁矿',crop:'粮食',
 queue_busy:'已有训练批次'
}
const trainingErrors={
 training_disabled:'本世界训练接单已关闭，已有批次继续完成。',
 training_pending:'已有训练批次，请等待完成。',
 insufficient_crop:'余粮不足，请先升级农场。',
 insufficient_resources:'材料不足，请先积累资源。',
 quote_changed:'训练条款已变化，请重新核对并确认。',
 request_id_conflict:'原编号与记录不符，请核对原训练。'
}
function trainingCurrent(s){return training===s&&!online.expired&&!!online.token}
function trainingText(text){$('trainingMessage').textContent=text}
function trainingAmount(value){return (Number(value)/1e6).toLocaleString('zh-CN',{maximumFractionDigits:6})}
function trainingCosts(value){return resourceKeys.map(k=>trainingAmount(value[k])).join(' / ')}
function trainingQuantity(){
 const text=$('trainingQuantity').value
 const n=Number(text)
 return /^[1-9][0-9]*$/.test(text)&&Number.isInteger(n)&&n<=20?n:null
}
function trainingReadPending(s){
 try{
  const raw=sessionStorage.getItem(s.key)
  if(!raw)return null
  if(raw.length>2048)throw Error()
  const b=JSON.parse(raw)
  if(typeof b.request_id!=='string'||!/^[!-~]{1,64}$/.test(b.request_id)||
    typeof b.troop_code!=='string'||!/^[a-z0-9_]{1,32}$/.test(b.troop_code)||
    !Number.isInteger(b.quantity)||b.quantity<1||b.quantity>20||
    typeof b.quote_version!=='string'||!/^[!-~]{1,64}$/.test(b.quote_version))throw Error()
  return {request_id:b.request_id,troop_code:b.troop_code,quantity:b.quantity,quote_version:b.quote_version}
 }catch{s.storageError=true;trainingText('无法读取原训练记录，请核对城市进度。');return null}
}
async function trainingConnect(city){
 const s=training={busy:false,quote:null,pending:null,retry:false,options:[],enabled:false,serial:0,
   key:['mist.training.v1',online.world,city.world_player_id,city.id].join(':')}
 $('trainingBar').hidden=false
 $('trainingDialog').close()
 $('trainingOpen').onclick=()=>trainingOpen('barracks')
 $('stableOpen').onclick=()=>trainingOpen('stable')
 $('garrisonOpen').onclick=()=>trainingOpen('garrison')
 $('trainingPreview').onclick=trainingPreview
 $('trainingQuantity').oninput=()=>{s.quote=null;trainingRender()}
 $('trainingQuantity').onchange=trainingPreview
 $('trainingTroop').onchange=trainingPreview
 $('trainingMax').onclick=trainingMax
 $('trainingOrder').onclick=trainingConfirmOpen
 $('trainingCancel').onclick=()=>{$('trainingDialog').close();s.confirmed=null}
 $('trainingDialog').oncancel=()=>{s.confirmed=null}
 $('trainingConfirm').onclick=trainingPay
 $('trainingCheck').onclick=trainingCheck
 $('trainingRetry').onclick=trainingRetry
 s.pending=trainingReadPending(s)
 try{await trainingOptions(s)}catch(e){trainingText(e.message)}
 trainingCityChanged()
 if(s.pending)await trainingCheck()
}
async function trainingOptions(s){
 const options=await gameAPI(online.path+'/training/options')
 if(!trainingCurrent(s))return
 s.options=options.options;s.enabled=options.enabled;s.roster=null
 $('stableOpen').hidden=!s.options.some(o=>o.requirements?.stable)
 trainingSelect(s)
}
function trainingSelect(s){
 const selected=$('trainingTroop').value,facility=s.mode==='stable'?'stable':'barracks'
 const options=s.options.filter(o=>o.requirements?.[facility])
 $('trainingTroop').replaceChildren(...options.map(o=>{
  const option=document.createElement('option');option.value=o.code;option.textContent=o.name;return option
 }))
 if(options.some(o=>o.code===selected))$('trainingTroop').value=selected
 s.facility=facility
}
async function trainingOpen(mode){
 if(!training)return
 training.mode=mode
 $('trainingPanel').hidden=false
 trainingRender()
 if(mode!=='garrison'&&!training.pending&&!training.busy){
  const s=training;s.quote=null;trainingRender()
  try{await trainingOptions(s);if(trainingCurrent(s))await trainingPreview()}
  catch(e){if(trainingCurrent(s)){trainingAuthError(e);trainingText(e.message)}}
 }
}
function trainingCityChanged(){
 if(!training)return
 const s=training
 const mode=online.city.governance?.mode
 const changed=s.governanceMode!==undefined&&s.governanceMode!==mode
 const reprice=changed&&s.quote&&!$('trainingPanel').hidden
 if(changed){
   s.serial++
   s.quote=null
   if(s.confirmed){
     s.confirmed=null
     $('trainingDialog').close()
   }
   $('trainingDuration').textContent=$('trainingFinish').textContent='—'
   trainingText('城市方针已变化，请重新预览。')
 }
 s.governanceMode=mode
 if(s.quote&&s.speed!==online.base.speed){
   s.quote=null
   $('trainingDuration').textContent=$('trainingFinish').textContent='—'
   trainingText('世界速度已变化，请重新预览。')
 }
 if(s.confirmed&&(online.city.active_training||online.city.pending_events)){
  s.confirmed=null;$('trainingDialog').close()
 }
 trainingRender()
 if(reprice)void trainingPreview()
}
function trainingRender(){
 const s=training
 if(!s||!online?.city)return
 const city=online.city
 const key=typeof inVillage!=='undefined'&&inVillage?liveProject().key:null
 if(key!==s.selection){
  s.selection=key
  if(key==='barracks'||key==='stable'||key==='rally')s.mode=key==='rally'?'garrison':key
 }
 const mode=s.mode
 if(mode&&mode!=='garrison'&&s.facility!==mode){
  s.quote=null;s.serial++;trainingSelect(s)
  for(const id of ['trainingUnitCost','trainingCost','trainingDuration','trainingFinish','trainingCrop'])$(id).textContent='—'
  $('trainingLimits').textContent=''
 }
 $('trainingPanel').hidden=!mode
 $('trainingTitle').textContent=mode==='garrison'?'集结点 · 驻军':mode==='stable'?'马厩 · 训练':'兵营 · 训练'
 $('trainingRecruit').hidden=mode!=='barracks'&&mode!=='stable'
 $('garrisonTable').hidden=mode!=='garrison'
 const batch=city.active_training
 const name=code=>s.options.find(o=>o.code===code)?.name||code
 if(batch){
  const seconds=Math.max(0,(Date.parse(batch.finish_at)-Date.parse(city.estimated_at))/1000/online.base.speed-(performance.now()-online.base.start)/1000)
  $('trainingBatch').textContent='在训 '+name(batch.troop_code)+' × '+batch.quantity+' · '+(!city.pending_events&&seconds>0?clockLabel(seconds):'结算中')
 }else $('trainingBatch').textContent='暂无训练批次'
 $('trainingSummary').textContent='现役耗粮 '+trainingAmount(city.upkeep_per_hour||'0')+
   ' / 小时 · 在训预留 '+trainingAmount(city.reserved_per_hour||'0')+
   ' / 小时 · 当前净粮 '+trainingAmount(city.economy.rate_per_hour.crop)+' / 小时'
 const roster=JSON.stringify(city.garrison||[])
 if(s.roster!==roster){
  s.roster=roster
  const table=document.createElement('table')
  const head=table.createTHead().insertRow()
  for(const text of ['兵种','驻军','单兵耗粮 / 小时','合计耗粮 / 小时']){
   const th=document.createElement('th');th.textContent=text;head.append(th)
  }
  const body=table.createTBody()
  for(const troop of city.garrison||[]){
   const row=body.insertRow()
   for(const text of [name(troop.troop_code),troop.quantity,trainingAmount(troop.unit_upkeep_per_hour),
     trainingAmount((BigInt(troop.quantity)*BigInt(troop.unit_upkeep_per_hour)).toString())]){
    const cell=row.insertCell();cell.textContent=text
   }
  }
  if(!(city.garrison||[]).length){
   const row=body.insertRow(),cell=row.insertCell();cell.colSpan=4;cell.textContent='暂无驻军'
  }
  $('garrisonTable').replaceChildren(table)
 }
 const blocked=s.busy||online.saving||!!online.request||online.expired||!!s.pending||s.storageError
 $('trainingOpen').disabled=online.expired
 $('stableOpen').disabled=online.expired
 $('garrisonOpen').disabled=online.expired
 for(const id of ['trainingTroop','trainingQuantity','trainingMax','trainingPreview'])$(id).disabled=!!blocked
 $('trainingOrder').disabled=!!(blocked||online.needsSync||batch||!s.enabled||!s.quote||
   trainingQuantity()!==s.quote.quantity||s.quote.quantity>s.quote.max_quantity||!s.quote.quote_version)
 $('trainingConfirm').disabled=!!(blocked||!s.confirmed||online.needsSync)
 $('trainingCheck').hidden=!s.pending
 $('trainingCheck').disabled=s.busy||online.saving||online.expired
 $('trainingRetry').hidden=!s.pending||!s.retry
 $('trainingRetry').disabled=s.busy||online.saving||online.expired
 if(!s.enabled)$('trainingLimits').textContent='本世界训练接单已关闭，已有批次继续完成。'
}
function trainingShowQuote(q){
 const s=training
 s.quote=q
 s.speed=online.base.speed
 $('trainingUnitCost').textContent=trainingCosts(q.option.unit_cost)
 $('trainingCost').textContent=trainingCosts(q.cost)
 $('trainingDuration').textContent=q.unit_seconds?clockLabel(q.unit_seconds*q.quantity/online.base.speed):'—'
 $('trainingFinish').textContent=q.finish_at?new Date(Date.now()+q.unit_seconds*q.quantity*1000/online.base.speed).toLocaleTimeString('zh-CN'):'—'
 $('trainingCrop').textContent=trainingAmount(q.crop_net_per_hour)+' → '+
   (q.crop_net_after_training_per_hour==null?'供粮不足':trainingAmount(q.crop_net_after_training_per_hour))
 $('trainingLimits').textContent='本次最多 '+q.max_quantity+' 人'+(q.limits.length?' · '+q.limits.map(v=>v==='missing_prerequisite'?'需已建成的'+(q.option.requirements?.stable?'马厩':'兵营')+' 1 级':trainingReasons[v]||v).join('、'):'')
 trainingRender()
}
async function trainingPreview(){
 const s=training,n=trainingQuantity()
 if(!s||s.busy||s.pending||!trainingCurrent(s))return
 s.quote=null;trainingRender()
 if(n===null){trainingText('人数须为 1～20 的整数。');return}
 if(!s.enabled){trainingText(trainingErrors.training_disabled);return}
 const code=$('trainingTroop').value,serial=++s.serial
 if(!code){trainingText('暂无可训练兵种。');return}
 try{
  const q=await gameAPI(online.path+'/training/preview?troop_code='+encodeURIComponent(code)+'&quantity='+n)
  if(!trainingCurrent(s)||serial!==s.serial||trainingQuantity()!==n||$('trainingTroop').value!==code)return
  trainingShowQuote(q);trainingText('')
 }catch(e){if(trainingCurrent(s)&&serial===s.serial){trainingAuthError(e);trainingText(trainingErrors[e.code]||e.message)}}
}
async function trainingMax(){
 const s=training
 if(!s||s.busy||s.pending||!s.enabled)return
 const code=$('trainingTroop').value,serial=++s.serial
 try{
  const q=await gameAPI(online.path+'/training/preview?troop_code='+encodeURIComponent(code)+'&quantity=1')
  if(!trainingCurrent(s)||serial!==s.serial)return
  if(q.max_quantity<1){trainingShowQuote(q);return}
  $('trainingQuantity').value=String(q.max_quantity)
  await trainingPreview()
 }catch(e){if(trainingCurrent(s)){trainingAuthError(e);trainingText(trainingErrors[e.code]||e.message)}}
}
function trainingConfirmOpen(){
 if($('trainingOrder').disabled)return
 const s=training
 s.confirmed=s.quote
 $('trainingConfirmTerms').textContent=s.quote.option.name+' × '+s.quote.quantity+
   '，消耗 '+trainingCosts(s.quote.cost)+'，用时 '+clockLabel(s.quote.unit_seconds*s.quote.quantity/online.base.speed)+'。'
 $('trainingConfirmReason').textContent='确认后一次扣除材料，整批训练完成后开始耗粮。'
 $('trainingDialog').showModal();trainingRender()
}
async function trainingPay(){
 const s=training,q=s?.confirmed
 if(!q||$('trainingConfirm').disabled)return
 s.busy=true;trainingRender()
 try{
  const latest=await gameAPI(online.path+'/training/preview?troop_code='+encodeURIComponent(q.option.code)+'&quantity='+q.quantity)
  if(!trainingCurrent(s)||!$('trainingDialog').open)return
  if(latest.quote_version!==q.quote_version||latest.max_quantity<q.quantity){
   s.confirmed=null;$('trainingDialog').close();trainingShowQuote(latest)
   trainingText('费用、耗时或可训数量已变化，请重新确认。');return
  }
  const body={request_id:crypto.randomUUID(),troop_code:q.option.code,quantity:q.quantity,quote_version:q.quote_version}
  try{
   const raw=JSON.stringify(body)
   sessionStorage.setItem(s.key,raw)
   if(sessionStorage.getItem(s.key)!==raw)throw Error()
   s.pending=body;s.retry=false
  }catch{trainingText('无法保存原请求，尚未开训。');return}
  $('trainingDialog').close();s.confirmed=null
  await trainingSend(s)
 }catch(e){if(trainingCurrent(s)){trainingAuthError(e);trainingText(trainingErrors[e.code]||e.message)}}
 finally{if(training===s){s.busy=false;trainingRender()}}
}
function trainingClear(s){
 s.pending=null;s.retry=false
 try{sessionStorage.removeItem(s.key)}catch{s.storageError=true}
}
async function trainingRefresh(s){
 online.version++;online.read?.abort()
 const city=await gameAPI(online.path)
 if(!trainingCurrent(s))return
 applyCity(city);refresh()
}
async function trainingDone(s,result){
 if(result.city_id!==online.city.id)throw Error('训练回执与当前村庄不符')
 trainingClear(s);s.quote=null
 trainingText('训练已受理，'+result.order.quantity+' 人，批次 '+result.order.id+'。')
 try{await trainingRefresh(s)}catch{online.needsSync=true;trainingText('训练已受理，城市同步失败，请刷新进度。')}
}
function trainingAuthError(e){
 if(e.status!==401&&e.status!==403)return false
 online.expired=true;online.token='';training.confirmed=null;$('trainingDialog').close()
 trainingText('身份已失效，请重新进入原村庄核对训练。');return true
}
async function trainingCheckResult(s){
 const body=s.pending
 if(!body||!trainingCurrent(s))return
 try{
  const result=await gameAPI(online.path+'/training/result?request_id='+encodeURIComponent(body.request_id))
  if(!trainingCurrent(s)||s.pending!==body)return
  await trainingDone(s,result)
 }catch(e){
  if(!trainingCurrent(s)||trainingAuthError(e))return
  if(e.status===404){
   s.retry=true;trainingText('原训练尚未确认，可继续核对或重试原训练。')
  }else trainingText('暂时无法核对原训练，原请求已保留。')
 }
}
async function trainingSend(s){
 online.saving=true;online.version++;online.read?.abort()
 try{
  const result=await gameAPI(online.path+'/training',s.pending)
  if(trainingCurrent(s))await trainingDone(s,result)
 }catch(e){
  if(!trainingCurrent(s)||trainingAuthError(e))return
  if(e.status&&!e.retryable){
   trainingClear(s);s.quote=null
   trainingText(trainingErrors[e.code]||e.message)
   try{await trainingRefresh(s)}catch{online.needsSync=true}
  }else{
   trainingText('训练结果待核对，已保留原请求。')
   await trainingCheckResult(s)
  }
 }finally{online.saving=false;scheduleSync()}
}
async function trainingCheck(){
 const s=training
 if(!s?.pending||s.busy||online.saving||!trainingCurrent(s))return
 s.busy=true;trainingRender()
 try{await trainingCheckResult(s)}finally{s.busy=false;trainingRender()}
}
async function trainingRetry(){
 const s=training
 if(!s?.pending||!s.retry||s.busy||online.saving||!trainingCurrent(s))return
 s.busy=true;trainingRender()
 try{
  const pending=s.pending
  await trainingCheckResult(s)
  if(trainingCurrent(s)&&s.pending===pending&&s.retry)await trainingSend(s)
 }finally{s.busy=false;trainingRender()}
}
