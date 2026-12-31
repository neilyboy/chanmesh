import test from 'node:test'
import assert from 'node:assert/strict'
import {scheduleFor} from '../src/providerSchedule.ts'

const now=Date.parse('2026-01-01T00:00:00Z')
const p={Enabled:true,ManualEligible:new Date(now+1800000).toISOString(),Next:new Date(now+3600000).toISOString(),MetadataPause:'0001-01-01T00:00:00Z',Error:''}
test('manual eligibility does not wait for the next automatic check',()=>{
  assert.equal(scheduleFor(p,now,false,false).label,'Wait 30m 00s')
  assert.equal(scheduleFor(p,now+1799999,false,false).blocked,true)
  assert.equal(scheduleFor(p,now+1800000,false,false).blocked,false)
})
test('active refresh, pause, preview and disabled are distinct',()=>{
  assert.match(scheduleFor({...p,MetadataPause:p.Next},now,false,false).detail,/Metadata pause/)
  assert.equal(scheduleFor(p,now,true,false).label,'Refreshing…')
  assert.equal(scheduleFor(p,now,false,true).label,'Preview only')
  assert.equal(scheduleFor({...p,Enabled:false},now,false,false).label,'Disabled')
  assert.match(scheduleFor({...p,Error:'HTTP 522'},now,false,false).detail,/failed check/)
})
