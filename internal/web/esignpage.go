package web

import (
	"fmt"
	"html"
	"strings"

	"github.com/Embernet-ai/hearth/internal/esign"
)

const signShell = `<!doctype html><html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><meta name="robots" content="noindex,nofollow"><meta name="color-scheme" content="light dark"><title>%s</title>%s</head><body>%s</body></html>`

func signCSS(n string) string {
	return `<style nonce="` + n + `">
:root{--bg:#f6f7f9;--fg:#202124;--mut:#5f6368;--card:#fff;--line:#dadce0;--acc:#1a73e8;--accfg:#fff;--ok:#188038;--bad:#c5221f;color-scheme:light dark}
@media (prefers-color-scheme:dark){:root{--bg:#121316;--fg:#e8eaed;--mut:#9aa0a6;--card:#1e2024;--line:#3c4043;--acc:#8ab4f8;--accfg:#10131a;--ok:#81c995;--bad:#f28b82}}
*{box-sizing:border-box}[hidden]{display:none!important}html,body{margin:0}body{background:var(--bg);color:var(--fg);font:16px/1.5 system-ui,-apple-system,Segoe UI,Roboto,sans-serif;padding-bottom:84px}
header.top{display:flex;align-items:center;gap:12px;flex-wrap:wrap;padding:12px 20px;background:var(--card);border-bottom:1px solid var(--line)}
header.top b{font-size:1.05rem}header.top .mut{color:var(--mut);font-size:.9rem}
.wrap{max-width:900px;margin:0 auto;padding:16px 12px}
.card{max-width:640px;margin:48px auto;padding:24px;background:var(--card);border:1px solid var(--line);border-radius:12px}
.card h1{margin:0 0 8px;font-size:1.3rem}.card h1.ok{color:var(--ok)}.card h1.bad{color:var(--bad)}
.banner{background:var(--card);border:1px solid var(--line);border-left:4px solid var(--acc);border-radius:8px;padding:12px 16px;margin:0 0 14px}
.banner.ok{border-left-color:var(--ok)}.banner.bad{border-left-color:var(--bad)}
.banner h2{margin:0 0 4px;font-size:1.05rem}.banner p{margin:4px 0}
.paper{background:#fff;color:#202124;border:1px solid var(--line);border-radius:4px;padding:36px 44px;box-shadow:0 1px 3px rgba(0,0,0,.15);overflow-wrap:anywhere}
.paper img{max-width:100%}.paper table{border-collapse:collapse;max-width:100%}.paper td,.paper th{border:1px solid #ccc;padding:4px 8px}
.fld{display:inline-block;min-width:130px;padding:2px 10px;margin:2px 2px;border:2px dashed var(--acc);border-radius:6px;background:rgba(26,115,232,.1);color:#174ea6;font:600 .85rem system-ui,sans-serif;text-align:center;cursor:pointer;vertical-align:baseline}
.fld.done{border-style:solid;background:rgba(24,128,56,.1);border-color:#188038;color:#202124;font:italic 700 1.1rem Georgia,serif;cursor:pointer}
.fld.done.plain{font:600 .95rem system-ui,sans-serif}
.fld.done img{height:38px;vertical-align:middle}
.fld.off{border-color:#9aa0a6;color:#5f6368;background:#f1f3f4;cursor:default}
.fld:focus-visible{outline:3px solid var(--acc);outline-offset:2px}
.fld.c1{--c:#1a73e8}.fld.c2:not(.off){border-color:#e37400;background:rgba(227,116,0,.1);color:#8a4500}.fld.c3:not(.off){border-color:#9334e6;background:rgba(147,52,230,.1);color:#681da8}
.fv{display:inline-block;padding:0 6px}.fv.sig{font:italic 700 1.15rem Georgia,serif}
.bar{position:fixed;left:0;right:0;bottom:0;display:flex;gap:10px;align-items:center;justify-content:space-between;flex-wrap:wrap;padding:12px 20px;background:var(--card);border-top:1px solid var(--line)}
.bar .left{color:var(--mut)}
button,.btn{font:inherit;font-size:.92rem;padding:7px 14px;border-radius:4px;border:1px solid transparent;background:transparent;color:var(--fg);cursor:pointer;text-decoration:none;display:inline-block;box-shadow:none}
button:hover,.btn:hover{background:color-mix(in srgb,var(--acc) 14%,transparent)}
button.pri,.btn.pri{background:var(--acc);color:var(--accfg);font-weight:600}
button.pri:hover,.btn.pri:hover{background:color-mix(in srgb,var(--acc) 86%,#000)}
button:disabled{opacity:.45;cursor:not-allowed;background:transparent}
button.pri:disabled{background:var(--acc)}
.bar .btns{display:flex;gap:6px;align-items:center}
.fld.now{animation:pulse 1s ease-in-out 2;outline:3px solid var(--acc);outline-offset:3px}
@keyframes pulse{50%{background:color-mix(in srgb,var(--acc) 35%,transparent)}}
.tabs button{border:1px solid var(--line)}
.up{display:flex;flex-direction:column;gap:8px;align-items:flex-start}
dialog{border:1px solid var(--line);border-radius:12px;padding:20px;background:var(--card);color:var(--fg);width:min(94vw,520px)}
dialog::backdrop{background:rgba(0,0,0,.5)}
dialog h2{margin:0 0 10px;font-size:1.1rem}
.tabs{display:flex;gap:6px;margin-bottom:10px}.tabs button[aria-pressed=true]{background:var(--acc);color:var(--accfg);border-color:var(--acc)}
.fld.off{max-width:100%;white-space:normal}
dialog input[type=text]{width:100%;font:inherit;padding:10px;border:1px solid var(--line);border-radius:8px;background:var(--bg);color:var(--fg)}
.preview{font:italic 700 2rem Georgia,serif;min-height:64px;padding:10px;border-bottom:2px solid var(--line);overflow:hidden;white-space:nowrap}
canvas{width:100%;height:170px;border:1px dashed var(--line);border-radius:8px;background:#fff;touch-action:none}
.row{display:flex;gap:8px;justify-content:flex-end;margin-top:14px;flex-wrap:wrap}
.err{color:var(--bad);margin-top:8px}
dl{display:grid;grid-template-columns:max-content 1fr;gap:6px 14px}dt{color:var(--mut)}dd{margin:0}.mono{font-family:ui-monospace,monospace;font-size:.78rem;overflow-wrap:anywhere}
@media (max-width:560px){.paper{padding:20px 16px}.bar{padding:10px 12px}.bar button{flex:1}header.top{padding:10px 12px}.card{margin:16px 8px;padding:16px}dl{grid-template-columns:1fr}}
</style>`
}

func signBody(v *esign.View, page, n string) string {
	e := html.EscapeString
	var b strings.Builder
	fmt.Fprintf(&b, `<header class="top"><b>%s</b><span class="mut">Requested by %s &middot; for %s</span></header><div class="wrap">`, e(v.Request.Title), e(v.Request.Requester), e(v.Signer.Name))
	banner := func(cls, h, p string) {
		fmt.Fprintf(&b, `<div class="banner %s" role="status"><h2>%s</h2><p>%s</p></div>`, cls, e(h), p)
	}
	switch v.State {
	case esign.StateSign:
		msg := ""
		if m := strings.TrimSpace(v.Request.Message); m != "" {
			msg = e(m)
		} else {
			msg = "Review the document, then click each highlighted field to fill it."
		}
		banner("", "Your signature is requested", msg)
	case esign.StateWait:
		banner("", "It is not your turn yet", "This request is signed in order. "+e(v.WaitFor)+" signs first, and you will get an email when it is your turn.")
	case esign.StateSigned:
		banner("ok", "You signed this document", "Thank you. The others are still to sign; you will get an email with the signed copy when everyone has.")
	case esign.StateDone:
		banner("ok", "Signed by everyone", fmt.Sprintf(`The signed copy has an audit page at the end and is sealed with %s. <a href="/sign-verify/%s">Verify the seal</a>.`, e(v.Request.SealAlg), e(v.Request.ID)))
	case esign.StateCancelled:
		banner("bad", "This request was cancelled", "The link no longer signs anything. Nothing more is needed from you.")
	case esign.StateExpired:
		banner("bad", "This request has expired", "Ask "+e(v.Request.Requester)+" to send a new one.")
	case esign.StateDeclined:
		banner("bad", "This request ended", "A signer declined, so the request was closed.")
	}
	fmt.Fprintf(&b, `<article class="paper" aria-label="%s">%s</article></div>`, e(v.Request.Title), page)
	switch v.State {
	case esign.StateSign:
		b.WriteString(`<div class="bar"><span class="left" id="left" aria-live="polite"></span><span class="btns"><button id="decline" type="button">Decline</button><button id="next" class="pri" type="button">Start</button><button id="finish" type="button" disabled>Finish</button></span></div>`)
		b.WriteString(`<dialog id="dlg" aria-labelledby="dt"><h2 id="dt"></h2><div id="dbody"></div><div class="err" id="derr" role="alert"></div><div class="row"><button id="dcancel" type="button">Cancel</button><button id="dok" class="pri" type="button">Adopt and sign</button></div></dialog>`)
		b.WriteString(`<dialog id="ddec" aria-labelledby="ddt"><h2 id="ddt">Decline to sign</h2><p>The request ends and the sender is told. You can say why.</p><input type="text" id="dwhy" placeholder="Reason (optional)" aria-label="Reason"><div class="row"><button id="ddno" type="button">Back</button><button id="ddgo" class="pri" type="button">Decline</button></div></dialog>`)
		fmt.Fprintf(&b, `<script nonce="%s">%s</script>`, n, signJS(v))
	case esign.StateDone:
		fmt.Fprintf(&b, `<div class="bar"><span class="left">Signed copy with audit page</span><a class="btn pri" href="/sign/%s/pdf" download>Download the signed PDF</a></div>`, e(v.Token))
	}
	return b.String()
}

func signJS(v *esign.View) string {
	name := strings.NewReplacer(`\`, `\\`, `"`, `\"`, "<", `\u003c`, "\n", " ").Replace(v.Signer.Name)
	return `const NAME="` + name + `",TODAY="` + v.Today + `",T=location.pathname.split('/')[2];
const $=s=>document.querySelector(s),all=s=>[...document.querySelectorAll(s)];
let started=false;const flds=all('.fld:not(.off)'),vals={};let ad={signature:null,initials:null};
const left=()=>{const n=flds.filter(f=>!vals[f.dataset.id]).length;const tot=flds.length;$('#left').textContent=n?(tot-n)+' of '+tot+' fields done':'All fields are filled';$('#finish').disabled=n>0;$('#finish').classList.toggle('pri',n===0);const nx=$('#next');nx.hidden=n===0;nx.textContent=started?'Next field':'Start'};
const show=(f,v)=>{f.textContent='';f.classList.add('done');const k=f.dataset.kind;f.classList.toggle('plain',k==='name'||k==='text'||k==='date');if(v.png){const i=document.createElement('img');i.src=v.png;i.alt='your '+k;f.append(i)}else f.textContent=v.t;f.setAttribute('aria-label',k+' filled: click to change')};
const nextF=()=>flds.find(f=>!vals[f.dataset.id]);
const guide=()=>{const f=nextF();if(!f)return;all('.fld.now').forEach(x=>x.classList.remove('now'));f.scrollIntoView({behavior:'smooth',block:'center'});f.classList.add('now');f.focus({preventScroll:true})};
const setv=(f,v)=>{vals[f.dataset.id]=v;show(f,v);f.classList.remove('now');left();if(nextF())setTimeout(guide,250)};
const dlg=$('#dlg');let cur=null;
function ask(f){cur=f;const k=f.dataset.kind;$('#derr').textContent='';const body=$('#dbody');body.textContent='';
 if(k==='signature'||k==='initials'){$('#dt').textContent=k==='signature'?'Adopt your signature':'Adopt your initials';
  const tabs=document.createElement('div');tabs.className='tabs';const bt=document.createElement('button'),bd=document.createElement('button'),bu=document.createElement('button');bt.type=bd.type=bu.type='button';bt.textContent='Type';bd.textContent='Draw';bu.textContent='Upload';tabs.append(bt,bd,bu);
  const inp=document.createElement('input');inp.type='text';inp.setAttribute('aria-label','Your '+k);inp.value=k==='signature'?NAME:NAME.split(/\s+/).map(w=>w[0]||'').join('').toUpperCase();
  const pv=document.createElement('div');pv.className='preview';pv.textContent=inp.value;inp.oninput=()=>pv.textContent=inp.value;
  const cv=document.createElement('canvas');const clr=document.createElement('button');clr.type='button';clr.textContent='Clear';
  const up=document.createElement('div');up.className='up';const fi=document.createElement('input');fi.type='file';fi.accept='image/png,image/jpeg,image/webp';fi.setAttribute('aria-label','Upload a picture of your '+k);const upn=document.createElement('img');upn.alt='';upn.style.maxHeight='90px';upn.hidden=true;up.append(fi,upn);let upv=null;
  fi.onchange=()=>{const f=fi.files[0];if(!f)return;const im=new Image();im.onload=()=>{const sc=Math.min(1,600/im.width,240/im.height),c=document.createElement('canvas');c.width=Math.max(1,Math.round(im.width*sc));c.height=Math.max(1,Math.round(im.height*sc));c.getContext('2d').drawImage(im,0,0,c.width,c.height);upv=c.toDataURL('image/png');upn.src=upv;upn.hidden=false};const fr=new FileReader();fr.onload=()=>{im.src=fr.result};fr.readAsDataURL(f)};
  let mode='type',strokes=0,drawing=false,ctx=null;
  const sel=m=>{mode=m;bt.setAttribute('aria-pressed',m==='type');bd.setAttribute('aria-pressed',m==='draw');bu.setAttribute('aria-pressed',m==='upload');inp.hidden=pv.hidden=m!=='type';cv.hidden=clr.hidden=m!=='draw';up.hidden=m!=='upload';if(m==='draw'&&!ctx){const r=cv.getBoundingClientRect(),d=window.devicePixelRatio||1;cv.width=Math.max(300,r.width)*d;cv.height=170*d;ctx=cv.getContext('2d');ctx.scale(d,d);ctx.lineWidth=2.6;ctx.lineCap=ctx.lineJoin='round';ctx.strokeStyle='#111'}};
  const pos=e=>{const r=cv.getBoundingClientRect();return[e.clientX-r.left,e.clientY-r.top]};
  cv.onpointerdown=e=>{drawing=true;cv.setPointerCapture(e.pointerId);const[x,y]=pos(e);ctx.beginPath();ctx.moveTo(x,y);strokes++};cv.onpointermove=e=>{if(!drawing)return;const[x,y]=pos(e);ctx.lineTo(x,y);ctx.stroke()};cv.onpointerup=()=>drawing=false;
  clr.onclick=()=>{ctx.clearRect(0,0,cv.width,cv.height);strokes=0};bt.onclick=()=>sel('type');bd.onclick=()=>sel('draw');bu.onclick=()=>sel('upload');
  body.append(tabs,inp,pv,cv,clr,up);sel('type');
  $('#dok').onclick=()=>{let v;if(mode==='type'){const t=inp.value.trim();if(!t){$('#derr').textContent='Type your '+k+', draw it or upload it.';return}v={t}}else if(mode==='upload'){if(!upv){$('#derr').textContent='Choose a picture first.';return}v={png:upv}}else{if(!strokes){$('#derr').textContent='Draw your '+k+' first.';return}v={png:cv.toDataURL('image/png')}}
   ad[k]=v;dlg.close();setv(f,v)};
 }else{$('#dt').textContent=k==='name'?'Your name':'Fill in this field';const inp=document.createElement('input');inp.type='text';inp.value=(vals[f.dataset.id]||{}).t||(k==='name'?NAME:'');inp.setAttribute('aria-label',k);body.append(inp);
  $('#dok').textContent='Done';$('#dok').onclick=()=>{const t=inp.value.trim();if(!t){$('#derr').textContent='This field needs a value.';return}dlg.close();setv(f,{t})}}
 if(k==='signature'||k==='initials')$('#dok').textContent='Adopt and sign';
 dlg.showModal()}
$('#dcancel').onclick=()=>dlg.close();
flds.forEach(f=>{const k=f.dataset.kind;if(k==='date'){setv(f,{t:TODAY});f.style.cursor='default';return}
 const go=()=>{started=true;if((k==='signature'||k==='initials')&&ad[k])setv(f,ad[k]);else ask(f)};f.onclick=go;f.onkeydown=e=>{if(e.key==='Enter'||e.key===' '){e.preventDefault();go()}}});
left();
$('#next').onclick=()=>{started=true;const f=nextF();if(!f)return;guide();f.click()};
$('#finish').onclick=async()=>{$('#finish').disabled=true;const r=await fetch('/sign/'+T+'/sign',{method:'POST',headers:{'Content-Type':'application/json'},body:JSON.stringify({values:vals})});if(r.ok){location.reload()}else{const j=await r.json().catch(()=>({}));alert(j.error||'That could not be saved.');left()}};
const dd=$('#ddec');$('#decline').onclick=()=>dd.showModal();$('#ddno').onclick=()=>dd.close();
$('#ddgo').onclick=async()=>{const r=await fetch('/sign/'+T+'/decline',{method:'POST',headers:{'Content-Type':'application/json'},body:JSON.stringify({reason:$('#dwhy').value})});if(r.ok)location.reload();else dd.close()};`
}
