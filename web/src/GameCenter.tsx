import {useEffect,useState} from 'react'
import {ChevronLeft,ChevronRight,ChevronDown,Search,Trophy,Radio,Clock,CalendarDays} from 'lucide-react'
import './games.css'

type Feed={Stop:string;Provider:string;Group:string;Name:string;Title:string;Edition:string;Evidence:string}
type Game={Phase:string;ID:string;Title:string;Start:string;Reason:string;Providers:number;League:string;Feeds:Feed[]}
type Health={Name:string;Interval:number;IDs:number;Day:number;TwoDays:number;Attempt:string;Success:string;Through:string;Failed:boolean}
type Board={Stale:boolean;Archived:boolean;Clock:string;Health:Health[];Games:Game[];Found:number;Counts:Record<string,number>;Leagues:Record<string,number>;At:string}
const tabs=[['all','All matchups'],['now','In guide window'],['soon','Next hour'],['matched','Multiple providers'],['compare','Compare feeds'],['upcoming','Upcoming'],['single','One provider'],['review','Needs review']]
const stamp=(v:string)=>v.startsWith('0001')?'Not recorded':new Date(v).toLocaleString()
function phase(g:Game,b:Board){
 if(g.Reason)return g.Reason
 if(g.Phase==='now')return b.Archived?'Scheduled at snapshot':'Within guide window'
 if(g.Phase==='soon')return 'Starts in '+Math.ceil((Date.parse(g.Start)-Date.parse(b.Clock))/60000)+' min'+(b.Archived?' from snapshot':'')
 if(g.Phase==='estimated')return 'Start passed · End unknown'
 return g.Providers>1?'Same start and opponents':'Scheduled listing'
}
const fmt=(n:number)=>n.toLocaleString('en-US')
const date=(t:string)=>new Date(t).toLocaleString('en-US',{weekday:'short',month:'short',day:'numeric'})
const hour=(t:string)=>new Date(t).toLocaleString('en-US',{hour:'numeric',minute:'2-digit',timeZoneName:'short'})
const shelves=[
 {id:'now',name:'Live Now',icon:Radio,help:'Games inside an active guide window. Listings drop out when guide coverage ends.'},
 {id:'soon',name:'Starting Soon',icon:Clock,help:'Starts in the next 60 minutes, including starts after midnight.'},
 {id:'today',name:'Today’s Games',icon:CalendarDays,help:'Underway now or starting before local midnight. Finished games drop out.'}
]
const zone=Intl.DateTimeFormat().resolvedOptions().timeZone||'America/Chicago'
export function SportsShelves({active,choose,revision}:{active:string|boolean;choose:(id:string)=>void;revision:number}){
 const [counts,set]=useState<Record<string,number>>()
 useEffect(()=>{
  let ac:AbortController|undefined
  async function tick(){
   if(document.hidden)return
   ac?.abort()
   const controller=ac=new AbortController()
   try{
    const res=await fetch('/studio/games?'+new URLSearchParams({mode:'summary',zone}),{signal:controller.signal})
    if(!res.ok)throw Error()
    const body=await res.json()
    if(!controller.signal.aborted)set(body)
   }catch{if(!controller.signal.aborted)set(undefined)}
  }
  void tick()
  const timer=window.setInterval(tick,30000)
  document.addEventListener('visibilitychange',tick)
  return ()=>{ac?.abort();window.clearInterval(timer);document.removeEventListener('visibilitychange',tick)}
 },[revision])
 return <div className="sportsShelves"><h2>Sports</h2>{shelves.map(({id,name,icon:Icon,help})=><button key={id} title={help} className="rail" aria-pressed={active===id} onClick={()=>choose(id)}><Icon/>{name}<small>{counts?fmt(counts[id]||0):'…'}</small></button>)}</div>
}
export default function GameCenter({onSports,shelf,revision}:{onSports:()=>void;shelf:string;revision:number}){
 const category=shelves.find(s=>s.id===shelf)
 const [board,show]=useState<Board>()
 const [mode,filter]=useState('all'),[league,choose]=useState(''),[q,search]=useState(''),[open,expand]=useState('')
 const [page,turn]=useState(0),[loading,load]=useState(true),[error,fail]=useState(false),[retry,reload]=useState(0)
 const [clock,setClock]=useState('auto')
 const [windowFilter,setWindow]=useState(''),[provider,setProvider]=useState(''),[evidence,setEvidence]=useState('')
 const request=new URLSearchParams({q,mode,league,clock,shelf,zone,window:windowFilter,provider,evidence,offset:String(page*50)}).toString()
 useEffect(()=>{
  if(board?.Archived)return
  const tick=()=>{if(!document.hidden)reload(n=>n+1)}
  const timer=window.setInterval(tick,category?30000:60000)
  document.addEventListener('visibilitychange',tick)
  return ()=>{window.clearInterval(timer);document.removeEventListener('visibilitychange',tick)}
 },[board?.Archived,category])
 useEffect(()=>{
  const controller=new AbortController()
  load(true);fail(false)
  const timer=setTimeout(async()=>{
   try{
    const res=await fetch('/studio/games?'+request,{signal:controller.signal})
    if(!res.ok)throw Error()
    const next:Board=await res.json()
    if(!controller.signal.aborted){
     if(page>0&&page*50>=next.Found){turn(Math.max(0,Math.ceil(next.Found/50)-1));expand('');return}
     show(next)
    }
   }catch{if(!controller.signal.aborted)fail(true)}
   finally{if(!controller.signal.aborted)load(false)}
  },q?160:0)
  return ()=>{clearTimeout(timer);controller.abort()}
 },[request,retry,revision])
 function reset(){turn(0);expand('')}
 function clear(){reset();setWindow('');setProvider('');setEvidence('');filter('all');choose('');search('')}
 function move(n:number){turn(n);expand('');window.scrollTo(0,0)}
 return <div className="games">
  <div className="heading"><div><h1>{category?.name||'Game Center'}</h1>
   <p>{category?.help||(board?'Saved catalog: '+stamp(board.At)+' · 48-hour window plus undated matchups':'Reading the lineup…')}</p></div>
   <button className="slim" onClick={onSports}><Trophy size={16}/>All sports</button></div>
  {board&&<>
   <div className="gameclock">
    <div><b>{board.Archived?'Snapshot replay':'Current clock'} · {stamp(board.Clock)}</b>
     <p>{category?zone+' · Updates every 30 seconds · Catalog: '+stamp(board.At):board.Archived?'Times are relative to the saved catalog, not today.':'Rechecks saved schedules every minute while visible. No provider requests.'} Schedule only, not verified playback.</p>
    </div>
    {!category&&<button onClick={()=>{setClock(board.Archived?'current':'snapshot');reset();filter('all')}}>{board.Archived?'Use current time':'Replay snapshot'}</button>}
   </div>
   {board.Stale&&<p className="held">The saved catalog is outside the freshness window. Recent schedule changes may be missing.</p>}
   <details className="guidehealth"><summary>Provider guide coverage · {board.Health?.length||0} providers</summary>
    <p>Saved XMLTV IDs with listings extending beyond 24 and 48 hours from the snapshot. These counts do not guarantee continuous coverage.</p>
    {board.Health?.map((h,j)=><div className="guideprovider" key={j}>
     <div><b>{h.Name}</b><small>Catalog interval: {h.Interval||'Unknown'} min · {fmt(h.IDs)} guide IDs</small></div>
     <div>{fmt(h.Day)} past 24h · {fmt(h.TwoDays)} past 48h<small>Furthest listing ends: {stamp(h.Through)}</small></div>
     <div className={h.Failed?'held':''}>{h.Failed?'Guide error · ':''}Last attempt: {stamp(h.Attempt)}<small>Last success: {stamp(h.Success)}</small></div>
    </div>)}
   </details>
  </>}
  <div className="sportfilters">
   {!category&&<select aria-label="Game window" value={windowFilter} onChange={e=>{reset();setWindow(e.target.value);if(mode==='review')filter('all')}}>
    <option value="">All times & undated</option><option value="timed">Timed · no review cases</option>
    {[3,6,12,24].map(n=><option key={n} value={n}>Underway + next {n} hours</option>)}
   </select>}
   <select aria-label="Game provider" value={provider} onChange={e=>{reset();setProvider(e.target.value)}}><option value="">Any provider</option>{board?.Health?.map((h,i)=><option key={i}>{h.Name}</option>)}</select>
   <select aria-label="Timing source" value={evidence} onChange={e=>{reset();setEvidence(e.target.value)}}><option value="">All timing sources</option><option value="guide">Has guide feed</option><option value="label">Has label-based feed</option></select>
   <button className="sportReset" onClick={clear}>Reset filters</button>
  </div>
  {(provider||evidence)&&<p className="ghelp">Matching games keep all available feeds for comparison.</p>}
  <div className="presets">{tabs.filter(([id])=>!category||['all','matched','compare','single'].includes(id)||shelf==='today'&&['now','soon','upcoming'].includes(id)).map(([id,label])=><button key={id} aria-pressed={mode===id} onClick={()=>{reset();if(id==='review')setWindow('');filter(id)}}>{label} · {fmt(board?.Counts[id]||0)}</button>)}</div>
  <p className="ghelp">{mode==='review'?'These feeds need a schedule or identity check. Similar names alone do not confirm the same game.':'Compare listings by opponents, competition and start time. Provider counts are not verified backups. Expand a row to see each broadcast.'}</p>
  <section className="table">
   <div className="tools"><label><Search size={17}/><input type="search" aria-label="Search games" placeholder="Team, matchup or provider" value={q} onChange={e=>{reset();search(e.target.value)}}/></label>
    <label className="filter"><select aria-label="Competition" value={league} onChange={e=>{reset();choose(e.target.value)}}>
     <option value="">All competitions</option>
     {league&&!board?.Leagues[league]&&<option value={league}>{league} (0)</option>}
     {Object.keys(board?.Leagues||{}).sort().map(k=><option key={k} value={k}>{k} ({fmt(board!.Leagues[k])})</option>)}
    </select></label>
    <span className="found" aria-live="polite">{loading?'Updating…':fmt(board?.Found||0)+' results'}</span></div>
   {error?<div role="alert">Could not load matchups. <button onClick={()=>reload(retry+1)}>Retry</button></div>:<div aria-busy={loading}>
   {board?.Games.map(g=>{
    const timed=!g.Start.startsWith('0001'),active=open===g.ID
    return <div key={g.ID} className="game">
     <button className="gamehead" aria-expanded={active} onClick={()=>expand(active?'':g.ID)}>
      <span>{timed?hour(g.Start):'Time unknown'}<small>{timed?date(g.Start):'Check listings'}</small></span>
      <span><b>{g.Title}</b><small>{g.League} · {phase(g,board)}</small></span>
      <span className={g.Providers>1&&!g.Reason?'gmatch':''}>{g.Providers} provider{g.Providers!==1?'s':''}<small>{g.Feeds.length} feed{g.Feeds.length!==1?'s':''}</small></span>
      {active?<ChevronDown size={17}/>:<ChevronRight size={17}/>}
     </button>
     {active&&<div className="gdetail">
      <b>{g.Reason?'Review only: '+g.Reason:'Broadcast comparison'}</b>
      <p>{g.Reason?'Do not treat these listings as interchangeable.':'Alternate commentary and languages stay separate. No failover or playlist changes.'}</p>
      {g.Feeds.map((f,j)=><div key={j} className="gfeed"><span><b>{f.Provider}</b><small>{f.Group||'Ungrouped'}</small></span><span>{f.Name}{f.Title!==f.Name&&<small>{f.Title}</small>}</span><span>{f.Evidence}{f.Evidence==='Guide'?' · Ends '+hour(f.Stop):''}<small>{f.Edition||'Edition not labeled'}</small></span></div>)}
     </div>}
    </div>
   })}
   {!loading&&!board?.Found&&<div className="empty"><b>No matching games</b><p>Try another competition or browse the original sports feeds.</p><button onClick={clear}>Clear filters</button></div>}
   </div>}
   <footer><span>{board?.Found?fmt(page*50+1)+'–'+fmt(page*50+board.Games.length)+' of '+fmt(board.Found):'0 results'}</span>
    <button disabled={!page||loading} onClick={()=>move(page-1)}><ChevronLeft/>Previous</button>
    <button disabled={loading||(page+1)*50>=(board?.Found||0)} onClick={()=>move(page+1)}>Next<ChevronRight/></button></footer>
  </section>
 </div>
}
