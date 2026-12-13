'use strict'
// Invoked by TestBrowserRecovery only, against two local disposable players.
const assert = require('node:assert/strict')
const {chromium} = require('playwright')
const [base,world,a,b] = process.argv.slice(2)
assert.match(base, /^http:\/\/127\.0\.0\.1:\d+$/)

async function main(){
  const browser=await chromium.launch({channel:'chrome',headless:true})
  try{
    const p=await browser.newPage()
    p.setDefaultTimeout(9000)
    const errors=[],requests=[]
    const tokenA='test-browser-member-a-only',tokenB='test-browser-member-b-only'
    const url=city=>base+'/play/?world='+world+'&city='+city
    const enter=async token=>{
      await p.fill('#token',token)
      await p.click('#enter')
      await p.locator('#connect').waitFor({state:'hidden'})
    }
    const build=async()=>{
      await p.locator('.spot').nth(1).click()
      await p.click('#build')
    }
    const pending=async()=>p.evaluate(()=>Object.keys(sessionStorage).filter(k=>k.startsWith('mist.build.v1:')).map(k=>JSON.parse(sessionStorage.getItem(k))))
    const confirmed=async()=>p.waitForFunction(()=>document.querySelector('#build').textContent==='施工中')
    p.on('pageerror',err=>errors.push(err.message))
    let firstOrder
    await p.route('**/buildings',async route=>{
      const req=route.request()
      const body=req.postDataJSON()
      const city=req.url().split('/').at(-2)
      requests.push({city,body})
      if(city===a && requests.length===1){
        const response=await route.fetch()
        firstOrder=(await response.json()).data
        return route.abort('failed') // MySQL committed, but the caller saw a network error.
      }
      if(city===b&&requests.filter(x=>x.city===b).length<=4){
        return route.fulfill({status:503,json:{code:503,error_code:'queue_blocked',retryable:true}})
      }
      return route.continue()
    })
    await p.goto(url(a))
    await enter(tokenA)
    await build()
    await p.waitForFunction(()=>document.querySelector('#noticeText').textContent.includes('正在重试'))
    assert.ok(firstOrder.id)
    assert.deepEqual(await pending(),[requests[0].body])
    await p.reload()
    await p.locator('#connect').waitFor()
    const stored=await p.evaluate(()=>JSON.stringify([sessionStorage,localStorage]))
    assert.ok(!stored.includes(tokenA)&&!stored.includes(tokenB))
    assert.equal(requests.length,1)
    await p.goto(url(b))
    await enter(tokenB)
    assert.equal(requests.length,1)
    await build()
    await p.locator('#retryBuild').waitFor()
    assert.equal(requests.length,5)
    assert.equal((await pending()).length,2)
    await p.click('#retryBuild')
    await confirmed()
    assert.equal(requests.length,6)
    for(const item of requests.slice(1))assert.deepEqual(item,requests[1])
    assert.deepEqual(await pending(),[requests[0].body])
    await p.goto(url(a))
    const replay=p.waitForResponse(res=>res.url().endsWith('/buildings'))
    await enter(tokenA)
    assert.deepEqual((await (await replay).json()).data,firstOrder)
    await confirmed()
    assert.equal(requests.length,7)
    assert.deepEqual(requests.at(-1),requests[0])
    assert.deepEqual(await pending(),[])
    assert.deepEqual(errors,[])
    console.log('lost response, reload, identity isolation, retry limit, explicit retry, original order verified')
  }finally{await browser.close()}
}
main().catch(error=>{console.error(error);process.exitCode=1})
