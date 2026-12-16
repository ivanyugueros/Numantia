const $ = id => document.getElementById(id)
const labels = {path:'Protected path', added:'Added text', lines:'Change size', ai:'AI review'}
const tips = {
  path:'Go regular expression matched against new and old file paths.',
  added:'Go regular expression matched against each added line.',
  lines:'Maximum additions plus deletions, from 1 to 999999.',
  ai:'Describe when to flag a change. Enabling this sends file names and patches to the configured model endpoint. A missing key fails the check.'
}
let token, state, viewingRuns=false, revision
function node(tag,text,cls=''){
  const el=document.createElement(tag)
  el.textContent=text
  el.className=cls
  return el
}
async function request(path,body){
  const res=await fetch('/api/v1/'+path,{
    method:body?'POST':'GET',headers:{Authorization:'Bearer '+token,'Content-Type':'application/json'},
    body:JSON.stringify(body)
  })
  if(!res.ok) throw Error(await res.text())
  return res.json()
}
async function refresh(){
  state=await request('state')
  $('workspace').hidden=$('logout').hidden=false
  $('login').hidden=true
  $('repo').textContent=state.repo
  $('approval').textContent=state.approval?'Low risk only':'Manual approval'
  $('status').replaceChildren(node('p',state.github?'GitHub token set':'GitHub token missing'),node('p',state.model?'Model key set':'Model key missing'))
  $('message').textContent=''
  render()
}
function render(){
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
        node('p',run.SHA+' · '+run.Risk+' risk'))
      for(const f of run.Findings)row.append(node('p',f.Status.toUpperCase()+' · '+f.Name+' r'+f.Revision+' — '+f.Detail))
      list.append(row)
    }
  }else{
    const checks=state.checks||[]
    $('subtitle').textContent=checks.filter(c=>c.enabled).length+' enabled · '+checks.length+' total · Schema v1'
    for(const c of checks){
      if(!(c.name+' '+c.id).toLowerCase().includes($('search').value.toLowerCase()))continue
      if($('type').value && (c.kind==='ai')!==($('type').value==='ai'))continue
      const row=node('button','','item'),text=node('span','')
      text.append(node('b',c.name),node('p',labels[c.kind]+' · Revision '+c.revision))
      row.append(node('span',{path:'./',added:'+',lines:'#',ai:'✧'}[c.kind],'icon '+c.kind),text,
        node('span',c.enabled?'Enabled':'Disabled','badge'+(c.enabled?'':' off')),node('span','›'))
      row.onclick=()=>edit(c)
      list.append(row)
    }
  }
  if(!list.children.length)list.append(node('p',viewingRuns?'No reviews posted yet.':'No matching checks.','empty'))
}
function edit(c){
  $('title').textContent=c?'Edit check':'New check'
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
  $('history').querySelector('pre').textContent=JSON.stringify(state.history.filter(h=>h.id===c?.id),null,2)
  $('editor').querySelector('.error').textContent=''
  document.querySelector('dialog').showModal()
}
$('login').onsubmit=async e=>{
  e.preventDefault()
  token=$('token').value
  try{await refresh();$('token').value=''}catch(err){$('login').querySelector('.error').textContent=err.message}
}
$('logout').onclick=()=>location.reload()
$('checks').onclick=()=>{viewingRuns=false;render()}
$('runs').onclick=()=>{viewingRuns=true;render()}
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
