const $=selector=>document.querySelector(selector)
const number=value=>value.toLocaleString('en-US')
const compact=new Intl.NumberFormat('en-US',{notation:'compact',maximumFractionDigits:1})
const date=(seconds,options)=>new Date(seconds*1000).toLocaleString('en-US',{timeZone:'UTC',...options})
const monthDay={month:'short',day:'numeric'}
const clock={hour:'2-digit',minute:'2-digit',hourCycle:'h23'}

// Use the server clock so a laptop's timezone or clock skew can't shift a bucket.
export function series(data,days,users,slug){
  const step=days===1?3600:86400
  const length=days===1?24:days
  const first=Math.floor(data.AsOf/step)-length+1
  const values=Array.from({length},(_,i)=>({at:(i+first)*step,count:0}))
  for(const row of users?data.Signups:data.Readership){
    if(!users&&slug&&row.Slug!==slug)continue
    const point=values[Math.floor(row.At/step)-first]
    if(point)point.count+=row.Count
  }
  return values
}

export function analytics(api){
  const dashboard=$('#dashboard'),select=$('#which-post'),range=$('#range')
  const plot=$('.plot'),svg=$('#trend'),tip=$('.inspection')
  const order=$('#post-order'),sync=$('#sync')
  let data,posts=[],users=false,points=[],timer,busy=false,lastAttempt=0
  const bySlug=slug=>data?.Posts[slug]||{Views:0,Saves:0}
  function updatePosts(){
    const list=$('.manage')
    const items=new Map(Array.from(list.querySelectorAll('article'),card=>[card.dataset.slug,card]))
    const ranked=[...posts]
    if(order.value==='drafts')ranked.sort((a,b)=>Number(a.Published)-Number(b.Published))
    if(order.value==='views'||order.value==='saves'){
      const field=order.value==='views'?'Views':'Saves'
      ranked.sort((a,b)=>bySlug(b.Slug)[field]-bySlug(a.Slug)[field])
    }
    ranked.forEach(({Slug},i)=>{
      const item=items.get(Slug)
      if(data){
        const {Views,Saves}=bySlug(Slug)
        item.querySelector('.post-stats').textContent=number(Views)+(Views===1?' view':' views')+' · '+number(Saves)+(Saves===1?' save':' saves')
      }
      if(item!==list.children[i])list.insertBefore(item,list.children[i])
    })
  }
  order.onchange=updatePosts
  function draw(){
    tip.hidden=true
    const width=plot.clientWidth
    if(!width||!points.length)return
    const height=210,bottom=height-30,top=14
    const max=Math.max(...points.map(p=>p.count),4)
    const power=10**Math.floor(Math.log10(max/4))
    const unit=Math.ceil(max/4/power)*power
    const left=compact.format(unit*4).length*8+12,right=width-24
    const x=i=>left+(right-left)*i/(points.length-1)
    const y=n=>bottom-(bottom-top)*n/(4*unit)
    const path=points.map((p,i)=>(i?'L':'M')+x(i)+' '+y(p.count)).join(' ')
    svg.setAttribute('viewBox',`0 0 ${width} ${height}`)
    let markup='<defs><linearGradient id="wash" x1="0" x2="0" y1="0" y2="1"><stop stop-color="currentColor" stop-opacity=".21"/><stop offset="1" stop-color="currentColor" stop-opacity=".015"/></linearGradient></defs>'
    for(let i=0;i<5;i++){
      const pos=y(i*unit)
      markup+=`<line x1="${left}" x2="${right}" y1="${pos}" y2="${pos}"/><text x="${left-10}" y="${pos+4}" text-anchor="end">${compact.format(i*unit)}</text>`
    }
    const labels=Math.max(2,Math.min(points.length,9,Math.floor((right-left)/68)+1))
    for(let l=0;l<labels;l++){
      const i=Math.round(l*(points.length-1)/(labels-1))
      markup+=`<text x="${x(i)}" y="${height-5}" text-anchor="middle">${date(points[i].at,points.length===24?clock:monthDay)}</text>`
    }
    markup+=`<path d="${path} L${right} ${bottom} L${left} ${bottom}Z" fill="url(#wash)"/><path d="${path}" fill="none" stroke="currentColor" stroke-linejoin="round" stroke-width="2.6"/>`
    points.forEach((p,i)=>{
      if(points.length<=7||i===points.length-1)markup+=`<circle cx="${x(i)}" cy="${y(p.count)}" r="4"/>`
    })
    svg.innerHTML=markup+'<g visibility="hidden"><line stroke-dasharray="4 3" y1="8" y2="'+bottom+'"/><circle r="6"/></g>'
    const guide=svg.querySelector('g')
    svg.onpointermove=svg.onpointerdown=e=>{
      const cursor=e.clientX-svg.getBoundingClientRect().left
      const i=Math.min(points.length-1,Math.max(0,Math.round((cursor-left)/(right-left)*(points.length-1))))
      const p=points[i]
      guide.setAttribute('transform','translate('+x(i)+' 0)')
      guide.setAttribute('visibility','visible')
      guide.querySelector('circle').setAttribute('cy',y(p.count))
      tip.textContent=label(p.at)+' · '+number(p.count)
      tip.hidden=false
      tip.style.left=Math.max(0,Math.min(width-tip.offsetWidth,x(i)-tip.offsetWidth/2))+'px'
      tip.style.top=(y(p.count)<62?y(p.count)+14:y(p.count)-46)+'px'
    }
    svg.onpointerleave=svg.onpointercancel=()=>{
      guide.setAttribute('visibility','hidden')
      tip.hidden=true
    }
  }
  const label=at=>date(at,points.length===24?{...monthDay,...clock}:monthDay)
  new ResizeObserver(draw).observe(plot)
  function render(){
    select.hidden=users
    $('#show-views').setAttribute('aria-pressed',!users)
    $('#show-users').setAttribute('aria-pressed',users)
    if(!data)return
    points=series(data,Number(range.value),users,select.value)
    const total=points.reduce((sum,p)=>sum+p.count,0)
    const unit=users?(total===1?'new user':'new users'):(total===1?'view':'views')
    $('#period-total').textContent=number(total)
    $('#period-unit').textContent=unit+' this period'
    svg.setAttribute('aria-label',number(total)+' '+unit+' · '+range.selectedOptions[0].text+'. Detailed values in View data.')
    $('#series-column').textContent=users?'New users':'Post views'
    $('#series-table tbody').innerHTML=points.map(p=>`<tr><td>${label(p.at)}</td><td>${number(p.count)}</td></tr>`).join('')
    $('#series-table').hidden=plot.hidden=false
    draw()
  }
  select.onchange=range.onchange=render
  $('#show-users').onclick=()=>{users=true;render()}
  $('#show-views').onclick=()=>{users=false;render()}

  // Only a visible owner dashboard polls. Readers never request these data.
  async function refresh(){
    clearTimeout(timer)
    if(busy||document.hidden||dashboard.hidden)return
    const wait=60000-(Date.now()-lastAttempt)
    if(wait>0){timer=setTimeout(refresh,wait);return}
    busy=true
    lastAttempt=Date.now()
    try{
      data=await api('analytics')
      $('#total-views').textContent=number(data.Views)
      $('#total-users').textContent=number(data.Users)
      $('#total-saves').textContent=number(data.Saves)
      updatePosts()
      render()
      sync.textContent='Updated '+date(data.AsOf,clock)+' UTC · Refreshes every minute'
      sync.className='current'
    }catch{
      sync.className='unavailable'
      sync.textContent='Analytics unavailable. Retrying in a minute.'
    }finally{
      busy=false
      timer=setTimeout(refresh,60000)
    }
  }
  document.addEventListener('visibilitychange',refresh)
  addEventListener('pagehide',()=>clearTimeout(timer))
  return all=>{
    posts=all
    $('#total-posts').textContent=number(posts.filter(p=>p.Published).length)
    const chosen=select.value
    select.replaceChildren(new Option('All posts',''),...posts.map(p=>new Option(p.Title,p.Slug)))
    if(posts.some(p=>p.Slug===chosen))select.value=chosen
    updatePosts()
    render()
    refresh()
  }
}
