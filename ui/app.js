const $ = id => document.getElementById(id)
const labels = {rego:'OPA / Rego',plugin:'External plugin',path:'Protected path', added:'Added text', lines:'Change size', ai:'AI review'}
const tips = {
  rego:'Rego v1 · Define a boolean allow in numantia.pullrequest. Any deny message blocks approval. Use Policy & simulation to test on past PRs.',
  plugin:'Enter the registered plugin name. Enabled plugins receive patches, including during simulations.',
  path:'Go regular expression matched against new and old file paths.',
  added:'Go regular expression matched against each added line.',
  lines:'Maximum additions plus deletions, from 1 to 999999.',
  ai:'Describe when to flag a change. Enabling this sends file names and patches to the configured model endpoint. A missing key fails the check.'
}
let token, state, revision, tab="checks", selected="", generation=0, csrf="", role="admin"
const outlines = {
  checks:'M4 5h16v14H4z M8 12l3 3 5-6',
  runs:'M3 11a9 9 0 1 1 2 7M3 5v6h6M12 7v5l3 2',
  policy:'M8 3H5v7l-2 2 2 2v7h3m8-18h3v7l2 2-2 2v7h-3M10 12h4',
  analytics:'M4 4v16h16M8 15v-4m5 4V6m5 9v-6',
  audit:'M12 2 3 6v5q0 7 9 11 9-4 9-11V6Z M8 12l3 3 5-6',
  path:'M3 6q0-2 2-2h5l3 3h6q2 0 2 2v9q0 2-2 2H5q-2 0-2-2Z M3 10h18',
  added:'M9 5 2 12l7 7m6-14 7 7-7 7',
  lines:'M4 6h16M4 12h11M4 18h7',
  ai:'M10 4q1 8 8 9-7 1-8 9-1-8-8-9 7-1 8-9ZM19 2v6m-3-3h6',
  rego:'M9 4H5v16h4m6-16h4v16h-4M9 12l2 2 4-5',
  plugin:'M8 3v5m8-5v5M5 8h14v3a7 7 0 0 1-14 0ZM12 18v4',
  new:'M12 5v14M5 12h14',
  refresh:'M20 5v6h-6M4 19v-6h6M4.6 9a8 8 0 0 1 15-1l.4 3M4 13l.4 3a8 8 0 0 0 15-1',
  next:'m9 6 6 6-6 6'
}
function icon(name){
  const ns='http://www.w3.org/2000/svg'
  const svg=document.createElementNS(ns,'svg')
  const path=document.createElementNS(ns,'path')
  svg.setAttribute('viewBox','0 0 24 24')
  svg.setAttribute('aria-hidden','true')
  path.setAttribute('d',outlines[name])
  svg.append(path)
  return svg
}
for(const id of ['checks','runs','policy','analytics','audit','new','refresh']){
  $(id).prepend(icon(id))
}
$('approval-title').prepend(icon('audit'))
function node(tag,text,cls=''){
  const el=document.createElement(tag)
  el.textContent=text
  el.className=cls
  return el
}
async function request(path,body){
  const res=await fetch('/api/v1/'+path,{
    method:body?'POST':'GET',headers:{'X-Repository':selected, ...(token?{Authorization:'Bearer '+token}:{}), ...(csrf?{'X-CSRF-Token':csrf}:{}),'Content-Type':'application/json'},
    body:JSON.stringify(body)
  })
  if(!res.ok) throw Error(await res.text())
  return res.json()
}
async function refresh(){
  const id=++generation
  const data=await request('state')
  if(id!==generation)return
  if(data.setup){
    $('login').hidden=true
    $('logout').hidden=$('wizard').hidden=false
    $('provider').textContent=data.installURL?'Install the configured GitHub App in the next step.':data.github?'GitHub token set.':'Reviews need a server-side GitHub App or GITHUB_TOKEN. You can configure these later.'
    $('registration').hidden=!data.registration
    $('register').onclick=async()=>{
      try{
        const result=await request('setup/manifest?org='+encodeURIComponent($('orgName').value.trim()),{})
        const form=document.createElement('form')
        form.method='post'
        form.action=result.target
        form.target='_blank'
        form.rel='noopener noreferrer'
        const field=document.createElement('input')
        field.type='hidden'
        field.name='manifest'
        field.value=JSON.stringify(result.manifest)
        form.append(field)
        document.body.append(form)
        form.submit()
        form.remove()
        $('registrationNote').textContent='Complete registration in the GitHub tab, install the App, then save this repository.'
      }catch(err){$('registrationNote').textContent=err.message}
    }
    $('onboard').onsubmit=async e=>{
      e.preventDefault()
      const submit=e.target.querySelector('button')
      submit.disabled=true
      try{
        const result=await request('setup',{repo:$('project').value.trim(),branch:$('base').value.trim()})
        $('ciSecret').value=result.runToken
        $('download').href=URL.createObjectURL(new Blob([result.workflow],{type:'text/yaml'}))
        $('onboard').hidden=true
        $('connect').hidden=false
        $('ciInstructions').open=$('nativeNote').hidden=!result.webhook
        if(result.installURL)appControls($('appLink'),result.installURL)
      }catch(err){e.target.querySelector('.error').textContent=err.message;submit.disabled=false}
    }
    return
  }
  $('wizard').hidden=true
  state=data
  $('workspace').hidden=$('logout').hidden=false
  $('templates').hidden=role==='viewer'
  $('suggestions').hidden=role==='viewer'
  $('packs').hidden=role==='viewer'
  $('workspace').dataset.role=role
  $('login').hidden=true
  selected=state.repo
  $('repo').hidden=false
  $('repo').replaceChildren(...(state.repos||[state.repo]).map(n=>new Option(n,n)))
  $('repo').value=selected
  $('approval').textContent=state.approval?'Low risk only':'Manual approval'
  $('status').replaceChildren(node('p',state.forge?state.forge+' · comments only':state.installURL?'GitHub App configured':state.github?'GitHub token set':'GitHub token missing',state.github?'ready':''),node('p',state.model?'Model key set':'Model key missing',state.model?'ready':''))
  if(state.webhook)$('status').append(node('p','Signed webhooks enabled','ready'))
  if(state.checkRuns)$('status').append(node('p','GitHub Checks enabled','ready'))
  if(state.git){
    const g=state.git
    $('status').append(node('hr',''),node('small',g.Mode==='central'?'CENTRAL GITOPS':'GITOPS'),
      node('p',g.Repository+' · '+g.Branch),node('code',g.Path),node('p',g.Status),
      action('Sync now',async()=>{await request('git/sync',{});await refresh()}))
  }else $('status').append(node('p','Local policy storage'))
  if(state.installURL&&role==='admin')appControls($('status'),state.installURL)
  $('message').textContent=''
  render()
}
function render(){
  const viewingRuns=tab==='runs'
  const extra=!['checks','runs'].includes(tab)
  document.querySelectorAll('nav button').forEach(el=>el.classList.toggle('active',el.id===tab))
  $('grid').hidden=extra
  $('tools').hidden=!extra
  $('new').hidden=extra||viewingRuns||role==='viewer'
  if(extra){renderTools();return}
  const list=$('list')
  list.replaceChildren()
  $('checks').classList.toggle('active',!viewingRuns)
  $('runs').classList.toggle('active',viewingRuns)
  $('new').hidden=viewingRuns||role==='viewer'
  $('filters').style.display=viewingRuns?'none':'flex'
  $('heading').textContent=viewingRuns?'Run history':'Checks'
  if(viewingRuns){
    $('subtitle').textContent='Last 100 reviews posted to '+(state.forge||'GitHub')
    for(const run of state.reports||[]){
      const row=node('details','')
      row.append(node('summary','#'+run.Number+' · '+run.Decision+' · '+run.Time),
        node('p',run.SHA+(run.Gate?' · OPA '+run.Gate:'')+' · '+run.Risk+' risk · '+(run.Score??'—')+'/100'),node('p',(run.Factors||[]).join(' · ')))
      for(const f of run.Findings){
        row.append(node('p',f.Status.toUpperCase()+' · '+f.Name+' r'+f.Revision+' — '+f.Detail))
        if(role!=='viewer'&&run.ID&&f.Kind==='ai'&&f.Status==='flag'){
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
      if(run.Shadow?.length){row.append(node('h3','Shadow findings · advisory only'));for(const f of run.Shadow)row.append(node('p',f.Status.toUpperCase()+' · '+f.Name+' — '+f.Detail))}
      list.append(row)
    }
  }else{
    const checks=state.checks||[]
    for(const c of state.shadowChecks||[]){const row=node('div','','item');row.append(node('b',c.name),node('span','Shadow · advisory only','badge'));list.append(row)}
    $('subtitle').textContent=checks.filter(c=>c.enabled).length+' enabled · '+checks.length+' total · Schema v1'
    for(const c of checks){
      if(!(c.name+' '+c.id).toLowerCase().includes($('search').value.toLowerCase()))continue
      if($('type').value && $('type').value!==(['ai','plugin'].includes(c.kind)?c.kind:'other'))continue
      const row=node('button','','item'),text=node('span','')
      text.append(node('b',c.name),node('p',(inherited(c)?'Organization · ':'')+labels[c.kind]+' · Revision '+c.revision))
      const symbol=node('span','','icon '+c.kind)
      symbol.append(icon(c.kind))
      row.append(symbol,text,node('span',c.enabled?'Enabled':'Disabled','badge'+(c.enabled?'':' off')),icon('next'))
      row.onclick=()=>edit(c)
      list.append(row)
    }
  }
  if(!list.children.length)list.append(node('p',viewingRuns?'No reviews posted yet.':'No matching checks.','empty'))
}
function inherited(c){return c&&(state.org||[]).some(x=>x.id===c.id)}
function edit(c){
  const locked=role==='viewer'||!!inherited(c)
  for(const field of ['name','rule','kind','enabled'])$(field).disabled=locked
  $('save').hidden=locked
  $('title').textContent=inherited(c)?'Organization check':role==='viewer'?'View check':c?'Edit check':'New check'
  $('compile').hidden=role==='viewer'
  $('editor').reset()
  $('identifier').disabled=!!c
  $('identifier').value=c?.id||''
  $('name').value=c?.name||''
  $('rule').value=c?.rule||''
  $('enabled').checked=c?.enabled??true
  $('kind').value=c?.kind||'path'
  $('kind').onchange()
  revision=(c?.revision||0)+1
  $('save').textContent=state.git?'Open policy PR':'Save revision '+revision
  $('history').hidden=!c
  $('history').open=false
  $('history').querySelector('pre').textContent=JSON.stringify((locked?state.org:state.history).filter(h=>h.id===c?.id),null,2)
  $('editor').querySelector('.error').textContent=''
  document.querySelector('dialog').showModal()
}
$('login').onsubmit=async e=>{
  e.preventDefault()
  csrf='';role='admin';token=$('token').value
  try{await refresh();$('token').value=''}catch(err){$('login').querySelector('.error').textContent=err.message}
}
$('logout').onclick=async()=>{if(csrf)await fetch('/auth/logout',{method:'POST',headers:{'X-CSRF-Token':csrf}});location.reload()}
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
const starterRego=`package numantia.pullrequest

import rego.v1

default allow := false

deny contains "Infrastructure changes need owner review" if {
    some file in input.files
    startswith(file.path, "infrastructure/")
}

allow if {
    input.all_checks_passed
    count(deny) == 0
    input.risk_score <= 30
}`
$('kind').onchange=()=>{
  const rego=$('kind').value==='rego'
  const rule=$('rule')
  $('hint').textContent=tips[$('kind').value]
  $('rego-tools').hidden=!rego
  $('compile-result').textContent=''
  rule.closest('dialog').classList.toggle('rego-editor',rego)
  rule.maxLength=rego?16384:1000
  rule.rows=rego?15:3
  rule.spellcheck=!rego
  if(rego&&!rule.value)rule.value=starterRego
  if(!rego&&rule.value===starterRego)rule.value=''
}
$('rule').oninput=()=>$('compile-result').textContent=''
$('compile').onclick=async()=>{
  const source=$('rule').value
  $('compile').disabled=true
  try{
    await request('rego/validate',{source})
    if(source===$('rule').value)$('compile-result').textContent='Compiled successfully'
  }catch(err){
    if(source===$('rule').value)$('compile-result').textContent=err.message
  }finally{$('compile').disabled=false}
}
$('close').onclick=()=>document.querySelector('dialog').close()
$('refresh').onclick=()=>refresh().catch(e=>$('message').textContent=e.message)
$('editor').onsubmit=async e=>{
  e.preventDefault()
  $('save').disabled=true
  try{
    const saved=await request('checks',{apiVersion:'v1',id:$('identifier').value,revision,name:$('name').value,
      kind:$('kind').value,rule:$('rule').value,enabled:$('enabled').checked})
    document.querySelector('dialog').close()
    $('search').value=$('type').value=''
    await refresh()
    if(saved.pullRequest)showProposal(saved.pullRequest)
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
  if((role==='viewer' && ['Apply policy','Open policy PR','Simulate draft','Sync now'].includes(text)) || (role!=='admin' && ['Download compliance report','Sync now'].includes(text))) btn.hidden=true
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
    action(state.git?'Open policy PR':'Apply policy',async()=>{
      const saved=await request('policy',read())
      if(repo===selected){await refresh();if(saved.pullRequest)showProposal(saved.pullRequest);else $('message').textContent='Policy saved.'}
    }),node('hr',''),node('h2','Historical simulation'),
    node('p','Enter up to 10 pull request numbers. Runs enabled AI and plugins without posting a review or changing approval history.'),numbers,
    action('Simulate draft',async()=>{
      results.replaceChildren(node('p','Evaluating…'))
      try{
        const reports=await request('simulate',{numbers:numbers.value.split(',').map(Number),policy:read()})
        results.replaceChildren()
        for(const rep of reports){
          results.append(node('h2','#'+rep.Number+' · '+rep.Decision+' · OPA '+rep.Gate+' · '+rep.Score+'/100'),node('p',(rep.Factors||[]).join(' · ')))
          for(const f of rep.Findings)results.append(node('p',f.Status+' · '+f.Name+' — '+f.Detail))
        }
      }catch(err){results.replaceChildren();throw err}
    }),results)
  request('policy').then(p=>draft.value=JSON.stringify(p,null,2)).catch(err=>$('message').textContent=err.message)
}
const mobileNav=$('mobile-nav')
for(const button of document.querySelectorAll('nav button')){
  mobileNav.append(new Option(button.textContent,button.id))
  button.addEventListener('click',()=>mobileNav.value=button.id)
}
mobileNav.onchange=()=>$(mobileNav.value).click()

function appControls(container,url){
  const link=node('a','Install GitHub App ↗')
  link.href=url
  link.target='_blank'
  link.rel='noopener noreferrer'
  const verify=node('button','Verify installation')
  const result=node('p','')
  result.setAttribute('role','status')
  verify.onclick=async()=>{
    verify.disabled=true
    try{await request('github/verify',{});result.textContent='Repository access verified.'}
    catch(e){result.textContent=e.message}
    finally{verify.disabled=false}
  }
  container.append(link,node('p','Select this repository on GitHub, then return here.'),verify,result)
}
$('reveal').onclick=()=>{
  const show=$('ciSecret').type==='password'
  $('ciSecret').type=show?'text':'password'
  $('reveal').textContent=show?'Hide token':'Show token'
}
$('finish').onclick=()=>{
  $('ciSecret').value=''
  URL.revokeObjectURL($('download').href)
  refresh().catch(()=>location.reload())
}

function showProposal(url){
  const link=node('a','View pull request ↗')
  link.href=url
  link.target='_blank'
  link.rel='noopener noreferrer'
  $('message').replaceChildren('Policy pending review. ',link)
}

const templates=[
  ['Security','security-files','path',String.raw`(^|/)(auth|permissions|secrets)/|\.(pem|key)$`],
  ['Infrastructure','infra-changes','path',String.raw`(^|/)(infra|terraform|k8s|helm)/|\.tf$`],
  ['Engineering','change-budget','lines','200'],
  ['AI review','ai-regression','ai','Flag a concrete behavioral regression in the changed lines. Explain the affected input and expected behavior.']
]
for(const [title,id,kind,rule] of templates){
  $('templates').append(action(title,()=>{
    edit()
    $('name').value=title
    $('identifier').value=id
    $('kind').value=kind
    $('kind').onchange()
    $('rule').value=rule
    $('enabled').checked=kind!=='ai'
  }))
}

fetch("/auth/session").then(r=>{
  $('organization-login').hidden=r.status!==401
  return r.ok?r.json():null
}).then(s=>{if(s){csrf=s.csrf;role=s.role;token=undefined;return refresh()}}).catch(()=>{})

function reviewSuggested(c){
  if(!c||typeof c.id!=='string'||typeof c.name!=='string'||typeof c.rule!=='string'||!labels[c.kind])throw Error('Invalid check in response')
  if((state.checks||[]).some(existing=>existing.id===c.id))throw Error('A check with this ID already exists. Choose a new ID.')
  edit()
  $('identifier').value=c.id
  $('name').value=c.name
  $('kind').value=c.kind
  $('kind').onchange()
  $('rule').value=c.rule
  $('enabled').checked=false
}
$('suggest').onclick=async()=>{
  const button=$('suggest')
  button.disabled=true
  try{const c=await request('suggest',{goal:$('suggest-goal').value.trim()});reviewSuggested(c);$('suggest-status').textContent='Review the disabled suggestion before saving.'}
  catch(e){$('suggest-status').textContent=e.message}
  finally{button.disabled=false}
}
async function loadPackCatalog(){
  const target=$('pack-catalog')
  try{
    const response=await fetch('/docs/index.json')
    if(!response.ok)throw Error('Catalog unavailable')
    const catalog=await response.json()
    if(catalog.apiVersion!=='v1'||!Array.isArray(catalog.packs))throw Error('Invalid catalog')
    for(const entry of catalog.packs){
      if(!/^packs\/[a-z0-9-]+\/[0-9.]+\/pack\.json$/.test(entry.url))continue
      target.append(action(entry.name+' · '+entry.version,async()=>{
        const res=await fetch('/docs/'+entry.url)
        if(!res.ok)throw Error('Pack unavailable')
        renderPack(await res.json())
      }))
    }
  }catch(err){target.textContent='Policy catalog unavailable.'}
}
function renderPack(pack){
  const target=$('pack-items');target.replaceChildren()
  if(pack.apiVersion!=='v1'||!Array.isArray(pack.checks)||pack.checks.length>100)throw Error('Expected a v1 policy pack containing checks')
  target.append(node('p',(pack.name||'Policy pack')+' · '+(pack.version||'v1')))
  for(const c of pack.checks){const button=action('Review '+c.name,()=>reviewSuggested(c));target.append(button)}
}
loadPackCatalog()
$('pack-file').onchange=async e=>{
  const target=$('pack-items');target.replaceChildren()
  try{
    const file=e.target.files[0];if(!file)return
    if(file.size>1048576)throw Error('Pack is too large')
    renderPack(JSON.parse(await file.text()))
  }catch(err){target.append(node('p',err.message,'error'))}
}
