import { Fragment, Suspense, lazy, useEffect, useId, useRef, useState } from 'react'
import { createRoot } from 'react-dom/client'
import type { FormEvent, ReactNode } from 'react'
import { Activity, ArrowRight, Bell, Boxes, ChevronLeft, ChevronRight, CircleCheck, Globe2, Layers, ListFilter, Monitor, Plus, RadioTower, RefreshCw, Search, Server, Settings2, ShieldCheck, Split, Tv, X } from 'lucide-react'
import './style.css'

const EmojiPicker = lazy(()=>import('./EmojiPicker'))

type Provider = {ID:string;Name:string;Kind:string;Origin:string;Enabled:boolean;HasEPG:boolean;Error:string;GuideError:string;Priority:number;RefreshMinutes:number;MaxConnections:number;Streams:number;GuideChannels:number;Active:number;AccountMax:number;AccountStatus:string;AccountTrial:boolean;Expiry:number;LastSuccess:string;Next:string}
type Category = {Key:string;Name:string;Override:string;Number:number;Order:number;Hidden:boolean;Dynamic:boolean;FirstSeen:string;LastSeen:string}
type Source = {ID:string;Provider:string;Name:string;Group:string;TVG:string;Match:string;Placement:string}
type HiddenSource = {ID:string;Provider:string;Name:string;Group:string;Reason:string;Detail:string;Canonical:string;Channel:number}
type LineupRule = {Kind:string;Pattern:string;Decision:string;Category:string}
type Channel = {ID:number;Name:string;Sources:Source[];Categories:string[];Programmes:number;Hidden:boolean;CanMove:boolean;Order:number}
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
type State = {providers:Provider[];channels:number;sources:number;review:number;epg:number;categories:Category[];categoryCounts:Record<string,number>;categoryAliases:CategoryAlias[]|null;categoryMergeSuggestions:CategoryMerge[];settings:Config;devices:Device[];alerts:{Time:string;Text:string}[]|null;rules:Record<string,string>;ruleLabels:Record<string,string>;lineupRules:LineupRule[]|null;market:string;markets:string[];ntfy:boolean;base:string;vodCategories:VODCategory[]}
type Page<T> = {items:T[];total:number}

const nav = [
  {id:'dashboard', name:'Overview',icon:Activity}, {id:'providers',name:'Providers',icon:Server},
  {id:'channels',name:'Channels',icon:Tv}, {id:'review',name:'Review queue',icon:ListFilter},
  {id:'hidden',name:'Hidden',icon:Search},
  {id:'categories',name:'Categories',icon:Layers}, {id:'locals',name:'Locals',icon:Globe2},
  {id:'devices',name:'Devices',icon:Monitor}, {id:'settings',name:'Settings',icon:Settings2},
  {id:'alerts',name:'Alerts',icon:Bell},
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
  const [data,setData]=useState<State>()
  const [section,setSection]=useState<Section>(()=>nav.find(n=>n.id===location.hash.slice(1))?.id || 'dashboard')
  const [notice,setNotice]=useState('')
  const [problem,setProblem]=useState('')
  const [live,setLive]=useState(false)
  const reload=async()=>setData(await request<State>('state'))
  useEffect(()=>{
    reload().catch(e=>setProblem(e.message))
    const es=new EventSource('/api/events')
    es.onopen=()=>setLive(true)
    es.onerror=()=>setLive(false)
    es.onmessage=()=>reload().catch(e=>setProblem(e.message))
    const onHash=()=>setSection(nav.find(n=>n.id===location.hash.slice(1))?.id || 'dashboard')
    window.addEventListener('hashchange',onHash)
    return ()=>{es.close();window.removeEventListener('hashchange',onHash)}
  },[])
  const go=(next:Section)=>{location.hash=next;setSection(next)}
  const run=async<T,>(path:string,method:string,body?:unknown,message='Changes saved')=>{
    setProblem('')
    setNotice('')
    try {
      const result=await request<T>(path,method,body)
      setNotice(message)
      await reload()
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
      <a href="#dashboard" className="brand"><img src="/mesh.svg" width="42" height="42" alt=""/><span>Chan<span className="brand-accent">Mesh</span><small>CONTROL PLANE</small></span></a>
      <div className="nav-group">WORKSPACE</div>
      <nav>{nav.map(({id,name,icon:Icon})=><div key={id}>{id==='devices'&&<div className="nav-group secondary">SYSTEM</div>}<a className={section===id?'active':''} href={'#'+id} aria-current={section===id?'page':undefined}><Icon size={17}/><span>{name}</span>{id==='review'&&!!data?.review&&<small>{fmt.format(data.review)}</small>}</a></div>)}</nav>
      <div className="rail-bottom"><span className={'dot '+(live?'':'offline')}/><div>{live?'Live connection':'Connecting'}<small>Self-hosted workspace</small></div></div>
    </aside>
    <main className="workspace">
      <div className="top"><span>Workspace <ChevronRight size={13}/> <b>{title}</b></span><Pill tone={live?'green':'neutral'}><span className="dot"/>{live?'Live updates':'Reconnecting'}</Pill></div>
      <div className="content">
        {problem&&<div className="banner error" role="alert">{problem}<button title="Dismiss error" className="icon" onClick={()=>setProblem('')}><X size={17}/></button></div>}
        {!data?<Empty icon={Activity} title="Connecting to ChanMesh">Loading your workspace…</Empty>:<>
          {section==='dashboard'&&<Dashboard data={data} go={go}/>}
          {section==='providers'&&<Providers data={data} run={run}/>}
          {section==='channels'&&<Channels key="channels" data={data} run={run} fail={setProblem}/>}
          {section==='hidden'&&<Hidden data={data} run={run} fail={setProblem}/>}
          {section==='review'&&<Reviews data={data} run={run} fail={setProblem} change={change}/>}
          {section==='categories'&&<Categories data={data} fail={setProblem} change={change}/>}
          {section==='locals'&&<><ConfigForm data={data} run={run} locals/><Channels key="locals" data={data} run={run} fail={setProblem} locals/></>}
          {section==='devices'&&<Devices data={data} run={run}/>}
          {section==='settings'&&<><ConfigForm data={data} run={run}/><ConfigForm data={data} run={run} locals/></>}
          {section==='alerts'&&<><Heading title="Alerts" detail="Provider health, guide issues, and newly discovered categories."/><ActivityList data={data}/></>}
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

function Dashboard({data,go}:{data:State;go:(s:Section)=>void}) {
  const coverage=data.channels?Math.round(data.epg/data.channels*100):0
  return <>
    <div className="hero"><div className="hero-copy"><div className="eyebrow"><RadioTower size={15}/> IPTV CONTROL PLANE</div>
      <h1>Your channel network.</h1><p>Many sources. One lineup. Keep your live TV catalog, program guide, and devices in sync from one workspace.</p>
      <button className="primary" onClick={()=>go('providers')}><Server size={16}/> Manage providers <ArrowRight size={15}/></button>
    </div><div className="mesh-art" aria-hidden="true"><div className="orbit one"/><div className="orbit two"/><div className="orbit three"/><img src="/mesh.svg" alt=""/><i/><i/><i/></div></div>
    <div className="stats">
      {[
        {title:'Canonical channels',value:data.channels,detail:'One identity per matched station',icon:Tv},
        {title:'Source streams',value:data.sources,detail:fmt.format(data.providers.length)+' configured providers',icon:Boxes},
        {title:'Guide coverage',value:coverage,suffix:'%',detail:fmt.format(data.epg)+' channels with guide data',icon:Activity},
        {title:'Needs review',value:data.review,detail:'Provider groups with unclear language',icon:ListFilter},
      ].map(({title,value,suffix,detail,icon:Icon})=><div className="stat panel" key={title}><span className="tile-icon"><Icon size={19}/></span><span className="stat-title">{title}</span><strong>{fmt.format(value)}{suffix}</strong><small>{detail}</small></div>)}
    </div>
    <div className="dash-grid">
      <Card title="Provider health" caption="Metadata refresh and account status" action={<button className="ghost" onClick={()=>go('providers')}>Details <ArrowRight size={14}/></button>}>
        {data.providers.length?data.providers.map(p=><div className="line" key={p.ID}><span className="tile-icon"><Server size={16}/></span><div className="grow min-w-0"><b>{p.Name}</b><small>{fmt.format(p.Streams)} sources · {p.Kind.toUpperCase()}</small></div><Health p={p}/></div>):<Empty icon={Server} title="No providers connected">Add a provider to build your lineup.</Empty>}
      </Card>
      <ActivityList data={data} short action={<button className="ghost" onClick={()=>go('alerts')}>View all <ArrowRight size={14}/></button>}/>
    </div>
  </>
}

function ActivityList({data,action,short}:{data:State;action?:ReactNode;short?:boolean}) {
  const alerts=[...(data.alerts||[])].reverse().slice(0,short?5:100)
  return <Card title="Activity feed" caption="Changes detected by ChanMesh" action={action}>
    {alerts.length?alerts.map((a,i)=><div className="line" key={a.Time+i}><span className="tile-icon"><Bell size={16}/></span><div className="grow"><b>{a.Text}</b><small>{stamp(a.Time)}</small></div></div>):<Empty icon={Bell} title="Nothing to report">New categories and provider issues will appear here.</Empty>}
  </Card>
}

function Health({p}:{p:Provider}) {
  return <Pill tone={!p.Enabled?'neutral':p.Error||p.GuideError?'amber':p.LastSuccess.startsWith('0001')?'neutral':'green'}>{!p.Enabled?'Disabled':p.Error?'Refresh error':p.GuideError?'Guide error':p.LastSuccess.startsWith('0001')?'Pending':'Healthy'}</Pill>
}

function Providers({data,run}:View) {
  const [edit,setEdit]=useState<Provider|null>()
  const [busy,setBusy]=useState('')
  const submit=async(e:FormEvent<HTMLFormElement>)=>{
    e.preventDefault()
    const fd=new FormData(e.currentTarget)
    const form=Object.fromEntries(fd)
    const values={...form,Enabled:fd.has('Enabled'),ClearEPG:fd.has('ClearEPG'),Priority:Number(form.Priority),RefreshMinutes:Number(form.RefreshMinutes),MaxConnections:Number(form.MaxConnections)}
    if(await run(edit?'providers/'+edit.ID:'providers',edit?'PUT':'POST',values,'Provider saved'))setEdit(undefined)
  }
  return <>
    <Heading title="Providers" detail="Manage source catalogs and their refresh schedules." action={<button className="primary" onClick={()=>setEdit(null)}><Plus size={17}/> Add provider</button>}/>
    {edit!==undefined&&<Card title={edit?'Edit '+edit.Name:'Connect a provider'} caption="Passwords and full URLs are encrypted and never displayed." action={<button className="icon" aria-label="Close provider editor" onClick={()=>setEdit(undefined)}><X size={20}/></button>}>
      <form className="form" onSubmit={submit} key={edit?.ID||'new'}>
        <div className="form-grid">
          <Field label="Provider name"><input name="Name" defaultValue={edit?.Name} required placeholder="Provider label"/></Field>
          <Field label="Provider type"><select name="Kind" defaultValue={edit?.Kind||'xtream'}><option value="xtream">Xtream Codes</option><option value="m3u">M3U + XMLTV</option></select></Field>
          <Field label="Server or M3U URL" hint={edit?'Leave blank to keep the current URL.':undefined}><input type="url" name="URL" required={!edit} placeholder="https://…"/></Field>
          <Field label="Custom XMLTV URL" hint={edit?.HasEPG?'Custom guide configured. Leave blank to keep it.':'Optional for Xtream; configure an XMLTV URL for M3U guide data.'}><input type="url" name="EPG" placeholder="https://…"/></Field>
          <Field label="Xtream username"><input name="Username" autoComplete="off"/></Field>
          <Field label="Xtream password"><input type="password" name="Password" autoComplete="new-password"/></Field>
          <Field label="Refresh interval (minutes)"><input type="number" name="RefreshMinutes" min="30" max="1440" defaultValue={edit?.RefreshMinutes||60}/></Field>
          <Field label="Priority" hint="Higher values rank this provider first."><input type="number" name="Priority" min="0" max="100" defaultValue={edit?.Priority||0}/></Field>
          <Field label="Max connections override" hint="Blank uses the provider’s limit, or one if unknown."><input type="number" name="MaxConnections" min="1" max="100" defaultValue={edit?.MaxConnections||''}/></Field>
        </div>
        <label className="check"><input type="checkbox" name="Enabled" defaultChecked={edit?.Enabled??true}/> Enabled</label>
        {edit?.HasEPG&&<label className="check"><input type="checkbox" name="ClearEPG"/> Remove custom guide URL</label>}
        <button className="primary" type="submit"><CircleCheck size={16}/> Save provider</button>
      </form>
    </Card>}
    <Card title="Connected providers" caption="Refreshes fetch catalogs and guide metadata only.">
      {data.providers.length?data.providers.map(p=><div key={p.ID} className="line provider-line">
        <span className="tile-icon"><Server size={17}/></span>
        <div className="grow"><b>{p.Name}</b><small>{p.Kind.toUpperCase()} · {p.Origin} · {fmt.format(p.Streams)} sources · {fmt.format(p.GuideChannels)} guide IDs</small>
          <small>Last successful: {stamp(p.LastSuccess)} · Next: {p.Enabled?stamp(p.Next):'Paused'}</small>
          {p.Kind==='xtream'&&<small>{p.AccountStatus||'Status unknown'}{p.AccountTrial?' (trial)':''} · {p.Active}/{p.AccountMax||'—'} active · Expires {p.Expiry?new Date(p.Expiry*1000).toLocaleDateString():'—'}</small>}
          {(p.Error||p.GuideError)&&<small className="warn">{[p.Error,p.GuideError].filter(Boolean).join(' · ')}</small>}
        </div>
        <Health p={p}/>
        <button disabled={!p.Enabled||busy===p.ID} className="ghost" onClick={async()=>{setBusy(p.ID);await run('refresh/'+p.ID,'POST',{},'Refresh finished');setBusy('')}}><RefreshCw size={15}/> Refresh</button>
        <button className="ghost" onClick={()=>setEdit(p)}>Edit</button>
        <button className="ghost danger" onClick={()=>{if(confirm('Remove this provider and its sources?'))void run('providers/'+p.ID,'DELETE')}}>Remove</button>
      </div>):<Empty icon={Server} title="No providers connected">Connect an Xtream or M3U source to get started.</Empty>}
    </Card>
  </>
}

function Pager({page,setPage,total}:{page:number;setPage:(p:number)=>void;total:number}) {
  return <div className="pager"><span>{total?fmt.format(page*50+1)+'–'+fmt.format(Math.min(total,page*50+50)):'0'} of {fmt.format(total)}</span><button className="icon" aria-label="Previous page" disabled={page<1} onClick={()=>setPage(page-1)}><ChevronLeft size={17}/></button><button className="icon" aria-label="Next page" disabled={(page+1)*50>=total} onClick={()=>setPage(page+1)}><ChevronRight size={17}/></button></div>
}

const matchReasons:Record<string,string> = {forced:'Manual assignment',epg:'Matching guide',tvg:'Matching guide ID',station:'Call sign',local:'Station and market','home-network':'Home network',event:'Matching event',slot:'Matching slot identity',name:'Matching normalized name'}

function Channels({data,run,fail,locals}:{data:State;run:Run;fail:(s:string)=>void;locals?:boolean}) {
  const [q,query]=useState('')
  const [category,filter]=useState(locals?'locals:*':'')
  const [page,setPage]=useState(0)
  const [results,setResults]=useState(arrayPage<Channel>)
  const [opened,open]=useState<number>()
  const [merge,setMerge]=useState('')
  useEffect(()=>{
    let current=true
    const timer=setTimeout(()=>request<Page<Channel>>('channels?'+new URLSearchParams({q,category,offset:String(page*50)})).then(res=>{if(current)setResults(res)}).catch(e=>{if(current)fail(e.message)}),120)
    return()=>{current=false;clearTimeout(timer)}
  },[q,category,page,data])
  const categories=data.categories.filter(c=>!locals||c.Key==='locals'||c.Key.startsWith('national:'))
  return <>
    {!locals&&<Heading title="Channels" detail="Find canonical channels and manage their source matches."/>}
    <Card title={locals?'Browse local stations':'Channel catalog'} caption="Open a channel to inspect every matched source.">
      <div className="toolbar"><label className="search"><Search size={16}/><input value={q} placeholder="Search channel name or ID" onChange={e=>{query(e.target.value);setPage(0)}}/></label>
        <select aria-label="Category filter" value={category} onChange={e=>{filter(e.target.value);setPage(0)}}><option value={locals?'locals:*':''}>{locals?'All local stations':'All categories'}</option>{categories.map(c=><option key={c.Key} value={c.Key}>{nameOf(c)}</option>)}</select></div>
      {results.items.length?results.items.map(c=><div key={c.ID}><button className="line channel-line" aria-expanded={opened===c.ID} onClick={()=>{open(opened===c.ID?undefined:c.ID);setMerge('')}}><span className="num">#{c.ID}</span><span className="grow"><b>{c.Name}</b><small>{c.Categories.map(k=>{const category=data.categories.find(x=>x.Key===k);return category?nameOf(category):''}).filter(Boolean).join(' · ')}</small></span><Pill>{c.Sources.length} {c.Sources.length===1?'source':'sources'}</Pill>{c.Programmes>0&&<Pill tone="green">Guide</Pill>}<ChevronRight size={17}/></button>
        {opened===c.ID&&<div className="details">{c.Sources.map((s,i)=><div className="line" key={s.ID}><span className="tile-icon"><Server size={16}/></span><div className="grow"><b>{s.Name}</b><small>{data.providers.find(p=>p.ID===s.Provider)?.Name} · {s.Group}{s.TVG&&' · '+s.TVG}</small><small>{i>0?'Backup · ':''}{matchReasons[s.Match] || 'Catalog source'} · {s.Placement?'Rule: '+s.Placement:'Automatic category'}</small></div>{c.Sources.length>1&&<button className="ghost" onClick={()=>void run('split','POST',{Channel:c.ID,Source:s.ID},'Source split into a new channel')}><Split size={15}/> Split source</button>}</div>)}
          <form className="toolbar" onSubmit={async e=>{e.preventDefault();if(await run('merge','POST',{Target:c.ID,Other:Number(merge)},'Channels merged'))setMerge('')}}><input aria-label="Other channel number" min="1" type="number" required placeholder="Other channel number" value={merge} onChange={e=>setMerge(e.target.value)}/><button className="ghost">Merge into #{c.ID}</button></form>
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

function Categories({data,change,fail}:{data:State;change:Change;fail:(s:string)=>void}) {
  const [q,setQ]=useState('')
  const [opened,open]=useState<number>()
  const [id,setID]=useState<number>()
  const [creating,create]=useState(false)
  const [selected,setSelected]=useState<string[]>([])
  const [destination,setDestination]=useState('')
  const [mergePending,setMergePending]=useState('')
  const aliases=data.categoryAliases??[]
  const categoryLabel=(key:string)=>{const item=data.categories.find(c=>c.Key===key);return item?nameOf(item):key}
  const eligible=regularCategories(data.categories).filter(c=>c.Key!=='247'&&!aliases.some(a=>a.Source===c.Key))
  const selectable=(key:string)=>eligible.some(c=>c.Key===key)&&!aliases.some(a=>a.Target===key)
  const sources=selected.filter(selectable)
  async function merge(payload:CategoryMerge,button:string) {
    setMergePending(button)
    if(await change('category-merges','POST',payload,'Categories merged')){setSelected([]);setDestination('')}
    setMergePending('')
  }
  return <>
    <Heading title="Categories" detail="Set the order, visibility, and display name for each category."/>
    <Card title="Category directory" caption="Dynamic groups expire 24 hours after they disappear from every provider.">
      <div className="toolbar"><label className="search"><Search size={16}/><input value={q} onChange={e=>setQ(e.target.value)} placeholder="Search categories"/></label>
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
      {data.categories.filter(c=>nameOf(c).toLowerCase().includes(q.toLowerCase())).map(c=><div key={c.Number}>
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

function ConfigForm({data,run,locals}:{data:State;run:Run;locals?:boolean}) {
  const [zip,setZip]=useState(data.settings.ZIP)
  const [market,setMarket]=useState(data.settings.Market)
  const [spanish,setSpanish]=useState(data.settings.IncludeSpanish)
  const [passwordError,setPasswordError]=useState('')
  const [passwordNotice,setPasswordNotice]=useState('')
  const [changingPassword,setChangingPassword]=useState(false)
  const values=data.settings
  return <>
    {!locals&&<Heading title="Settings" detail="Configure guide exports, public endpoints, and notifications."/>}
    <Card title={locals?'Home market':'System configuration'} caption={locals?'Use the offline ZIP lookup or choose a TV market. Clear both to turn off the home Locals category.':'Use the HTTPS origin of your reverse proxy for remote clients.'}>
      <form className="form" onSubmit={e=>{
        e.preventDefault();const fd=new FormData(e.currentTarget)
        const body=locals?{...values,ZIP:zip.trim(),Market:market,IncludeSpanish:spanish,SaveHomeMarket:true}:{...values,PublicURL:String(fd.get('public')).trim(),GuideDays:Number(fd.get('days')),NtfyURL:String(fd.get('ntfy')).trim(),SportsSubgroups:fd.has('sports'),Include247:fd.has('always-on'),ClearNtfy:fd.has('clear')}
        void run('settings','PUT',body,locals?'Home market settings saved':'Changes saved')
      }}>
        {locals?<><Field label="ZIP code" hint={data.market?'Current market: '+data.market:values.ZIP?'This ZIP is outside the bundled market table.':undefined}><input value={zip} onChange={e=>setZip(e.target.value)} inputMode="numeric" placeholder="Five-digit ZIP"/></Field>
          <MarketPicker markets={data.markets} market={market} onChange={setMarket}/>
          <label className="check"><input type="checkbox" checked={spanish} onChange={e=>setSpanish(e.target.checked)}/> Include Spanish-language US stations</label></>:<>
          <div className="form-grid">
            <Field label="Public base URL"><input name="public" type="url" defaultValue={values.PublicURL} placeholder="https://…"/></Field>
            <Field label="Guide lookahead (days)"><input name="days" type="number" min="1" max="7" defaultValue={values.GuideDays}/></Field>
            <Field label="ntfy topic URL" hint={data.ntfy?'Configured. Leave blank to retain it.':'Optional. Alerts stay in-app if unconfigured.'}><input name="ntfy" type="url" placeholder="https://…"/></Field>
          </div>
          <label className="check"><input type="checkbox" name="sports" defaultChecked={values.SportsSubgroups}/> Show league and team groups when identified</label>
          <label className="check"><input type="checkbox" name="always-on" defaultChecked={values.Include247}/> Include 24/7 channels in the default device lineup</label>
          {data.ntfy&&<label className="check"><input type="checkbox" name="clear"/> Remove configured ntfy topic</label>}
        </>}
        <button className="primary"><CircleCheck size={16}/> {locals?'Save home market':'Save settings'}</button>
      </form>
    </Card>
    {!locals&&<Card title="Admin password" caption="You’ll be asked to sign in again after changing your password.">
      <form className="form" aria-busy={changingPassword} onSubmit={async e=>{
        e.preventDefault()
        setPasswordError('')
        setPasswordNotice('')
        const fd=new FormData(e.currentTarget)
        const CurrentPassword=String(fd.get('current'))
        const NewPassword=String(fd.get('new'))
        if(NewPassword!==fd.get('confirm')){setPasswordError('New passwords do not match');return}
        setChangingPassword(true)
        try{
          await request('settings/password','PUT',{CurrentPassword,NewPassword})
          setPasswordNotice('Password changed. Sign in with the new password when prompted; this page will reload.')
          window.setTimeout(()=>location.reload(),2500)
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
    <Heading title="Devices" detail="Give each player separate credentials and choose which categories it receives."/>
    {secret&&<DeviceCredentials key={secret.password} base={data.base} secret={secret} dismiss={()=>setSecret(undefined)}/>}
    <Card title="Add a device" caption="Choose a password or leave it blank to generate one. Dates use UTC.">
      <DeviceForm path="devices" method="POST" label="Create device" reset makeBody={fd=>{
        const body={...Object.fromEntries(fd),...subscriptionFields(fd),...durationFields(fd),MaxStreams:Number(fd.get('MaxStreams'))}
        const key=JSON.stringify(body)
        if(createRequest.current.body!==key)createRequest.current={body:key,id:newDeviceRequestID()}
        return {...body,RequestID:createRequest.current.id}
      }} onSaved={credentials=>{saved(credentials);createRequest.current={body:'',id:''};resetCreate(v=>v+1)}}>
        <div className="form-grid"><label>Device label<input name="Name" required placeholder="Living Room"/></label>
          <label>Username<input name="Username" pattern="[a-zA-Z0-9_\-]{1,40}" required placeholder="living-room"/></label>
          <DevicePassword/>
          <label>Maximum concurrent streams (0 = unlimited)<input name="MaxStreams" type="number" min={0} max={100} required defaultValue={0}/></label>
          <label>Start date (optional)<input name="Start" type="date"/></label><SubscriptionLength key={createVersion}/>
          <label>Notes (optional)<textarea name="Notes" maxLength={4096}/></label>
        </div>
      </DeviceForm>
    </Card>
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
          <td><Pill tone={isExpiring(account)?'amber':account.Status==='Active'?'green':'neutral'}>{account.Status}</Pill></td>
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
