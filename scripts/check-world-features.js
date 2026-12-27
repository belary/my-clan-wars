'use strict'
const assert = require('node:assert/strict')
const {chromium} = require('playwright')
const fs = require('node:fs')
const path = require('node:path')
const samples = JSON.parse(fs.readFileSync(0,'utf8'))
const root = path.join(__dirname,'../web/play/world-features')
async function run() {
  const browser = await chromium.launch({channel:'chrome',headless:true})
  try {
    for(const [i,sample] of samples.entries()) {
      const page = await browser.newPage({viewport:{width:i?360:1280,height:850},
        timezoneId:i?'America/Los_Angeles':'Asia/Shanghai'})
      const errors=[]
      page.on('pageerror',e=>errors.push(e.message))
      await page.route('**/*',async route=>{
        const req=route.request()
        const file=req.url().split('/').pop()
        if(req.method()!=='GET'||!['preview.html','notices.mjs','encyclopedia.mjs'].includes(file)){
          errors.push('unexpected request')
          return route.abort()
        }
        return route.fulfill({path:path.join(root,file),contentType:file.endsWith('mjs')?'text/javascript':'text/html; charset=utf-8'})
      })
      await page.clock.install()
      await page.goto('http://127.0.0.1/preview.html')
      const button=name=>page.getByRole('button',{name,exact:true})
      await button('世界动态').click()
      assert.equal(await page.locator('dialog[open] li').count(),1)
      await page.keyboard.press('Escape')
      await page.locator('input[type=checkbox]').check()
      await page.clock.fastForward(30100)
      assert.equal(await page.locator('aside').isVisible(),false)
      await page.locator('input[type=checkbox]').uncheck()
      await page.clock.fastForward(30100)
      await button('世界动态 (2)').click()
      const latest=page.locator('dialog[open] li').first()
      assert.equal(await latest.locator('time').innerText().then(s=>s.trim()),'2027-01-01')
      assert.match(await latest.innerText(),/<b>寒星<\/b>/)
      assert.equal(await latest.locator('b').count(),0)
      await page.keyboard.press('Escape')
      const total=await page.evaluate(async data=>{
        const {mountBook,entries,compareLevel}=await import('./encyclopedia.mjs')
        const host=document.createElement('div')
        host.id='verified'
        document.body.append(host)
        let loads=0
        mountBook(host,{...data,readSupplement:async()=>{loads++;return data.supplement}})
        verifyNoRequest()
        function verifyNoRequest(){if(loads) throw Error('early supplement')}
        const all=entries(data.catalog,data.options)
        const verify=(ok,msg)=>{if(!ok)throw Error(msg)}
        host.querySelector('button').click()
        const buttons=[...host.querySelectorAll('nav button')]
        let n=0
        for(const [code,def] of Object.entries(data.catalog)){
          const e=all.get(code)
          const button=buttons.find(b=>b.textContent===e.name)
          verify(button&&e.levels.length===def.levels.length,code)
          button.click()
          const section=host.querySelector('section')
          for(const [key,required] of Object.entries(def.requirements||{})){
            verify(e.requirements[key]===required && [...section.querySelectorAll('button')].some(b=>!b.disabled&&b.textContent===all.get(key).name+' '+required+' 级'),code+' requirement')
          }
          const target=section.querySelector('select')
          for(const row of def.levels){
            target.value=String(row.level)
            target.dispatchEvent(new Event('change'))
            const text=section.textContent
            const cost=['wood','clay','iron','crop'].map(k=>Number(row.cost[k])/1e6)
            verify(text.includes(cost.join(' / '))&&text.includes('累计人口 '+row.population+' ·'),code+' cost/population')
            for(let m=1;m<=20;m++){
              verify(compareLevel(code,e.levels,row.level,m).standard===row.seconds_by_main[m-1],code+' time')
              n++
            }
          }
          verify(section.textContent.includes('已满级'),code+' max')
        }
        const click=async name=>{
          buttons.find(b=>b.textContent===name).click()
          await new Promise(resolve=>{
            const section=host.querySelector('section')
            const done=()=>!section.textContent.includes('正在读取资料')
            if(done()) return resolve()
            const observer=new MutationObserver(()=>{
              if(done()){observer.disconnect();resolve()}
            })
            observer.observe(section,{childList:true,subtree:true})
          })
          return host.querySelector('section').textContent
        }
        const wall=await click('城墙')
        verify(wall.includes('固定防御 10') && wall.includes('‰'),'wall effect '+wall)
        verify((await click('山洞')).includes('每种资源保护量'),'hide')
        verify((await click('兵营')).includes('训练时间系数'),'barracks')
        const troop=data.options[0]
        const text=await click(troop.name)
        const expected=data.supplement.troops[0]
        verify(text.includes('攻击 '+expected.attack+' · 防御 '+expected.defense) &&
          text.includes('携带 '+Number(expected.carry_per_troop)/1e6) && loads===1,'troop supplement')
        verify(host.querySelector('section').textContent.includes('训练接单已关闭'),'closed training')
        verify(buttons.length===Object.keys(data.catalog).length+data.options.length+5,'extra entries')
        return n
      },sample)
      await page.keyboard.press('Escape')
      assert.equal(await page.evaluate(()=>document.activeElement===document.querySelector('#verified button')),true)
      assert.deepEqual(errors,[])
      console.log(sample.options[0].code,Object.keys(sample.catalog).length,'buildings',total,'times')
      await page.close()
    }
  } finally { await browser.close() }
}
run().catch(e=>{console.error(e);process.exitCode=1})
