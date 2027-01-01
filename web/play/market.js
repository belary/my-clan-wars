'use strict'

let marketPanel
const marketDialog = document.getElementById('marketDialog')
const marketResources = [[1,'木材','wood'],[6,'黏土','clay'],[3,'铁矿','iron'],[4,'粮食','crop']]
const marketErrors = {
  market_required: '这座城市需要先建市场。',
  market_merchants: '可用商人不足。可减少货量、取消挂牌或等商人归队。',
  market_protected: '跨玩家运输和交易需要双方脱离新手保护。',
  market_offer_closed: '报价已成交或取消。请刷新挂牌列表。',
  forbidden: '只可向本人的其他城市或同联盟城市直接发货。',
  world_unavailable: '当前无法成交，请刷新报价后重试。'
}
const marketMessage = text => { $('marketMessage').textContent = text }
const marketError = error => marketErrors[error.code] || error.message
const marketTime = value => new Date(value).toLocaleString()
const marketName = type => marketResources.find(([id]) => id === type)?.[1] || ''
const marketGoods = goods => marketResources.map(([,name,key]) => name+' '+(
  Number(goods?.[key] || 0)/1e6
)).join(' · ')

function marketCurrent(panel) {
  return panel === marketPanel && panel.path === online.path && !online.expired
}

function marketConnect() {
  const panel = marketPanel = {
    path: online.path,
    key: ['mist.market',online.world,online.city.world_player_id,online.city.id].join(':'),
    tab: 'ship', before: ''
  }
  marketDialog.close()
  $('marketOpen').hidden = false
  try { panel.pending = JSON.parse(sessionStorage.getItem(panel.key)) } catch {}
  for (const id of ['marketGive','marketWant','marketFilter']) {
    $(id).replaceChildren(...marketResources.map(([type,name]) => new Option(name,type)))
  }
  $('marketFilter').prepend(new Option('全部',''))
  $('marketFilter').value = ''
  $('marketWant').value = '3'
  $('marketOpen').onclick = () => openMarket(panel)
  $('marketMap').onclick = () => openMarket(panel,focusCell)
  const selection = () => {
    $('marketMap').hidden = !focusCell || !online.guide.cells.some(cell =>
      cell.x === focusCell.x && cell.y === focusCell.y && cell.village)
  }
  const observer = new MutationObserver(selection)
  observer.observe($('landPosition'), {childList:true})
  selection()
  for (const button of marketDialog.querySelectorAll('[data-market-tab]')) {
    button.onclick = () => marketTab(panel,button.dataset.marketTab)
  }
  $('marketDestination').onchange = () => {
    $('marketCoordinates').hidden = $('marketDestination').value !== ''
    marketClearQuote(panel)
  }
  $('marketShipForm').oninput = () => marketClearQuote(panel)
  $('marketOfferForm').oninput = () => marketReserve(panel)
  $('marketShipForm').onsubmit = event => { event.preventDefault(); void marketPreviewShipment(panel) }
  $('marketOfferForm').onsubmit = event => {
    event.preventDefault()
    if (!panel.status?.level) return
    const body = {
      give_type: Number($('marketGive').value), give_amount: $('marketGiveAmount').valueAsNumber,
      want_type: Number($('marketWant').value), want_amount: $('marketWantAmount').valueAsNumber
    }
    if (body.give_type === body.want_type) { marketMessage('请选择两种不同的资源。'); return }
    void marketWrite(panel,'/offers',body)
  }
  $('marketConfirm').onclick = () => {
    if (panel.quote) void marketWrite(panel,panel.quote.path,panel.quote.body)
  }
  $('marketRetry').onclick = () => void marketWrite(panel)
  $('marketRefresh').onclick = () => { panel.before=''; void marketRefresh(panel) }
  $('marketFilter').onchange = $('marketRefresh').onclick
  $('marketMore').onclick = () => { panel.before=panel.next; void marketRefresh(panel) }
  const timer = setInterval(() => {
    if (marketDialog.open && panel.tab !== 'trade' && !panel.busy) void marketRefresh(panel)
  }, 2500)
  online.cityLifetime.signal.addEventListener('abort', () => {
    clearInterval(timer)
    observer.disconnect()
    marketDialog.close()
    $('marketMap').hidden = true
  }, {once:true})
}

function openMarket(panel,cell) {
  if (!marketCurrent(panel)) return
  const options = (online.guide.cities||[]).filter(city => city.id !== online.city.id)
  $('marketDestination').replaceChildren(new Option('按坐标选择城市',''),...options.map(c => new Option(c.name,c.id)))
  if (cell) {
    $('marketX').value = cell.x
    $('marketY').value = cell.y
  } else if (options.length) $('marketDestination').value = options[0].id
  $('marketDestination').onchange()
  if (!marketDialog.open) marketDialog.showModal()
  marketMessage(panel.pending ? '上次提交的结果待确认。' : '')
  marketTab(panel,cell ? 'ship' : panel.tab)
}

function marketTab(panel,tab) {
  if (panel.busy) return
  panel.tab = tab
  panel.before = ''
  marketClearQuote(panel)
  for (const [id,name] of [['marketShip','ship'],['marketTrade','trade'],['marketRecords','records']]) {
    $(id).hidden = name !== tab
  }
  for (const button of marketDialog.querySelectorAll('[data-market-tab]')) {
    button.setAttribute('aria-pressed',String(button.dataset.marketTab===tab))
  }
  void marketRefresh(panel)
}

function marketClearQuote(panel) {
  panel.quote = null
  $('marketConfirmation').hidden = true
}

function marketReserve(panel) {
  const amount = $('marketGiveAmount').valueAsNumber
  const count = panel.status?.capacity
  $('marketReserve').textContent = panel.status?.level && amount > 0 && count
    ? '预占 '+Math.ceil(amount/count)+' 名商人。资源成交时扣除。' : ''
}

function marketStatusView(panel,status) {
  panel.status = {...status,capacity:status.merchant_capacity}
  $('marketStatus').textContent = status.level
    ? '市场 '+status.level+' 级 · 空闲 '+status.available+' · 挂牌 '+status.reserved+' · 去程 '+status.outbound+' · 空返 '+status.returning+
      ' · 每人 '+status.merchant_capacity+' 单位，'+status.tiles_per_hour+' 格/游戏小时'
    : '建成市场后可以发货和报价。这座城市现在可以收货。'
  $('marketRetry').hidden = !panel.pending
  $('marketPreview').disabled = !status.level || !!panel.pending
  $('marketPublish').disabled = !status.level || !!panel.pending
  marketReserve(panel)
}

function marketLine(text) {
  const row = document.createElement('article')
  row.textContent = text
  return row
}

function marketOfferRows(panel,rows,mine) {
  return rows.map(offer => {
    const terms = offer.give_amount+' '+marketName(offer.give_type)+' 换 '+offer.want_amount+' '+marketName(offer.want_type)
    const place = offer.seller_city_name+' ('+offer.x+'，'+offer.y+')'
    const row = marketLine((mine?'':place+' · ')+terms+' · '+(offer.give_amount/offer.want_amount).toFixed(2)+'∶1'+
      (mine?' · 预占 '+offer.reserved_merchants+' 人'+(offer.short_on_goods?' · 货物不足':''):''))
    const button = document.createElement('button')
    button.type = 'button'
    button.dataset.offerId = offer.id
    button.textContent = mine ? '取消报价' : '预览换货'
    button.disabled = !!panel.pending || (!mine && !panel.status.level)
    button.onclick = () => mine ? marketWrite(panel,'/offers/'+offer.id+'/cancel',{}) : marketPreviewTrade(panel,offer.id)
    row.append(' ',button)
    return row
  })
}

async function marketRefresh(panel) {
  if (!marketCurrent(panel)) return
  const tab = panel.tab
  const serial = panel.refreshSerial = (panel.refreshSerial||0)+1
  const current = () => marketCurrent(panel)&&serial===panel.refreshSerial
  const api = suffix => gameAPI(panel.path+'/market'+suffix)
  try {
    const status = await api('')
    if (!current()) return
    marketStatusView(panel,status)
    if (tab === 'records') {
      const rows = await api('/caravans')
      if (!current()) return
      $('marketRecords').replaceChildren(...(rows.length ? rows.map(trip => marketLine(
        '商队 '+trip.id+' · 城 '+trip.source_city_id+' → 城 '+trip.target_city_id+' · '+['去程','空返','已归队'][trip.status]+
        ' · '+trip.merchants+' 人 · '+marketGoods(trip.cargo)+' · 抵达 '+marketTime(trip.arrival_at)+' · 返回 '+marketTime(trip.return_at)+
        (trip.received?' · 实收 '+marketGoods(trip.received)+' · 溢出 '+marketGoods(trip.overflow):'')+
        (trip.changed_owner?' · 抵达时已易主':'')
      )) : [marketLine('暂无运输记录')]))
    } else if (tab === 'trade') {
      const query = new URLSearchParams()
      if (panel.before) query.set('before',panel.before)
      if ($('marketFilter').value) query.set('want_type',$('marketFilter').value)
      const [own,open] = await Promise.all([api('/offers?mine=1'),api('/offers?'+query)])
      if (!current()) return
      $('marketOwnOffers').replaceChildren(...(own.length?marketOfferRows(panel,own,true):[marketLine('暂无自己的报价')]))
      $('marketOffers').replaceChildren(...(open.length?marketOfferRows(panel,open,false):[marketLine('暂无可浏览报价')]))
      panel.next = open.at(-1)?.id
      $('marketMore').hidden = open.length < 20
    }
  } catch (error) {
    if (current()) marketMessage(marketError(error))
  }
}

function marketTimeSummary(quote) {
  return quote.distance.toFixed(2)+' 格 · '+quote.merchants+' 人 / 可用 '+quote.available+
    ' 人 · 本队容量 '+quote.capacity+' · 抵达 '+marketTime(quote.arrival_at)+' · 返回 '+marketTime(quote.return_at)
}

async function marketPreviewShipment(panel) {
  if (!marketCurrent(panel)||panel.busy||panel.pending) return
  marketClearQuote(panel)
  try {
    let target = $('marketDestination').value
    let name = $('marketDestination').selectedOptions[0]?.text
    if (!target) {
      const x = $('marketX').valueAsNumber, y = $('marketY').valueAsNumber
      if (!Number.isInteger(x)||!Number.isInteger(y)) { marketMessage('请输入收货城市的两个坐标。'); return }
      const city = await gameAPI(panel.path+'/market/target?x='+x+'&y='+y)
      target = city.id
      name = city.name
    }
    const body = { target_city_id:target, wood:$('marketWood').valueAsNumber, clay:$('marketClay').valueAsNumber,
      iron:$('marketIron').valueAsNumber, crop:$('marketCrop').valueAsNumber }
    const quote = await gameAPI(panel.path+'/market/preview',body)
    if (!marketCurrent(panel)||panel.tab!=='ship') return
    panel.quote = {path:'/shipments',body:{...body,version:quote.version}}
    $('marketTerms').textContent = '送往 '+name+' · '+marketTimeSummary(quote)+'。途中易主则交付给新城主，仓满部分溢出。'+(quote.expected_received
      ? '按当前产率预计实收 '+marketGoods(quote.expected_received)+'，预计溢出 '+marketGoods(quote.expected_overflow)+'。' : '')
    $('marketConfirm').textContent = '确认发货'
    $('marketConfirmation').hidden = false
    marketMessage('')
  } catch (error) { if (marketCurrent(panel)) marketMessage(marketError(error)) }
}

async function marketPreviewTrade(panel,id) {
  if (!marketCurrent(panel)||panel.busy||panel.pending) return
  marketClearQuote(panel)
  try {
    const quote = await gameAPI(panel.path+'/market/offers/'+id+'/preview',{})
    if (!marketCurrent(panel)||panel.tab!=='trade') return
    panel.quote = {path:'/offers/'+id+'/accept',body:{version:quote.version}}
    $('marketTerms').textContent = '我方发货 · '+marketTimeSummary(quote.buyer)+'。卖方发货 · '+marketTimeSummary(quote.seller)+'。途中易主按抵达归属交付，仓满部分溢出。'
    $('marketConfirm').textContent = '确认换货'
    $('marketConfirmation').hidden = false
    marketMessage('')
  } catch (error) { if (marketCurrent(panel)) marketMessage(marketError(error)) }
}

async function marketWrite(panel,path,body) {
  if (!marketCurrent(panel)||panel.busy||(panel.pending&&path)) return
  const recovered = !!panel.pending
  if (!recovered) {
    panel.pending = {path,body:{...body,request_id:crypto.randomUUID()}}
    sessionStorage.setItem(panel.key,JSON.stringify(panel.pending))
  }
  panel.busy = true
  const pending = panel.pending
  marketClearQuote(panel)
  try {
    let receipt
    if (recovered) {
      try { receipt = await gameAPI(panel.path+'/market/result?request_id='+encodeURIComponent(pending.body.request_id)) }
      catch (error) { if (error.code!=='world_unavailable'&&error.status!==409&&error.status!==404) throw error }
    }
    if (!receipt) receipt = await gameAPI(panel.path+'/market'+pending.path,pending.body)
    panel.pending = null
    sessionStorage.removeItem(panel.key)
    if (marketCurrent(panel)) {
      marketMessage(receipt.caravans?.length?'已出发 · 商队 '+receipt.caravans.map(trip=>trip.id).join('、'):
        pending.path.endsWith('/cancel')?'报价已取消':'报价已发布')
    }
  } catch (error) {
    if (error.status&&!error.retryable) {
      panel.pending = null
      sessionStorage.removeItem(panel.key)
    }
    if (marketCurrent(panel)) marketMessage(panel.pending?'结果待确认，请查询或重试原请求。':marketError(error))
  } finally {
    panel.busy = false
    if (marketCurrent(panel)) await marketRefresh(panel)
  }
}
