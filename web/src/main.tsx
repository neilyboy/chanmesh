import Workspace from './Workspace'
import { Fragment, Suspense, lazy, useEffect, useId, useRef, useState } from 'react'
import { createRoot } from 'react-dom/client'
import type { FormEvent, ReactNode } from 'react'
import { Activity, ArrowRight, Bell, Boxes, EyeOff, Film, Inbox, ChevronLeft, ChevronRight, CircleCheck, Globe2, Layers, ListFilter, Monitor, Plus, RadioTower, RefreshCw, Search, Server, Settings2, ShieldCheck, Split, Tv, X } from 'lucide-react'
import './style.css'
import {scheduleFor} from './providerSchedule'
import {LogOut,Moon,Sun} from 'lucide-react'
import {signInAgain,signOut} from './session'
import {useTheme} from './theme'

const EmojiPicker = lazy(()=>import('./EmojiPicker'))

type Provider = {SettingsSaved:string;ManualEligible:string;LastAttempt:string;AwaitingCatalog:boolean;AccountChecked:string;LastGuideAttempt:string;LastGuideSuccess:string;GuideEligible:string;MetadataPause:string;GuideFailures:number;PauseReason:string;ID:string;Name:string;Kind:string;Origin:string;Enabled:boolean;HasEPG:boolean;Error:string;GuideError:string;Priority:number;RefreshMinutes:number;MaxConnections:number;Streams:number;GuideChannels:number;Active:number;AccountMax:number;AccountStatus:string;AccountTrial:boolean;Expiry:number;LastSuccess:string;Next:string}
type Category = {Key:string;Name:string;Override:string;Number:number;Order:number;Hidden:boolean;Dynamic:boolean;FirstSeen:string;LastSeen:string}
type Source = {Evidence:string;ID:string;Provider:string;Name:string;Group:string;TVG:string;Match:string;Placement:string}
type HiddenSource = {ID:string;Provider:string;Name:string;Group:string;Reason:string;Detail:string;Canonical:string;Channel:number}
type LineupRule = {Kind:string;Pattern:string;Decision:string;Category:string}
type Channel = {Now:string;Next:string;ID:number;Name:string;Sources:Source[];Categories:string[];Programmes:number;Hidden:boolean;CanMove:boolean;Order:number}
type Review = {ID:string;Provider:string;Group:string;Reason:string;Count:number;English:number;NonEnglish:number}
type ReviewSource = {ID:string;Name:string;Provider:string;Group:string;Language:string;Reason:string;Logo:string;Canonical:string;Programmes:string[]|null;Backup:boolean;CanAssign:boolean}
type ReviewSources = Page<ReviewSource> & {cataloged:number;backups:number}
type Config = {PublicURL:string;NtfyURL:string;ZIP:string;Market:string;GuideDays:number;IncludeSpanish:boolean;SportsSubgroups:boolean;Include247:boolean}
type Device = {Name:string;Username:string;Categories:string[]|null;IncludeAdult:boolean;IncludeIdleEventSlots:boolean;VOD:{Hidden:string[]|null};Playback:{MaxStreams:number;Quality:string;NormalizeTimestamps:boolean};ActiveStreams:number}
type VODCategory = {Key:string;Name:string;Series:boolean}
type Secret = {username:string;password:string}
type Subscription = {Start:string;Expiry:string;Suspended:boolean;Notes:string}
type Account = Subscription & {Username:string;Name:string;Status:string;DaysLeft:number|null;MaxStreams:number;ActiveStreams:number;LiveStreams:number;VODStreams:number;LastSeen:string|null;IP:string;Watching:{Kind:string;Title:string;Provider:string;Count:number}[]}
type Accounts = {accounts:Account[];providers:Record<string,number>}
type CategoryAlias = {Source:string;Name:string;Target:string}
type CategoryMerge = {Sources:string[];Target:string;Name?:string}
type State = {shared:number;revision:number;unseen:number;providers:Provider[];channels:number;sources:number;review:number;epg:number;categories:Category[];categoryCounts:Record<string,number>;categoryAliases:CategoryAlias[]|null;categoryMergeSuggestions:CategoryMerge[];settings:Config;devices:Device[];alerts:{Time:string;Text:string}[]|null;rules:Record<string,string>;ruleLabels:Record<string,string>;lineupRules:LineupRule[]|null;market:string;markets:string[];ntfy:boolean;base:string;vodCategories:VODCategory[]}
type Page<T> = {items:T[];total:number}
const navHeadings:Record<string,string>={dashboard:'STREAMING',discovery:'LINEUP',devices:'SYSTEM'}

const nav = [
  {id:'dashboard', name:'Operations',icon:Activity}, {id:'providers',name:'Providers',icon:Server},
  {id:'discovery',name:'Guide inbox',icon:Inbox}, {id:'channels',name:'Channels',icon:Tv}, {id:'review',name:'Review queue',icon:ListFilter},
  {id:'hidden',name:'Hidden',icon:EyeOff},
  {id:'library',name:'Movies & series',icon:Film},
  {id:'categories',name:'Categories',icon:Layers}, {id:'locals',name:'Locals',icon:Globe2},
  {id:'devices',name:'Users & devices',icon:Monitor}, {id:'settings',name:'Settings',icon:Settings2},
  {id:'alerts',name:'Activity',icon:Bell},
] as const
type Section = typeof nav[number]['id']
const fmt = new Intl.NumberFormat()
const stamp = (date:string) => date.startsWith('0001') ? 'Not yet' : new Date(date).toLocaleString()
const nameOf = (c:Category) => c.Override || c.Name
const recently = (date:string) => Date.now() - new Date(date).getTime() < 86400000

class RequestError extends Error {
  constructor(message:string, readonly status:number) {super(message)}
}

async function request<T>(path:string, method='GET', body:unknown={}) {
  const res = await fetch('/api/'+path, method==='GET' ? undefined : {method,headers:{'Content-Type':'application/json'},body:JSON.stringify(body)})
  // The session ended (or the password changed elsewhere): go back to sign-in, then return here.
  if (res.status===401) {signInAgain();throw new RequestError('Your session ended. Taking you to sign in…',401)}
  if (!res.ok) throw new RequestError((await res.json().catch(()=>({}))).error || 'Request failed',res.status)
  return await res.json() as T
}

async function applyChange(path:string,method:string,body:unknown) {
  const {job}=await request<{job?:string}>(path,method,body)
  if(!job)return true
  while(true) {
    await new Promise(resolve=>setTimeout(resolve,500))
    const result=await request<{Done:boolean;Missing:boolean;Error:string}>('jobs/'+job)
    if(result.Error)throw new Error(result.Error)
    if(result.Done)return !result.Missing
  }
}

function Pill({children,tone='neutral'}:{children:ReactNode;tone?:string}) {
  return <span className={'pill '+tone}>{children}</span>
}

function Empty({icon:Icon=Boxes,title,children}:{icon?:typeof Boxes;title:string;children:ReactNode}) {
  return <div className="empty"><Icon size={25}/><h3>{title}</h3><p>{children}</p></div>
}

function Card({title,caption,action,children}:{title:string;caption?:string;action?:ReactNode;children:ReactNode}) {
  return <section className="panel"><header className="panel-head"><div><h2>{title}</h2>{caption && <p>{caption}</p>}</div>{action}</header>{children}</section>
}

function Field({label,hint,children}:{label:string;hint?:string;children:ReactNode}) {
  return <label className="field"><span>{label}</span>{children}{hint&&<small>{hint}</small>}</label>
}

function arrayPage<T>():Page<T> {return {items:[],total:0}}

function App() {
  const [dark,setDark]=useTheme()
  const [data,setData]=useState<State>()
  const [section,setSection]=useState<Section>(()=>nav.find(n=>n.id===location.hash.slice(1).split('?')[0])?.id || 'dashboard')
  const [notice,setNotice]=useState('')
  const [problem,setProblem]=useState('')
  const [live,setLive]=useState(false)
  const generation=useRef(0)
  const reload=async()=>{
    const current=++generation.current
    const snapshot=await request<State>('state')
    if(current===generation.current)setData(snapshot)
  }
  useEffect(()=>{
    reload().catch(e=>setProblem(e.message))
    const es=new EventSource('/api/events')
    es.onopen=()=>setLive(true)
    es.onerror=()=>setLive(false)
    let pending=0
    es.onmessage=()=>{clearTimeout(pending);pending=window.setTimeout(()=>reload().catch(e=>setProblem(e.message)),160)}
    const onHash=()=>setSection(nav.find(n=>n.id===location.hash.slice(1).split('?')[0])?.id || 'dashboard')
    window.addEventListener('hashchange',onHash)
    return ()=>{clearTimeout(pending);es.close();window.removeEventListener('hashchange',onHash)}
  },[])
  const go=(next:Section)=>{location.hash=next;setSection(next)}
  const run=async<T,>(path:string,method:string,body?:unknown,message='Changes saved')=>{
    setProblem('')
    setNotice('')
    try {
      const result=await request<T>(path,method,body)
      setNotice(message)
      await reload().catch(()=>setProblem('Change saved. Reload the page to see current data.'))
      return result
    } catch(e) {setProblem((e as Error).message);return undefined}
  }
  const change:Change=async(path,method,body,message)=>{
    setProblem('')
    try {
      const saved=await applyChange(path,method,body)
      if(saved)setNotice(message)
      void reload().catch(e=>setProblem(e.message))
      return true
    } catch(e) {setProblem((e as Error).message);return false}
  }
  useEffect(()=>{if(!notice)return; const t=setTimeout(()=>setNotice(''),4500);return()=>clearTimeout(t)},[notice])
  const title=nav.find(n=>n.id===section)?.name
  return <div className="shell">
    <aside className="rail">
      <a href="#dashboard" className="brand"><img src="/mesh.svg" width="42" height="42" alt=""/><span>Chan<span className="brand-accent">Mesh</span><small>LINEUP &amp; STREAMS</small></span></a>
      <Workspace page="ChanMesh"/>
      <nav><a href="/studio.html"><Layers size={17}/>Guide Studio</a></nav>
      <nav>{nav.map(({id,name,icon:Icon})=><div key={id}>{navHeadings[id]&&<div className="nav-group secondary">{navHeadings[id]}</div>}<a className={section===id?'active':''} href={'#'+id} aria-current={section===id?'page':undefined}><Icon size={17}/><span>{name}</span>{id==='discovery'&&!!data?.unseen&&<small>{fmt.format(data.unseen)}</small>}{id==='review'&&!!data?.review&&<small>{fmt.format(data.review)}</small>}</a></div>)}</nav>
      <div className="rail-bottom"><span className={'dot '+(live?'':'offline')}/><div>{live?'Live connection':'Connecting'}<small>Self-hosted workspace</small></div><button className="icon rail-out" aria-label="Sign out" title="Sign out" onClick={signOut}><LogOut size={16}/></button></div>
    </aside>
    <main className="workspace">
      <div className="top"><span><span className="crumb">Workspace <ChevronRight size={13}/></span><b>{title}</b></span><div className="top-actions"><Pill tone={live?'green':'neutral'}><span className="dot"/>{live?'Live updates':'Reconnecting'}</Pill><button className="icon" aria-label={dark?'Switch to light theme':'Switch to dark theme'} title={dark?'Light theme':'Dark theme'} onClick={()=>setDark(!dark)}>{dark?<Sun size={18}/>:<Moon size={18}/>}</button><button className="icon top-out" aria-label="Sign out" title="Sign out" onClick={signOut}><LogOut size={18}/></button></div></div>
      <div className="content">
        {data && 'preview' in data && data.preview===true && <div className="banner warn">Preview · Changes stay in this copy. Provider sync, playback and notifications are off.</div>}
        {problem&&<div className="banner error" role="alert">{problem}<button title="Dismiss error" className="icon" onClick={()=>setProblem('')}><X size={17}/></button></div>}
        {!data?<Empty icon={Activity} title="Connecting to ChanMesh">Loading your workspace…</Empty>:<>
          {section==='dashboard'&&<Dashboard data={data} go={go} run={run}/>}
          {section==='library'&&<Library data={data}/>}
          {section==='providers'&&<Providers data={data} run={run} reload={reload}/>}
          {section==='discovery'&&<Discovery data={data} run={run}/>}
          {section==='channels'&&<Channels key="channels" data={data} run={run} fail={setProblem}/>}
          {section==='hidden'&&<Hidden data={data} run={run} fail={setProblem}/>}
          {section==='review'&&<Reviews data={data} run={run} fail={setProblem} change={change}/>}
          {section==='categories'&&<Categories data={data} fail={setProblem} change={change}/>}
          {section==='locals'&&<><ConfigForm data={data} run={run} locals/><Channels key="locals" data={data} run={run} fail={setProblem} locals/></>}
          {section==='devices'&&<Devices data={data} run={run}/>}
          {section==='settings'&&<><ConfigForm data={data} run={run}/><ConfigForm data={data} run={run} locals/></>}
          {section==='alerts'&&<ActivityCenter data={data}/>}
        </>}
      </div>
      {notice&&<div className="toast" role="status"><CircleCheck size={19}/>{notice}</div>}
    </main>
  </div>
}

type Run = <T=unknown>(path:string,method:string,body?:unknown,message?:string)=>Promise<T|undefined>
type Change = (path:string,method:string,body:unknown,message:string)=>Promise<boolean>
type View = {data:State;run:Run}

function Heading({title,detail,action}:{title:string;detail:string;action?:ReactNode}) {
  return <header className="heading"><div><h1>{title}</h1><p>{detail}</p></div>{action}</header>
}

type Sample={At:string;Clients:number;Feeds:number;Shared:number}
type Load={Used:number;Limit:number;Draining:boolean;Pending:boolean;Observed:number;RecentFailures:number;Stalls:number}
type Ops=Sample & {Refreshing?:string;Mode:string;Disabled:boolean;Loads:Record<string,Load>;History:Sample[]|null
  Sessions:{Name:string;ID:number;Provider:string;Users:string[]|null;Since:string;Last:string;Height:number;Bitrate:number;Gaps:number;Switches:number;SourceGaps:number;SourceFailures:number;SourceStalls:number;Pinned:boolean;TimeoutMS:number}[]|null
  Incidents:{At:string;Channel:string;Provider:string;Reason:string;ChannelID:number;DurationMS:number}[]|null}

function useOperations(data:State){
  const [ops,set]=useState<Ops>()
  const [error,fail]=useState('')
  useEffect(()=>{
    let stopped=false,timer=0
    const poll=async()=>{
      try{
        const next=await request<Ops>('operations')
        if(!stopped){set(next);fail('')}
      }catch(e){if(!stopped)fail((e as Error).message)}
      if(!stopped)timer=window.setTimeout(poll,5000)
    }
    void poll()
    return ()=>{stopped=true;clearTimeout(timer)}
  },[data])
  return {ops,error}
}

function Traffic({ops}:{ops:Ops}){
  const [minutes,range]=useState(15)
  const [hover,focus]=useState<number>()
  const end=Date.parse(ops.At),span=minutes*60000
  const samples=[...(ops.History||[]),ops].filter(x=>end-Date.parse(x.At)<=span)
  const peak=Math.max(2,...samples.flatMap(x=>[x.Clients,x.Feeds]))
  const pos=(s:Sample)=>1000*(1-(end-Date.parse(s.At))/span)
  const read=hover===undefined?ops:samples.reduce((a,b)=>Math.abs(pos(a)-hover)<Math.abs(pos(b)-hover)?a:b)
  return <Card title="Live traffic" caption="Player connections and upstream feeds" action={<select aria-label="Traffic window" value={minutes} onChange={e=>range(Number(e.target.value))}>{[5,15,60].map(n=><option key={n} value={n}>{n} min</option>)}</select>}>
    <div className="plot">
      <div className="legend"><span>Players <b>{read.Clients}</b></span><span>Feeds <b>{read.Feeds}</b></span><time>{new Date(read.At).toLocaleTimeString()}</time></div>
      <div className="graph"><small>{peak}</small><svg viewBox="0 0 1000 132" preserveAspectRatio="none" role="img" aria-label="Live connections over time" onPointerMove={e=>{const r=e.currentTarget.getBoundingClientRect();focus(1000*(e.clientX-r.left)/r.width)}} onPointerLeave={()=>focus(undefined)}>
        {[6,66,126].map(t=><path key={t} d={'M0 '+t+'H1000'} stroke="var(--border)" strokeDasharray="5 5"/>)}
        {(['Clients','Feeds'] as const).map((k,i)=><polyline key={k} points={samples.map(s=>pos(s)+','+(126-120*s[k]/peak)).join(' ')} fill="none" stroke={i?'#8fbaff':'var(--green)'} strokeWidth="2.5" strokeDasharray={i?'6 4':undefined} vectorEffect="non-scaling-stroke"/>)}
        {hover!==undefined&&<path d={'M'+pos(read)+' 0V132'} stroke="currentColor"/>}
      </svg>{samples.length<2&&<span>Collecting the first 10-second sample…</span>}</div>
      <div className="axis"><span>{minutes} min ago</span><span>Now</span></div>
    </div>
  </Card>
}

type LibraryRow={Name:string;Year:number;Genre:string;Series:boolean;Providers:string[];Files:number;CachedFiles:number;Episodes:number;AlternateEpisodes:number;NumberingGaps:number}
type LibraryPage={Items:LibraryRow[];Movies:number;Series:number;Single:number;Multi:number;Total:number;Preview:boolean}
function Library({data}:{data:State}){
  const [filters,set]=useState({q:'',provider:'',kind:'',coverage:''})
  const [page,setPage]=useState(0)
  const [revision,refresh]=useState(0)
  const [result,show]=useState<LibraryPage>()
  const [err,fail]=useState('')
  const change=(key:keyof typeof filters,value:string)=>{set({...filters,[key]:value});setPage(0)}
  useEffect(()=>{
    let active=true
    fail('');show(undefined)
    const timer=setTimeout(()=>request<LibraryPage>('library?'+new URLSearchParams({...filters,offset:String(page*50)})).then(x=>{if(active)show(x)}).catch(e=>{if(active)fail(e.message)}),180)
    return()=>{active=false;clearTimeout(timer)}
  },[filters,page,revision])
  const names=new Map(data.providers.map(p=>[p.ID,p.Name]))
  return <>
    <Heading title="Movies & series" detail="One library across Xtream providers. Counts reflect listings, not tested streams." action={<button className="ghost" onClick={()=>refresh(x=>x+1)}><RefreshCw size={15}/> Read cache</button>}/>
    {err&&<div role="alert" className="banner error">{err}</div>}
    {result&&!result.Preview&&<div className="stats">{Object.entries({'Movies':result.Movies,'Series':result.Series,'Multiple providers':result.Multi,'One provider':result.Single}).map(([label,n])=><div className="panel metric" key={label}>{label}<strong>{fmt.format(n)}</strong></div>)}</div>}
    <Card title="Title coverage" caption="Newest provider additions first. Search and provider filters update the counts. Episode totals use cached seasons only.">
      <div className="toolbar">
        <label className="search"><Search size={16}/><input aria-label="Search library" placeholder="Title or genre" value={filters.q} onChange={e=>change('q',e.target.value)}/></label>
        <select aria-label="Media type" value={filters.kind} onChange={e=>change('kind',e.target.value)}><option value="">All titles</option><option value="movie">Movies</option><option value="series">Series</option></select>
        <select aria-label="Provider" value={filters.provider} onChange={e=>change('provider',e.target.value)}><option value="">All providers</option>{data.providers.filter(p=>p.Kind==='xtream'&&p.Enabled).map(p=><option key={p.ID} value={p.ID}>{p.Name}</option>)}</select>
        <select aria-label="Provider coverage" value={filters.coverage} onChange={e=>change('coverage',e.target.value)}><option value="">All coverage</option><option value="multi">Multiple providers</option><option value="single">One provider</option></select>
      </div>
      {!result&&!err&&<div className="line" role="status">Reading local library…</div>}
      {result?.Preview?<Empty title="VOD imports are off in preview">This snapshot contains live TV only. No provider requests are made. The active server builds its movie and series library in memory.</Empty>:result&&<>
        {!result.Total&&<Empty title="No cached matches">Check the filters or wait for the next scheduled catalog import. Reading the cache never triggers a provider sync.</Empty>}
        {result.Items.map((t,i)=><div key={i} className="line provider-line">
          <div className="grow"><b>{t.Name} {t.Year>0&&'('+t.Year+')'}</b><small>{t.Series?'Series':'Movie'} · {t.Genre} · {t.Providers.map(id=>names.get(id)||'Former provider').join(', ')}</small>
          {t.Series&&<small>{!t.CachedFiles?'Episode coverage unknown until opened in a player':(t.CachedFiles<t.Files?'Partial cache · ':'')+t.AlternateEpisodes+' of '+t.Episodes+' cached episodes on multiple providers'+(t.NumberingGaps?' · '+t.NumberingGaps+' possible numbering gaps':'')}</small>}</div>
          <Pill tone={t.Providers.length>1?'green':'neutral'}>{t.Providers.length>1?t.Providers.length+' providers':'Single provider'}</Pill>
        </div>)}
        <Pager page={page} setPage={setPage} total={result.Total}/>
      </>}
    </Card>
  </>
}

function Dashboard({data,go,run}:View & {go:(s:Section)=>void}) {
  const {ops,error}=useOperations(data)
  const [filter,setFilter]=useState('')
  const [busy,setBusy]=useState(false)
  const [more,expand]=useState(false)
  const provider=(id:string)=>data.providers.find(p=>p.ID===id)?.Name||(id?'Removed provider':'Reconnecting')
  const active=data.providers.filter(p=>p.Enabled)
  const free=active.reduce((n,p)=>{const l=ops?.Loads[p.ID];return n+(l&&!l.Draining?Math.max(0,l.Limit-l.Used):0)},0)
  const incidents=ops?.Incidents||[]
  const repeat=new Map<string,number>()
  for(const i of incidents){const k=i.ChannelID+':'+i.Provider;repeat.set(k,(repeat.get(k)||0)+1)}
  const issues=active.filter(p=>p.Error||p.GuideError||p.AwaitingCatalog||ops?.Loads[p.ID]?.Pending||p.Expiry>0&&p.Expiry*1000<Date.now()+604800000)
  const matching=(ops?.Sessions||[]).filter(s=>[s.Name,provider(s.Provider),...s.Users||[]].join(' ').toLowerCase().includes(filter.trim().toLowerCase()))
  const metrics=[
    ['Player connections',ops?.Clients,'TVs and apps watching now'],
    ['Upstream feeds',ops?.Feeds,'Provider streams in use'],
    ['Shared connections',ops?.Shared,'Viewers sharing a stream'],
    ['Available slots',free,'Provider streams still free']
  ] as const
  return <>
    <Heading title="Operations" detail={fmt.format(data.channels)+' channels · '+fmt.format(data.sources)+' sources · '+data.devices.length+' accounts'} action={<button className="primary" onClick={()=>go('providers')}><Server size={16}/> Providers <ArrowRight size={15}/></button>}/>
    {error&&<div role="alert" className="banner error">Monitor is stale: {error}</div>}
    {ops?.Disabled&&<div className="line warn">Playback disabled on this server</div>}
    {(!!data.unseen||!!data.review||!!issues.length||!active.length)&&<div className="ops-alert">
      {!active.length&&<button onClick={()=>go('providers')}>Connect or enable a provider <ArrowRight size={14}/></button>}
      {!!issues.length&&<button onClick={()=>go('providers')}>Provider issues: {issues.length} <ArrowRight size={14}/></button>}
      {!!data.unseen&&<button onClick={()=>go('discovery')}>New or changed groups: {data.unseen} <ArrowRight size={14}/></button>}
      {!!data.review&&<button onClick={()=>go('review')}>{fmt.format(data.review)} groups to review <ArrowRight size={14}/></button>}
    </div>}
    <div className="stats">{metrics.map(([label,value,desc])=><div className="panel metric" key={label}><span>{label}</span><strong>{!ops||ops.Disabled?'–':value}</strong><small>{desc}</small></div>)}</div>
    <Card title="Lineup coverage" caption="All catalog rows, before device filters. Matching is not a playback test." action={<a className="ghost" href="#channels?quality=conflict">Inspect guide conflicts <ArrowRight size={14}/></a>}>
      <div className="cm-strip">
        <a href="#providers"><strong>{active.length} / {data.providers.length}</strong>Providers enabled</a>
        <a href="#channels?quality=shared"><strong>{fmt.format(data.shared||0)}</strong>Multiple providers</a>
        <a href="#channels?quality=exclusive"><strong>{fmt.format(data.channels-(data.shared||0))}</strong>One provider</a>
        <a href="#channels?quality=missing"><strong>{fmt.format(data.channels-data.epg)}</strong>Missing listings</a>
      </div>
    </Card>
    <div className="dash-grid ops-grid">
      {ops&&!ops.Disabled?<Traffic ops={ops}/>:<Card title="Live traffic"><Empty icon={Activity} title={ops?'Playback disabled':'Waiting for monitor'}>Live traffic requires the playback engine.</Empty></Card>}
      <Card title="Provider capacity" caption="Streams in use out of each provider's limit" action={<button className="ghost" onClick={()=>go('providers')}>Manage</button>}>
        <div className="capacity">{data.providers.map(p=>{
          const load=ops?.Loads[p.ID]
          return <div className="line" key={p.ID}><div className="grow"><b>{p.Name}</b>
            {load&&!ops?.Disabled&&<small>{load.Observed?load.Observed+' feeds observed · '+load.RecentFailures+' failed in 24h · '+load.Stalls+' recorded stalls':'Awaiting playback history'}</small>}
            <progress aria-label={p.Name+' capacity'} value={load?.Used||0} max={load?.Limit||1}/></div>
            {load?.Draining?<Pill tone="amber">Draining</Pill>:<Health p={p}/>}
            <b>{load?load.Used+' / '+load.Limit:'–'}</b></div>
        })}{!data.providers.length&&<Empty icon={Server} title="No providers">Add an Xtream or M3U source.</Empty>}</div>
      </Card>
    </div>
    <Card title="On air" caption="One row per live channel. HLS leases may linger briefly." action={<input className="ops-filter" type="search" value={filter} onChange={e=>setFilter(e.target.value)} placeholder="Channel, provider, user" aria-label="Filter feeds"/>}>
      {matching.map(s=><div key={s.ID} className="line feed"><RadioTower size={17}/><div className="grow"><b>{s.Name}</b><small>{provider(s.Provider)} · {s.Height?s.Height+'p':'Quality pending'} {s.Bitrate>0?' · '+(s.Bitrate/1e6).toFixed(1)+' Mbps':''}</small></div>
        <div>{s.Users?.join(', ')||'No active player'}<small>{s.Since.startsWith('0001')?'Waiting for data':'Since '+new Date(s.Since).toLocaleTimeString()}</small></div>
        <Pill tone={s.Since.startsWith('0001')||Date.parse(ops!.At)-Date.parse(s.Last)>=3000?'amber':'green'}>{s.Since.startsWith('0001')?'Waiting for feed':Date.parse(ops!.At)-Date.parse(s.Last)>=3000?'Upstream gap':'Receiving'}</Pill>
        <button className="ghost" onClick={()=>go('devices')}>Accounts</button>
        <details style={{flexBasis:'100%',fontSize:13}}>
          <summary style={{cursor:'pointer'}}>Playback health · {s.Last.startsWith('0001')?'No packets yet':'Last packet '+(Math.max(0,Date.parse(ops!.At)-Date.parse(s.Last))/1000).toFixed(1)+'s ago'} · {s.Gaps} recovered gaps · {s.Switches} handoffs</summary>
          <small>{s.Pinned?'Pinned source':'Automatic routing'}{s.TimeoutMS>0?' · Silence timeout '+s.TimeoutMS/1000+'s':''} · {s.Users?.length||0} connected</small>
          {!s.Since.startsWith('0001')&&<small>Current source history: {s.SourceGaps} recovered gaps, {s.SourceFailures} failures including {s.SourceStalls} timeouts.</small>}
          <small>Gaps are pauses of at least 3 seconds at the server. This measures incoming data, not the TV’s decoder or Wi-Fi.</small>
        </details></div>)}
      {!matching.length&&<div className="line">{filter?'No matching feeds':!ops?'Waiting for monitor':'No live channels right now'}</div>}
    </Card>
    <Card title="Live routing" caption="Applies to new reservations and retries. Existing feeds stay connected.">
      <div className="policies">{[['','Stability first','Prefer proven sources, then priority and quality.'],['balanced','Balanced','Spread traffic by slot utilization, avoiding recent failures.'],['priority','Priority first','Use higher priorities first, then fall back.']].map(([mode,label,desc])=><button key={mode} disabled={!ops||busy||!!error} aria-pressed={ops?.Mode===mode} onClick={async()=>{if(mode===ops?.Mode)return;setBusy(true);await run('routing','PUT',{Mode:mode},'Live routing saved');setBusy(false)}}><b>{label}</b><small>{desc}</small></button>)}</div>
    </Card>
    <div className="dash-grid">
      <Card title="Relay interruptions" caption="Last 100 events · gaps ≥3s · packet timeout 10s" action={incidents.length>5?<button className="ghost" onClick={()=>expand(!more)}>{more?'Less':'Show all'}</button>:null}>
        {incidents.slice(0,more?100:5).map((i,n)=><div key={i.At+n} className="line"><div className="grow"><b>{i.Channel} · {repeat.get(i.ChannelID+':'+i.Provider)} events</b><small>{provider(i.Provider)} · {stamp(i.At)}</small></div><Pill tone="amber">{i.Reason} · {(i.DurationMS/1000).toFixed(1)}s</Pill></div>)}
        {!incidents.length&&<div className="line">No interruptions recorded</div>}
        <details className="diagnostics"><summary>How to interpret relay events</summary>
          <p>Recovered gaps are packet pauses of at least 3 seconds. They do not trigger a switch. A 10-second packet timeout ends the attempt. Shorter connect and header timeouts can also end startup.</p>
          <p>Repeated HTTP responses suggest checking account status and slot limits. If gaps affect multiple providers at once, check server and network load. If only one player buffers and the feed stays steady, compare another player on the same channel.</p>
          <p>Durations show gap length or total attempt time, not player buffering. Totals are per channel and provider across the last 100 events.</p>
        </details>
      </Card>
      <ActivityList data={data} short action={<button className="ghost" onClick={()=>go('alerts')}>All alerts</button>}/>
    </div>
    {ops&&<details className="ops-source"><summary>Monitor source · {stamp(ops.At)}</summary>GET /api/operations · Polls every 5 seconds. History samples every 10 seconds and resets on restart. Slot counts exclude external provider use. Guide coverage: {data.epg} of {data.channels} channels.</details>}
  </>
}

function ActivityList({data,action,short}:{data:State;action?:ReactNode;short?:boolean}) {
  const alerts=[...(data.alerts||[])].reverse().slice(0,short?5:100)
  return <Card title="Activity feed" caption="Changes detected by ChanMesh" action={action}>
    {alerts.length?alerts.map((a,i)=><div className="line" key={a.Time+i}><span className="tile-icon"><Bell size={16}/></span><div className="grow"><b>{a.Text}</b><small>{stamp(a.Time)}</small></div></div>):<Empty icon={Bell} title="Nothing to report">New categories and provider issues will appear here.</Empty>}
  </Card>
}

function Health({p}:{p:Provider}) {
  const pending=p.AwaitingCatalog||p.LastSuccess.startsWith('0001')
  return <Pill tone={!p.Enabled?'neutral':p.Error||p.GuideError?'amber':pending?'neutral':'green'}>{!p.Enabled?'Disabled':p.Error?'Catalog error':p.GuideError?'Guide error':pending?'Awaiting catalog':'Healthy'}</Pill>
}

function ProviderActions({p,load,run}:{p:Provider;load?:Load;run:Run}){
  const [review,set]=useState<{Unique?:number;Backed?:number;Examples:string[]|null;Count?:number;Version?:string;Missing?:number}>()
  const [busy,wait]=useState(false)
  const [error,fail]=useState('')
  const inspect=async(pending:boolean)=>{
    wait(true);fail('')
    try{set(await request<NonNullable<typeof review>>((pending?'pending-catalog':'impact')+'?provider='+encodeURIComponent(p.ID)))}
    catch(e){fail((e as Error).message)}finally{wait(false)}
  }
  const draining=load?.Draining
  return <>
    {load?.Pending&&<button className="ghost warn" disabled={busy} onClick={()=>inspect(true)}>Review shrink</button>}
    <button className="ghost" disabled={!load||busy} onClick={async()=>{
      if(!draining&&!confirm('Stop new live and VOD reservations here? Existing feeds can continue, but channels without alternatives may become unavailable.'))return
      wait(true);await run('drain/'+p.ID,'PUT',{Draining:!draining},draining?'Reservations resumed':'Provider draining');wait(false)
    }}>{draining?'Resume':'Drain'} · {load?.Used??'–'}</button>
    <button className="ghost" disabled={busy} onClick={()=>inspect(false)}>Removal impact</button>
    {error&&<span className="warn">{error}</span>}
    {review&&<div className="impact"><b>{review.Version?'Pending catalog: '+p.Streams+' → '+review.Count+' sources · '+review.Missing+' missing IDs':review.Unique+' channels without another enabled, non-draining provider · '+review.Backed+' with alternatives'}</b>
      <p>{review.Version?'The current catalog stays active until approval or recovery on a later sync.':'Visible live channels only. Alternatives are catalog matches, not playback checks. VOD is excluded.'}</p>
      {!!review.Examples?.length&&<details><summary>Examples ({review.Examples.length})</summary>{review.Examples.join(' · ')}</details>}
      <div className="browser-actions"><button className="ghost" onClick={()=>set(undefined)}>Close</button>
      <button className="ghost danger" disabled={busy||(!review.Version&&(!load||load.Used>0))||review.Count===0} onClick={async()=>{
        if(!confirm(review.Version?'Replace the active lineup with this smaller catalog?':'Remove '+p.Name+' and rebuild the lineup?'))return
        wait(true)
        if(await (review.Version?run('accept-catalog/'+p.ID,'POST',{Version:review.Version},'Catalog approved'):run('providers/'+p.ID,'DELETE',{},'Provider removed')))set(undefined)
        wait(false)
      }}>{review.Version?'Accept smaller catalog':load?.Used?'Drain active slots first':'Remove provider'}</button></div>
    </div>}
  </>
}

type Entry={At:string;Kind:string;Text:string;Provider:string;Warning:boolean}
type Contribution=Record<'Mapped'|'Review'|'Excluded'|'Unplaced'|'Pending'|'Exclusive'|'SharedFirst'|'SharedAlternate'|'Visible'|'VisibleShared'|'Corroborated'|'Conflict'|'Unconfirmed'|'Groups'|'UnreviewedGroups',number>
function ProviderReport({p,data,load}:{p:Provider;data:State;load?:Load}){
  const [open,toggle]=useState(false)
  const [result,set]=useState<{report:Contribution;history:Entry[]}>()
  const [error,fail]=useState('')
  const id=encodeURIComponent(p.ID)
  useEffect(()=>{
    if(!open)return
    let alive=true
    set(undefined);fail('')
    Promise.all([request<Contribution>('contribution?provider='+id),request<Entry[]|null>('activity')])
      .then(([report,log])=>{if(alive)set({report,history:(log||[]).filter(e=>e.Provider===p.ID&&e.Kind==='Refresh').reverse()})})
      .catch(()=>{if(alive)fail('Could not read the saved catalog. Close and reopen to retry.')})
    return()=>{alive=false}
  },[open,id,data.revision])
  const r=result?.report
  return <details onToggle={e=>toggle(e.currentTarget.open)}><summary>Source coverage and refresh history</summary>
    {open&&(!r||!result?<p role="status">{error||'Counting stored sources…'}</p>:<>
      <div className="cm-strip">
        <a href={'#channels?provider='+id}><strong>{fmt.format(r.Mapped)}</strong>Mapped feeds</a>
        <a href={'#channels?quality=exclusive&provider='+id}><strong>{fmt.format(r.Exclusive)}</strong>Only provider</a>
        <a href={'#channels?quality=shared&provider='+id}><strong>{fmt.format(r.SharedFirst+r.SharedAlternate)}</strong>Shared channels</a>
        <a href={'#channels?quality=alternate&provider='+id}><strong>{fmt.format(r.SharedAlternate)}</strong>Listed as alternate</a>
      </div>
      <p>Intake · {r.Review} held for review · {r.Excluded} excluded by rules · {r.Unplaced} otherwise unmapped · {r.Pending} in a pending replacement</p>
      <p>Default lineup · {r.Visible} visible rows, including {r.VisibleShared} shared. One feed can create multiple event rows. Routing may change playback order.</p>
      <p>First feed per provider vs. the first other provider · {r.Corroborated} corroborated · {r.Unconfirmed} inconclusive · {r.Conflict} conflicts</p>
      <div className="toolbar"><a className="ghost" href={'#channels?quality=conflict&provider='+id}>Inspect conflicts ({r.Conflict})</a><a className="ghost" href={'#discovery?provider='+id}>Guide inbox ({r.UnreviewedGroups} of {r.Groups})</a></div>
      <p>{load?.Observed?load.Observed+' feeds observed · '+load.RecentFailures+' with failures in 24h · '+load.Stalls+' stalls':'No playback observations available'}</p>
      <p>Recent refreshes · {result.history.filter(e=>!e.Warning).length} of {result.history.length} recorded checks without warnings</p>
      {result.history.slice(0,8).map((e,i)=><div className="line" key={i}><Pill tone={e.Warning?'amber':'green'}>{e.Warning?'Check':'OK'}</Pill>{stamp(e.At)} · {e.Text}</div>)}
      {!result.history.length&&<p>History starts with the next refresh. No extra requests are made.</p>}
    </>)}
  </details>
}

function Providers({data,run,reload}:View & {reload:()=>Promise<void>}) {
  const {ops,error}=useOperations(data)
  const [edit,setEdit]=useState<Provider|null>()
  const [busy,setBusy]=useState('')
  const [saving,save]=useState(false)
  const [failure,fail]=useState('')
  const [receipt,confirmSave]=useState<Provider>()
  const [warning,warn]=useState(false)
  const [stale,markStale]=useState(false)
  const [now,tick]=useState(Date.now)
  const [refreshNote,note]=useState({id:'',message:'',bad:false})
  const editor=useRef<HTMLDivElement>(null)
  const preview='preview' in data && data.preview===true
  useEffect(()=>{const timer=setInterval(()=>tick(Date.now()),1000);return()=>clearInterval(timer)},[])
  useEffect(()=>{if(edit!==undefined)editor.current?.scrollIntoView({block:'start'})},[edit])
  const open=(p:Provider|null)=>{fail('');warn(false);note({id:'',message:'',bad:false});confirmSave(undefined);setEdit(p)}
  const sync=()=>{markStale(false);void reload().catch(()=>markStale(true))}
  const refresh=async(p:Provider)=>{
    if(busy||saving)return
    setBusy(p.ID);note({id:p.ID,message:'Waiting for the scheduler to finish this refresh…',bad:false})
    try{
      await request('refresh/'+p.ID,'POST')
      note({id:p.ID,message:'Catalog refreshed. Guide status is shown separately.',bad:false})
    }catch(e){
      note({id:p.ID,message:e instanceof RequestError?e.message:'Refresh not confirmed. Check the latest status before retrying.',bad:true})
    }finally{setBusy('');sync()}
  }
  const submit=async(e:FormEvent<HTMLFormElement>)=>{
    e.preventDefault()
    if(saving||busy)return
    const fd=new FormData(e.currentTarget)
    const form=Object.fromEntries(fd)
    const values={...form,Enabled:fd.has('Enabled'),ClearEPG:fd.has('ClearEPG'),Priority:Number(form.Priority),RefreshMinutes:Number(form.RefreshMinutes),MaxConnections:Number(form.MaxConnections)}
    save(true);fail('')
    try{
      const result=await request<{provider:Provider}>(edit?'providers/'+edit.ID:'providers',edit?'PUT':'POST',values)
      confirmSave(result.provider);setEdit(undefined);sync()
      requestAnimationFrame(()=>editor.current?.scrollIntoView({block:'nearest'}))
    }catch(e){
      fail(e instanceof RequestError && e.status===400?'Not saved: '+e.message:'Save not confirmed. Check the saved host before submitting again.')
    }finally{save(false)}
  }
  return <>
    <Heading title="Providers" detail="Saved connections, catalog health and refresh schedules." action={<button className="primary" disabled={edit!==undefined||!!busy} onClick={()=>open(null)}><Plus size={17}/> Add provider</button>}/>
    <div ref={editor} className="provider-editor">
    {receipt&&<div className="banner provider-receipt" role="status"><CircleCheck size={20}/><div><b>{receipt.Name} saved · {receipt.Origin}</b>
      <small>{stamp(receipt.SettingsSaved)} · {preview?'Preview only':!receipt.Enabled?'Saved as disabled':receipt.AwaitingCatalog?'Catalog pending at save time. See current status below.':'Settings saved. No extra refresh requested.'}</small>
    </div><button className="icon" aria-label="Dismiss save confirmation" onClick={()=>confirmSave(undefined)}><X size={16}/></button></div>}
    {stale&&<div className="banner error" role="alert">Status is out of date. Reload the list without resubmitting.<button className="ghost" onClick={sync}>Reload status</button></div>}
    {edit!==undefined&&<Card title={edit?'Edit '+edit.Name:'Connect a provider'} caption="Passwords and full URLs are encrypted and never displayed." action={<button className="icon" disabled={saving} aria-label="Close provider editor" onClick={()=>setEdit(undefined)}><X size={20}/></button>}>
      <form className="form" onSubmit={submit} key={edit?.ID||'new'} aria-busy={saving}
        onChange={e=>{const fd=new FormData(e.currentTarget);warn(!!edit&&(fd.get('Kind')!==edit.Kind||['URL','EPG','Password','Username','ClearEPG'].some(k=>!!fd.get(k))))}}>
        <fieldset disabled={saving} className="provider-fields">
        <div className="form-grid">
          <Field label="Provider name"><input name="Name" defaultValue={edit?.Name} required placeholder="Provider label"/></Field>
          <Field label="Provider type"><select name="Kind" defaultValue={edit?.Kind||'xtream'}><option value="xtream">Xtream Codes</option><option value="m3u">M3U + XMLTV</option></select></Field>
          <Field label="Server or M3U URL" hint={edit?'Saved host: '+edit.Origin+'. Leave blank to keep the address.':undefined}><input type="url" name="URL" required={!edit} autoComplete="off" placeholder="https://…"/></Field>
          <Field label="Custom XMLTV URL" hint={edit?.HasEPG?'Custom guide configured. Leave blank to keep it.':'Optional for Xtream; configure an XMLTV URL for M3U guide data.'}><input type="url" name="EPG" placeholder="https://…"/></Field>
          <Field label="Xtream username"><input name="Username" autoComplete="off"/></Field>
          <Field label="Xtream password"><input type="password" name="Password" autoComplete="new-password"/></Field>
          <Field label="Catalog interval (minutes)" hint="Guide checks run on an eligible catalog refresh, normally at least 8 hours apart."><input type="number" name="RefreshMinutes" min="30" max="1440" defaultValue={edit?.RefreshMinutes||180}/></Field>
          <Field label="Priority" hint="Higher values rank this provider first."><input type="number" name="Priority" min="0" max="100" defaultValue={edit?.Priority||0}/></Field>
          <Field label="Max connections override" hint="Blank uses the provider’s limit, or one if unknown."><input type="number" name="MaxConnections" min="1" max="100" defaultValue={edit?.MaxConnections||''}/></Field>
        </div>
        <label className="check"><input type="checkbox" name="Enabled" defaultChecked={edit?.Enabled??true}/> Enabled</label>
        {edit?.HasEPG&&<label className="check"><input type="checkbox" name="ClearEPG"/> Remove custom guide URL</label>}
        {edit&&<small>Leave login fields blank to keep the saved Xtream login.</small>}
        {warning&&<div className="banner warn">Changing a connection or guide URL clears its cached lineup until a successful refresh. Saving does not bypass a cooldown.</div>}
        </fieldset>
        {failure&&<div className="banner error" role="alert">{failure}</div>}
        <div className="provider-submit"><button className="primary" disabled={saving||!!busy} type="submit">{saving?<RefreshCw className="spinning" size={16}/>:<CircleCheck size={16}/>}{saving?'Saving…':'Save provider'}</button>
        {saving&&<span role="status">Saving settings and rebuilding the lineup. This can take several minutes. Please keep this page open.</span>}</div>
      </form>
    </Card>}
    </div>
    {error&&<div role="alert" className="banner error">Provider monitor unavailable: {error}</div>}
    <Card title="Connected providers" caption="Local time · Automatic checks run in sequence. A cooldown does not mean your settings failed to save.">
      {data.providers.length?data.providers.map(p=>{
        const active=ops?.Refreshing===p.ID
        const timing=scheduleFor(p,now,active,preview)
        const load=error?undefined:ops?.Loads[p.ID]
        return <article className="provider-entry" key={p.ID}>
          <header><span className="tile-icon"><Server size={18}/></span>
            <div className="provider-name"><h3>{p.Name}</h3><small>{p.Kind==='xtream'?'Xtream Codes':'M3U'} · {p.Origin}</small></div>
            <Health p={p}/>
            <div className="provider-buttons">
              <button disabled={timing.blocked||!!busy||edit!==undefined||stale} className="ghost" title={timing.detail} onClick={()=>refresh(p)}>
                <RefreshCw className={active||busy===p.ID?'spinning':''} size={15}/>{busy===p.ID?'Refreshing…':timing.label}
              </button>
              <button className="ghost" disabled={edit!==undefined||!!busy||stale} onClick={()=>open(p)}>Edit</button>
            </div>
          </header>
          {refreshNote.id===p.ID&&<div role={refreshNote.bad?'alert':'status'} className={'banner '+(refreshNote.bad?'error':'')}>{refreshNote.message}</div>}
          <dl className="provider-stats">
            <div><dt>Live sources</dt><dd>{fmt.format(p.Streams)}</dd></div>
            <div><dt>Guide IDs</dt><dd>{fmt.format(p.GuideChannels)}</dd></div>
            <div><dt>Local slots in use</dt><dd>{!load?'Unavailable':ops?.Disabled?'Off':load.Used+' / '+load.Limit}</dd></div>
            <div><dt>Last catalog success</dt><dd>{p.AwaitingCatalog?'Not yet on this connection':stamp(p.LastSuccess)}</dd></div>
            <div><dt>Next automatic check</dt><dd>{preview||!p.Enabled?'Paused':active?'In progress':Date.parse(p.Next)<=now?'Due · waiting for scheduler':stamp(p.Next)}</dd></div>
          </dl>
          <div className="provider-timing">{timing.detail}</div>
          {p.Error&&<p className="warn">Catalog: {p.Error}</p>}
          {p.GuideError&&<p className="warn">Guide: {p.GuideError}</p>}
          {Date.parse(p.MetadataPause)>now&&<p className="warn">Metadata paused until {stamp(p.MetadataPause)} · {p.PauseReason}</p>}
          <ProviderReport p={p} data={data} load={load}/>
          <details><summary>Connection, guide and maintenance</summary>
            <p>Settings saved: {!p.SettingsSaved||p.SettingsSaved.startsWith('0001')?'Not recorded':stamp(p.SettingsSaved)} · Last attempt: {stamp(p.LastAttempt)} · Interval: {p.RefreshMinutes} min</p>
            {(p.Kind==='xtream'||p.HasEPG)&&<p>Guide · Last attempt: {stamp(p.LastGuideAttempt)} · Last success: {stamp(p.LastGuideSuccess)} · Eligible: {!p.Enabled||preview?'Paused':Date.parse(p.GuideEligible)>now?stamp(p.GuideEligible):'Next catalog refresh'}{p.GuideFailures>0?' · Consecutive failures: '+p.GuideFailures:''}</p>}
            {p.Kind==='xtream'&&<p>Provider snapshot: {p.Active} / {p.AccountMax||'unknown'} connections at {stamp(p.AccountChecked)} · {p.AccountStatus||'Status unknown'}{p.AccountTrial?' (trial)':''} · Expires {p.Expiry?new Date(p.Expiry*1000).toLocaleDateString():'Unknown'}</p>}
            <div className="provider-tools">{edit!==undefined||busy||stale||active?'Maintenance unavailable during edits, refreshes or while status is out of date.':<ProviderActions p={p} load={load} run={run}/>}</div>
          </details>
        </article>
      }):<Empty icon={Server} title="No providers connected">Connect an Xtream or M3U source to get started.</Empty>}
    </Card>
  </>
}

function Pager({page,setPage,total}:{page:number;setPage:(p:number)=>void;total:number}) {
  return <div className="pager"><span>{total?fmt.format(page*50+1)+'–'+fmt.format(Math.min(total,page*50+50)):'0'} of {fmt.format(total)}</span><button className="icon" aria-label="Previous page" disabled={page<1} onClick={()=>setPage(page-1)}><ChevronLeft size={17}/></button><button className="icon" aria-label="Next page" disabled={(page+1)*50>=total} onClick={()=>setPage(page+1)}><ChevronRight size={17}/></button></div>
}

const matchReasons:Record<string,string> = {forced:'Manual assignment',epg:'Matching guide',tvg:'Matching guide ID',station:'Call sign',local:'Station and market','home-network':'Home network',event:'Matching event',slot:'Matching slot identity',name:'Matching normalized name'}

function Channels({data,run,fail,locals}:{data:State;run:Run;fail:(s:string)=>void;locals?:boolean}) {
  const [q,query]=useState('')
  const params=new URLSearchParams(location.hash.split('?')[1])
  const [quality,qualityFilter]=useState(locals?'':params.get('quality')||'')
  const [provider,setProvider]=useState(locals?'':params.get('provider')||'')
  const [selected,pick]=useState<number[]>([])
  const [pending,wait]=useState(false)
  const [loading,load]=useState(true)
  const [category,filter]=useState(locals?'locals:*':'')
  const [page,setPage]=useState(0)
  const [results,setResults]=useState<Page<Channel>&{revision?:number}>(arrayPage<Channel>)
  const changeVisibility=async(Hidden:boolean)=>{
    if(!selected.length||pending||loading||!confirm((Hidden?'Hide ':'Unhide ')+selected.length+' regular channels? Device and category filters still apply.'))return
    wait(true)
    await run('channel-visibility','PUT',{Revision:results.revision,IDs:selected,Hidden},'Visibility saved for '+selected.length+' channels')
    pick([]);wait(false)
  }
  const [opened,open]=useState<number>()
  const [merge,setMerge]=useState('')
  useEffect(()=>{
    let current=true
    pick([]);load(true)
    const timer=setTimeout(()=>request<Page<Channel>>('channels?'+new URLSearchParams({q,quality,provider,category,offset:String(page*50)})).then(res=>{if(current){setResults(res);load(false)}}).catch(e=>{if(current){fail(e.message);setResults(arrayPage<Channel>());load(false)}}),120)
    return()=>{current=false;clearTimeout(timer)}
  },[q,quality,provider,category,page,data])
  const categories=data.categories.filter(c=>!locals||c.Key==='locals'||c.Key.startsWith('national:'))
  return <>
    {!locals&&<Heading title="Channels" detail="Find canonical channels and manage their source matches."/>}
    <Card title={locals?'Browse local stations':'Channel catalog'} caption="Open a channel to inspect every matched source.">
      <div className="toolbar"><label className="search"><Search size={16}/><input value={q} placeholder="Search channel name or ID" onChange={e=>{query(e.target.value);setPage(0)}}/></label>
        <select aria-label="Channel provider" value={provider} onChange={e=>{setProvider(e.target.value);if(!e.target.value&&quality==='alternate')qualityFilter('');setPage(0)}}><option value="">All providers</option>{data.providers.map(p=><option key={p.ID} value={p.ID}>{p.Name}</option>)}</select>
        <select aria-label="Coverage" value={quality} onChange={e=>{qualityFilter(e.target.value);setPage(0)}}><option value="">All coverage</option><option value="missing">Missing guide</option><option value="single">Single source</option><option value="backup">Multiple feeds</option><option value="shared">Multiple providers</option><option value="exclusive">One provider</option>{provider&&<option value="alternate">Provider as alternate</option>}<option value="conflict">Guide conflict</option><option value="hidden">Hidden channels</option></select>
        <select aria-label="Category filter" value={category} onChange={e=>{filter(e.target.value);setPage(0)}}><option value={locals?'locals:*':''}>{locals?'All local stations':'All categories'}</option>{categories.map(c=><option key={c.Key} value={c.Key}>{nameOf(c)}</option>)}</select></div>
      {quality==='conflict'&&<p className="cm-caption">First cross-provider feeds with at least four aligned starts and no matching titles. Inspect before splitting. Missing listings are not conflicts.</p>}
      {!locals&&<div className="toolbar cm-bulk">
        <button className="ghost" disabled={pending||loading||!results.items.some(c=>c.CanMove)} onClick={()=>pick(results.items.filter(c=>c.CanMove).map(c=>c.ID))}>Select regular channels on page</button>
        <span>{selected.length} selected · {fmt.format(results.total)} results</span>
        {!!selected.length&&<><button className="ghost" disabled={pending} onClick={()=>pick([])}>Clear</button>
        <button className="ghost" disabled={pending||loading} onClick={()=>void changeVisibility(true)}>Hide</button>
        <button className="ghost" disabled={pending||loading} onClick={()=>void changeVisibility(false)}>Unhide</button></>}
      </div>}
      {loading?<div className="line" role="status">Reading catalog…</div>:results.items.length?results.items.map(c=><div key={c.ID}><div className="cm-choice">{!locals&&c.CanMove&&<input type="checkbox" aria-label={'Select channel '+c.ID} disabled={pending} checked={selected.includes(c.ID)} onChange={e=>pick(e.target.checked?[...selected,c.ID]:selected.filter(id=>id!==c.ID))}/>}<button className="line channel-line" aria-expanded={opened===c.ID} onClick={()=>{open(opened===c.ID?undefined:c.ID);setMerge('')}}><span className="num">#{c.ID}</span><span className="grow"><b>{c.Name}</b><small>{c.Categories.map(k=>{const category=data.categories.find(x=>x.Key===k);return category?nameOf(category):''}).filter(Boolean).join(' · ')}</small>{(c.Now||c.Next)&&<small className="schedule">{c.Now?'Now: '+c.Now:'No current listing'}{c.Next&&' · Next: '+c.Next}</small>}</span>{c.Hidden&&<Pill tone="amber">Hidden</Pill>}<Pill>{new Set(c.Sources.map(s=>s.Provider)).size} providers · {c.Sources.length} {c.Sources.length===1?'source':'sources'}</Pill>{c.Programmes>0&&<Pill tone="green">Guide</Pill>}<ChevronRight size={17}/></button></div>
        {opened===c.ID&&<div className="details">{c.Sources.map((s,i)=><div className="line" key={s.ID}><span className="tile-icon"><Server size={16}/></span><div className="grow"><b>{s.Name}</b><small>{data.providers.find(p=>p.ID===s.Provider)?.Name} · {s.Group}{s.TVG&&' · '+s.TVG}</small><small>{i>0?'Alternate · ':'Listed first · '}{matchReasons[s.Match] || 'Catalog source'} · {s.Placement?'Rule: '+s.Placement:'Automatic category'}</small>{s.Evidence&&<small className={s.Evidence.startsWith('Conflict')?'warn':'schedule'}>{s.Evidence}</small>}</div>{c.Sources.length>1&&<button className="ghost" onClick={()=>confirm('Split this source into its own channel?')&&void run('split','POST',{Channel:c.ID,Source:s.ID},'Source split into a new channel')}><Split size={15}/> Split source</button>}</div>)}
          <form className="toolbar" onSubmit={async e=>{e.preventDefault();if(confirm('Merge #'+merge+' into #'+c.ID+'? Check guide evidence first.')&&await run('merge','POST',{Target:c.ID,Other:Number(merge)},'Channels merged'))setMerge('')}}><input aria-label="Other channel number" min="1" type="number" required placeholder="Other channel number" value={merge} onChange={e=>setMerge(e.target.value)}/><button className="ghost">Merge into #{c.ID}</button></form>
        </div>}</div>):<Empty icon={Tv} title="No channels found">Try another filter, or connect a provider to start building your catalog.</Empty>}
      <Pager page={page} setPage={setPage} total={results.total}/>
    </Card>
  </>
}

const hiddenReasons:Record<string,string> = {language:'Language filter',review:'Pending review',rule:'Saved rule',expired:'Expired event',scheduled:'Outside event window','idle-toggle':'Idle slots disabled','active-slot':'Active copy available',category:'Category not enabled',backup:'Merged as a backup','disabled-provider':'Provider disabled','not-cataloged':'Not in catalog','hidden-channel':'Channel hidden manually'}
const nonEditableReasons = ['disabled-provider','idle-toggle','expired','scheduled','active-slot','hidden-channel']

function Hidden({data,run,fail}:{data:State;run:Run;fail:(s:string)=>void}) {
  const [q,search]=useState('')
  const [provider,setProvider]=useState('')
  const [device,setDevice]=useState('')
  const [reason,setReason]=useState('')
  const [page,setPage]=useState(0)
  const [results,setResults]=useState(arrayPage<HiddenSource>)
  const [selected,select]=useState('')
  useEffect(()=>{
    let current=true
    const timer=setTimeout(()=>request<Page<HiddenSource>>('hidden?'+new URLSearchParams({q,provider,device,reason,offset:String(page*50)})).then(res=>{
      if(!current)return
      const last=Math.max(0,Math.ceil(res.total/50)-1)
      if(page>last)setPage(last)
      else setResults(res)
    }).catch(e=>{if(current)fail(e.message)}),120)
    return()=>{current=false;clearTimeout(timer)}
  },[q,provider,device,reason,page,data])
  const categories=data.categories.filter(c=>!c.Hidden&&c.Key!=='adult'&&!c.Key.startsWith('event-slots:'))
  const choices=categories.map(c=><option key={c.Key} value={c.Key}>{nameOf(c)}</option>)
  return <>
    <Heading title="Hidden sources" detail="See what is not exported separately for the selected lineup."/>
    <Card title="Source explorer" caption="A merged backup is still available through its canonical channel. Schedule and visibility settings still apply to restored sources.">
      <div className="toolbar">
        <label className="search"><Search size={16}/><input value={q} placeholder="Search channels, providers or groups" onChange={e=>{search(e.target.value);setPage(0)}}/></label>
        <select aria-label="Provider" value={provider} onChange={e=>{setProvider(e.target.value);setPage(0)}}><option value="">All providers</option>{data.providers.map(p=><option key={p.ID} value={p.ID}>{p.Name}</option>)}</select>
        <select aria-label="Lineup" value={device} onChange={e=>{setDevice(e.target.value);setPage(0)}}><option value="">Default lineup</option>{data.devices.map(d=><option key={d.Username} value={d.Username}>{d.Name || d.Username}</option>)}</select>
        <select aria-label="Reason" value={reason} onChange={e=>{setReason(e.target.value);setPage(0)}}><option value="">All reasons</option>{Object.entries(hiddenReasons).map(([key,label])=><option key={key} value={key}>{label}</option>)}</select>
      </div>
      {results.items.map(s=><div key={s.ID}>
        <div className="line"><div className="grow"><b>{s.Name || 'Unnamed source'}</b><small>{data.providers.find(p=>p.ID===s.Provider)?.Name} · {s.Group || 'Ungrouped'}{s.Canonical&&' · #'+s.Channel+' '+s.Canonical}</small><small>{s.Detail}</small></div><Pill>{hiddenReasons[s.Reason] || s.Reason}</Pill>{!nonEditableReasons.includes(s.Reason)&&<button className="ghost" onClick={()=>select(selected===s.ID?'':s.ID)}>Actions</button>}</div>
        {selected===s.ID&&!nonEditableReasons.includes(s.Reason)&&<div className="details">
          {['language','review','rule','not-cataloged'].includes(s.Reason)&&<button className="ghost" onClick={()=>void run('hidden','POST',{Source:s.ID,Action:'keep'},'Keep rule saved')}>Keep source</button>}
          <form className="toolbar" onSubmit={e=>{e.preventDefault();void run('hidden','POST',{Source:s.ID,Action:'category',Category:new FormData(e.currentTarget).get('category')},'Category rule saved')}}><select required aria-label="Assign category" name="category"><option value="">Choose a category</option>{choices}</select><button className="ghost">Assign</button></form>
          <form className="toolbar" onSubmit={e=>{e.preventDefault();void run('hidden','POST',{Source:s.ID,Action:'merge',Target:Number(new FormData(e.currentTarget).get('target'))},'Source merged')}}><input name="target" type="number" min="1" aria-label="Canonical channel number" placeholder="Canonical channel ID" required/><button className="ghost">Merge as backup</button></form>
        </div>}
      </div>)}
      {!results.items.length&&<Empty icon={Search} title="No matching hidden sources">Try another filter.</Empty>}
      <Pager page={page} setPage={setPage} total={results.total}/>
    </Card>
    <Card title="Reusable lineup rules" caption="These apply to matching sources from any provider. The most recently saved matching rule wins.">
      <form className="toolbar" onSubmit={e=>{
        e.preventDefault();const fd=new FormData(e.currentTarget)
        void run('lineup-rules','POST',{Kind:fd.get('kind'),Pattern:fd.get('pattern'),Decision:fd.get('decision'),Category:fd.get('category')},'Rule saved')
      }}>
        <select name="kind" aria-label="Rule match type"><option value="group">Normalized provider category</option><option value="name">Exact channel name</option><option value="regex">Channel name regex</option><option value="network">Network</option></select>
        <input name="pattern" aria-label="Rule pattern" placeholder="Rule pattern" maxLength={300} required/>
        <select name="decision" aria-label="Rule decision"><option value="keep">Keep</option><option value="drop">Hide</option></select>
        <select name="category" aria-label="Rule category"><option value="">Automatic category</option>{choices}</select>
        <button className="primary">Save rule</button>
      </form>
      {data.lineupRules?.map(r=><div className="line" key={r.Kind+':'+r.Pattern}><div className="grow"><b>{r.Kind}: {r.Pattern}</b><small>{r.Decision==='keep'?'Keep':'Hide'}{r.Category&&' · '+(data.categories.find(c=>c.Key===r.Category)?.Name || r.Category)}</small></div><button className="ghost danger" onClick={()=>void run('lineup-rules?'+new URLSearchParams({kind:r.Kind,pattern:r.Pattern}),'DELETE',undefined,'Rule removed')}>Remove</button></div>)}
    </Card>
  </>
}

function Reviews({data,run,fail,change}:{data:State;run:Run;fail:(s:string)=>void;change:Change}) {
  const [q,query]=useState('')
  const [page,setPage]=useState(0)
  const [results,setResults]=useState(arrayPage<Review>)
  const [pending,setPending]=useState<Record<string,string>>({})
  const [opened,open]=useState<string>()
  const [portable,setPortable]=useState(true)
  const [revision,invalidate]=useState(0)
  useEffect(()=>{
    let current=true
    const timer=setTimeout(()=>request<Page<Review>>('review?'+new URLSearchParams({q,offset:String(page*50)})).then(res=>{
      if(!current)return
      const lastPage=Math.max(0,Math.ceil(res.total/50)-1)
      if(page>lastPage)setPage(lastPage)
      else setResults(res)
    }).catch(e=>{if(current)fail(e.message)}),120)
    return()=>{current=false;clearTimeout(timer)}
  },[q,page,data,revision])
  const decide=async(id:string,decision:'keep'|'drop')=>{
    setPending(current=>({...current,[id]:decision}))
    if(await change('rules?async=1','POST',{ID:id,Decision:decision,Portable:portable},'Group decision applied')) {
      setResults(current=>current.items.some(item=>item.ID===id)
        ? {items:current.items.filter(item=>item.ID!==id),total:current.total-1} : current)
      invalidate(current=>current+1)
    }
    setPending(current=>({...current,[id]:''}))
  }
  return <>
    <Heading title="Review queue" detail="Resolve ambiguous provider categories with one decision per group."/>
    <Card title="Pending decisions" caption="Live provider-group decisions can be reused across providers. Guide-specific and VOD decisions stay scoped.">
      <label className="check"><input type="checkbox" checked={portable} onChange={e=>setPortable(e.target.checked)}/> Reuse matching live group decisions across providers</label>
      <div className="toolbar"><label className="search"><Search size={16}/><input placeholder="Search providers or groups" value={q} onChange={e=>{query(e.target.value);setPage(0)}}/></label></div>
      {results.items.length?results.items.map(item=><div key={item.ID}>
        <div className="line">
          <button className="browser-label grow" aria-expanded={opened===item.ID} onClick={()=>open(opened===item.ID?undefined:item.ID)}>
            <b>{data.providers.find(p=>p.ID===item.Provider)?.Name || item.Provider} · {item.Group||'Ungrouped'}</b>
            <small>{fmt.format(item.Count)} awaiting a decision · {item.Reason}</small>
            {(item.English>0||item.NonEnglish>0)&&<small>{fmt.format(item.English)} English cues · {fmt.format(item.NonEnglish)} non-English cues</small>}
            <small>{opened===item.ID?'− Close sources':'+ Inspect sources'}</small>
          </button>
          {pending[item.ID]?<span role="status" className="pill green">Applying {pending[item.ID]==='keep'?'Keep':'Hide'}…</span>:<>
            <button className="ghost" onClick={()=>void decide(item.ID,'keep')}>Keep group</button>
            <button className="ghost danger" onClick={()=>void decide(item.ID,'drop')}>Hide group</button>
          </>}
        </div>
        {opened===item.ID&&<ReviewBrowser key={item.ID} item={item} categories={data.categories} fail={fail} change={change} refresh={()=>invalidate(current=>current+1)} />}
      </div>):<Empty icon={CircleCheck} title="Nothing to review">Groups with unclear language clues appear here.</Empty>}
      <Pager page={page} setPage={setPage} total={results.total}/>
    </Card>
    <Card title="Saved rules">
      {Object.entries(data.rules).length?Object.entries(data.rules).map(([key,decision])=><div className="line" key={key}><b className="grow">{data.ruleLabels?.[key] || key}</b><Pill>{decision}</Pill><button className="ghost danger" onClick={()=>void run('rules?key='+encodeURIComponent(key),'DELETE')}>Remove rule</button></div>):<Empty icon={ListFilter} title="No saved rules">Decisions you apply will appear here.</Empty>}
    </Card>
  </>
}

const regularCategories=(cats:Category[])=>cats.filter(c=>c.Key!=='adult'&&c.Key!=='events'&&!c.Key.startsWith('event-slots:'))

function ReviewBrowser({item,categories,fail,change,refresh}:{item:Review;categories:Category[];fail:(s:string)=>void;change:Change;refresh:()=>void}) {
  const [q,query]=useState('')
  const [page,setPage]=useState(0)
  const [revision,invalidate]=useState(0)
  const [results,setResults]=useState<ReviewSources>()
  useEffect(()=>{
    let current=true
    const timer=setTimeout(()=>request<ReviewSources>('review/sources?'+new URLSearchParams({id:item.ID,q,offset:String(page*50)})).then(res=>{
      if(!current)return
      const last=Math.max(0,Math.ceil(res.total/50)-1)
      if(page>last)setPage(last)
      else setResults(res)
    }).catch(e=>{if(current)fail(e.message)}),120)
    return()=>{current=false;clearTimeout(timer)}
  },[item.ID,item.Count,q,page,revision])
  return <div className="details">
    <div className="toolbar"><label className="search"><Search size={16}/><input placeholder="Search this group’s sources" value={q} onChange={e=>{query(e.target.value);setPage(0)}}/></label>
      {results&&!item.ID.startsWith('vod-language:')&&<span className="pill">{fmt.format(results.cataloged)} already cataloged · {fmt.format(results.backups)} backups</span>}
    </div>
    {!results?<p role="status">Loading sources…</p>:results.items.length===0?<p>No matching sources.</p>:results.items.map(src=><ReviewSourceRow key={src.ID} source={src} categories={categories} apply={async(action,category)=>{
      if(await change('review/source','POST',{Review:item.ID,Source:src.ID,Action:action,Category:category},'Source decision applied')) {
        setResults(current=>current&&{...current,total:Math.max(0,current.total-1),items:current.items.filter(row=>row.ID!==src.ID)})
        invalidate(current=>current+1);refresh()
      }
    }}/>)}
    {results&&<Pager page={page} setPage={setPage} total={results.total}/>}
  </div>
}

function ReviewSourceRow({source,categories,apply}:{source:ReviewSource;categories:Category[];apply:(action:string,category?:string)=>Promise<void>}) {
  const [pending,setPending]=useState(false)
  const decide=async(action:string,category?:string)=>{setPending(true);await apply(action,category);setPending(false)}
  return <div className="line">
    <CatalogLogo src={source.Logo}/>
    <div className="grow"><b>{source.Name || 'Unnamed source'}</b><small>{source.Provider} · {source.Group || 'Ungrouped'}</small>
      <small>{source.Language} · {source.Reason}</small>
      {source.Canonical&&<small>{source.Backup?'Backup for':'Listed as'} {source.Canonical}</small>}
      <small>{source.Programmes?.length?'Guide: '+source.Programmes.join(' · '):'No guide titles available'}</small>
    </div>
    {pending?<span role="status" className="pill green">Applying…</span>:<div className="browser-actions">
      <button className="ghost" onClick={()=>void decide('keep')}>Keep</button>
      <button className="ghost danger" onClick={()=>void decide('drop')}>Hide</button>
      {source.CanAssign&&<select value="" aria-label={'Assign category for '+source.Name} onChange={e=>void decide('category',e.target.value)}>
        <option value="" disabled>Assign category…</option>{regularCategories(categories).map(c=><option key={c.Key} value={c.Key}>{nameOf(c)}</option>)}
      </select>}
    </div>}
  </div>
}

function CatalogLogo({src}:{src:string}) {
  const [failed,setFailed]=useState(false)
  return src&&!failed?<img className="catalog-logo" src={src} loading="lazy" alt="" onError={()=>setFailed(true)}/>:<span className="tile-icon"><Tv size={16}/></span>
}

type DiscoveryGroup={ID:string;Provider:string;Group:string;Version:string;Count:number;Kept:number;Review:number;Examples:string[]}
type Inbox={groups:DiscoveryGroup[]|null;receipts:Record<string,string>|null;routes:Record<string,string>|null;conflicts:{Left:number;Right:number;A:string;B:string;Reason:string;Compared:number;Example:string}[]|null}
function GroupContents({id}:{id:string}){
  const [page,jump]=useState(0)
  const [q,search]=useState('')
  const [result,set]=useState<Page<{Name:string;Added:boolean}>&{added:number;removed:number}>()
  const [error,fail]=useState('')
  useEffect(()=>{
    let alive=true
    const timer=setTimeout(()=>request<NonNullable<typeof result>>('group-contents?'+new URLSearchParams({id,q,offset:String(page*50)})).then(r=>{if(alive){set(r);fail('')}}).catch(e=>{if(alive)fail(e.message)}),140)
    return ()=>{alive=false;clearTimeout(timer)}
  },[id,q,page])
  return <div className="members">
    <input type="search" aria-label="Search within group" placeholder="Search all channels in this group" value={q} onChange={e=>{search(e.target.value);jump(0)}}/>
    {error?<p role="alert">{error}</p>:!result?<p>Loading channels…</p>:<>
      <p>Since review: {result.added} new or renamed · {result.removed} removed or renamed</p>
      <ul>{result.items?.map((row,i)=><li key={i}>{row.Added&&<b>New · </b>}{row.Name}</li>)}</ul>
      <Pager page={page} setPage={jump} total={result.total}/>
    </>}
  </div>
}

function Discovery({data,run}:View){
  const [opened,open]=useState('')
  const [inbox,set]=useState<Inbox>()
  const [error,fail]=useState('')
  const [provider,filter]=useState(new URLSearchParams(location.hash.split('?')[1]).get('provider')||'')
  const [q,search]=useState('')
  const [scope,narrow]=useState('pending')
  const [selected,select]=useState<Record<string,string>>({})
  const [route,destination]=useState('-')
  const [busy,wait]=useState(false)
  const [page,jump]=useState(0)
  useEffect(()=>{
    let alive=true
    request<Inbox>('discovery').then(res=>{if(alive){set(res);fail('')}}).catch(e=>{if(alive)fail(e.message)})
    return ()=>{alive=false}
  },[data])
  if(error)return <div className="banner error" role="alert">{error}</div>
  if(!inbox)return <div className="line">Loading provider groups…</div>
  const labels=new Map(data.providers.map(p=>[p.ID,p.Name]))
  const categories=new Map(data.categories.map(c=>[c.Key,nameOf(c)]))
  const groups=inbox.groups||[], conflicts=inbox.conflicts||[]
  const status=(g:DiscoveryGroup)=>!inbox.receipts?.[g.ID]?'New':inbox.receipts[g.ID]!==g.Version?'Changed':'Reviewed'
  const query=q.trim().toLowerCase()
  const matching=groups.filter(g=>(!provider||g.Provider===provider)&&(!query||g.Group.toLowerCase().includes(query)||g.Examples.some(n=>n.toLowerCase().includes(query)))&&
    (!scope||(scope==='pending'?status(g)!=='Reviewed':scope==='routed'?!!inbox.routes?.[g.ID]:scope==='filtered'?g.Kept<g.Count:status(g)===scope)))
  const current=Math.min(page,Math.max(0,Math.ceil(matching.length/50)-1))
  const rows=matching.slice(current*50,current*50+50)
  const count=Object.keys(selected).length
  const apply=async(versions:Record<string,string>,target?:string)=>{
    wait(true)
    if(await run('discovery','POST',{Versions:versions,Route:target},target===undefined?'Reviewed. Future changes will return here.':'Group routing updated')){
      select({});destination('-')
    }
    wait(false)
  }
  const reset=()=>{select({});jump(0)}
  return <>
    <Heading title="Guide inbox" detail="Review new and changed live groups, even those filtered out of the guide." action={<a className="ghost" href="#categories">Edit categories <ArrowRight size={14}/></a>}/>
    <div className="cm-strip panel">{(['New','Changed','filtered','Reviewed'] as const).map(key=><button key={key} aria-pressed={scope===key} onClick={()=>{narrow(key);reset()}}><strong>{fmt.format(groups.filter(g=>(!provider||g.Provider===provider)&&(key==='filtered'?g.Kept<g.Count:status(g)===key)).length)}</strong>{key==='filtered'?'Some filtered':key} groups</button>)}</div>
    <p className="cm-caption">Counts reflect the selected provider before search. Marking reviewed only acknowledges the current version. Use the <a href="#review">review queue</a> to decide which held channels to include.</p>
    <Card title={data.unseen+' groups awaiting review'} caption="The first visit includes all existing groups. Reviewing a group never changes its visibility.">
      <div className="toolbar inbox-tools">
        <label className="search"><Search size={16}/><input aria-label="Search groups" placeholder="Group or sample channel" value={q} onChange={e=>{search(e.target.value);reset()}}/></label>
        <select aria-label="Provider" value={provider} onChange={e=>{filter(e.target.value);reset()}}><option value="">All providers</option>{data.providers.map(p=><option key={p.ID} value={p.ID}>{p.Name}</option>)}</select>
        <select aria-label="Group status" value={scope} onChange={e=>{narrow(e.target.value);reset()}}><option value="pending">Needs review</option><option value="">All groups</option><option>New</option><option>Changed</option><option value="filtered">Some filtered</option><option value="routed">Custom routes</option><option>Reviewed</option></select>
      </div>
      {!!rows.length&&<div className="toolbar inbox-tools">
        <button className="ghost" onClick={()=>select(Object.fromEntries(rows.map(g=>[g.ID,g.Version])))}>Select page</button>
        <button className="ghost" onClick={()=>select(Object.fromEntries(matching.map(g=>[g.ID,g.Version])))}>Select all {matching.length}</button>
        {!!count&&<><button className="ghost" onClick={()=>select({})}>Clear ({count})</button>
          <span>{fmt.format(groups.filter(g=>selected[g.ID]===g.Version).reduce((n,g)=>n+g.Count,0))} source rows in selection</span><select aria-label="Group routing" value={route} onChange={e=>destination(e.target.value)}><option value="-">Mark reviewed only</option><option value="">Restore automatic placement</option>
            {regularCategories(data.categories).filter(c=>!data.categoryAliases?.some(a=>a.Source===c.Key)).map(c=><option value={c.Key} key={c.Key}>{nameOf(c)}{c.Hidden?' (hidden)':''}</option>)}</select>
          <button disabled={busy} className="primary" onClick={()=>{if((count===1&&route==='-')||confirm('Apply '+(route==='-'?'review only':route===''?'automatic placement':'routing to '+categories.get(route))+' to '+count+' groups?'))void apply(selected,route==='-'?undefined:route)}}>Apply to {count}</button></>}
      </div>}
      {rows.map(g=><div className="line discovery-row" key={g.ID}>
        <input type="checkbox" aria-label={'Select '+g.Group} checked={selected[g.ID]===g.Version} onChange={e=>{const next={...selected};if(e.target.checked)next[g.ID]=g.Version;else delete next[g.ID];select(next)}}/>
        <div className="grow"><b>{g.Group||'Ungrouped'}</b><small>{labels.get(g.Provider)} · {g.Kept} of {g.Count} kept before visibility filters · {g.Review} for review</small>
          <small>{inbox.routes?.[g.ID]?'Route: '+(categories.get(inbox.routes[g.ID])||'Unavailable'):'Automatic placement'}</small>
          <button className="group-open" aria-expanded={opened===g.ID} onClick={()=>open(opened===g.ID?'':g.ID)}>{opened===g.ID?'Close channels':'Browse '+g.Count+' sources'}</button></div>
        <Pill tone={status(g)==='Reviewed'?'neutral':'green'}>{status(g)}</Pill>
        {status(g)!=='Reviewed'&&<button disabled={busy} className="ghost" onClick={()=>void apply({[g.ID]:g.Version})}>Reviewed</button>}
        {opened===g.ID&&<GroupContents key={g.Version+status(g)} id={g.ID}/>}
      </div>)}
      {!rows.length&&<Empty title="No matching groups">Choose All groups to browse previously reviewed content.</Empty>}
      <Pager page={current} setPage={jump} total={matching.length}/>
      <div className="line">Routes apply to eligible channels from the selected provider groups, including future additions. Language, adult, event and explicit rules still apply.</div>
    </Card>
    <Card title={'Schedule conflicts · '+conflicts.length} caption="Automatic merges held apart at the last rebuild. At least four distinct programme pairs start within five minutes, with no matching titles.">
      {conflicts.map((c,i)=><div className="line discovery-row" key={i}><div className="grow"><b>#{c.Left} {labels.get(c.A)} / #{c.Right} {labels.get(c.B)}</b><small>{c.Reason} match · 0/{c.Compared} titles agreed · {c.Example}</small></div>
        <button className="ghost" disabled={busy} onClick={async()=>{if(confirm('Override schedule disagreement and merge #'+c.Right+' into #'+c.Left+'?')){wait(true);await run('merge','POST',{Target:c.Left,Other:c.Right},'Manual match saved');wait(false)}}}>Override merge</button></div>)}
      {!conflicts.length&&<div className="line">No blocked matches recorded.</div>}
    </Card>
  </>
}

function Categories({data,change,fail}:{data:State;change:Change;fail:(s:string)=>void}) {
  const [overlap,suggest]=useState<{Source:string;Target:string;Shared:number;Total:number;Combined:number}[]>([])
  useEffect(()=>{
    let alive=true
    request<typeof overlap>('category-overlap').then(r=>{if(alive)suggest(r)}).catch(e=>{if(alive)fail(e.message)})
    return ()=>{alive=false}
  },[data])
  const [q,setQ]=useState('')
  const [opened,open]=useState<number>()
  const [id,setID]=useState<number>()
  const [creating,create]=useState(false)
  const [scope,narrow]=useState('')
  const [limit,show]=useState(60)
  const [selected,setSelected]=useState<string[]>([])
  const [destination,setDestination]=useState('')
  const [mergePending,setMergePending]=useState('')
  const aliases=data.categoryAliases??[]
  const categoryLabel=(key:string)=>{const item=data.categories.find(c=>c.Key===key);return item?nameOf(item):key}
  const merged=new Set(aliases.map(a=>a.Source)),targets=new Set(aliases.map(a=>a.Target))
  const eligible=regularCategories(data.categories).filter(c=>c.Key!=='247'&&!merged.has(c.Key))
  const candidates=new Set(eligible.filter(c=>!targets.has(c.Key)).map(c=>c.Key))
  const selectable=(key:string)=>candidates.has(key)
  const sources=selected.filter(selectable)
  const visible=data.categories.filter(c=>{
    const n=data.categoryCounts[c.Key]||0
    return nameOf(c).toLowerCase().includes(q.toLowerCase())&&(!scope||(scope==='small'?n>0&&n<=5:scope==='empty'?!n:scope==='active'?!c.Hidden&&n>0:scope==='hidden'?c.Hidden:scope==='merged'?aliases.some(a=>a.Source===c.Key):recently(c.FirstSeen)))
  })
  async function merge(payload:CategoryMerge,button:string) {
    setMergePending(button)
    if(await change('category-merges','POST',payload,'Categories merged')){setSelected([]);setDestination('')}
    setMergePending('')
  }
  return <>
    <Heading title="Categories" detail="Set the order, visibility, and display name for each category." action={<a href="#discovery" className="ghost">Guide inbox · {data.unseen}</a>}/>
    {!!overlap.length&&<Card title="Overlapping categories" caption="At least 80% of the smaller category is already present in the other. Counts cover visible, movable channels.">
      {overlap.map(o=><div className="line discovery-row" key={o.Source}><div className="grow">
        <b>{categoryLabel(o.Source)} → {categoryLabel(o.Target)}</b>
        <small>{o.Shared} of {o.Total} shared · {o.Total-o.Shared} additional · {o.Combined} combined</small></div>
        <button className="ghost" disabled={!!mergePending} onClick={()=>{if(confirm('Merge '+categoryLabel(o.Source)+' into '+categoryLabel(o.Target)+'? This changes the guide for accounts using these categories.'))void merge({Sources:[o.Source],Target:o.Target},o.Source)}}>Merge categories</button>
      </div>)}
    </Card>}
    <Card title="Category directory" caption="Dynamic groups expire 24 hours after they disappear from every provider.">
      <div className="toolbar"><label className="search"><Search size={16}/><input value={q} onChange={e=>setQ(e.target.value)} placeholder="Search categories"/></label>
        <select aria-label="Category scope" value={scope} onChange={e=>{narrow(e.target.value);show(60)}}><option value="">All categories</option><option value="active">Visible with channels</option><option value="small">1–5 channels</option><option value="empty">Empty</option><option value="new">New in 24h</option><option value="hidden">Hidden</option><option value="merged">Merged</option></select><span>{visible.length} results</span>
        <button className="ghost" aria-expanded={creating} onClick={()=>create(!creating)}><Plus size={15}/> New category</button>
      </div>
      {creating&&<CategoryForm save={async payload=>{if(await change('categories','POST',payload,'Category created'))create(false)}}/>}
      {sources.length>0&&<form className="toolbar" onSubmit={e=>{
        e.preventDefault()
        const name=String(new FormData(e.currentTarget).get('mergeName')??'').trim()
        void merge({Sources:sources,Target:destination==='new'?'':destination,Name:name},'bulk')
      }}>
        <span>{sources.length} selected</span>
        <select aria-label="Merge into" required value={destination} onChange={e=>setDestination(e.target.value)}>
          <option value="" disabled>Merge into…</option><option value="new">A new category</option>
          {eligible.filter(c=>!sources.includes(c.Key)).map(c=><option key={c.Key} value={c.Key}>{nameOf(c)}</option>)}
        </select>
        {destination==='new'&&<input name="mergeName" required aria-label="New category name" placeholder="New name (emoji welcome)"/>}
        <button className="primary" disabled={!!mergePending}>{mergePending==='bulk'?'Applying…':'Merge selected'}</button>
        <button type="button" className="ghost" onClick={()=>{setSelected([]);setDestination('')}}>Clear selection</button>
      </form>}
      {(data.categoryMergeSuggestions??[]).length>0&&<details className="merge-suggestions"><summary>Suggested merges ({data.categoryMergeSuggestions.length})</summary>
        {data.categoryMergeSuggestions.map(suggestion=><div className="line" key={suggestion.Target}>
          <span className="grow">{suggestion.Sources.map(categoryLabel).join(', ')} → <b>{categoryLabel(suggestion.Target)}</b></span>
          <button type="button" className="ghost" disabled={!!mergePending} onClick={()=>void merge(suggestion,suggestion.Target)}>{mergePending===suggestion.Target?'Applying…':'Merge'}</button>
        </div>)}
      </details>}
      {visible.slice(0,limit).map(c=><div key={c.Number}>
        <div className="line">{selectable(c.Key)&&<input type="checkbox" aria-label={'Select '+nameOf(c)+' for merge'} checked={sources.includes(c.Key)} onChange={e=>{
          const checked=e.target.checked;setSelected(current=>checked?[...current,c.Key]:current.filter(key=>key!==c.Key))
          if(checked&&destination===c.Key)setDestination('')
        }}/>}
        <button className="browser-label grow" aria-expanded={opened===c.Number} onClick={()=>open(opened===c.Number?undefined:c.Number)}><b>{nameOf(c)}</b><small>Order {c.Order} · {fmt.format(data.categoryCounts[c.Key]||0)} channels · {opened===c.Number?'− Close channels':'+ Browse channels'}</small></button>{c.Dynamic&&<Pill tone={recently(c.FirstSeen)?'green':'neutral'}>{recently(c.FirstSeen)?'New':'Dynamic'}</Pill>}{c.Hidden&&<Pill>Hidden</Pill>}
        {aliases.filter(a=>a.Source===c.Key).map(a=><span key={a.Source} className="toolbar"><Pill>Merged into {categoryLabel(a.Target)}</Pill><button className="ghost" disabled={!!mergePending} onClick={async()=>{
          setMergePending(a.Source);await change('category-merges','DELETE',{Source:a.Source},'Category unmerged');setMergePending('')
        }}>{mergePending===a.Source?'Applying…':'Unmerge'}</button></span>)}
        <button className="ghost" onClick={()=>setID(id===c.Number?undefined:c.Number)}>Edit</button></div>
        {id===c.Number&&<CategoryForm category={c} save={async payload=>{
          if(payload.Name===c.Override&&payload.Order===c.Order&&payload.Hidden===c.Hidden){setID(undefined);return}
          if(await change('categories/'+c.Number+'?async=1','PUT',payload,'Category updated'))setID(undefined)
        }}/>}
        {opened===c.Number&&<CategoryBrowser data={data} category={c} change={change} fail={fail}/>}
      </div>)}
      {visible.length>limit&&<div className="toolbar"><button className="ghost" onClick={()=>show(limit+60)}>Show more categories</button></div>}
      {!data.categories.length&&<Empty icon={Layers} title="No categories yet">Categories appear after channels are imported.</Empty>}
    </Card>
  </>
}

function CategoryForm({category,save}:{category?:Category;save:(payload:{Name:string;Order:number;Hidden:boolean})=>Promise<void>}) {
  const [name,setName]=useState(category?.Override??'')
  const [pending,setPending]=useState(false)
  const [pickerOpen,setPickerOpen]=useState(false)
  const fieldId=useId()
  const nameInput=useRef<HTMLInputElement>(null)
  const pickerButton=useRef<HTMLButtonElement>(null)
  const categoryName=name || category?.Name || ''
  return <form className="toolbar" onSubmit={async e=>{
    e.preventDefault();const form=new FormData(e.currentTarget)
    setPending(true);await save({Name:name.trim(),Order:Number(form.get('order')),Hidden:form.has('hidden')});setPending(false)
  }}>
    <input ref={nameInput} name="name" aria-label="Display name" placeholder={category?.Name || 'Category name (emoji welcome)'} value={name} onChange={e=>setName(e.target.value)} required={!category}/>
    <button ref={pickerButton} type="button" className="ghost" aria-expanded={pickerOpen} aria-controls={pickerOpen?fieldId+'-emoji':undefined} onClick={()=>setPickerOpen(!pickerOpen)}>{pickerOpen?'Close emoji picker':'Add emoji…'}</button>
    <label className="category-sort" htmlFor={fieldId+'-order'}>
      Sort order (lower = first)
      <input id={fieldId+'-order'} name="order" aria-describedby={fieldId+'-hint'} type="number" defaultValue={category?.Order??80}/>
      <small className="category-sort-hint" id={fieldId+'-hint'} role="tooltip">For example, 20 appears before 80 in the exported lineup. Apps may apply their own ordering.</small>
    </label>
    {category&&<label className="check"><input type="checkbox" name="hidden" defaultChecked={category.Hidden}/> Hide category</label>}
    <button className="primary" disabled={pending}>{pending?'Applying…':'Save'}</button>
    {pickerOpen&&<Suspense fallback={<span className="emoji-picker" id={fieldId+'-emoji'} role="status">Loading emoji…</span>}>
      <EmojiPicker id={fieldId+'-emoji'} name={categoryName} onClose={()=>{setPickerOpen(false);pickerButton.current?.focus()}} onPick={emoji=>{
        setName([categoryName.trim(),emoji].filter(Boolean).join(' '));setPickerOpen(false);nameInput.current?.focus()
      }}/>
    </Suspense>}
  </form>
}

function CategoryBrowser({data,category,change,fail}:{data:State;category:Category;change:Change;fail:(s:string)=>void}) {
  const [q,query]=useState('')
  const [page,setPage]=useState(0)
  const [pending,setPending]=useState<Record<number,boolean>>({})
  const [results,setResults]=useState<Page<Channel>>()
  useEffect(()=>{
    let current=true
    const timer=setTimeout(()=>request<Page<Channel>>('channels?'+new URLSearchParams({q,category:category.Key,offset:String(page*50)})).then(res=>{
      if(!current)return
      const last=Math.max(0,Math.ceil(res.total/50)-1)
      if(page>last)setPage(last)
      else setResults(res)
    }).catch(e=>{if(current)fail(e.message)}),120)
    return()=>{current=false;clearTimeout(timer)}
  },[q,page,data,category.Key])
  const update=async(c:Channel,body:{Category?:string;Hidden?:boolean;Order?:number})=>{
    setPending(current=>({...current,[c.ID]:true}))
    if(await change('channels/'+c.ID,'PUT',body,body.Category?'Channel moved':body.Order!==undefined?'Channel order updated':body.Hidden?'Channel hidden':'Channel restored')) {
      setResults(current=>current&&{...current,
        total:current.total-(body.Category?1:0),
        items:body.Category?current.items.filter(item=>item.ID!==c.ID):current.items.map(item=>item.ID===c.ID?{...item,Hidden:body.Hidden??item.Hidden,Order:body.Order??item.Order}:item),
      })
    }
    setPending(current=>({...current,[c.ID]:false}))
  }
  return <div className="details">
    <div className="toolbar"><label className="search"><Search size={16}/><input placeholder="Search channels in this category" value={q} onChange={e=>{query(e.target.value);setPage(0)}}/></label></div>
    {!results?<p role="status">Loading channels…</p>:results.items.length===0?<p>No matching channels.</p>:results.items.map(c=><div className="line" key={c.ID}>
      <CatalogLogo src={'/api/catalog/logo?channel='+c.ID}/>
      <div className="grow"><b>{c.Name}</b><small>{fmt.format(Math.max(0,c.Sources.length-1))} backups · {[...new Set(c.Sources.map(s=>data.providers.find(p=>p.ID===s.Provider)?.Name||s.Provider))].join(', ')}</small></div>
      {pending[c.ID]?<span role="status" className="pill green">Applying…</span>:<div className="browser-actions">
        {c.CanMove&&<><select value="" aria-label={'Move '+c.Name} onChange={e=>void update(c,{Category:e.target.value})}><option value="" disabled>Move to…</option>
          {regularCategories(data.categories).filter(other=>other.Key!==category.Key).map(other=><option key={other.Key} value={other.Key}>{nameOf(other)}</option>)}
        </select><form className="browser-actions" onSubmit={e=>{
          e.preventDefault()
          const order=Number(new FormData(e.currentTarget).get('order'))
          if(order!==c.Order)void update(c,{Order:order})
        }}><input className="sort-number" name="order" type="number" aria-label={'Sort order for '+c.Name} defaultValue={c.Order} required/><button className="ghost">Set order</button></form></>}
        <button className={'ghost'+(c.Hidden?'':' danger')} onClick={()=>void update(c,{Hidden:!c.Hidden})}>{c.Hidden?'Restore':'Hide channel'}</button>
      </div>}
    </div>)}
    {results&&<Pager page={page} setPage={setPage} total={results.total}/>}
  </div>
}

function MarketPicker({markets,market,onChange}:{markets:string[];market:string;onChange:(value:string)=>void}) {
  const [query,setQuery]=useState('')
  const [results,setResults]=useState<string[]|null>(null)
  const [failed,setFailed]=useState(false)
  useEffect(()=>{
    if(!query.trim())return
    let current=true
    const timer=setTimeout(()=>request<string[]>('markets?'+new URLSearchParams({q:query})).then(values=>{
      if(current)setResults(values)
    }).catch(()=>{if(current)setFailed(true)}),150)
    return ()=>{current=false;clearTimeout(timer)}
  },[query])
  const options=query.trim()&&!failed?(results??[]):markets
  return <>
    <Field label="Find a TV market" hint={failed?'Search unavailable; choose from the full list.':query.trim()?(results===null?'Searching…':results.length===0?'No markets found. Try a nearby city.':fmt.format(results.length)+' matching markets'):undefined}>
      <input type="search" value={query} placeholder="City, town, or market" onChange={e=>{setResults(null);setFailed(false);setQuery(e.target.value)}}/>
    </Field>
    <Field label="Market override"><select value={market} onChange={e=>onChange(e.target.value)}>
      <option value="">Automatic from ZIP</option>
      {market&&!options.includes(market)&&<option>{market}</option>}
      {options.map(name=><option key={name}>{name}</option>)}
    </select></Field>
  </>
}

function ActivityCenter({data}:{data:State}){
  const {ops,error}=useOperations(data)
  const [journal,set]=useState<Entry[]>([])
  const [failed,fail]=useState(false)
  const [kind,filter]=useState('')
  const [query,search]=useState('')
  const [limit,show]=useState(50)
  useEffect(()=>{
    let current=true
    request<Entry[]|null>('activity').then(log=>{if(current){set(log||[]);fail(false)}}).catch(()=>{if(current)fail(true)})
    return()=>{current=false}
  },[data])
  const names=new Map(data.providers.map(p=>[p.ID,p.Name]))
  const entries:Entry[]=[...journal,
    ...(data.alerts||[]).map(a=>({Kind:'Alert',Text:a.Text,At:a.Time,Warning:true,Provider:''})),
    ...(ops?.Incidents||[]).map(i=>({Kind:'Relay',At:i.At,Text:i.Channel+' · '+i.Reason+' · '+i.DurationMS+' ms',Provider:i.Provider,Warning:true}))]
  const rows=entries.filter(e=>(!kind||(kind==='Attention'?e.Warning:e.Kind===kind))&&[e.Text,names.get(e.Provider),e.Kind].join(' ').toLowerCase().includes(query.trim().toLowerCase())).sort((a,b)=>Date.parse(b.At)-Date.parse(a.At))
  return <>
    <Heading title="Activity" detail="Saved changes, catalog checks, alerts and playback interruptions."/>
    {(failed||error)&&<div className="banner error" role="alert">{failed?'Change history unavailable. ':''}{error?'Relay monitor unavailable.':''}</div>}
    <Card title={'Timeline · '+rows.length} caption="Newest first, local time. The last 300 catalog and settings events and 100 access changes are retained. Relay history resets on restart.">
      <div className="toolbar">
        <label className="search"><Search size={16}/><input type="search" aria-label="Search activity" placeholder="Search activity or provider" value={query} onChange={e=>{search(e.target.value);show(50)}}/></label>
        <select aria-label="Activity type" value={kind} onChange={e=>{filter(e.target.value);show(50)}}><option value="">All activity</option>{['Attention','Refresh','Settings','Access','Alert','Relay'].map(k=><option key={k}>{k}</option>)}</select>
      </div>
      {rows.slice(0,limit).map((e,i)=><div className="line cm-event" key={e.At+i}><Pill tone={e.Warning?'amber':'neutral'}>{e.Kind}</Pill><div className="grow"><b>{e.Provider?(names.get(e.Provider)||'Removed provider')+' · ':''}{e.Text}</b><small>{stamp(e.At)}</small></div></div>)}
      {!rows.length&&<Empty title="No matching activity">Try a different filter. New refresh history starts after this update.</Empty>}
      {limit<rows.length&&<button className="ghost" onClick={()=>show(limit+50)}>Show more</button>}
    </Card>
  </>
}

function ConfigForm({data,run,locals}:{data:State;run:Run;locals?:boolean}) {
  const [saving,save]=useState(false)
  const [feedback,report]=useState('')
  const [dirty,mark]=useState(false)
  const [zip,setZip]=useState(data.settings.ZIP)
  const [market,setMarket]=useState(data.settings.Market)
  const [spanish,setSpanish]=useState(data.settings.IncludeSpanish)
  const [passwordError,setPasswordError]=useState('')
  const [passwordNotice,setPasswordNotice]=useState('')
  const [changingPassword,setChangingPassword]=useState(false)
  const values=data.settings
  return <>
    {!locals&&<Heading title="Settings" detail="Each section saves separately. Home market and security have their own controls."/>}
    <Card title={locals?'Home market':'System configuration'} caption={locals?'Use the offline ZIP lookup or choose a TV market. Clear both to turn off the home Locals category.':'Use the HTTPS origin of your reverse proxy for remote clients.'}>
      <form className="form" aria-busy={saving} onChange={()=>{mark(true);report('')}} onSubmit={async e=>{
        e.preventDefault();if(saving)return
        const form=e.currentTarget,fd=new FormData(form)
        const body=locals?{...values,ZIP:zip.trim(),Market:market,IncludeSpanish:spanish,SaveHomeMarket:true}:{...values,SaveSystemOnly:true,PublicURL:String(fd.get('public')).trim(),GuideDays:Number(fd.get('days')),NtfyURL:String(fd.get('ntfy')).trim(),SportsSubgroups:fd.has('sports'),Include247:fd.has('always-on'),ClearNtfy:fd.has('clear')}
        save(true);report('')
        const ok=await run('settings','PUT',body,locals?'Home market settings saved':'Changes saved')
        save(false)
        if(ok){
          mark(false);report('Saved at '+new Date().toLocaleTimeString())
          for(const name of ['ntfy','clear']){
            const input=form.elements.namedItem(name)
            if(input instanceof HTMLInputElement){if(input.type==='checkbox')input.checked=false;else input.value=''}
          }
        }else report('Save not confirmed. Check the message above before retrying.')
      }}>
        <fieldset disabled={saving} className="provider-fields">
        {locals?<><Field label="ZIP code" hint={data.market?'Current market: '+data.market:values.ZIP?'This ZIP is outside the bundled market table.':undefined}><input value={zip} onChange={e=>setZip(e.target.value)} inputMode="numeric" placeholder="Five-digit ZIP"/></Field>
          <MarketPicker markets={data.markets} market={market} onChange={setMarket}/>
          <label className="check"><input type="checkbox" checked={spanish} onChange={e=>setSpanish(e.target.checked)}/> Include Spanish-language US stations</label></>:<>
          <h3>Endpoints and notifications</h3>
          <div className="form-grid">
            <Field label="Public base URL"><input name="public" type="url" defaultValue={values.PublicURL} placeholder="https://…"/></Field>
            <Field label="ntfy topic URL" hint={data.ntfy?'Configured. Leave blank to retain it.':'Optional. Alerts stay in-app if unconfigured.'}><input name="ntfy" type="url" placeholder="https://…"/></Field>
          </div>
          {data.ntfy&&<label className="check"><input type="checkbox" name="clear"/> Remove configured ntfy topic</label>}
          <h3>Guide and lineup</h3>
          <Field label="Guide lookahead (days)"><input name="days" type="number" required min="1" max="7" defaultValue={values.GuideDays}/></Field>
          <label className="check"><input type="checkbox" name="sports" defaultChecked={values.SportsSubgroups}/> Show league and team groups when identified</label>
          <label className="check"><input type="checkbox" name="always-on" defaultChecked={values.Include247}/> Include 24/7 channels in the default device lineup</label>
        </>}
        </fieldset>
        <div className="provider-submit"><button disabled={saving} className="primary"><CircleCheck size={16}/> {saving?'Saving…':locals?'Save home market':'Save settings'}</button>
        <span role="status">{saving?'Updating lineup…':feedback||(dirty?'Unsaved changes':'')}</span></div>
      </form>
    </Card>
    {!locals&&<Card title="Admin password" caption="You’ll be asked to sign in again after changing your password.">
      <form className="form" aria-busy={changingPassword} onSubmit={async e=>{
        e.preventDefault()
        setPasswordError('')
        setPasswordNotice('')
        const passwordForm=e.currentTarget
        const fd=new FormData(passwordForm)
        const CurrentPassword=String(fd.get('current'))
        const NewPassword=String(fd.get('new'))
        if(NewPassword!==fd.get('confirm')){setPasswordError('New passwords do not match');return}
        setChangingPassword(true)
        try{
          await request('settings/password','PUT',{CurrentPassword,NewPassword})
          setPasswordNotice('Password changed. You are still signed in here; other browsers need the new password.')
          setChangingPassword(false)
          passwordForm.reset()
        }catch(e){setPasswordError((e as Error).message);setChangingPassword(false)}
      }}>
        <div className="form-grid">
          <Field label="Current password"><input type="password" name="current" autoComplete="current-password" required/></Field>
          <Field label="New password"><input type="password" name="new" autoComplete="new-password" minLength={12} required/></Field>
          <Field label="Confirm new password"><input type="password" name="confirm" autoComplete="new-password" minLength={12} required/></Field>
        </div>
        {passwordError&&<div className="banner error" role="alert">{passwordError}</div>}
        {passwordNotice&&<div className="banner" role="status">{passwordNotice}</div>}
        <button className="primary" disabled={changingPassword}><ShieldCheck size={16}/> {changingPassword?'Changing…':'Change password'}</button>
      </form>
    </Card>}
  </>
}

function DeviceForm({path,method='PUT',makeBody,children,label,reset,onSaved,className='form'}:{path:string;method?:string;makeBody:(fd:FormData)=>unknown;children?:ReactNode;label:string;reset?:boolean;onSaved?:(result:Secret)=>void;className?:string}) {
  const submitting=useRef(false)
  const [pending,setPending]=useState(false)
  const [feedback,setFeedback]=useState({error:false,text:''})
  return <form className={className} aria-busy={pending} onSubmit={async e=>{
    e.preventDefault()
    if(submitting.current)return
    const form=e.currentTarget
    submitting.current=true;setPending(true);setFeedback({error:false,text:''})
    try {
      const result=await request<Secret>(path,method,makeBody(new FormData(form)))
      onSaved?.(result)
      setFeedback({error:false,text:label==='Create device'?'Device created.':'Saved.'})
      if(reset)form.reset()
    } catch(e) {setFeedback({error:true,text:(e as Error).message})}
    finally {submitting.current=false;setPending(false)}
  }}>
    {children}
    <div className="toolbar"><button className="primary" disabled={pending}>{pending&&<RefreshCw className="device-spinner" size={15}/>} {pending?'Saving…':label}</button>
      {feedback.text&&<small role={feedback.error?'alert':'status'} className={feedback.error?'device-error':''}>{feedback.text}</small>}
    </div>
  </form>
}

function SubscriptionLength() {
  const [kind,setKind]=useState('0')
  return <><label>Subscription length<select name="Months" value={kind} onChange={e=>setKind(e.target.value)}>
    <option value="0">Unlimited</option>{[1,3,6,12,24].map(n=><option value={n} key={n}>{n} {n===1?'month':'months'}</option>)}<option value="custom">Custom date</option>
  </select></label>
  {kind==='custom'&&<label>Active through (UTC)<input type="date" name="Expiry" required/></label>}</>
}

const subscriptionFields=(fd:FormData)=>({Start:String(fd.get('Start')||''),Expiry:String(fd.get('Expiry')||''),Notes:String(fd.get('Notes')||''),Suspended:fd.has('Suspended')})
const durationFields=(fd:FormData)=>({Months:Number(fd.get('Months'))||0,Expiry:String(fd.get('Expiry')||'')})
const newDeviceRequestID=()=>Array.from(crypto.getRandomValues(new Uint8Array(16)),x=>x.toString(16).padStart(2,'0')).join('')

function DevicePassword() {
  return <label>Password (optional)<input name="Password" type="password" autoComplete="new-password" placeholder="Generate automatically"/><small>At least 8 characters, or leave blank to generate one.</small></label>
}

function DeviceCredentials({base,secret,dismiss}:{base:string;secret:Secret;dismiss:()=>void}) {
  const [copied,setCopied]=useState('')
  const query=new URLSearchParams(secret).toString()
  const entries=[['Xtream server',base],['Username',secret.username],['Password',secret.password],['M3U URL',base+'/output/m3u?'+query],['XMLTV URL',base+'/output/epg?'+query],['Xtream API URL',base+'/player_api.php?'+query]]
  async function copy(label:string,value:string) {
    try {
      if(navigator.clipboard)await navigator.clipboard.writeText(value)
      else {
        const input=document.createElement('textarea')
        input.value=value;input.style.position='fixed';input.style.opacity='0';document.body.appendChild(input);input.select()
        try {if(!document.execCommand('copy'))throw new Error('Clipboard unavailable')}
        finally {input.remove()}
      }
      setCopied(label+' copied')
    } catch {setCopied('Clipboard unavailable. Select the value to copy it.')}
  }
  return <div className="banner credentials"><ShieldCheck size={20}/><div className="grow"><h3>Save these credentials now</h3><p>The password is shown only once.</p><dl>{entries.map(([label,value])=><div key={label}><dt>{label}</dt><dd>{value}</dd><button className="ghost" aria-label={'Copy '+label} onClick={()=>void copy(label,value)}>Copy</button></div>)}</dl><small role="status">{copied}</small></div><button className="icon" aria-label="Dismiss device credentials" onClick={dismiss}><X size={17}/></button></div>
}

type AccountFilter = 'all'|'active'|'expiring'|'expired'|'suspended'|'streaming'
type AccountSort = 'name'|'status'|'expiry'|'streams'|'seen'
const accountFilters:Record<AccountFilter,string> = {all:'All accounts',active:'Active',expiring:'Expiring in 7 days',expired:'Expired',suspended:'Suspended',streaming:'Streaming now'}
const isExpiring=(a:Account)=>a.Status==='Active'&&a.DaysLeft!==null&&a.DaysLeft<=7
const isStreaming=(a:Account)=>a.ActiveStreams>0
function compareAccounts(a:Account,b:Account,key:AccountSort) {
  switch(key) {
    case 'name':return a.Name.localeCompare(b.Name)
    case 'status':return a.Status.localeCompare(b.Status)
    case 'expiry':return (a.Expiry||'9999-12-31').localeCompare(b.Expiry||'9999-12-31')
    case 'streams':return a.ActiveStreams-b.ActiveStreams
    case 'seen':return (a.LastSeen||'').localeCompare(b.LastSeen||'')
  }
}

function Devices({data,run}:View) {
  const [secret,setSecret]=useState<Secret>()
  const [accounts,setAccounts]=useState<Accounts>()
  const [readError,setReadError]=useState('')
  const [version,refresh]=useState(0)
  const [createVersion,resetCreate]=useState(0)
  const [search,setSearch]=useState('')
  const [filter,setFilter]=useState<AccountFilter>('all')
  const [sort,setSort]=useState<{key:AccountSort;descending:boolean}>({key:'name',descending:false})
  const [opened,setOpened]=useState<string>()
  const createRequest=useRef({body:'',id:''})
  const saved=(credentials?:Secret)=>{if(credentials?.password)setSecret(credentials);refresh(v=>v+1)}
  useEffect(()=>{
    let mounted=true
    const update=()=>void request<Accounts>('accounts').then(result=>{
      if(mounted){setAccounts(result);setReadError('')}
    }).catch(e=>{if(mounted)setReadError(e.message)})
    update()
    const timer=window.setInterval(update,5000)
    return ()=>{mounted=false;window.clearInterval(timer)}
  },[version,data.devices.length])
  const accountRows=accounts?.accounts??[]
  const summaries:[AccountFilter,number][]=[['all',accountRows.length],['active',accountRows.filter(a=>a.Status==='Active').length],['streaming',accountRows.filter(isStreaming).length],['expiring',accountRows.filter(isExpiring).length]]
  const matchesFilter=(a:Account)=>filter==='all'||(filter==='streaming'?isStreaming(a):filter==='expiring'?isExpiring(a):a.Status.toLowerCase()===filter)
  const query=search.trim().toLowerCase()
  const visible=accountRows.filter(a=>matchesFilter(a)&&(!query||[a.Name,a.Username,a.IP,a.Notes].some(s=>s.toLowerCase().includes(query))))
    .sort((a,b)=>(sort.descending?-1:1)*compareAccounts(a,b,sort.key)||a.Username.localeCompare(b.Username))
  const activeAccount=visible.find(a=>a.Username===opened)
  const activeDevice=activeAccount&&data.devices.find(d=>d.Username===activeAccount.Username)
  const sortable=(key:AccountSort,label:string)=><th scope="col" aria-sort={sort.key!==key?'none':sort.descending?'descending':'ascending'}><button className="account-sort" onClick={()=>setSort(s=>({key,descending:s.key===key?!s.descending:key==='streams'||key==='seen'}))}>{label} {sort.key===key&&(sort.descending?'↓':'↑')}</button></th>
  return <>
    <Heading title="Users & devices" detail="Give each viewer separate credentials, access dates and stream limits."/>
    {secret&&<DeviceCredentials key={secret.password} base={data.base} secret={secret} dismiss={()=>setSecret(undefined)}/>}
    {accounts&&<div className="cm-strip panel">
      <button onClick={()=>{setFilter('streaming');setSearch('')}}><strong>{accountRows.reduce((n,a)=>n+a.LiveStreams,0)}</strong>Live connections</button>
      <button onClick={()=>{setFilter('streaming');setSearch('')}}><strong>{accountRows.reduce((n,a)=>n+a.VODStreams,0)}</strong>VOD connections</button>
      <div><strong>{accountRows.filter(a=>a.MaxStreams>0&&a.ActiveStreams>=a.MaxStreams).length}</strong>At stream limit</div>
      <div><strong>{accountRows.filter(a=>!a.MaxStreams).length}</strong>Unlimited accounts</div>
    </div>}
    <details className="cm-add"><summary>Add a device</summary>
    <Card title="New device" caption="Choose a password or leave it blank to generate one. Dates use UTC.">
      <DeviceForm path="devices" method="POST" label="Create device" reset makeBody={fd=>{
        const body={...Object.fromEntries(fd),...subscriptionFields(fd),...durationFields(fd),MaxStreams:Number(fd.get('MaxStreams'))}
        const key=JSON.stringify(body)
        if(createRequest.current.body!==key)createRequest.current={body:key,id:newDeviceRequestID()}
        return {...body,RequestID:createRequest.current.id}
      }} onSaved={credentials=>{saved(credentials);createRequest.current={body:'',id:''};resetCreate(v=>v+1)}}>
        <div className="form-grid"><label>Device label<input name="Name" required placeholder="Living Room"/></label>
          <label>Username<input name="Username" pattern="[a-zA-Z0-9_\-]{1,40}" required placeholder="living-room"/></label>
          <DevicePassword/>
          <label>Copy lineup and VOD filters<select name="CopyAccessFrom"><option value="">Default access</option>{data.devices.map(d=><option key={d.Username} value={d.Username}>{d.Name} ({d.Username})</option>)}</select><small>Includes idle slot visibility. Adult access stays off. Credentials and limits are separate.</small></label>
          <label>Maximum concurrent streams (0 = unlimited)<input name="MaxStreams" type="number" min={0} max={100} required defaultValue={0}/></label>
          <label>Start date (optional)<input name="Start" type="date"/></label><SubscriptionLength key={createVersion}/>
          <label>Notes (optional)<textarea name="Notes" maxLength={4096}/></label>
        </div>
      </DeviceForm>
    </Card>
    </details>
    <Card title="Accounts" caption="Playback and last-seen activity refresh every 5 seconds. Last-seen IP is the connecting address.">
      {readError&&<p className="device-error" role="alert">{readError}</p>}
      {!accounts?<p role="status">Loading accounts…</p>:<>
        <div className="account-summary">{summaries.map(([kind,count])=><button className="ghost" key={kind} aria-pressed={filter===kind} onClick={()=>{setFilter(kind);setOpened(undefined)}}><b>{fmt.format(count)}</b> {accountFilters[kind]}</button>)}</div>
        <div className="toolbar"><label className="search"><Search size={16}/><input aria-label="Search accounts" placeholder="Search name, username, notes or IP" value={search} onChange={e=>{setSearch(e.target.value);setOpened(undefined)}}/></label>
          <select aria-label="Filter accounts" value={filter} onChange={e=>{setFilter(e.target.value as AccountFilter);setOpened(undefined)}}>{Object.entries(accountFilters).map(([key,label])=><option key={key} value={key}>{label}</option>)}</select>
          <small>{visible.length} of {accountRows.length} accounts</small>
        </div>
        {visible.length?<div className="account-scroll"><table className="account-table"><thead><tr>
          {sortable('name','Account')}{sortable('status','Status')}{sortable('expiry','Active through')}{sortable('streams','Streams')}{sortable('seen','Last seen')}
        </tr></thead><tbody>{visible.map(account=><Fragment key={account.Username}><tr className={opened===account.Username?'selected':''}>
          <td><button className="account-sort" aria-expanded={opened===account.Username} aria-controls={opened===account.Username?'device-account-drawer':undefined} onClick={()=>setOpened(old=>old===account.Username?undefined:account.Username)}><b>{account.Name}</b><small>{account.Username} · {opened===account.Username?'Close details':'Open details'}</small></button></td>
          <td><Pill tone={isExpiring(account)?'amber':account.Status==='Active'?'green':'neutral'}>{account.Status}</Pill>
            {account.MaxStreams>0&&account.ActiveStreams>=account.MaxStreams&&<small>Stream limit reached</small>}
            {data.devices.filter(d=>d.Username===account.Username).map(d=><small key={d.Username}>{d.Categories==null?'Default lineup':d.Categories.length+' categories'} · {d.IncludeAdult?'Adult on':'Adult off'} · {d.VOD?.Hidden?.length||0} VOD groups hidden</small>)}
          </td>
          <td>{account.Expiry||'Never'}{account.DaysLeft!==null&&<><small>{account.DaysLeft} days left</small><meter className="account-meter" aria-label="Days remaining, up to 30" value={Math.min(account.DaysLeft,30)} max={30} low={7} optimum={30}/></>}</td>
          <td>{account.ActiveStreams} / {account.MaxStreams||'Unlimited'}{account.MaxStreams>0&&<meter className="account-meter" aria-label="Stream slots in use" value={Math.min(account.ActiveStreams,account.MaxStreams)} max={account.MaxStreams} high={account.MaxStreams} optimum={0}/>}<small>{account.LiveStreams} live · {account.VODStreams} VOD</small></td>
          <td>{account.LastSeen?stamp(account.LastSeen):'Not yet'}</td>
        </tr>{activeDevice&&activeAccount?.Username===account.Username&&<tr><td className="account-drawer" colSpan={5} id="device-account-drawer"><div role="region" aria-label={account.Name+' details'}><AccountDetails d={activeDevice} account={account} data={data} run={run} saved={saved} close={()=>setOpened(undefined)}/></div></td></tr>}</Fragment>)}</tbody></table></div>:<p>{accountRows.length?'No accounts match.':'No accounts yet.'}</p>}
        <p className="account-providers">Provider connections in use (shared): {Object.entries(accounts.providers).map(([name,count])=>name+': '+count).join(' · ')||'None'}</p>
      </>}
    </Card>
  </>
}

function AccountDetails({d,account,data,run,saved,close}:{d:Device;account:Account;data:State;run:View['run'];saved:(credentials?:Secret)=>void;close:()=>void}) {
  return <><div className="toolbar"><div className="grow"><h3>{account.Name}</h3><small>{account.Username} · Last seen IP: {account.IP||'—'}</small>{account.Notes&&<p>{account.Notes}</p>}</div>
    <button className="ghost danger" onClick={()=>{if(confirm('Revoke this device’s access?'))void run('devices/'+d.Username,'DELETE')}}>Revoke</button><button className="ghost" onClick={close}>Close details</button></div>
    <div className="toolbar"><b>Watching now:</b> {account.Watching.length?account.Watching.map((watch,i)=><Pill key={i}>{watch.Kind}: {watch.Title}{watch.Provider&&' · '+watch.Provider}{watch.Count>1&&' ×'+watch.Count}</Pill>):'Nothing playing'}</div>
        <details open><summary>Subscription and account actions</summary>
          <DeviceForm path={'devices/'+d.Username+'/subscription'} label="Save subscription" key={JSON.stringify([account.Start,account.Expiry,account.Suspended,account.Notes])} makeBody={subscriptionFields} onSaved={saved}>
            <div className="form-grid"><label>Start date<input type="date" name="Start" defaultValue={account.Start}/></label><label>Active through (UTC, blank = never)<input type="date" name="Expiry" defaultValue={account.Expiry}/></label>
              <label>Notes<textarea name="Notes" maxLength={4096} defaultValue={account.Notes}/></label><label className="check"><input type="checkbox" name="Suspended" defaultChecked={account.Suspended}/> Suspend account</label></div>
          </DeviceForm>
          <DeviceForm path={'devices/'+d.Username+'/extend'} method="POST" label="Extend subscription" makeBody={durationFields} onSaved={saved}><SubscriptionLength/></DeviceForm>
          <div className="toolbar"><DeviceForm path={'devices/'+d.Username+'/reset-password'} method="POST" label="Reset password" reset makeBody={fd=>({Password:String(fd.get('Password'))})} onSaved={saved}><DevicePassword/></DeviceForm>
            <DeviceForm path={'devices/'+d.Username+'/kick'} method="POST" label="Kick streams" makeBody={()=>({})} onSaved={saved}/></div>
        </details>
        <details><summary>Playback · {d.Playback.Quality||'Auto'} · {d.Playback.MaxStreams||'Unlimited'}</summary>
          <DeviceForm path={'devices/'+d.Username+'/playback'} label="Save playback profile" key={JSON.stringify(d.Playback)} onSaved={saved} makeBody={fd=>({
            Quality:String(fd.get('quality')),MaxStreams:Number(fd.get('limit')),NormalizeTimestamps:fd.has('normalize')
          })}>
            <div className="form-grid">
              <label>Live quality<select name="quality" defaultValue={d.Playback.Quality}>
                <option value="">Auto (raw first)</option><option>Original</option><option>1080p</option><option>720p</option><option>480p</option>
              </select></label>
              <label>Maximum concurrent streams (0 = unlimited)<input name="limit" type="number" min={0} max={100} required defaultValue={d.Playback.MaxStreams}/></label>
            </div>
            <label><input name="normalize" type="checkbox" defaultChecked={d.Playback.NormalizeTimestamps}/> Normalize timestamps on original-quality live streams (remux only)</label>
          </DeviceForm>
        </details>
        <details><summary>Playlist profile · {d.Categories===null?'Default':d.Categories.length+' selected'}</summary>
          <button type="button" className="ghost" role="switch" aria-checked={d.IncludeAdult} onClick={()=>void run('devices/'+d.Username+'/adult','PUT',{IncludeAdult:!d.IncludeAdult},'Adult lineup setting saved')}>Include adult: {d.IncludeAdult?'On':'Off'}</button>
          <button type="button" className="ghost" role="switch" aria-checked={d.IncludeIdleEventSlots} onClick={()=>void run('devices/'+d.Username+'/idle-slots','PUT',{IncludeIdleEventSlots:!d.IncludeIdleEventSlots},'Idle event slot setting saved')}>Include idle event slots: {d.IncludeIdleEventSlots?'On':'Off'}</button>
          <DeviceForm path={'devices/'+d.Username} label="Save selected categories" key={JSON.stringify(d.Categories)} makeBody={fd=>({Categories:fd.getAll('category')})}>
            <div className="form-grid">{data.categories.filter(c=>!c.Hidden).map(c=><label className="check" key={c.Key}><input type="checkbox" name="category" value={c.Key} defaultChecked={d.Categories?.includes(c.Key) ?? (c.Key!=='247'||data.settings.Include247)}/>{c.Override||c.Name}</label>)}</div>
            <button type="button" className="ghost" onClick={()=>void run('devices/'+d.Username,'PUT',{Categories:null},'Default lineup restored')}>Use default lineup</button>
          </DeviceForm>
        </details>
        <details><summary>Movies &amp; Series profile</summary>
          <DeviceForm path={'devices/'+d.Username+'/vod'} label="Save VOD categories" key={JSON.stringify(d.VOD.Hidden)} makeBody={fd=>{
            const selected=new Set(fd.getAll('vod'))
            return {Hidden:data.vodCategories.filter(c=>!selected.has(c.Key)).map(c=>c.Key)}
          }}>
            {[false,true].map(series=><fieldset key={String(series)}><legend>{series?'Series':'Movies'}</legend>
              <div className="form-grid">{data.vodCategories.filter(c=>c.Series===series).map(c=><label className="check" key={c.Key}><input type="checkbox" name="vod" value={c.Key} defaultChecked={!d.VOD.Hidden?.includes(c.Key)}/>{c.Name}</label>)}</div>
            </fieldset>)}
          </DeviceForm>
        </details>
  </>
}

createRoot(document.getElementById('root')!).render(<App/>)
