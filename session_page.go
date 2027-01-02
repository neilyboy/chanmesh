package main

// signInPage is self-contained: the app's scripts and styles stay behind
// sign-in, so this page cannot load them.
const signInPage = `<!doctype html>
<html lang="en" data-theme="dark">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<meta name="theme-color" content="#0b111a">
<meta name="robots" content="noindex">
<title>Sign in · ChanMesh</title>
<link rel="icon" href="data:image/svg+xml,%3Csvg xmlns='http://www.w3.org/2000/svg' viewBox='0 0 64 64'%3E%3Crect width='64' height='64' rx='16' fill='%23102a20'/%3E%3Cpath d='M17 19 32 33 47 19M17 46 32 33 47 46M17 19v27m30-27v27' fill='none' stroke='%2349d99a' stroke-linejoin='round' stroke-width='3.5'/%3E%3C/svg%3E">
<style>
:root{color-scheme:dark;--bg:#0b111a;--surface:#121b27;--field:#0b111a;--border:#283646;--text:#e6edf5;--muted:#9caec1;--green:#72edaf;--on-green:#06251a;--danger:#ff9c97;--danger-bg:#2a1719;--danger-border:#5b2b2e}
:root[data-theme=light]{color-scheme:light;--bg:#f6f8f9;--surface:#fff;--field:#fff;--border:#dfe6e8;--text:#1d2c37;--muted:#526571;--green:#096957;--on-green:#fff;--danger:#a32729;--danger-bg:#fff0ef;--danger-border:#eacac8}
*{box-sizing:border-box}
html,body{height:100%}
body{margin:0;display:grid;place-items:center;padding:24px;background:var(--bg);color:var(--text);font:15px/1.5 Inter,ui-sans-serif,system-ui,-apple-system,"Segoe UI",sans-serif;-webkit-font-smoothing:antialiased}
main{width:100%;max-width:384px}
.brand{display:flex;align-items:center;gap:12px;margin:0 0 22px 2px}
.brand svg{flex:none}
.brand b{display:block;font-size:21px;font-weight:700;letter-spacing:-.02em;line-height:1.15}
.brand b span{color:var(--green)}
.brand small{display:block;margin-top:3px;color:var(--muted);font-size:10.5px;font-weight:600;letter-spacing:.14em}
form{background:var(--surface);border:1px solid var(--border);border-radius:14px;padding:26px 24px 24px}
h1{margin:0;font-size:19px;font-weight:650;letter-spacing:-.01em}
form>p{margin:6px 0 20px;color:var(--muted);font-size:13.5px}
label{display:block;margin-bottom:7px;font-size:13px;font-weight:600}
.field{position:relative}
.field input{width:100%;height:44px;padding:0 84px 0 13px;border:1px solid var(--border);border-radius:9px;background:var(--field);color:var(--text);font:inherit;outline:0}
input:focus-visible{border-color:var(--green);box-shadow:0 0 0 3px color-mix(in srgb,var(--green) 22%,transparent)}
.reveal{position:absolute;top:6px;right:6px;height:32px;padding:0 11px;border:0;border-radius:7px;background:transparent;color:var(--muted);font:inherit;font-size:12.5px;font-weight:600;cursor:pointer}
.reveal:hover{color:var(--text);background:color-mix(in srgb,var(--muted) 14%,transparent)}
.hint{margin:7px 0 0;color:var(--muted);font-size:12.5px}
.hint:empty{display:none}
.error{display:none;margin:12px 0 0;padding:10px 12px;border:1px solid var(--danger-border);border-radius:9px;background:var(--danger-bg);color:var(--danger);font-size:13.5px}
.error.on{display:block}
.submit{width:100%;height:44px;margin-top:16px;border:0;border-radius:9px;background:var(--green);color:var(--on-green);font:inherit;font-weight:650;cursor:pointer;transition:filter .15s}
.submit:hover{filter:brightness(1.07)}
.submit:disabled{opacity:.65;cursor:default}
:is(.submit,.reveal):focus-visible{outline:2px solid var(--green);outline-offset:2px}
footer{margin:16px 2px 0;color:var(--muted);font-size:12.5px}
.sr{position:absolute;width:1px;height:1px;overflow:hidden;clip:rect(0 0 0 0);white-space:nowrap}
@media(prefers-reduced-motion:reduce){.submit{transition:none}}
</style>
</head>
<body>
<main>
<div class="brand">
<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 64 64" width="42" height="42" aria-hidden="true"><rect width="64" height="64" rx="16" fill="#102a20"/><path d="M17 19 32 33 47 19M17 46 32 33 47 46M17 19v27m30-27v27" fill="none" stroke="#49d99a" stroke-linejoin="round" stroke-width="3.5"/><rect x="26.5" y="27.5" width="11" height="11" rx="3" transform="rotate(45 32 33)" fill="#82ffc8"/><circle cx="17" cy="19" r="4.5" fill="#82ffc8"/><circle cx="47" cy="19" r="4.5" fill="#82ffc8"/><circle cx="17" cy="46" r="4.5" fill="#82ffc8"/><circle cx="47" cy="46" r="4.5" fill="#82ffc8"/></svg>
<div><b>Chan<span>Mesh</span></b><small>LINEUP &amp; STREAMS</small></div>
</div>
<form id="form" novalidate>
<h1>Sign in</h1>
<p>Enter the admin password for this ChanMesh server.</p>
<input class="sr" type="text" name="username" value="admin" autocomplete="username" tabindex="-1" aria-hidden="true" readonly>
<label for="password">Password</label>
<div class="field">
<input id="password" name="password" type="password" autocomplete="current-password" autocapitalize="off" spellcheck="false" required autofocus aria-describedby="hint error">
<button class="reveal" id="reveal" type="button" aria-pressed="false" aria-controls="password">Show</button>
</div>
<p class="hint" id="hint" aria-live="polite"></p>
<div class="error" id="error" role="alert"></div>
<button class="submit" id="submit">Sign in</button>
</form>
<footer>You stay signed in on this browser for about six months, or until you sign out.</footer>
</main>
<script>
(function(){
try{if(localStorage.getItem('studio.theme')==='light')document.documentElement.dataset.theme='light'}catch(e){}
var form=document.getElementById('form'),field=document.getElementById('password'),reveal=document.getElementById('reveal'),hint=document.getElementById('hint'),error=document.getElementById('error'),submit=document.getElementById('submit')
function destination(){
var next=new URLSearchParams(location.search).get('next')||'/'
if(next.charAt(0)!=='/'||next.charAt(1)==='/'||next.indexOf('\\')>=0||next.indexOf('/login')===0)next='/'
return next+(next.indexOf('#')<0?location.hash:'')
}
function fail(message){error.textContent=message;error.classList.add('on');submit.disabled=false;submit.textContent='Sign in';field.focus();field.select()}
reveal.addEventListener('click',function(){
var show=field.type==='password'
field.type=show?'text':'password';reveal.textContent=show?'Hide':'Show';reveal.setAttribute('aria-pressed',String(show));field.focus()
})
field.addEventListener('keyup',function(e){hint.textContent=e.getModifierState&&e.getModifierState('CapsLock')?'Caps Lock is on.':''})
field.addEventListener('input',function(){error.classList.remove('on')})
form.addEventListener('submit',function(e){
e.preventDefault()
if(submit.disabled)return
if(!field.value){fail('Enter the admin password.');return}
error.classList.remove('on');submit.disabled=true;submit.textContent='Signing in…'
fetch('/api/session',{method:'POST',headers:{'Content-Type':'application/json'},credentials:'same-origin',body:JSON.stringify({Password:field.value})})
.then(function(res){return res.json().catch(function(){return {}}).then(function(body){
if(res.ok){submit.textContent='Signed in';location.replace(destination());return}
fail(body.error||'Sign-in did not work. Try again.')
})})
.catch(function(){fail('ChanMesh did not answer. Check that the server is running, then try again.')})
})
})()
</script>
</body>
</html>
`
