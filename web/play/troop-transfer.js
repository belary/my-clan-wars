'use strict'

const transferDialog = document.getElementById('transferDialog')
let transferDestination

function transferConnect() {
 const button = $('transferOpen')
 const capital = online.guide.cities?.find(city => city.capital)
 const branch = () => online.guide.cities?.find(city => !city.capital)
 const isCapital = online.city.id === capital?.id
 const path = online.path
 const signal = online.cityLifetime.signal
 const key = ['mist.transfer',online.world,online.city.world_player_id,online.city.id].join(':')
 const panel = {path,signal,key}
 try { panel.pending = JSON.parse(sessionStorage.getItem(key)) } catch {}
 button.hidden = false
 button.textContent = isCapital ? '调兵到分城' : '从首都调兵'
 $('transferRecordsOpen').hidden = isCapital
 $('transferRecordsOpen').onclick = () => transferOpen(panel,null,true)
 const timer = setInterval(() => {
  if (transferDialog.open && !panel.busy) void refreshTransfers(panel)
 }, 2500)
 signal.addEventListener('abort', () => {clearInterval(timer);transferDialog.close()}, {once:true})
 button.onclick = async () => {
  if (!isCapital && capital) {
   transferDestination = online.city.id
   await switchCity(capital.id)
   if (transferDestination) transferDestination = null
   return
  }
  transferOpen(panel,branch())
 }
 if (isCapital && transferDestination && transferDestination === branch()?.id) {
  transferDestination = null
  transferOpen(panel,branch())
 }
 $('transferForm').oninput = () => clearTransferQuote(panel)
 $('transferForm').onsubmit = async event => {
  event.preventDefault()
  if (panel.busy || panel.pending) return
  const body = transferSelection()
  if (!body.troops.length) {
   $('transferMessage').textContent = '至少选一名士兵。'
   return
  }
  const input = JSON.stringify(body)
  clearTransferQuote(panel)
  try {
   const quote = await gameAPI(path+'/troop-transfers/preview',body,signal)
   if (signal.aborted || !transferDialog.open || input !== JSON.stringify(transferSelection())) return
   $('transferMessage').textContent = ''
   panel.quote = quote.version ? {...body,version:quote.version} : null
   renderTransferQuote(quote)
   $('transferConfirm').hidden = !panel.quote
  } catch (error) {
   if (!signal.aborted) $('transferMessage').textContent = transferError(error)
  }
 }
 $('transferConfirm').onclick = () => {
  if (!panel.quote || panel.pending || panel.busy) return
  panel.pending = {...panel.quote,request_id:crypto.randomUUID()}
  try {sessionStorage.setItem(key,JSON.stringify(panel.pending))} catch {}
  clearTransferQuote(panel)
  void confirmTransfer(panel)
 }
 $('transferRetry').onclick = () => void confirmTransfer(panel)
}

function transferSelection() {
 const troops = Array.from($('transferTroops').querySelectorAll('input'))
  .filter(input => input.value !== '0' && input.value !== '')
  .map(input => ({troop_code:input.dataset.code,quantity:input.value}))
 return {target_city_id:$('transferTarget').value,troops}
}

function clearTransferQuote(panel) {
 panel.quote = null
 $('transferQuote').hidden = true
 $('transferConfirm').hidden = true
}

function transferOpen(panel,branch,historyOnly = false) {
 clearTransferQuote(panel)
 $('transferForm').hidden = !branch
 $('transferRetry').hidden = !panel.pending
 $('transferMessage').textContent = panel.pending ? '有一条调兵请求等待确认。' :
  branch || historyOnly ? '' : '暂无分城。可从地图拓荒或在世界目标中选择争夺城。'
 $('transferHistory').replaceChildren()
 if (branch) {
  $('transferTarget').replaceChildren(new Option(branch.name, branch.id))
  const troops = online.city.garrison || []
  $('transferTroops').replaceChildren(...troops.map(troop => {
   const label = document.createElement('label')
   label.textContent = transferTroopName(troop.troop_code) + ' · 可用 ' + troop.quantity + ' '
   const input = document.createElement('input')
   input.type = 'number'
   input.min = '0'
   input.max = troop.quantity
   input.value = '0'
   input.dataset.code = troop.troop_code
   label.append(input)
   return label
  }))
 }
 if (!transferDialog.open) transferDialog.showModal()
 void refreshTransfers(panel)
}

async function confirmTransfer(panel) {
 if (panel.busy || !panel.pending) return
 panel.busy = true
 $('transferRetry').hidden = true
 try {
  const trip = await gameAPI(panel.path+'/troop-transfers',panel.pending,AbortSignal.timeout(10000))
  if (panel.signal.aborted) return
  panel.pending = null
  $('transferMessage').textContent = '已出发，预计 '+new Date(trip.arrival_at).toLocaleString()+' 抵达。'
  void syncCity()
  void refreshTransfers(panel)
 } catch (error) {
  if (panel.signal.aborted) return
  if (error.status && !error.retryable) panel.pending = null
  $('transferMessage').textContent = panel.pending ? '结果还未确认，可按原请求号重试。' : transferError(error)
 } finally {
  panel.busy = false
  if (!panel.signal.aborted) {
   if (!panel.pending) {try {sessionStorage.removeItem(panel.key)} catch {}}
   $('transferRetry').hidden = !panel.pending
  }
 }
}

async function refreshTransfers(panel) {
 if (panel.loading) return
 panel.loading = true
 try {
  const trips = await gameAPI(panel.path+'/troop-transfers',null,AbortSignal.any([panel.signal,AbortSignal.timeout(10000)]))
  if (panel.signal.aborted || !transferDialog.open) return
  const gameNow = Date.parse(online.city.estimated_at)+(performance.now()-online.base.start)*online.base.speed
  const items = trips.map(trip => {
   const row = document.createElement('p')
   const status = ({outbound:'前往分城',returning:'返程',stationed:'已入驻',returned:'已回首都'})[trip.status]
   const reason = ({target_occupied:'目标已易主',insufficient_crop:'接收城持续产粮不足'})[trip.reason]
   const due = trip.status==='outbound' ? trip.arrival_at : trip.status==='returning' ? trip.return_at : null
   const left = Math.ceil((Date.parse(due)-gameNow)/1000)
   row.textContent = status+(reason?'（'+reason+'）':'')+
    (due?(left>0?' · '+clockLabel(left)+' 游戏时间后抵达':' · 等待结算'):'')+
    ' · '+trip.troops.map(troop => transferTroopName(troop.troop_code)+' '+troop.quantity).join('、')
   return row
  })
  $('transferHistory').replaceChildren(...(items.length ? items : ['暂无调兵记录。']))
 } catch (error) {
  if (!panel.signal.aborted) $('transferHistory').textContent = '暂时无法读取调兵记录。'
 } finally {
  panel.loading = false
 }
}

function transferTroopName(code) {
 return ({obs_shield:'岩盾卫',obs_light_cav:'岩地轻骑',for_spear:'枝矛手',for_light_cav:'林径轻骑'})[code] || code
}

function transferError(error) {
 return ({insufficient_crop:'分城持续产粮不足。请减少兵力或升级粮田。',troop_transfer_busy:'已有调兵队在途。',forbidden:'只能从首都调兵到本人的分城。'})[error.code] || error.message
}

function renderTransferQuote(quote) {
 const crop = value => Number(value)/1e6
 const arriving = Date.parse(quote.arrival_at)
 const compare = (at,label) => {
  const delta = (Date.parse(at) - arriving)/1000
  return delta > 0 ? '比'+label+'提前 '+delta+' 秒。' :
   delta < 0 ? '比'+label+'晚 '+(-delta)+' 秒。' : delta === 0 ? '预计与'+label+'同秒。' : ''
 }
 const comparison = compare(quote.incoming_at,'最早来袭') +
  (quote.siege_at!==quote.incoming_at?compare(quote.siege_at,'最早攻城'):'')
 const line = $('transferQuote')
 line.textContent = quote.source.name+' ('+quote.source.x+', '+quote.source.y+') → '+quote.target.name+
  ' ('+quote.target.x+', '+quote.target.y+')，单程 '+quote.seconds+' 游戏秒，预计抵达 '+new Date(arriving).toLocaleString()+
  '。'+quote.troops.map(troop => transferTroopName(troop.troop_code)+' 派 '+troop.quantity+'、留 '+troop.remaining).join('，')+
  '。队伍每小时耗粮 '+crop(quote.upkeep)+'，首都净产 '+crop(quote.source_net)+' → '+crop(BigInt(quote.source_net)+BigInt(quote.upkeep))+
  '，分城净产 '+crop(quote.target_net)+' → '+crop(BigInt(quote.target_net)-BigInt(quote.upkeep))+'，分城当前可新增耗粮 '+crop(quote.available_crop)+'。'+
  (Number(quote.shortfall)>0?'每小时粮力差 '+crop(quote.shortfall)+'，请减少兵力或升级粮田。':'')+
  comparison+' 同秒抵达不保证先于攻城结算，建议提前抵达。入驻后长期驻守，首版只能向分城调兵。途中易主或粮力不足将整队返回。'
 line.hidden = false
}
