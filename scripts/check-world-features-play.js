'use strict'
const assert = require('node:assert/strict')
const fs = require('node:fs')
const {chromium} = require('playwright')
const expect = (locator,text) => locator.getByText(text,{exact:false}).first().waitFor()

async function main(){
  const {urls, world, city, faction, token, newcomerToken} = JSON.parse(fs.readFileSync(0,'utf8'))
  const browser = await chromium.launch({channel:'chrome', headless:true})
  try{
    for(const [index,origin] of urls.entries()){
      const notices = Boolean(index & 1), book = Boolean(index & 2)
      const context = await browser.newContext({timezoneId:'America/Los_Angeles'})
      const page = await context.newPage()
      page.setDefaultTimeout(7000)
      await page.clock.install()
      const calls=[]
      const errors=[]
      page.on('request',req=>{
        const path=new URL(req.url()).pathname
        if(/\/brief$|\/encyclopedia$|\/world-features\//.test(path))calls.push(path)
      })
      page.on('pageerror',error=>errors.push(error.message))
      await page.goto(origin+'/play/?world='+world+'&city='+city)
      await page.locator('#token').fill(token)
      await page.locator('#enter').click()
      await page.locator('#connect').waitFor({state:'hidden'})
      assert.equal(await page.locator('#activeTown').textContent(),'首位领主')
      const count = suffix => calls.filter(path=>path.endsWith(suffix)).length
      const banner = page.locator('#worldNoticesBanner aside')
      if(notices){
        await page.getByRole('button',{name:'世界动态',exact:true}).click()
        const history=page.getByRole('dialog',{name:'世界动态'})
        await expect(history,'已入场领主')
        await page.keyboard.press('Escape')
        assert.equal(await banner.isVisible(),false,'history must load silently')
      }
      if(book)await page.getByRole('button',{name:'游戏百科',exact:true}).waitFor()
      assert.equal(count('/encyclopedia'),0,'supplements must wait for a detail')
      assert.equal(await page.getByRole('button',{name:'世界动态',exact:true}).count(),Number(notices))
      assert.equal(await page.getByRole('button',{name:'游戏百科',exact:true}).count(),Number(book))
      for(const file of ['preview.html','contract.test.json','notices.test.mjs','encyclopedia.test.mjs']){
        assert.equal((await context.request.get(origin+'/play/world-features/'+file)).status(),404)
      }
      if(index===3){
        const response = await context.request.post(origin+'/api/v1/worlds/'+world+'/join',{
          headers:{Authorization:'Bearer '+newcomerToken},
          data:{mist_only:true,faction_id:faction,name:'浏览器新领主'}
        })
        assert.equal(response.status(),200,await response.text())
      }
      if(notices)assert.equal(count('/brief'),1)
      await page.clock.fastForward(31000)
      if(index===3){
        await expect(banner,'浏览器新领主')
        await banner.getByRole('button',{name:'查看地图'}).click()
        await page.waitForURL(url=>url.hash==='#world')
        await page.getByRole('button',{name:'世界动态',exact:false}).click()
        const history = page.getByRole('dialog',{name:'世界动态'})
        const beijing = new Intl.DateTimeFormat('sv-SE',{timeZone:'Asia/Shanghai'}).format(new Date())
        await expect(history,beijing+' 领主『浏览器新领主』加入了雾海诸邦')
        await page.keyboard.press('Escape')
        assert.equal(await banner.isVisible(),false)
      }
      if(book){
        if(index===3){
          await page.route('**/encyclopedia',async route=>{
            await route.fulfill({status:503,json:{msg:'database unavailable',retryable:true}})
          },{times:1})
        }
        await page.getByRole('button',{name:'游戏百科',exact:true}).click()
        const dialog=page.getByRole('dialog',{name:'游戏百科'})
        const search=dialog.getByRole('textbox',{name:'搜索词条'})
        await search.fill('伐木场')
        await dialog.getByRole('button',{name:'伐木场',exact:true}).click()
        await dialog.getByLabel('目标等级').selectOption('2')
        await dialog.getByRole('heading',{name:'3 级',exact:true}).waitFor()
        assert.equal(count('/encyclopedia'),0,'base building data should need no extra request')
        await search.fill('')
        await dialog.getByLabel('筛选').selectOption('兵种')
        assert.equal(await dialog.getByRole('button',{name:'枝矛手',exact:true}).count(),0)
        await dialog.getByRole('button',{name:'岩盾卫',exact:true}).click()
        if(index===3){
          await expect(dialog,'补充资料暂不可用')
          await expect(dialog,'单兵木 / 泥 / 铁 / 粮')
          await dialog.getByRole('button',{name:'重试',exact:true}).click()
        }
        await expect(dialog,'攻击 ')
        await dialog.getByRole('button',{name:'兵营 1 级',exact:true}).click()
        await dialog.getByRole('heading',{name:'兵营 · barracks',exact:true}).waitFor()
        await expect(dialog,'训练时间系数')
        assert.equal(count('/encyclopedia'),index===3?2:1,'city supplements should be shared')
        await page.keyboard.press('Escape')
      }
      assert.deepEqual(errors,[])
      assert.equal(count('notices.mjs'),Number(notices))
      assert.equal(count('encyclopedia.mjs'),Number(book))
      assert.equal(count('/brief'),notices?2:0)
      await page.locator('#fieldsTab').click()
      await page.locator('#liveStatus').waitFor()
      console.log('switches', {notices, book}, 'passed')
      await context.close()
    }
  }finally{
    await browser.close()
  }
}
main().catch(error=>{console.error(error);process.exitCode=1})
