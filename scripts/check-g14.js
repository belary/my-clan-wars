'use strict'

const assert = require('node:assert/strict')
const {chromium} = require('playwright')
const [base,world,raw,branch] = process.argv.slice(2)
assert.match(base,/^http:\/\/127\.0\.0\.1:\d+$/)
const [a,b,c,d] = JSON.parse(raw)
const players = [a,b,c,d]
const path = player => '/api/v1/worlds/'+world+'/cities/'+player.city
const headers = player => ({Authorization:'Bearer '+player.token})
const sec = time => Date.parse(time)/1000

async function run() {
  const browser = await chromium.launch({channel:'chrome',headless:true})
  const errors = []
  try {
    const data = async response => {
      assert.ok(response.ok(),await response.text())
      return (await response.json()).data
    }
    const read = (player,suffix) => player.context.request.get(base+path(player)+suffix,{headers:headers(player)}).then(data)
    const advance = async at => {
      const r = await a.context.request.post(base+'/__g14_clock?at='+at,{headers:headers(a)})
      assert.equal(r.status(),204,await r.text())
    }
    async function login(player) {
      await player.page.goto(base+'/play/?world='+world+'&city='+player.city)
      await player.page.fill('#token',player.token)
      await player.page.click('#enter')
      try { await player.page.locator('#connect').waitFor({state:'hidden'}) }
      catch(error) { throw new Error('登录 '+player.city+' '+await player.page.locator('#loginHint').textContent()+' '+errors.join(' / '),{cause:error}) }
    }
    const button = (player,id) => player.page.click('#'+id)
    const tab = (player,name) => player.page.locator('[data-market-tab="'+name+'"]').click()
    const open = player => button(player,'marketOpen')
    const close = player => player.page.locator('#marketDialog form[method="dialog"] button').click()
    const expect = (player,id,value) => player.page.waitForFunction(
      ([id,value])=>document.getElementById(id)?.textContent.includes(value),[id,value])
    const write = async (player,suffix,action) => {
      const pending = player.page.waitForResponse(r=>r.request().method()==='POST'&&new URL(r.url()).pathname===path(player)+suffix)
      await action()
      return data(await pending)
    }
    for (const player of players) {
      player.context = await browser.newContext({viewport:{width:1350,height:950}})
      player.page = await player.context.newPage()
      player.page.setDefaultTimeout(8500)
      player.page.on('pageerror',error=>errors.push(error.message))
      player.page.on('response',async response=>{
        if(response.status()>=500) console.error(response.status(),new URL(response.url()).pathname,await response.text())
      })
    }
    await Promise.all(players.map(login))
    await open(a)
    await expect(a,'marketStatus','空闲 2')
    await a.page.selectOption('#marketDestination',branch)
    for (const [kind,amount] of [['Wood',200],['Clay',120],['Iron',80],['Crop',160]]) {
      await a.page.fill('#market'+kind,String(amount))
    }
    await button(a,'marketPreview')
    await expect(a,'marketTerms','本队容量 600')
    const own = (await write(a,'/market/shipments',()=>button(a,'marketConfirm'))).caravans[0]
    await expect(a,'marketStatus','去程 2')
    await advance(sec(own.arrival_at))
    await close(a)
    await a.page.selectOption('#citySwitch',branch)
    await a.page.waitForURL(url=>url.searchParams.get('city')===branch)
    await open(a)
    await tab(a,'records')
    await expect(a,'marketStatus','可以收货')
    await expect(a,'marketRecords','实收 木材 200 · 黏土 120 · 铁矿 80 · 粮食 160')
    await close(a)
    await a.page.selectOption('#citySwitch',a.city)
    await a.page.waitForURL(url=>url.searchParams.get('city')===a.city)
    await advance(sec(own.return_at))
    await open(a)
    await expect(a,'marketStatus','空闲 2')
    const ally = (await read(b,'/guide')).home
    await a.page.selectOption('#marketDestination','')
    await a.page.fill('#marketX',String(ally.x))
    await a.page.fill('#marketY',String(ally.y))
    await a.page.fill('#marketCrop','100')
    for (const kind of ['Wood','Clay','Iron']) await a.page.fill('#market'+kind,'0')
    await button(a,'marketPreview')
    await expect(a,'marketTerms','market-2')
    const supply = (await write(a,'/market/shipments',()=>button(a,'marketConfirm'))).caravans[0]
    await advance(sec(supply.return_at))
    await open(b)
    await tab(b,'records')
    await expect(b,'marketRecords','实收 木材 0 · 黏土 0 · 铁矿 0 · 粮食 100')
    await close(b)

    await tab(a,'trade')
    const posted = await write(a,'/market/offers',()=>button(a,'marketPublish'))
    await expect(a,'marketStatus','挂牌 1')
    for (const player of [c,d]){
      await open(player)
      await tab(player,'trade')
      await player.page.locator('#marketOffers [data-offer-id="'+posted.offer_id+'"]').click()
      await expect(player,'marketTerms','卖方发货')
    }
    const trade = await write(c,'/market/offers/'+posted.offer_id+'/accept',()=>button(c,'marketConfirm'))
    assert.equal(trade.caravans.length,2)
    assert.ok(sec(trade.caravans[1].arrival_at)<sec(trade.caravans[0].arrival_at))
    await button(d,'marketConfirm')
    await expect(d,'marketMessage','报价已成交或取消')
    await advance(Math.max(...trade.caravans.map(trip=>sec(trip.return_at))))
    await login(c)
    await open(c)
    await tab(c,'records')
    const inbound = (await read(c,'/market/caravans')).find(trip=>trip.id===trade.caravans[0].id)
    assert.ok(inbound.received)
    assert.equal(Number(inbound.received.wood)+Number(inbound.overflow.wood),200000000)
    await expect(c,'marketRecords','实收 木材 '+Number(inbound.received.wood)/1000000)
    await expect(c,'marketRecords','溢出 木材 '+Number(inbound.overflow.wood)/1000000)
    await expect(c,'marketStatus','空闲 2')

    // A shipment can depart just before the cutoff and still deliver after it.
    const guide = await read(a,'/guide')
    await advance(sec(guide.season.ends_at)-1)
    await login(a)
    await open(a)
    await a.page.selectOption('#marketDestination',branch)
    await a.page.fill('#marketWood','20')
    await button(a,'marketPreview')
    await expect(a,'marketTerms','本队容量 300')
    const across = (await write(a,'/market/shipments',()=>button(a,'marketConfirm'))).caravans[0]
    assert.ok(sec(across.arrival_at)>sec(guide.season.ends_at))
    await advance(sec(guide.season.ends_at))
    const final = (await read(a,'/guide')).season.result
    assert.ok(final)
    await advance(sec(across.return_at))
    // A newly queued return can be picked up by the worker on its next scan.
    await advance(sec(across.return_at))
    const list = await read(a,'/market/caravans')
    assert.equal(list.find(trip=>trip.id===across.id).status,2)
    assert.deepEqual((await read(a,'/guide')).season.result,final)
    assert.deepEqual(errors,[])
    console.log('四个 Chrome 会话验证混装调拨、盟友补给、跨阵营换货、抢单、重登和跨封榜送货归队。')
  } finally { await browser.close() }
}
run().catch(error=>{console.error(error);process.exitCode=1})
