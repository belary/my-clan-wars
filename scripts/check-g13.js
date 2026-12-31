'use strict'

const assert = require('node:assert/strict')
const { chromium } = require('playwright')
const [base, world, raw] = process.argv.slice(2)
assert.match(base, /^http:\/\/127\.0\.0\.1:\d+$/)
const players = JSON.parse(raw)
const path = player => '/api/v1/worlds/' + world + '/cities/' + player.city
const headers = player => ({ Authorization: 'Bearer ' + player.token })
const seconds = at => Date.parse(at) / 1000

async function run() {
  const browser = await chromium.launch({ channel: 'chrome', headless: true })
  const errors = []
  const started = performance.now()
  try {
    for (const player of players) {
      player.context = await browser.newContext({ viewport: { width: 1440, height: 980 } })
      player.page = await player.context.newPage()
      player.page.setDefaultTimeout(10000)
      player.page.on('pageerror', error => errors.push(error.message))
    }
    const [a, b, c, d] = players
    const data = async response => {
      assert.ok(response.ok(), await response.text())
      return (await response.json()).data
    }
    const read = (player, suffix = '') => player.context.request.get(base + path(player) + suffix, { headers: headers(player) }).then(data)
    const advance = async at => {
      const r = await a.context.request.post(base + '/__g13_clock?at=' + at, { headers: headers(a) })
      assert.equal(r.status(), 204, await r.text())
    }
    const login = async player => {
      await player.page.goto(base + '/play/?world=' + world + '&city=' + player.city)
      await player.page.fill('#token', player.token)
      await player.page.click('#enter')
      await player.page.locator('#connect').waitFor({ state: 'hidden' })
    }
    const text = (player, selector, expected) => player.page.waitForFunction(
      ([selector, expected]) => document.querySelector(selector)?.textContent.includes(expected), [selector, expected])
    const command = async (player, suffix, click) => {
      const event = player.page.waitForResponse(r => r.request().method() === 'POST' && new URL(r.url()).pathname === path(player) + suffix)
      await click()
      return data(await event)
    }
    await Promise.all(players.map(login))
    const origin = await read(a, '/guide')
    assert.equal(origin.season.cities.length, 3)
    assert.ok(origin.season.cities.every(city => !city.city_id))
    const end = seconds(origin.season.ends_at)
    async function makeAlliance(leader, member, name, tag) {
      const home = (await read(member, '/guide')).home
      await leader.page.click('#allianceOpen')
      await leader.page.fill('#allianceName', name)
      await leader.page.fill('#allianceTag', tag)
      await leader.page.fill('#allianceX', String(home.x))
      await leader.page.fill('#allianceY', String(home.y))
      await leader.page.click('#allianceLookup')
      const alliance = await command(leader, '/alliance', () => leader.page.click('#allianceInvite'))
      await member.page.click('#allianceOpen')
      await command(member, '/alliance', () => member.page.getByRole('button', { name: '接受邀请' }).click())
      await leader.page.click('#allianceDialog form[method="dialog"] button')
      await member.page.click('#allianceDialog form[method="dialog"] button')
      return alliance.alliance_id
    }
    const allianceA = await makeAlliance(a, b, '港湾联盟', 'Harbor')
    const allianceB = await makeAlliance(c, d, '神殿联盟', 'Temple')
    await advance(seconds(origin.season.starts_at) + 24 * 3600)
    const founded = []
    for (const player of [a, b, c]) {
      await login(player)
      const guide = await read(player, '/guide')
      const cell = guide.cells.find(cell => cell.foundable)
      assert.ok(cell)
      await player.page.click('#worldTab')
      await player.page.fill('#jumpX', String(cell.x))
      await player.page.fill('#jumpY', String(cell.y))
      await player.page.click('#chartTools button[type=submit]')
      await player.page.click('#settlementMap')
      await text(player, '#settlementTerms', '300 / 300 / 300 / 300')
      await player.page.click('#settlementSend')
      await text(player, '#settlementStatus', '拓荒队去程')
      const trip = (await read(player, '/settlement')).expedition
      await advance(seconds(trip.arrival_at))
      await player.page.click('#settlementClose')
      await player.page.click('#settlementOpen')
      await text(player, '#settlementStatus', '分城已建立')
      const city = (await read(player, '/settlement')).branch_id
      await player.page.click('#settlementEnter')
      await player.page.waitForURL(url => url.searchParams.get('city') === city)
      await player.page.selectOption('#citySwitch', player.city)
      await player.page.waitForURL(url => url.searchParams.get('city') === player.city)
      founded.push({ city, at: seconds(trip.arrival_at) })
    }
    assert.deepEqual((await read(d, '/guide')).season.ranks.map(rank => rank.vp_per_hour).sort(), [16, 22])
    await advance(founded[2].at + 7200)
    await login(d)
    await d.page.click('#worldTab')
    await text(d, '#strategicCities', '远古神殿')
    await d.page.locator('[data-season-action="locate-1"]').click()
    await d.page.locator('[data-season-action="attack-1"]').click()
    await d.page.fill('#marchQuantity', '5')
    await d.page.click('#marchPreview')
    await text(d, '#marchTerms', '若途中目标易主')
    const march = await command(d, '/marches', () => d.page.click('#marchConfirm'))
    const change = seconds(march.terms.arrival_at)
    await advance(change)
    const captured = await read(d, '/guide')
    assert.equal(captured.season.cities[0].city_id, founded[0].city)
    assert.equal(captured.season.cities[0].owned, true)
    assert.equal(captured.season.cities[0].alliance, '神殿联盟')
    await login(d)
    await d.page.selectOption('#citySwitch', founded[0].city)
    await d.page.waitForURL(url => url.searchParams.get('city') === founded[0].city)
    await d.page.selectOption('#citySwitch', d.city)
    await d.page.waitForURL(url => url.searchParams.get('city') === d.city)
    assert.equal((await read(a, '/guide')).cities.length, 1)
    assert.equal((await read(a, '/reports')).items.length, 1)
    const leaveAt = seconds(march.terms.expected_return_at)
    assert.ok(leaveAt > change && leaveAt + 900 < end)
    await advance(leaveAt)
    assert.equal((await read(d)).garrison[0].quantity, '5')
    await login(b)
    await b.page.click('#allianceOpen')
    await command(b, '/alliance', () => b.page.getByRole('button', { name: '退出联盟' }).click())
    await b.page.click('#allianceDialog form[method="dialog"] button')
    await advance(leaveAt + 900)
    await login(b)
    await b.page.click('#worldTab')
    await text(b, '#strategicCities', '未结盟')
    for (const player of players) await player.page.close()
    await advance(end)
    d.page = await d.context.newPage()
    d.page.on('pageerror', error => errors.push(error.message))
    await login(d)
    await d.page.click('#worldTab')
    const result = (await read(d, '/guide')).season.result
    const expected = {
      [allianceA]: (change - founded[0].at) * 10 + (leaveAt - founded[1].at) * 12,
      [allianceB]: (end - founded[2].at) * 16 + (end - change) * 10
    }
    for (const rank of result.ranks) assert.equal(+rank.score_units, expected[rank.alliance_id])
    await text(d, '#strategicCities', '最终排名')
    assert.deepEqual(result.winners, [expected[allianceA] > expected[allianceB] ? allianceA : allianceB])
    assert.deepEqual(errors, [])
    console.log(JSON.stringify({ seconds: Math.round((performance.now() - started) / 1000), expected, result: result.ranks, winners: result.winners }))
  } finally {
    await browser.close()
  }
}
run().catch(error => { console.error(error); process.exitCode = 1 })
