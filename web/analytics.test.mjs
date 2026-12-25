import test from 'node:test'
import assert from 'node:assert/strict'
import {series} from '../static/analytics.js'

const hour=3600,day=24*hour,now=Date.UTC(2026,4,6,1)/1000
const data={
  AsOf:now+90,
  Signups:[{At:now-hour,Count:1}],
  Readership:[
    {Slug:'a',At:now-7*day,Count:21},
    {Slug:'a',At:now-24*hour,Count:7},
    {Slug:'a',At:now-23*hour,Count:3},
    {Slug:'a',At:now-hour,Count:2},
    {Slug:'a',At:now,Count:5},
    {Slug:'b',At:now,Count:11}
  ]
}
const sum=points=>points.reduce((n,p)=>n+p.count,0)
test('last 24 hours include the current UTC hour and zero-fill gaps',()=>{
  const points=series(data,1,false,'')
  assert.equal(points.length,24)
  assert.equal(points[0].count,3)
  assert.equal(points[1].count,0)
  assert.equal(points.at(-1).count,16)
  assert.equal(sum(points),21)
})
test('daily post totals use UTC midnight and correct range boundaries',()=>{
  const week=series(data,7,false,'a')
  assert.equal(week.length,7)
  assert.equal(week.at(-1).count,7)
  assert.equal(sum(week),17)
  for(const days of [30,90]){
    const points=series(data,days,false,'')
    assert.equal(points.length,days)
    assert.equal(sum(points),49)
  }
})
test('signups are site-wide even with a post selected',()=>{
  assert.equal(sum(series(data,7,true,'a')),1)
})
