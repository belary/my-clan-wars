'use strict'
const {chromium}=require('playwright')
const fs=require('node:fs')
const assert=require('node:assert/strict')
const path=require('node:path')
const initial=JSON.parse(fs.readFileSync(0,'utf8'))
const urls=process.argv.slice(2)
for(const url of urls) assert.match(url,/^http:\/\/127\.0\.0\.1:\d+\/api\/v1\/worlds\/\d+\/brief$/)
async function run(){
  const browser=await chromium.launch({channel:'chrome',headless:true})
  try{
    for(const timezoneId of ['Asia/Shanghai','America/Los_Angeles']){
      const p=await browser.newPage({timezoneId,viewport:{width:timezoneId==='Asia/Shanghai'?1280:360,height:760}})
      p.setDefaultTimeout(5000)
      let requests=0
      await p.route('**/*',async route=>{
        const req=route.request()
        assert.equal(req.method(),'GET')
        const u=new URL(req.url())
        assert.equal(u.origin,'http://127.0.0.1')
        if(u.pathname==='/')return route.fulfill({contentType:'text/html',body:'<header></header><input value="12"><main></main>'})
        if(u.pathname==='/notices.mjs')return route.fulfill({contentType:'text/javascript',path:path.join(__dirname,'../web/play/world-features/notices.mjs')})
        assert.equal(u.pathname,'/brief')
        if(!u.search)return route.fulfill({json:{data:{notices:initial}}})
        const res=await fetch(urls[requests++%2]+u.search,{headers:{Authorization:'Bearer first'}})
        assert.equal(res.status,200)
        return route.fulfill({json:await res.json()})
      })
      await p.clock.install()
      await p.goto('http://127.0.0.1/')
      await p.evaluate(async()=>{
        const {mountNotices}=await import('/notices.mjs')
        window.pending='original-request'
        window.choice='obs_shield'
        window.screenName='城镇'
        window.unmount=mountNotices(document.querySelector('header'),{
          blocked:()=>!!window.pending,
          openMap:()=>{window.screenName='地图'},
          read:async(cursor,signal)=>{
            const r=await fetch('/brief'+(cursor?'?after='+cursor:''),{signal,cache:'no-store'})
            return (await r.json()).data.notices
          }
        })
      })
      await p.locator('li').waitFor({state:'attached'})
      await p.evaluate(()=>{
        for(let i=0;i<10;i++) for(const page of ['地图','行军','战报','城镇']){
          window.screenName=page
          window.dispatchEvent(new Event('focus'))
        }
      })
      assert.equal(requests,0)
      await p.clock.fastForward(30100)
      const button=p.getByRole('button',{name:'世界动态 (26)'})
      await button.waitFor()
      assert.equal(requests,2)
      assert.equal(await p.locator('aside').isVisible(),false)
      await button.click()
      assert.equal(await p.locator('dialog').isVisible(),false)
      assert.deepEqual(await p.evaluate(()=>[window.pending,window.choice,document.querySelector('input').value]),['original-request','obs_shield','12'])
      await p.evaluate(()=>{window.pending=null})
      await button.click()
      assert.equal(await p.locator('li').count(),20)
      assert.match(await p.locator('li').first().innerText(),/2027-01-01[\s\S]*extra-24/)
      assert.equal(await p.evaluate(()=>localStorage.length+sessionStorage.length),0)
      await p.keyboard.press('Escape')
      await p.evaluate(()=>window.unmount())
      await p.clock.fastForward(60000)
      assert.equal(requests,2)
      await p.close()
    }
  }finally{await browser.close()}
}
run().catch(e=>{console.error(e);process.exitCode=1})
