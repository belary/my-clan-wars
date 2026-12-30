const names = {
  wood:'伐木场', clay:'泥坑', iron:'铁矿场', crop:'农场', mill:'磨坊', bakery:'面包房',
  sawmill:'锯木厂', brickworks:'砖窑', foundry:'铸铁厂', warehouse:'仓库', granary:'粮仓',
  main:'主楼', rally:'集结点', market:'市场', embassy:'大使馆', barracks:'兵营',
  stable:'马厩', workshop:'工坊', academy:'学院', hide:'山洞', hall:'市政厅',
  residence:'行宫', wall:'城墙', hero:'英雄宅邸', smithy:'铁匠铺'
}
const rules = {
  storage:['资源与余数','生产不足一个微单位的余数参与下次结算。达到容量后停止积累，超出容量的部分不入库。','warehouse'],
  supply:['训练与供粮','训练时要为新兵预留粮食产能。实际可训练数量以训练页预览为准。','barracks'],
  duration:['建造工期','按目标等级和主楼等级查标准秒数。首次前置满足后仍需检查地块、资源和队列。','main'],
  return:['出征与归队','出征兵离开驻军，战斗后由幸存者带回战利品。到家时按各项剩余仓容入库。','rally'],
  privacy:['时间与隐私','世界动态仅显示自己入场之后的公开加入记录，日期使用北京时间。私人战报不会出现在动态中。']
}
const fields = ['wood','clay','iron','crop']
const bonus = ['mill','bakery','foundry','brickworks','sawmill']
const missing = '资料不足'
export function amount(raw) {
  if (typeof raw !== 'string' || !/^\d+$/.test(raw)) return missing
  const value = BigInt(raw)
  const fraction = String(value%1000000n).padStart(6,'0').replace(/0+$/,'')
  return String(value/1000000n) + (fraction ? '.'+fraction : '')
}
function cost(goods) {
  return fields.map(key=>amount(goods?.[key]))
}
export function compareLevel(code, levels, n, main, speed=1) {
  const row = levels[n-1]
  if (!Number.isInteger(n) || n<1 || row?.level!==n) return null
  const previous = n===1 ? 0 : levels[n-2]?.level===n-1 ? levels[n-2].population : null
  const seconds = Number.isInteger(main) && main>=1 && main<=20 ? row.seconds_by_main?.[main-1] : null
  const standard = Number.isSafeInteger(seconds) && seconds>0 ? seconds : null
  const unit = fields.includes(code) ? '单位/小时' : bonus.includes(code) ? '%' :
    code==='warehouse' ? '单位（木、泥、铁各自）' : code==='granary' ? '单位（粮食）' : ''
  return {
    cost:cost(row.cost), population:row.population,
    increase:Number.isSafeInteger(previous)&&Number.isSafeInteger(row.population) ? row.population-previous : null,
    standard, adjusted:standard && Number.isFinite(speed) && speed>1 ? standard/speed : null,
    effect:unit && Number.isSafeInteger(row.value) ? row.value+unit : missing
  }
}
export function entries(catalog,options=[]) {
  const all = new Map()
  const add = entry => {
    if (all.has(entry.code)) throw Error('词条代码重复')
    all.set(entry.code,entry)
  }
  for(const [code,def] of Object.entries(catalog??{})) {
    add({code,name:Object.hasOwn(names,code)?names[code]:code,type:fields.includes(code)?'资源田':'建筑',
      requirements:{...def.requirements},levels:(def.levels??[]).map(
        ({level,population,value,seconds_by_main,cost})=>({level,population,value,
          seconds_by_main:seconds_by_main?.slice(0,20),cost:Object.fromEntries(fields.map(k=>[k,cost?.[k]]))}))})
  }
  for(const {code,name,unit_cost,unit_upkeep_per_hour,requirements} of options??[])
    add({code,name,type:'兵种',cost:cost(unit_cost),upkeep:amount(unit_upkeep_per_hour),requirements:{...requirements}})
  for(const [code,[name,text,link]] of Object.entries(rules)) add({code,name,type:'规则',text,link})
  return all
}
export function search(all,type,term) {
  const q=term.trim().toLowerCase()
  return [...all.values()].filter(e=>(!type||type===e.type) && (e.code.toLowerCase().includes(q)||e.name.includes(q)))
}

export function mountBook(host,{catalog,options,speed=1,trainingOpen=false,readSupplement,version}) {
  const all=entries(catalog,options)
  const extra=readSupplement && bookSupplement(all,readSupplement,version)
  let generation=0
  function loadDetail(e,box,level,retry=false) {
    if(!extra) return
    const current=generation
    box.textContent='正在读取资料…'
    extra.get(retry).then(details=>{
      if(current!==generation || !box.isConnected) return
      const value=details.get(e.code)
      box.textContent=value?.text ?? value?.levels?.get(level) ?? missing
    }).catch(error=>{
      if([401,403,404].includes(error.status)) { dispose(); return }
      if(current!==generation || !box.isConnected) return
      if(error.reload || error.status===409) { box.textContent='资料已变更，请重新加载'; return }
      box.textContent='补充资料暂不可用 '
      const again=el('button','重试')
      again.onclick=()=>loadDetail(e,box,level,true)
      box.append(again)
    })
  }
  function el(tag,text='') {
    const n=document.createElement(tag)
    n.textContent=text
    if(tag==='button') n.type='button'
    return n
  }
  function select(label,values) {
    const box=el('select')
    box.setAttribute('aria-label',label)
    for(const v of values) box.add(new Option(v||'全部分类',v))
    return box
  }
  const open=el('button','游戏百科'),dialog=el('dialog'),close=el('button','关闭')
  dialog.setAttribute('aria-label','游戏百科')
  const input=el('input'),type=select('筛选',['','资源田','建筑','兵种','规则'])
  input.placeholder='名称或代码'
  input.setAttribute('aria-label','搜索词条')
  const list=el('nav'),body=el('section')
  dialog.append(close,el('h2','游戏百科'),input,type,list,body)
  host.append(open,dialog)
  close.onclick=()=>dialog.close()
  open.onclick=()=>{ open.focus({preventScroll:true}); dialog.showModal() }
  function show(code,level=1,path=[]) {
    generation++
    const e=all.get(code)
    body.replaceChildren()
    if(!e||path.includes(code)) { body.append(el('p',e?'前置存在循环':missing)); return }
    body.append(el('h3',e.name+' · '+code))
    function link(key,n) {
      const next=all.get(key)
      const b=el('button',(next?.name??key)+(n?' '+n+' 级':''))
      b.disabled=!next||path.includes(key)||key===code||!!(n&&!next.levels?.[n-1])
      if(b.disabled) b.textContent+='（不可跳转）'
      b.onclick=()=>show(key,n||1,[...path,code])
      body.append(b)
    }
    if(e.text) { body.append(el('p',e.text)); if(e.link) link(e.link); return }
    body.append(el('p','首次前置仅作参考，实际开放情况以经营页为准。'))
    for(const [key,n] of Object.entries(e.requirements)) link(key,n)
    if(e.type==='兵种') {
      const detail=el('p')
      body.append(detail)
      loadDetail(e,detail)
      body.append(el('p','单兵木 / 泥 / 铁 / 粮 · '+e.cost.join(' / ')),
        el('p','每小时耗粮 '+e.upkeep),el('p',trainingOpen?'请在训练页检查接单条件':'训练接单已关闭'))
      return
    }
    if(!e.levels.length) { body.append(el('p',missing)); return }
    const target=select('目标等级',e.levels.map(l=>l.level))
    const main=select('主楼等级',Array.from({length:20},(_,i)=>i+1))
    target.value=String(level)
    const result=el('div')
    body.append('目标等级 ',target,' 主楼等级 ',main,result)
    function update() {
      const n=Number(target.value)
      result.replaceChildren()
      for(const k of [n,n+1]) {
        const v=compareLevel(code,e.levels,k,Number(main.value),typeof speed==='function'?speed():speed)
        if(!v) { result.append(el('p',k>e.levels.length?'已满级':missing)); break }
        const effect=el('p','效果 · '+v.effect)
        result.append(el('h4',k+' 级'),el('p','木 / 泥 / 铁 / 粮 · '+v.cost.join(' / ')),
          el('p','累计人口 '+(v.population??missing)+' · 新增 '+(v.increase??missing)),
          el('p','标准工期 '+(v.standard===null?missing:v.standard+' 秒')+(v.adjusted?' · 试玩约 '+v.adjusted.toFixed(2)+' 秒':'')),
          effect)
        if(['barracks','stable','workshop','wall','hide'].includes(code)) loadDetail(e,effect,k)
      }
    }
    target.onchange=main.onchange=update
    update()
  }
  function filter() {
    list.replaceChildren()
    body.replaceChildren()
    const matches=search(all,type.value,input.value)
    if(!matches.length) list.append(el('p',type.value==='兵种'&&!options?.length?'暂无兵种资料':'没有匹配的词条'))
    for(const e of matches) {
      const b=el('button',e.name)
      b.onclick=()=>show(e.code)
      list.append(b)
    }
  }
  input.oninput=type.onchange=filter
  filter()
  function dispose(){generation++; extra?.dispose(); dialog.remove(); open.remove(); all.clear()}
  return dispose
}

// One cache per mounted city. Never combine a partial response with a
// different edition of the guide. Network failures require explicit retry.
export function bookSupplement(all,read,version) {
  let request, controller, disposed=false
  const mismatch = () => { throw Object.assign(Error('资料已变更，请重新加载'),{reload:true}) }
  function validate(data) {
    if(disposed) throw Error('已关闭')
    if(!data?.catalog_version || typeof data.catalog_version!=='string' ||
       (version && version!==data.catalog_version) ||
       !Array.isArray(data.buildings) || !Array.isArray(data.troops)) mismatch()
    const details=new Map()
    for(const b of data.buildings) {
      const entry=all.get(b.code)
      if(!entry?.levels || details.has(b.code) || !Array.isArray(b.levels)) mismatch()
      const levels=new Map()
      for(const row of b.levels) {
        if(entry.levels[row.level-1]?.level!==row.level || levels.has(row.level)) mismatch()
        const parts=[]
        if(Number.isSafeInteger(row.train_permille)) parts.push('训练时间系数 '+row.train_permille+'‰')
        if(Number.isSafeInteger(row.wall_defense_permille)) parts.push('防御加成 '+row.wall_defense_permille+'‰')
        if(Number.isSafeInteger(row.wall_flat_defense)) parts.push('固定防御 '+row.wall_flat_defense)
        if(row.hide_per_resource_micro!=null) parts.push('每种资源保护量 '+amount(row.hide_per_resource_micro))
        levels.set(row.level,parts.join(' · ')||missing)
      }
      details.set(b.code,{name:b.name,levels})
    }
    for(const v of data.troops) {
      const entry=all.get(v.code)
      if(!entry && ![...all.values()].some(e=>e.type==='兵种')) continue
      if(entry?.type!=='兵种'||entry.name!==v.name||details.has(v.code)) mismatch()
      const parts=[]
      if(Number.isSafeInteger(v.attack)) parts.push('攻击 '+v.attack)
      if(Number.isSafeInteger(v.defense)) parts.push('防御 '+v.defense)
      if(Number.isSafeInteger(v.speed_milli)) parts.push('速度 '+v.speed_milli/1000+' 格/小时')
      if(v.carry_per_troop!=null) parts.push('携带 '+amount(v.carry_per_troop))
      if(Number.isSafeInteger(v.base_train_seconds)) parts.push('基础训练 '+v.base_train_seconds+' 秒')
      details.set(v.code,{text:parts.join(' · ')||missing})
    }
    return details
  }
  let failed=false
  return {
    get(retry=false) {
      if(disposed) return Promise.reject(Error('已关闭'))
      if(retry && failed) request=null
      if(!request) {
        failed=false
        controller=new AbortController()
        request=Promise.resolve().then(()=>read(controller.signal)).then(validate).catch(error=>{
          failed=!error.reload && ![401,403,409].includes(error.status)
          throw error
        })
      }
      return request
    },
    dispose() { disposed=true; controller?.abort(); request=null }
  }
}
