'use strict'
const assert=require('node:assert/strict')
const {chromium}=require('playwright')
const [base,world,a,b,kind]=process.argv.slice(2)
assert.match(base,/^http:\/\/127\.0\.0\.1:\d+$/)
async function main(){
 const browser=await chromium.launch({channel:'chrome',headless:true})
 try{
  for(const [city,role] of [[a,'first'],[b,'second']]){
   const page=await browser.newPage({viewport:{width:390,height:844}})
   page.setDefaultTimeout(6000)
   await page.goto(base+'/play/?world='+world+'&city='+city)
   await page.fill('#token','test-march-display-'+role+'-only')
   await page.click('#enter')
   await page.click('#dispatchOpen')
   await page.click('#dispatchReports')
   const rows=page.locator('#dispatchRows')
   await rows.locator('article').waitFor()
   const report=await rows.textContent()
   assert.doesNotMatch(report,/库存|保护量|实收|溢出/)
   assert.match(report,kind==='defeated'?/守方胜/:/攻方胜/)
   if(kind==='empty')assert.ok(report.includes('战利品 0 / 0 / 0 / 0'))
   if(city===a){
    await rows.locator('button').click()
    await rows.locator('article').waitFor()
    const home=await rows.textContent()
    if(kind==='defeated'){
     assert.match(home,/全灭/)
     assert.doesNotMatch(home,/实收|溢出/)
    }else{
     assert.match(home,/已归队/)
     assert.ok(home.includes('实收 0 / 0 / 0 / 0'))
     assert.equal(home.includes('溢出 0 / 0 / 0 / 0'),kind==='empty')
    }
   }else{
    assert.match(report,/我方为守方/)
    assert.equal(await rows.locator('button').count(),0)
   }
   await page.close()
  }
  console.log('both private views verified')
 }finally{await browser.close()}
}
main().catch(error=>{console.error(error);process.exitCode=1})
