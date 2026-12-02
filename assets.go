package main

import (
	"embed"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/alecthomas/chroma/v2"
	"github.com/alecthomas/chroma/v2/styles"
)

func stylesGet() *chroma.Style { return styles.Fallback }

//go:embed fonts/*.woff2
var fontFS embed.FS

const styleCSS = `
@font-face{font-family:Inter;font-style:normal;font-display:swap;font-weight:400;src:url(/assets/fonts/inter-400.woff2) format("woff2")}
@font-face{font-family:Inter;font-style:normal;font-display:swap;font-weight:600;src:url(/assets/fonts/inter-600.woff2) format("woff2")}
@font-face{font-family:Lora;font-style:normal;font-display:swap;font-weight:400;src:url(/assets/fonts/lora-400.woff2) format("woff2")}
@font-face{font-family:Lora;font-style:normal;font-display:swap;font-weight:600;src:url(/assets/fonts/lora-600.woff2) format("woff2")}

:root{
  --sans:Inter,ui-sans-serif,system-ui,sans-serif;
  --serif:Lora,ui-serif,Georgia,"Times New Roman",serif;
  --mono:ui-monospace,SFMono-Regular,Menlo,Consolas,monospace;
  --bg:#111010; --fg:#fff; --body:rgba(255,255,255,.75);
  --faint:rgba(255,255,255,.35); --line:rgba(255,255,255,.2); --line-soft:rgba(255,255,255,.12);
  --tint:rgba(255,255,255,.05); --code-bg:rgba(255,255,255,.045);
  --add:#3fb950; --del:#f85149;
  color-scheme:dark;
}
*{box-sizing:border-box}
html{overflow-y:scroll;color-scheme:light}
html,body{width:100%;height:100%}
body{margin:0;background:var(--bg);color:var(--body);font:400 16px/1.5 var(--sans);
     display:flex;flex-direction:column;-webkit-font-smoothing:antialiased;-moz-osx-font-smoothing:grayscale}
a{color:inherit;text-decoration:none;transition:color .3s ease-in-out}
a:hover{color:var(--fg)}
a:focus-visible,.card:focus-visible{outline:2px solid rgba(255,255,255,.65);outline-offset:3px;border-radius:4px}
h1,h2,h3,h4{color:var(--fg)}
.container{max-width:640px;margin:0 auto;padding:0 20px;width:100%}
main{padding-top:64px;padding-bottom:10px}

/* section index */
.crumbs-row{display:flex;align-items:center;flex-wrap:wrap;gap:8px;font-size:14px;margin-bottom:20px}
.crumbs-row a{color:rgba(255,255,255,.5)}
.crumbs-row a:hover{color:#fff}
.crumbs-row .sep{color:rgba(255,255,255,.28)}
.crumbs-row h1{font-size:16px;font-weight:600;margin:0}

.lede{font-size:14px;color:rgba(255,255,255,.5);margin:0 0 32px}

/* arrow cards, from the main site */
.cards{list-style:none;margin:0;padding:0;display:flex;flex-direction:column;gap:16px}
.card{position:relative;display:flex;padding:12px 40px 12px 16px;border:1px solid rgba(255,255,255,.2);border-radius:8px;
      transition:background-color .3s ease-in-out,color .3s ease-in-out}
.card:hover{background:var(--tint);color:var(--fg)}
.card-body{display:flex;flex-direction:column;flex:1;min-width:0}
.card-title{font-weight:600;white-space:nowrap;overflow:hidden;text-overflow:ellipsis}
.card-desc{font-size:14px;line-height:1.45;color:rgba(255,255,255,.5);margin-top:2px;
           display:-webkit-box;-webkit-line-clamp:2;-webkit-box-orient:vertical;overflow:hidden}
.card-meta{font-size:12px;opacity:.6;margin-top:4px}
.card svg{position:absolute;top:50%;right:8px;transform:translateY(-50%);width:20px;height:20px;
          stroke:currentColor;stroke-width:2;fill:none;opacity:.55;transition:opacity .3s ease-in-out}
.card:hover svg{opacity:1}
.card svg .arrow-line{transform:translateX(12px) scaleX(0);transition:transform .3s ease-in-out}
.card svg .arrow-head{transform:translateX(-4px);transition:transform .3s ease-in-out}
.card:hover svg .arrow-line{transform:translateX(0) scaleX(1)}
.card:hover svg .arrow-head{transform:translateX(0)}

/* detail pages */
.page-head{margin:0 0 26px}
.page-meta{font-size:14px;color:rgba(255,255,255,.6);display:flex;flex-wrap:wrap;align-items:center;gap:8px;margin-bottom:6px}
.page-meta .sep{color:rgba(255,255,255,.3)}
.page-meta .hash{font-family:var(--mono);font-size:12.5px}
.page-meta .lic{font-size:11px;letter-spacing:.04em;border:1px solid rgba(255,255,255,.2);border-radius:999px;padding:2px 8px;color:rgba(255,255,255,.7)}
.page-title{font-size:24px;font-weight:600;color:var(--fg);margin:0 0 6px;letter-spacing:-.01em}
.page-desc{font-family:var(--serif);font-size:16px;line-height:1.6;color:rgba(255,255,255,.5);margin:0}

.muted{color:rgba(255,255,255,.4)}

/* clone + download */
.actions{display:flex;gap:8px;align-items:stretch;margin:18px 0 0}
.clonebox{flex:1;min-width:0;display:flex;align-items:center;gap:10px;text-align:left;cursor:pointer;
          border:1px solid rgba(255,255,255,.2);border-radius:4px;padding:6px 10px;background:transparent;
          color:rgba(255,255,255,.6);font:400 12.5px var(--mono);
          transition:background-color .3s ease-in-out,color .3s ease-in-out}
.clonebox:hover{background:rgba(255,255,255,.05);color:#fff}
.clonebox .cmd{flex:1;min-width:0;overflow:hidden;text-overflow:ellipsis;white-space:nowrap}
.clonebox .act{font-family:var(--sans);font-size:11px;letter-spacing:.08em;text-transform:uppercase;opacity:.7;flex-shrink:0}
.btnzip{display:inline-flex;align-items:center;border:1px solid rgba(255,255,255,.2);border-radius:4px;
        padding:6px 12px;font-size:14px;white-space:nowrap;
        transition:background-color .3s ease-in-out,color .3s ease-in-out}
.btnzip:hover{background:rgba(255,255,255,.05);color:#fff}

/* tabs */
.tabs{display:flex;gap:18px;font-size:14px;border-bottom:1px solid var(--line-soft);margin:26px 0 0}
.tabs a{padding:8px 1px 9px;color:rgba(255,255,255,.5);border-bottom:1px solid transparent;margin-bottom:-1px}
.tabs a.active{color:var(--fg);border-color:rgba(255,255,255,.45)}

/* file table */
.files{width:100%;border-collapse:collapse;font-size:14px;table-layout:fixed}
.files thead th{font-family:var(--mono);font-size:11px;letter-spacing:.1em;text-transform:uppercase;
                color:rgba(255,255,255,.5);font-weight:400;text-align:left;padding:10px 0 7px;border-bottom:1px solid var(--line-soft)}
.files thead th.th-when{text-align:right}
.files tbody td{border-bottom:1px solid var(--line-soft);padding:9px 0;vertical-align:baseline}
.files tbody tr:hover{background:var(--tint)}
.files .fname{width:38%;padding-right:14px;white-space:nowrap;overflow:hidden;text-overflow:ellipsis}
.files .fname a{color:rgba(255,255,255,.75)}
.files .fname .slash{color:rgba(255,255,255,.3)}
.files .fmsg{color:rgba(255,255,255,.55);font-size:13px;white-space:nowrap;overflow:hidden;text-overflow:ellipsis}
.files .fwhen{width:104px;text-align:right;color:rgba(255,255,255,.5);font-size:12px;white-space:nowrap;font-variant-numeric:tabular-nums}

/* README */
.readme{margin-top:40px;padding-top:28px;border-top:1px solid var(--line-soft)}
.readme-label{font-family:var(--mono);font-size:12px;color:rgba(255,255,255,.4);margin:0 0 18px}
.readme h1,.readme h2,.readme h3,.readme h4{font-family:var(--sans);font-weight:600;color:var(--fg);
      letter-spacing:-.01em;line-height:1.3;margin:1.9em 0 .55em}
.readme h1{font-size:22px;margin-top:0}
.readme h2{font-size:18px}
.readme h3{font-size:16px}
.readme p,.readme li{font-family:var(--serif);font-size:16px;line-height:1.75;color:rgba(255,255,255,.68)}
.readme a{text-decoration:underline;text-underline-offset:2px;text-decoration-color:rgba(255,255,255,.25)}
.readme a:hover{color:var(--fg);text-decoration-color:rgba(255,255,255,.5)}
.readme code{font-family:var(--mono);font-size:.82em;background:var(--code-bg);padding:1px 4px;border-radius:3px;color:var(--fg)}
.readme pre{background:var(--code-bg);border:1px solid var(--line-soft);border-radius:6px;padding:12px 14px;overflow-x:auto;margin:1.3em 0}
.readme pre code{background:none;padding:0;font-size:12.5px;line-height:1.6}
.readme img{max-width:100%;border-radius:6px}
.readme table{border-collapse:collapse;font-size:13.5px;width:100%;margin:1.3em 0}
.readme th,.readme td{border-bottom:1px solid var(--line-soft);padding:6px 9px;text-align:left}
.readme blockquote{margin:1.3em 0;padding-left:14px;border-left:2px solid var(--line);color:rgba(255,255,255,.5)}
.readme hr{border:0;border-top:1px solid var(--line-soft);margin:2em 0}

/* commits */
.commits{list-style:none;margin:0;padding:0}
.commits li{border-bottom:1px solid var(--line-soft)}
.commits a{display:grid;grid-template-columns:1fr auto 96px;gap:14px;align-items:baseline;padding:11px 0}
.commits a:hover .subject{color:var(--fg)}
.commits .subject{color:rgba(255,255,255,.7);font-size:14px;white-space:nowrap;overflow:hidden;text-overflow:ellipsis}
.commits .sha{font-family:var(--mono);font-size:11.5px;color:rgba(255,255,255,.45)}
.commits .when{font-size:12px;color:rgba(255,255,255,.5);text-align:right;white-space:nowrap}

/* blob */
.blob-head{display:flex;align-items:baseline;justify-content:space-between;gap:16px;
           border-bottom:1px solid var(--line-soft);padding-bottom:10px;margin-bottom:14px}
.blob-title{font-family:var(--mono);font-size:14px;font-weight:400;color:var(--fg);margin:0;
            overflow:hidden;text-overflow:ellipsis;white-space:nowrap}
.blob-meta{font-size:12px;color:rgba(255,255,255,.5);white-space:nowrap}
.blob-meta a{text-decoration:underline;text-underline-offset:2px}
.code-wrap{border:1px solid var(--line-soft);border-radius:6px;overflow:hidden;background:#0c0c0b}
.code-wrap .chroma{margin:0;padding:10px 0;overflow-x:auto;font-size:12px;line-height:1.6}
.code-wrap .lntable{border-spacing:0;width:100%}
.code-wrap .lntd{padding:0;vertical-align:top}
.code-wrap .lntd:first-child{width:1%;user-select:none}
.code-wrap .lnt{padding:0 12px 0 14px;color:rgba(255,255,255,.35);text-align:right}
.code-wrap .lntd:last-child pre{padding:0 14px 0 4px}
.code-wrap pre.chroma{padding:0;margin:0}
.code-wrap code{font-family:var(--mono);background:none}

/* diff */
.diff{margin-top:18px;border:1px solid var(--line-soft);border-radius:6px;overflow:hidden;background:#0c0c0b}
.diff-head{display:flex;justify-content:space-between;gap:14px;padding:8px 12px;border-bottom:1px solid var(--line-soft);
           font-family:var(--mono);font-size:11.5px;color:rgba(255,255,255,.6)}
.diff pre{margin:0;padding:6px 0;overflow-x:auto}
.dl{display:block;padding:0 12px;font-family:var(--mono);font-size:11.8px;line-height:1.62;white-space:pre}
.dl .ln{display:inline-block;width:34px;text-align:right;color:rgba(255,255,255,.4);user-select:none}
.dl .sg{display:inline-block;width:16px;text-align:center;color:rgba(255,255,255,.45);user-select:none}
.dl.add .sg{color:var(--add)}
.dl.del .sg{color:var(--del)}
.dl.hunk{color:rgba(255,255,255,.45);background:var(--code-bg);padding-top:4px;padding-bottom:4px;
         margin:5px 0;border-top:1px solid var(--line-soft);border-bottom:1px solid var(--line-soft);font-size:11.2px}
.dl.add{background:rgba(26,127,55,.055)}
.dl.del{background:rgba(180,35,24,.055)}
.diff-note{padding:10px 12px;font-size:12px;color:rgba(255,255,255,.4)}
.commit-body{font-family:var(--serif);font-size:16px;line-height:1.7;color:rgba(255,255,255,.6);white-space:pre-wrap;margin:0 0 14px}
.add{color:var(--add)}
.del{color:var(--del)}

/* clone */
.clone{margin-top:38px;padding-top:14px;border-top:1px solid var(--line-soft);display:flex;gap:10px;
       align-items:baseline;flex-wrap:wrap;font-size:12px;color:rgba(255,255,255,.4)}
.clone-label{font-family:var(--mono);font-size:11px;letter-spacing:.1em;text-transform:uppercase}
.clone code{font-family:var(--mono);font-size:12px;color:rgba(255,255,255,.6)}

/* footer */
footer{flex-shrink:0;padding:20px 0;font-size:12px}
.foot-copy{display:flex;flex-direction:column;gap:12px;color:rgba(255,255,255,.7)}
.foot-copy p{margin:0;opacity:.75}
.foot-links{display:flex;flex-wrap:wrap;gap:4px 12px;margin:0}
.foot-links a{opacity:.75;transition:opacity .3s ease-in-out}
.foot-links a:hover{opacity:.9;color:inherit}
.foot-updated{opacity:.4}

/* Sirius mark */
.star-wrap{margin-top:64px;display:flex;justify-content:center;user-select:none}
.star{cursor:default}
.star-art{font-family:var(--mono);font-size:4px;line-height:1;white-space:pre;margin:0;
          color:rgba(255,255,255,.48);--star-base:.48;--star-peak:1}
.star-art.is-live{color:#fff}
.star-cell{opacity:calc(var(--star-base) + var(--g,0) * (var(--star-peak) - var(--star-base)));
           transition:opacity 140ms linear}
@media (min-width:640px){.star-art{font-size:5px}}
@media (prefers-reduced-motion:reduce){.star-cell{transition:none}}

@view-transition{navigation:auto}
::view-transition-old(root),::view-transition-new(root){animation-duration:180ms;animation-timing-function:ease-out}
@media (prefers-reduced-motion:reduce){
  ::view-transition-group(*),::view-transition-old(*),::view-transition-new(*){animation:none!important}
}

@media (max-width:520px){
  .files .fmsg{display:none}
  .commits a{grid-template-columns:1fr auto}
  .commits .when{display:none}
}
`

const starPre = `                                   ..
                                   .:
                                   :-
                                   -=
                                   +*
                                   #%
                                   @@
                                  .@@.
                   .              =@@+              .
                    :=.           @@@@            =-
                      =#:        =@@@@=        :+#
                        #@*:    .@@@@@@.    :+@%.
                         =@@@*-:@@@@@@@@::*@@@=
                          :@@@@@@@@@@@@@@@@@@:
                           +@@@@@@@@@@@@@@@@+
                      .:=#@@@@@@@@@@@@@@@@@@@@%+:.
  ......:::---=+*#%@@@@@@@@@@@@@@@@@@@@@@@@@@@@@@@@@@%#*+=---:::......
             ..::-=+*%@@@@@@@@@@@@@@@@@@@@@@@@@@@@%*+=-::..
                        .-#@@@@@@@@@@@@@@@@@@#=.
                           =@@@@@@@@@@@@@@@@+
                          +@@@@@@@@@@@@@@@@@@+
                         #@@*:  #@@@@@@%  :*@@%
                       -@*:      %@@@@@      :*@=
                     .#-         .@@@@:         -#:
                    -.            %@@%            .-
                                  -@@-
                                   @@.
                                   @@
                                   ##
                                   ++
                                   --
                                   ::
                                   ..
                                   .`

const uiJS = `
(function(){
  var pre=document.querySelector('[data-star-art]');
  var star=document.querySelector('[data-star]');
  if(!pre||!star) return;
  var text=pre.textContent||'';
  var fragment=document.createDocumentFragment();
  for(var i=0;i<text.length;i++){
    var ch=text[i];
    if(ch===' '||ch==='\n'){fragment.append(document.createTextNode(ch));continue;}
    var cell=document.createElement('span');
    cell.className='star-cell';
    cell.textContent=ch;
    fragment.append(cell);
  }
  pre.replaceChildren(fragment);
  pre.classList.add('is-live');
  var spans=Array.from(pre.querySelectorAll('.star-cell'));
  var cells=[];
  var metrics={radius:52,rippleMax:260,ring:40};
  function measure(){
    var box=pre.getBoundingClientRect();
    metrics.radius=Math.max(22,box.width*0.16);
    metrics.rippleMax=box.width*1.05;
    metrics.ring=Math.max(20,box.height*0.2);
    cells=spans.map(function(el){
      var rect=el.getBoundingClientRect();
      return {el:el,x:rect.left-box.left+rect.width/2,y:rect.top-box.top+rect.height/2,g:-1};
    });
  }
  measure();
  var resizeTimer=0;
  window.addEventListener('resize',function(){
    window.clearTimeout(resizeTimer);
    resizeTimer=window.setTimeout(measure,150);
  });
  var state={px:-9999,py:-9999,hover:false,ripple:null,running:false};
  function paint(now){
    var rippleRadius=-1;
    if(state.ripple){
      if(now>=state.ripple.until){state.ripple=null;}
      else{rippleRadius=((now-state.ripple.start)/620)*metrics.rippleMax;}
    }
    for(var i=0;i<cells.length;i++){
      var cell=cells[i],glow=0;
      if(state.hover){
        var dx=cell.x-state.px,dy=cell.y-state.py,d=Math.sqrt(dx*dx+dy*dy);
        if(d<metrics.radius){glow=Math.pow(1-d/metrics.radius,1.5);}
      }
      if(state.ripple&&rippleRadius>=0){
        var rx=cell.x-state.ripple.x,ry=cell.y-state.ripple.y,rd=Math.sqrt(rx*rx+ry*ry);
        var ring=1-Math.abs(rd-rippleRadius)/metrics.ring;
        if(ring>0){glow=Math.max(glow,Math.min(1,ring*1.4));}
      }
      var step=glow<0.05?0:Math.round(glow*10)/10;
      if(step!==cell.g){
        cell.g=step;
        cell.el.style.setProperty('--g',step.toFixed(2));
      }
    }
    if(state.hover||state.ripple){window.requestAnimationFrame(paint);}
    else{state.running=false;}
  }
  function kick(){if(!state.running){state.running=true;window.requestAnimationFrame(paint);}}
  var finePointer=window.matchMedia('(hover: hover) and (pointer: fine)');
  var reducedMotion=window.matchMedia('(prefers-reduced-motion: reduce)');
  function place(clientX,clientY){
    var box=pre.getBoundingClientRect();
    state.px=clientX-box.left;state.py=clientY-box.top;
  }
  star.addEventListener('pointermove',function(e){
    if(!finePointer.matches)return;
    state.hover=true;place(e.clientX,e.clientY);kick();
  });
  star.addEventListener('pointerleave',function(){state.hover=false;kick();});
  var cb=document.querySelector('[data-clone]');
  if(cb){
    cb.addEventListener('click',function(){
      var t=cb.getAttribute('data-clone')||'';
      var act=cb.querySelector('.act');
      var done=function(){
        if(act){act.textContent='Copied';window.setTimeout(function(){act.textContent='Copy';},1600);}
      };
      if(navigator.clipboard&&navigator.clipboard.writeText){
        navigator.clipboard.writeText(t).then(done,done);
      } else {
        var ta=document.createElement('textarea');
        ta.value=t;ta.setAttribute('readonly','');
        ta.style.position='fixed';ta.style.left='-9999px';
        document.body.appendChild(ta);ta.select();
        try{document.execCommand('copy');}catch(err){}
        document.body.removeChild(ta);done();
      }
    });
  }
  star.addEventListener('pointerdown',function(e){
    if(reducedMotion.matches)return;
    place(e.clientX,e.clientY);
    var now=performance.now();
    state.ripple={x:state.px,y:state.py,start:now,until:now+620};
    kick();
  });
})();
`

var assets = map[string][]byte{
	"assets/style.css": []byte(styleCSS),
	"assets/ui.js":     []byte(uiJS),
}

func writeAssets(out string) error {
	for rel, data := range assets {
		p := filepath.Join(out, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(p, data, 0o644); err != nil {
			return err
		}
	}
	if err := writeSyntaxCSS(out); err != nil {
		return err
	}
	entries, err := fs.ReadDir(fontFS, "fonts")
	if err != nil {
		return err
	}
	for _, e := range entries {
		b, err := fontFS.ReadFile("fonts/" + e.Name())
		if err != nil {
			return err
		}
		p := filepath.Join(out, "assets", "fonts", e.Name())
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(p, b, 0o644); err != nil {
			return err
		}
	}
	return nil
}
