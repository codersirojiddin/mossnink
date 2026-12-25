const $ = (s, parent = document) => parent.querySelector(s)
const all = (s, parent = document) => Array.from(parent.querySelectorAll(s))
const root = document.documentElement
const {page, auth: authURL} = root.dataset
const auth = $('#auth')
let user, neon, pendingBookmark, toastTimer
function toast(message){
  const box = $('.toast')
  box.textContent = message
  box.hidden = false
  clearTimeout(toastTimer)
  toastTimer = setTimeout(()=>box.hidden=true,3100)
}
function remember(key,value){
  try {localStorage.setItem(key,value)} catch {}
}

async function api(path, method='GET', payload){
  const headers = {'X-Blog-Request':'1'}
  let body
  if (neon) {
    const {data,error} = await neon.getSession()
    if (error) throw new Error(error.message || 'Couldn’t check your session.')
    if(path==='me'&&!data?.user)return null
    // The SDK populates session.token from the set-auth-jwt response header.
    // When it isn't available, request the JWT explicitly, never send a raw session ID.
    if (data?.user) {
      let access=data.session?.token
      if(!access||access.split('.').length!==3)access=(await checked(neon.token()))?.token
      if(!access)throw new Error('Couldn’t verify this session. Sign in again.')
      headers.Authorization='Bearer '+access
    }
  }
  if (payload instanceof File) body = payload
  else if(payload!==undefined){
    headers['Content-Type']='application/json'
    body=JSON.stringify(payload)
  }
  const res = await fetch('/api/'+path,{method, body, headers})
  const json = await res.json()
  if(!res.ok) throw new Error(json.error || 'Please try again.')
  if(path==='me' && headers.Authorization && !json)throw new Error('Couldn’t verify this session. Sign in again.')
  return json
}

// Masthead and motion
$('#top').onclick=()=>window.scrollTo(0,0)
$('#theme').onclick=()=>{
  root.dataset.theme=root.dataset.theme==='dark'?'light':'dark'
  remember('theme',root.dataset.theme)
}
const pollen=$('#pollen')
if(pollen && !matchMedia('(prefers-reduced-motion: reduce)').matches){
  for(let i=0;i<19;i++){
    const fleck=document.createElement('i')
    for(const [key,val] of Object.entries({x:(28+Math.random()*72)+'%',size:(2+Math.random()*4)+'px',speed:(7+Math.random()*8)+'s',delay:-Math.random()*17+'s'})){
      fleck.style.setProperty('--'+key,val)
    }
    pollen.append(fleck)
  }
}
function closeMenus(except){
  for(const pop of all('.pop')){
    if(pop===except)continue
    $('.dropdown',pop).hidden=true
    $('button',pop).setAttribute('aria-expanded','false')
  }
  if(except!==$('#menu')){
    $('#navigation').classList.remove('open')
    $('#menu').setAttribute('aria-expanded','false')
  }
}
document.addEventListener('click',e=>closeMenus(e.target.closest('.pop,#menu')))
for(const pop of all('.pop')){
  const button=$('button',pop),panel=$('.dropdown',pop)
  button.onclick=()=>{
    panel.hidden=!panel.hidden
    button.setAttribute('aria-expanded',!panel.hidden)
  }
  pop.addEventListener('focusout',e=>{
    if(e.relatedTarget && !pop.contains(e.relatedTarget))closeMenus()
  })
}
$('#menu').onclick=()=>$('#menu').setAttribute('aria-expanded',$('#navigation').classList.toggle('open'))
for(const dialog of all('dialog')){
  dialog.addEventListener('click',e=>{
    if(e.target!==dialog)return
    const {left,right,top,bottom}=dialog.getBoundingClientRect()
    if(e.clientX<left||e.clientX>right||e.clientY<top||e.clientY>bottom)dialog.close('cancel')
  })
  $('[data-close]',dialog)?.addEventListener('click',()=>dialog.close())
}
document.addEventListener('keydown',e=>{
  if(e.key==='Escape')closeMenus()
  if(e.key==='/' && !$('dialog[open]') && !e.target.matches('input, textarea')){
    e.preventDefault()
    $('#search-btn').click()
  }
})
if($('#progress')){
  const progress=()=>$('#progress').style.transform='scaleX('+Math.min(1,scrollY/Math.max(1,root.scrollHeight-innerHeight))+')'
  addEventListener('scroll',progress,{passive:true})
  addEventListener('resize',progress)
  progress()
  $('#copy').onclick=async()=>{
    try{
      await navigator.clipboard.writeText(location.origin+location.pathname)
      toast('Link copied')
    }catch{toast('Copy the link from your address bar.')}
  }
}

// Search always works for visitors, even if a sign-in service is offline.
const results=$('.results'), query=$('#query')
let request=0, debounce
async function search(){
  const id=++request
  try {
    const response=await fetch('/api/search?q='+encodeURIComponent(query.value.trim()))
    if(!response.ok)throw new Error()
    const posts=await response.json()
    if(id!==request)return
    results.replaceChildren()
    for(const p of posts){
      const a=document.createElement('a'), meta=document.createElement('small')
      a.href='/posts/'+p.Slug
      a.textContent=p.Title
      meta.textContent=p.Topic+' · '+p.Day
      a.append(meta)
      results.append(a)
    }
    if(!posts.length)results.innerHTML='<p>No posts found. Try another keyword.</p>'
  }catch{if(id===request)results.innerHTML='<p>Search is unavailable. Please try again.</p>'}
}
$('#search-btn').onclick=()=>{
  $('#search').showModal()
  query.value=''
  query.focus()
  results.textContent=''
  search()
}
query.oninput=()=>{
  request++
  clearTimeout(debounce)
  debounce=setTimeout(search,125)
}
query.onkeydown=e=>{
  if(e.key==='Enter')$('.results a')?.click()
}

// Reading lists
let topic=''
function renderCollection(){
  if(!$('.collection'))return
  let count=0,year
  for(const card of all('[data-post],.archive-list h2')){
    if(card.tagName==='H2'){
      year=card
      year.hidden=true
      continue
    }
    const visible=(!topic||card.dataset.topic===topic) && (page!=='saved'||user?.Saved.includes(card.dataset.post))
    card.hidden=!visible || (page==='home' && count>=6)
    if(visible){
      count++
      if(year)year.hidden=false
    }
  }
  if(page==='saved'){
    if($('.posts'))$('.posts').hidden=false
    const empty=$('#no-posts')
    empty.hidden=count>0
    $('.tools')?.toggleAttribute('hidden',!user?.Saved.length)
    if(!user){
      empty.innerHTML='<h2>Save a post for later</h2><p>Sign in to see your reading list.</p><button class="btn">Sign in</button>'
      $('button',empty).onclick=()=>openAuth()
    }else if(!count){
      empty.innerHTML=topic?'<h2>No saved posts in this topic</h2><p>Choose another topic to see your bookmarks.</p>':'<h2>Your reading list is empty</h2><p>Tap the bookmark on a post to save it for later.</p><a class="btn" href="/">Explore posts</a>'
    }
  }
}
function mode(value){
  if(!$('.posts'))return
  $('.posts').dataset.mode=value
  for(const b of all('button[data-mode]'))b.setAttribute('aria-pressed',value===b.dataset.mode)
}
try{if(localStorage.getItem('mode')==='rows')mode('rows')}catch{}
for(const b of all('button[data-mode]'))b.onclick=()=>{
  mode(b.dataset.mode)
  remember('mode',b.dataset.mode)
}
for(const b of all('[data-filter]'))b.onclick=()=>{
  topic=b.dataset.filter
  $('.topics span').textContent=topic||'All topics'
  for(const o of all('[data-filter]'))o.setAttribute('aria-pressed',o===b)
  closeMenus()
  $('.topics').focus()
  renderCollection()
}
if(page!=='saved')renderCollection()

function syncBookmarks(){
  for(const button of all('.bookmark')){
    const saved=!!user?.Saved.includes(button.dataset.slug)
    button.setAttribute('aria-pressed',saved)
    button.title=saved?'Remove from saved posts':'Save post'
    button.setAttribute('aria-label',button.title)
  }
  renderCollection()
}
async function save(slug,saved){
  try{
    await api('saved/'+slug,'POST',{Saved:saved})
    user.Saved=user.Saved.filter(s=>s!==slug)
    if(saved)user.Saved.push(slug)
    syncBookmarks()
    toast(saved?'Saved to your reading list':'Removed from your reading list')
  }catch(err){toast(err.message)}
}
for(const button of all('.bookmark')){
  button.onclick=async()=>{
    if(!user){openAuth(button.dataset.slug);return}
    button.disabled=true
    await save(button.dataset.slug,!user.Saved.includes(button.dataset.slug))
    button.disabled=false
  }
}

// Email and password for the local preview, Neon Better Auth for hosted sites.
const form=$('#email-form'),submit=$('[type=submit]',form)
const status=$('.status',form)
let authStep='login'
const prompts={
  login:['Welcome back','Sign in to access your saved posts.','Sign in'],
  signup:['Create an account','Keep your favorite posts in one place.','Sign up'],
  forgot:['Reset password','Enter your email to request a reset code.','Send reset code'],
  reset:['Choose a password','If the account exists, a code is on its way. Enter it below with a new password.','Reset password'],
  verify:['Check your inbox','Enter the verification code sent to your email.','Verify email']
}
function authMessage(msg,success=false){
  status.hidden=!msg
  status.setAttribute('role',success?'status':'alert')
  status.textContent=msg||''
}
function authMode(step){
  authStep=step
  authMessage()
  const [heading,caption,label]=prompts[step]
  const credentials=step==='login'||step==='signup', code=step==='verify'||step==='reset'
  $('#auth-heading').textContent=heading
  $('.auth-caption').textContent=credentials&&pendingBookmark?'Sign in or join to save this post for later.':
    credentials&&page==='studio'&&authURL?'Use your own email or Google account for the writing desk.':caption
  for(const el of all('#google,#google-hint,.or'))el.hidden=!credentials
  $('#forgot').hidden=!authURL||step!=='login'
  form.elements.email.readOnly=code
  $('#otp-row').hidden=form.elements.otp.disabled=!code
  form.elements.otp.required=code
  form.elements.otp.value=''
  $('#password-row').hidden=form.elements.password.disabled=!(credentials||step==='reset')
  $('#password-row span').textContent=step==='reset'?'New password':'Password'
  form.elements.password.autocomplete=step==='login'?'current-password':'new-password'
  if(!credentials)form.elements.password.value=''
  revealPassword(false)
  submit.textContent=label
  $('.swap span').textContent=step==='login'?'New here?':step==='signup'?'Already have an account?':''
  $('#switch-auth').textContent=step==='login'?'Sign up':step==='signup'?'Sign in':'Back to sign in'
  if(auth.open)(code?form.elements.otp:form.elements.email).focus()
}
function openAuth(slug){
  pendingBookmark=slug
  form.reset()
  authMode('login')
  auth.showModal()
  form.elements.email.focus()
}
for(const btn of all('[data-login]'))btn.onclick=()=>openAuth()
$('#switch-auth').onclick=()=>authMode(authStep==='login'?'signup':'login')
$('#forgot').onclick=()=>authMode('forgot')
function revealPassword(show){
  form.elements.password.type=show?'text':'password'
  $('#reveal').setAttribute('aria-label',show?'Hide password':'Show password')
  $('#reveal use').setAttribute('href','/static/icons.svg#'+(show?'eye-slash':'eye'))
}
$('#reveal').onclick=()=>revealPassword(form.elements.password.type==='password')
function busy(active){
  submit.disabled=active
  submit.setAttribute('aria-busy',active)
  $('#google').disabled=active || !neon
  $('#switch-auth').disabled=$('#forgot').disabled=active
}
const callbackURL=()=>location.origin+location.pathname+location.search
function friendlyError(err){
  const code=String(err.code||'').toLowerCase()
  if(['invalid_credentials','invalid_email_or_password','invalid_password','user_not_found'].includes(code))return 'The email or password doesn’t match.'
  if(code.includes('already_exists'))return 'That email is already registered. Try signing in.'
  if(code.includes('otp'))return 'That code is invalid or expired. Request another code and try again.'
  if(err.status===429)return 'Too many attempts. Please wait a minute and try again.'
  if(err instanceof TypeError || err.status>=500)return 'Couldn’t reach the sign-in service. Please try again.'
  return err.message||'Couldn’t sign in. Please try again.'
}
async function checked(request){
  const result=await request
  if(result.error)throw result.error
  return result.data
}
$('#google').onclick=async()=>{
  if(!neon)return
  busy(true)
  authMessage()
  try{
    if(pendingBookmark)sessionStorage.setItem('bookmark',pendingBookmark)
    await checked(neon.signIn.social({provider:'google',callbackURL:callbackURL(),errorCallbackURL:callbackURL()}))
  }catch(err){
    sessionStorage.removeItem('bookmark')
    authMessage(friendlyError(err))
  }finally{busy(false)}
}
form.onsubmit=async e=>{
  e.preventDefault()
  if(submit.disabled)return
  const {email:address,password,otp}=Object.fromEntries(new FormData(form))
  const email=address.trim()
  authMessage()
  busy(true)
  try{
    if(authURL){
      if(!neon)throw new Error('Couldn’t load sign-in. Refresh and try again.')
      const details={email,password,callbackURL:callbackURL()}
      if(authStep==='forgot'){
        await checked(neon.emailOtp.requestPasswordReset({email}))
        authMode('reset')
        return
      }
      if(authStep==='reset'){
        await checked(neon.emailOtp.resetPassword({email,otp:otp.trim(),password}))
        authMode('login')
        form.elements.password.value=''
        authMessage('Your password was changed. Sign in with your new password.',true)
        return
      }
      if(authStep==='verify'){
        await checked(neon.emailOtp.verifyEmail({email,otp:otp.trim()}))
      }else if(authStep==='signup'){
        const data=await checked(neon.signUp.email({...details,name:email.split('@')[0]}))
        if(!data?.token && !(await checked(neon.getSession()))?.user){
          authMode('verify')
          return
        }
      }else await checked(neon.signIn.email(details))
    }else await api('auth/'+authStep,'POST',{email,password})
    await refreshUser()
    if(!user){
      if(authStep==='verify'){
        authMode('login')
        authMessage('Email verified. You can sign in now.',true)
      }else authMessage('Your session couldn’t be restored. Allow cookies for this site and try again.')
      return
    }
    auth.close()
    form.reset()
    if(pendingBookmark)await save(pendingBookmark,true)
    else toast(authStep==='signup'?'Account created':'Signed in')
    pendingBookmark=undefined
  }catch(err){
    if(neon && String(err.code).toLowerCase()==='email_not_verified'){
      try{
        await checked(neon.emailOtp.sendVerificationOtp({email,type:'email-verification'}))
        authMode('verify')
      }catch(problem){authMessage(friendlyError(problem))}
    }else authMessage(friendlyError(err))
  }finally{busy(false)}
}
$('#logout').onclick=async()=>{
  try{
    if(neon){
      const {error}=await neon.signOut()
      if(error)throw error
    }else await api('auth/logout','POST')
    if(page==='studio'||page==='saved')location.assign('/')
    else location.reload()
  }catch(err){toast(err.message)}
}
let deskReady=false
async function refreshUser(){
  user=await api('me')
  if(user&&neon&&!user.Email)user.Email=(await neon.getSession()).data?.user?.email
  $('.signin').hidden=!!user
  $('.account').hidden=!user
  for(const item of all('.owner'))item.hidden=!user?.Owner
  if(user){
    $('.avatar').textContent=user.Email?.[0]?.toUpperCase()||'M'
    $('#account-email').textContent=user.Email||'My account'
  }
  syncBookmarks()
  if(page==='studio'&&user){
    if(user.Owner&&!deskReady){
      const {setup}=await import('./studio.js')
      await setup(api,toast)
      deskReady=true
    }else if(!user.Owner){
      $('#locked [data-login]').hidden=true
      const claim=$('#claim')
      claim.hidden=!user.CanSetup
      $('#locked p').textContent=user.CanSetup
        ?'Confirm that '+user.Email+' should own this blog.'
        :'Only the blog owner can publish. Sign out to switch accounts.'
      claim.onsubmit=async e=>{
        e.preventDefault()
        const btn=$('button',claim),note=$('.status',claim)
        note.hidden=btn.disabled=true
        try{
          await api('setup-owner','POST',{Password:claim.elements.code.value.trim()})
          claim.reset()
          await refreshUser()
          toast('Your writing desk is ready')
        }catch(err){
          note.textContent=err.message
          note.hidden=false
        }finally{btn.disabled=false}
      }
    }
  }
}
async function init(){
  try{
    if(authURL){
      $('#google').disabled=true
      const {createAuthClient}=await import('./neon.js')
      neon=createAuthClient(authURL)
      $('#google').disabled=false
      const current=new URL(location.href)
      if(current.searchParams.has('error')){
        current.searchParams.delete('error')
        current.searchParams.delete('error_description')
        history.replaceState(null,'',current.pathname+current.search)
        sessionStorage.removeItem('bookmark')
        openAuth()
        authMessage('Google sign-in was canceled or unavailable. You can try again or use your email.')
      }
    }
    await refreshUser()
    const saved=sessionStorage.getItem('bookmark')
    if(saved){
      sessionStorage.removeItem('bookmark')
      if(user&&all('.bookmark').some(el=>el.dataset.slug===saved))await save(saved,true)
    }
  }catch(err){
    if(page==='studio'||page==='saved')toast(friendlyError(err))
  }
}
addEventListener('pageshow',e=>{if(e.persisted)location.reload()})
init()
