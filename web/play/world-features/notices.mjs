const token = /^[A-Za-z0-9_-]{1,512}$/
function validDate(date) {
  if (date === null) return true
  if (typeof date !== 'string' || !/^\d{4}-\d{2}-\d{2}$/.test(date)) return false
  const instant = new Date(date + 'T00:00:00Z')
  return Number.isFinite(+instant) && instant.toISOString().startsWith(date)
}

function parse(page, cursor) {
  const mode = cursor ? 'delta' : 'history'
  if (page?.mode !== mode || typeof page.next_cursor !== 'string' ||
      !token.test(page.next_cursor) || typeof page.has_more !== 'boolean' ||
      !Array.isArray(page.items) || page.items.length > 20 ||
      (page.has_more && (!cursor || page.items.length !== 20 || cursor === page.next_cursor))) {
    throw Error('Invalid notice page')
  }
  return page.items.map(({kind, lord_name, joined_date, notice_key}) => {
    if (kind !== 'lord_joined' || typeof lord_name !== 'string' || !lord_name.trim() ||
        [...lord_name].length > 64 || !validDate(joined_date) ||
        typeof notice_key !== 'string' || !token.test(notice_key)) throw Error('Invalid notice')
    return {kind, lord_name, joined_date, notice_key}
  })
}

// One instance per authenticated session. read returns data.notices or throws
// an error carrying status and error_code. No storage or gameplay callbacks.
export function noticeSession({read, render, blocked = () => false, clock = globalThis, timeoutMs = 10000,
  schedule = (run, delay) => {
    const timer = clock.setTimeout(run, delay)
    return () => clock.clearTimeout(timer)
  }
}) {
  let cancelRefresh, active, cursor = '', history = [], failures = 0, reset = false
  let visible = true, online = true, stopped = false, unread = 0
  const enabled = () => visible && online && !stopped
  function cancel() {
    cancelRefresh?.()
    cancelRefresh = null
    active?.abort()
    active = null
  }
  function dispose() {
    stopped = true
    cancel()
    history = []
    cursor = ''
    unread = 0
    render([], 0, '')
  }
  async function request(controller) {
    const {signal} = controller
    // A cancelled or stalled transport must never pin the next refresh.
    let deadline, rejectAbort
    const aborted = new Promise((_, reject) => {
      rejectAbort = () => reject(new Error('notice request cancelled'))
      signal.addEventListener('abort', rejectAbort, {once:true})
      deadline = clock.setTimeout(() => controller.abort(), timeoutMs)
    })
    try {
      return await Promise.race([read(cursor, signal), aborted])
    } finally {
      clock.clearTimeout(deadline)
      signal.removeEventListener('abort', rejectAbort)
    }
  }
  async function refresh() {
    if (!enabled() || active) return
    cancelRefresh?.()
    cancelRefresh = null
    const controller = active = new AbortController()
    let added = 0
    try {
      for (let i = 0; i < 3; i++) {
        let page
        try {
          page = await request(controller)
        } catch (error) {
          if (active !== controller) return
          if ([401,403,404].includes(error.status)) return dispose()
          if (error.status === 409) { stopped = true; return }
          if (error.error_code !== 'notice_cursor_reset') throw error
          if (reset || !cursor) { stopped = true; return }
          reset = true
          cursor = ''
          unread = added = 0
          history = []
          render([], 0, '')
          i--
          continue
        }
        if (active !== controller) return
        const incoming = parse(page, cursor)
        const keys = new Set(history.map(x => x.notice_key))
        const fresh = incoming.filter(x => {
          if (keys.has(x.notice_key)) return false
          keys.add(x.notice_key)
          return true
        })
        if (cursor) {
          added += fresh.length
          unread += fresh.length
          history = [...fresh.reverse(), ...history].slice(0,20)
          reset = false
        } else history = fresh
        cursor = page.next_cursor
        failures = 0
        if (!page.has_more) break
      }
    } catch {
      if (active === controller) failures++
    } finally {
      if (active === controller) {
        active = null
        if (enabled()) cancelRefresh = schedule(refresh, 30000 * 2 ** Math.min(2,Math.max(0,failures-1)))
        const message = added === 1 ? '领主『' + history[0].lord_name + '』加入了雾海诸邦' :
          added ? added + ' 位领主加入了雾海诸邦' : ''
        render(history.slice(), unread, blocked() ? '' : message)
      }
    }
  }
  return {
    refresh, dispose,
    seen() { unread = 0; render(history.slice(), 0, '') },
    availability(front, connected) {
      const before = enabled()
      visible = front
      online = connected
      if (!enabled()) cancel()
      else if (!before) return refresh()
    }
  }
}

export function mountNotices(host, {read, blocked, openMap, schedule, bannerHost = host}) {
  const node = (tag, text = '') => {
    const el = document.createElement(tag)
    el.textContent = text
    return el
  }
  const button = node('button','世界动态'), list = node('ol'), drawer = node('dialog')
  const close = node('button','关闭'), banner = node('aside'), message = node('span')
  const map = node('button','查看地图'), dismiss = node('button','收起')
  for (const b of [button,close,map,dismiss]) b.type = 'button'
  message.setAttribute('role','status')
  drawer.setAttribute('aria-label','世界动态')
  banner.hidden = true
  banner.append(message,map,dismiss)
  drawer.append(node('h2','世界动态'),list,close)
  host.append(button,drawer)
  bannerHost.append(banner)
  const session = noticeSession({read,blocked,schedule,render(items,count,text) {
    button.textContent = '世界动态' + (count ? ' (' + count + ')' : '')
    list.replaceChildren(...items.map(item => {
      const li = node('li')
      if (item.joined_date) li.append(node('time',item.joined_date + ' '))
      li.append(node('span','领主『' + item.lord_name + '』加入了雾海诸邦'))
      return li
    }))
    if (!items.length) list.append(node('li','暂无入场记录'))
    banner.hidden = !text || drawer.open
    message.textContent = text
  }})
  button.onclick = () => { if (!blocked()) { session.seen(); button.focus({preventScroll:true}); drawer.showModal() } }
  close.onclick = () => drawer.close()
  dismiss.onclick = () => { banner.hidden = true }
  map.onclick = () => { if (!blocked()) { banner.hidden = true; openMap() } }
  const sync = () => session.availability(!document.hidden, navigator.onLine !== false)
  document.addEventListener('visibilitychange',sync)
  window.addEventListener('focus',sync)
  window.addEventListener('offline',sync)
  window.addEventListener('online',sync)
  sync()
  session.refresh()
  return () => {
    document.removeEventListener('visibilitychange',sync)
    window.removeEventListener('focus',sync)
    window.removeEventListener('offline',sync)
    window.removeEventListener('online',sync)
    session.dispose()
    for (const el of [button,banner,drawer]) el.remove()
  }
}
