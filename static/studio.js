import {analytics} from './analytics.js'
const $ = selector=>document.querySelector(selector)
const editor=$('#editor'), fields=editor.elements, body=fields.Body
const promptBox=$('#confirm')
function confirmAction(title,description,action){
  $('#confirm h2').textContent=title
  $('#confirm p').textContent=description
  $('#confirm .danger').textContent=action
  promptBox.returnValue='cancel'
  promptBox.showModal()
  return new Promise(resolve=>{
    promptBox.addEventListener('close',()=>resolve(promptBox.returnValue==='ok'),{once:true})
  })
}

export async function setup(api,toast){
  let posts=await api('studio')
  let post={},dirty=false,uploadTarget,working=false
  const dashboard=$('#dashboard'),status=$('#editor .status')
  const profile=$('#profile')
  const showStats=analytics(api)
  $('#locked').hidden=true
  function message(msg){
    status.hidden=!msg
    status.textContent=msg||''
    if(msg)toast(msg)
  }
  function busy(state){
    working=state
    for(const el of fields)el.disabled=state
  }
  function cover(path){
    post.Cover=path||''
    $('#clear-cover').hidden=$('.cover-preview').hidden=!path
    $('#choose-cover span').textContent=path?'Change cover':'Add cover image'
    if(path)$('.cover-preview img').src=path
    else{
      fields.Alt.value=''
      $('.cover-preview img').removeAttribute('src')
    }
  }
  function list(){
    dashboard.hidden=false
    editor.hidden=true
    profile.hidden=true
    dirty=false
    $('.manage').replaceChildren()
    $('#known-topics').replaceChildren()
    for(const topic of new Set(posts.map(p=>p.Topic)))$('#known-topics').append(new Option(topic,topic))
    for(const p of posts){
      const card=document.createElement('article')
      card.dataset.slug=p.Slug
      card.innerHTML='<div><h3></h3><small></small></div><span class="post-stats"></span><a class="plain">View</a><button type="button" class="btn outline">Edit</button>'
      const view=card.querySelector('a')
      card.querySelector('h3').textContent=p.Title
      card.querySelector('small').textContent=(p.Published?'Published':'Draft')+' · '+p.Topic
      view.hidden=!p.Published
      view.href='/posts/'+p.Slug
      card.querySelector('button').onclick=()=>edit(p)
      $('.manage').append(card)
    }
    if(!posts.length)$('.manage').innerHTML='<div class="empty"><h2>Your first post starts here.</h2><p>Choose New post to begin writing.</p></div>'
    showStats(posts)
    history.replaceState(null,'','/studio')
    scrollTo(0,0)
  }
  function edit(p={}){
    message()
    post={...p}
    dashboard.hidden=true
    editor.hidden=false
    editor.reset()
    for(const name of ['Title','Topic','Summary','Alt','Body'])fields[name].value=p[name]||''
    cover(p.Cover)
    showBody()
    $('#delete').hidden=!p.Slug
    $('#draft').textContent=p.Published?'Unpublish':'Save draft'
    $('#editor [type=submit]').textContent=p.Published?'Update':'Publish'
    history.replaceState(null,'',p.Slug?'/studio?edit='+p.Slug:'/studio?new')
    scrollTo(0,0)
    fields.Title.focus({preventScroll:true})
    dirty=false
  }
  function showBody(){
    body.hidden=false
    $('#preview-body').hidden=true
    $('#preview').textContent='Preview'
    for(const b of document.querySelectorAll('.toolbar .round'))b.disabled=false
  }
  $('#new').onclick=()=>edit()
  $('#customize').onclick=()=>{
    dashboard.hidden=true
    profile.hidden=false
    profile.reset()
    profile.elements.Title.focus()
  }
  profile.oninput=()=>{dirty=true}
  $('#profile-cancel').onclick=async()=>{
    if(!dirty || await confirmAction('Discard changes?','Your current blog settings will stay the same.','Discard'))list()
  }
  profile.onsubmit=async e=>{
    e.preventDefault()
    const button=$('#profile [type=submit]')
    button.disabled=true
    try{
      await api('profile','POST',Object.fromEntries(new FormData(profile)))
      dirty=false
      location.assign('/')
    }catch(err){toast(err.message)}
    finally{button.disabled=false}
  }
  $('#cancel-edit').onclick=async()=>{
    if(!dirty || await confirmAction('Discard your changes?','Your last saved version will stay as it is.','Discard'))list()
  }
  editor.oninput=()=>{dirty=true}
  window.addEventListener('beforeunload',e=>{
    if(dirty){e.preventDefault();e.returnValue=true}
  })
  $('#preview').onclick=async()=>{
    if(body.hidden){showBody();body.focus();return}
    const preview=$('#preview-body')
    try{
      $('#preview').disabled=true
      preview.innerHTML=await api('preview','POST',{Body:body.value})
      if(!body.value.trim())preview.textContent='Start writing to see your preview.'
      $('#preview').textContent='Write'
      for(const b of document.querySelectorAll('.toolbar .round'))b.disabled=true
      preview.hidden=false
      body.hidden=true
    }catch(e){message(e.message)}
    finally{$('#preview').disabled=false}
  }
  function insert(prefix,suffix,placeholder){
    showBody()
    const start=body.selectionStart,end=body.selectionEnd
    const selected=body.value.slice(start,end)||placeholder
    body.setRangeText(prefix+selected+suffix,start,end,'end')
    body.focus()
    body.setSelectionRange(start+prefix.length,start+prefix.length+selected.length)
    dirty=true
  }
  const formats={
    bold:['**','**','bold text'],italic:['*','*','italic text'],
    heading:['\n\n## ','\n\n','Heading'],quote:['\n\n> ','\n\n','Quotation'],link:['[','](https://)','link text']
  }
  for(const b of document.querySelectorAll('[data-format]'))b.onclick=()=>insert(...formats[b.dataset.format])
  function pick(target){
    uploadTarget=target
    $('#pick').value=''
    $('#pick').click()
  }
  $('#inline').onclick=()=>pick('inline')
  $('#choose-cover').onclick=()=>pick('cover')
  $('#clear-cover').onclick=()=>{cover('');dirty=true}
  $('#pick').onchange=async()=>{
    const file=$('#pick').files[0]
    if(!file)return
    if(file.size>8388608){message('Please choose an image under 8 MB.');return}
    busy(true)
    message()
    try{
      const url=await api('upload','POST',file)
      busy(false)
      if(uploadTarget==='cover')cover(url)
      else insert('\n\n![',']('+url+')\n\n','Describe the image')
      dirty=true
      toast('Image added')
    }catch(e){message(e.message)}
    finally{busy(false)}
  }
  async function save(publish){
    if(working||!editor.reportValidity())return
    if(!fields.Title.value.trim()){fields.Title.focus();message('Add a post title.');return}
    if(publish&&!body.value.trim()){showBody();body.focus();message('Add some writing first.');return}
    if(!publish && post.Published && !await confirmAction('Unpublish this post?','This will take the article out of the public archive and keep it as a draft.','Unpublish'))return
    const payload={...post,...Object.fromEntries(new FormData(editor)),Published:publish}
    message()
    busy(true)
    try{
      const slug=await api('posts','POST',payload)
      dirty=false
      if(publish)location.assign('/posts/'+slug)
      else{
        posts=await api('studio')
        list()
        toast('Draft saved')
      }
    }catch(e){message(e.message)}
    finally{busy(false)}
  }
  editor.onsubmit=e=>{e.preventDefault();save(true)}
  $('#draft').onclick=()=>save(false)
  $('#delete').onclick=async()=>{
    if(!post.Slug||!await confirmAction('Delete this post?','This permanently removes the post and its bookmarks.','Delete'))return
    busy(true)
    try{
      await api('posts/'+post.Slug,'DELETE',{Version:post.Version})
      posts=posts.filter(p=>p.Slug!==post.Slug)
      list()
      toast('Post deleted')
    }catch(e){message(e.message)}
    finally{busy(false)}
  }
  const params=new URLSearchParams(location.search)
  const selected=posts.find(p=>p.Slug===params.get('edit'))
  if(selected||params.has('new'))edit(selected)
  else list()
}
