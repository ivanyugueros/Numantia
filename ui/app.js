const $ = id => document.getElementById(id)
const labels = {plugin:'External plugin',path:'Protected path', added:'Added text', lines:'Change size', ai:'AI review'}
const tips = {
  plugin:'Enter the registered plugin name. Enabled plugins receive patches, including during simulations.',
  path:'Go regular expression matched against new and old file paths.',
  added:'Go regular expression matched against each added line.',
  lines:'Maximum additions plus deletions, from 1 to 999999.',
  ai:'Describe when to flag a change. Enabling this sends file names and patches to the configured model endpoint. A missing key fails the check.'
}
let token, state, revision, tab="checks", selected="", generation=0
function node(tag,text,cls=''){
  const el=document.createElement(tag)
  el.textContent=text
  el.className=cls
  return el
}
async function request(path,body){
  const res=await fetch('/api/v1/'+path,{
    method:body?'POST':'GET',headers:{'X-Repository':selected, Authorization:'Bearer '+token,'Content-Type':'application/json'},
    body:JSON.stringify(body)
  })
  if(!res.ok) throw Error(await res.text())
  return res.json()
}
async function refresh(){
  const id=++generation
  const data=await request('state')
  if(id!==generation)return
  state=data
  $('workspace').hidden=$('logout').hidden=false
  $('login').hidden=true
  selected=state.repo
  $('repo').hidden=false
  $('repo').replaceChildren(...(state.repos||[state.repo]).map(n=>new Option(n,n)))
  $('repo').value=selected
  $('approval').textContent=state.approval?'Low risk only':'Manual approval'
  $('status').replaceChildren(node('p',state.github?'GitHub token set':'GitHub token missing'),node('p',state.model?'Model key set':'Model key missing'))
  $('message').textContent=''
  render()
}
function render(){
  const viewingRuns=tab==='runs'
  const extra=!['checks','runs'].includes(tab)
  document.querySelectorAll('nav button').forEach(el=>el.classList.toggle('active',el.id===tab))
  $('grid').hidden=extra
  $('tools').hidden=!extra
  $('new').hidden=extra||viewingRuns
  if(extra){renderTools();return}
  const list=$('list')
  list.replaceChildren()
  $('checks').classList.toggle('active',!viewingRuns)
  $('runs').classList.toggle('active',viewingRuns)
  $('new').hidden=viewingRuns
  $('filters').style.display=viewingRuns?'none':'flex'
  $('heading').textContent=viewingRuns?'Run history':'Checks'
  if(viewingRuns){
    $('subtitle').textContent='Last 100 reviews posted to GitHub'
    for(const run of state.reports||[]){
      const row=node('details','')
      row.append(node('summary','#'+run.Number+' · '+run.Decision+' · '+run.Time),
        node('p',run.SHA+' · '+run.Risk+' risk · '+(run.Score??'—')+'/100'),node('p',(run.Factors||[]).join(' · ')))
      for(const f of run.Findings){
        row.append(node('p',f.Status.toUpperCase()+' · '+f.Name+' r'+f.Revision+' — '+f.Detail))
        if(run.ID&&f.Kind==='ai'&&f.Status==='flag'){
          const select=node('select','')
          select.setAttribute('aria-label','Rate '+f.Name)
          select.append(new Option('Rate finding','unrated'),new Option('Valid','valid'),new Option('False positive','false-positive'))
          select.value=state.labels?.[run.ID+'/'+f.ID]||'unrated'
          select.onchange=async()=>{
            try{await request('feedback',{report:run.ID,check:f.ID,label:select.value});await refresh()}
            catch(err){$('message').textContent=err.message}
          }
          row.append(select)
        }
      }
      list.append(row)
    }
  }else{
    const checks=state.checks||[]
    $('subtitle').textContent=checks.filter(c=>c.enabled).length+' enabled · '+checks.length+' total · Schema v1'
    for(const c of checks){
      if(!(c.name+' '+c.id).toLowerCase().includes($('search').value.toLowerCase()))continue
      if($('type').value && $('type').value!==(['ai','plugin'].includes(c.kind)?c.kind:'other'))continue
      const row=node('button','','item'),text=node('span','')
      text.append(node('b',c.name),node('p',(inherited(c)?'Organization · ':'')+labels[c.kind]+' · Revision '+c.revision))
      row.append(node('span',{plugin:'↗',path:'./',added:'+',lines:'#',ai:'✧'}[c.kind],'icon '+c.kind),text,
        node('span',c.enabled?'Enabled':'Disabled','badge'+(c.enabled?'':' off')),node('span','›'))
      row.onclick=()=>edit(c)
      list.append(row)
    }
  }
  if(!list.children.length)list.append(node('p',viewingRuns?'No reviews posted yet.':'No matching checks.','empty'))
}
function inherited(c){return c&&(state.org||[]).some(x=>x.id===c.id)}
function edit(c){
  const locked=!!inherited(c)
  for(const field of ['name','rule','kind','enabled'])$(field).disabled=locked
  $('save').hidden=locked
  $('title').textContent=locked?'Organization check':c?'Edit check':'New check'
  $('editor').reset()
  $('identifier').disabled=!!c
  $('identifier').value=c?.id||''
  $('name').value=c?.name||''
  $('rule').value=c?.rule||''
  $('enabled').checked=c?.enabled??true
  $('kind').value=c?.kind||'path'
  $('kind').onchange()
  revision=(c?.revision||0)+1
  $('save').textContent='Save revision '+revision
  $('history').hidden=!c
  $('history').open=false
  $('history').querySelector('pre').textContent=JSON.stringify((locked?state.org:state.history).filter(h=>h.id===c?.id),null,2)
  $('editor').querySelector('.error').textContent=''
  document.querySelector('dialog').showModal()
}
$('login').onsubmit=async e=>{
  e.preventDefault()
  token=$('token').value
  try{await refresh();$('token').value=''}catch(err){$('login').querySelector('.error').textContent=err.message}
}
$('logout').onclick=()=>location.reload()
document.querySelectorAll('nav button').forEach(btn=>btn.onclick=()=>{tab=btn.id;$('message').textContent='';render()})
$('repo').onchange=async()=>{
  selected=$('repo').value
  $('workspace').inert=true
  $('repo').disabled=true
  try{await refresh()}catch(e){selected=state.repo;$('repo').value=selected;$('message').textContent=e.message}
  finally{$('repo').disabled=false;$('workspace').inert=false}
}
$('search').oninput=$('type').onchange=render
$('new').onclick=()=>edit()
$('kind').onchange=()=>$('hint').textContent=tips[$('kind').value]
$('close').onclick=()=>document.querySelector('dialog').close()
$('refresh').onclick=()=>refresh().catch(e=>$('message').textContent=e.message)
$('editor').onsubmit=async e=>{
  e.preventDefault()
  $('save').disabled=true
  try{
    await request('checks',{apiVersion:'v1',id:$('identifier').value,revision,name:$('name').value,
      kind:$('kind').value,rule:$('rule').value,enabled:$('enabled').checked})
    document.querySelector('dialog').close()
    $('search').value=$('type').value=''
    $('refresh').click()
  }catch(err){$('editor').querySelector('.error').textContent=err.message}
  finally{$('save').disabled=false}
}

function download(filename,data){
  const url=URL.createObjectURL(new Blob([JSON.stringify(data,null,2)+'\n'],{type:'application/json'}))
  const a=node('a','');a.href=url;a.download=filename;a.click()
  setTimeout(()=>URL.revokeObjectURL(url),2000)
}
function action(text,fn){
  const btn=node('button',text)
  btn.onclick=async()=>{
    btn.disabled=true
    $('message').textContent=''
    try{await fn()}catch(err){$('message').textContent=err.message}
    finally{btn.disabled=false}
  }
  return btn
}
function renderTools(){
  const target=$('tools')
  target.replaceChildren()
  $('heading').textContent=$(tab).textContent
  const subtitle=$('subtitle')
  if(tab==='analytics'){
    subtitle.textContent='Last 100 posted reviews · '+state.repo
    const m=state.metrics
    const cards=node('div','','cards')
    for(const [name,value] of [['Reviews',m.Runs],['Passed',m.Passed],['Approved',m.Approved],['Mean risk',m.MeanRisk+'/100']]){
      const cell=node('div','')
      cell.append(node('small',name.toUpperCase()),node('h1',String(value)))
      cards.append(cell)
    }
    target.append(cards)
    if(state.reports?.length){
      target.append(node('h2','Recent risk scores'))
      const chart=node('div','','trend')
      for(const report of state.reports.slice(0,20)){
        const row=node('div','','risk-row')
        const meter=node('meter','')
        meter.max=100;meter.low=state.risk.maxLow;meter.high=80;meter.optimum=0;meter.value=report.Score||0
        meter.setAttribute('aria-label','Risk on PR '+report.Number)
        row.append(node('span','#'+report.Number),meter,node('span',String(report.Score??'—')),node('span',report.Time.slice(0,10)))
        chart.append(row)
      }
      target.append(chart,node('hr',''))
    }
    target.append(node('h2','AI verdict changes'),node('p','Comparisons use the same head, base, check and policy.'))
    target.append(node('p',m.Disagreements+' changes in '+m.Comparisons+' same-model comparisons'),
      node('p',m.ModelDisagreements+' changes in '+m.ModelChanges+' cross-model comparisons'),node('hr',''))
    for(const [model,t] of Object.entries(m.Models)){
      target.append(node('h2',model),node('p',t.Total+' evaluations · '+t.Flags+' flagged · '+t.Errors+' errors'),
        node('p',t.FalsePositives+' false positives among '+t.Rated+' rated flags'))
    }
    if(!Object.keys(m.Models).length)target.append(node('p','No AI reviews yet. Rate flagged findings in Run history.'))
    return
  }
  if(tab==='audit'){
    subtitle.textContent='Inherited checks, exceptions and recorded changes'
    target.append(action('Download compliance report',async()=>download('compliance.json',await request('compliance'))))
    for(const c of state.org||[])target.append(node('p',c.id+' · '+c.name+' · r'+c.revision))
    for(const e of state.exceptions||[])target.append(node('p',e.id+' · '+e.reason+' · '+(Date.parse(e.until)>Date.now()?'Expires ':'Expired ')+e.until))
    target.append(node('hr',''),node('h2','Audit log'))
    for(const e of [...state.audit||[]].reverse()){
      const event=node('details','')
      event.append(node('summary',[e.Time,e.Actor,e.Action].join(' · ')),node('pre',e.Action==='installation'?JSON.stringify(JSON.parse(e.Detail),null,2):e.Detail))
      target.append(event)
    }
    if(!state.audit?.length)target.append(node('p','No changes recorded yet.'))
    return
  }
  subtitle.textContent='Edit repository checks and risk weights. Inherited rules always apply.'
  const repo=selected
  const draft=node('textarea','')
  draft.id='draft';draft.rows=17;draft.spellcheck=false
  draft.setAttribute('aria-label','Policy JSON')
  const numbers=node('input','')
  numbers.placeholder='PR numbers, e.g. 12, 14';numbers.setAttribute('aria-label','PR numbers')
  const results=node('div','')
  const read=()=>JSON.parse(draft.value)
  target.append(node('h2','Policy JSON'),node('p','Increment the revision of each changed check. Disable checks instead of removing them.'),draft,
    action('Download policy',()=>download('policy.json',read())),
    action('Apply policy',async()=>{
      await request('policy',read())
      if(repo===selected){await refresh();$('message').textContent='Policy saved.'}
    }),node('hr',''),node('h2','Historical simulation'),
    node('p','Enter up to 10 pull request numbers. Runs enabled AI and plugins without posting a review or changing approval history.'),numbers,
    action('Simulate draft',async()=>{
      results.replaceChildren(node('p','Evaluating…'))
      try{
        const reports=await request('simulate',{numbers:numbers.value.split(',').map(Number),policy:read()})
        results.replaceChildren()
        for(const rep of reports){
          results.append(node('h2','#'+rep.Number+' · '+rep.Decision+' · '+rep.Score+'/100'),node('p',(rep.Factors||[]).join(' · ')))
          for(const f of rep.Findings)results.append(node('p',f.Status+' · '+f.Name+' — '+f.Detail))
        }
      }catch(err){results.replaceChildren();throw err}
    }),results)
  request('policy').then(p=>draft.value=JSON.stringify(p,null,2)).catch(err=>$('message').textContent=err.message)
}
