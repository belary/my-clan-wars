'use strict'
const assert = require('node:assert/strict')
const fs = require('node:fs')
const {chromium} = require('playwright')

async function main(){
  const {urls, world, city, token, otherWorld, otherCity, otherToken} = JSON.parse(fs.readFileSync(0,'utf8'))
  const browser = await chromium.launch({channel:'chrome',headless:true})
  const context = await browser.newContext({timezoneId:'America/Los_Angeles'})
  const page = await context.newPage()
  page.setDefaultTimeout(8000)
  await page.clock.install()
  const origin = urls[3]
  const brief = '**/brief*', book = '**/encyclopedia'
  const arrivals = [], failures = []
  let supplements = 0
  page.on('request',req=>{
    const path = new URL(req.url()).pathname
    if(path.endsWith('/brief'))arrivals.push(Date.now())
    if(path.endsWith('/encyclopedia'))supplements++
  })
  page.on('pageerror',error=>failures.push(error.message))
  const login = async(w,c,t)=>{
    await page.goto(origin+'/play/?world='+w+'&city='+c)
    await page.locator('#token').fill(t)
    await page.locator('#enter').click()
    await page.locator('#connect').waitFor({state:'hidden'})
    await page.getByRole('button',{name:'游戏百科',exact:true}).waitFor()
  }
  const notices = page.getByRole('dialog',{name:'世界动态'})
  const encyclopedia = page.getByRole('dialog',{name:'游戏百科'})
  const openNotices = async()=>page.getByRole('button',{name:'世界动态',exact:true}).click()
  const troop = async()=>{
    await page.getByRole('button',{name:'游戏百科',exact:true}).click()
    await encyclopedia.getByLabel('筛选').selectOption('兵种')
    await encyclopedia.getByRole('button',{name:'岩盾卫',exact:true}).click()
  }
  try{
    const first = page.waitForResponse(r=>r.url().endsWith('/brief')&&r.status()===200)
    await login(world,city,token)
    assert.ok((await (await first).json()).data.notices.items.some(item=>item.lord_name==='已入场领主'))
    // Measure the actual page timer before introducing a controllable clock.
    for(let i=0;i<2;i++){
      const poll = await page.waitForResponse(r=>r.url().includes('/brief?after=')&&r.status()===200,{timeout:36000})
      assert.equal((await poll.json()).data.notices.items.length,0)
    }
    assert.equal(arrivals.length,3)
    const spacing = [arrivals[1]-arrivals[0],arrivals[2]-arrivals[1]]
    assert.ok(spacing.every(ms=>ms>=29900&&ms<33000),JSON.stringify(spacing))
    assert.equal(supplements,0)
    console.log('foreground poll spacing ms',spacing)

    await page.clock.install()
    // Exercise actual network loss and explicit visibility transitions in Chromium.
    await page.evaluate(()=>Object.defineProperty(document,'hidden',{configurable:true,get:()=>true}))
    await page.evaluate(()=>document.dispatchEvent(new Event('visibilitychange')))
    await page.clock.fastForward(61000)
    assert.equal(arrivals.length,3)
    await context.setOffline(true)
    await page.waitForFunction(()=>!navigator.onLine)
    await page.evaluate(()=>{
      delete document.hidden
      document.dispatchEvent(new Event('visibilitychange'))
    })
    await page.clock.fastForward(61000)
    assert.equal(arrivals.length,3)

    // Fail the first foreground recovery; history and the book stay available.
    await page.route(brief,route=>route.fulfill({status:503,json:{msg:'temporary unavailable',retryable:true}}),{times:1})
    const noticeError = page.waitForResponse(r=>r.url().includes('/brief?after=')&&r.status()===503)
    await context.setOffline(false)
    await (await noticeError).finished()
    await openNotices()
    await notices.getByText('已入场领主',{exact:false}).waitFor()
    await page.keyboard.press('Escape')
    await troop()
    await encyclopedia.getByText('攻击 ',{exact:false}).waitFor()
    await page.keyboard.press('Escape')
    assert.equal(supplements,1)
    const noticeRecovered = page.waitForResponse(r=>r.url().includes('/brief?after=')&&r.status()===200)
    await page.clock.fastForward(31000)
    await noticeRecovered
    assert.equal(arrivals.length,5)

    // A different world and identity must start with a fresh history and book.
    const otherBrief = page.waitForResponse(r=>r.url().includes('/worlds/'+otherWorld+'/brief')&&r.status()===200)
    await login(otherWorld,otherCity,otherToken)
    assert.deepEqual((await (await otherBrief).json()).data.notices.items,[])
    await openNotices()
    await notices.getByText('暂无入场记录').waitFor()
    await page.keyboard.press('Escape')
    await page.route(book,route=>route.fulfill({status:503,json:{msg:'temporary unavailable',retryable:true}}),{times:1})
    await troop()
    await encyclopedia.getByText('补充资料暂不可用',{exact:false}).waitFor()
    await encyclopedia.getByText('单兵木 / 泥 / 铁 / 粮',{exact:false}).waitFor()
    await encyclopedia.getByRole('button',{name:'重试',exact:true}).click()
    await encyclopedia.getByText('攻击 ',{exact:false}).waitFor()
    await page.keyboard.press('Escape')
    assert.equal(supplements,3)
    const beforePageHide = arrivals.length
    await page.evaluate(()=>window.dispatchEvent(new PageTransitionEvent('pagehide')))
    await page.locator('#noticeTools').waitFor({state:'hidden'})
    await page.locator('#encyclopediaTools').waitFor({state:'hidden'})
    await page.clock.fastForward(61000)
    assert.equal(arrivals.length,beforePageHide)
    await page.locator('#worldTab').click()
    await page.waitForURL(url=>url.hash==='#world')
    await page.locator('#fieldsTab').click()
    await page.locator('#liveStatus').waitFor()
    assert.deepEqual(failures,[])
    console.log('background/offline, independent 503s, fresh identity/world, disposal and map/town passed')
  }finally{
    await browser.close()
  }
}
main().catch(error=>{console.error(error);process.exitCode=1})
