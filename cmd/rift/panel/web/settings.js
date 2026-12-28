// Settings: Segmented Control Console — frosted category rail with live status badges + spacious glass right panel.
import {h,ico,btn,seg,toggle,head,kv,info,ask,toast,store,persian,dayName,dur,ago,$,nowS,nowD} from './ui.js';
import {S,api,act,get,loadOverview,toastErr} from './store.js';
import {openJob} from './jobs.js';
import {redraw,setTheme,themeNow,signOut} from './app.js';
import {t as tr,langNow,setLang} from './i18n.js';

const SEC_DEFS=[
  ['account','secAccount','user'],
  ['panel','secPanel','shield'],
  ['cert','secCert','key'],
  ['schedules','secSchedules','bell'],
  ['look','secLook','sun'],
  ['all','secAll','grid'],
];

async function form(title,o,path,body,method='POST'){
  let err='',v={};
  for(;;){
    v=await ask(title,{...o,fields:o.fields.map(f=>f.type==='password'?f:{...f,value:v[f.k]??f.value}),err});
    if(!v)return null;
    const bad=o.check&&o.check(v);if(bad){err=bad;continue}
    let r;try{r=await api(path,{method,body:body?body(v):v})}catch(e){err='No answer from the server.';continue}
    if(r.ok)return r.j;err=r.j.error||'Failed ('+r.status+').';
  }
}
async function twoOn(){
  const r=await api('settings/2fa/setup',{method:'POST'}).catch(()=>null);
  if(!r||!r.ok)return toastErr((r&&r.j.error)||'Could not start the setup.');
  const svg=new DOMParser().parseFromString(r.j.svg,'image/svg+xml').documentElement;
  let err='';
  for(;;){
    const v=await ask('Turn on two-step sign-in',{body:h('div.tokb.q',null,h('div.qr',{'aria-label':'QR code for the authenticator app'},document.importNode(svg,true)),h('div',null,h('p.mut',null,'Scan it with your authenticator app, or type this key:'),h('p.m.keyt',null,r.j.secret),h('p.hint',null,'The app shows the name of this panel.'))),fields:[{k:'code',label:'The 6 digits the app shows',mode:'numeric',ph:'000000'}],ok:tr('turnOn'),err});
    if(!v)return;
    if(!/^\d{6}$/.test(v.code)){err='Type the 6 digits the app shows.';continue}
    const x=await api('settings/2fa/enable',{method:'POST',body:{code:v.code}}).catch(()=>null);
    if(!x||!x.ok){err=(x&&x.j.error)||'No answer from the server.';continue}
    const codes=x.j.recovery.join('\n');await refresh();
    info('Keep these recovery codes',h('div',null,h('p.mut.mb',null,'Each one signs you in once if you lose the phone. Shown only now.'),h('div.codes.m',null,x.j.recovery.map((c,i)=>h('span',{css:{'--w':i}},c)))),{ok:'I saved them',acts:[btn('Copy','',()=>navigator.clipboard.writeText(codes).then(()=>toast('Copied'),()=>toastErr('The browser blocked the clipboard.')),'copy')]});
    return;
  }
}
async function twoOff(){
  const r=await form('Turn off two-step sign-in?',{text:'Only the password protects this panel afterwards.',fields:[{k:'pass',label:'Password',type:'password'},{k:'code',label:'Code from the app, or a recovery code'}],ok:'Turn off',danger:true},'settings/2fa/disable');
  if(r){toast('Two-step sign-in is off');refresh()}
}
const refresh=async()=>{const m=await get('me');if(m)S.me=m;await loadOverview();redraw(true)};
const num=(l,v,u,save)=>{
  const i=h('input.in.n',{value:v,inputmode:'decimal','aria-label':l+(u?', '+u:''),onfocus:e=>e.target.select(),onkeydown:e=>{if(e.key==='Enter')e.target.blur();if(e.key==='ArrowUp'||e.key==='ArrowDown'){e.preventDefault();i.value=Math.max(0,(+i.value||0)+(e.key==='ArrowUp'?1:-1))}},onblur:async()=>{if(+i.value===+v)return;const n=Number(i.value);if(i.value===''||!isFinite(n)||n<0){i.value=v;return toastErr('Enter a number, 0 or more.')}i.classList.add('sav');const ok=await save(n);i.classList.remove('sav');if(ok){v=n;toast(tr('savedLabel'))}else i.value=v}});
  return h('span.numf',null,i,h('span.mut',null,u));
};
const agent=a=>{const b=/Edg\//.test(a)?'Edge':/OPR\//.test(a)?'Opera':/Firefox\//.test(a)?'Firefox':/Chrome\//.test(a)?'Chrome':/Safari\//.test(a)?'Safari':'A browser',o=/Android/.test(a)?'Android':/iPhone|iPad/.test(a)?'iPhone':/Windows/.test(a)?'Windows':/Mac OS/.test(a)?'Mac':/Linux/.test(a)?'Linux':'';return b+(o?' on '+o:'')};
export const daysTo=c=>c&&c.not_after?(Date.parse(c.not_after)/1000-nowS())/86400:NaN;
const tileRow=(l,d,x)=>h('div.set-row-tile',null,h('div',null,h('b',null,l),d&&h('p',null,d)),x);

async function certPick(k,c){
  const done=r=>{if(r&&r.cert){toast('New certificate active. Reload if your browser asks.');redraw(true)}};
  if(k==='self')return done(await act('settings/cert/self',{title:'Use a self-signed certificate?',confirm:'Made here and works at once; browsers warn once.',ok:'Use it'}));
  if(k==='ca')return done(await act('settings/cert/ca',{title:'Make a private authority?',confirm:'Vouches for this server’s addresses. Download and install once on your devices.',ok:'Make it'}));
  if(k==='owner')return done(await act('settings/cert',{title:'Use your own certificate',fields:[{k:'cert',label:'Certificate, PEM',area:true,rows:5},{k:'key',label:'Private key, PEM',area:true,rows:5}],ok:'Use it'}));
  const ip=S.ov.host.ip||'';
  return act('settings/cert/acme',{title:'Certificate from Let’s Encrypt',confirm:'Port 80 or 443 must be free for a few seconds during verification.',fields:[{k:'domain',label:'Domain, optional',ph:ip,value:c&&c.kind==='acme'&&!/^[\d.:]+$/.test((c.names||[])[0]||'')?(c.names||[])[0]:'',hint:'Leave empty for '+(ip||'this server’s address')}],ok:'Get it'});
}

function certSec(c){
  const d=daysTo(c),gone=d<0,soon=d<14&&c.kind!=='acme'||d<2,nm=(c.names||[]).join(', ')||c.subject||'–';
  const last=S.jobs.find(j=>j.kind==='acme'&&j.state!=='running'),fail=last&&last.state!=='done'?String((last.result&&(last.result.error||last.result.last))||last.last||''):'',busy2=/80 and 443 are both busy|busy/.test(fail);
  const K=[['acme','Let’s Encrypt','Trusted everywhere, auto-renews'],['owner','Your own','Paste PEM cert & private key'],['ca','Private CA','Install once on your devices'],['self','Self-signed','Generated locally, warns once']];
  return[
    (gone||soon||fail&&c.kind==='acme')&&h('div.certw'+(gone?'.bad':''),null,ico('warn'),h('div',null,h('b',null,gone?'Expired '+dur(-d*86400)+' ago':isFinite(d)&&soon?'Expires in '+dur(d*86400):'Last renewal failed'),h('p',null,c.kind!=='acme'?'Pick a new mode below.':busy2?'Ports 80 and 443 are busy. Free one briefly, then renew.':fail?'Last error: '+fail.slice(0,220):'Renews automatically or run now.')),c.kind==='acme'&&btn(tr('renewNow'),gone?'pri':'btn-sm',()=>act('settings/cert/acme',{body:{domain:(c.names||[])[0]||''}})),last&&fail&&btn(tr('whatWentWrong'),'btn-sm',()=>openJob(last.id))),
    h('div.cert',null,K.map(([k,a,b],i)=>h('button.opt',{type:'button','aria-pressed':c.kind===k,css:{'--w':i},onclick:()=>certPick(k,c)},h('b',null,a),h('span',null,b)))),
    kv(tr('issuedFor'),h('span.mono',null,nm)),
    kv(tr('issuedBy'),c.issuer||'–'),
    h('div.kv',null,h('span',null,gone?tr('expiredLabel'):tr('validUntil')),h('span.n'+(gone?'.badt':''),null,c.not_after?dayName(Date.parse(c.not_after)/1000,{day:'numeric',month:'long',year:'numeric'}):'–')),
    h('div.life',{'aria-hidden':'true'},(()=>{const total=c.kind==='acme'?(/^[\d.:]+$/.test(nm)?6:90):365,left=Math.max(0,Math.min(1,d/total));return Array.from({length:48},(_,i)=>h('i'+(i/48<left?gone?'':'.on':''),{css:{'--w':i}}))})()),
    h('details.mo',null,h('summary',null,tr('fingerprintLabel')),h('p.m.fp',null,'SHA-256 '+c.fingerprint)),
    c.has_ca&&h('a.btn.btn-sm.mt',{href:'api/settings/ca.crt',download:'panel-ca.crt'},ico('down'),h('span.bl',null,tr('downloadCa')))];
}

let activeSec='account';
export function settingsPage(jump){
  const normJump=jump==='alerts'?'schedules':jump;
  if(normJump&&SEC_DEFS.some(x=>x[0]===normJump))activeSec=normJump;
  const me=S.me||{};
  const stage=h('div.set-stage');
  const nav=h('aside.glass.set-nav');
  const panels={};
  const makePanel=(k,titleKey)=>h('section.glass.set-panel',{id:'s-'+k},h('div.c-head',null,h('h2',{css:{'font-size':'16px','font-weight':'600',color:'var(--fg)'}},tr(titleKey))),h('div.sk',null,h('i'),h('i'),h('i')));
  SEC_DEFS.slice(0,5).forEach(([k,tk])=>{panels[k]=makePanel(k,tk)});
  const put=(k,...c)=>{const p=panels[k];if(p)p.replaceChildren(p.firstChild,...c.flat(9).filter(x=>x!=null&&x!==false&&x!==''))};

  const renderStage=()=>{
    if(activeSec==='all')stage.replaceChildren(h('div.set-all-grid',null,...SEC_DEFS.slice(0,5).map(([k])=>panels[k])));
    else stage.replaceChildren(panels[activeSec]||panels.account);
  };
  const badgeOf=k=>{
    if(k==='account')return me.twofa?[tr('secStatusOn'),'ok']:[tr('secStatusOff'),'warn'];
    if(k==='panel')return[tr('secStatusHidden'),''];
    if(k==='cert'){const c=S.cert;if(!c)return['',''];const d=daysTo(c);return d<0?[tr('secStatusBad'),'bad']:d<14?[tr('secStatusWarn'),'warn']:[tr('secStatusOk'),'ok']}
    return['',''];
  };
  const renderNav=()=>{
    nav.replaceChildren(...SEC_DEFS.map(([k,tk,ic])=>{
      const [bt,bc]=badgeOf(k);
      return h('button.set-nav-btn',{type:'button','aria-current':activeSec===k?'true':null,onclick:()=>{activeSec=k;history.replaceState(null,'','#settings/'+k);renderNav();renderStage()}},
        h('span.set-nav-ic',null,ico(ic)),
        h('span.set-nav-lbl',null,tr(tk)),
        bt?h('span.set-badge'+(bc?'.'+bc:''),null,bt):null);
    }));
  };

  /* Account panel */
  const ses=h('div.set-ses-grid');let every=false;
  const sessions=()=>get('settings/sessions').then(j=>{
    const A=((j&&j.sessions)||[]).sort((a,b)=>(b.current?1:0)-(a.current?1:0));
    const list=every?A:A.slice(0,4);
    ses.replaceChildren(...[...list.map(x=>h('div.set-ses-card'+(x.current?'.cur':''),null,
      h('div.set-ses-top',null,h('b',null,x.current?tr('hereBadge'):agent(x.agent||'')),x.current?h('span.pill.up',null,h('i'),'Active'):btn(tr('signOut'),'btn-sm',()=>act('settings/sessions/'+x.id+'/drop').then(r=>r&&sessions()))),
      h('div.set-ses-meta.mono',null,x.ip),
      h('div.set-ses-meta',null,(x.current?agent(x.agent||''):ago(Date.parse(x.seen)/1000))))),
      !every&&A.length>4?btn(tr('showAllSessions',{n:A.length}),'btn-sm',()=>{every=true;sessions()}):null].filter(Boolean));
  });
  sessions();
  put('account',
    tileRow(tr('username'),me.user||'–',btn(tr('changeBtn'),'btn-sm',()=>form('Change the username',{fields:[{k:'user',label:'New username',value:me.user},{k:'pass',label:'Password, to confirm',type:'password'}],ok:tr('changeBtn')},'settings/username').then(r=>{if(r){S.me.user=r.user;toast('Username updated.');redraw(true)}}))),
    tileRow(tr('password'),'12 characters or more',btn(tr('changeBtn'),'btn-sm',()=>form('Change the password',{fields:[{k:'old',label:'Current password',type:'password'},{k:'new',label:'New password, 12+ chars',type:'password'}],ok:tr('changeBtn'),check:v=>v.new.length<12?'Needs 12 characters or more.':''},'settings/password').then(r=>r&&toast('Password changed.')))),
    tileRow(tr('twoStepTitle'),me.twofa?'Active · '+me.recovery_left+' recovery codes left.':'Protect sign-ins with a 6-digit TOTP app.',me.twofa?btn('Turn off','btn-sm',twoOff):btn('Set up','pri btn-sm',twoOn)),
    h('div.c-head',{css:{'margin-top':'6px'}},h('span.c-title',null,tr('signedInSessions')),
      btn(tr('signOutEverywhere'),'btn-sm red',()=>ask('Sign out everywhere?',{text:'Every browser is signed out, this one too.',ok:tr('signOut')}).then(async v=>{if(v){await api('logout-all',{method:'POST'}).catch(()=>{});signOut()}}))),
    ses);

  /* Browser look & preferences */
  put('look',
    tileRow(tr('language'),tr('languageDesc'),seg([['en',tr('english')],['fa',tr('persian')]],langNow(),k=>setLang(k),tr('language'))),
    tileRow(tr('themeLabel'),tr('themeDesc'),seg([['dark',tr('darkTheme').replace(' theme','').replace('تم ','')],['light',tr('lightTheme').replace(' theme','').replace('تم ','')]],themeNow(),k=>setTheme(k),tr('themeLabel'))),
    tileRow(tr('calLabel'),tr('calDesc'),toggle(tr('calLabel'),persian(),v=>{store.set('cal',v?'persian':'gregory');toast('Today is '+dayName(nowD(),{day:'numeric',month:'long',year:'numeric'}))})),
    tileRow(tr('notifyLabel'),tr('notifyDesc'),toggle(tr('notifyLabel'),store.get('notify')==='1',async v=>{if(v){if(!window.Notification){toastErr('No browser notifications.');return false}if(await Notification.requestPermission()!=='granted'){toastErr('Permission denied.');return false}}store.set('notify',v?'1':'0')})),
    tileRow(tr('aboutLabel'),(me.product||'')+' v'+S.ov.host.version,me.repo?h('a.btn.btn-sm',{href:me.repo,target:'_blank',rel:'noreferrer noopener'},ico('git'),h('span.bl',null,'GitHub')):null));

  renderNav();
  renderStage();

  /* Load panel, cert, alerts & schedules */
  get('settings').then(j=>{
    if(!stage.isConnected)return;
    if(!j){['panel','cert','schedules'].forEach(k=>put(k,h('p.mut',null,'Could not load settings.'),btn(tr('retryBtn'),'btn-sm',()=>redraw(true))));return}
    S.cert=j.cert;renderNav();
    const save=x=>act('settings/panel',{method:'PUT',full:true,title:'Save the panel’s address',ok:tr('save'),body:{title:j.title,path:j.path,port:j.port,allow:j.allow,...x}}).then(r=>{if(!r)return;if(r.moved){const u=location.protocol+'//'+location.hostname+':'+r.port+'/'+r.path+'/';toast('Panel moved. Redirecting…');setTimeout(()=>{location.href=u},r.port_changed?5000:1200)}else{toast(tr('savedLabel'));redraw(true)}});
    const addr=async()=>{const rnd=btn('Random free port','btn-sm',async()=>{const x=await get('settings/random-port');if(x&&x.port)$('#dlg_port').value=x.port},'restart');const v=await ask('Change the address',{text:'The old address stops answering immediately.',fields:[{k:'port',label:'Port, 10000 to 65535',value:j.port,mode:'numeric'},{k:'path',label:'Secret path',value:j.path}],body:h('div.mb',null,rnd),ok:'Next'});if(v)save({port:+v.port,path:v.path})};
    const link=location.protocol+'//'+location.hostname+':'+j.port+'/',code=h('span.m',null,link+'••••••••');
    put('panel',
      tileRow(tr('panelName'),'Shown before sign-in and in authenticator: '+j.title,btn(tr('changeBtn'),'btn-sm',()=>ask('Name of the panel',{fields:[{k:'t',label:'Name',value:j.title}],ok:'Next'}).then(v=>v&&save({title:v.t})))),
      tileRow(tr('panelAddress'),code,h('div',{css:{display:'flex',gap:'6px'}},btn(tr('showBtn'),'btn-sm',e=>{const on=e.currentTarget.dataset.on=e.currentTarget.dataset.on?'':'1';code.textContent=link+(on?j.path+'/':'••••••••');e.currentTarget.lastChild.textContent=on?tr('hideBtn'):tr('showBtn')}),btn(tr('changeBtn'),'btn-sm',addr))),
      tileRow(tr('panelAllow'),j.allow.length?j.allow.length+' entries: '+j.allow.slice(0,3).join(', '):'Any IP that knows the secret path and password.',btn(j.allow.length?tr('changeBtn'):tr('limitBtn'),'btn-sm',()=>ask('Who can open the panel',{text:'Your IP now is '+j.your_ip+'. Keep it listed.',fields:[{k:'a',label:'One address or CIDR per line',area:true,rows:5,value:j.allow.join('\n')}],ok:'Next'}).then(v=>v&&save({allow:v.a.split(/[\n,]+/).map(x=>x.trim()).filter(Boolean)})))));
    put('cert',certSec(j.cert));
    const a={...j.alerts},svFn=k=>async n=>{const b={...a,[k]:n};const r=await act('settings/alerts',{method:'PUT',body:{loss:b.loss,disk:b.disk,ram:b.ram,speedevery:b.speed_every,backupevery:b.backup_every,keep:b.keep}});if(r)a[k]=n;return !!r};
    put('schedules',
      h('h3.sub',null,tr('alertRulesTitle')),
      tileRow('Packet loss stays high','Sustained for 5 minutes above threshold.',num('Packet loss',a.loss,'%',svFn('loss'))),
      tileRow('Disk usage high','Alert when root disk exceeds threshold.',num('Disk use',a.disk,'%',svFn('disk'))),
      tileRow('Memory usage high','Alert when RAM exceeds threshold.',num('Memory use',a.ram,'%',svFn('ram'))),
      h('h3.sub',null,tr('automationTitle')),
      tileRow(tr('jobSpeedSched'),'Set 0 to disable.',num('Speed test every',a.speed_every,tr('hoursLabel'),svFn('speed_every'))),
      tileRow(tr('jobBackupSched'),'Set 0 to disable.',num('Backup every',a.backup_every,tr('hoursLabel'),svFn('backup_every'))),
      tileRow('Scheduled backups to keep','Older snapshots rotate out automatically.',num('Backups to keep',a.keep,'',svFn('keep'))));
  });

  return[
    head(tr('settings'),tr('settingsSubtitle')),
    h('div.set-deck',null,nav,stage)];
}
