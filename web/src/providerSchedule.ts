export function scheduleFor(p:{Enabled:boolean;ManualEligible:string;Next:string;MetadataPause:string;Error:string},now:number,active:boolean,preview:boolean) {
  if(preview)return {blocked:true,label:'Preview only',detail:'Provider requests are off.'}
  if(!p.Enabled)return {blocked:true,label:'Disabled',detail:'Automatic checks are off.'}
  if(active)return {blocked:true,label:'Refreshing…',detail:'The scheduler is updating this catalog.'}
  const until=Math.max(Date.parse(p.ManualEligible),Date.parse(p.MetadataPause))
  if(!Number.isFinite(until))return {blocked:true,label:'Unavailable',detail:'Reload to check refresh eligibility.'}
  if(until<=now)return {blocked:false,label:'Refresh',detail:'Manual refresh available.'}
  const seconds=Math.ceil((until-now)/1000)
  const remaining=seconds>=3600?Math.floor(seconds/3600)+'h '+Math.floor(seconds%3600/60)+'m':Math.floor(seconds/60)+'m '+String(seconds%60).padStart(2,'0')+'s'
  const why=Date.parse(p.MetadataPause)>now?'Metadata pause':p.Error?'Retry delay after a failed check':'30-minute protection between attempts'
  return {blocked:true,label:'Wait '+remaining,detail:why+'. Manual refresh available '+new Date(until).toLocaleString()+'.'}
}
