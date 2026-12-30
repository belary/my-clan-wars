'use strict'
const assert = require('node:assert/strict')
const fs = require('node:fs')
const path = require('node:path')
const {randomUUID} = require('node:crypto')
const {spawn} = require('node:child_process')
const {setTimeout: delay} = require('node:timers/promises')
const {chromium} = require('playwright')

async function main(){
  const spec=JSON.parse(fs.readFileSync(0,'utf8'))
  assert.match(spec.addr,/^127\.0\.0\.1:\d+$/)
  const base='http://'+spec.addr
  const worldPath='/api/v1/worlds/'+spec.world
  const cityPath=worldPath+'/cities/'+spec.city
  const play=base+'/play/?world='+spec.world+'&city='+spec.city
  const control=randomUUID()
  const noticeKey='77'.repeat(32) // isolated fixture, stable across process restarts
  const headers={Authorization:'Bearer '+spec.token}
  const browser=await chromium.launch({channel:'chrome',headless:true})
  const context=await browser.newContext({viewport:{width:1280,height:900},timezoneId:'America/Los_Angeles'})
  const page=await context.newPage()
  const errors=[]
  page.on('pageerror',e=>errors.push(e.message))
  page.setDefaultTimeout(8500)
  await page.clock.install()
  function watch(matches){
    const response=page.waitForResponse(matches)
    response.catch(()=>{}) // a prior assertion may fail before awaiting this response
    return response
  }

  const network=await context.newCDPSession(page)
  let processState,lastBinary
  async function until(check,ms){
    for(const end=Date.now()+ms;Date.now()<end;){
      if(await check())return
      await delay(100)
    }
    throw Error('timed out waiting for '+(processState?.name??'browser'))
  }
  async function start(name,{notices=false,book=false,original=false,worker=false}={}){
    const config=path.join(spec.work,name+'.yaml')
    const yaml=['addr: '+spec.addr,'worker: '+worker]
    if(!original)yaml.push('world_notices_enabled: '+notices,'encyclopedia_enabled: '+book)
    fs.writeFileSync(config,yaml.join('\n')+'\n')
    const binary=original?spec.original:spec.current
    if(lastBinary&&lastBinary!==binary)await network.send('Network.clearBrowserCache')
    lastBinary=binary
    const child=spawn(binary,
      ['-config',config,'-action',worker?'serve':'api','-player-id',spec.player],{
        cwd:original?spec.originalRoot:spec.root,
        env:{...process.env,SLG_DEV_TOKEN:spec.token,SLG_CONTROL_TOKEN:control,SLG_WORLD_NOTICE_KEY:notices?noticeKey:''},
        windowsHide:true
      })
    const state={name,child,output:''}
    processState=state
    child.stdout.on('data',chunk=>{state.output+=chunk})
    child.stderr.on('data',chunk=>{state.output+=chunk})
    state.closed=new Promise(resolve=>{
      child.once('close',code=>resolve({code}))
      child.once('error',error=>resolve({error}))
    })
    await until(async()=>{
      if(child.exitCode!==null)throw Error(name+' exited during startup\n'+state.output)
      const res=await context.request.get(base+'/readyz',{timeout:500}).catch(()=>null)
      return res?.ok()
    },12000)
  }
  async function stop(){
    const state=processState
    if(!state)return
    try{
      const res=await context.request.post(base+'/internal/drain',{
        headers:{Authorization:'Bearer '+control},timeout:3000
      })
      assert.equal(res.status(),202,state.output)
      const exited=await Promise.race([state.closed,delay(6000,undefined,{ref:false}).then(()=>({timeout:true}))])
      assert.equal(exited.code,0,state.output)
    }finally{
      if(state.child.exitCode===null&&state.child.signalCode===null)state.child.kill()
      await state.closed
      processState=null
    }
  }
  async function login(){
    const nav=await page.goto(play)
    await page.locator('#token').fill(spec.token)
    await page.locator('#enter').click()
    await page.locator('#connect').waitFor({state:'hidden'})
    await page.locator('#liveStatus').waitFor()
    return nav
  }
  async function get(endpoint){
    const res=await context.request.get(base+endpoint,{headers})
    assert.equal(res.status(),200,await res.text())
    return (await res.json()).data
  }
  const screenshot=name=>page.screenshot({path:path.join(spec.evidence,name+'.png')})
  const busyBanner=page.locator('#worldNoticesBanner aside')
  const bookButton=page.getByRole('button',{name:'游戏百科',exact:true})
  const noticeButton=page.getByRole('button',{name:'世界动态',exact:true})

  async function verifyFeatures(name,notices,book,replay=false){
    const requests=[]
    const track=req=>{
      const p=new URL(req.url()).pathname
      if(/\/brief$|\/encyclopedia$|\/world-features\//.test(p))requests.push(p)
    }
    page.on('request',track)
    const count=suffix=>requests.filter(p=>p.endsWith(suffix)).length
    try{
      const buildReplay=replay&&watch(r=>r.url().endsWith('/buildings')&&r.status()===200)
      const marchReplay=replay&&watch(r=>r.url().includes('/marches/result?')&&r.status()===200)
      const initial=notices&&watch(r=>r.url()===base+worldPath+'/brief'&&r.status()===200)
      const verifyAsset=replay||name==='integrated-after-original'
      const onlineAsset=verifyAsset&&watch(r=>r.url()===base+'/play/online.js'&&r.ok())
      const nav=await login()
      const flags=await page.locator('main').evaluate(main=>[main.dataset.worldNotices,main.dataset.encyclopedia])
      const expected=replay?[undefined,undefined]:[String(notices),String(book)]
      if(JSON.stringify(flags)!==JSON.stringify(expected)){
        const fresh=await context.request.get(play)
        const freshFlags=(await fresh.text()).match(/data-world-notices="[^"]+" data-encyclopedia="[^"]+"/)?.[0]
        throw Error(name+' page flags '+JSON.stringify(flags)+' do not match '+JSON.stringify(expected)+
          '; browser cache-control='+nav.headers()['cache-control']+'; fresh server flags='+freshFlags)
      }
      if(!replay)assert.equal(nav.headers()['cache-control'],'no-store')
      if(verifyAsset)assert.equal((await (await onlineAsset).text()).includes('function mountWorldFeatures'),!replay)
      if(replay){
        assert.deepEqual((await (await buildReplay).json()).data,spec.buildReceipt)
        assert.deepEqual((await (await marchReplay).json()).data,spec.marchReceipt)
        await page.waitForFunction(
          ({b,m})=>sessionStorage.getItem(b)===null&&localStorage.getItem(m)===null,
          pendingKeys()
        )
      }
      if(notices){
        const first=(await (await initial).json()).data.notices
        assert.equal(first.mode,'history')
        assert.ok(first.items.some(item=>item.lord_name===spec.historyName))
        await noticeButton.click()
        const dialog=page.getByRole('dialog',{name:'世界动态'})
        const date=dialog.locator('time').first()
        await date.waitFor()
        assert.match((await date.textContent()).trim(),/^\d{4}-\d{2}-\d{2}$/)
        if(name==='both-initial')await screenshot('w09-world-notices')
        await page.keyboard.press('Escape')
        assert.equal(await busyBanner.isVisible(),false)
      }else{
        assert.equal(await noticeButton.count(),0)
        assert.equal((await context.request.get(base+worldPath+'/brief',{headers})).status(),404)
      }
      assert.equal(count('/encyclopedia'),0)
      if(book){
        await bookButton.click()
        const dialog=page.getByRole('dialog',{name:'游戏百科'})
        await dialog.getByLabel('筛选').selectOption('兵种')
        await dialog.getByRole('button',{name:'岩盾卫',exact:true}).click()
        await dialog.getByText('攻击 ',{exact:false}).waitFor()
        if(name==='notices-off')await screenshot('w09-encyclopedia-only')
        await page.keyboard.press('Escape')
      }else{
        assert.equal(await bookButton.count(),0)
        assert.equal((await context.request.get(base+cityPath+'/encyclopedia',{headers})).status(),404)
      }
      const poll=notices&&watch(r=>r.url().includes('/brief?after=')&&r.status()===200)
      await page.clock.fastForward(31000)
      if(notices)assert.deepEqual((await (await poll).json()).data.notices.items,[])
      assert.equal(count('/brief'),notices?2:0)
      assert.equal(count('/encyclopedia'),Number(book))
      assert.equal(count('notices.mjs'),Number(notices))
      assert.equal(count('encyclopedia.mjs'),Number(book))
      console.log(name,JSON.stringify({notices:count('/brief'),book:count('/encyclopedia')}))
    }finally{
      page.off('request',track)
    }
  }

  function pendingKeys(){
    const id=[spec.world,spec.member,spec.city].join(':')
    return {b:'mist.build.v1:'+id,m:'mist.march.v1:'+id}
  }

  try{
    if(process.argv[2]==='switches'){
      for(const [name,notices,book,original] of [
        ['both-initial',true,true],['notices-off',false,true],['both-before-book-off',true,true],
        ['book-off',true,false],['all-off',false,false],['both-resumed',true,true],['original-api',false,false,true]
      ]){
        await start(name,{notices,book,original})
        await verifyFeatures(name,notices,book,original)
        if(name==='all-off'){
          await page.locator('#worldTab').click()
          await page.locator('#jumpX').fill(String(spec.x))
          await page.locator('#jumpY').fill(String(spec.y))
          await page.locator('#chartTools button[type=submit]').click()
          await page.locator('#marchMap').click()
          assert.equal(await page.locator('#marchX').inputValue(),String(spec.x))
          assert.equal(await page.locator('#marchY').inputValue(),String(spec.y))
          await page.locator('#marchCancel').click()
          await page.locator('#fieldsTab').click()
        }
        if(name==='both-resumed'){
          await page.evaluate(({keys,build,march})=>{
            sessionStorage.setItem(keys.b,JSON.stringify(build))
            localStorage.setItem(keys.m,JSON.stringify(march))
          },{keys:pendingKeys(),build:spec.buildPending,march:spec.marchPending})
        }
        if(original){
          const city=await get(cityPath)
          assert.equal(city.active_order.id,spec.buildReceipt.id)
          assert.equal(city.active_march.id,spec.marchReceipt.march_id)
          assert.equal(city.pending_events,true)
          await screenshot('w09-original-active-save')
          console.log('original v16 recovered both persisted request IDs and the staged orders')
        }
        await page.goto('about:blank')
        await stop()
      }
    }else{
      assert.equal(process.argv[2],'fulfil')
      await start('original-fulfil',{original:true,worker:true})
      await until(async()=>{
        const city=await get(cityPath)
        return !city.active_order&&!city.active_march&&!city.pending_events
      },20000)
      await login()
      const trip=await get(cityPath+'/marches/'+spec.marchReceipt.march_id)
      assert.equal(trip.items[0].kind,'returned')
      await page.locator('#dispatchOpen').click()
      await page.locator('#dispatchReports').click()
      await page.locator('#dispatchRows').getByText('我方为攻方',{exact:false}).waitFor()
      await page.locator('#dispatchRows button').first().click()
      await page.locator('#dispatchRows').getByText('实收',{exact:false}).waitFor()
      await screenshot('w09-original-battle-report')
      await page.locator('#dispatchClose').click()
      await page.locator('.spot').nth(0).click()
      const create=watch(r=>r.url().endsWith('/buildings')&&r.status()===200)
      await page.locator('#build').click()
      const newOrder=(await (await create).json()).data
      assert.ok(newOrder.id)
      await page.goto('about:blank')
      await stop()
      await start('integrated-after-original',{notices:true,book:true})
      await verifyFeatures('integrated-after-original',true,true)
      assert.deepEqual((await get(cityPath)).active_order,newOrder)
      assert.equal((await get(cityPath+'/marches/'+spec.marchReceipt.march_id)).items[0].kind,'returned')
      console.log('original v16 delivered build and return, rendered report and accepted a new build; re-enabled binary retained the order')
      await page.goto('about:blank')
      await stop()
    }
    assert.deepEqual(errors,[])
  }finally{
    try{await stop()}finally{await browser.close()}
  }
}
main().catch(error=>{console.error(error);process.exitCode=1})
