import Workspace from './Workspace'
import {useEffect,useRef,useState} from 'react'
import {createRoot} from 'react-dom/client'
import {Tv,Layers,Inbox,Search,Undo2,RotateCcw,ChevronRight,ChevronLeft,ChevronDown,RadioTower,Newspaper,Trophy,Clapperboard,Film,Baby,Globe2,House,Music,Folder,EyeOff,Check,X,Info,MoveRight,ArrowLeft,ListFilter,CalendarDays,Clock,MapPin,Plus} from 'lucide-react'
import './studio.css'
import GameCenter,{SportsShelves,useSportsPicks} from './GameCenter'
import {Sun,Moon,SlidersHorizontal,FolderTree,Download} from 'lucide-react'
import {Radio,LockKeyhole,MonitorPlay} from 'lucide-react'
const packIcons:Record<string,typeof Tv>={'All sports':Trophy,'Streaming':MonitorPlay,'Sports extras':Trophy,'Music & radio':Radio,'Events & PPV':CalendarDays,'24/7 channels':Clock,'Adult 18+':LockKeyhole}

import {useTheme} from './theme'
import {signInAgain} from './session'

type Group={ID:string;Provider:string;Name:string;Count:number;Examples:string[];Route:string}
type Source={Group:string;Name:string;Suggestion:string;Why:string;Evidence:string;Guide?:{Agreement?:number;Now:string;Next:string;Fills?:{Start:string;Stop:string;Title:string;From:string;Proof:string}[]}}
const guideLabels:Record<string,string>={filled:'Gaps filled',gap:'Missing now',held:'Withheld',aligned:'Aligned',limited:'Limited evidence'}
const guideHelp:Record<string,string>={filled:'Preview only. Expand the borrowed listings to check each time, source and reason.',gap:'At least one source lacks a current title. No gap passed the checks.',held:'Schedules differ or a competing channel identity exists. Nothing was borrowed.',aligned:'At least two providers match on three or more distinct titles. This does not verify video.',limited:'Not enough independent schedule evidence to confirm this match.'}
type ComparedShow={Title:string;Start:string;Stop:string}
type Station={StationNote?:string;GuideStatus?:string;Finding?:{Kind:string;Detail:string;Left:string;Right:string;A:ComparedShow;B:ComparedShow}}&BaseStation
type BaseStation={Sports?:string[];Collection:string;Service:string;ID:string;Name:string;Category:string;Now:string;Next:string;Sources:Source[];Why:string;Path:string;Review:string;Family:string;Related:number;Held:number;HoldReason:string}
type Directory={guideCounts:Record<string,number>;paths:Record<string,number>;order:string[];checked:number;merged:number;unresolved:number}
type Result={sports:Record<string,number>;indexed:number;full:number;collections:Record<string,number>;collectionOrder:string[];services:Record<string,number>;originals:Record<string,number>;focus:number;preview:number;base:number;impact:number[];filters:string[];before:Record<string,number>;rows:Station[];groups:Group[];providers:{ID:string;Name:string;Count:number;Enabled:boolean;At:string}[];names:Record<string,Group>;found:number;raw:number;stations:number;on:number;groupCount:number;counts:Record<string,number>;shelves:string[];outside:string[];at:string;revision:number;undo:boolean;changes:number}
const icons:Record<string,typeof Tv>={'Local TV':RadioTower,News:Newspaper,Sports:Trophy,Entertainment:Clapperboard,Movies:Film,Kids:Baby,Discovery:Globe2,Lifestyle:House,Music,Review:Inbox,Hidden:EyeOff,International:Globe2,Events:CalendarDays,'24/7':Clock,'Other markets':MapPin}
const views=[['guide','My guide',Tv],['directory','Directory',FolderTree],['outside','Set aside',Inbox],['groups','Provider groups',Layers]] as const
type View=typeof views[number][0]|'group'
type Mirror={Integrated:boolean;Enabled:boolean;Checked:string;Applied:string;Building:boolean;Held:boolean;Offline:boolean;Revision:number;NewGroups:number;RemovedGroups:number;Changes:number;Baseline:string}
const fmt=(v:number)=>v.toLocaleString('en-US')
const when=(date:string)=>date.startsWith('0001')?'Unavailable':new Date(date).toLocaleString(undefined,{month:'short',day:'numeric',hour:'numeric',minute:'2-digit'})
const color=(name:string)=>['#3d6699','#7363a2','#a36542','#33837b','#677e43','#a35171'][[...name].reduce((s,ch)=>s+ch.charCodeAt(0),0)%6]

type Delta={Kind:string;Name:string;Before:string;Group:string;GroupID:string;Provider:string;Restricted:boolean}
type ReleasePlan={ESPN:Record<string,number>;Concise:boolean;Weighted:number;Visible:number;SameChannelIDs:boolean;TotalBefore:number;TotalAfter:number;FolderOrder:string[];Compact:boolean;CanCompact:boolean;LocalCounts:Record<string,number>;Version:number;Revision:number;Draft:number;Scope:string;CanRevert:boolean;Matched:number;Preview:boolean;Accounts:{User:string;Name:string;Checks:Record<string,{At:string;Version:number}>}[];Changes:{ID:number;Before:string;After:string}[]}
function Publish(){
 const [auto,follow]=useState(false)
 const [layout,choose]=useState('compact')
 const dialog=useRef<HTMLDialogElement>(null)
 const [plan,set]=useState<ReleasePlan>(),[user,select]=useState(''),[busy,wait]=useState(false),[error,fail]=useState(''),[limit,more]=useState(40)
 async function request(account:string,action?:string,mode=layout){
  if(busy)return
  wait(true);fail('');select(account);more(40)
  choose(mode)
  const url='/studio/release?account='+encodeURIComponent(account)+'&locals='+mode
  try{
   if(action&&plan){
    const res=await fetch(url,{method:'POST',headers:{'Content-Type':'application/json'},body:JSON.stringify({Action:action,Revision:plan.Revision,Draft:plan.Draft,Auto:auto})})
    if(!res.ok)throw Error(await res.text())
   }
   const res=await fetch(url)
   if(!res.ok)throw Error('Unable to prepare release. Refresh Studio.')
   set(await res.json())
  }catch(e){set(undefined);fail((e as Error).message)}finally{wait(false)}
 }
 return <><button className="inboxOpen" onClick={()=>{dialog.current?.showModal();request(user)}}>Review &amp; publish</button>
 <dialog className="inbox release" ref={dialog}>
 <div className="inboxTop"><h2>TV lineup</h2><button onClick={()=>dialog.current?.close()}>Close</button></div>
 {busy&&<p role="status">Checking saved lineups…</p>}{error&&<p role="alert">{error}</p>}
 {!busy&&<button className="inboxOpen" onClick={()=>request(user)}>Refresh status</button>}
 {!busy&&plan&&<>
 <p>Version {plan.Version} · {plan.Scope} {plan.Preview?' · isolated preview':''}</p>
 <p>Only exact matches get new display names and folders. No channels are removed, unhidden or merged. Event windows, restrictions and backups stay in place. New or changed sources keep their original labels until reviewed.</p>
 <label>Replace current edition for <select value={user} onChange={e=>request(e.target.value,undefined,['only','curate','concise','other'].includes(layout)?'compact':layout)}><option value="">All accounts</option>{plan.Accounts.map(a=><option key={a.User} value={a.User}>{a.Name||a.User} ({a.User})</option>)}</select></label>
 <label>TV folders <select value={layout} onChange={e=>request(user,undefined,e.target.value)}><option value="compact">Full draft · Home and national networks</option><option value="states">Full draft · Network and state</option>{plan.CanCompact&&<option value="only">Locals only · Keep other published labels</option>}{plan.CanCompact&&plan.Compact&&<option value="curate">Combine folders and rank channels</option>}{plan.CanCompact&&plan.Compact&&<option value="concise">Compact guide · Playback reliability</option>}{plan.CanCompact&&plan.Concise&&<option value="other">Compact guide · Refine Other and unify ESPN+</option>}</select></label>
 {['curate','concise','other'].includes(layout)&&<details open><summary>{plan.TotalBefore} → {plan.TotalAfter} folders · {plan.SameChannelIDs?'Same channel IDs':'Inventory mismatch'}</summary><p>Home first, then everyday networks. Manual priorities come first, followed by current listings and distinct backup providers. Live events and local directories keep their own ordering.</p>{layout==='concise'&&<p>{fmt(plan.Visible)} listings · {fmt(plan.Weighted)} with playback adjustments. Recent stable feeds move up and repeated failures move down. Unwatched feeds stay neutral. No test streams.</p>}{layout==='other'&&<p>ESPN+ · {Object.entries(plan.ESPN).map(([key,n])=>key+': '+fmt(n)).join(' · ')}. Numbered slots are not necessarily active games.</p>}<p>{plan.FolderOrder.slice(0,12).join(' · ')}</p></details>}
 {layout!=='states'&&<><p>Home uses your configured TV market. Other stations sort by state and market within each network. New local listings follow this layout on catalog refresh. Matching names stay separate.</p><details><summary>{Object.keys(plan.LocalCounts).length} local folders</summary>{Object.entries(plan.LocalCounts).map(([name,n])=><div className="compare" key={name}>{name}<b>{fmt(n)}</b></div>)}</details></>}
 <p>{fmt(plan.Matched)} matches across the catalog · {fmt(plan.Changes.length)} display changes in {user?'this account':'the default profile'}. A one-account edition returns all other accounts to original labels.</p>
 {!['only','curate','concise','other'].includes(layout)&&<label><input type="checkbox" checked={auto} onChange={e=>follow(e.target.checked)}/> Follow new channels when all sources belong to manually routed groups with the same published folder. New groups still need review.</label>}
 <div className="inboxTools"><button className="inboxOpen" disabled={!plan.Matched||(['curate','concise','other'].includes(layout)&&!plan.SameChannelIDs)} onClick={()=>confirm('Replace the active label edition for '+(user||'all accounts')+'? Other accounts revert to original labels if you select one account.')&&request(user,'publish')}>Publish version {plan.Version+1}</button>
 <button disabled={!plan.CanRevert} onClick={()=>confirm('Restore the previous edition and its account scope?')&&request(user,'rollback')}>Restore previous</button></div>
 <details open><summary>Playlist and guide requests</summary><p>Since restart, by login. Requests do not prove the TV displayed a guide. Shared logins combine multiple TVs.</p>
 {plan.Accounts.map(a=><div className="compare" key={a.User}><b>{a.Name||a.User}</b><small>{Object.entries(a.Checks).map(([k,v])=>k+' v'+v.Version+' · '+when(v.At)).join(' / ')||'No request recorded'}</small></div>)}</details>
 <details open><summary>Before and after</summary>{plan.Changes.slice(0,limit).map(c=><div key={c.ID} className="compare"><small>#{c.ID} · {c.Before}</small>{c.After}</div>)}{plan.Changes.length>limit&&<button onClick={()=>more(limit+100)}>Show more</button>}</details>
 </>}
 </dialog></>
}
function ChangeInbox({mirror,visit}:{mirror:Mirror;visit:(g:Group)=>void}){
 const dialog=useRef<HTMLDialogElement>(null)
 const [open,show]=useState(false),[privateRows,reveal]=useState(false)
 const [query,search]=useState(''),[kind,filter]=useState(''),[page,jump]=useState(0)
 const [error,fail]=useState(false)
 const [result,set]=useState<{items:Delta[];total:number;counts:Record<string,number>;hidden:number}>()
 useEffect(()=>{
  if(!open)return
  const ac=new AbortController()
  set(undefined);fail(false)
  const timer=setTimeout(async()=>{
   try{
    const url=new URLSearchParams({kind,q:query,offset:String(page*40),restricted:privateRows?'1':'0'})
    const response=await fetch('/studio/changes?'+url,{signal:ac.signal})
    if(!response.ok)throw Error()
    const body=await response.json()
    if(!ac.signal.aborted)set(body)
   }catch{if(!ac.signal.aborted)fail(true)}
  },150)
  return ()=>{clearTimeout(timer);ac.abort()}
 },[open,privateRows,query,page,kind,mirror.Applied])
 return <><button className="inboxOpen" onClick={()=>{show(true);dialog.current?.showModal()}}><Inbox size={16}/> What’s new · {fmt(mirror.Changes)}</button>
 <dialog className="inbox" ref={dialog} aria-label="Catalog changes" onClose={()=>{show(false);set(undefined);reveal(false);search('');filter('');jump(0)}}>
  <div className="inboxTop"><h2>What’s new</h2><button aria-label="Close changes" onClick={()=>dialog.current?.close()}><X size={20}/></button></div>
  <p>Net changes since {when(mirror.Baseline)} across all original groups. Group and listing changes count separately.</p>
  <div className="inboxTools">
   <input aria-label="Search changes" autoFocus placeholder="Provider, group or listing" value={query} onChange={e=>{search(e.target.value);jump(0)}}/>
   <select aria-label="Change type" value={kind} onChange={e=>{filter(e.target.value);jump(0)}}><option value="">All changes</option>
   {['New group','Removed group','Added','Moved','Label changed','Removed','Event update'].map(k=><option key={k}>{k}</option>)}</select>
  </div>
  {result&&(privateRows||result.hidden>0)&&<button className="privateDelta" onClick={()=>{if(privateRows||confirm('Include restricted and disabled listings in this view?')){set(undefined);reveal(!privateRows);jump(0)}}}>{privateRows?'Hide restricted changes':fmt(result.hidden)+' restricted changes hidden · Show'}</button>}
  <div className="inboxList" key={page+kind+query}>
   {!result?<p role="status">{error?'Changes unavailable. Close and reopen to retry.':'Loading changes…'}</p>:!result.items.length?<p>No changes on this page.</p>:result.items.map((c,i)=><div className="inboxRow" key={i}>
    <strong>{c.Kind}</strong><div><b>{c.Name}</b><small>{c.Provider} · {c.Group||'Ungrouped'}</small>{c.Before&&<small>Previously: {c.Before}</small>}</div>
    {c.GroupID&&<button onClick={()=>{dialog.current?.close();visit({ID:c.GroupID,Name:c.Group,Examples:[],Provider:'',Route:'',Count:0})}}>Open group <ChevronRight size={14}/></button>}
   </div>)}
  </div>
  <div className="inboxTop"><span>{result?fmt(result.total)+' matches · Page '+(page+1):''}</span><div><button disabled={!page} onClick={()=>jump(page-1)}>Previous</button><button disabled={!result||(page+1)*40>=result.total} onClick={()=>jump(page+1)}>Next</button></div></div>
 </dialog></>
}
function Studio(){
 const favorites=useSportsPicks()
 const [dark,setDark]=useTheme()
 const [data,setData]=useState<Result & Directory & {manual:boolean}>()
 const [path,setPath]=useState('')
 const [scope,setScope]=useState('all')
 const [family,setFamily]=useState('')
 const [issue,setIssue]=useState('')
 const [hold,setHold]=useState('')
 const [coverage,quality]=useState('')
 const [preview,previewMask]=useState<number|null>(null)
 const [view,setView]=useState<View>('guide')
 const [games,setGames]=useState<boolean|string>(false)
 const [pack,setPack]=useState('full')
 const [sport,setSport]=useState('')
 const [feedType,setFeedType]=useState(''),[evidence,setEvidence]=useState('')
 function resetSports(){setFeedType('');setEvidence('');setSport('');setService('');setOrigin('');quality('');setProvider('');search('');reset()}
 const [service,setService]=useState('')
 const [origin,setOrigin]=useState('')
 const [category,setCategory]=useState('')
 const sportsView=view==='guide'&&(pack==='All sports'||pack==='Sports extras'||(!pack&&category==='Sports'))
 const [provider,setProvider]=useState('')
 const [group,setGroup]=useState<Group>()
 const [q,search]=useState('')
 const [page,setPage]=useState(0)
 const [selected,select]=useState<string[]>([])
 const [target,choose]=useState('')
 const [custom,name]=useState('')
 const [open,expand]=useState('')
 const [message,notify]=useState('')
 const [failure,fail]=useState('')
 const [building,buildingNow]=useState(false)
 const [saving,save]=useState(false)
 const [loading,load]=useState(true)
 const [refresh,reload]=useState(0)
 const [mirror,setMirror]=useState<Mirror>()
 const [syncError,syncFail]=useState(false)
 const seenMirror=useRef('')
 useEffect(()=>{
  const ac=new AbortController()
  async function check(){
   if(document.hidden)return
   try{
    const res=await fetch('/studio/mirror',{signal:ac.signal})
    if(!res.ok)throw Error()
    const next:Mirror=await res.json()
    if(!ac.signal.aborted){setMirror(next);syncFail(false)}
   }catch{if(!ac.signal.aborted)syncFail(true)}
  }
  void check()
  const timer=window.setInterval(check,30000)
  document.addEventListener('visibilitychange',check)
  return ()=>{ac.abort();window.clearInterval(timer);document.removeEventListener('visibilitychange',check)}
 },[])
 useEffect(()=>{
  if(!mirror?.Enabled||selected.length||saving||preview!==null||mirror.Applied===seenMirror.current)return
  if(seenMirror.current)reload(n=>n+1)
  seenMirror.current=mirror.Applied
 },[mirror,selected.length,saving,preview])
 const [info,explain]=useState(false)
 const input=useRef<HTMLInputElement>(null)
 const request=new URLSearchParams({view,category,pack,feedType,evidence,sport,service,provider,coverage,path,scope,family,issue,hold:coverage==='guide:held'?hold:'',preview:preview===null?'':String(preview),group:group?.ID||origin,q,offset:String(page*50)}).toString()
 useEffect(()=>{
  const controller=new AbortController()
  load(true)
  let retry=0
  fail('')
  const read=async()=>{
   try{
    const resp=await fetch('/studio/list?wait=short&'+request,{signal:controller.signal})
    if(controller.signal.aborted)return
    if(resp.status===202){
     buildingNow(true)
     retry=window.setTimeout(()=>{retry=0;void read()},3000)
     return
    }
    if(resp.status===401){signInAgain();throw Error('Your session ended. Taking you to sign in…')}
    if(resp.status===503)throw Error('The saved catalog could not be verified. Your published lineup has not changed.')
    if(!resp.ok)throw Error('Guide Studio returned HTTP '+resp.status+'. Try again.')
    const result:Result & Directory & {manual:boolean}=await resp.json()
    if(controller.signal.aborted)return
    if(page>0&&result.found<=page*50){setPage(Math.max(0,Math.ceil(result.found/50)-1));return}
    setData(result);fail('')
   }catch(e){if(!controller.signal.aborted)fail((e as Error).message)}
   finally{if(!controller.signal.aborted&&!retry){load(false);buildingNow(false)}}
  }
  const timer=window.setTimeout(read,q?135:0)
  return ()=>{clearTimeout(timer);clearTimeout(retry);controller.abort()}
 },[request,refresh])
 useEffect(()=>{if(!message)return;const id=setTimeout(()=>notify(''),4000);return()=>clearTimeout(id)},[message])
 useEffect(()=>{
  function key(e:KeyboardEvent){
   if(e.key==='Escape'){select([]);expand('');explain(false);previewMask(null)}
   if(e.key==='/'&&!(e.target instanceof HTMLInputElement)){e.preventDefault();input.current?.focus()}
  }
  window.addEventListener('keydown',key);return()=>window.removeEventListener('keydown',key)
 },[])
 function clear(){select([]);choose('');name('');expand('')}
 function openPack(label:string){
  setGames(false)
  if(label==='Adult 18+'&&pack===label)return
  if(label==='Adult 18+'&&!confirm('Show adult listings in this private admin view? They stay outside the full guide and player playlists.'))return
  go('guide');setProvider('');setPack(label)
 }
 function reset(){clear();setPage(0)}
 function go(next:View,c='',g?:Group){setFeedType('');setEvidence('');setGames(false);if(pack==='Adult 18+')setData(undefined);setPack('');setSport('');setService('');setOrigin('');setPath('');setFamily('');previewMask(null);setView(next);setGroup(g);setCategory(c);search('');quality('');reset();window.scrollTo(0,0)}
 function browse(p:string){setPath(p);setFamily('');reset();search('');setProvider('');window.scrollTo(0,0)}
 function toggle(id:string){select(old=>old.includes(id)?old.filter(x=>x!==id):[...old,id])}
 async function edit(action:string,ids=selected,to=target){
  if(!data||saving||loading)return
  save(true);fail('')
  const value=to==='@create'?custom.trim():to==='@auto'?'':to
  try{
   const r=await fetch('/studio/edit',{method:'POST',headers:{'Content-Type':'application/json'},body:JSON.stringify({Action:action,IDs:ids,To:value,Revision:data.revision})})
   if(!r.ok)throw Error(await r.text())
   clear();reload(x=>x+1)
   if(action==='focus'){previewMask(null);notify(value==='0'?'Filters cleared':'Guide filters saved');return}
   notify(action==='mode'?(data.manual?'Suggestions included':'Only your picks are included'):action==='undo'?'Last change undone':action==='clear'?'Original suggestions restored':value?'Saved to '+value:'Automatic sorting restored')
  }catch(e){fail((e as Error).message)}finally{save(false)}
 }
 if(!data)return <div className="studio-loading"><section role="status"><h2>Guide Studio</h2><p>{failure||(building?'Grouping channels and checking the saved guide. This can take a minute after a refresh.':'Opening your saved guide…')}</p>{!failure&&<progress aria-label="Preparing guide"/>}{failure&&<button onClick={()=>reload(x=>x+1)}>Retry</button>}{location.pathname==='/studio.html'&&<a href="/#dashboard">Back to Operations</a>}</section></div>
 const raw=view==='groups'
 const guide=view==='guide'
 const inside=guide&&!pack
 const collection=guide&&!!pack&&pack!=='full'
 const shelves=guide?data.shelves:data.outside
 const providerName=(id:string)=>data.providers.find(p=>p.ID===id)?.Name||'Unknown'
 const ids=(raw?data.groups:data.rows).map(r=>r.ID)
 const all=ids.length>0&&ids.every(id=>selected.includes(id))
 const directory=view==='directory'
 const parts=path?path.split(' | '):[]
 const children=new Map<string,number>()
 const ordered=Object.entries(data.paths).sort(([a],[b])=>data.order.indexOf(a.split(' | ')[0])-data.order.indexOf(b.split(' | ')[0])||a.localeCompare(b))
 for(const [label,n] of ordered){
  if(path&&!label.startsWith(path+' | '))continue
  const child=label.split(' | ')[parts.length]
  if(child)children.set(child,(children.get(child)||0)+n)
 }
 function downloadLabels(){
  const blob=new Blob([ordered.map(([label])=>label).join('\n')+'\n'],{type:'text/plain'})
  const a=document.createElement('a');a.href=URL.createObjectURL(blob);a.download='ChanMesh-category-labels.txt';a.click();setTimeout(()=>URL.revokeObjectURL(a.href),1000)
 }
 const metrics={guide:data.full,directory:0,outside:data.stations-data.on,groups:data.groupCount}
 const heading=directory?(family?'Compare matches':'Directory'):group?.Name||category||(pack==='full'?'Full guide':pack?pack:inside?'Everyday TV':raw?'Provider groups':'Set aside')
 const tally=guide?data.on:data.stations-data.on
 const blocked=saving||loading||preview!==null
 return <>
  <header><div className="brand"><Workspace page="Guide Studio"/><img src="/mesh.svg" width="34" height="34" alt=""/>ChanMesh<span>Studio</span></div>
   <nav>{views.map(([key,label,Icon])=><button key={key} aria-pressed={key===view||key==='groups'&&!!group} onClick={()=>{setProvider('');go(key);if(key==='guide')setPack('full')}}><Icon size={17}/>{label}{key!=='directory'&&<small>{fmt(metrics[key])}</small>}</button>)}</nav>
   <div className="prefs"><button className="theme" aria-label={dark?'Switch to light theme':'Switch to dark theme'} title={dark?'Light theme':'Dark theme'} onClick={()=>setDark(!dark)}>{dark?<Sun size={18}/>:<Moon size={18}/>}</button>
   <button className="draft" onClick={()=>explain(!info)} aria-expanded={info}><span/>Private draft<Info size={15}/></button></div>
  </header>
  {mirror?.Integrated&&<div className="releasebar"><Publish/></div>}
  {info&&<section className="note"><b>How this draft works</b><p>This is a new sort of {fmt(data.raw)} saved listings across {data.providers.length} providers. Local matches use call sign, network and market. Other matches use names and guide evidence. Multiple sources are candidates, not playback checks.</p>
    <p>Catalog timestamp: {when(data.at)}. Nothing here updates your players or contacts a provider. A channel choice takes priority over a group choice.</p>
    {mirror?.Integrated?<p>Using the saved Operations catalog. Edits stay in this encrypted draft, separate from the published lineup.</p>:mirror?.Enabled&&<p>Read-only production mirror · Last check: {when(mirror.Checked)} · Applied: {when(mirror.Applied)} · Latest change: {mirror.NewGroups} new groups, {mirror.RemovedGroups} removed. Your draft stays in Studio.</p>}
    <button onClick={()=>explain(false)}>Close</button></section>}
  {building&&<div className="syncbar" role="status">Updating the guide from the saved catalog…</div>}
  <main>
   <aside>
    {directory?<><h2>Browse by category</h2><button className="rail" aria-pressed={!path&&!family} onClick={()=>browse('')}><FolderTree/>All categories</button>
      {parts.length>0&&<button className="rail" onClick={()=>browse(parts.slice(0,-1).join(' | '))}><ArrowLeft/>Up one level</button>}
      {[...children].map(([label,n])=><button key={label} className="rail branch" onClick={()=>browse([...parts,label].join(' | '))}><Folder/>{label}<small>{fmt(n)}</small></button>)}
    </>:raw||group?<><h2>Sources</h2><button className="rail" aria-pressed={!provider} onClick={()=>{setProvider('');go('groups')}}><Layers/>All providers<small>{fmt(data.raw)}</small></button>
      {data.providers.map(p=><button key={p.ID} className="rail provider" aria-pressed={provider===p.ID} onClick={()=>{setProvider(p.ID);go('groups')}}><span className="badge" style={{background:color(p.Name)}}>{p.Name.slice(0,1)}</span><span>{p.Name}<small>{p.Enabled?when(p.At):'Disabled'}</small></span><small>{fmt(p.Count)}</small></button>)}</>:
      <>{guide&&<><h2>My guide</h2>
       <button className="rail" aria-pressed={pack==='full'&&!games} onClick={()=>openPack('full')}><Layers/>Full guide<small>{fmt(data.full)}</small></button>
       <button className="rail" aria-pressed={games===true} onClick={()=>{openPack('full');setGames(true)}}><CalendarDays/>Game Center</button>
       <SportsShelves picks={favorites.picks} active={games} revision={data.revision} choose={s=>{openPack('full');setGames(s)}}/>
       <button className="rail" aria-pressed={!pack&&!category} onClick={()=>openPack('')}><Tv/>Everyday TV<small>{fmt(data.on)}</small></button>
       <button className="rail" aria-pressed={pack==='Outside full guide'} onClick={()=>openPack('Outside full guide')}><Inbox/>Outside full guide<small>{fmt(data.collections['Outside full guide']||0)}</small></button>
       <h2 className="packtitle">Collections</h2>
       {data.collectionOrder.map(label=>{const Icon=packIcons[label]||Folder;return <button key={label} className="rail" aria-pressed={pack===label} onClick={()=>openPack(label)}><Icon/>{label}<small>{fmt(data.collections[label]||0)}</small></button>})}
       </>}<h2 className="packtitle">{guide?'Everyday categories':'Outside everyday TV'}</h2>
       {!guide&&<button className="rail" aria-pressed={!category} onClick={()=>go(view)}><Layers/>{inside?'All channels':'All set aside'}<small>{fmt(tally)}</small></button>}
       {shelves.map(c=>{const Icon=icons[c]||Folder;return <button className="rail" key={c} aria-pressed={category===c} onClick={()=>{setProvider('');go(view,c)}}><Icon/>{c}<small>{fmt(data.counts[c]||0)}</small></button>})}
      </>}
    <div className="foot"><b>{fmt(data.raw)} source listings</b><p>{fmt(data.groupCount)} original groups across {data.providers.length} providers</p>
     <button onClick={()=>{setProvider('');go(raw?'guide':'groups')}}>{raw?'Back to guide':'View original groups'} <MoveRight size={15}/></button></div>
   </aside>
   <article>
    {mirror?.Enabled&&<div className="syncbar" role="status">{mirror.Integrated&&<button onClick={()=>location.assign('/#dashboard')}><ArrowLeft size={14}/> Operations</button>}<span className={syncError||mirror.Held||mirror.Offline?'held':''}>{syncError?'Sync status unavailable':mirror.Integrated?'Saved catalog · draft only':mirror.Held?'Update held · previous catalog in use':mirror.Offline?'Mirror delayed · using saved data':mirror.Building?'Updating guide in background':mirror.Applied.startsWith('0001')?'Waiting for first import':'Production mirror · read only'}</span><button onClick={()=>explain(!info)}>Catalog: {when(data.at)} <Info size={13}/></button></div>}
    {mirror?.Enabled&&mirror.Baseline&&!mirror.Baseline.startsWith('0001')&&<ChangeInbox mirror={mirror} visit={g=>{setProvider('');go('group','',g)}}/>}
    {games?<GameCenter {...favorites} onBrowse={()=>setGames(true)} key={String(games)} shelf={typeof games==='string'?games:''} revision={data.revision} onSports={()=>openPack('All sports')}/>:<>
    {group&&<button className="back" onClick={()=>go('groups')}><ArrowLeft size={15}/> Provider groups</button>}
    <div className="heading"><div><h1>{heading}</h1>
     <p>{directory?'Suggested folders and flat playlist labels. No player changes.':pack==='full'?'Everyday TV and provider collections, counted once. Adult is separate.':pack==='All sports'?'Networks, leagues and event slots, including off-season feeds. Tags overlap. Schedule data is a snapshot, not live status.':pack==='Outside full guide'?'Filter by reason or original group. Adult, hidden and disabled listings are separate.':collection?pack==='Adult 18+'?'Private admin preview only. Not published to your players.':'Includes single-provider channels and feeds without schedules.':group?providerName(group.Provider)+' · '+fmt(group.Count)+' original listings':inside?(data.manual?'My picks only':'Suggested lineup')+' · Program snapshot '+when(data.at):raw?'Original provider labels, before ChanMesh sorting. Open a group or select several to move together.':'Outside Everyday TV. Some listings are available in collections.'}</p></div>
     <div className="buttons">{guide&&!collection&&<button className="slim" aria-expanded={preview!==null} disabled={saving} onClick={()=>{if(pack==='full')openPack('');reset();previewMask(preview===null?data.focus:null)}}><SlidersHorizontal/>Slim everyday TV{data.focus!==0?' · On':''}</button>}<button disabled={!data.undo||blocked} onClick={()=>edit('undo')}><Undo2/>Undo</button>
      <button disabled={blocked||(!data.focus&&!data.manual&&!data.changes&&!data.shelves.slice(9).length)} onClick={()=>{if(confirm('Remove your draft choices and return to the original suggestions?'))void edit('clear')}}><RotateCcw/>Reset draft</button></div>
    </div>
    {inside&&<div className="mode"><label><input type="checkbox" checked={data.manual} disabled={blocked} onChange={()=>{reset();void edit('mode')}}/>My picks only</label><span>{data.manual?'Pick channels or groups from Set aside and Provider groups.':'Switch on to exclude suggestions without losing your edits.'}</span></div>}
    {inside&&preview!==null&&<section className="focusbox" aria-label="Slim guide">
     <div className="focushead"><div><b>Preview Everyday TV only</b><p aria-live="polite">{loading||preview!==data.preview?'Recounting…':fmt(data.base)+' → '+fmt(data.on)+' channels · '+fmt(data.base-data.on)+' set aside'}</p></div><button aria-label="Close preview" onClick={()=>previewMask(null)}><X size={18}/></button></div>
     <div className="presets">{([['No filters',0],['US & English',3],['Everyday',63],['Multiple providers',95],['With listings',159]] as const).map(([label,m])=><button key={m} aria-pressed={preview===m} onClick={()=>previewMask(m)}>{label}</button>)}</div>
     <div className="focusgrid"><div><h2>Hide channels matching any rule</h2>
     {data.filters.map((label,k)=><label key={k}><input type="checkbox" checked={!!(preview&(1<<k))} onChange={()=>previewMask(preview^(1<<k))}/>{label}<small>{fmt(data.impact[k])}</small></label>)}
     </div><div><h2>Keep categories · before → after</h2>
     {data.shelves.slice(0,9).map((label,k)=><label key={label}><input type="checkbox" checked={!(preview&(256<<k))} onChange={()=>previewMask(preview^(256<<k))}/>{label}<small>{fmt(data.before[label]||0)} → {fmt(data.counts[label]||0)}</small></label>)}</div></div>
     <p>Rule counts overlap. Unknown regions and languages stay unless another rule matches. Local TV skips provider and schedule rules. Individual picks always stay put.</p>
     <p>{fmt(data.counts.International||0)} already in International. New exclusions go to Set aside → Filtered. Nothing is deleted.</p>
     <div className="buttons"><button className="slim" disabled={saving||loading||preview!==data.preview} onClick={()=>edit('focus',[],String(preview))}>Save filters</button><button disabled={saving} onClick={()=>previewMask(null)}>Cancel</button></div>
    </section>}
    {inside&&preview===null&&data.focus!==0&&<div className="mode"><button onClick={()=>{setProvider('');go('outside','Filtered')}}>{fmt(data.counts.Filtered||0)} filtered · Review exclusions <MoveRight size={15}/></button><button disabled={blocked} onClick={()=>edit('focus',[],'0')}>Clear filters</button></div>}
    {directory&&<section className="directory">
     <div className="presets"><select aria-label="Directory scope" value={scope} onChange={e=>{setScope(e.target.value);browse('')}}><option value="all">Catalog except hidden</option><option value="guide">My guide only</option></select>
     {([['','All',data.checked],['backups','Grouped',data.merged],['review','Check matches',data.unresolved]] as const).map(([key,label,n])=><button key={key} aria-pressed={key===coverage&&!family} onClick={()=>{quality(key);browse('')}}>{label} · {fmt(n)}</button>)}
     <button title="Download all flat labels in this scope and match filter" disabled={loading||!ordered.length} onClick={downloadLabels}><Download size={14}/>Labels</button></div>
     {!family&&<div className="presets guideAudit"><b>Guide checks</b>{Object.entries(guideLabels).map(([id,label])=><button key={id} title={guideHelp[id]} aria-pressed={coverage==='guide:'+id} onClick={()=>{quality(coverage==='guide:'+id?'':'guide:'+id);browse('')}}>{label} · {fmt(data.guideCounts?.[id]||0)}</button>)}</div>}
     {coverage.startsWith('guide:')&&<p>{guideHelp[coverage.slice(6)]} Counts are grouped linear channels and affiliates in this scope.</p>}
     {coverage==='guide:held'&&<div className="presets guideAudit">
      <button aria-pressed={!hold} onClick={()=>{setHold('');browse('')}}>All reasons</button>
      {Object.entries(data.guideCounts||{}).filter(([k])=>k.startsWith('reason:')).sort((a,b)=>b[1]-a[1]).map(([k,n])=><button key={k} aria-pressed={hold===k.slice(7)} onClick={()=>{setHold(k.slice(7));browse('')}}>{k.slice(7)} · {fmt(n)}</button>)}
     </div>}
     <div className="crumbs"><button onClick={()=>browse('')}>All categories</button>{parts.map((p,j)=><button key={j} onClick={()=>browse(parts.slice(0,j+1).join(' | '))}><ChevronRight size={15}/>{p}</button>)}{family&&<button onClick={()=>{quality('review');browse('')}}><ArrowLeft size={15}/>Return to review</button>}</div>
     {path&&<p>Flat label: <b>{path}</b></p>}
     {coverage==='review'&&<><p>{family?'Sources are shown together for comparison, not joined.':'Similar identities that stayed separate. Expand a row for evidence.'} Different programs can mean different feeds.</p>
      {!family&&<div className="presets">{([['','All cases'],['conflict','Schedule conflicts'],['uncertain','Insufficient evidence'],['held','Held sources']] as const).map(([key,label])=><button key={key} aria-pressed={issue===key} onClick={()=>{setIssue(key);reset()}}>{label}</button>)}</div>}</>}
    </section>}
    {(pack==='full'||pack==='All sports')&&<div className="packlinks"><button onClick={()=>{openPack('full');setGames(true)}}><CalendarDays size={16}/>Game Center</button>{pack==='full'&&data.collectionOrder.filter(label=>label!=='Adult 18+').map(label=>{const Icon=packIcons[label]||Folder;return <button key={label} onClick={()=>openPack(label)}><Icon size={16}/>{label} <small>{fmt(data.collections[label]||0)}</small></button>})}</div>}
    {pack==='Outside full guide'&&<section className="note"><b>{fmt(data.indexed)} of {fmt(data.raw)} source listings indexed</b><p>All providers, after grouping: {fmt(data.full)} in Full guide · {fmt(data.collections['Outside full guide']||0)} outside · {fmt(data.collections['Adult 18+']||0)} adult · {fmt((data.counts.Hidden||0)-(data.collections['Adult 18+']||0))} hidden or disabled.</p></section>}
    {(collection||sportsView)&&<section className="collectionbar">
     {sportsView&&<>
       <div className="sportModes">
        <div className="presets">{[['','Everything'],['channels','Channels only'],['networks','Core networks'],['regional','Regional'],['events','Event feeds'],['multi','Multiple providers']].map(([id,label])=><button key={id} aria-pressed={feedType===id} onClick={()=>{setFeedType(id);setOrigin('');reset()}}>{label}</button>)}</div>
        <button className="sportReset" onClick={resetSports}>Reset filters</button>
       </div>
       <div className="sportSummary">{loading?'Filtering…':fmt(data.found)+' results'} · {feedType==='networks'?'Recognized sports networks without event slots. ':feedType==='multi'?'At least two distinct providers, not verified backups. ':''}Schedule evidence is from the saved guide, not a playback check.</div>
       <div className="presets sportbuttons">{['','NFL','NBA','MLB','NHL','College','Soccer','Regional networks','Other sports'].map(t=><button key={t} aria-pressed={sport===t} onClick={()=>{setSport(t);setService('');setOrigin('');reset()}}>{t?t+' · '+fmt(data.sports[t]||0):'All sports'}</button>)}</div>
       <div className="sportfilters">
        <select aria-label="Schedule evidence" value={evidence} onChange={e=>{setEvidence(e.target.value);setOrigin('');reset()}}>
         <option value="">Any schedule</option><option value="useful">Guide title or named event</option><option value="scheduled">Current or next guide title</option><option value="named">Date or matchup only</option><option value="clean">Hide placeholders</option><option value="placeholder">Placeholders only</option><option value="unknown">No schedule evidence</option>
        </select>
        <select aria-label="Sport or league" value={sport} onChange={e=>{setSport(e.target.value);setService('');setOrigin('');reset()}}><option value="">Browse all sports & leagues</option>
        {sport&&!data.sports[sport]&&<option value={sport}>{sport} (0)</option>}
        {Object.keys(data.sports).sort().map(t=><option key={t} value={t}>{t} ({fmt(data.sports[t])})</option>)}</select>
        <select aria-label="Sports service" value={service} onChange={e=>{setService(e.target.value);setOrigin('');reset()}}><option value="">All services & networks</option>
        {service&&!data.services[service]&&<option value={service}>{service} (0)</option>}
        {Object.keys(data.services).sort().map(t=><option key={t} value={t}>{t} ({fmt(data.services[t])})</option>)}</select>
       </div>
      </>}
     {!sportsView&&Object.keys(data.services).length>0&&<div className="presets"><button aria-pressed={!service} onClick={()=>{setService('');setOrigin('');reset()}}>{pack==='Outside full guide'?'All reasons':'All services'}</button>
     {Object.entries(data.services).sort(([a],[b])=>a.localeCompare(b)).map(([label,n])=><button key={label} aria-pressed={service===label} onClick={()=>{setService(label);setOrigin('');reset()}}>{label} · {fmt(n)}</button>)}</div>}
     {pack==='Music & radio'&&<div className="mode"><label><input type="checkbox" checked={coverage==='audio'} onChange={e=>{quality(e.target.checked?'audio':'');setService('');setOrigin('');reset()}}/>Audio stations only</label></div>}
     <select aria-label="Original provider group" value={origin} onChange={e=>{setOrigin(e.target.value);reset()}}><option value="">All original groups ({fmt(Object.keys(data.originals).length)})</option>
     {Object.entries(data.originals).sort(([a],[b])=>data.names[a].Name.localeCompare(data.names[b].Name)).map(([id,n])=><option key={id} value={id}>{data.names[id].Name||'Ungrouped'} · {providerName(data.names[id].Provider)} ({fmt(n)})</option>)}</select>
     </section>}
    <section className="table">
     <div className="tools"><label><Search size={17}/><input ref={input} type="search" placeholder={raw?'Search original groups':'Find a channel or programme'} aria-label="Search" value={q} onChange={e=>{search(e.target.value);reset()}}/><kbd>/</kbd></label>
      {!group&&<label className="filter"><ListFilter size={16}/><select aria-label="Filter by provider" value={provider} onChange={e=>{setProvider(e.target.value);setOrigin('');reset()}}><option value="">All providers</option>{data.providers.map(p=><option key={p.ID} value={p.ID}>{p.Name}</option>)}</select></label>}
      {!raw&&!directory&&pack!=='Music & radio'&&<label className="filter"><select aria-label="Coverage" value={coverage} onChange={e=>{quality(e.target.value);setOrigin('');reset()}}><option value="">All coverage</option>{['Events & PPV','Streaming'].includes(pack)&&<optgroup label="Snapshot evidence"><option value="schedule:scheduled">Current or next title</option><option value="schedule:named">Date or matchup only</option><option value="schedule:placeholder">Placeholder</option><option value="schedule:unknown">No schedule evidence</option></optgroup>}<option value="epg">With listings</option><option value="missing">Missing listings</option><option value="backups">Multiple sources</option><option value="single">Single source</option><option value="review">Check matches</option></select></label>}
      <span className="found">{loading?'Updating…':fmt(data.found)+(raw?' group':' channel')+(data.found===1?'':'s')}</span>
     </div>
     {failure&&<div role="alert">{failure}<button onClick={()=>{clear();reload(x=>x+1)}}>Refresh</button></div>}
     {preview===null&&selected.length>0&&<div className="batch"><button aria-label="Deselect all" onClick={clear}><X size={16}/></button><b>{selected.length} selected</b>
      <select value={target} aria-label="Destination" onChange={e=>choose(e.target.value)}><option value="">Move to…</option><optgroup label="Everyday TV">{data.shelves.map(x=><option key={x}>{x}</option>)}</optgroup><option value="@create">+ New category</option><optgroup label="Set aside">{data.outside.map(x=><option key={x}>{x}</option>)}</optgroup><option value="@auto">Use suggestions</option></select>
      {target==='@create'&&<input autoFocus value={custom} maxLength={48} onChange={e=>name(e.target.value)} placeholder="Category name"/>}
      <button disabled={!target||blocked||target==='@create'&&!custom.trim()} onClick={()=>edit('route')} className="primary">Apply</button>
      <button disabled={blocked} onClick={()=>edit('route',selected,'Hidden')}><EyeOff/>Hide</button>
     </div>}
     <div className="columns"><input type="checkbox" aria-label="Select this page" checked={all} onChange={()=>select(all?[]:ids)}/><span>{raw?'Original group':'Channel'}</span><span>{raw?'Sample listings':'Programme snapshot'}</span><span>{raw?'Group rule':'Category'}</span><span>{raw?'Listings':'Sources'}</span><span/></div>
     <div aria-busy={loading}>{raw?data.groups.map(g=><div className="line" key={g.ID}>
      <input type="checkbox" aria-label={'Select '+g.Name} checked={selected.includes(g.ID)} onChange={()=>toggle(g.ID)}/>
      <button className="cells" onClick={()=>go('group','',g)}><span className="station"><span className="logo" style={{color:color(g.Name)}}><Folder size={19}/></span><span><b>{g.Name||'Ungrouped'}</b><small>{providerName(g.Provider)}</small></span></span><span className="show">{g.Examples.join(' · ')}</span><span><em>{g.Route||'Automatic'}</em></span><span>{fmt(g.Count)}</span><ChevronRight/></button>
     </div>):data.rows.map(c=><div key={c.ID}>
      <div className="line"><input type="checkbox" aria-label={'Select '+c.Name} checked={selected.includes(c.ID)} onChange={()=>toggle(c.ID)}/>
       <button className="cells" aria-expanded={family?open!==c.ID:open===c.ID} onClick={()=>expand(open===c.ID?'':c.ID)}>
        <span className="station"><span className="logo" style={{color:color(c.Name)}}>{c.Name.replace(/[^A-Za-z0-9]/g,'').slice(0,2).toUpperCase()||'TV'}</span><span><b title={c.Name}>{c.Category==='Local TV'?c.Name.split(' · ').slice(0,2).join(' · '):c.Name}</b><small title={c.Path}>{c.HoldReason?'Separate · Check schedule':directory?c.Path:c.Collection?(data.names[c.Sources[0].Group].Name||'Ungrouped')+' · '+providerName(data.names[c.Sources[0].Group].Provider):providerName(data.names[c.Sources[0].Group].Provider)+(c.Sources.length>1?' + '+(c.Sources.length-1):'')}{c.Held>0&&<span className="held"> · {c.Held} held</span>}</small></span></span>
        <span className="show">{c.Now||<small>{c.StationNote?'Schedules disagree':'No current listing'}</small>}{c.StationNote?<small>One station · Compare schedules</small>:directory&&c.Finding?<small>{c.Finding.Kind}</small>:c.Next&&<small>Next: {c.Next}</small>}</span>
        <span><em title={c.Service||c.Collection||c.Category} style={{color:color(c.Collection||c.Category)}}>{pack==='All sports'&&c.Sports?.length?(sport||c.Sports[0]):c.Collection?(c.Service||c.Collection):c.Category}</em></span>
        <span className="copies">{c.Sources.length}</span>{(family?open!==c.ID:open===c.ID)?<ChevronDown/>:<ChevronRight/>}
       </button>
      </div>
      {(family?open!==c.ID:open===c.ID)&&<section className="details">
       {c.Sports?.length?<div className="sporttags">{c.Sports.join(' · ')}{c.Service?' · '+c.Service:''}</div>:null}
       <div className="reason"><b>{c.Collection?c.Collection+' · Everyday TV: ':''}{c.Category} · {c.Why}</b><button onClick={()=>{select([c.ID]);choose('');window.scrollTo({top:0,behavior:'smooth'})}}><Plus/>Change category</button></div>
       <p>Suggested label: <b>{c.Path}</b></p>
       {c.StationNote&&<div className="guideFinding"><b>{c.StationNote}</b><p>Grouped for display only. Schedule differences do not authorize backup switching. Category changes apply to all listed sources.</p></div>}
       {c.Related>0&&<div className="reviewnote">{c.Held>0?c.Held+' additional source(s) held for review, not counted as backups.':c.HoldReason||c.Review}{!family&&<button onClick={()=>{go('directory');setProvider('');setScope('all');setFamily(c.Family);quality('review')}}>Compare {c.Related+1} rows</button>}</div>}
       <p>{c.Now||'No programme at snapshot time'}{c.Next&&' · Next: '+c.Next}</p>
       <p>{c.Sources.length} {c.Sources.length===1?'source':'sources'} · {new Set(c.Sources.map(s=>data.names[s.Group].Provider)).size} distinct provider(s) · Preview only, not ranked for playback</p>
       {c.GuideStatus&&<p className="guideVerdict"><b>{guideLabels[c.GuideStatus]}</b> · {guideHelp[c.GuideStatus]}</p>}
       {c.Finding&&<div className="guideFinding">
        <b>{c.Finding.Kind}</b><p>{c.Finding.Detail}</p>
        {c.Finding.Left&&<div className="guidePair">{([[c.Finding.Left,c.Finding.A],[c.Finding.Right,c.Finding.B]] as const).map(([name,show],j)=><div key={j}><small>{name}</small>{show.Title&&<><b>{show.Title}</b><small>{when(show.Start)} to {when(show.Stop)}</small></>}</div>)}</div>}
       </div>}
       {c.Sources.map((s,n)=><div key={n}>
        <div className="source"><span><b>{s.Name}</b><small>{providerName(data.names[s.Group].Provider)} · {data.names[s.Group].Name||'Ungrouped'} · {s.Suggestion} ({s.Why})</small></span><span>{s.Evidence}</span></div>
        {s.Guide&&<div className="nativeGuide">Original at snapshot: {s.Guide.Now||'No usable title'}{s.Guide.Next&&' · Next: '+s.Guide.Next}
         {!!s.Guide.Agreement&&<div>Schedule corroborated by {s.Guide.Agreement} other provider{s.Guide.Agreement===1?'':'s'} · not a playback test</div>}
         {s.Guide.Fills?.length?<details><summary>{fmt(s.Guide.Fills.length)} borrowed listing{s.Guide.Fills.length===1?'':'s'} · 24-hour preview</summary>
          {s.Guide.Fills.map(f=><p key={f.Start}><b>{f.Title}</b> · {when(f.Start)} to {when(f.Stop)}<br/>From {f.From} · {f.Proof}</p>)}
         </details>:null}</div>}
       </div>)}
      </section>}
     </div>)}</div>
     {!ids.length&&!loading&&<div className="empty"><Inbox size={28}/><b>No matches here</b><p>{sportsView?'No matching labels in this snapshot. Try all coverage or check the original provider groups.':'Try another filter or look through the original groups.'}</p>{sportsView&&<button onClick={resetSports}>Clear sports filters</button>}<button onClick={()=>{setProvider('');go('groups')}}>Browse provider groups</button></div>}
     <footer><span>{data.found?fmt(page*50+1)+'–'+fmt(page*50+ids.length)+' of '+fmt(data.found):'0 results'}</span>
      <button disabled={!page||blocked} onClick={()=>{setPage(page-1);clear();window.scrollTo(0,0)}}><ChevronLeft/>Previous</button><button disabled={blocked||(page+1)*50>=data.found} onClick={()=>{setPage(page+1);clear();window.scrollTo(0,0)}}>Next<ChevronRight/></button></footer>
    </section>
   </>}</article>
  </main>
  {message&&<div className="toast" role="status"><Check size={18}/>{message}</div>}
 </>
}
createRoot(document.getElementById('root')!).render(<Studio/>)
