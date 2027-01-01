'use strict'

const transferDialog = $('transferDialog')
let transferDestination

function transferConnect() {
 const button = $('transferOpen')
 const cities = online.guide.cities || []
 const capital = cities.find(city => city.capital)
 const branch = cities.find(city => !city.capital)
 const isCapital = online.city.id === capital?.id
 const path = online.path
 const signal = online.cityLifetime.signal
 button.hidden = false
 button.textContent = isCapital ? '调兵到分城' : '从首都调兵'
 signal.addEventListener('abort', () => transferDialog.close(), {once:true})
 button.onclick = async () => {
  if (!isCapital && capital) {
   transferDestination = online.city.id
   await switchCity(capital.id)
   if (transferDestination) transferDestination = null
   return
  }
  transferOpen(branch)
 }
 if (isCapital && transferDestination === branch?.id) {
  transferDestination = null
  transferOpen(branch)
 }
 $('transferForm').oninput = () => { $('transferQuote').hidden = true }
 $('transferForm').onsubmit = async event => {
  event.preventDefault()
  const body = transferSelection()
  if (!body.troops.length) {
   $('transferMessage').textContent = '至少选一名士兵。'
   return
  }
  const input = JSON.stringify(body)
  $('transferQuote').hidden = true
  try {
   const quote = await gameAPI(path+'/troop-transfers/preview',body,signal)
   if (signal.aborted || !transferDialog.open || input !== JSON.stringify(transferSelection())) return
   $('transferMessage').textContent = ''
   renderTransferQuote(quote)
  } catch (error) {
   if (!signal.aborted) $('transferMessage').textContent = transferError(error)
  }
 }
}

function transferSelection() {
 const troops = Array.from($('transferTroops').querySelectorAll('input'))
  .filter(input => input.value !== '0' && input.value !== '')
  .map(input => ({troop_code:input.dataset.code,quantity:input.value}))
 return {target_city_id:$('transferTarget').value,troops}
}

function transferOpen(branch) {
 $('transferQuote').hidden = true
 $('transferForm').hidden = !branch
 $('transferMessage').textContent = branch ? '' : '暂无分城。可从地图拓荒或在世界目标中选择争夺城。'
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
}

function transferTroopName(code) {
 return ({obs_shield:'岩盾卫',obs_light_cav:'岩地轻骑',for_spear:'枝矛手',for_light_cav:'林径轻骑'})[code] || code
}

function transferError(error) {
 return ({insufficient_crop:'分城持续产粮不足。请减少兵力或升级粮田。',forbidden:'只能从首都调兵到本人的分城。'})[error.code] || error.message
}

function renderTransferQuote(quote) {
 const crop = value => Number(value)/1e6
 const arriving = Date.parse(quote.arrival_at)
 const delta = (Date.parse(quote.incoming_at) - arriving)/1000
 const comparison = delta > 0 ? '比最早来袭提前 '+delta+' 秒。' :
  delta < 0 ? '比最早来袭晚 '+(-delta)+' 秒。' : delta === 0 ? '预计与最早来袭同秒。' : ''
 const line = $('transferQuote')
 line.textContent = quote.source.name+' ('+quote.source.x+', '+quote.source.y+') → '+quote.target.name+
  ' ('+quote.target.x+', '+quote.target.y+')，单程 '+quote.seconds+' 游戏秒，预计抵达 '+new Date(arriving).toLocaleString()+
  '。'+quote.troops.map(troop => transferTroopName(troop.troop_code)+' 派 '+troop.quantity+'、留 '+troop.remaining).join('，')+
  '。队伍每小时耗粮 '+crop(quote.upkeep)+'，首都净产 '+crop(quote.source_net)+' → '+crop(BigInt(quote.source_net)+BigInt(quote.upkeep))+
  '，分城净产 '+crop(quote.target_net)+' → '+crop(BigInt(quote.target_net)-BigInt(quote.upkeep))+'，分城当前可新增耗粮 '+crop(quote.available_crop)+'。'+
  comparison+' 同秒抵达不保证先于攻城结算，建议提前抵达。'
 line.hidden = false
}
