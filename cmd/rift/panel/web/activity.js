// Activity: triage KPIs, day-grouped vertical timeline, Action Center, 24h tunnel health strips, 30d outages, and recent jobs.
import {h,ico,btn,card,small,head,kv,info,when,hm,dur,dayWord,onLeave,nowS} from './ui.js';
import {S,colOf,get,tunnels,tun,cityOf,onJobs,loadUptime} from './store.js';
import {ribbons,month} from './charts.js';
import {jobList,runSpeed,askTest,KIND,openJob} from './jobs.js';
import {unit} from './live.js';
import {go} from './app.js';
import {limitPort} from './tunnels.js';
import {t as tr} from './i18n.js';

const since=a=>a.since?'for '+dur(nowS()-a.since):'';
export const certGone=()=>S.cert&&S.cert.not_after&&Date.parse(S.cert.not_after)/1000<nowS();

export function needs(){
  if(!S.ov)return[];
  const out=[];
  (S.ov.alerts||[]).forEach(a=>{
    const [k,n,p]=String(a.key).split(':'),t=n&&tun(n),city=n&&(cityOf(n)||n);
    if(k==='down'&&t&&!S.busy[n])out.push(['bad',n+' is down','no link '+since(a),tr('restart'),()=>unit(n,'restart')]);
    else if(k==='crash'&&t)out.push(['bad',n+' keeps crashing','it restarted several times in 5 minutes',tr('openBtn'),()=>go('tunnels/'+n)]);
    else if(k==='loss'&&t)out.push(['warn',n+' is losing packets',a.text.replace(/^.*? has /,''),tr('testCarriers'),()=>askTest(n)]);
    else if(k==='kharej')out.push(['bad',city+' cannot be reached',since(a)+'; tunnels may still run',tr('openBtn'),()=>go('servers')]);
    else if(k==='quota'&&t){const m=/used (\d+)%/.exec(a.text);out.push([m?'warn':'bad','Port '+p+(m?' at '+m[1]+' % of quota':' is over its quota'),'on '+n+(m?'':', users are refused'),tr('changeBtn'),()=>limitPort(t,p)])}
    else if(k==='speed'&&t)out.push(['warn',n+' is slower than usual',a.text.replace(/^.*? ran at /,''),'Test again',()=>runSpeed(n)]);
    else if(k==='cert'){const gone=/expired/.test(a.text);out.push([gone?'bad':'warn',gone?'Certificate expired':'Certificate expires soon',a.text.replace(/^The panel certificate /,''),gone?'Fix it':'See',()=>go('settings/cert')])}
    else if(k==='disk'||k==='ram')out.push(['warn',a.text,'on this server '+since(a),'See',()=>go('servers')]);
    else if(k==='logins')out.push(['warn',a.text,'someone is guessing the password','Protect it',()=>go('settings/account')]);
    else if(k!=='update'&&k!=='down')out.push(['warn',a.text,since(a),'See',()=>go('activity')]);
  });
  if(!S.ov.twofa)out.push(['warn','Two-step sign-in is off','only your password protects this',tr('turnOn'),()=>go('settings/account')]);
  return out.sort((a,b)=>(a[0]==='bad'?0:1)-(b[0]==='bad'?0:1));
}

export const needRows=max=>{
  const n=needs().slice(0,max);
  return n.length?n.map(x=>h('div.triage-row.'+x[0],null,
    h('div',null,h('b',null,h('i.d',{css:{color:x[0]==='bad'?'var(--red)':'var(--amber)'}}),x[1]),h('span',null,x[2])),
    btn(x[3],'btn-sm',x[4]))):[h('div.nominal-box',null,ico('shield'),h('b',null,tr('allNominalTitle')),h('span',null,tr('allNominalSub')))];
};
const monthOf=()=>{const m=h('div'),W=(S.ov.watchdog||[]).map(w=>w.seen||Infinity),f=()=>S.uptime&&m.replaceChildren(month(S.uptime,Math.min(...W,nowS())));f();if(!S.uptime)loadUptime().then(f);return m};
export const needCard=c=>card(c,[tr('needsYouTitle'),needs().length?small(needs().length):null],needs().length>4?btn('All '+needs().length,'btn-sm',()=>go('activity')):null,...needRows(4),needs().length<3&&tunnels().length>0&&h('div.m30b',null,h('p.mut.sm13',null,tr('outages30d')),monthOf()));

const ACT={start:['play','started'],stop:['stop','stopped'],restart:['restart','restarted']},okRe=/^(ok|accepted|job )/;
async function events(){
  const [al,up,au]=await Promise.all([get('alerts'),get('uptime?days=30'),get('audit')]);
  if(!al&&!up&&!au)throw new Error('no answer');
  const ev=[];
  (up&&up.outages||[]).map(o=>o.open?{...o,end:0}:o).forEach(o=>ev.push({t:o.start,k:'problems',i:'pulse',bad:!o.end,x:o.tunnel+' lost its link',s:o.end?'back after '+dur(o.end-o.start):'still down',d:[['Tunnel',o.tunnel],['Lost',when(o.start)],['Back',o.end?when(o.end):'not yet'],['Without a link',dur((o.end||nowS())-o.start)]]}));
  const A=al||{active:[],history:[]};
  [...A.active,...A.history].filter(a=>a.kind!=='down').forEach(a=>ev.push({t:a.since,k:'problems',i:a.kind==='update'?'down':'warn',bad:!a.cleared&&a.kind!=='update',x:a.text,s:a.cleared?'over after '+dur(a.cleared-a.since):'still active',d:[['Since',when(a.since)],['Until',a.cleared?when(a.cleared):'now'],['Kind',a.kind]]}));
  (au&&au.rows||[]).forEach(r=>{
    if(/^job /.test(r.result||''))return;
    const bad=!!r.result&&!okRe.test(r.result),a=ACT[r.action],w=a&&!bad?(r.target||'')+' '+a[1]:r.action[0].toUpperCase()+r.action.slice(1)+(r.target?', '+r.target:'');
    ev.push({t:r.t,k:'changes',i:a?a[0]:/key|token|pass|2fa|sign|log/i.test(r.action)?'key':/backup/.test(r.action)?'box':'pen',bad,x:w,s:'by '+(r.user||'nobody')+(r.ip?' from '+r.ip:'')+(bad?': '+r.result:''),d:[['When',when(r.t)],['By',r.user||'–'],['From',r.ip||'–'],['Action',r.action],['Target',r.target||'–'],['Result',r.result||'ok']]});
  });
  S.jobs.filter(j=>j.state!=='running').forEach(j=>ev.push({t:j.started,k:'changes',i:(KIND[j.kind]||['list'])[0]||'list',bad:j.state!=='done',x:j.title,s:(j.state==='done'?'done':'failed')+(j.ended?' in '+dur(j.ended-j.started):'')+', by '+(j.user||'–'),job:j.id}));
  return ev.sort((a,b)=>b.t-a.t);
}

let flt='all',shown=60;
export function activityPage(){
  const L=h('section.glass.act-timeline',null,h('div.sk',null,h('i'),h('i'),h('i')));
  const mon=h('div');
  const W=(S.ov.watchdog||[]).map(w=>({...w,off:!(tun(w.name)||{}).active}));
  const nd=needs();
  const out24=W.reduce((s,w)=>s+(w.outages||0),0);
  const seenW=W.filter(w=>w.seen);
  const healthPct=seenW.length?Math.floor((seenW.reduce((s,w)=>s+(w.uptime_pct||0),0)/seenW.length)*10)/10:100;
  const chgVal=h('div.trf-kpi-val.mono',null,'–');
  let E=[];shown=60;

  const put=()=>{
    const F=E.filter(e=>flt==='all'||(flt==='problems'?e.k==='problems'||e.bad:e.k==='changes'));
    const todayW=dayWord(nowS());
    chgVal.textContent=String(E.filter(e=>e.k==='changes'&&dayWord(e.t)===todayW).length);
    if(!F.length){L.replaceChildren(h('p.mut.hollow',null,flt==='problems'?tr('noProblemsRecord'):tr('nothingHappened')));return}
    const groups=[];let curDay='',curList=[];
    F.slice(0,shown).forEach(e=>{
      const d=dayWord(e.t);
      if(d!==curDay){if(curList.length)groups.push([curDay,curList]);curDay=d;curList=[e]}
      else curList.push(e);
    });
    if(curList.length)groups.push([curDay,curList]);
    L.replaceChildren(
      ...[...groups.flatMap(([d,items])=>[
        h('span.tl-day',null,d),
        h('div.tl-list',null,items.map(e=>
          h('div.tl-item'+(e.bad?'.bad':e.k==='changes'?'.change':''),null,
            h('i.tl-dot',{'aria-hidden':'true'}),
            h('span.tl-time.mono',null,hm(e.t)),
            h('div.tl-body',null,h('b',null,e.x),h('span',null,e.s)),
            btn(tr('detailsBtn'),'btn-sm',()=>e.job?openJob(e.job):info(e.x,h('div',null,e.d.map(([a,b])=>kv(a,b))))))))]),
      F.length>shown?btn(tr('showMoreBtn'),'btn-sm',()=>{shown+=60;put()}):null].filter(Boolean));
  };

  const load=()=>events().then(e=>{if(L.isConnected){E=e;put()}},()=>{if(L.isConnected&&!E.length)L.replaceChildren(h('p.mut.pe',null,tr('couldNotLoadActivity')),btn(tr('retryBtn'),'btn-sm',load))});
  load();let n=S.jobs.length;onLeave(onJobs(()=>{if(S.jobs.length!==n){n=S.jobs.length;load()}}));
  const fillMon=()=>mon.replaceChildren(month(S.uptime||[],Math.min(...W.map(w=>w.seen||Infinity),nowS())));
  loadUptime().then(fillMon);if(S.uptime)fillMon();

  const pills=h('div.flt-pills',{role:'group','aria-label':'Filter activity'},
    [['all',tr('filterAll')],['problems',tr('filterProblems')],['changes',tr('filterChanges')]].map(([k,l])=>
      h('button.flt-pill'+(flt===k?'.on':''),{type:'button','aria-pressed':flt===k,onclick:()=>{flt=k;put();pills.querySelectorAll('button').forEach((b,i)=>{const on=[['all'],['problems'],['changes']][i][0]===k;b.classList.toggle('on',on);b.setAttribute('aria-pressed',on)})}},l)));

  const kpis=h('div.act-kpis',null,
    h('div.trf-kpi-card',null,h('span.trf-kpi-lbl',null,tr('actOpenAlerts')),h('div.trf-kpi-val.mono',{css:{color:nd.some(x=>x[0]==='bad')?'var(--redT)':nd.length?'var(--orangeT)':'var(--greenT)'}},String(nd.length))),
    h('div.trf-kpi-card',null,h('span.trf-kpi-lbl',null,tr('actOutages24h')),h('div.trf-kpi-val.mono',{css:{color:out24?'var(--orangeT)':'var(--fg)'}},String(out24))),
    h('div.trf-kpi-card',null,h('span.trf-kpi-lbl',null,tr('actChangesToday')),chgVal),
    h('div.trf-kpi-card',null,h('span.trf-kpi-lbl',null,tr('actHealthScore')),h('div.trf-kpi-val.mono',{css:{color:healthPct>=99?'var(--greenT)':'var(--orangeT)'}},healthPct.toFixed(1),h('span',null,'%'))));

  return[
    head(tr('activity'),tr('activitySubtitle'),pills),
    kpis,
    h('div.act-deck',null,
      L,
      h('aside.act-side',null,
        h('section.glass.triage-card',null,
          h('div.c-head',null,h('span.c-title',null,tr('needsYouTitle'),' ',nd.length?small(nd.length):null)),
          ...needRows()),
        h('section.glass.dock-card',null,
          h('div.c-head',null,h('span.c-title',null,tr('tunnelHealth24h'))),
          W.length?h('div.health-mini-list',null,W.slice(0,5).map(w=>
            h('div.health-mini-row',null,
              h('div.health-mini-hd',null,h('b.ltr',null,w.name),h('span.mono',{css:{color:w.uptime_pct>=99?'var(--greenT)':w.uptime_pct>=95?'var(--orangeT)':'var(--redT)'}},(w.uptime_pct||0).toFixed(1)+'%')),
              ribbons([w],{names:false,col:colOf})))):h('p.mut.sm13',null,'Watching starts with the first tunnel.'),
          h('div.c-head',{css:{'margin-top':'6px'}},h('span.c-title',null,tr('outages30d'))),
          mon))),
    h('section.glass',{css:{padding:'16px 18px'}},
      h('div.c-head',{css:{'margin-bottom':'8px'}},h('span.c-title',null,tr('latestJobsTitle')),btn(tr('allJobs'),'btn-sm',()=>go('jobs'))),
      jobList(()=>true,6,{two:true}))];
}
