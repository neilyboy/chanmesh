import {useEffect,useState} from 'react'
import {ChevronLeft,ChevronRight,ChevronDown,Search,Trophy} from 'lucide-react'
import './games.css'

type Feed={Provider:string;Group:string;Name:string;Title:string;Edition:string;Evidence:string}
type Game={ID:string;Title:string;Start:string;Reason:string;Providers:number;League:string;Feeds:Feed[]}
type Board={Games:Game[];Found:number;Counts:Record<string,number>;Leagues:Record<string,number>;At:string}
const tabs=[['all','All matchups'],['matched','Multiple providers'],['compare','Compare feeds'],['upcoming','Upcoming'],['single','One provider'],['review','Needs review']]
const fmt=(n:number)=>n.toLocaleString('en-US')
const date=(t:string)=>new Date(t).toLocaleString('en-US',{weekday:'short',month:'short',day:'numeric'})
const hour=(t:string)=>new Date(t).toLocaleString('en-US',{hour:'numeric',minute:'2-digit',timeZoneName:'short'})
export default function GameCenter({onSports}:{onSports:()=>void}){
 const [board,show]=useState<Board>()
 const [mode,filter]=useState('all'),[league,choose]=useState(''),[q,search]=useState(''),[open,expand]=useState('')
 const [page,turn]=useState(0),[loading,load]=useState(true),[error,fail]=useState(false),[retry,reload]=useState(0)
 const request=new URLSearchParams({q,mode,league,offset:String(page*50)}).toString()
 useEffect(()=>{
  const controller=new AbortController()
  load(true);fail(false)
  const timer=setTimeout(async()=>{
   try{
    const res=await fetch('/studio/games?'+request,{signal:controller.signal})
    if(!res.ok)throw Error()
    const next:Board=await res.json()
    if(!controller.signal.aborted)show(next)
   }catch{if(!controller.signal.aborted)fail(true)}
   finally{if(!controller.signal.aborted)load(false)}
  },q?160:0)
  return ()=>{clearTimeout(timer);controller.abort()}
 },[request,retry])
 function reset(){turn(0);expand('')}
 function clear(){reset();filter('all');choose('');search('')}
 function move(n:number){turn(n);expand('');window.scrollTo(0,0)}
 return <div className="games">
  <div className="heading"><div><h1>Game Center</h1>
   <p>{board?'Snapshot: '+date(board.At)+' · '+hour(board.At)+' · Next 48 hours and undated listings':'Reading the lineup…'}</p></div>
   <button className="slim" onClick={onSports}><Trophy size={16}/>All sports</button></div>
  <div className="presets">{tabs.map(([id,label])=><button key={id} aria-pressed={mode===id} onClick={()=>{reset();filter(id)}}>{label} · {fmt(board?.Counts[id]||0)}</button>)}</div>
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
      <span><b>{g.Title}</b><small>{g.League} · {g.Reason|| (g.Providers>1?'Same start and opponents':'Scheduled listing')}</small></span>
      <span className={g.Providers>1&&!g.Reason?'gmatch':''}>{g.Providers} provider{g.Providers!==1?'s':''}<small>{g.Feeds.length} feed{g.Feeds.length!==1?'s':''}</small></span>
      {active?<ChevronDown size={17}/>:<ChevronRight size={17}/>}
     </button>
     {active&&<div className="gdetail">
      <b>{g.Reason?'Review only: '+g.Reason:'Broadcast comparison'}</b>
      <p>{g.Reason?'Do not treat these listings as interchangeable.':'Alternate commentary and languages stay separate. No failover or playlist changes.'}</p>
      {g.Feeds.map((f,j)=><div key={j} className="gfeed"><span><b>{f.Provider}</b><small>{f.Group||'Ungrouped'}</small></span><span>{f.Name}{f.Title!==f.Name&&<small>{f.Title}</small>}</span><span>{f.Evidence}<small>{f.Edition||'Edition not labeled'}</small></span></div>)}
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
